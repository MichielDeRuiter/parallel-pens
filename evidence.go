package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Check struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Covers string `json:"covers"`
}
type Choice struct {
	Family   string `json:"family"`
	Evidence string `json:"evidence"`
}
type Input struct {
	Brief    string            `json:"brief"`
	Artifact *string           `json:"artifact,omitempty"`
	Files    []string          `json:"files,omitempty"`
	Dirs     []string          `json:"source_dirs,omitempty"`
	Base     string            `json:"base,omitempty"`
	Checks   []Check           `json:"checks,omitempty"`
	Rubric   Scores            `json:"rubric,omitempty"`
	Auto     map[string]Choice `json:"auto_choices,omitempty"`
}
type Evidence struct {
	Brief    string            `json:"brief"`
	Checks   []Check           `json:"checks,omitempty"`
	Rubric   Scores            `json:"rubric,omitempty"`
	Artifact *string           `json:"artifact,omitempty"`
	Tree     string            `json:"base_tree,omitempty"`
	Diff     string            `json:"diff,omitempty"`
	Source   map[string]string `json:"source,omitempty"`
	Order    []string          `json:"-"`
}

var credential = regexp.MustCompile(`(?i)\bauthorization["']?\s*:\s*["']?(?:basic|bearer)[ \t]+[a-z0-9._~+/-]+|-----BEGIN [A-Z ]*PRIVATE KEY-----|(?:AKIA|ASIA)[A-Z0-9]{16}|(?:gh[pousr]_|github_pat_|sk-(?:proj-)?)[\w-]{20,}|(?:password|secret|api[_-]?key|access[_-]?token)["']?\s*[:=]\s*["'][^"'\s]{12,}`)
var bearer = regexp.MustCompile(`(?i)\bbearer[ \t]+([a-z0-9._~+/-]+)`)
var tokenChars = regexp.MustCompile(`(?i)[0-9_~+/-]|\.[a-z0-9]`)
var checkSecret = regexp.MustCompile(`(?i)(?:password|passwd|secret|api[_-]?key|token|authorization|bearer)["']?\s*[:=]\s*[^:\s]`)
var checkName = regexp.MustCompile(`^[\pL\pN_][\pL\pN_.:\[\], -]{0,95}$`)
var compound = regexp.MustCompile(`(?i)\b(?:I/O|read/write|pass/fail|in/out|input/output|and/or|N/A|client/server|true/false|yes/no)\b`)

func sensitive(s string) bool {
	if !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 || credential.MatchString(s) {
		return true
	}
	for _, m := range bearer.FindAllStringSubmatch(s, -1) {
		t := strings.TrimRight(m[1], ".")
		if len(t) >= 12 && (len(t) >= 20 || tokenChars.MatchString(t)) {
			return true
		}
	}
	return false
}
func screen(x any) error {
	d := json.NewDecoder(strings.NewReader(encode(x)))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if s, ok := tok.(string); ok && sensitive(s) {
			return errors.New("binary or possible credential in material")
		}
	}
}
func checks(list []Check) error {
	if len(list) > 5 {
		return errors.New("up to five checks")
	}
	for _, c := range list {
		line := c.Covers
		for _, pair := range compound.FindAllStringIndex(line, -1) {
			if pair[0] > 0 && strings.ContainsRune("./-", rune(line[pair[0]-1])) || pair[1] < len(line) && strings.ContainsRune("/-", rune(line[pair[1]])) || pair[1]+1 < len(line) && line[pair[1]] == '.' && unicode.IsLetter(rune(line[pair[1]+1])) {
				return errors.New("path in check")
			}
		}
		simple := compound.ReplaceAllString(line, " ")
		if !checkName.MatchString(c.Name) || (c.Result != "pass" && c.Result != "fail") || checkSecret.MatchString(c.Name+" "+line) || !nonempty(line) || utf8.RuneCountInString(line) > 240 || strings.IndexFunc(line, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 || strings.ContainsAny(simple, "/\\") {
			return errors.New("invalid check summary")
		}
		for i, ch := range simple {
			if ch == '=' && (i == 0 || !strings.ContainsRune("=!<>", rune(simple[i-1]))) && (i+1 == len(simple) || simple[i+1] != '=') {
				return errors.New("assignment in check")
			}
		}
	}
	return nil
}

// The wire digest covers Python-compatible UTF-8 JSON, including whitespace,
// insertion order, and non-ASCII characters. Preserve the exact bytes on disk.
func spaced(v any) string {
	var raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	var out strings.Builder
	quoted, escaped := false, false
	for _, b := range bytes.TrimSpace(raw.Bytes()) {
		out.WriteByte(b)
		if escaped {
			escaped = false
			continue
		}
		if b == '\\' {
			escaped = true
		}
		if b == '"' {
			quoted = !quoted
		}
		if !quoted && (b == ',' || b == ':') {
			out.WriteByte(' ')
		}
	}
	return out.String()
}
func (e Evidence) packet() string {
	parts := []string{}
	add := func(k string, v any) { parts = append(parts, spaced(k)+": "+spaced(v)) }
	add("brief", e.Brief)
	if e.Checks != nil {
		add("checks", e.Checks)
	}
	if e.Rubric != nil {
		add("rubric", e.Rubric)
	}
	if e.Artifact != nil {
		add("artifact", *e.Artifact)
	}
	if e.Source != nil {
		if e.Tree == "" {
			add("base_tree", nil)
		} else {
			add("base_tree", e.Tree)
		}
		add("diff", e.Diff)
		src := []string{}
		for _, name := range e.Order {
			if text, ok := e.Source[name]; ok {
				src = append(src, spaced(name)+": "+spaced(text))
			}
		}
		parts = append(parts, `"source": {`+strings.Join(src, ", ")+"}")
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
func prepareEvidence(c *Command, in Input) (string, error) {
	if !nonempty(in.Brief) || in.Artifact != nil && !nonempty(*in.Artifact) {
		return "", errors.New("missing brief or empty artifact")
	}
	if c.Mode == "plan" && (in.Artifact != nil || in.Files != nil || in.Checks != nil) {
		return "", errors.New("planning accepts sanitized text only")
	}
	if c.Mode == "review" && in.Artifact == nil && len(in.Files) == 0 {
		return "", errors.New("review needs an artifact or explicit files")
	}
	if len(in.Files) == 0 && (in.Base != "" || in.Dirs != nil) {
		return "", errors.New("files required for Git scope")
	}
	if err := checks(in.Checks); err != nil {
		return "", err
	}
	if c.has("table") && !validRubric(in.Rubric) || !c.has("table") && in.Rubric != nil {
		return "", errors.New("table requires positive weights totaling 100")
	}
	if len(in.Auto) > 0 && !c.has("auto") {
		return "", errors.New("auto choices require auto")
	}
	if err := screen(in); err != nil {
		return "", err
	}
	e := Evidence{Brief: in.Brief, Checks: in.Checks, Rubric: in.Rubric, Artifact: in.Artifact}
	if in.Files != nil {
		if err := snapshot(&e, in); err != nil {
			return "", err
		}
	}
	packet := e.packet()
	if len(packet) > limit {
		return "", fmt.Errorf("packet exceeds %d bytes", limit)
	}
	if err := screen(e); err != nil {
		return "", err
	}
	return packet, nil
}
func scope(packet string) Object {
	var e Evidence
	_ = json.Unmarshal([]byte(packet), &e)
	names := []string{}
	for n := range e.Source {
		names = append(names, n)
	}
	sort.Strings(names)
	changes := slices.DeleteFunc(strings.Split(e.Diff, "\n"), func(s string) bool { return !strings.HasPrefix(s, "diff --git ") })
	return Object{"packet_bytes": len(packet), "files": names, "base_tree": e.Tree, "checks": e.Checks, "changes": changes}
}
