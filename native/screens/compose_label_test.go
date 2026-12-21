package screens

import (
	"testing"
	"time"

	"github.com/edwrdq/thundergopher/mail"
)

func panelLabel(h *draftHarness) string {
	h.frame()
	return h.a.compose.panel.Label
}

func TestPanelLabelsNameWhatTheComposeIsFor(t *testing.T) {
	h := newDraftHarness(t)
	h.a.openCompose(nil)
	if got := panelLabel(h); got != "compose" {
		t.Errorf("new message: %q", got)
	}
	h.a.discardCompose()

	for _, kw := range [][2]string{{"r", "compose — reply"}, {"R", "compose — reply all"}, {"F", "compose — forward"}} {
		key, want := kw[0], kw[1]
		openMessage(h.composeHarness, 2)
		h.keys(key)
		h.settleAll()
		if h.a.compose == nil {
			t.Fatalf("%s did not open compose (status %q view %v msg %v)", key, h.a.status, h.a.view, h.a.msg != nil)
		}
		if got := panelLabel(h); got != want {
			t.Errorf("key %s: label %q, want %q", key, got, want)
		}
		h.a.discardCompose()
	}

	if _, err := h.be.Demo.SaveDraft("ada@example.org", mail.DraftMessage{
		From: "ada@example.org", To: []string{"grace@work.example.org"}, Subject: "unfinished", Body: "x",
	}, nil); err != nil {
		t.Fatal(err)
	}
	h.a.setFolder("Drafts")
	h.settleAll()
	h.frame()
	h.keys("E")
	h.settleAll()
	if h.a.compose == nil {
		t.Fatal("E did not open the draft")
	}
	if got := panelLabel(h); got != "compose — draft" {
		t.Errorf("stored draft: %q", got)
	}
}

// After a save, a brand-new message needs no discard question until it is
// edited again.
func TestNewMessageDirtyBaselineIsTheLastSave(t *testing.T) {
	h := newDraftHarness(t)
	c := h.typed("plan")
	if !c.dirty() {
		t.Fatal("a typed new message is a draft")
	}
	h.advance(3 * time.Second)
	h.settleSave(1)
	if c.saved == nil || c.dirty() {
		t.Fatal("right after a save there is nothing to discard")
	}
	c.subject.SetText("plan b")
	if !c.dirty() {
		t.Fatal("an edit after the save must count again")
	}
	c.subject.SetText("plan")
	if c.dirty() {
		t.Fatal("back to the saved text is clean")
	}
	// The discard guard follows dirty().
	if !h.a.guard(func() {}) || h.a.compose != nil {
		t.Fatal("leaving a saved, untouched draft asked a question")
	}
}

func TestNewMessageNeverSavedStillAsks(t *testing.T) {
	h := newDraftHarness(t)
	c := h.typed("plan")
	left := false
	if h.a.guard(func() { left = true }) || left || !c.discarding {
		t.Fatalf("an unsaved draft must ask (left=%v discarding=%v)", left, c.discarding)
	}
}
