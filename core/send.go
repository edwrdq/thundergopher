package core

import "github.com/edwrdq/thundergopher/mail"

// This file is the ONLY place in package core that reaches the send path of
// package mail. core/sendguard_test.go keeps every other file in the
// repository away from Sender.Send and mail.SendCc, except an explicit
// allowlist.

// Sender sends one plain-text message from the account with the given email
// address. to and cc hold bare or "Name <addr>" addresses; there is no Bcc.
//
// Only call site: the native compose confirm handler.
//
// Never call Send from key bindings, shortcuts, plugins, background
// goroutines, timers, retries, command-line flags or demo code. Implementations
// that are not real (the demo backend, test fakes) must never touch the
// network.
type Sender interface {
	Send(email string, to, cc []string, subject, body string) error
}

var _ Sender = (*Service)(nil)

// Send resolves the account through the cache and delivers the message over
// its SMTP settings. It blocks on the network (up to the mail package's hard
// deadlines): call it from a goroutine, never from the frame loop.
//
// Only call site: the native compose confirm handler.
func (s *Service) Send(email string, to, cc []string, subject, body string) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	return mail.SendCc(a, to, cc, subject, body)
}
