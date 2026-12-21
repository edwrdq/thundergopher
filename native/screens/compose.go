package screens

import (
	"regexp"
	"strings"
	"time"

	"gioui.org/layout"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/native/ui"
)

// The compose view (frontend/src/Compose.tsx). This file is the edit step and
// everything around the draft: opening, reply prefill, autofill contacts, the
// dirty rule and the discard guard. The confirm step and the one place that
// sends are in compose_confirm.go.
//
// Rules:
//   - Nothing here sends. Only compose_confirm.go's doSend does, and only from
//     the confirm button's activation.
//   - Leaving a draft that is dirty is always asked about (guard).
//   - The view is on screen exactly while a.view == viewCompose; a.compose
//     is nil otherwise.

// composeStep is the compose step: edit, or confirm.
type composeStep uint8

const (
	stepEdit composeStep = iota
	stepConfirm
)

// focusTarget is a focus request applied at the next layout.
type focusTarget uint8

const (
	focusNone focusTarget = iota
	focusTo
	focusBody
)

// composeState is one draft. A new one is made for every compose, so no focus
// or text leaks from an earlier draft.
type composeState struct {
	reply bool
	// What a reply was prefilled with: it only counts as a draft once
	// something differs.
	initTo, initSubject, initBody string
	initCc, initBcc               string

	step composeStep

	from    ui.Picker
	to, cc  ui.RecipientInput
	bcc     ui.RecipientInput
	subject ui.Input
	body    ui.TextArea

	panel                        ui.Panel
	sendBtn, confirmBtn, backBtn ui.Button
	discardBtn, keepBtn          ui.Button

	// confirmAt is when the confirm button becomes enabled.
	confirmAt time.Time
	// sending is the synchronous re-entrancy guard. It is set before the send
	// goroutine starts and, after a failure, cleared again. done is set after
	// a success and never cleared for this draft.
	sending, done bool
	// err is a short message for the panel; never text from the server.
	err string

	discarding bool
	// pending runs after "discard" (the navigation that was blocked).
	pending func()
	focus   focusTarget

	// Threading headers of a reply or forward, and the stored draft this
	// compose was opened from or last saved to. None of them sends anything.
	inReplyTo  string
	references []string
	draft      *draftRef

	// sent is set when the message was delivered, before its stored draft is
	// deleted. From then on autosave and draft saves for this compose do
	// nothing, and a save that was still in flight removes its own result.
	sent bool

	// label names what this compose is for in the panel title: "reply",
	// "reply all", "forward" or "draft". Empty for a plain new message.
	label string
	// saved is what the stored draft holds, once one was stored: the baseline
	// of the discard question, so leaving right after a save asks nothing.
	saved *draftSnap
}

// composeInit is the prefill of a reply.
type composeInit struct {
	account, to, subject, body string
	cc, bcc                    string
	inReplyTo                  string
	references                 []string
	draft                      *draftRef
	label                      string
}

func (a *App) composeActive() bool { return a.view == viewCompose && a.compose != nil }

func accountLabel(ac config.Account) string {
	if ac.Name != "" {
		return ac.Name + " <" + ac.Email + ">"
	}
	return ac.Email
}

func (a *App) newCompose(in *composeInit) *composeState {
	c := &composeState{reply: in != nil}
	for _, ac := range a.accounts {
		c.from.Options = append(c.from.Options, ui.PickerOption{Value: ac.Email, Label: accountLabel(ac)})
	}
	// From defaults to the active account (the first one in all-accounts mode).
	// A reply is sent from the account the message arrived in.
	switch {
	case in != nil && core.AcctIndex(a.accounts, in.account) >= 0:
		c.from.Value = a.accounts[core.AcctIndex(a.accounts, in.account)].Email
	case !a.all && a.activeIndex() >= 0:
		c.from.Value = a.accounts[a.activeIndex()].Email
	case len(a.accounts) > 0:
		c.from.Value = a.accounts[0].Email
	}
	c.to.Placeholder = "a@example.com, b@example.com"
	c.cc.Placeholder = "a@example.com, b@example.com"
	c.bcc.Placeholder = "hidden recipients, never shown to others"
	c.to.Contacts, c.cc.Contacts, c.bcc.Contacts = a.contacts, a.contacts, a.contacts
	c.sendBtn.Label, c.sendBtn.Emphasis = "send", true
	c.confirmBtn.Label, c.confirmBtn.Emphasis = "send", true
	c.backBtn.Label = "back"
	c.discardBtn.Label, c.keepBtn.Label = "discard", "keep editing"
	c.focus = focusTo
	if in != nil {
		c.initTo, c.initSubject, c.initBody = in.to, in.subject, in.body
		c.initCc, c.initBcc = in.cc, in.bcc
		c.inReplyTo, c.references, c.draft, c.label = in.inReplyTo, in.references, in.draft, in.label
		c.to.SetTextEnd(in.to)
		if in.cc != "" {
			c.cc.SetTextEnd(in.cc)
		}
		if in.bcc != "" {
			c.bcc.SetTextEnd(in.bcc)
		}
		c.subject.SetText(in.subject)
		c.body.SetText(in.body) // caret at the top, above the quote
		c.focus = focusBody
	}
	return c
}

// openCompose opens compose (a new draft, or a reply when in is set). With a
// compose already open it does nothing, so the current draft is kept.
//
// Only fills the form: sending needs the send button and its confirm step.
func (a *App) openCompose(in *composeInit) {
	if a.composeActive() {
		return
	}
	a.compose = a.newCompose(in)
	a.view = viewCompose
}

// closeCompose drops the draft and returns to mail. Callers check the guard
// first; this does not ask.
func (a *App) closeCompose() {
	a.compose = nil
	if a.view == viewCompose {
		a.view = viewMail
	}
}

var reSubjectRe = regexp.MustCompile(`(?i)^re\s*:`)

// replySubject is "Re: " + subject, unless it already starts with "re:" (any
// case, optional spaces before the colon), so replies never stack.
func replySubject(subject string) string {
	s := strings.TrimSpace(subject)
	if reSubjectRe.MatchString(s) {
		return s
	}
	return strings.TrimSpace("Re: " + s)
}

// quoteLines prefixes every line of text with "> ".
func quoteLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	return strings.Join(lines, "\n")
}

// replyBody is two blank lines, "On <date>, <from> wrote:" and the plain body
// quoted. The caret is put at the top, above the quote.
func replyBody(m *messageView) string {
	from := m.FromAddr
	switch {
	case m.From != "" && m.FromAddr != "" && m.From != m.FromAddr:
		from = m.From + " <" + m.FromAddr + ">"
	case from == "":
		from = m.From
	}
	b := "\n\nOn " + FullDate(m.Date) + ", " + from + " wrote:"
	if strings.TrimSpace(m.Body) != "" {
		b += "\n" + quoteLines(strings.TrimRight(m.Body, "\n"))
	}
	return b
}

// replyToOpen opens compose with a reply to the open message (key r).
func (a *App) replyToOpen() { a.openReply(replyOne) }

// contacts are the To/Cc autofill candidates: addresses sent to this session,
// then the senders in the loaded list, one entry per address (App.tsx).
func (a *App) contacts() []ui.Contact {
	var out []ui.Contact
	at := map[string]int{}
	for _, s := range a.sentTo {
		addr := ui.BareAddr(s)
		if addr == "" {
			continue
		}
		k := strings.ToLower(addr)
		if i, ok := at[k]; ok {
			out[i] = ui.Contact{Addr: addr}
			continue
		}
		at[k] = len(out)
		out = append(out, ui.Contact{Addr: addr})
	}
	for _, m := range a.mails {
		if m.FromAddr == "" {
			continue
		}
		k := strings.ToLower(m.FromAddr)
		name := ""
		if m.From != m.FromAddr {
			name = m.From
		}
		if i, ok := at[k]; ok {
			if out[i].Name == "" {
				out[i] = ui.Contact{Name: name, Addr: m.FromAddr}
			}
			continue
		}
		at[k] = len(out)
		out = append(out, ui.Contact{Name: name, Addr: m.FromAddr})
	}
	return out
}

// dirty is Compose.tsx's rule. A reply is a draft only once something differs
// from its prefill (Cc and Bcc count only when they differ). A new message is a draft when
// to, cc, subject or body has non-whitespace.
func (c *composeState) dirty() bool {
	to, cc, bcc, subj, body := c.to.Text(), c.cc.Text(), c.bcc.Text(), c.subject.Text(), c.body.Text()
	if s := c.saved; s != nil {
		t := strings.TrimSpace
		return t(to) != t(s.to) || t(cc) != t(s.cc) || t(bcc) != t(s.bcc) || subj != s.subject || t(body) != t(s.body)
	}
	if c.reply {
		return to != c.initTo || subj != c.initSubject || strings.TrimSpace(cc) != strings.TrimSpace(c.initCc) || strings.TrimSpace(bcc) != strings.TrimSpace(c.initBcc) ||
			strings.TrimSpace(body) != strings.TrimSpace(c.initBody)
	}
	return strings.TrimSpace(to) != "" || strings.TrimSpace(cc) != "" || strings.TrimSpace(bcc) != "" ||
		strings.TrimSpace(subj) != "" || strings.TrimSpace(body) != ""
}

func (c *composeState) typing(gtx layout.Context) bool {
	return c.to.Focused(gtx) || c.cc.Focused(gtx) || c.bcc.Focused(gtx) || c.subject.Focused(gtx) || c.body.Focused(gtx)
}

// widgetFocused: a button or the From picker has focus (they handle Enter
// and Space themselves).
func (c *composeState) widgetFocused(gtx layout.Context) bool {
	return c.sendBtn.Focused(gtx) || c.confirmBtn.Focused(gtx) || c.backBtn.Focused(gtx) ||
		c.discardBtn.Focused(gtx) || c.keepBtn.Focused(gtx) || c.from.Focused(gtx)
}

// ownsEscape: a widget inside compose needs Escape for itself (closing the
// From list or a suggestion list), so the global Escape must stay out.
func (c *composeState) ownsEscape() bool {
	return c.from.Open() || c.to.ListShown() || c.cc.ListShown()
}

// guard decides whether the caller may leave the compose view now. With no
// compose, or a draft that is not dirty (it is then closed), it returns true.
// Otherwise it returns false: the discard question is shown and then runs
// after "discard". While a send is in flight leaving is not allowed at all.
//
// Every way out of compose goes through here: opening a message, switching
// account, all accounts, the folders, settings, search, Escape and the window
// close button.
func (a *App) guard(then func()) bool {
	if !a.composeActive() {
		return true
	}
	c := a.compose
	if c.sending {
		a.say("sending... please wait", false)
		return false
	}
	if !c.dirty() {
		a.closeCompose()
		return true
	}
	c.discarding, c.pending = true, then
	return false
}

// guarded runs f unless the draft blocks it.
func (a *App) guarded(f func()) {
	if a.guard(f) {
		f()
	}
}

// discardCompose is the "discard" button: the draft goes and the blocked
// navigation, if any, runs.
func (a *App) discardCompose() {
	c := a.compose
	if c == nil || c.sending {
		return
	}
	p := c.pending
	a.closeCompose()
	if p != nil {
		p()
	}
}

// keepEditing is "keep editing": the question goes away, the draft stays.
func (a *App) keepEditing() {
	if c := a.compose; c != nil {
		c.discarding, c.pending = false, nil
	}
}

// composeEscape is Escape with nothing being typed in: the first Escape has
// already left the field. It never discards silently.
func (a *App) composeEscape() {
	c := a.compose
	switch {
	case c == nil || c.sending:
	case c.discarding:
		a.keepEditing()
	case c.step == stepConfirm:
		a.composeBack()
	default:
		a.guarded(func() {})
	}
}

// CloseRequested is called when the window manager asks to close the window.
// It returns whether the window may close now. With a dirty draft (or a send
// in flight) it returns false and asks; "discard" then closes the window
// through the function given to SetClose.
func (a *App) CloseRequested() bool {
	return a.guard(func() {
		if a.quit != nil {
			a.quit()
		}
	})
}

// SetClose sets the function that closes the window (after a discarded draft).
func (a *App) SetClose(f func()) { a.quit = f }

// ---- layout ----

func (a *App) layoutCompose(gtx layout.Context) {
	env := &a.Env
	th := env.Th
	c := a.compose
	c.panel.Focused = a.panelFocused(gtx, areaReader)
	a.composeEvents(gtx)
	switch {
	case c.step == stepConfirm:
		c.panel.Label = "confirm send"
	case c.label != "":
		c.panel.Label = "compose — " + c.label
	case c.reply:
		c.panel.Label = "compose — reply"
	default:
		c.panel.Label = "compose"
	}
	c.panel.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		top := gtx.Sp(th.Em(0.75)) // .compose-view padding-top
		return layout.Inset{Top: dp(gtx, top)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if len(a.accounts) == 0 {
				return wrapText(gtx, env, "no accounts yet · open settings", th.Text4)
			}
			if c.step == stepConfirm {
				return a.layoutConfirm(gtx)
			}
			return a.layoutEdit(gtx)
		})
	})
}

// field is `.field`: a Text4 FsSM label over the control.
func (a *App) field(gtx layout.Context, label string, w layout.Widget) layout.Dimensions {
	env := &a.Env
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, label, env.Th.Text4) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Dp(2)) }),
		layout.Rigid(w),
	)
}

// bodyMinEm is the least height of the body box, in em. It normally fills the
// rest of the panel (at least 14em on a normal window).
const bodyMinEm = 6

func (a *App) layoutEdit(gtx layout.Context) layout.Dimensions {
	env := &a.Env
	th := env.Th
	c := a.compose
	gap := gtx.Dp(th.Gap)

	g := func() layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gap) })
	}
	kids := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.field(gtx, "from", func(gtx layout.Context) layout.Dimensions { return c.from.Layout(gtx, env) })
		}), g(),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.field(gtx, "to", func(gtx layout.Context) layout.Dimensions { return c.to.Layout(gtx, env) })
		}), g(),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.field(gtx, "cc", func(gtx layout.Context) layout.Dimensions { return c.cc.Layout(gtx, env) })
		}), g(),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.field(gtx, "bcc", func(gtx layout.Context) layout.Dimensions { return c.bcc.Layout(gtx, env) })
		}), g(),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.field(gtx, "subject", func(gtx layout.Context) layout.Dimensions { return c.subject.Layout(gtx, env) })
		}), g(),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return a.field(gtx, "body", func(gtx layout.Context) layout.Dimensions {
				h := max(gtx.Sp(th.Em(bodyMinEm)), gtx.Constraints.Max.Y)
				gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
				return c.body.Layout(gtx, env)
			})
		}),
	}
	if c.err != "" {
		kids = append(kids, g(), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return wrapText(gtx, env, c.err, th.Red)
		}))
	}
	kids = append(kids, g(), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		if c.discarding {
			return a.layoutDiscard(gtx)
		}
		return c.sendBtn.Layout(gtx, env)
	}))
	g2 := gtx
	g2.Constraints.Min.Y = g2.Constraints.Max.Y
	return layout.Flex{Axis: layout.Vertical}.Layout(g2, kids...)
}

// layoutDiscard is the inline question "discard draft?  [discard] [keep editing]".
func (a *App) layoutDiscard(gtx layout.Context) layout.Dimensions {
	env := &a.Env
	c := a.compose
	gap := gtx.Dp(8)
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, "discard draft?", env.Th.Text3) }),
		layout.Rigid(layout.Spacer{Width: dp(gtx, gap)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.discardBtn.Layout(gtx, env) }),
		layout.Rigid(layout.Spacer{Width: dp(gtx, gap)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.keepBtn.Layout(gtx, env) }),
	)
}

// splitRecipients splits a To/Cc field on "," and ";", dropping blanks.
func splitRecipients(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// composeEvents runs the button clicks and focus requests of this frame. It
// runs before anything is laid out: a click is consumed by the first Clicked
// or Layout call on a button, so Clicked must come first.
func (a *App) composeEvents(gtx layout.Context) {
	c := a.compose
	if len(a.accounts) == 0 {
		return
	}
	switch {
	case c.discarding:
		if c.discardBtn.Clicked(gtx) {
			a.discardCompose()
			return
		}
		if c.keepBtn.Clicked(gtx) {
			a.keepEditing()
		}
	case c.step == stepConfirm:
		ready := !a.Now().Before(c.confirmAt)
		c.confirmBtn.Disabled = c.sending || !ready
		c.backBtn.Disabled = c.sending
		for c.confirmBtn.Clicked(gtx) {
			// A second click in the same frame reaches the guard and is a no-op.
			a.activateConfirm()
		}
		if c.backBtn.Clicked(gtx) {
			a.composeBack()
		}
	default:
		c.sendBtn.Disabled = strings.TrimSpace(c.to.Text()) == ""
		if c.sendBtn.Clicked(gtx) {
			a.composeToConfirm()
		}
	}
	if c = a.compose; c == nil {
		return
	}
	switch c.focus {
	case focusTo:
		c.to.Focus(gtx)
	case focusBody:
		c.body.Focus(gtx)
	}
	c.focus = focusNone
}
