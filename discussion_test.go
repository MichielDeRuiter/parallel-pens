package main

import (
	"strings"
	"testing"
)

func TestScopedDiscussions(t *testing.T) {
	for _, host := range hosts {
		for _, action := range []string{"plan", "review"} {
			cmd := "*" + action + " max discuss"
			plain, err := parse(host, cmd)
			must(t, err)
			for _, spelling := range []string{cmd, "\\" + cmd} {
				for _, tc := range []struct{ line, hint string }{
					{"For all unreviewed changes you did in this chat " + spelling, "For all unreviewed changes you did in this chat"},
					{"Please " + spelling + " the changes in this chat.", "the changes in this chat"},
					{spelling + " for the remaining changes", "for the remaining changes"},
					{"Run it with " + spelling, ""},
					{"For the Force Stop fix " + spelling, "For the Force Stop fix"},
					{"I'd like you to run " + spelling + " for this branch", "for this branch"},
					{"Now actually " + spelling + " it!", ""},
					{"Could you please use " + spelling + " on src/order.go?", "on src/order.go"},
					{"For the checkout fix, run " + spelling + " with a focus on retries.", "For the checkout fix with a focus on retries"},
					{"Please " + action + " the timer changes using " + spelling, "the timer changes"},
					{"On PR #57: " + spelling + ", please", "On PR #57"},
					{"For the UI and worker changes, please " + spelling, "For the UI and worker changes"},
					{"Run " + spelling + " on the changes in café.go", "on the changes in café.go"},
					{"```text\r\n" + spelling + "\r\n```", ""},
				} {
					got, err := parse(host, tc.line)
					if err != nil || got.ScopeHint != tc.hint {
						t.Errorf("%s %q: scope %q, want %q, error %v", host, tc.line, got.ScopeHint, tc.hint, err)
					}
					got.ScopeHint = ""
					if encode(got) != encode(plain) {
						t.Errorf("changed routing for %q", tc.line)
					}
					v, err := propose(host, tc.line)
					if err != nil || v["dispatch"] != false {
						t.Errorf("bad proposal for %q", tc.line)
					}
				}
			}
		}
	}
}

func TestDiscussionMentionsStayInactive(t *testing.T) {
	for _, action := range []string{"plan", "review"} {
		c := "*" + action + " max discuss"
		for _, text := range []string{
			"I thought we made " + c + " context aware, why does this not work..?",
			"How do I use " + c + " for the changes?", "Should we " + c + "?", "Does " + c + " work here",
			"For reference " + c, "For this PR stop " + c, "For the docs show " + c,
			"For this PR pretend to run " + c, c + " for these changes and run tests",
			"For example " + c, "For documentation use " + c + " as an example", "For this PR, don't " + c,
			"For the changes, do not use " + c, "For now skip " + c, "For this PR maybe " + c,
			"For this PR, should we " + c, "For this PR I wonder whether to " + c,
			"Use " + c + " if the checks pass", "For this PR, explain " + c, "For this PR, someone said " + c,
			"For this PR, the command " + c + " is supported", "For this PR, “" + c + "”",
			"For this PR, '" + c + "'", "Please `" + c + "` on these changes", "For this chat\n" + c,
			"For this PR " + c + " and push", c + " for this branch and then commit",
			c + " on this change and merge it", c + " so I can tell what it means",
			c + " and edit", c + " or *review", c + " auto", c + " table for the fix",
			c + " for this PR. Publish it.", c + " on the fix?", c + "?", "For " + c,
			"I used " + c + " on that PR", "Do not run " + c + " on the changes",
			"For unreviewed changes " + c + " *plan", "For this PR \\\\" + c, "For this PR" + c,
			"For this change " + c + "ing", "For the following example, run " + c,
			"Please use *review on my changes", "For this change *plan max", "For this change *cpm",
			"For " + strings.Repeat("x", 2048) + " " + c,
		} {
			if _, err := parse("codex", text); err == nil {
				t.Errorf("activated %q", text)
			}
			if _, err := propose("codex", text); err == nil {
				t.Errorf("proposed %q", text)
			}
		}
	}
}

func TestScopeHintStaysLocal(t *testing.T) {
	isolated(t)
	for _, mode := range []string{"plan", "review"} {
		raw := "For the private-note-842 change *" + mode + " max discuss"
		output, err := cli([]string{"parse", "--host", "codex", "--shortcut", raw})
		must(t, err)
		if !strings.Contains(encode(output), `"scope_hint":"For the private-note-842 change"`) {
			t.Fatal("missing local scope")
		}
		r := newRun(t, raw)
		if r.Shortcut != "*"+mode+" max discuss" || strings.Contains(encode(r), "private-note-842") {
			t.Fatal("scope persisted in run")
		}
	}
}
