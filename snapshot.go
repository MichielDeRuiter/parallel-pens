package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/pmezard/go-difflib/difflib"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var excluded = regexp.MustCompile(`(?i)(?:^|[._-])(?:credentials?|secrets?|tokens?|passwords?|private|id_rsa|id_ed25519)(?:[._-]|$)|\.(pem|key|p12|pfx|jks|kdbx)$`)
var blocked = strings.Fields("local node_modules secrets credentials vendor __pycache__ agents.md claude.md gemini.md")

const extensions = " .c .h .cc .cpp .hpp .cs .go .rs .py .pyi .rb .php .java .kt .kts .scala .swift .m .mm .js .ts .jsx .tsx .mjs .cjs .vue .svelte .sh .bash .zsh .sql .graphql .html .css .scss .ex .exs .erl .hs .lua .r .dart "

func safeName(name string) bool {
	if !filepath.IsLocal(name) || path.Clean(name) != name || strings.ContainsAny(name, "\\:\x00\r\n\t") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part[0] == '.' || excluded.MatchString(part) || slices.Contains(blocked, strings.ToLower(part)) {
			return false
		}
	}
	return true
}
func git(dir, input string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	prefix := []string{"--no-pager"}
	if args[0] != "check-ignore" {
		prefix = append(prefix, "--literal-pathspecs")
	}
	cmd := exec.CommandContext(ctx, "git", append(prefix, args...)...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)
	var buf capBuffer
	buf.max = 16 << 20
	cmd.Stdout = &buf
	err := cmd.Run()
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}
func ignored(root string, names []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(names) == 0 {
		return out, nil
	}
	s, err := git(root, strings.Join(names, "\x00")+"\x00", "check-ignore", "--no-index", "-z", "--stdin")
	var ex *exec.ExitError
	if err != nil && (!errors.As(err, &ex) || ex.ExitCode() != 1) {
		return nil, err
	}
	for _, n := range strings.Split(s, "\x00") {
		out[n] = true
	}
	return out, nil
}

type fileVersion struct {
	mode, body string
	info       os.FileInfo
}

func readVersion(root *os.Root, name string) (fileVersion, error) {
	if !safeName(name) {
		return fileVersion{}, errors.New("excluded or noncanonical path")
	}
	p := ""
	var st os.FileInfo
	for _, part := range strings.Split(name, "/") {
		p = filepath.Join(p, part)
		info, err := root.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			return fileVersion{}, nil
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return fileVersion{}, errors.New("unreadable path or symlink")
		}
		st = info
	}
	if !st.Mode().IsRegular() || st.Size() > limit {
		return fileVersion{}, errors.New("unsupported file or size")
	}
	f, err := root.Open(name)
	if err != nil {
		return fileVersion{}, err
	}
	defer f.Close()
	check, err := f.Stat()
	if err != nil || !os.SameFile(st, check) {
		return fileVersion{}, errors.New("file changed while opening")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit || sensitive(string(b)) {
		return fileVersion{}, errors.New("binary, oversized or sensitive file")
	}
	mode := "100644"
	if st.Mode()&0111 != 0 {
		mode = "100755"
	}
	return fileVersion{mode, string(b), st}, nil
}
func snapshot(e *Evidence, in Input) error {
	raw, err := git("", "", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(strings.TrimRight(raw, "\r\n"))
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	base := in.Base
	if base == "" {
		base = "HEAD"
	}
	ref, err := git(dir, "", "rev-parse", "--verify", "--end-of-options", base+"^{tree}")
	if err != nil {
		all, fail := git(dir, "", "rev-list", "--all", "--max-count=1")
		if in.Base != "" || fail != nil || all != "" {
			return errors.New("invalid Git base")
		}
	}
	e.Tree = strings.TrimSpace(ref)
	e.Source = map[string]string{}
	names := slices.Clone(in.Files)
	explicit := map[string]bool{}
	for _, n := range names {
		if !safeName(n) || explicit[n] {
			return errors.New("duplicate or excluded file")
		}
		explicit[n] = true
	}
	if len(names) == 0 {
		return errors.New("empty file list")
	}
	more := map[string]bool{}
	for _, d := range in.Dirs {
		if d != "." && !safeName(d) {
			return errors.New("invalid source directory")
		}
		st, err := root.Lstat(d)
		if err != nil || !st.IsDir() {
			return errors.New("missing source directory or symlink")
		}
		commands := [][]string{{"ls-files", "--cached", "-z", "--", d}}
		if e.Tree != "" {
			commands = append(commands, []string{"ls-tree", "-r", "--name-only", "-z", e.Tree, "--", d})
		}
		for _, args := range commands {
			data, err := git(dir, "", args...)
			if err != nil {
				return err
			}
			for _, n := range strings.Split(data, "\x00") {
				if !explicit[n] && safeName(n) && strings.Contains(extensions, " "+strings.ToLower(path.Ext(n))+" ") {
					more[n] = true
				}
			}
		}
	}
	var extra []string
	for n := range more {
		extra = append(extra, n)
	}
	slices.Sort(extra)
	names = append(names, extra...)
	skip, err := ignored(dir, names)
	if err != nil {
		return err
	}
	for n := range explicit {
		if skip[n] {
			return errors.New("ignored path")
		}
	}
	names = slices.DeleteFunc(names, func(n string) bool { return skip[n] })
	var batch map[string]fileVersion
	var patches []string
	versions := map[string]fileVersion{}
	total := 0
	for i, n := range names {
		if i%64 == 0 {
			batch, err = readBatch(dir, e.Tree, names[i:min(i+64, len(names))])
			if err != nil {
				return err
			}
		}
		current, err := readVersion(root, n)
		if err != nil {
			return err
		}
		versions[n] = current
		old := batch[n]
		if old.mode == "" && current.mode == "" {
			return errors.New("missing file")
		}
		if current.mode != "" {
			e.Source[n] = current.body
			e.Order = append(e.Order, n)
		}
		patch := unified(n, old, current)
		total += len(current.body) + len(patch)
		if total > limit {
			return errors.New("scope exceeds packet limit")
		}
		if patch != "" {
			patches = append(patches, patch)
		}
	}
	e.Diff = strings.Join(patches, "\n")
	again, err := ignored(dir, names)
	if err != nil {
		return err
	}
	for n, v := range versions {
		after, err := readVersion(root, n)
		if err != nil || again[n] || v.mode != after.mode || v.body != after.body || v.info != nil && (!os.SameFile(after.info, v.info) || !v.info.ModTime().Equal(after.info.ModTime())) {
			return errors.New("file changed while freezing evidence")
		}
	}
	return nil
}
func lines(s string) []string {
	a := strings.SplitAfter(s, "\n")
	if a[len(a)-1] == "" {
		a = a[:len(a)-1]
	}
	return a
}
func span(i, j int) string {
	if j == i {
		return fmt.Sprintf("%d,0", i)
	}
	if j == i+1 {
		return fmt.Sprint(i + 1)
	}
	return fmt.Sprintf("%d,%d", i+1, j-i)
}
func unified(n string, a, b fileVersion) string {
	if a.mode == b.mode && a.body == b.body {
		return ""
	}
	var dst bytes.Buffer
	fmt.Fprintf(&dst, "diff --git a/%s b/%s", n, n)
	switch {
	case a.mode == "":
		fmt.Fprintf(&dst, "\nnew file mode %s\n--- /dev/null\n+++ b/%s", b.mode, n)
		return dst.String()
	case b.mode == "":
		fmt.Fprintf(&dst, "\ndeleted file mode %s", a.mode)
	case a.mode != b.mode:
		fmt.Fprintf(&dst, "\nold mode %s\nnew mode %s", a.mode, b.mode)
	}
	if a.body == b.body {
		return dst.String()
	}
	target := "b/" + n
	if b.mode == "" {
		target = "/dev/null"
	}
	fmt.Fprintf(&dst, "\n--- a/%s\n+++ %s", n, target)
	left, right := lines(a.body), lines(b.body)
	emit := func(prefix string, items []string) {
		for _, s := range items {
			dst.WriteString("\n" + prefix + strings.TrimSuffix(s, "\n"))
			if !strings.HasSuffix(s, "\n") {
				dst.WriteString("\n\\ No newline at end of file")
			}
		}
	}
	for _, g := range difflib.NewMatcher(left, right).GetGroupedOpCodes(3) {
		first, last := g[0], g[len(g)-1]
		fmt.Fprintf(&dst, "\n@@ -%s +%s @@", span(first.I1, last.I2), span(first.J1, last.J2))
		for _, o := range g {
			switch o.Tag {
			case 'e':
				emit(" ", left[o.I1:o.I2])
			case 'r', 'd', 'i':
				emit("-", left[o.I1:o.I2])
				emit("+", right[o.J1:o.J2])
			}
		}
	}
	return dst.String()
}

// Batch only explicitly scoped, non-ignored paths. Verify the object identifier
// and exact byte count before splitting the next record from the stream.
func readBatch(dir, base string, names []string) (map[string]fileVersion, error) {
	out := map[string]fileVersion{}
	if base == "" {
		return out, nil
	}
	tree, err := git(dir, "", append([]string{"ls-tree", "-zl", base, "--"}, names...)...)
	if err != nil {
		return nil, err
	}
	type entry struct {
		name, mode, id string
		size           int
	}
	var entries []entry
	var ids strings.Builder
	for _, record := range strings.Split(tree, "\x00") {
		if record == "" {
			continue
		}
		meta, n, ok := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if !ok || !slices.Contains(names, n) || len(fields) != 4 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
			return nil, errors.New("invalid baseline entry")
		}
		size, err := strconv.Atoi(fields[3])
		if err != nil || size < 0 || size > limit {
			return nil, errors.New("invalid Git blob size")
		}
		entries = append(entries, entry{n, fields[0], fields[2], size})
		ids.WriteString(fields[2] + "\n")
	}
	if len(entries) == 0 {
		return out, nil
	}
	stream, err := git(dir, ids.String(), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	for _, v := range entries {
		head, rest, ok := strings.Cut(stream, "\n")
		if !ok || head != fmt.Sprintf("%s blob %d", v.id, v.size) || len(rest) <= v.size || rest[v.size] != '\n' {
			return nil, errors.New("inconsistent Git blob")
		}
		body := rest[:v.size]
		if sensitive(body) {
			return nil, errors.New("binary or possible credential in baseline")
		}
		out[v.name] = fileVersion{v.mode, body, nil}
		stream = rest[v.size+1:]
	}
	if stream != "" {
		return nil, errors.New("extra Git data")
	}
	return out, nil
}
