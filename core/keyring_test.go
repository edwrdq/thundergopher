package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/edwrdq/thundergopher/config"
	keyring "github.com/zalando/go-keyring"
)

// With no keyring, nothing is saved: no config entry, no password anywhere.
func TestSaveAccountKeyringUnavailableSavesNothing(t *testing.T) {
	s := setup(t)
	keyring.MockInitWithError(errors.New("no secret service"))
	err := s.SaveAccount(goodAcct("a@example.com"), "pw-123456")
	if !errors.Is(err, ErrKeyring) {
		t.Fatalf("err = %v, want ErrKeyring", err)
	}
	cfg, lerr := config.Load()
	if lerr != nil || len(cfg.Accounts) != 0 {
		t.Fatalf("config after failed save: %v %v", cfg, lerr)
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	filepath.WalkDir(dir, func(path string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			if b, _ := os.ReadFile(path); len(b) > 0 && contains(string(b), "pw-123456") {
				t.Errorf("password found in %s", path)
			}
		}
		return nil
	})
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// If the config cannot be written after the password was stored, the password
// is removed again: no keyring entry without an account.
func TestSaveAccountConfigFailureRollsBackPassword(t *testing.T) {
	s := setup(t)
	// A file where the config directory must be makes the config unreadable.
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", f)
	if err := s.SaveAccount(goodAcct("b@example.com"), "pw-new"); err == nil {
		t.Fatal("want an error")
	}
	if has, _ := config.HasPassword("b@example.com"); has {
		t.Fatal("password left in the keyring without an account")
	}
}

// An existing password is restored when a later step fails.
func TestSaveAccountConfigFailureRestoresOldPassword(t *testing.T) {
	s := setup(t)
	if err := config.SetPassword("c@example.com", "old-pw"); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f, []byte("x"), 0o600)
	t.Setenv("XDG_CONFIG_HOME", f)
	if err := s.SaveAccount(goodAcct("c@example.com"), "new-pw"); err == nil {
		t.Fatal("want an error")
	}
	if pw, _ := config.Password("c@example.com"); pw != "old-pw" {
		t.Fatalf("password after failed save = %q, want the old one", pw)
	}
}

func TestEnableMCPAddsOneGrantAndKeepsTheRest(t *testing.T) {
	s := setup(t)
	if err := s.SaveAccount(config.Account{Name: "Work!", Email: "w@example.com", IMAPHost: "h", IMAPPort: 993}, "pw"); err != nil {
		t.Fatal(err)
	}
	if err := s.EnableMCP("W@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.EnableMCP("w@example.com"); err != nil { // idempotent
		t.Fatal(err)
	}
	cfg, _ := config.Load()
	if cfg.MCP == nil || len(cfg.MCP.Accounts) != 1 || cfg.MCP.ReadOnly || !cfg.MCP.Accounts[0].Drafts {
		t.Fatalf("mcp = %+v", cfg.MCP)
	}
	if g := cfg.MCPGrants(); len(g) != 1 || g[0].Label != "Work" {
		t.Fatalf("grants = %+v", g)
	}
	if err := s.EnableMCP("nobody@example.com"); !errors.Is(err, config.ErrAccountNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
}
