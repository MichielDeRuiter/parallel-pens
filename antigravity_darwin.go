package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Antigravity Desktop 2.41 stores a conversation override separately from
// the project and user defaults. Consult only settings for this invocation.
// Like CODEX_PERMISSION_PROFILE these are routing hints, not credentials.
const turboPreset = "AGENT_PERMISSION_PRESET_TURBO"

var agUUID = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func antigravityDesktop() (source, session string) {
	app := os.Getenv("ANTIGRAVITY_APP_DATA_DIR")
	root := filepath.Join(home(), ".gemini")
	if app == "" {
		return "", ""
	}
	const unknown = "unverified"
	if app != filepath.Join(root, "antigravity") {
		return unknown, ""
	}
	id := os.Getenv("ANTIGRAVITY_CONVERSATION_ID")
	project := os.Getenv("ANTIGRAVITY_PROJECT_ID")
	if os.Getenv("ANTIGRAVITY_AGENT") != "1" || !agUUID.MatchString(id) ||
		os.Getenv("ANTIGRAVITY_ROOT_CONVERSATION_ID") != id ||
		(project != "outside-of-project" && !agUUID.MatchString(project)) {
		return unknown, ""
	}
	session = hash([]byte(id + "/" + project))
	data := agRead(filepath.Join(app, "annotations", id+".pbtxt"))
	preset, ok := agAnnotation(data)
	if !ok {
		return unknown, ""
	}
	source = "conversation"
	if preset == "" && project != "outside-of-project" {
		p := agObject(agRead(filepath.Join(root, "config", "projects", project+".json")))
		var got string
		if json.Unmarshal(p["id"], &got) != nil || got != project {
			return unknown, ""
		}
		preset, ok = agSetting(p["settings"])
		if !ok {
			return unknown, ""
		}
		source = "project"
	}
	if preset == "" {
		cfg := agObject(agRead(filepath.Join(root, "config", "config.json")))
		preset, ok = agSetting(cfg["userSettings"])
		if !ok {
			return unknown, ""
		}
		source = "global"
	}
	switch preset {
	case turboPreset:
		return source + "-turbo", session
	case "AGENT_PERMISSION_PRESET_DEFAULT", "AGENT_PERMISSION_PRESET_AUTO":
		return source + "-restricted", ""
	default:
		return unknown, ""
	}
}

// The app writes 0644 annotations and project settings. Do not accept
// symlinks, shared writers, non-owned files or unbounded input.
func agRead(path string) []byte {
	const limit = 1 << 20
	for dir := filepath.Dir(path); dir != home(); dir = filepath.Dir(dir) {
		st, err := os.Lstat(dir)
		if err != nil || !st.IsDir() || !agOwned(st) || dir == filepath.Dir(dir) {
			return nil
		}
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !agOwned(st) || st.Size() > limit || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) != st.Size() || !utf8.Valid(b) {
		return nil
	}
	return b
}

func agOwned(st os.FileInfo) bool {
	return int(st.Sys().(*syscall.Stat_t).Uid) == os.Getuid() && st.Mode().Perm()&0022 == 0
}

// Decode one settings object without accepting duplicate keys. Only an
// absent project preset inherits. Null, empty and malformed values do not.
func agObject(b []byte) map[string]json.RawMessage {
	if !json.Valid(b) {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	obj := map[string]json.RawMessage{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		var raw json.RawMessage
		if err != nil || !ok || obj[name] != nil || d.Decode(&raw) != nil {
			return nil
		}
		obj[name] = raw
	}
	return obj
}

func agSetting(b []byte) (string, bool) {
	obj := agObject(b)
	if obj == nil {
		return "", false
	}
	for key := range obj {
		if key != "permissionPreset" && strings.EqualFold(strings.ReplaceAll(key, "_", ""), "permissionPreset") {
			return "", false
		}
	}
	v, exists := obj["permissionPreset"]
	if !exists {
		return "", true
	}
	var p string
	if json.Unmarshal(v, &p) != nil || p == "" {
		return "", false
	}
	return p, true
}

// Recognize the generated textproto subset, consuming each whole field.
// A permission-looking string inside a chat title must never set a preset.
// Reject unknown layouts so a new override format cannot inherit Turbo.
var agField = regexp.MustCompile(`^(?:title\s*:\s*"(?:[^"\\\r\n]|\\.)*"|last_user_view_time\s*:\s*\{\s*seconds\s*:\s*[0-9]+(?:\s+nanos\s*:\s*[0-9]+)?\s*\}|permission_preset\s*:\s*([A-Z_]+))(?:\s+|$)`)

func agAnnotation(b []byte) (string, bool) {
	input := strings.TrimSpace(string(b))
	seen := map[string]bool{}
	var preset string
	for input != "" {
		m := agField.FindStringSubmatch(input)
		if m == nil {
			return "", false
		}
		key, _, _ := strings.Cut(m[0], ":")
		key = strings.TrimSpace(key)
		if seen[key] {
			return "", false
		}
		seen[key] = true
		if key == "permission_preset" {
			preset = m[1]
		}
		input = input[len(m[0]):]
	}
	return preset, len(seen) > 0
}
