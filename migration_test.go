package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLegacyServices(t *testing.T) {
	dir := isolated(t)
	exe := filepath.Join(dir, "bin", "python3.12")
	plan := legacyStanza("plan", exe, filepath.Join(codexHome(), "cross-model-planner"))
	review := legacyStanza("review", exe, filepath.Join(codexHome(), "parallel-pens-review", strings.Repeat("c", 64)))
	prefix := "# keep this\n[mcp_servers.other]\ncommand = \"preserve\"\n"
	cfg := prefix + plan + "\n" + review + "\n"
	for _, nl := range []string{"\n", "\r\n"} {
		text := strings.ReplaceAll(cfg, "\n", nl)
		if _, err := retireService(text, "plan", false); err == nil {
			t.Fatal("implicit migration")
		}
		got, err := retireService(text, "plan", true)
		must(t, err)
		if got != strings.Replace(text, strings.ReplaceAll(plan, "\n", nl), "", 1) {
			t.Fatal("changed neighboring configuration")
		}
		got, err = retireService(got, "review", true)
		must(t, err)
		if got != strings.ReplaceAll(prefix+"\n\n", "\n", nl) {
			t.Fatal("unexpected remainder", got)
		}
	}
	for _, bad := range []string{
		strings.Replace(cfg, "1200", "1000", 1),
		strings.Replace(cfg, "planner.py", "custom.py", 1),
		strings.Replace(cfg, "prompt", "always", 1),
		strings.Replace(cfg, "# BEGIN", "custom = true\n# BEGIN", 1),
		strings.ReplaceAll(cfg, "cross-model-planner", "elsewhere"),
	} {
		if _, err := retireService(bad, "plan", true); err == nil {
			t.Fatal("discarded customized table")
		}
	}
	if _, err := retirePlannerRule(plannerStart + "\ncustom\n" + plannerEnd); err == nil {
		t.Fatal("discarded customized rule")
	}
}

func TestCLIConflictIsAtomic(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix command link")
	}
	dir := isolated(t)
	path := filepath.Join(dir, ".local", "bin", "parallel-pens")
	must(t, os.MkdirAll(filepath.Dir(path), 0700))
	must(t, os.WriteFile(path, []byte("custom"), 0600))
	if _, err := manage("install", []string{"codex", "--link"}); err == nil {
		t.Fatal("overwrote existing command")
	}
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != "custom" {
		t.Fatal("command changed")
	}
	if _, err = os.Stat(filepath.Join(codexHome(), "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("partially installed")
	}
}

func TestNativeRounds(t *testing.T) {
	for _, mode := range []string{"plan", "review"} {
		t.Run(mode, func(t *testing.T) {
			isolated(t)
			var calls atomic.Int32
			s := server{mode, map[string]pending{}, dummy(func(p Peer, msg string) (string, error) {
				if strings.Contains(msg, "private reasoning") {
					t.Error("draft disclosed")
				}
				calls.Add(1)
				return "fixture answer", nil
			})}
			args := map[string]string{"host_draft": "private reasoning"}
			if mode == "plan" {
				args["brief"] = "Check the synthetic timer"
			} else {
				r := newRun(t, "*review max discuss")
				args["run_id"] = r.ID
				args["packet_sha256"] = r.Hash
				args["packet_bytes"] = fmt.Sprint(len(r.Packet))
			}
			if _, e := s.call("prepare_"+mode, args); e != nil {
				t.Fatal(e)
			}
			var ticket string
			for key := range s.active {
				ticket = key
			}
			for i := 0; i < 2; i++ {
				p := s.active[ticket]
				if len(p.Preview.Calls) != 2 || calls.Load() != int32(i*2) {
					t.Fatal("unexpected preview or premature call")
				}
				grant := map[string]string{"ticket": ticket, "approval_sha256": p.Preview.Digest}
				v, e := s.call("send_once", grant)
				must(t, e)
				if !strings.Contains(encode(v), "fixture answer") {
					t.Fatal("missing result")
				}
				if _, e = s.call("send_once", grant); e == nil {
					t.Fatal("replay")
				}
				_, e = s.call("prepare_discussion", map[string]string{"ticket": ticket, "claim": "Does pause affect the deadline?"})
				if (e != nil) != (i == 1) {
					t.Fatal("discussion count", e)
				}
			}
			_, e := s.call("finish", map[string]string{"ticket": ticket})
			must(t, e)
			if calls.Load() != 4 || len(s.active) != 0 {
				t.Fatal("unexpected dispatch or leaked session")
			}
		})
	}
}

func TestFullAccessWithoutOptIn(t *testing.T) {
	isolated(t)
	t.Setenv("PARALLEL_PENS_MODE", "full-access")
	if desktopConfirm("Transfer", "empty", false) == nil || confirm("Transfer") == nil {
		t.Fatal("accepted local confirmation")
	}
	if _, err := cli([]string{"prepare", "--host", "codex", "--shortcut", "*review", "--desktop"}); err == nil {
		t.Fatal("read project")
	}
	for _, mode := range []string{"plan", "review"} {
		s := server{mode, map[string]pending{}, dummy(func(Peer, string) (string, error) { t.Fatal("dispatched"); return "", nil })}
		if _, err := s.call("send_once", map[string]string{"ticket": token(), "approval_sha256": strings.Repeat("0", 64)}); err == nil {
			t.Fatal("self approval")
		}
	}
}

func TestRefusalSurvivesRestart(t *testing.T) {
	isolated(t)
	e := dummy(func(p Peer, msg string) (string, error) { t.Fatal("unexpected dispatch"); return "", nil })
	r := newRun(t, "*review")
	in := Submission{HostDraft: "private"}
	p, err := e.preview(r, "first", in)
	must(t, err)
	must(t, r.block(p))
	resumed, done, err := openRun(r.ID)
	must(t, err)
	defer done()
	if resumed.FirstTask != r.FirstTask || !strings.Contains(resumed.FirstTask, guidance) {
		t.Fatal("questions changed")
	}
	later, err := e.preview(resumed, "first", in)
	must(t, err)
	if len(later.Calls) != 0 || !strings.Contains(encode(resumed.redacted()), "blocked") || e.dispatch(resumed, p, p.Digest) == nil {
		t.Fatal("denied request retried")
	}
}

func TestCodexPreferencesPreserved(t *testing.T) {
	dir := isolated(t)
	old := "name = \"original\"\n"
	plan := legacyStanza("plan", filepath.Join(dir, "python3"), filepath.Join(codexHome(), "cross-model-planner"))
	review := legacyStanza("review", filepath.Join(dir, "python3"), filepath.Join(codexHome(), "parallel-pens-review", strings.Repeat("a", 64)))
	text := old + plan + "\n\n" + review + "\n"
	updated := text
	for _, mode := range []string{"plan", "review"} {
		var err error
		updated, err = retireService(updated, mode, true)
		must(t, err)
		updated, err = appendService(updated, mode, "/test", false)
		must(t, err)
	}
	expected := Node{"file", updated, 0600}
	live := Node{"file", strings.Replace(updated, "original", "later", 1), 0600}
	orig := Node{"file", text, 0600}
	restored, ok := configPreamble(expected, live, orig)
	if !ok || restored.Body != strings.Replace(text, "original", "later", 1) {
		t.Fatal("lost later preference")
	}
	live.Body = strings.Replace(live.Body, "prompt", "always", 1)
	if _, ok = configPreamble(expected, live, orig); ok {
		t.Fatal("accepted a changed service")
	}
}

func TestPinnedReviewRejectsChangedInstructions(t *testing.T) {
	isolated(t)
	r := newRun(t, "*review max discuss")
	r.FirstTask = "Unexpected instructions"
	must(t, r.save())
	s := server{"review", map[string]pending{}, dummy(func(Peer, string) (string, error) { t.Fatal("dispatched"); return "", nil })}
	_, err := s.call("prepare_review", map[string]string{"run_id": r.ID, "packet_sha256": r.Hash, "packet_bytes": fmt.Sprint(len(r.Packet)), "host_draft": "separate"})
	if err == nil || !strings.Contains(err.Error(), "instructions") {
		t.Fatal("changed questions accepted", err)
	}
}
