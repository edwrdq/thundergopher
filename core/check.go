package core

import (
	"net"
	"strconv"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

// CheckConnection tests the IMAP login and SMTP AUTH of an account that is
// not saved yet, using the password the person just typed. The password is
// used only for this call: it is not read from or written to the keyring, the
// config or any cache.
//
// It NEVER sends mail: it calls mail.CheckAccount, which connects,
// authenticates and quits. The error is classified (see mail.ErrAuth and
// friends) and never contains the password; mail.ExplainError turns it into
// text for the UI.
func (s *Service) CheckConnection(account config.Account, password string) error {
	if account.IMAPHost == "" || account.IMAPPort < 1 || account.IMAPPort > 65535 ||
		(account.SMTPHost != "" && (account.SMTPPort < 1 || account.SMTPPort > 65535)) {
		return &mail.CheckError{Stage: "imap", Cause: mail.ErrIncomplete}
	}
	email := config.Normalize(account.Email)
	ma := mail.Account{
		Host:     net.JoinHostPort(account.IMAPHost, strconv.Itoa(account.IMAPPort)),
		User:     email,
		Pass:     password,
		StartTLS: account.IMAPStartTLS,
		From:     email,
	}
	if account.SMTPHost != "" {
		ma.SMTPHost = net.JoinHostPort(account.SMTPHost, strconv.Itoa(account.SMTPPort))
		ma.SMTPStartTLS = account.SMTPStartTLS
	}
	return mail.CheckAccount(ma)
}
