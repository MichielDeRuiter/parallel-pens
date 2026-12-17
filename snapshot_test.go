package main

import (
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
)

// Frozen outputs from the original runner at 624f6b1, generated before retirement.
func TestFrozenReference(t *testing.T) {
	out, err := os.ReadFile("testdata/baseline.json")
	must(t, err)
	dir := isolated(t)
	t.Chdir(dir)
	run := func(args ...string) string { s, e := git(dir, "", args...); must(t, e); return strings.TrimSpace(s) }
	run("init", "-q", "--object-format=sha1")
	run("config", "core.autocrlf", "false")
	must(t, os.Mkdir("app", 0700))
	write := func(p, body string) { must(t, os.WriteFile(p, []byte(body), 0600)) }
	write("app/f.py", "one\r\nbefore\n")
	write("app/caller.py", "unchanged\n")
	write("app/remove.py", "old\n")
	run("add", "app")
	tree := run("write-tree")
	write("app/f.py", "one\r\nafter <é> &")
	must(t, os.Remove("app/remove.py"))
	write("added.go", "tested")
	var ref struct {
		Commands []struct {
			Host, Message string
			Expected      *Command
		}
		Packet   string
		Request  Input
		Rubric   Scores
		Votes    []Scores
		Weighted []float64
	}
	must(t, json.Unmarshal(out, &ref))
	if len(ref.Commands) != 120 || len(ref.Votes) != 12 || len(ref.Weighted) != 12 || tree != ref.Request.Base {
		t.Fatal("incomplete fixture or changed base tree", tree)
	}
	for _, sample := range ref.Commands {
		c, err := parse(sample.Host, sample.Message)
		if (err == nil) != (sample.Expected != nil) || err == nil && (encode(c.Peers) != encode(sample.Expected.Peers) || encode(c.Flags) != encode(sample.Expected.Flags) || c.Mode != sample.Expected.Mode) {
			t.Errorf("mismatch for %s %s: %v %v", sample.Host, sample.Message, c, err)
		}
	}
	c, err := parse("codex", "*review")
	must(t, err)
	packet, err := prepareEvidence(&c, ref.Request)
	must(t, err)
	if packet != ref.Packet {
		t.Fatalf("Go %q\nPython %q", packet, ref.Packet)
	}
	for i, s := range ref.Votes {
		v, ok := weighted(ref.Rubric, s)
		if !ok || v != ref.Weighted[i] {
			t.Fatal("weighted average mismatch")
		}
	}
	t.Logf("%d shortcut cases, %d seeded votes, Git packet sha256 %s", len(ref.Commands), len(ref.Votes), hash([]byte(packet)))
}
func TestSnapshotScope(t *testing.T) {
	dir := isolated(t)
	t.Chdir(dir)
	run := func(args ...string) string { s, e := git(dir, "", args...); must(t, e); return strings.TrimSpace(s) }
	run("init", "-q")
	write := func(p, body string) { must(t, os.WriteFile(p, []byte(body), 0600)) }
	write("base.go", "before\n")
	write("caller.go", "unchanged\n")
	write("dropped.py", "bye\n")
	run("add", "base.go", "caller.go", "dropped.py")
	base := run("write-tree")
	write("base.go", "after")
	write("new.go", "scope")
	write(".gitignore", "ignored.go\n")
	write("ignored.go", "ignore")
	write("secret.go", "nope")
	write("unsafe.go", "api_key = \"samplelongcredentialhere\"")
	must(t, os.Remove("dropped.py"))
	c, err := parse("codex", "*review")
	must(t, err)
	input := Input{Brief: "inspect", Files: []string{"base.go", "new.go"}, Dirs: []string{"."}, Base: base}
	packet, err := prepareEvidence(&c, input)
	must(t, err)
	for _, want := range []string{"deleted file mode", "No newline at end", "caller.go", "scope", "new file mode"} {
		if !strings.Contains(packet, want) {
			t.Error(want)
		}
	}
	if strings.Count(packet, "scope") != 1 {
		t.Error("duplicate addition")
	}
	if runtime.GOOS != "windows" {
		must(t, os.Symlink("base.go", "link.go"))
	}
	for _, name := range []string{"../base.go", "/base.go", "link.go", ".git/config", "secret.go", "unsafe.go", "ignored.go", "./base.go", "x//y", "missing.go"} {
		if _, err := prepareEvidence(&c, Input{Brief: "check", Files: []string{name}, Base: base}); err == nil {
			t.Fatal("included", name)
		}
	}
}
