package screens

import (
	"errors"
	"github.com/edwrdq/thundergopher/core"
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

// A save still running when the message is sent must not leave a stale draft
// behind, and no further autosave may start once the message was sent.
func TestAutosaveInFlightAtSendLeavesNoDraft(t *testing.T) {
	h := newDraftHarness(t)
	before := len(h.be.DraftsOf("ada@example.org"))
	gate := make(chan struct{})
	h.be.set(gate, nil)
	c := h.typed("plan")
	h.advance(3 * time.Second) // autosave starts and blocks on the gate
	h.wait(func() bool { return h.be.count() == 1 })
	h.a.composeToConfirm()
	h.frame()
	h.now = h.now.Add(confirmDelay + time.Millisecond)
	h.a.activateConfirm()
	h.wait(func() bool { return h.snd.count() == 1 && h.a.compose == nil })
	if !c.sent {
		t.Fatal("sent flag not set")
	}
	close(gate) // the old save now finishes and stores a draft
	h.wait(func() bool { return len(h.be.refsDone()) == 1 })
	h.wait(func() bool { return len(h.be.DraftsOf("ada@example.org")) == before })
	h.advance(10 * time.Second)
	if h.be.count() != 1 {
		t.Fatalf("autosave ran again after the send: %d saves", h.be.count())
	}
}

func TestSentFlagMakesSaveAndAutosaveNoOps(t *testing.T) {
	h := newDraftHarness(t)
	c := h.typed("plan")
	c.sent = true
	h.advance(10 * time.Second)
	h.a.saveDraftKey()
	h.a.startDraftSave(true)
	h.advance(10 * time.Second)
	if h.be.count() != 0 {
		t.Fatalf("a sent compose saved a draft (%d saves)", h.be.count())
	}
}

func (b *draftBackend) refsDone() []core.DraftRef {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]core.DraftRef(nil), b.refs...)
}
