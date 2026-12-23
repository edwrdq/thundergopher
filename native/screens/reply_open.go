package screens

import (
	"github.com/edwrdq/thundergopher/mail"
)

// openReply opens compose with a reply, reply-all or forward of the open
// message. It only fills the form: sending still needs the send button and
// its confirm step.
//
// The open message view does not keep the Message-ID, References, To, Cc and
// Reply-To headers, so they are read again (one peeking fetch, on a
// goroutine) and compose opens when they arrive. A message that has no origin
// to read again (a view made by hand in a test) is answered from what the view
// has: reply and forward work, without threading headers.
func (a *App) openReply(kind replyKind) {
	verb := "reply to"
	if kind == replyForward {
		verb = "forward"
	}
	switch {
	case a.view == viewCompose || a.compose != nil: // also one that is not on screen
		a.say("E: finish or discard the open draft first", true)
		return
	case a.view != viewMail || a.msg == nil:
		a.say("E: open an email first to "+verb, true)
		return
	}
	ds := a.dx()
	ds.replyGen++
	gen := ds.replyGen
	mv := a.msg
	if mv.uid == 0 || mv.acct == "" {
		a.applyReply(gen, kind, mv, nil)
		return
	}
	ds.replying = true
	be, acct, folder, uid := a.be, mv.acct, mv.folder, mv.uid
	go func() {
		msg, err := be.OpenIn(acct, folder, uid)
		a.post(func() {
			if err != nil || msg == nil {
				if gen == a.dx().replyGen {
					a.dx().replying = false
					a.say("E: couldn't read the message to "+verb, true)
				}
				return
			}
			a.applyReply(gen, kind, mv, msg)
		})
	}()
}

// applyReply opens the compose for the plan of kind, unless the person has
// moved on (another message, another view, a draft already open).
func (a *App) applyReply(gen int, kind replyKind, mv *messageView, msg *mail.Message) {
	ds := a.dx()
	if gen != ds.replyGen {
		return
	}
	ds.replying = false
	if a.view != viewMail || a.msg != mv || a.composeActive() || a.compose != nil {
		return
	}
	src := replySource{Subject: mv.Subject, From: mv.From, FromAddr: mv.FromAddr, Date: mv.Date, Body: mv.Body}
	if msg != nil {
		src.MessageID, src.References = msg.MessageID, msg.References
		src.To, src.Cc, src.ReplyTo = msg.To, msg.Cc, msg.ReplyTo
	}
	var own []string
	for _, ac := range a.accounts {
		own = append(own, ac.Email)
	}
	p := buildReply(kind, src, own)
	acct := mv.acct
	if acct == "" {
		acct = a.sel.acct
	}
	a.openCompose(&composeInit{
		account: acct, to: p.to, cc: p.cc, subject: p.subject, body: p.body,
		inReplyTo: p.inReplyTo, references: p.references, label: replyLabel(kind),
	})
	if kind == replyForward && a.compose != nil {
		a.compose.focus = focusTo // a forward needs recipients first
	}
}

// replyLabel is the compose panel's title suffix for a kind of reply.
func replyLabel(k replyKind) string {
	switch k {
	case replyAll:
		return "reply all"
	case replyForward:
		return "forward"
	}
	return "reply"
}
