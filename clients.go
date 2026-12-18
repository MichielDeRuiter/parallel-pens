package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const normalTimeout = 480 * time.Second
const reviewTimeout = 900 * time.Second

func executable(tool string) (string, error) {
	name := tool
	if tool == "antigravity" {
		name = "agy"
	}
	if !slices.Contains(hosts, tool) {
		return "", errors.New("unknown provider")
	}
	var candidates []string
	if tool == "codex" && runtime.GOOS == "darwin" {
		for _, app := range []string{"Codex", "ChatGPT"} {
			candidates = append(candidates, "/Applications/"+app+".app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex")
		}
	}
	candidates = append(candidates, filepath.Join(home(), ".local", "bin", name+suffix))
	for _, p := range candidates {
		if path, err := exec.LookPath(p); err == nil {
			return path, nil
		}
	}
	p, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(p) {
		return "", errors.New("signed-in client not found: " + tool)
	}
	return p, nil
}
func fetch(url string) (string, error) {
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 4 {
			return errors.New("invalid redirect")
		}
		return nil
	}}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "parallel-pens-public-catalog/1")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("publisher returned %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 6000001))
	if err != nil || len(b) > 6000000 {
		return "", errors.New("publisher data unavailable or too large")
	}
	return strings.TrimPrefix(string(b), "\ufeff"), nil
}
func clientRun(dir, path, input string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)
	cmd.WaitDelay = 3 * time.Second
	output := &capBuffer{max: 4 << 20}
	cmd.Stdout = output
	if err := runClient(cmd); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("client failed or output exceeded limit")
	}
	return output.String(), nil
}

type Catalog struct {
	Checked time.Time
	Models  map[string][]string
}

func refresh(tool string) (map[string][]string, error) {
	models := map[string][]string{}
	if tool == "claude" {
		page, err := fetch("https://platform.claude.com/docs/en/models/overview.md")
		if err != nil {
			return nil, err
		}
		_, section, ok := strings.Cut(page, "## Latest models")
		if !ok {
			return nil, errors.New("latest Claude catalog missing")
		}
		section, _, _ = strings.Cut(section, "\n## ")
		row := regexp.MustCompile(`(?m)^\| Claude API ID \|.+$`).FindString(section)
		for _, id := range regexp.MustCompile("`(claude-[a-z]+-[0-9]+(?:-[0-9]+)*)`").FindAllStringSubmatch(row, -1) {
			models[id[1]] = nil
		}
	} else {
		path, err := executable(tool)
		if err != nil {
			return nil, err
		}
		dir, err := os.MkdirTemp("", "pens-catalog-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		if tool == "codex" {
			data, err := clientRun(dir, path, "", 50*time.Second, "debug", "models")
			if err != nil {
				return nil, err
			}
			var rows struct {
				Models []struct {
					Slug, Visibility string
					Levels           []struct{ Effort string } `json:"supported_reasoning_levels"`
				}
			}
			if err = json.Unmarshal([]byte(data), &rows); err != nil {
				return nil, err
			}
			for _, r := range rows.Models {
				if r.Visibility != "hide" {
					for _, v := range r.Levels {
						models[r.Slug] = append(models[r.Slug], v.Effort)
					}
				}
			}
		} else {
			data, err := clientRun(dir, path, "", 50*time.Second, "models")
			if err != nil {
				return nil, err
			}
			for _, s := range strings.Split(data, "\n") {
				if strings.HasPrefix(s, "gemini-") {
					models[strings.Fields(s)[0]] = nil
				}
			}
		}
	}
	if len(models) == 0 {
		return nil, errors.New("empty model catalog")
	}
	return models, nil
}
func catalog(tool string) (map[string][]string, error) {
	if err := privateDir(dataPath("catalogs")); err != nil {
		return nil, err
	}
	p := dataPath("catalogs", tool+".json")
	var cache Catalog
	if loadFile(p, &cache) == nil && cache.Models != nil && recent(cache.Checked) {
		return cache.Models, nil
	}
	models, err := refresh(tool)
	if err != nil {
		return nil, err
	}
	return models, save(p, Catalog{now(), models})
}
func recent(t time.Time) bool { age := now().Sub(t); return age >= 0 && age < 24*time.Hour }
func versionParts(v string) []int {
	var parts []int
	for _, s := range strings.FieldsFunc(v, func(r rune) bool { return r == '.' || r == '-' }) {
		n, _ := strconv.Atoi(s)
		parts = append(parts, n)
	}
	return parts
}
func selectModel(p Peer, models map[string][]string) (string, error) {
	family := regexp.QuoteMeta(p.Family)
	var pattern string
	var min []int
	switch p.Tool {
	case "claude":
		pattern = `^claude-` + family + `-(\d+(?:-\d+)*)$`
		min = versionParts(prefs.Floors[p.Family])
	case "codex":
		pattern = `^gpt-(\d+(?:\.\d+)*)-` + family + "$"
	case "antigravity":
		pattern = `^gemini-(\d+(?:\.\d+)*)-` + family + "-" + p.Effort + "$"
	default:
		return "", errors.New("unknown client")
	}
	re := regexp.MustCompile(pattern)
	var winner string
	var best []int
	for id, levels := range models {
		match := re.FindStringSubmatch(id)
		if match == nil || p.Tool == "codex" && !slices.Contains(levels, p.Effort) {
			continue
		}
		parts := versionParts(match[1])
		if slices.Compare(parts, min) >= 0 && slices.Compare(parts, best) > 0 {
			winner = id
			best = parts
		}
	}
	if winner == "" {
		return "", errors.New("requested family or effort unavailable")
	}
	return winner, nil
}
func resolve(p Peer, choice Choice) (Peer, error) {
	if _, err := executable(p.Tool); err != nil {
		return p, err
	}
	if p.Model != "" {
		return p, nil
	}
	models, err := catalog(p.Tool)
	if err != nil {
		return p, err
	}
	if !p.Named && choice.Family != "" && nonempty(choice.Evidence) && choice.Family != p.Family {
		cp := p
		cp.Family = choice.Family
		if id, e := selectModel(cp, models); e == nil && !(p.Tool == "claude" && prefs.Families[cp.Family] != "claude") && !(p.Effort == "medium" && (cp.Family == "sol" || cp.Family == "opus")) {
			cp.Selection = choice.Evidence
			cp.Model = id
			return cp, nil
		}
		p.Selection = "Unverified choice, retained preset"
	}
	p.Model, err = selectModel(p, models)
	return p, err
}

type Response struct {
	Peer
	Answer   string             `json:"answer,omitempty"`
	Reported string             `json:"reported_model,omitempty"`
	Usage    map[string]float64 `json:"usage,omitempty"`
}

func usage(tool string, record Object) map[string]float64 {
	u, _ := record["usage"].(Object)
	out := map[string]float64{}
	keys := map[string]string{"input_tokens": "input_tokens", "output_tokens": "output_tokens", "cache_read_tokens": "cache_read_tokens", "cache_write_tokens": "cache_write_tokens", "reasoning_tokens": "reasoning_output_tokens"}
	switch tool {
	case "codex":
		keys["cache_read_tokens"] = "cached_input_tokens"
	case "claude":
		keys["cache_read_tokens"] = "cache_read_input_tokens"
		keys["cache_write_tokens"] = "cache_creation_input_tokens"
	case "antigravity":
		keys["reasoning_tokens"] = "thinking_tokens"
	}
	for k, src := range keys {
		if v, ok := u[src].(float64); ok && v >= 0 && v == float64(int64(v)) {
			out[k] = v
		}
	}
	if _, ok := out["input_tokens"]; ok && tool == "claude" {
		out["input_tokens"] += out["cache_read_tokens"] + out["cache_write_tokens"]
	}
	if c, ok := record["total_cost_usd"].(float64); ok && c >= 0 {
		out["cost_usd"] = c
	}
	return out
}
func receipt(p Peer, data, result string) (Response, error) {
	bad := errors.New("incomplete or conflicting client receipt")
	r := Response{Peer: p}
	var record Object
	if p.Tool == "claude" {
		if json.Unmarshal([]byte(data), &record) != nil || record["is_error"] == true {
			return r, bad
		}
		r.Answer = str(record["result"])
		r.Reported = str(record["model"])
		used, _ := record["modelUsage"].(Object)
		for id := range used {
			if strings.HasPrefix(id, "claude-"+p.Family+"-") {
				if r.Reported != "" && r.Reported != id {
					return Response{}, bad
				}
				r.Reported = id
			}
		}
		if r.Reported == "" {
			return Response{}, bad
		}
	} else {
		for _, s := range strings.Split(data, "\n") {
			if !strings.HasPrefix(s, "{") {
				continue
			}
			var event Object
			if json.Unmarshal([]byte(s), &event) != nil {
				return Response{}, bad
			}
			if p.Tool == "codex" {
				typ := str(event["type"])
				if typ == "turn.started" || typ == "turn.completed" {
					if model := str(event["model"]); model != "" {
						if r.Reported != "" && r.Reported != model {
							return Response{}, bad
						}
						r.Reported = model
					}
				}
				if typ == "turn.completed" {
					record = event
					r.Answer = result
				}
			} else {
				if event["event"] == "init" {
					init, _ := event["init"].(Object)
					r.Reported = str(init["model"])
				}
				if event["event"] == "result" {
					if record != nil {
						return Response{}, bad
					}
					record, _ = event["result"].(Object)
					if record["status"] != "SUCCESS" {
						return Response{}, bad
					}
					if m := str(record["model"]); m != "" {
						if r.Reported != "" && r.Reported != m {
							return Response{}, bad
						}
						r.Reported = m
					}
					r.Answer = str(record["response"])
				}
			}
		}
	}
	if !nonempty(r.Answer) || record == nil || r.Reported != "" && r.Reported != p.Model {
		return Response{}, bad
	}
	r.Usage = usage(p.Tool, record)
	r.Answer = strings.TrimSpace(r.Answer)
	return r, nil
}
func invoke(p Peer, prompt string, timeout time.Duration) (Response, error) {
	dir, err := os.MkdirTemp("", "pens-peer-")
	if err != nil {
		return Response{}, err
	}
	defer os.RemoveAll(dir)
	cli, err := executable(p.Tool)
	if err != nil {
		return Response{}, err
	}
	var args []string
	switch p.Tool {
	case "claude":
		args = []string{"-p", "--safe-mode", "--tools", "", "--no-chrome", "--no-session-persistence", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--output-format", "json", "--model", p.Model, "--effort", p.Effort}
	case "antigravity":
		deny := []string{"read_file(*)", "write_file(*)", "command(*)", "mcp(*)", "read_url(*)", "execute_url(*)"}
		args = []string{"--sandbox", "--mode", "plan", "--disable-slash-commands", "--settings", encode(Object{"permissions": Object{"deny": deny}}), "--model", p.Model, "--effort", p.Effort, "--input-format", "stream-json", "--output-format", "stream-json"}
		prompt = encode(Object{"event": "user", "message": Object{"content": prompt}}) + "\n"
	case "codex":
		args = []string{"exec", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--skip-git-repo-check", "-c", `default_permissions="peer"`, "-c", `permissions.peer.filesystem={":root"="deny",":minimal"="read",":workspace_roots"={"."="read"}}`, "-c", "permissions.peer.network.enabled=false", "-c", `approval_policy="never"`, "-c", "project_doc_max_bytes=0", "-c", `shell_environment_policy.inherit="none"`, "-c", `web_search="disabled"`, "-c", `model_reasoning_effort="` + p.Effort + `"`, "--enable", "skip_host_skill_discovery", "-m", p.Model}
		for _, f := range strings.Fields("apps plugins hooks multi_agent multi_agent_v2 browser_use browser_use_external in_app_browser computer_use image_generation view_image skill_search shell_snapshot") {
			args = append(args, "--disable", f)
		}
		args = append(args, "--json", "-o", filepath.Join(dir, "result"), "-")
	}
	data, err := clientRun(dir, cli, prompt, timeout, args...)
	if err != nil {
		return Response{}, err
	}
	result := ""
	if p.Tool == "codex" {
		f, err := os.Open(filepath.Join(dir, "result"))
		if err != nil {
			return Response{}, err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 1<<20))
		if err != nil || len(b) == 1<<20 {
			return Response{}, errors.New("invalid response size")
		}
		result = string(b)
	}
	return receipt(p, data, result)
}
