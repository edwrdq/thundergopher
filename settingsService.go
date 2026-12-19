package main

import (
	"errors"
	"fmt"

	"github.com/edwrdq/thundergopher/config"
)

type SettingsService struct{}

func (s *SettingsService) Accounts() ([]config.Account, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if cfg.Accounts == nil {
		return []config.Account{}, nil
	}
	return cfg.Accounts, nil
}

func (s *SettingsService) SaveAccount(account config.Account, password string) error {
	account.Email = config.Normalize(account.Email)

	if account.Email == "" {
		return errors.New("email is required")
	}
	if account.IMAPHost == "" {
		return errors.New("IMAP host is required")
	}
	if account.IMAPPort < 1 || account.IMAPPort > 65535 {
		return fmt.Errorf("invalid IMAP port %d", account.IMAPPort)
	}
	if account.SMTPHost != "" && (account.SMTPPort < 1 || account.SMTPPort > 65535) {
		return fmt.Errorf("invalid SMTP port %d", account.SMTPPort)
	}

	if password != "" {
		if err := config.SetPassword(account.Email, password); err != nil {
			return err
		}
	} else {
		has, err := config.HasPassword(account.Email)
		if err != nil {
			return err
		}
		if !has {
			return errors.New("password is required for a new account")
		}
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	existing, err := cfg.Find(account.Email)
	switch {
	case err == nil:
		*existing = account
	case errors.Is(err, config.ErrAccountNotFound):
		cfg.Accounts = append(cfg.Accounts, account)
	default:
		return err
	}

	return cfg.Save()
}

func (s *SettingsService) SetTheme(name string) error {
	if name == "" {
		return errors.New("theme name is required")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	cfg.Theme = name
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}
