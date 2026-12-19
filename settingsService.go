package main

import (
	"errors"
	"fmt"
	"slices"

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
	// Invalidate on every path: SetPassword may succeed before a later step fails.
	defer resolvedAccounts.invalidate()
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

func (s *SettingsService) DeleteAccount(email string) error {
	defer resolvedAccounts.invalidate()
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	want := config.Normalize(email)
	i := slices.IndexFunc(cfg.Accounts, func(a config.Account) bool {
		return config.Normalize(a.Email) == want
	})
	if i < 0 {
		// %w keeps the sentinel so callers can use errors.Is(err, config.ErrAccountNotFound).
		return fmt.Errorf("delete account %q: %w", email, config.ErrAccountNotFound)
	}

	// slices.Delete removes element i and shifts the rest down.
	cfg.Accounts = slices.Delete(cfg.Accounts, i, i+1)

	// Save config before deleting the keyring entry: if the second step fails we
	// leave an orphaned secret, never an account listed with no password.
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	if err := config.DeletePassword(want); err != nil {
		return fmt.Errorf("account removed but password cleanup failed: %w", err)
	}
	return nil
}
