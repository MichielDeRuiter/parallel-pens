package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFullAccessPolicy(t *testing.T) {
	isolated(t)
	t.Setenv("CODEX_PERMISSION_PROFILE", ":danger-full-access")
	if !displayOnly() {
		t.Fatal("profile alone granted trust")
	}
	if _, e := manage("install", []string{"codex", "--trust-full-access", "--disable-full-access"}); e == nil {
		t.Fatal("ambiguous policy")
	}
	_, err := manage("install", []string{"codex", "--trust-full-access"})
	must(t, err)
	for _, c := range []struct {
		profile, mode string
		want          accessMode
	}{
		{":danger-full-access", "", delegated},
		{":danger-full-access", "native", prompted},
		{":danger-full-access", "display-only", accessBlocked},
		{"", "", prompted},
		{"", "full-access", delegated},
		{"", "typo", accessBlocked},
		{":workspace-write", "", prompted},
		{":workspace-write", "full-access", accessBlocked},
		{":read-only", "full-access", accessBlocked},
	} {
		t.Setenv("CODEX_PERMISSION_PROFILE", c.profile)
		t.Setenv("PARALLEL_PENS_MODE", c.mode)
		if got := access(); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
	t.Setenv("CODEX_PERMISSION_PROFILE", "")
	_, err = manage("update", []string{"--disable-full-access"})
	must(t, err)
	if !displayOnly() {
		t.Fatal("revocation did not take effect")
	}
	_, err = manage("rollback", nil)
	must(t, err)
	if access() != delegated {
		t.Fatal("rollback failed")
	}
	_, err = manage("uninstall", nil)
	must(t, err)
	if !displayOnly() {
		t.Fatal("trust survived uninstall")
	}
	must(t, os.WriteFile(dataPath(trustFile), []byte("bad policy"), 0600))
	if !displayOnly() {
		t.Fatal("invalid policy allowed")
	}
	if _, err = manage("install", []string{"codex", "--trust-full-access"}); err == nil {
		t.Fatal("overwrote external file")
	}
}

func TestRunCannotChangeAuthority(t *testing.T) {
	isolated(t)
	e := dummy(func(Peer, string) (string, error) { t.Error("unauthorized call"); return "", nil })
	r := newRun(t, "*plan")
	first := Submission{HostDraft: "an independent draft"}
	p, err := e.preview(r, "first", first)
	must(t, err)
	_, err = manage("install", []string{"codex", "--trust-full-access"})
	must(t, err)
	t.Setenv("PARALLEL_PENS_MODE", "full-access")
	if _, err = e.preview(r, "first", first); err == nil || e.dispatch(r, p, p.Digest) == nil {
		t.Fatal("escalated a native run")
	}
	r = newRun(t, "*review")
	p, err = e.preview(r, "first", first)
	must(t, err)
	if !r.Delegated {
		t.Fatal("not delegated")
	}
	if e.dispatch(r, p, "bad") == nil {
		t.Fatal("missing digest check")
	}
	_, err = manage("update", []string{"--disable-full-access"})
	must(t, err)
	if e.dispatch(r, p, p.Digest) == nil {
		t.Fatal("used revoked trust")
	}
	t.Setenv("PARALLEL_PENS_MODE", "native")
	if e.dispatch(r, p, p.Digest) == nil {
		t.Fatal("changed authorization mode mid-run")
	}
}

func TestTrustedHosts(t *testing.T) {
	isolated(t)
	_, err := manage("install", []string{"claude", "--trust-full-access"})
	must(t, err)
	t.Setenv("PARALLEL_PENS_MODE", "full-access")
	var count atomic.Int32
	e := dummy(func(p Peer, msg string) (string, error) { count.Add(1); return "fixture", nil })
	for _, host := range hosts {
		for _, mode := range []string{"plan", "review"} {
			c, err := parse(host, "*"+mode)
			must(t, err)
			in := Input{Brief: "timer"}
			if mode == "review" {
				body := "fictional design"
				in.Artifact = &body
			}
			r, err := prepare(c, in)
			must(t, err)
			inDraft := Submission{HostDraft: "independent"}
			runStage(t, e, r, "first", inDraft)
			runStage(t, e, r, "first", inDraft)
		}
	}
	if count.Load() != 12 {
		t.Fatalf("expected 12 fixture calls, got %d", count.Load())
	}
}

// Exercise the installed executable without a TTY, only two local fixture
// clients, with the real Codex Full access signal. Never select Codex as a
// peer here because its desktop executable may exist outside the test home.
func TestUnattendedFullAccess(t *testing.T) {
	program := os.Getenv("PENS_TEST_BINARY")
	if program == "" {
		program = filepath.Join(t.TempDir(), "parallel-pens"+suffix)
		if out, e := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); e != nil {
			t.Fatalf("%s %v", out, e)
		}
	}
	gitPath, _ := exec.LookPath("git")
	dir := isolated(t)
	t.Chdir(dir)
	files := runtime.GOOS != "windows" && gitPath != ""
	if files {
		_, err := git(dir, "", "init", "-q")
		must(t, err)
		must(t, os.WriteFile("timer.go", []byte("design a sample timer"), 0600))
	}
	fixtureClients(t, dir)
	if files {
		must(t, os.Symlink(gitPath, filepath.Join(dir, ".local", "bin", "git")))
	}
	t.Setenv("CODEX_PERMISSION_PROFILE", ":danger-full-access")
	call := func(in string, args ...string) Object {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Stdin = strings.NewReader(in)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s %v", args, out, err)
		}
		var result Object
		must(t, json.Unmarshal(out, &result))
		return result
	}
	program = str(call("", "install", "codex")["executable"])
	if call("", "doctor")["active_mode"] != "display-only" {
		t.Fatal("opt-in required")
	}
	call("", "update", "--trust-full-access")
	if call("", "update", "--trust-full-access")["changes"] != float64(0) {
		t.Fatal("repeated update")
	}
	if call("", "doctor")["active_mode"] != "trusted-full-access" {
		t.Fatal("profile missed")
	}
	for _, mode := range []string{"plan", "review"} {
		in := Object{"brief": "design a sample timer"}
		if mode == "review" {
			if files {
				in["files"] = []string{"timer.go"}
			} else {
				in["artifact"] = "timer design"
			}
		}
		r := call(encode(in), "prepare", "--summary", "--host", "codex", "--shortcut", "*"+mode+" max discuss")
		if r["trusted_full_access"] != true {
			t.Fatal("untrusted run")
		}
		id := str(r["run"])
		first := encode(Object{"host_draft": "local opinion"})
		out := call(first, "first", "--run", id)
		if out["partial"] != false || !strings.Contains(encode(out), "fixture A") || !strings.Contains(encode(out), "fixture B") {
			t.Fatal(out)
		}
		if encode(out) != encode(call(first, "first", "--run", id)) {
			t.Fatal("changed receipts after replay")
		}
		call("", "finish", "--run", id)
	}
	call("", "update", "--disable-full-access")
	if call("", "doctor")["active_mode"] != "display-only" {
		t.Fatal("trust survived revocation")
	}
}

func TestPendingTrustAndBlockedMode(t *testing.T) {
	isolated(t)
	t.Setenv("CODEX_PERMISSION_PROFILE", ":danger-full-access")
	_, err := manage("install", []string{"codex", "--trust-full-access"})
	must(t, err)
	must(t, save(dataPath("pending.json"), Object{}))
	if !displayOnly() {
		t.Fatal("incomplete trust update")
	}
	if _, err := cli([]string{"benchmarks", "planning"}); err == nil {
		t.Fatal("blocked benchmark lookup")
	}
	if _, err := cli([]string{"parse", "--host", "codex", "--shortcut", "*plan"}); err != nil {
		t.Fatal(err)
	}
}
