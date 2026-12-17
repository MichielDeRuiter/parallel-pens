package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStagedUpgradeAndRollback(t *testing.T) {
	dir := isolated(t)
	original := "existing user instructions\n"
	f := filepath.Join(codexHome(), "AGENTS.md")
	must(t, os.MkdirAll(codexHome(), 0700))
	must(t, os.WriteFile(f, []byte(original), 0600))
	_, err := manage("install", []string{"codex"})
	must(t, err)
	_, err = manage("update", []string{"claude"})
	must(t, err)
	_, err = manage("rollback", nil)
	must(t, err)
	if _, err := os.Stat(filepath.Join(dir, ".claude", "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatal("stale rule")
	}
	state, err := manage("install", nil)
	must(t, err)
	if state["changes"] != 0 {
		t.Fatal("state was not restored")
	}
	_, err = manage("uninstall", nil)
	must(t, err)
	text, err := os.ReadFile(f)
	must(t, err)
	if string(text) != original {
		t.Fatal("did not preserve previous rules")
	}
}
func TestMigration(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("legacy installer used Unix symlinks")
	}
	root, err := filepath.Abs("testdata/legacy-skill.txt")
	must(t, err)
	if _, err = os.Stat(root); err != nil {
		t.Skip("no migration fixture in clean installation")
	}
	dir := isolated(t)
	path := filepath.Join(dir, skillDirs["codex"], "cross-model")
	must(t, os.MkdirAll(filepath.Dir(path), 0700))
	b, err := os.ReadFile(root)
	must(t, err)
	root = t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "SKILL.md"), b, 0600))
	must(t, os.Symlink(root, path))
	if _, err := manage("install", []string{"codex"}); err == nil {
		t.Fatal("migration without opt-in")
	}
	_, err = manage("install", []string{"codex", "--migrate"})
	must(t, err)
	link, err := os.Readlink(path)
	must(t, err)
	if link == root {
		t.Fatal("unchanged skill")
	}
	_, err = manage("rollback", nil)
	must(t, err)
	link, err = os.Readlink(path)
	must(t, err)
	if link != root {
		t.Fatal("incorrect migration rollback")
	}
}
func TestReviewCompaction(t *testing.T) {
	text := strings.Repeat("x := \"hello\"\n", 90)
	a := fileVersion{mode: "100644", body: text + "old\n" + text}
	b := fileVersion{mode: "100644", body: text + "new\n" + text}
	e := Evidence{Brief: "Check this", Tree: "tree", Diff: unified("file.go", a, b), Order: []string{"file.go"}, Source: map[string]string{"file.go": b.body}}
	r := Run{Evidence: e, Packet: e.packet()}
	inline := r.render()
	if !strings.Contains(inline, "+new") || !strings.Contains(inline, "-old") || strings.Count(inline, "hello") != 180 || len(inline) >= len(r.Packet) {
		t.Fatal("lossy or missing compaction")
	}
	r.Evidence.Diff = strings.Replace(e.Diff, "+new", "+different", 1)
	if r.render() != r.Packet {
		t.Fatal("mismatched hunk should preserve canonical packet")
	}
}
func TestJournalOnRealClientTermination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX process fixture")
	}
	dir := isolated(t)
	path := filepath.Join(dir, "client")
	must(t, os.WriteFile(path, []byte("#!/bin/sh\nread -r message\nprintf '%s' received > marker\nexec sleep 30\n"), 0700))
	var calls atomic.Int32
	e := dummy(func(p Peer, msg string) (string, error) {
		calls.Add(1)
		if p.Tool == "claude" {
			return "complete", nil
		}
		return clientRun(dir, path, msg, 600*time.Millisecond)
	})
	r := newRun(t, "*plan")
	first := Submission{HostDraft: "frozen"}
	runStage(t, e, r, "first", first)
	if _, err := os.Stat(filepath.Join(dir, "marker")); err != nil {
		t.Fatal("fixture never saw prompt")
	}
	recovered, unlock, err := openRun(r.ID)
	must(t, err)
	defer unlock()
	reply := encode(runStage(t, e, recovered, "first", first))
	if calls.Load() != 2 || !strings.Contains(reply, "unknown") || !strings.Contains(reply, "complete") {
		t.Fatal("lost receipt or repeated delivery", reply)
	}
}
func TestRetryOnlyUnsent(t *testing.T) {
	isolated(t)
	var calls atomic.Int32
	e := dummy(func(Peer, string) (string, error) { calls.Add(1); return "ok", nil })
	r := newRun(t, "*plan")
	e.resolve = func(p Peer, c Choice) (Peer, error) {
		if p.Tool == "claude" {
			return p, errors.New("client missing")
		}
		return fakeModel(p, c)
	}
	first := Submission{HostDraft: "frozen"}
	runStage(t, e, r, "first", first)
	if calls.Load() != 1 {
		t.Fatal("unexpected sends")
	}
	e.resolve = fakeModel
	p, err := e.preview(r, "first", first)
	must(t, err)
	if len(p.Calls) != 1 || p.Calls[0].Peer.Tool != "claude" {
		t.Fatal("wrong recipient")
	}
	must(t, e.dispatch(r, p, p.Digest))
	if calls.Load() != 2 {
		t.Fatal("missing retry")
	}
}
func TestExpiredPreviewAndDeniedPolicy(t *testing.T) {
	isolated(t)
	e := dummy(func(Peer, string) (string, error) { t.Error("unauthorized call"); return "", nil })
	r := newRun(t, "*plan max")
	p, err := e.preview(r, "first", Submission{HostDraft: "mine"})
	must(t, err)
	orig := now
	defer func() { now = orig }()
	now = func() time.Time { return p.Expires }
	if e.dispatch(r, p, p.Digest) == nil {
		t.Fatal("expired")
	}
	now = orig
	t.Setenv("PARALLEL_PENS_MODE", "full-access")
	if e.dispatch(r, p, p.Digest) == nil {
		t.Fatal("managed denial")
	}
}
func TestCatalogRefreshAndChoice(t *testing.T) {
	isolated(t)
	fixtureClients(t, home())
	p := Peer{Family: "neon", Tool: "antigravity", Effort: "xhigh"}
	a, e := resolve(p, Choice{Family: "other", Evidence: "test"})
	must(t, e)
	if a.Model != "gemini-4-neon-xhigh" || a.Selection == "" {
		t.Fatal(a)
	}
	if _, err := selectModel(Peer{Family: "astra", Effort: "xhigh", Tool: "codex"}, map[string][]string{"gpt-6-astra": {"medium"}}); err == nil {
		t.Fatal("wrong effort")
	}
}
func TestPublishers(t *testing.T) {
	get := func(url string) (string, error) {
		switch {
		case url == "https://livebench.ai":
			return `<script src="./static/js/main.abc.js">`, nil
		case strings.HasSuffix(url, ".js"):
			return `"20261211", "model-x":{effort:"high"}`, nil
		case strings.HasSuffix(url, ".csv"):
			return "model,coding,reasoning\nmodel-x,12,19\n", nil
		case strings.Contains(url, "/filter?"):
			return `{"rows":[{"row":{"category":"coding","model_name":"model-y","rating":99}}]}`, nil
		default:
			return `{"rows":[{"row":{"category":"overall","model_name":"model-z","rating":95}}]}`, nil
		}
	}
	for _, name := range []string{"LiveBench", "Arena", "Arena-coding"} {
		f, err := readFeed(name, get)
		must(t, err)
		if len(f.Rows) != 1 {
			t.Fatal(f)
		}
		if name == "LiveBench" && f.Rows[0]["effort"] != "high" {
			t.Fatal(f)
		}
	}
}
