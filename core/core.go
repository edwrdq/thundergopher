// Package core is thin glue over ./config and ./mail for the native UI.
//
// Sending lives only in send.go (Sender). Its one caller is the native
// compose view's explicit confirm handler; core/sendguard_test.go fails if
// any other file reaches a send.
package core

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"sync"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

const (
	inboxLimit = 50
	inboxDays  = 14
)

// Service is safe for concurrent use. The zero value is ready to use and must
// not be copied after first use.
type Service struct {
	mu      sync.Mutex // held across loads so Invalidate cannot be overtaken
	byEmail map[string]mail.Account
	all     []mail.Account
	haveAll bool
}

func New() *Service { return &Service{} }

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

// resolve returns the cached mail account, loading it on a miss. Errors are never cached.
func (s *Service) resolve(email string) (mail.Account, error) {
	key := config.Normalize(email)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, ok := s.byEmail[key]; ok {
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
	if s.byEmail == nil {
		s.byEmail = make(map[string]mail.Account)
	}
	s.byEmail[key] = a
	return a, nil
}

// resolveAll returns every resolvable account. The cache is filled only when
// all accounts resolved; otherwise partial results and joined errors are
// returned uncached.
func (s *Service) resolveAll() ([]mail.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.haveAll {
		return slices.Clone(s.all), nil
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
	s.all, s.haveAll = accts, true
	return slices.Clone(accts), nil
}

// Invalidate drops all cached resolved accounts.
func (s *Service) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byEmail = nil
	s.all, s.haveAll = nil, false
	mail.InvalidateAllFolders()
}

// Accounts lists configured accounts; never a nil slice on success.
func (s *Service) Accounts() ([]config.Account, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if cfg.Accounts == nil {
		return []config.Account{}, nil
	}
	return cfg.Accounts, nil
}

// AcctIndex returns the index of email in accounts (case-insensitive), or -1.
func AcctIndex(accounts []config.Account, email string) int {
	want := config.Normalize(email)
	return slices.IndexFunc(accounts, func(a config.Account) bool {
		return config.Normalize(a.Email) == want
	})
}

func (s *Service) Inbox(email string) ([]mail.Summary, error) {
	a, err := s.resolve(email)
	if err != nil {
		return nil, err
	}
	return mail.Inbox(a, inboxLimit, inboxDays)
}

func (s *Service) Search(email, query string) ([]mail.Summary, error) {
	a, err := s.resolve(email)
	if err != nil {
		return nil, err
	}
	return mail.Search(a, query, inboxLimit)
}

// InboxAll returns partial results together with joined errors.
func (s *Service) InboxAll() ([]mail.Summary, error) {
	accts, lerr := s.resolveAll()
	var errs []error
	if lerr != nil {
		errs = append(errs, lerr)
	}
	sums, err := mail.InboxAll(accts, inboxLimit, inboxDays)
	if err != nil {
		errs = append(errs, err)
	}
	return sums, errors.Join(errs...)
}

// Folders returns the special mailboxes (Drafts, Sent, Trash, ...) of an
// account. The result is cached per account until Invalidate.
func (s *Service) Folders(email string) (mail.Folders, error) {
	a, err := s.resolve(email)
	if err != nil {
		return mail.Folders{}, err
	}
	return mail.DiscoverFolders(a)
}

// Open fetches one message without marking it read (mail.Open peeks).
func (s *Service) Open(email string, uid uint32) (*mail.Message, error) {
	a, err := s.resolve(email)
	if err != nil {
		return nil, err
	}
	return mail.Open(a, uid)
}

func (s *Service) HasPassword(email string) (bool, error) {
	return config.HasPassword(config.Normalize(email))
}

// ErrKeyring marks a failure to store the password in the OS keyring (no
// secret service running, locked, denied). Nothing is saved then, and there
// is no fallback to storing the password anywhere else.
var ErrKeyring = errors.New("the OS keyring is unavailable")

// SaveAccount validates and stores an account. An empty password keeps the
// existing one and is an error for a new account. The password goes to the
// keyring first; if that fails the config is not touched, and if writing the
// config fails the new password is removed again (an old one is restored).
func (s *Service) SaveAccount(account config.Account, password string) (rerr error) {
	// Invalidate on every path: SetPassword may succeed before a later step fails.
	defer s.Invalidate()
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

	// A failure after the password is stored undoes it, so a new account is
	// never left as a keyring entry without a config entry (or the other way
	// round: the config entry is written last).
	if password != "" {
		old, oldErr := config.Password(account.Email)
		if err := config.SetPassword(account.Email, password); err != nil {
			return fmt.Errorf("%w: %w", ErrKeyring, err)
		}
		defer func() {
			if rerr == nil {
				return
			}
			if oldErr == nil {
				_ = config.SetPassword(account.Email, old)
			} else {
				_ = config.DeletePassword(account.Email)
			}
		}()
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

// DeleteAccount removes the config entry first, then the keyring entry, so a
// failure leaves an orphaned secret and never an account without a password.
func (s *Service) DeleteAccount(email string) error {
	defer s.Invalidate()
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	want := config.Normalize(email)
	i := slices.IndexFunc(cfg.Accounts, func(a config.Account) bool {
		return config.Normalize(a.Email) == want
	})
	if i < 0 {
		return fmt.Errorf("delete account %q: %w", email, config.ErrAccountNotFound)
	}
	cfg.Accounts = slices.Delete(cfg.Accounts, i, i+1)
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	if err := config.DeletePassword(want); err != nil {
		return fmt.Errorf("account removed but password cleanup failed: %w", err)
	}
	return nil
}
