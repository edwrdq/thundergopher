package main

import (
	"os"

	"github.com/edwrdq/thundergopher/mail"
)

type MailService struct{}

func (s *MailService) Inbox() ([]mail.Summary, error) {
	acct := mail.Account{
		Host:     "127.0.0.1:1143",
		User:     os.Getenv("TG_IMAP_USER"),
		Pass:     os.Getenv("TG_IMAP_PASS"),
		StartTLS: true,
	}
	return mail.Inbox(acct, 50, 14)
}
