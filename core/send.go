package core

import "github.com/edwrdq/thundergopher/mail"

// This file is the ONLY place in package core that reaches the send path of
// package mail. core/sendguard_test.go keeps every other file in the
// repository away from Sender.Send and mail.SendCc, except an explicit
// allowlist.

// Message is one outgoing message. To, Cc and Bcc hold bare or "Name <addr>"
// addresses. Bcc recipients are used for delivery only and never appear in
// the headers of the message that goes over the wire.
type Message struct {
	To, Cc, Bcc []string
	Subject     string
	Body        string
	// InReplyTo and References thread a reply or forward.
	InReplyTo  string
	References []string
}

// Sender sends one plain-text message from the account with the given email
// address.
//
// Only call site: the native compose confirm handler.
//
// Never call Send from key bindings, shortcuts, plugins, background
// goroutines, timers, retries, command-line flags or demo code. Implementations
// that are not real (the demo backend, test fakes) must never touch the
// network.
type Sender interface {
	Send(email string, m Message) error
}

var _ Sender = (*Service)(nil)

// Send resolves the account through the cache and delivers the message over
// its SMTP settings. It blocks on the network (up to the mail package's hard
// deadlines): call it from a goroutine, never from the frame loop.
//
// Only call site: the native compose confirm handler.
func (s *Service) Send(email string, m Message) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	cp, err := mail.SendMsg(a, mail.Outgoing{
		To: m.To, Cc: m.Cc, Bcc: m.Bcc, Subject: m.Subject, Body: m.Body,
		InReplyTo: m.InReplyTo, References: m.References,
	})
	if err != nil {
		return err
	}
	// Filing a copy in Sent is IMAP only and never sends; it runs after the
	// message was delivered, off this goroutine, and its outcome is ignored.
	go s.EnsureSentCopy(email, cp.Raw, cp.MessageID)
	return nil
}
