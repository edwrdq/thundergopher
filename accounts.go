package main

import (
	"errors"
	"fmt"
	"sync"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

// accountCache holds resolved mail accounts so a click does not re-read
// config.json and the keyring. The mutex is held across loads, so an
// invalidate can never be overtaken by a stale in-flight load.
// Errors are never cached.
type accountCache struct {
	mu      sync.Mutex
	byEmail map[string]mail.Account
	all     []mail.Account
	haveAll bool
}

// resolvedAccounts is shared by MailService (reads) and SettingsService (invalidates).
var resolvedAccounts = &accountCache{}

func (c *accountCache) get(email string) (mail.Account, error) {
	key := config.Normalize(email)
	c.mu.Lock()
	defer c.mu.Unlock()
	if a, ok := c.byEmail[key]; ok {
		return a, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return mail.Account{}, err
	}
	ca, err := cfg.Find(email)
	if err != nil {
		return mail.Account{}, fmt.Errorf("account %q: %w", email, err)
	}
	a, err := toMailAccount(ca)
	if err != nil {
		return mail.Account{}, err
	}
	if c.byEmail == nil {
		c.byEmail = make(map[string]mail.Account)
	}
	c.byEmail[key] = a
	return a, nil
}

// list returns every resolvable account. The cache is filled only when all
// accounts resolved; otherwise the partial list and joined errors are returned
// uncached so a retry re-reads.
func (c *accountCache) list() ([]mail.Account, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.haveAll {
		return append([]mail.Account(nil), c.all...), nil
	}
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
	if len(errs) > 0 {
		return accts, errors.Join(errs...)
	}
	c.all, c.haveAll = accts, true
	return append([]mail.Account(nil), accts...), nil
}

func (c *accountCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.byEmail = nil
	c.all, c.haveAll = nil, false
}
