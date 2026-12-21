package screens

import (
	"errors"
	"image"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

// fakeSender records calls and never touches anything. err is returned from
// every call; when gate is set a call blocks until it is closed.
type fakeSender struct {
	mu    sync.Mutex
	calls []SentMail
	err   error
	gate  chan struct{}
}

func (f *fakeSender) Send(email string, m core.Message) error {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, SentMail{From: email, To: m.To, Cc: m.Cc, Bcc: m.Bcc, Subject: m.Subject, Body: m.Body, InReplyTo: m.InReplyTo, References: m.References})
	return f.err
}

func (f *fakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// composeHarness is the harness plus a fake sender and a manual clock.
type composeHarness struct {
	*harness
	snd *fakeSender
	now time.Time
}

func newComposeHarness(t *testing.T) *composeHarness {
	h := &composeHarness{harness: newHarness(t), snd: &fakeSender{}, now: testNow}
	h.a.Now = func() time.Time { return h.now }
	h.a.SetSender(h.snd)
	return h
}

// wait runs queued results and frames until cond holds.
func (h *composeHarness) wait(cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			h.t.Fatal("condition not reached")
		}
		h.a.drain()
		h.frame()
		time.Sleep(time.Millisecond)
	}
}

func (h *composeHarness) combo(name key.Name, mods key.Modifiers) {
	h.r.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press}, key.Event{Name: name, Modifiers: mods, State: key.Release})
	h.frame()
	h.frame()
}

// insert types s into the focused editor whose text has n runes, as an
// edit event at the end (what the platform sends for typed characters).
func (h *composeHarness) insert(n int, s string) {
	h.r.Queue(key.EditEvent{Range: key.Range{Start: n, End: n}, Text: s})
	h.frame()
	h.frame()
}

func (h *composeHarness) click(p image.Point) {
	pt := f32.Pt(float32(p.X), float32(p.Y))
	h.r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pt},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pt},
	)
	h.frame()
}

// tab does what app.Window does for Tab: queue it as a system event and, when
// no widget asked for it, move focus.
func (h *composeHarness) tab(back bool) {
	mods := key.Modifiers(0)
	dir := key.FocusForward
	if back {
		mods, dir = key.ModShift, key.FocusBackward
	}
	h.r.WakeupTime() // clear the wakeup left by caret blink invalidations
	h.r.Queue(input.SystemEvent{Event: key.Event{Name: key.NameTab, Modifiers: mods, State: key.Press}})
	if _, handled := h.r.WakeupTime(); !handled {
		h.r.MoveFocus(dir)
	}
	h.frame()
	h.frame()
}

func runes(s string) int { return len([]rune(s)) }

// fill puts a sendable draft into the open compose.
func (h *composeHarness) fill() *composeState {
	c := h.a.compose
	c.to.SetTextEnd("grace@work.example.org")
	c.cc.SetTextEnd("alan@lists.example.org, X <x@example.net>")
	c.subject.SetText("Lunch?")
	c.body.SetText("Friday at noon?\nAda")
	h.frame()
	return c
}

func (h *composeHarness) openNew() *composeState {
	h.press("C")
	if !h.a.composeActive() {
		h.t.Fatal("c did not open compose")
	}
	return h.a.compose
}

// ---- open, reply prefill ----

func TestCOpensBlankComposeFromDefaultAccount(t *testing.T) {
	h := newComposeHarness(t)
	c := h.openNew()
	if c.reply || c.to.Text() != "" || c.body.Text() != "" || c.from.Value != "ada@example.org" {
		t.Fatalf("not a blank draft from the active account: %+v from=%q", c.reply, c.from.Value)
	}
	if !c.to.Focused(h.gtx) || !h.a.typing(h.gtx) || h.a.statusLine(h.gtx).Mode != "INSERT" {
		t.Fatal("To should have focus (INSERT mode)")
	}
	// c again keeps the current draft.
	c.subject.SetText("keep me")
	h.a.openCompose(nil)
	if h.a.compose != c {
		t.Fatal("a second compose replaced the draft")
	}
}

func TestAllAccountsDefaultsFromToFirstAccount(t *testing.T) {
	h := newComposeHarness(t)
	h.a.all = true
	h.a.openCompose(nil)
	if h.a.compose.from.Value != h.a.accounts[0].Email {
		t.Fatalf("from = %q", h.a.compose.from.Value)
	}
}

func TestReplySubjectNoStacking(t *testing.T) {
	for in, want := range map[string]string{
		"Lunch":       "Re: Lunch",
		"Re: Lunch":   "Re: Lunch",
		"RE : Lunch":  "RE : Lunch",
		"re:lunch":    "re:lunch",
		"  Re:  x  ":  "Re:  x",
		"Reply to me": "Re: Reply to me",
		"Regarding":   "Re: Regarding",
		"":            "Re:",
	} {
		if got := replySubject(in); got != want {
			t.Errorf("replySubject(%q) = %q, want %q", in, got, want)
		}
	}
}

func openMessage(h *composeHarness, mailIdx int) {
	h.t.Helper()
	a := h.a
	for i, it := range a.items {
		if !it.Divider && it.Index == mailIdx {
			a.list.SetCursor(i)
			a.openItem(i)
			if err := a.settle(2 * time.Second); err != nil {
				h.t.Fatal(err)
			}
			h.frame()
			return
		}
	}
	h.t.Fatalf("no mail %d", mailIdx)
}

func TestReplyPrefillAndCursor(t *testing.T) {
	h := newComposeHarness(t)
	openMessage(h, 1) // Alan Turing, "Meeting moved to Thursday"
	m := h.a.msg
	h.press("R")
	c := h.a.compose
	if !h.a.composeActive() || !c.reply {
		t.Fatal("r did not open a reply")
	}
	if c.to.Text() != "alan@lists.example.org" || c.subject.Text() != "Re: Meeting moved to Thursday" {
		t.Fatalf("to=%q subject=%q", c.to.Text(), c.subject.Text())
	}
	body := c.body.Text()
	if !strings.HasPrefix(body, "\n\nOn "+FullDate(m.Date)+", Alan Turing <alan@lists.example.org> wrote:\n> ") {
		t.Fatalf("body head: %q", body)
	}
	// Every body line is quoted.
	lines := strings.Split(strings.TrimSuffix(body[strings.Index(body, "wrote:\n")+len("wrote:\n"):], "\n"), "\n")
	src := strings.Split(strings.TrimRight(m.Body, "\n"), "\n")
	if len(lines) != len(src) {
		t.Fatalf("%d quoted lines, %d source lines", len(lines), len(src))
	}
	for i := range lines {
		if lines[i] != "> "+src[i] {
			t.Fatalf("line %d: %q vs %q", i, lines[i], src[i])
		}
	}
	// Cursor at the top of the body, and the body has the focus.
	if s, e := c.body.Selection(); s != 0 || e != 0 {
		t.Fatalf("caret at %d,%d", s, e)
	}
	if !c.body.Focused(h.gtx) {
		t.Fatal("body should have focus in a reply")
	}
	// Reply is from the account the message is in.
	if c.from.Value != h.a.sel.acct {
		t.Fatalf("from %q, message in %q", c.from.Value, h.a.sel.acct)
	}
}

func TestReplyWithoutOpenMessageSaysSo(t *testing.T) {
	h := newComposeHarness(t)
	h.press("R")
	if h.a.composeActive() || !h.a.statusErr || !strings.Contains(h.a.status, "open an email first") {
		t.Fatalf("status %q err=%v", h.a.status, h.a.statusErr)
	}
}

func TestReplyToReplySubjectDoesNotStack(t *testing.T) {
	h := newComposeHarness(t)
	openMessage(h, 0) // "Re: nanosecond cable lengths for the new rack"
	h.press("R")
	if got := h.a.compose.subject.Text(); got != "Re: nanosecond cable lengths for the new rack" {
		t.Fatalf("subject %q", got)
	}
}

// ---- dirty ----

func TestDirtyRules(t *testing.T) {
	h := newComposeHarness(t)
	c := h.openNew()
	if c.dirty() {
		t.Fatal("blank new draft is dirty")
	}
	c.subject.SetText("   \n ")
	c.body.SetText(" \n\t")
	if c.dirty() {
		t.Fatal("whitespace made a new draft dirty")
	}
	for name, set := range map[string]func(*composeState){
		"to":      func(c *composeState) { c.to.SetTextEnd("a@b.c") },
		"cc":      func(c *composeState) { c.cc.SetTextEnd("a@b.c") },
		"subject": func(c *composeState) { c.subject.SetText("x") },
		"body":    func(c *composeState) { c.body.SetText("x") },
	} {
		h.a.closeCompose()
		h.a.openCompose(nil)
		set(h.a.compose)
		if !h.a.compose.dirty() {
			t.Errorf("%s: not dirty", name)
		}
	}

	// A reply is clean until something differs from the prefill.
	h.a.closeCompose()
	openMessage(h, 1)
	h.press("R")
	c = h.a.compose
	if c.dirty() {
		t.Fatal("untouched reply is dirty")
	}
	c.body.Insert("\n  ") // whitespace only
	if c.dirty() {
		t.Fatal("whitespace made a reply dirty")
	}
	c.body.SetCaret(0, 0)
	c.body.Insert("Thanks!")
	if !c.dirty() {
		t.Fatal("typed reply is not dirty")
	}
	for name, set := range map[string]func(*composeState){
		"to":      func(c *composeState) { c.to.SetTextEnd(c.initTo + ", z@z.z") },
		"subject": func(c *composeState) { c.subject.SetText("Re: other") },
		"cc":      func(c *composeState) { c.cc.SetTextEnd("z@z.z") },
		"quote":   func(c *composeState) { c.body.SetText("") },
	} {
		h.a.closeCompose()
		openMessage(h, 1)
		h.press("R")
		set(h.a.compose)
		if !h.a.compose.dirty() {
			t.Errorf("reply %s: not dirty", name)
		}
	}
}

// ---- discard guard ----

func TestCleanComposeLeavesFreely(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	h.a.switchAccount("grace@work.example.org")
	if h.a.composeActive() || h.a.active != "grace@work.example.org" || h.a.view != viewMail {
		t.Fatal("a clean draft should not block switching account")
	}
}

func TestDirtyDraftBlocksEveryWayOut(t *testing.T) {
	ways := map[string]func(h *composeHarness){
		"switch account": func(h *composeHarness) { h.a.switchAccount("grace@work.example.org") },
		"all accounts":   func(h *composeHarness) { h.a.selectAll() },
		"open message":   func(h *composeHarness) { h.a.openItem(1) },
		"search":         func(h *composeHarness) { h.a.search.SetText("x"); h.a.submitSearch() },
		"folders click": func(h *composeHarness) {
			h.a.guarded(func() { h.a.view = viewMail; h.a.all = false })
		},
		"settings click": func(h *composeHarness) {
			h.a.guarded(func() { h.a.view = viewSettings })
		},
		"window close": func(h *composeHarness) {
			if h.a.CloseRequested() {
				h.t.Error("window close allowed with a dirty draft")
			}
		},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			h := newComposeHarness(t)
			c := h.openNew()
			c.subject.SetText("unsent words")
			acct, sel := h.a.active, h.a.sel
			way(h)
			if !h.a.composeActive() || h.a.compose != c || !c.discarding {
				t.Fatalf("not blocked: active=%v discarding=%v view=%v", h.a.composeActive(), c.discarding, h.a.view)
			}
			if h.a.active != acct || h.a.sel != sel || h.a.view != viewCompose {
				t.Fatal("navigation went ahead behind the question")
			}
			if c.subject.Text() != "unsent words" {
				t.Fatal("draft changed")
			}
			// keep editing: the draft stays and nothing runs later.
			h.a.keepEditing()
			if c.discarding || !h.a.composeActive() || c.pending != nil {
				t.Fatal("keep editing did not clear the question")
			}
		})
	}
}

func TestDiscardRunsTheBlockedNavigation(t *testing.T) {
	h := newComposeHarness(t)
	c := h.openNew()
	c.body.SetText("words")
	h.a.switchAccount("grace@work.example.org")
	if !c.discarding {
		t.Fatal("not asked")
	}
	h.frame() // draws the question
	h.a.discardCompose()
	if h.a.composeActive() || h.a.active != "grace@work.example.org" || h.a.view != viewMail {
		t.Fatalf("discard: compose=%v active=%q view=%v", h.a.composeActive(), h.a.active, h.a.view)
	}
}

func TestWindowCloseAfterDiscardCloses(t *testing.T) {
	h := newComposeHarness(t)
	closed := 0
	h.a.SetClose(func() { closed++ })
	c := h.openNew()
	c.body.SetText("words")
	if h.a.CloseRequested() {
		t.Fatal("dirty close allowed")
	}
	h.a.discardCompose()
	if closed != 1 {
		t.Fatalf("close func ran %d times", closed)
	}
	if !h.a.CloseRequested() {
		t.Fatal("close not allowed once the draft is gone")
	}
	// A clean compose does not block the window either.
	h.frame()
	h.frame()
	h.openNew()
	if !h.a.CloseRequested() || h.a.composeActive() {
		t.Fatal("clean compose blocked the window")
	}
}

func TestEscapeFlow(t *testing.T) {
	h := newComposeHarness(t)
	c := h.openNew()
	h.insert(0, "x@y.z")
	if c.to.Text() != "x@y.z" {
		t.Fatalf("typed %q", c.to.Text())
	}
	// First Escape only leaves the field.
	h.press(key.NameEscape)
	if !h.a.composeActive() || c.discarding || h.a.typing(h.gtx) {
		t.Fatalf("first Esc: active=%v discarding=%v typing=%v", h.a.composeActive(), c.discarding, h.a.typing(h.gtx))
	}
	// The next one asks; the draft is not discarded.
	h.press(key.NameEscape)
	if !h.a.composeActive() || !c.discarding {
		t.Fatal("second Esc did not ask")
	}
	// Esc again dismisses the question (keep editing), never discards.
	h.press(key.NameEscape)
	if !h.a.composeActive() || c.discarding || c.to.Text() != "x@y.z" {
		t.Fatal("third Esc discarded or kept asking")
	}
	// Ask again, then discard with the button path.
	h.press(key.NameEscape)
	if !c.discarding {
		t.Fatal("not asked again")
	}
	h.a.discardCompose()
	if h.a.composeActive() {
		t.Fatal("still composing after discard")
	}
}

func TestEscapeOnCleanDraftCloses(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	h.press(key.NameEscape) // leaves the field
	h.press(key.NameEscape) // closes
	if h.a.composeActive() || h.a.view != viewMail {
		t.Fatal("clean draft did not close on Esc")
	}
}

func TestSendingBlocksLeaving(t *testing.T) {
	h := newComposeHarness(t)
	h.snd.gate = make(chan struct{})
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	h.now = h.now.Add(time.Second)
	h.a.activateConfirm()
	if !c.sending {
		t.Fatal("not sending")
	}
	h.a.switchAccount("grace@work.example.org")
	h.press(key.NameEscape)
	if h.a.CloseRequested() || !h.a.composeActive() || h.a.active != "ada@example.org" {
		t.Fatal("left compose while sending")
	}
	close(h.snd.gate)
	h.wait(func() bool { return !h.a.composeActive() })
}

// ---- keys ----

func TestComposeTypingDoesNotTriggerGlobalKeys(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	h.tab(false) // To -> next field
	c := h.a.compose
	c0 := h.a.cursorMail()
	// Typing letters that are global keys: they are text here.
	n := 0
	for _, ch := range "jkcr/" {
		h.r.Queue(key.Event{Name: key.Name(strings.ToUpper(string(ch))), State: key.Press},
			key.EditEvent{Range: key.Range{Start: n, End: n}, Text: string(ch)})
		n++
		h.frame()
		h.frame()
	}
	field := c.cc.Text() + c.subject.Text() + c.to.Text()
	if field != "jkcr/" {
		t.Fatalf("typed text %q", field)
	}
	if h.a.cursorMail() != c0 || h.a.compose != c || h.a.search.Focused(h.gtx) {
		t.Fatal("a global key fired while typing")
	}
}

func TestListKeysAreOffWhileComposing(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	h.press(key.NameEscape) // leave the field: nothing focused, still composing
	c0 := h.a.cursorMail()
	for _, k := range []key.Name{"J", "K", key.NameReturn, "/"} {
		h.press(k)
	}
	if h.a.cursorMail() != c0 || h.a.sel.ok || h.a.search.Focused(h.gtx) {
		t.Fatal("list keys acted behind compose")
	}
}

func TestTabMovesThroughFields(t *testing.T) {
	h := newComposeHarness(t)
	c := h.openNew()
	order := []func() bool{
		func() bool { return c.cc.Focused(h.gtx) },
		func() bool { return c.bcc.Focused(h.gtx) },
		func() bool { return c.subject.Focused(h.gtx) },
		func() bool { return c.body.Focused(h.gtx) },
	}
	for i, at := range order {
		h.tab(false)
		if !at() {
			t.Logf("focus: to=%v cc=%v subj=%v body=%v from=%v send=%v", c.to.Focused(h.gtx), c.cc.Focused(h.gtx), c.subject.Focused(h.gtx), c.body.Focused(h.gtx), c.from.Focused(h.gtx), c.sendBtn.Focused(h.gtx))
			t.Fatalf("tab %d: wrong field has focus", i+1)
		}
	}
}

// ---- confirm flow ----

func TestEditSendOnlyMovesToConfirm(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	if c.step != stepConfirm || h.snd.count() != 0 {
		t.Fatal("edit step send must only open the confirm step")
	}
	h.a.composeBack()
	if c.step != stepEdit || c.to.Text() == "" {
		t.Fatal("back lost the draft")
	}
}

func TestSendDisabledWithoutTo(t *testing.T) {
	h := newComposeHarness(t)
	c := h.openNew()
	c.cc.SetTextEnd("x@y.z")
	h.frame()
	if !c.sendBtn.Disabled {
		t.Fatal("send enabled with an empty To")
	}
	c.to.SetTextEnd("  ")
	h.frame()
	if !c.sendBtn.Disabled {
		t.Fatal("send enabled with a blank To")
	}
	c.to.SetTextEnd("a@b.c")
	h.frame()
	if c.sendBtn.Disabled {
		t.Fatal("send disabled with a To")
	}
}

func TestLocalValidation(t *testing.T) {
	cases := []struct {
		to, cc, subject, from, want string
	}{
		{"", "", "s", "ada@example.org", "no recipients"},
		{" , ; ", "", "s", "ada@example.org", "no recipients"},
		{"nope", "", "s", "ada@example.org", "invalid address"},
		{"a@b.c", "also nope", "s", "ada@example.org", "invalid address"},
		{"a@b.c", "", "s\rBcc: x@y.z", "ada@example.org", "one line"},
		{"a@b.c", "", "s", "ghost@example.org", "account missing"},
		{"a@b.c; D <d@e.f>", "g@h.i", "s", "ada@example.org", ""},
	}
	for _, tc := range cases {
		h := newComposeHarness(t)
		c := h.openNew()
		c.to.SetTextEnd(tc.to)
		c.cc.SetTextEnd(tc.cc)
		c.subject.SetText(tc.subject)
		c.from.Value = tc.from
		got := h.a.localCheck()
		if tc.want == "" && got != "" || tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("%+v: got %q", tc, got)
		}
		h.a.composeToConfirm()
		if (tc.want == "") != (c.step == stepConfirm) {
			t.Errorf("%+v: step %v", tc, c.step)
		}
		if h.snd.count() != 0 {
			t.Fatal("validation sent something")
		}
	}
}

func TestConfirmGateAndSingleSend(t *testing.T) {
	h := newComposeHarness(t)
	h.snd.gate = make(chan struct{})
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	h.frame()
	if !c.confirmBtn.Disabled || c.confirmBtn.Label != "wait..." {
		t.Fatalf("gate not shown: disabled=%v label=%q", c.confirmBtn.Disabled, c.confirmBtn.Label)
	}
	// Inside the 600 ms window an activation does nothing.
	h.now = h.now.Add(599 * time.Millisecond)
	h.a.activateConfirm()
	if c.sending {
		t.Fatal("sent inside the 600 ms gate")
	}
	h.now = h.now.Add(2 * time.Millisecond)
	h.frame()
	if c.confirmBtn.Disabled || c.confirmBtn.Label != "send" {
		t.Fatalf("not ready after the gate: disabled=%v label=%q", c.confirmBtn.Disabled, c.confirmBtn.Label)
	}
	// Two activations in one frame (double click): one send.
	h.a.activateConfirm()
	h.a.activateConfirm()
	h.frame()
	if !c.sending || c.confirmBtn.Label != "sending..." || !c.confirmBtn.Disabled || !c.backBtn.Disabled {
		t.Fatalf("sending state not shown: %q", c.confirmBtn.Label)
	}
	// Still in flight: more activations are ignored.
	h.a.activateConfirm()
	close(h.snd.gate)
	h.wait(func() bool { return !h.a.composeActive() })
	h.a.activateConfirm()
	time.Sleep(20 * time.Millisecond)
	if n := h.snd.count(); n != 1 {
		t.Fatalf("%d sends, want exactly 1", n)
	}
	got := h.snd.calls[0]
	if got.From != "ada@example.org" || strings.Join(got.To, "|") != "grace@work.example.org" ||
		strings.Join(got.Cc, "|") != "alan@lists.example.org|X <x@example.net>" ||
		got.Subject != "Lunch?" || got.Body != "Friday at noon?\nAda" {
		t.Fatalf("wrong message: %+v", got)
	}
}

func TestSuccessClosesComposeAndNotes(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	h.now = h.now.Add(time.Second)
	h.a.activateConfirm()
	h.wait(func() bool { return !h.a.composeActive() })
	if h.a.view != viewMail || h.a.compose != nil {
		t.Fatal("compose still open")
	}
	if !c.done {
		t.Fatal("done guard not set")
	}
	if !strings.HasPrefix(h.a.sentNote, "sent to grace@work.example.org, alan@lists.example.org, x@example.net") {
		t.Fatalf("note %q", h.a.sentNote)
	}
	sl := h.a.statusLine(h.gtx)
	found := false
	for _, s := range sl.Right {
		found = found || s.Text == h.a.sentNote
	}
	if !found {
		t.Fatalf("no status segment: %+v", sl.Right)
	}
	// The addresses are now autofill contacts for the session.
	got := map[string]bool{}
	for _, ct := range h.a.contacts() {
		got[ct.Addr] = true
	}
	if !got["x@example.net"] || !got["alan@lists.example.org"] {
		t.Fatalf("sent addresses not in contacts: %v", got)
	}
	// The segment expires.
	h.now = h.now.Add(sentTTL + time.Second)
	h.frame()
	if h.a.sentNote != "" {
		t.Fatal("note did not expire")
	}
	// The finished draft cannot send again, even if it is put back.
	h.a.compose, h.a.view = c, viewCompose
	c.step = stepConfirm
	h.a.activateConfirm()
	time.Sleep(20 * time.Millisecond)
	if h.snd.count() != 1 {
		t.Fatal("a finished draft sent again")
	}
}

func TestFailureShowsGenericTextAndNeverRetries(t *testing.T) {
	h := newComposeHarness(t)
	h.snd.err = errors.New("535 SECRET-SERVER-TEXT bad credentials for ada")
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	h.now = h.now.Add(time.Second)
	h.a.activateConfirm()
	h.wait(func() bool { return !c.sending })
	if c.err != sendFailedText || !h.a.composeActive() || c.step != stepConfirm {
		t.Fatalf("err=%q active=%v step=%v", c.err, h.a.composeActive(), c.step)
	}
	if strings.Contains(c.err, "SECRET") || strings.Contains(h.a.status, "SECRET") {
		t.Fatal("server text leaked")
	}
	if c.done {
		t.Fatal("failed send marked done")
	}
	// The gate is armed again: an immediate activation does nothing.
	h.a.activateConfirm()
	if c.sending || h.snd.count() != 1 {
		t.Fatal("gate was not re-armed after a failure")
	}
	// Time passes, frames run: nothing is sent again by itself.
	for i := 0; i < 5; i++ {
		h.now = h.now.Add(2 * time.Second)
		h.frame()
		time.Sleep(5 * time.Millisecond)
	}
	if h.snd.count() != 1 {
		t.Fatalf("%d sends after a failure, want 1 (no auto retry)", h.snd.count())
	}
	if h.a.sentNote != "" || len(h.a.sentTo) != 0 {
		t.Fatal("failure recorded as sent")
	}
	// A manual retry after the gate works once.
	h.a.activateConfirm()
	h.wait(func() bool { return !c.sending })
	if h.snd.count() != 2 {
		t.Fatalf("manual retry: %d sends", h.snd.count())
	}
}

func TestNoSenderFailsGenerically(t *testing.T) {
	h := newComposeHarness(t)
	h.a.SetSender(nil)
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	h.now = h.now.Add(time.Second)
	h.a.activateConfirm()
	if c.sending || c.err != sendFailedText {
		t.Fatalf("sending=%v err=%q", c.sending, c.err)
	}
}

// findAndClick clicks down a column of the reader panel until pred holds.
func (h *composeHarness) clickColumn(x int, pred func() bool) bool {
	for y := 100; y < 760; y += 3 {
		h.click(image.Pt(x, y))
		h.frame()
		if pred() {
			return true
		}
	}
	return false
}

func TestMouseClickOnConfirmButtonSendsOnce(t *testing.T) {
	h := newComposeHarness(t)
	h.snd.gate = make(chan struct{})
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	h.now = h.now.Add(time.Second)
	h.frame()
	h.frame()
	// The confirm button is the first thing clickable in the panel, far left.
	if !h.clickColumn(660, func() bool { return c.sending }) {
		t.Fatal("clicking the confirm button did not start a send")
	}
	// A second click and a key while in flight add nothing.
	h.click(image.Pt(660, 266))
	c.confirmBtn.Focus(h.gtx)
	h.frame()
	h.combo(key.NameReturn, 0)
	close(h.snd.gate)
	h.wait(func() bool { return !h.a.composeActive() })
	time.Sleep(20 * time.Millisecond)
	if h.snd.count() != 1 {
		t.Fatalf("%d sends", h.snd.count())
	}
}

func TestClickPlusEnterInOneFrameSendsOnce(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	h.now = h.now.Add(time.Second)
	h.frame()
	h.frame()
	c.confirmBtn.Focus(h.gtx)
	h.frame()
	h.frame()
	if !c.confirmBtn.Focused(h.gtx) {
		t.Fatal("confirm button not focused")
	}
	// Find where the button is, without sending: probe with the back button
	// disabled out of the way is not possible, so click-scan but stop at the
	// first activation using a gate.
	h.snd.gate = make(chan struct{})
	pt := image.Pt(660, 0)
	for y := 100; y < 760; y += 3 {
		pt.Y = y
		fp := f32.Pt(float32(pt.X), float32(pt.Y))
		h.r.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: fp},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: fp},
			key.Event{Name: key.NameReturn, State: key.Press},
			key.Event{Name: key.NameReturn, State: key.Release},
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: fp},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: fp},
		)
		h.frame()
		h.frame()
		if c.sending {
			break
		}
		c.confirmBtn.Focus(h.gtx)
		h.frame()
	}
	if !c.sending {
		t.Fatal("never activated")
	}
	close(h.snd.gate)
	h.wait(func() bool { return !h.a.composeActive() })
	time.Sleep(20 * time.Millisecond)
	if h.snd.count() != 1 {
		t.Fatalf("%d sends from click+Enter+click", h.snd.count())
	}
}

func TestKeyboardActivationNeedsFocusOnConfirmButton(t *testing.T) {
	h := newComposeHarness(t)
	h.openNew()
	c := h.fill()
	h.a.composeToConfirm()
	h.now = h.now.Add(time.Second)
	h.frame()
	h.frame()
	// With nothing focused no key sends: not Enter, Space, ctrl+Enter, ctrl+S,
	// c, r, y, Tab-then-nothing.
	h.press(key.NameEscape) // back to edit? it must not send either way
	h.a.composeToConfirm()
	h.frame()
	h.frame()
	for _, k := range []struct {
		n key.Name
		m key.Modifiers
	}{
		{key.NameReturn, 0}, {key.NameEnter, 0}, {key.NameSpace, 0}, {key.NameReturn, key.ModCtrl},
		{"S", key.ModCtrl}, {"C", 0}, {"R", 0}, {"Y", 0}, {key.NameTab, 0}, {key.NameReturn, key.ModShift},
	} {
		h.combo(k.n, k.m)
		if h.snd.count() != 0 {
			t.Fatalf("key %v+%v sent", k.m, k.n)
		}
	}
	// Enter on the edit step's send button only goes to the confirm step.
	h.a.composeBack()
	h.frame()
	c.sendBtn.Focus(h.gtx)
	h.frame()
	h.frame()
	h.combo(key.NameReturn, 0)
	if c.step != stepConfirm || h.snd.count() != 0 {
		t.Fatalf("Enter on edit send: step=%v sends=%d", c.step, h.snd.count())
	}
	// The same key, straight away, on the confirm step (button disabled).
	h.combo(key.NameReturn, 0)
	h.combo(key.NameSpace, 0)
	if h.snd.count() != 0 || c.sending {
		t.Fatal("Enter inside the gate sent")
	}
	// After the gate, Enter with the button focused sends once.
	h.now = h.now.Add(time.Second)
	h.frame()
	c.confirmBtn.Focus(h.gtx)
	h.frame()
	h.frame()
	h.combo(key.NameReturn, 0)
	h.wait(func() bool { return !h.a.composeActive() })
	if h.snd.count() != 1 {
		t.Fatalf("%d sends", h.snd.count())
	}
}

func TestNoSendUntilConfirmedAcrossFlows(t *testing.T) {
	h := newComposeHarness(t)
	openMessage(h, 1)
	h.press("R")
	c := h.a.compose
	c.body.SetCaret(0, 0)
	c.body.Insert("ok")
	h.a.composeToConfirm()
	h.a.composeBack()
	h.press(key.NameEscape)
	h.press(key.NameEscape)
	h.a.keepEditing()
	h.a.discardCompose()
	h.a.switchAccount("grace@work.example.org")
	h.a.CloseRequested()
	if h.snd.count() != 0 {
		t.Fatal("something other than the confirm button sent")
	}
}

// ---- demo sender ----

func TestDemoSenderRecordsAndNeverSendsAnywhere(t *testing.T) {
	d := demoNoLatency()
	d.SendDelay = 0
	if err := d.Send("ada@example.org", core.Message{To: []string{"a@b.c"}, Cc: []string{"d@e.f"}, Subject: "s", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	got := d.Sent()
	if len(got) != 1 || got[0].Subject != "s" || got[0].Cc[0] != "d@e.f" {
		t.Fatalf("%+v", got)
	}
}

func TestDemoComposeEndToEnd(t *testing.T) {
	d := demoNoLatency()
	d.SendDelay = 0
	a := newTestApp(t, d)
	a.SetSender(d)
	now := testNow
	a.Now = func() time.Time { return now }
	a.Start()
	if err := a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	a.openCompose(nil)
	c := a.compose
	c.to.SetTextEnd("grace@work.example.org")
	c.subject.SetText("hi")
	a.composeToConfirm()
	now = now.Add(time.Second)
	a.activateConfirm()
	deadline := time.Now().Add(2 * time.Second)
	for a.composeActive() && time.Now().Before(deadline) {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	if a.composeActive() || len(d.Sent()) != 1 {
		t.Fatalf("compose=%v sent=%d", a.composeActive(), len(d.Sent()))
	}
}

// ---- contacts ----

func TestContactsDedupeAndSessionAddresses(t *testing.T) {
	a := newTestApp(t, demoNoLatency())
	a.mails = []mail.Summary{
		{From: "Grace Hopper", FromAddr: "Grace@Work.example.org"},
		{From: "grace@work.example.org", FromAddr: "grace@work.example.org"},
		{From: "Bob", FromAddr: "bob@example.org"},
		{From: "none", FromAddr: ""},
	}
	a.sentTo = []string{"Zed <zed@example.org>", "bob@example.org", "BOB@example.org"}
	got := a.contacts()
	var addrs []string
	for _, c := range got {
		addrs = append(addrs, c.Addr+"/"+c.Name)
	}
	want := "zed@example.org/|bob@example.org/Bob|Grace@Work.example.org/Grace Hopper"
	if strings.Join(addrs, "|") != want {
		t.Fatalf("\ngot  %s\nwant %s", strings.Join(addrs, "|"), want)
	}
}

func TestAutofillInComposeEscapeAndTab(t *testing.T) {
	h := newComposeHarness(t)
	c := h.openNew()
	h.insert(0, "marg")
	if !c.to.ListShown() || len(c.to.Matches()) == 0 || c.to.Matches()[0].Addr != "margaret@example.org" {
		t.Fatalf("no suggestions from the loaded inbox: %v", c.to.Matches())
	}
	// Escape closes only the list: still typing, still composing, no question.
	h.press(key.NameEscape)
	if c.to.ListShown() || !c.to.Focused(h.gtx) || !h.a.composeActive() || c.discarding {
		t.Fatalf("esc with list: shown=%v focused=%v active=%v discarding=%v",
			c.to.ListShown(), c.to.Focused(h.gtx), h.a.composeActive(), c.discarding)
	}
	// The next Escape leaves the field.
	h.press(key.NameEscape)
	if h.a.typing(h.gtx) || c.discarding || !h.a.composeActive() {
		t.Fatal("second Esc should only leave the field")
	}
	// Back in the field, typing again; Tab accepts instead of moving focus.
	c.to.Focus(h.gtx)
	h.frame()
	h.frame()
	h.insert(runes(c.to.Text()), "a")
	h.tab(false)
	if c.to.Text() != "margaret@example.org, " || !c.to.Focused(h.gtx) {
		t.Fatalf("tab accept: %q focused=%v", c.to.Text(), c.to.Focused(h.gtx))
	}
	// A sent-to address is offered too.
	h.a.sentTo = []string{"zelda@example.org"}
	h.insert(runes(c.to.Text()), "zel")
	if len(c.to.Matches()) != 1 || c.to.Matches()[0].Addr != "zelda@example.org" {
		t.Fatalf("session contact missing: %v", c.to.Matches())
	}
}
