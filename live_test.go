//go:build penslive

package main

import (
	"os"
	"strings"
	"testing"
)

// Opt-in only. Exercise the production runner with one fixed, public synthetic
// question. No file, chat, or custom input is accepted. No automatic retries.
func TestSixSyntheticRoutes(t *testing.T) {
	if os.Getenv("PENS_LIVE") != "six-synthetic-high" || displayOnly() {
		t.Skip("requires explicit approval for six high-effort calls")
	}
	runLivePairs(t, "*plan", Input{Brief: "In at most 65 words, plan a tiny kitchen timer that pauses and resumes. Give one acceptance test. Text only. Do not call tools."}, "Use a monotonic deadline, save remaining time on pause, and reconstruct the deadline on resume. Pause at ten seconds left, wait five seconds, and verify ten seconds remain.")
}

func TestSixSyntheticReviews(t *testing.T) {
	if os.Getenv("PENS_LIVE") != "six-review-high" || displayOnly() {
		t.Skip("requires explicit approval for six high-effort review calls")
	}
	artifact := "The kitchen timer stores its original deadline when paused. On resume, it compares that same deadline with the current time and sounds the alarm immediately if the deadline has passed."
	runLivePairs(t, "*review", Input{Brief: "Review this fictional kitchen timer in at most 80 words. Time must stand still during a pause. Identify any defect and give one acceptance test. Text only. Do not call tools.", Artifact: &artifact}, "Paused time incorrectly consumes the countdown. Pause at ten seconds, wait twelve, resume and verify ten seconds are left.")
}

func runLivePairs(t *testing.T, shortcut string, request Input, draft string) {
	base := os.Getenv("PENS_RECEIPTS")
	if base == "" {
		t.Fatal("choose an unused private receipt directory")
	}
	must(t, os.Mkdir(base, 0700))
	old := stateRoot
	stateRoot = func() string { return base }
	defer func() { stateRoot = old }()
	expected := Evidence{Brief: request.Brief, Artifact: request.Artifact}
	runner := production()
	for _, host := range hosts {
		c, err := parse(host, shortcut)
		must(t, err)
		r, err := prepare(c, request)
		must(t, err)
		p, err := runner.preview(r, "first", Submission{HostDraft: draft})
		must(t, err)
		if len(p.Calls) != 2 || r.Packet != expected.packet() || p.PacketBytes != len(r.Packet) {
			t.Fatal("unexpected packet")
		}
		for _, d := range p.Calls {
			if d.Peer.Effort != "high" || d.Peer.Family != prefs.Defaults[d.Peer.Tool] || d.Peer.Tool == host || !strings.HasSuffix(d.Content, r.Packet) || strings.Contains(d.Content, draft) {
				t.Fatal("unexpected transfer")
			}
			t.Logf("request %s -> %s %s %s", host, d.Peer.Tool, d.Peer.Model, d.Peer.Effort)
		}
		if len(p.Calls) > 0 {
			must(t, runner.dispatch(r, p, p.Digest))
		}
		for _, a := range r.Stages["first"].Attempts {
			t.Logf("%s -> %s requested=%s reported=%q status=%s bytes=%d seconds=%.1f error=%s", host, a.Tool, a.Model, a.Reported, a.Status, len(a.Answer), a.Duration, a.Error)
			if a.Status != "received" || len(a.Answer) < 20 {
				t.Error("no verified answer from", a.Tool)
			}
		}
	}
}
