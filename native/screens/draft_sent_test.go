package screens

import (
	"errors"
	"testing"
	"time"
)

// Sending a message that was saved as a draft removes that one draft, and
// only through the confirm path's success branch.
func TestSentMessageRemovesItsStoredDraft(t *testing.T) {
	h := newDraftHarness(t)
	before := len(h.be.DraftsOf("ada@example.org"))
	c := h.typed("plan")
	h.advance(3 * time.Second)
	h.settleSave(1)
	if len(h.be.DraftsOf("ada@example.org")) != before+1 {
		t.Fatal("draft was not stored")
	}
	h.noSend()
	h.a.composeToConfirm()
	h.frame()
	h.now = h.now.Add(confirmDelay + time.Millisecond)
	h.a.activateConfirm()
	h.wait(func() bool { return h.snd.count() == 1 && len(h.be.DraftsOf("ada@example.org")) == before })
	if c.draft == nil {
		t.Fatal("test lost the draft reference")
	}
}

func TestFailedSendKeepsTheStoredDraft(t *testing.T) {
	h := newDraftHarness(t)
	h.snd.err = errors.New("boom")
	before := len(h.be.DraftsOf("ada@example.org"))
	h.typed("plan")
	h.advance(3 * time.Second)
	h.settleSave(1)
	h.a.composeToConfirm()
	h.frame()
	h.now = h.now.Add(confirmDelay + time.Millisecond)
	h.a.activateConfirm()
	h.wait(func() bool { return h.snd.count() == 1 && !h.a.compose.sending })
	if len(h.be.DraftsOf("ada@example.org")) != before+1 {
		t.Fatal("a failed send must keep the draft")
	}
}
