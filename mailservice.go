package main

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

const (
	inboxLimit = 50
	inboxDays  = 14
)

type MailService struct{}

func toMailAccount(a *config.Account) (mail.Account, error) {
	pw, err := config.Password(a.Email)
	if err != nil {
		return mail.Account{}, fmt.Errorf("password for %s: %w", a.Email, err)
	}
	ma := mail.Account{
		Host:     net.JoinHostPort(a.IMAPHost, strconv.Itoa(a.IMAPPort)),
		User:     a.Email,
		Pass:     pw,
		StartTLS: a.IMAPStartTLS,
		From:     a.Email,
	}
	if a.SMTPHost != "" {
		ma.SMTPHost = net.JoinHostPort(a.SMTPHost, strconv.Itoa(a.SMTPPort))
		ma.SMTPStartTLS = a.SMTPStartTLS
	}
	return ma, nil
}

func acct(email string) (mail.Account, error) {
	cfg, err := config.Load()
	if err != nil {
		return mail.Account{}, err
	}
	a, err := cfg.Find(email)
	if err != nil {
		return mail.Account{}, fmt.Errorf("account %q: %w", email, err)
	}
	return toMailAccount(a)
}

func (s *MailService) Inbox(email string) ([]mail.Summary, error) {
	a, err := acct(email)
	if err != nil {
		return nil, err
	}
	return mail.Inbox(a, inboxLimit, inboxDays)
}

func (s *MailService) Search(email, query string) ([]mail.Summary, error) {
	a, err := acct(email)
	if err != nil {
		return nil, err
	}
	return mail.Search(a, query, inboxLimit)
}

func (s *MailService) Open(email string, uid uint32) (*mail.Message, error) {
	a, err := acct(email)
	if err != nil {
		return nil, err
	}
	return mail.Open(a, uid)
}

func (s *MailService) InboxAll() ([]mail.Summary, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}

	accts := make([]mail.Account, 0, len(cfg.Accounts))
	var errs []error
	for i := range cfg.Accounts {
		a, err := toMailAccount(&cfg.Accounts[i])
		if err != nil {
			errs = append(errs, err)
			continue
		}
		accts = append(accts, a)
	}

	sums, err := mail.InboxAll(accts, inboxLimit, inboxDays)
	if err != nil {
		errs = append(errs, err)
	}
	return sums, errors.Join(errs...)
}

// Send sends one plain-text message from the given account.
// Called only from the compose view's Send button onClick. Never call from agents, plugins, or MCP.
func (s *MailService) Send(email, to, subject, body string) error {
	a, err := acct(email)
	if err != nil {
		return err
	}
	var rcpts []string
	for _, p := range strings.FieldsFunc(to, func(r rune) bool { return r == ',' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			rcpts = append(rcpts, p)
		}
	}
	return mail.Send(a, rcpts, subject, body)
}
