package screens

import (
	"testing"
	"time"
)

// Bcc and threading headers travel through the one confirm path to the
// Sender; the edit step's send button still only opens the confirm step.
func TestBccAndReplyHeadersReachTheSenderOnlyViaConfirm(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	c := h.fill()
	c.bcc.SetTextEnd("hidden@example.org")
	c.inReplyTo, c.references = "orig@example.org", []string{"first@example.org", "orig@example.org"}
	h.a.composeToConfirm()
	if h.snd.count() != 0 {
		t.Fatal("moving to the confirm step sent something")
	}
	h.frame()
	h.now = h.now.Add(confirmDelay + time.Millisecond)
	h.a.activateConfirm()
	h.wait(func() bool { return h.snd.count() == 1 })
	h.snd.mu.Lock()
	got := h.snd.calls[0]
	h.snd.mu.Unlock()
	if len(got.Bcc) != 1 || got.Bcc[0] != "hidden@example.org" {
		t.Errorf("bcc not passed: %+v", got)
	}
	if got.InReplyTo != "orig@example.org" || len(got.References) != 2 {
		t.Errorf("threading headers not passed: %+v", got)
	}
}

func TestBadBccFailsLocalCheck(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	c := h.fill()
	c.bcc.SetTextEnd("not an address")
	h.a.composeToConfirm()
	if c.step == stepConfirm || c.err == "" || h.snd.count() != 0 {
		t.Fatalf("bad bcc accepted: step=%v err=%q", c.step, c.err)
	}
}
