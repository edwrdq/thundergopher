package screens

import (
	"net/mail"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/native/ui"
)

// The confirm step of compose, and the ONLY place in the native UI that sends
// mail. The send is reachable from exactly one thing: activating the confirm
// button (a mouse click, or Enter/Space while that button itself has keyboard
// focus). No keybind, shortcut, timer, retry, command-line flag or demo path
// calls it. core/sendguard_test.go fails if any other file calls a send, and
// pins the call to doSend below.

const (
	// confirmDelay is how long the confirm button stays disabled after the
	// confirm step appears, so a double click on the edit step's send button
	// cannot land on it (Compose.tsx: 600 ms).
	confirmDelay = 600 * time.Millisecond

	// sendFailedText is all the user sees of a failed send. Server text is
	// never shown, printed or logged.
	sendFailedText = "send failed · check the account and try again"

	// sentTTL is how long the "sent to ..." status segment stays.
	sentTTL = 10 * time.Second
)

// localCheck validates the draft without touching anything outside it. The
// messages are written here and never contain text from a server.
func (a *App) localCheck() string {
	c := a.compose
	to, cc, bcc := splitRecipients(c.to.Text()), splitRecipients(c.cc.Text()), splitRecipients(c.bcc.Text())
	if len(to) == 0 {
		return "no recipients · add an address to To"
	}
	for _, r := range append(append(append([]string{}, to...), cc...), bcc...) {
		if strings.ContainsAny(r, "\r\n") {
			return "invalid address · check To, Cc and Bcc"
		}
		if _, err := mail.ParseAddress(r); err != nil {
			return "invalid address · check To, Cc and Bcc"
		}
	}
	if strings.ContainsAny(c.subject.Text(), "\r\n") {
		return "subject must be one line"
	}
	if core.AcctIndex(a.accounts, c.from.Value) < 0 {
		return "account missing · pick another from"
	}
	return ""
}

// composeToConfirm is the edit step's send button: it only moves to the
// confirm step. Nothing is sent.
func (a *App) composeToConfirm() {
	c := a.compose
	if c == nil || c.sending {
		return
	}
	if msg := a.localCheck(); msg != "" {
		c.err = msg
		return
	}
	c.err = ""
	c.step = stepConfirm
	c.confirmAt = a.Now().Add(confirmDelay)
}

// composeBack returns from the confirm step to editing.
func (a *App) composeBack() {
	c := a.compose
	if c == nil || c.sending {
		return
	}
	c.step, c.err = stepEdit, ""
}

// activateConfirm is the confirm button's handler, called once per activation.
// The re-entrancy guard (c.sending) is set synchronously, before the
// goroutine starts, so a second activation in the same frame, or a click plus
// Enter, finds it set and does nothing. After a success the draft is closed
// and c.done keeps the guard shut for this draft for good.
func (a *App) activateConfirm() {
	c := a.compose
	if c == nil || c.step != stepConfirm || c.discarding {
		return
	}
	if c.sending || c.done || a.Now().Before(c.confirmAt) {
		return
	}
	if msg := a.localCheck(); msg != "" {
		c.err = msg
		return
	}
	c.sending = true
	c.err = ""
	a.doSend(c)
}

// doSend sends the draft on its own goroutine and posts the outcome back to
// the frame loop. It is the only caller of a Sender in the native UI and is
// called only by activateConfirm. The error is reduced to a bool on purpose:
// it is never shown, printed or logged, and there is no retry.
func (a *App) doSend(c *composeState) {
	snd := a.sender
	from := c.from.Value
	msg := core.Message{
		To: splitRecipients(c.to.Text()), Cc: splitRecipients(c.cc.Text()), Bcc: splitRecipients(c.bcc.Text()),
		Subject: c.subject.Text(), Body: c.body.Text(),
		InReplyTo: c.inReplyTo, References: append([]string(nil), c.references...),
	}
	if snd == nil {
		c.sending, c.err = false, sendFailedText
		return
	}
	go func() {
		err := snd.Send(from, msg)
		a.post(func() { a.sendDone(c, msg.To, msg.Cc, len(msg.Bcc), err == nil) })
	}()
}

// sendDone applies the outcome on the frame goroutine.
func (a *App) sendDone(c *composeState, to, cc []string, nBcc int, ok bool) {
	if a.compose != c {
		return
	}
	if !ok {
		// Never retried. The user may press send again after the gate.
		c.sending, c.err = false, sendFailedText
		c.confirmAt = a.Now().Add(confirmDelay)
		return
	}
	c.done, c.sent = true, true
	a.draftAfterSend(c)
	var sent []string
	for _, r := range append(append([]string{}, to...), cc...) {
		if addr := ui.BareAddr(r); addr != "" {
			sent = append(sent, addr)
		}
	}
	a.sentTo = append(a.sentTo, sent...)
	a.sentNote = "sent to " + strings.Join(sent, ", ")
	if nBcc > 0 {
		a.sentNote += " (+" + strconv.Itoa(nBcc) + " bcc)"
	}
	a.sentUntil = a.Now().Add(sentTTL)
	a.closeCompose()
}

// layoutConfirm is the "confirm send" panel body.
func (a *App) layoutConfirm(gtx layout.Context) layout.Dimensions {
	env := &a.Env
	th := env.Th
	c := a.compose
	gap := gtx.Dp(th.Gap)
	ready := !a.Now().Before(c.confirmAt)
	if !ready {
		gtx.Execute(op.InvalidateCmd{At: c.confirmAt})
	}
	switch {
	case c.sending:
		c.confirmBtn.Label = "sending..."
	case ready:
		c.confirmBtn.Label = "send"
	default:
		c.confirmBtn.Label = "wait..."
	}

	row := func(label string, v layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, label+" ", th.Text4) }),
				layout.Flexed(1, v),
			)
		})
	}
	text := func(s string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions { return wrapText(gtx, env, s, th.Text3) }
	}
	list := func(s string) layout.Widget {
		r := splitRecipients(s)
		if len(r) == 0 {
			return func(gtx layout.Context) layout.Dimensions { return wrapText(gtx, env, "(none)", th.Red) }
		}
		return text(strings.Join(r, ", "))
	}
	g := func() layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gap) })
	}

	subject := c.subject.Text()
	if strings.TrimSpace(subject) == "" {
		subject = "(no subject)"
	}
	kids := []layout.FlexChild{row("from", text(c.from.Value)), g(), row("to", list(c.to.Text())), g()}
	if len(splitRecipients(c.cc.Text())) > 0 {
		kids = append(kids, row("cc", list(c.cc.Text())), g())
	}
	if len(splitRecipients(c.bcc.Text())) > 0 {
		kids = append(kids, row("bcc", list(c.bcc.Text())), g())
	}
	kids = append(kids, row("subject", text(subject)))
	if c.err != "" {
		kids = append(kids, g(), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return wrapText(gtx, env, c.err, th.Red)
		}))
	}
	kids = append(kids, g(), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		if c.discarding {
			return a.layoutDiscard(gtx)
		}
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.confirmBtn.Layout(gtx, env) }),
			layout.Rigid(layout.Spacer{Width: dp(gtx, gtx.Dp(8))}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.backBtn.Layout(gtx, env) }),
		)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}
