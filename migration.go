package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const plannerStart = "<!-- codex-cross-model-planner -->"
const plannerEnd = "<!-- /codex-cross-model-planner -->"
const plannerRuleHash = "52f04def32084663e200653379f7c15c64b2a4f2dc3185505f44e3cbe03043c0"

func retirePlannerRule(text string) (string, error) {
	if !strings.Contains(text, plannerStart) && !strings.Contains(text, plannerEnd) {
		return text, nil
	}
	return replaceBlock(text, plannerStart, plannerEnd, "", func(block string) bool { return hash([]byte(block)) == plannerRuleHash })
}

var legacyVersion = regexp.MustCompile("^[a-f0-9]{64}$")
var interpreter = regexp.MustCompile(`^python3(\.[0-9]+)?$`)

// Match only the exact stock stanza. The original server directories are left
// intact so a rollback can restore the old configuration without a checkout.
func legacyStanza(mode, exe, dir string) string {
	label, file := "planner", "planner.py"
	begin, end := "", ""
	if mode == "review" {
		label, file = "reviewer", filepath.Join("scripts", "codex_review.py")
		begin, end = "# BEGIN Parallel Pens reviewer\n", "\n# END Parallel Pens reviewer"
	}
	return fmt.Sprintf(`%s[mcp_servers.cross_model_%s]
command = %s
args = ["-I", "-S", "-B", %s]
cwd = %s
enabled_tools = ["%s_max_discuss", "discuss", "finish"]
tool_timeout_sec = 1200
default_tools_approval_mode = "prompt"%s`, begin, label, encode(exe), encode(filepath.Join(dir, file)), encode(dir), mode, end)
}

func retireService(text, mode string, migrate bool) (string, error) {
	var cfg Object
	if err := toml.Unmarshal([]byte(text), &cfg); err != nil {
		return "", errors.New("invalid Codex configuration")
	}
	name := "cross_model_planner"
	if mode == "review" {
		name = "cross_model_reviewer"
	}
	servers, _ := cfg["mcp_servers"].(Object)
	raw, exists := servers[name]
	if !exists {
		return text, nil
	}
	conflict := fmt.Errorf("preserved %s, migration requires --migrate and an unmodified installation", name)
	if !migrate {
		return "", conflict
	}
	server, _ := raw.(Object)
	dir, exe := str(server["cwd"]), str(server["command"])
	if !filepath.IsAbs(exe) || !interpreter.MatchString(filepath.Base(exe)) {
		return "", conflict
	}
	if mode == "review" {
		if filepath.Dir(dir) != filepath.Join(codexHome(), "parallel-pens-review") || !legacyVersion.MatchString(filepath.Base(dir)) {
			return "", conflict
		}
	} else if dir != filepath.Join(codexHome(), "cross-model-planner") {
		return "", conflict
	}
	stock := legacyStanza(mode, exe, dir)
	if strings.Contains(text, "\r\n") {
		stock = strings.ReplaceAll(stock, "\n", "\r\n")
	}
	if strings.Count(text, stock) != 1 {
		return "", conflict
	}
	head, tail, _ := strings.Cut(text, stock)
	if head != "" && !strings.HasSuffix(head, "\n") || tail != "" && !strings.HasPrefix(tail, "\n") && !strings.HasPrefix(tail, "\r\n") {
		return "", conflict
	}
	// Verify that the textual change removed exactly one complete table.
	updated := head + tail
	delete(servers, name)
	if len(servers) == 0 {
		delete(cfg, "mcp_servers")
	}
	var remaining Object
	if toml.Unmarshal([]byte(updated), &remaining) != nil || !reflect.DeepEqual(cfg, remaining) {
		return "", conflict
	}
	return updated, nil
}

// Codex can update its preferences between install and rollback. Carry a
// changed preamble forward only when the managed tail and every line it
// replaces are unambiguous. Never reinterpret a changed server as ours.
func configPreamble(installed, current, prior Node) (Node, bool) {
	if installed.Kind != "file" || current.Kind != "file" || installed.Mode != current.Mode || prior.Kind != "file" {
		return Node{}, false
	}
	index := strings.Index(installed.Body, "# BEGIN Parallel Pens Go ")
	if index < 0 {
		return Node{}, false
	}
	prefix, tail := installed.Body[:index], installed.Body[index:]
	if !strings.HasSuffix(current.Body, tail) || strings.Count(current.Body, "# BEGIN Parallel Pens Go ") != strings.Count(installed.Body, "# BEGIN Parallel Pens Go ") {
		return Node{}, false
	}
	// A rollback is safe only if the previous install did not change
	// anything in the non-server part of the file.
	head := strings.TrimRight(prefix, "\r\n")
	if head == "" || !strings.HasPrefix(prior.Body, head) {
		return Node{}, false
	}
	replaced := strings.TrimSuffix(current.Body, tail)
	if !strings.HasSuffix(replaced, prefix[len(head):]) {
		return Node{}, false
	}
	proposed := strings.TrimSuffix(replaced, prefix[len(head):]) + prior.Body[len(head):]
	var expected, actual, result Object
	if toml.Unmarshal([]byte(installed.Body), &expected) != nil || toml.Unmarshal([]byte(current.Body), &actual) != nil || toml.Unmarshal([]byte(proposed), &result) != nil {
		return Node{}, false
	}
	servers := func(cfg Object) Object { v, _ := cfg["mcp_servers"].(Object); return v }
	for _, name := range []string{"parallel_pens_plan", "parallel_pens_review", "cross_model_planner", "cross_model_reviewer"} {
		if !reflect.DeepEqual(servers(expected)[name], servers(actual)[name]) {
			return Node{}, false
		}
	}
	prior.Body = proposed
	return prior, true
}
