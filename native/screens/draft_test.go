package screens

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

// draftBackend is the Demo with a recorder, a gate and an error for
// SaveDraft.
type draftBackend struct {
	*Demo
	mu    sync.Mutex
	saves []savedDraft
	refs  []core.DraftRef // what each finished save returned
	gate  chan struct{}
	err   error
}

type savedDraft struct {
	email string
	d     mail.DraftMessage
	old   *core.DraftRef
}

func (b *draftBackend) SaveDraft(email string, d mail.DraftMessage, old *core.DraftRef) (core.DraftRef, error) {
	b.mu.Lock()
	var o *core.DraftRef
	if old != nil {
		c := *old
		o = &c
	}
	b.saves = append(b.saves, savedDraft{email, d, o})
	gate, err := b.gate, b.err
	b.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if err != nil {
		return core.DraftRef{}, err
	}
	ref, err := b.Demo.SaveDraft(email, d, old)
	b.mu.Lock()
	b.refs = append(b.refs, ref)
	b.mu.Unlock()
	return ref, err
}

func (b *draftBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.saves)
}

func (b *draftBackend) last() savedDraft {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.saves[len(b.saves)-1]
}

func (b *draftBackend) set(gate chan struct{}, err error) {
	b.mu.Lock()
	b.gate, b.err = gate, err
	b.mu.Unlock()
}

// OpenIn takes a moment, as a server does.
func (b *draftBackend) OpenIn(e, f string, uid uint32) (*mail.Message, error) {
	time.Sleep(20 * time.Millisecond)
	return b.Demo.OpenIn(e, f, uid)
}

type draftHarness struct {
	*composeHarness
	be *draftBackend
}

func newDraftHarness(t *testing.T) *draftHarness {
	t.Helper()
	be := &draftBackend{Demo: demoNoLatency()}
	h := &composeHarness{harness: &harness{t: t, a: newTestApp(t, be)}, snd: &fakeSender{}, now: testNow}
	h.a.Now = func() time.Time { return h.now }
	h.a.SetSender(h.snd)
	h.a.Start()
	if err := h.a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	h.frame()
	h.frame()
	return &draftHarness{h, be}
}

// advance moves the clock and draws a frame.
func (h *draftHarness) advance(d time.Duration) {
	h.now = h.now.Add(d)
	h.a.drain()
	h.frame()
}

// settleSave waits until n saves were started and none is running.
func (h *draftHarness) settleSave(n int) {
	h.t.Helper()
	h.wait(func() bool { return h.be.count() >= n && h.a.draftIdle() })
}

// typed opens a new compose and puts a subject in it (an edit at the current
// time).
func (h *draftHarness) typed(subject string) *composeState {
	h.a.openCompose(nil)
	h.frame()
	c := h.a.compose
	c.to.SetTextEnd("grace@work.example.org")
	c.subject.SetText(subject)
	h.frame()
	return c
}

func (h *draftHarness) noSend() {
	h.t.Helper()
	if n := h.snd.count(); n != 0 {
		h.t.Fatalf("the sender was called %d times", n)
	}
}

func TestAutosaveWaitsForTheDebounce(t *testing.T) {
	h := newDraftHarness(t)
	c := h.typed("plan")
	h.advance(2900 * time.Millisecond)
	if h.be.count() != 0 {
		t.Fatal("saved before the debounce")
	}
	h.advance(100 * time.Millisecond)
	h.settleSave(1)
	if c.draft == nil || c.draft.uid == 0 || c.draft.folder != "Drafts" || c.draft.account != "ada@example.org" {
		t.Fatalf("draft ref %+v", c.draft)
	}
	if h.a.status != "draft saved" || h.a.statusErr {
		t.Errorf("status %q", h.a.status)
	}
	got := h.be.last()
	if got.email != "ada@example.org" || got.d.Subject != "plan" || got.old != nil ||
		len(got.d.To) != 1 || got.d.To[0] != "grace@work.example.org" {
		t.Errorf("saved %+v", got)
	}
	if n := len(h.be.DraftsOf("ada@example.org")); n != 1 {
		t.Errorf("%d drafts stored", n)
	}
	h.noSend()
}

func TestAutosaveEachChangeRestartsTheDebounce(t *testing.T) {
	h := newDraftHarness(t)
	c := h.typed("plan")
	h.advance(2500 * time.Millisecond)
	c.subject.SetText("plan b")
	h.advance(0)
	h.advance(1500 * time.Millisecond) // 1.5 s since the last change, 4 s since the first
	if h.be.count() != 0 {
		t.Fatal("saved although the last change is recent")
	}
	h.advance(1500 * time.Millisecond)
	h.settleSave(1)
	if h.be.last().d.Subject != "plan b" {
		t.Errorf("saved %q", h.be.last().d.Subject)
	}
}

func TestAutosaveNothingChangedNothingSaved(t *testing.T) {
	h := newDraftHarness(t)
	h.typed("plan")
	h.advance(3 * time.Second)
	h.settleSave(1)
	for i := 0; i < 5; i++ {
		h.advance(10 * time.Second)
	}
	if h.be.count() != 1 {
		t.Fatalf("%d saves for one change", h.be.count())
	}
	// A new, empty compose and an untouched reply are not drafts.
	h.a.compose.subject.SetText("")
	h.a.compose.to.SetText("")
	h.a.closeCompose()
	h.a.openCompose(nil)
	h.frame()
	for i := 0; i < 3; i++ {
		h.advance(10 * time.Second)
	}
	if h.be.count() != 1 {
		t.Fatalf("an empty compose was saved (%d)", h.be.count())
	}
	h.noSend()
}

func TestAutosaveUntouchedReplyIsNotSaved(t *testing.T) {
	h := newDraftHarness(t)
	openMessage(h.composeHarness, 1)
	h.a.openReply(replyOne)
	h.wait(func() bool { return h.a.composeActive() })
	for i := 0; i < 3; i++ {
		h.advance(10 * time.Second)
	}
	if h.be.count() != 0 {
		t.Fatalf("an untouched reply was saved")
	}
	h.a.compose.body.SetText("hello" + h.a.compose.body.Text())
	h.frame()
	h.advance(3 * time.Second)
	h.settleSave(1)
	d := h.be.last().d
	if d.InReplyTo != "<demo-1001@example.org>" || len(d.References) != 2 || !strings.HasPrefix(d.Subject, "Re: ") {
		t.Errorf("threading lost in the draft: %+v", d)
	}
}

func TestAutosaveOneInFlightAndReplacesOldUID(t *testing.T) {
	h := newDraftHarness(t)
	gate := make(chan struct{})
	h.be.set(gate, nil)
	c := h.typed("v1")
	h.advance(3 * time.Second)
	h.wait(func() bool { return h.be.count() == 1 })
	// While it is running, edits and time never start a second one.
	c.subject.SetText("v2")
	for i := 0; i < 4; i++ {
		h.advance(5 * time.Second)
	}
	if h.be.count() != 1 {
		t.Fatalf("%d saves in flight", h.be.count())
	}
	close(gate)
	h.settleSave(1)
	// The edit made during the save is saved next, replacing the first one.
	h.advance(3 * time.Second)
	h.settleSave(2)
	last := h.be.last()
	h.be.mu.Lock()
	first := h.be.refs[0]
	h.be.mu.Unlock()
	if last.d.Subject != "v2" || last.old == nil || last.old.UID != first.UID || last.old.Validity != first.Validity || last.old.Folder != "Drafts" {
		t.Fatalf("second save %+v (first %+v)", last, first)
	}
	if c.draft.uid == first.UID {
		t.Error("draft ref not updated")
	}
	if n := len(h.be.DraftsOf("ada@example.org")); n != 1 {
		t.Errorf("%d stored drafts, want the one replaced", n)
	}
	h.noSend()
}

func TestAutosaveResultOfAClosedComposeIsDropped(t *testing.T) {
	h := newDraftHarness(t)
	gate := make(chan struct{})
	h.be.set(gate, nil)
	h.typed("old")
	h.advance(3 * time.Second)
	h.wait(func() bool { return h.be.count() == 1 })
	h.a.discardCompose()
	h.a.openCompose(nil)
	h.frame()
	c2 := h.a.compose
	c2.subject.SetText("new")
	h.frame()
	close(gate)
	time.Sleep(20 * time.Millisecond)
	h.a.drain()
	h.frame()
	if c2.draft != nil {
		t.Fatal("a result for another compose was applied")
	}
	if !h.a.draftIdle() {
		t.Fatal("still marked busy")
	}
	// The new compose saves on its own, with no old ref.
	h.advance(3 * time.Second)
	h.settleSave(2)
	if h.be.last().old != nil || h.be.last().d.Subject != "new" {
		t.Errorf("%+v", h.be.last())
	}
}

func TestCtrlSSavesAtOnceFromInsideAField(t *testing.T) {
	h := newDraftHarness(t)
	c := h.typed("now")
	if !h.a.typing(h.gtx) {
		t.Fatal("expected a field to have focus")
	}
	h.combo("S", key.ModCtrl)
	h.settleSave(1)
	if c.draft == nil || h.a.status != "draft saved" {
		t.Fatalf("draft %+v status %q", c.draft, h.a.status)
	}
	// Again with nothing changed: no second save.
	h.combo("S", key.ModCtrl)
	h.settleSave(1)
	if h.be.count() != 1 {
		t.Fatalf("%d saves", h.be.count())
	}
	// After an edit it saves again, at once, replacing the first.
	c.subject.SetText("now 2")
	h.frame()
	h.combo("S", key.ModCtrl)
	h.settleSave(2)
	if h.be.last().old == nil || h.be.last().old.UID == 0 {
		t.Errorf("not a replacement: %+v", h.be.last())
	}
	h.noSend()
}

func TestCtrlSOutsideComposeAndOnEmptyDraft(t *testing.T) {
	h := newDraftHarness(t)
	h.combo("S", key.ModCtrl)
	if h.be.count() != 0 || h.a.composeActive() {
		t.Fatal("ctrl-s did something without a draft")
	}
	h.a.openCompose(nil)
	h.frame()
	h.combo("S", key.ModCtrl)
	if h.be.count() != 0 || h.a.status != "nothing to save yet" {
		t.Fatalf("saves %d status %q", h.be.count(), h.a.status)
	}
}

func TestCtrlSWhileSavingSavesAgainAfterwards(t *testing.T) {
	h := newDraftHarness(t)
	gate := make(chan struct{})
	h.be.set(gate, nil)
	c := h.typed("a")
	h.combo("S", key.ModCtrl)
	h.wait(func() bool { return h.be.count() == 1 })
	c.subject.SetText("b")
	h.frame()
	h.combo("S", key.ModCtrl) // asked while the first still runs
	if h.be.count() != 1 {
		t.Fatal("two saves at once")
	}
	close(gate)
	h.settleSave(2)
	if h.be.last().d.Subject != "b" || h.be.last().old == nil {
		t.Errorf("%+v", h.be.last())
	}
}

func TestAutosaveFailureBacksOff(t *testing.T) {
	h := newDraftHarness(t)
	h.be.set(nil, errors.New("550 secret.host.example refused ada@example.org"))
	h.typed("x")
	h.advance(3 * time.Second)
	h.settleSave(1)
	if !h.a.statusErr || strings.Contains(h.a.status, "secret") || strings.Contains(h.a.status, "ada@") {
		t.Errorf("status %q", h.a.status)
	}
	if h.a.compose.draft != nil {
		t.Error("a failed save set a ref")
	}
	h.advance(20 * time.Second)
	if h.be.count() != 1 {
		t.Fatal("retried inside the backoff")
	}
	h.be.set(nil, nil)
	h.advance(15 * time.Second)
	h.settleSave(2)
	if h.a.compose.draft == nil || h.a.status != "draft saved" {
		t.Errorf("not saved after the backoff: %q", h.a.status)
	}
}

func TestAutosaveNoDraftsFolderStopsForThatCompose(t *testing.T) {
	h := newDraftHarness(t)
	h.be.set(nil, mail.ErrNoFolder)
	c := h.typed("x")
	h.advance(3 * time.Second)
	h.settleSave(1)
	if !strings.Contains(h.a.status, "no Drafts folder") {
		t.Errorf("status %q", h.a.status)
	}
	c.subject.SetText("y")
	for i := 0; i < 4; i++ {
		h.advance(40 * time.Second)
	}
	if h.be.count() != 1 {
		t.Fatalf("kept trying (%d)", h.be.count())
	}
}

func TestSavedDraftLeavesOutHalfTypedAddresses(t *testing.T) {
	h := newDraftHarness(t)
	c := h.typed("x")
	c.to.SetTextEnd("grace@work.example.org, gra")
	c.cc.SetTextEnd("Cy <cy@example.net>, bad@")
	c.bcc.SetTextEnd("hidden@example.net")
	c.subject.SetText("line one\nBcc: evil@example.net")
	h.frame()
	h.combo("S", key.ModCtrl)
	h.settleSave(1)
	d := h.be.last().d
	if len(d.To) != 1 || d.To[0] != "grace@work.example.org" || len(d.Cc) != 1 || len(d.Bcc) != 1 {
		t.Errorf("%+v", d)
	}
	if strings.ContainsAny(d.Subject, "\r\n") {
		t.Errorf("subject %q", d.Subject)
	}
	if !strings.Contains(h.a.status, "left out") || h.a.statusErr {
		t.Errorf("status %q", h.a.status)
	}
}

func TestSavingDoesNotAskToDiscardAReplyUntouchedSince(t *testing.T) {
	h := newDraftHarness(t)
	openMessage(h.composeHarness, 1)
	h.a.openReply(replyOne)
	h.wait(func() bool { return h.a.composeActive() })
	c := h.a.compose
	c.body.SetText("my answer" + c.body.Text())
	h.frame()
	if !c.dirty() {
		t.Fatal("expected a dirty reply")
	}
	h.combo("S", key.ModCtrl)
	h.settleSave(1)
	if c.dirty() {
		t.Fatal("a saved reply is still dirty")
	}
	if !h.a.guard(func() {}) || h.a.composeActive() {
		t.Fatal("closing a saved reply asked to discard")
	}
	// An edit after the save is a draft again.
	h.a.openReply(replyOne)
	h.wait(func() bool { return h.a.composeActive() })
	c = h.a.compose
	c.body.SetText("x" + c.body.Text())
	h.frame()
	h.combo("S", key.ModCtrl)
	h.settleSave(2)
	c.subject.SetText(c.subject.Text() + "!")
	h.frame()
	if h.a.guard(func() {}) {
		t.Fatal("left a draft with unsaved changes without asking")
	}
}

func TestSaveNeverCallsTheSender(t *testing.T) {
	h := newDraftHarness(t)
	c := h.typed("x")
	h.fill()
	c.step = stepEdit
	h.combo("S", key.ModCtrl)
	h.advance(10 * time.Second)
	h.settleSave(1)
	c.subject.SetText("changed")
	h.frame()
	h.advance(10 * time.Second)
	h.settleSave(2)
	h.noSend()
	if !h.a.composeActive() || c.sending || c.done {
		t.Fatal("saving changed the send state")
	}
}

func TestEditDraftOpensItAndSavesReplaceIt(t *testing.T) {
	h := newDraftHarness(t)
	// A draft saved earlier, with every field.
	ref, err := h.be.Demo.SaveDraft("ada@example.org", mail.DraftMessage{
		From: "ada@example.org", To: []string{"grace@work.example.org"}, Cc: []string{"cy@example.net"},
		Bcc: []string{"hidden@example.net"}, Subject: "unfinished", Body: "line 1\nline 2",
		InReplyTo: "<o@example.net>", References: []string{"<r@example.net>", "<o@example.net>"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.a.setFolder("Drafts")
	h.settleAll()
	h.frame()
	// E outside Drafts says so; inside it opens the draft under the cursor.
	h.keys("E")
	h.settleAll()
	c := h.a.compose
	if c == nil {
		t.Fatalf("E did not open the draft (status %q)", h.a.status)
	}
	if c.to.Text() != "grace@work.example.org" || c.cc.Text() != "cy@example.net" || c.bcc.Text() != "hidden@example.net" ||
		c.subject.Text() != "unfinished" || c.body.Text() != "line 1\nline 2" ||
		c.inReplyTo != "<o@example.net>" || len(c.references) != 2 {
		t.Fatalf("fields: %q %q %q %q %q %q %v", c.to.Text(), c.cc.Text(), c.bcc.Text(), c.subject.Text(), c.body.Text(), c.inReplyTo, c.references)
	}
	if c.draft == nil || c.draft.uid != ref.UID || c.draft.folder != "Drafts" || c.draft.account != "ada@example.org" {
		t.Fatalf("ref %+v want uid %d", c.draft, ref.UID)
	}
	if c.dirty() {
		t.Error("an opened draft starts clean")
	}
	// Saving replaces that draft: one stays, with the new text.
	c.body.SetText("line 1\nline 2\nline 3")
	h.frame()
	h.combo("S", key.ModCtrl)
	h.settleSave(1)
	if o := h.be.last().old; o == nil || o.UID != ref.UID {
		t.Fatalf("old ref %+v", o)
	}
	all := h.be.DraftsOf("ada@example.org")
	if len(all) != 1 || all[0].Body != "line 1\nline 2\nline 3" || all[0].InReplyTo != "<o@example.net>" {
		t.Fatalf("drafts after the save: %+v", all)
	}
	h.noSend()
}

func TestEditDraftOutsideDraftsFolderOrWithComposeOpen(t *testing.T) {
	h := newDraftHarness(t)
	h.keys("E")
	if h.a.composeActive() || !h.a.statusErr || !strings.Contains(h.a.status, "Drafts") {
		t.Fatalf("inbox: compose %v status %q", h.a.composeActive(), h.a.status)
	}
	h.a.setFolder("Drafts")
	h.settleAll()
	h.a.openCompose(nil)
	h.a.compose.subject.SetText("busy")
	h.a.view = viewMail // as if the list is on screen with a draft aside
	h.a.editDraft()
	h.settleAll()
	if h.a.compose == nil || h.a.compose.subject.Text() != "busy" {
		t.Fatal("the open draft was replaced")
	}
}

func TestEditDraftErrorsAreShortAndPrivate(t *testing.T) {
	h := newDraftHarness(t)
	h.a.setFolder("Drafts")
	h.settleAll()
	h.frame()
	h.a.applyEditDraft(h.a.dx().editGen+1, "ada@example.org", "Drafts", 1, 1, mail.DraftMessage{}, errors.New("boom at secret.host"))
	if h.a.composeActive() || h.a.statusErr {
		t.Fatal("a stale answer was applied")
	}
	h.a.dx().editGen++
	h.a.applyEditDraft(h.a.dx().editGen, "ada@example.org", "Drafts", 1, 1, mail.DraftMessage{}, errors.New("boom at secret.host"))
	if !h.a.statusErr || strings.Contains(h.a.status, "secret") {
		t.Errorf("status %q", h.a.status)
	}
	h.a.dx().editGen++
	h.a.applyEditDraft(h.a.dx().editGen, "ada@example.org", "Drafts", 1, 1, mail.DraftMessage{}, mail.ErrUIDValidity)
	if !strings.Contains(h.a.status, "changed") {
		t.Errorf("status %q", h.a.status)
	}
}

// ---- reply keys ----

func TestReplyAllAndForwardKeys(t *testing.T) {
	h := newDraftHarness(t)
	openMessage(h.composeHarness, 2) // Margaret, uid 1002: Cc Katherine
	m := h.a.msg
	h.keys("R")
	h.settleAll()
	c := h.a.compose
	if c == nil {
		t.Fatalf("R did not open compose (%q)", h.a.status)
	}
	if c.to.Text() != m.FromAddr || c.cc.Text() != "katherine@example.org" || c.subject.Text() != replySubject(m.Subject) {
		t.Fatalf("reply all: to %q cc %q subject %q", c.to.Text(), c.cc.Text(), c.subject.Text())
	}
	if c.inReplyTo != "<demo-1002@example.org>" || len(c.references) != 1 && len(c.references) != 2 {
		t.Errorf("threading %q %v", c.inReplyTo, c.references)
	}
	if !strings.Contains(c.body.Text(), " wrote:\n> ") {
		t.Errorf("no quote:\n%s", c.body.Text())
	}
	h.a.discardCompose()

	h.keys("F")
	h.settleAll()
	c = h.a.compose
	if c == nil {
		t.Fatalf("F did not open compose (%q)", h.a.status)
	}
	if c.to.Text() != "" || !strings.HasPrefix(c.subject.Text(), "Fwd: ") || c.inReplyTo != "" ||
		!strings.Contains(c.body.Text(), "---------- Forwarded message ----------\nFrom: ") || !c.to.Focused(h.gtx) {
		t.Fatalf("forward: to %q subject %q focus %v\n%s", c.to.Text(), c.subject.Text(), c.to.Focused(h.gtx), c.body.Text())
	}
	h.noSend()
}

func TestOpenReplyNeedsAnOpenMessage(t *testing.T) {
	h := newDraftHarness(t)
	h.a.openReply(replyAll)
	if h.a.composeActive() || !h.a.statusErr {
		t.Fatalf("status %q", h.a.status)
	}
	openMessage(h.composeHarness, 1)
	h.a.openReply(replyOne)
	h.wait(func() bool { return h.a.composeActive() })
	h.a.compose.subject.SetText("mine")
	h.a.view = viewCompose
	h.a.openReply(replyForward)
	h.settleAll()
	if h.a.compose.subject.Text() != "mine" || !h.a.statusErr {
		t.Fatal("a second reply replaced the open draft")
	}
}

func TestStaleReplyAnswerIsDropped(t *testing.T) {
	h := newDraftHarness(t)
	openMessage(h.composeHarness, 1)
	mv := h.a.msg
	ds := h.a.dx()
	ds.replyGen = 5
	h.a.applyReply(4, replyOne, mv, nil) // an older request
	if h.a.composeActive() {
		t.Fatal("stale reply opened")
	}
	h.a.applyReply(5, replyOne, &messageView{}, nil) // another message is open now
	if h.a.composeActive() {
		t.Fatal("reply for another message opened")
	}
	h.a.applyReply(5, replyOne, mv, nil) // fine, without headers
	if !h.a.composeActive() || h.a.compose.inReplyTo != "" {
		t.Fatal("reply without headers should still open")
	}
}

func TestReplyFromAViewWithoutOrigin(t *testing.T) {
	h := newDraftHarness(t)
	h.longMessage() // a view made by hand: no account, folder or uid
	h.a.openReply(replyOne)
	if !h.a.composeActive() {
		t.Fatal("did not open")
	}
}
