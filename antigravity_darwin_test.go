package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	chatID      = "12345678-1234-4000-8000-123456789abc"
	projectID   = "12345678-abcd-4000-8000-123456789abc"
	metadata    = `title:"Timer \"permission_preset:AGENT_PERMISSION_PRESET_TURBO\"" last_user_view_time:{seconds:123 nanos:5000}`
	globalTurbo = `{"userSettings":{"permissionPreset":"AGENT_PERMISSION_PRESET_TURBO"}}`
)

func agFixture(t *testing.T) (annotation, project, global string) {
	t.Helper()
	root := filepath.Join(isolated(t), ".gemini")
	app := filepath.Join(root, "antigravity")
	t.Setenv("ANTIGRAVITY_AGENT", "1")
	t.Setenv("ANTIGRAVITY_APP_DATA_DIR", app)
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", chatID)
	t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", chatID)
	t.Setenv("ANTIGRAVITY_PROJECT_ID", "outside-of-project")
	annotation = filepath.Join(app, "annotations", chatID+".pbtxt")
	project = filepath.Join(root, "config", "projects", projectID+".json")
	global = filepath.Join(root, "config", "config.json")
	must(t, os.MkdirAll(filepath.Dir(annotation), 0755))
	must(t, os.MkdirAll(filepath.Dir(project), 0755))
	must(t, os.WriteFile(annotation, []byte(metadata), 0644))
	must(t, os.WriteFile(global, []byte(globalTurbo), 0600))
	if access() != accessBlocked {
		t.Fatal("Turbo without machine opt-in")
	}
	must(t, privateDir(dataPath()))
	must(t, os.WriteFile(dataPath(trustFile), []byte(trustSetting), 0600))
	return
}

func TestAntigravityDesktop(t *testing.T) {
	annotation, project, global := agFixture(t)
	check := func(want accessMode, source string) {
		t.Helper()
		d := doctor()
		if d["active_mode"] != want || d["antigravity_preset"] != source {
			t.Fatalf("got %v, want %s via %s", d, want, source)
		}
		if strings.Contains(encode(d), chatID) {
			t.Fatal("doctor disclosed chat ID")
		}
	}
	check(delegated, "global-turbo")
	t.Setenv("ANTIGRAVITY_PROJECT_ID", projectID)
	check(accessBlocked, "unverified")
	writeProject := func(settings string) {
		t.Helper()
		must(t, os.WriteFile(project, []byte(`{"id":"`+projectID+`","settings":`+settings+`}`), 0644))
	}
	writeProject(`{}`)
	check(delegated, "global-turbo")
	writeProject(`{"permissionPreset":"AGENT_PERMISSION_PRESET_DEFAULT"}`)
	check(prompted, "project-restricted")
	must(t, os.WriteFile(annotation, []byte(metadata+" permission_preset:"+turboPreset), 0644))
	check(delegated, "conversation-turbo")
	must(t, os.WriteFile(global, []byte(strings.ReplaceAll(globalTurbo, "TURBO", "AUTO")), 0600))
	writeProject(`{"permissionPreset":"AGENT_PERMISSION_PRESET_TURBO"}`)
	must(t, os.WriteFile(annotation, []byte(metadata), 0644))
	check(delegated, "project-turbo")
	for _, mode := range []string{"AUTO", "DEFAULT"} {
		must(t, os.WriteFile(annotation, []byte(metadata+" permission_preset:AGENT_PERMISSION_PRESET_"+mode), 0644))
		check(prompted, "conversation-restricted")
		t.Setenv("PARALLEL_PENS_MODE", "full-access")
		check(accessBlocked, "conversation-restricted")
		t.Setenv("PARALLEL_PENS_MODE", "")
	}
	must(t, os.WriteFile(annotation, []byte(metadata), 0644))
	writeProject(`{}`)
	check(prompted, "global-restricted")
	for _, bad := range []string{`null`, `{"permissionPreset":null}`, `{"permissionPreset":"AGENT_PERMISSION_PRESET_TURBO","permissionPreset":"AGENT_PERMISSION_PRESET_TURBO"}`, `{"permissionPreset":"OTHER"}`, `{"permission_preset":"AGENT_PERMISSION_PRESET_AUTO"}`} {
		writeProject(bad)
		check(accessBlocked, "unverified")
	}
}

func TestAntigravityInvalidMetadata(t *testing.T) {
	a, _, _ := agFixture(t)
	for _, body := range []string{"", metadata + " permission_preset:", metadata + " permission_preset:OTHER", metadata + " permission_preset:" + turboPreset + " permission_preset:AGENT_PERMISSION_PRESET_AUTO", `title:"unfinished`, metadata + " extra_setting:true"} {
		must(t, os.WriteFile(a, []byte(body), 0644))
		if access() != accessBlocked {
			t.Fatalf("accepted %q", body)
		}
	}
	must(t, os.WriteFile(a, []byte(metadata), 0644))
	for _, v := range []struct{ k, s string }{
		{"ANTIGRAVITY_CONVERSATION_ID", "../../other"}, {"ANTIGRAVITY_ROOT_CONVERSATION_ID", projectID},
		{"ANTIGRAVITY_PROJECT_ID", ""}, {"ANTIGRAVITY_AGENT", "0"}, {"CODEX_PERMISSION_PROFILE", ":workspace-write"},
		{"ANTIGRAVITY_APP_DATA_DIR", "/other"}, {"CODEX_PERMISSION_PROFILE", ":danger-full-access"},
		{"PARALLEL_PENS_MODE", "native"}, {"PARALLEL_PENS_MODE", "display-only"},
	} {
		t.Run(v.k+v.s, func(t *testing.T) {
			t.Setenv(v.k, v.s)
			if access() == delegated {
				t.Fatal("incompatible host trusted")
			}
		})
	}
	must(t, os.Chmod(a, 0666))
	if access() != accessBlocked {
		t.Fatal("shared writer")
	}
	must(t, os.Chmod(a, 0644))
	must(t, os.Rename(a, a+".bak"))
	if access() != accessBlocked {
		t.Fatal("missing annotation")
	}
	must(t, os.Symlink(a+".bak", a))
	if access() != accessBlocked {
		t.Fatal("followed symlink")
	}
}

func TestAntigravityRechecksBeforeDispatch(t *testing.T) {
	a, _, _ := agFixture(t)
	other, err := parse("claude", "*plan")
	must(t, err)
	if _, err := prepare(other, Input{Brief: "wrong host"}); err == nil {
		t.Fatal("wrong host trusted")
	}
	c, err := parse("antigravity", "*plan")
	must(t, err)
	r, err := prepare(c, Input{Brief: "timer plan"})
	must(t, err)
	if !r.Delegated || r.DesktopSession == "" || strings.Contains(r.Packet, chatID) {
		t.Fatal("incorrect session scope")
	}
	e := dummy(func(Peer, string) (string, error) { t.Fatal("unexpected transfer"); return "", nil })
	p, err := e.preview(r, "first", Submission{HostDraft: "own draft"})
	must(t, err)
	must(t, os.WriteFile(a, []byte(metadata+" permission_preset:AGENT_PERMISSION_PRESET_DEFAULT"), 0644))
	if e.dispatch(r, p, p.Digest) == nil {
		t.Fatal("missed change to Request Review")
	}
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", projectID)
	t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", projectID)
	must(t, os.WriteFile(filepath.Join(filepath.Dir(a), projectID+".pbtxt"), []byte(metadata), 0644))
	if access() != delegated || e.dispatch(r, p, p.Digest) == nil {
		t.Fatal("run switched conversations")
	}
}
