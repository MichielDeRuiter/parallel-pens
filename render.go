package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@$`)

// Compact the evidence only when every inserted/context line agrees exactly
// with the frozen post-image. Section lengths are in Unicode code points.
func (r *Run) render() string {
	e := r.Evidence
	if len(e.Source) == 0 {
		return r.Packet
	}
	meta := Object{"brief": e.Brief, "base_tree": e.Tree}
	if e.Tree == "" {
		meta["base_tree"] = nil
	}
	if e.Rubric != nil {
		meta["rubric"] = e.Rubric
	}
	if e.Checks != nil {
		meta["checks"] = e.Checks
	}
	parts := []string{spaced(meta), "Files in order [section, path, characters]. Standard unified diff hunks appear in place between unchanged sections. Read context and + lines as current code. Minus lines were removed."}
	add := func(kind string, n any, body string) {
		parts = append(parts, spaced([]any{kind, n, utf8.RuneCountInString(body)}), body)
	}
	if e.Artifact != nil {
		add("artifact", nil, *e.Artifact)
	}
	seen := map[string]bool{}
	if e.Diff != "" {
		if !strings.HasPrefix(e.Diff, "diff --git a/") {
			return r.Packet
		}
		for _, block := range strings.Split(strings.TrimPrefix(e.Diff, "diff --git a/"), "\ndiff --git a/") {
			title, _, _ := strings.Cut(block, "\n")
			split := (len(title) - 3) / 2
			if split < 1 || title[split:] != " b/"+title[:split] || seen[title[:split]] {
				return r.Packet
			}
			name := title[:split]
			seen[name] = true
			text, exists := e.Source[name]
			full := "diff --git a/" + block
			if !exists {
				add("diff", name, full)
				continue
			}
			chunks := strings.Split(full, "\n@@ ")
			add("diff", name, chunks[0])
			if len(chunks) == 1 {
				add("source", name, text)
				continue
			}
			source := lines(text)
			cursor := 0
			for _, chunk := range chunks[1:] {
				hunk := "@@ " + chunk
				title, rows, ok := strings.Cut(hunk, "\n")
				m := hunkHeader.FindStringSubmatch(title)
				if !ok || m == nil {
					return r.Packet
				}
				start, err := strconv.Atoi(m[1])
				if err != nil {
					return r.Packet
				}
				count := 1
				if m[2] != "" {
					count, err = strconv.Atoi(m[2])
					if err != nil {
						return r.Packet
					}
				}
				if count > 0 {
					start--
				}
				if start < cursor || start > len(source) || count > len(source)-start {
					return r.Packet
				}
				end := start
				for _, line := range strings.Split(rows, "\n") {
					if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "+") {
						if end >= len(source) || strings.TrimSuffix(source[end], "\n") != line[1:] {
							return r.Packet
						}
						end++
					} else if !strings.HasPrefix(line, "-") && line != "\\ No newline at end of file" {
						return r.Packet
					}
				}
				if end-start != count {
					return r.Packet
				}
				if start > cursor {
					add("unchanged", name, strings.Join(source[cursor:start], ""))
				}
				add("diff", name, hunk)
				cursor = end
			}
			if cursor < len(source) {
				add("unchanged", name, strings.Join(source[cursor:], ""))
			}
		}
	}
	var other []string
	for name := range e.Source {
		if !seen[name] {
			other = append(other, name)
		}
	}
	slices.Sort(other)
	for _, name := range other {
		add("source", name, e.Source[name])
	}
	compact := strings.Join(parts, "\n")
	if len(compact) < len(r.Packet) {
		return compact
	}
	return r.Packet
}
