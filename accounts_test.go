package main

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/edwrdq/thundergopher/config"
	"github.com/zalando/go-keyring"
)

// isolateAccounts points config at a temp dir, mocks the keyring and resets the cache.
func isolateAccounts(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", t.TempDir())
	p, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, dir) {
		t.Fatalf("config path %q escapes temp dir %q", p, dir)
	}
	keyring.MockInit()
	resolvedAccounts.invalidate()
	t.Cleanup(resolvedAccounts.invalidate)
}

func saveTestAccount(t *testing.T, email, pw string) {
	t.Helper()
	err := (&SettingsService{}).SaveAccount(config.Account{
		Email: email, IMAPHost: "imap.example.test", IMAPPort: 993,
	}, pw)
	if err != nil {
		t.Fatal(err)
	}
}

func TestAcctCachedAfterFirstResolve(t *testing.T) {
	isolateAccounts(t)
	saveTestAccount(t, "a@example.test", "pw-old")

	a, err := acct("A@Example.test")
	if err != nil || a.Pass != "pw-old" {
		t.Fatalf("first resolve: err=%v pass ok=%v", err, a.Pass == "pw-old")
	}
	// Change the keyring behind the service's back; cache must still be used.
	if err := config.SetPassword("a@example.test", "pw-new"); err != nil {
		t.Fatal(err)
	}
	a, err = acct("a@example.test")
	if err != nil || a.Pass != "pw-old" {
		t.Fatalf("second resolve should be cached: err=%v pass ok=%v", err, a.Pass == "pw-old")
	}
	if _, err := config.Password("a@example.test"); err != nil {
		t.Fatal(err)
	}
}

func TestSaveAccountInvalidates(t *testing.T) {
	isolateAccounts(t)
	saveTestAccount(t, "a@example.test", "pw-old")
	if a, err := acct("a@example.test"); err != nil || a.Pass != "pw-old" {
		t.Fatalf("resolve: %v", err)
	}
	if _, err := resolvedAccounts.list(); err != nil {
		t.Fatal(err)
	}
	saveTestAccount(t, "a@example.test", "pw-new")
	if a, err := acct("a@example.test"); err != nil || a.Pass != "pw-new" {
		t.Fatalf("after save: err=%v, want new password", err)
	}
	all, err := resolvedAccounts.list()
	if err != nil || len(all) != 1 || all[0].Pass != "pw-new" {
		t.Fatalf("list after save: %v %d", err, len(all))
	}
}

func TestDeleteAccountInvalidates(t *testing.T) {
	isolateAccounts(t)
	saveTestAccount(t, "a@example.test", "pw-old")
	if _, err := acct("a@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvedAccounts.list(); err != nil {
		t.Fatal(err)
	}
	if err := (&SettingsService{}).DeleteAccount("a@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := acct("a@example.test"); !errors.Is(err, config.ErrAccountNotFound) {
		t.Fatalf("want ErrAccountNotFound, got %v", err)
	}
	if all, err := resolvedAccounts.list(); err != nil || len(all) != 0 {
		t.Fatalf("list after delete: %v %d", err, len(all))
	}
}

func TestListErrorNotCached(t *testing.T) {
	isolateAccounts(t)
	saveTestAccount(t, "a@example.test", "pw-old")
	if err := config.DeletePassword("a@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvedAccounts.list(); err == nil {
		t.Fatal("want password lookup error")
	}
	if err := config.SetPassword("a@example.test", "pw-new"); err != nil {
		t.Fatal(err)
	}
	all, err := resolvedAccounts.list()
	if err != nil || len(all) != 1 {
		t.Fatalf("retry should re-read: %v %d", err, len(all))
	}
}

func TestAcctConcurrent(t *testing.T) {
	isolateAccounts(t)
	saveTestAccount(t, "a@example.test", "pw-old")
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%8 == 0 {
				resolvedAccounts.invalidate()
			}
			if _, err := acct("a@example.test"); err != nil {
				t.Error(err)
			}
			if _, err := resolvedAccounts.list(); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
}
