package main

import (
	"os"

	"github.com/edwrdq/thundergopher/mail"
)

type MailService struct{}

func acct() mail.Account {
	return mail.Account{
		Host:     "127.0.0.1:1143",
		User:     os.Getenv("TG_IMAP_USER"),
		Pass:     os.Getenv("TG_IMAP_PASS"),
		StartTLS: true,
	}
}

func (s *MailService) Inbox() ([]mail.Summary, error) {
	return mail.Inbox(acct(), 50, 14)
}

func (s *MailService) Open(uid uint32) (*mail.Message, error) {
	return mail.Open(acct(), uid)
}

func (s *MailService) Search(query string) ([]mail.Summary, error) {
	return mail.Search(acct(), query, 50)
}
