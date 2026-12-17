package main

import (
	"regexp"
	"strings"
)

// A max discussion is a direct request only if the entire turn matches.
// Keep the command itself case-sensitive, including in conversational prose.
const discussion = `\\?\*(plan|review) max discuss`

var fencedDiscussion = regexp.MustCompile("^```(?:text|plaintext)?[ \\t]*\\r?\\n[ \\t]*" + discussion + "[ \\t]*\\r?\\n[ \\t]*```$")
var discussionToken = regexp.MustCompile(discussion)

// Match the two sides separately. The prefix has an optional scope, polite
// lead-in, then either a launch verb or an action with an explicit target.
// Captures: leading scope, polite question, action, action target.
var requestLead = regexp.MustCompile(`(?i)^(?:((?:for|on|about|regarding|concerning) .+?)[,:]? )?` +
	`(?:now,? )?((?:can|could|would) you )?(?:i want you to |i'd like you to )?(?:please )?(?:actually )?` +
	`(?:(?:run (?:it|this|that) (?:with|using)|use|run|do|start) |(review|plan) (.+?) (?:with|using) )?$`)
var requestTail = regexp.MustCompile(`(?i)^(?: (?:it|this|that))?` +
	`(?: ((?:for|on|of|about|regarding|with|against|to|all|my|our|your|these|those|the|this|that|only) .+?))?` +
	`(?:,? please)?[.!?]?$`)

// Limit scope to one phrase. File names can contain periods, but a second
// sentence, quoted text or a second command must never be taken as scope.
var scopeText = regexp.MustCompile(`^[\pL\pN_#./-]+(?: [\pL\pN_#./-]+)*$`)
var indirect = regexp.MustCompile(`(?i)\b(?:examples?|reference|illustration|context|why|how|what|when|where|whether|wonder|` +
	`explain|mention|means?|says?|asked|would|can|will|does|then|also|but|except|dont|cannot|rather|before|after|` +
	`hypothetically|possibly|consider|using|instructions?|shortcuts?|commands?|show|describe|document|type|write|pretend|defer|later)\b`)
var extraAction = regexp.MustCompile(`(?i)\band (?:please )?(?:run|do|edit|implement|apply|fix|change|make|create|` +
	`delete|remove|commit|push|publish|merge|deploy|send|start|stop|restart|test|review|plan|use)\b`)
var forceStop = regexp.MustCompile(`(?i)\bforce stop (?:button|control|fix|behavior)\b`)

func validScope(part string) bool {
	if !scopeText.MatchString(part) || strings.Contains(part, ". ") || strings.HasSuffix(part, ".") {
		return false
	}
	// A Force Stop control can be the subject of a review. A standalone
	// "stop" is still a conflicting instruction.
	return !uncertain.MatchString(forceStop.ReplaceAllString(part, "")) &&
		!indirect.MatchString(part) && !extraAction.MatchString(part)
}

func discussionRequest(s string) (shortcut, hint string) {
	if len(s) > 1024 || strings.Count(s, "*") != 1 {
		return "", ""
	}
	if m := fencedDiscussion.FindStringSubmatch(s); m != nil {
		return "*" + m[1] + " max discuss", ""
	}
	span := discussionToken.FindStringSubmatchIndex(s)
	if span == nil {
		return "", ""
	}
	mode := s[span[2]:span[3]]
	left := requestLead.FindStringSubmatch(s[:span[0]])
	right := requestTail.FindStringSubmatch(s[span[1]:])
	if left == nil || right == nil || (left[3] != "" && !strings.EqualFold(left[3], mode)) ||
		(strings.HasSuffix(s, "?") && left[2] == "") {
		return "", ""
	}
	for _, part := range []string{left[1], left[4], right[1]} {
		if part == "" {
			continue
		}
		if !validScope(part) {
			return "", ""
		}
		hint = strings.TrimSpace(hint + " " + part)
	}
	return "*" + mode + " max discuss", hint
}
