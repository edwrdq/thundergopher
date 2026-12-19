package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// isolate points config at a temp dir (t.Setenv restores the old value after the test)
// and verifies Path() landed inside it before anything is written.
func isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", t.TempDir())
	p, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, dir) {
		t.Fatalf("config path %q escapes temp dir %q", p, dir)
	}
}

// Table-driven: each case is a row; t.Run gives each its own name in output.
func TestNormalize(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"already clean", "a@b.com", "a@b.com"},
		{"upper case", "A@B.COM", "a@b.com"},
		{"whitespace", "  a@b.com \n", "a@b.com"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Normalize(tt.in); got != tt.want {
				t.Errorf("Normalize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestFind(t *testing.T) {
	c := &Config{Accounts: []Account{{Email: "Me@Example.com"}, {Email: "other@example.com"}}}
	tests := []struct {
		name, email string
		wantFound   bool
	}{
		{"exact", "other@example.com", true},
		{"case insensitive", "ME@EXAMPLE.COM", true},
		{"whitespace", "  me@example.com ", true},
		{"missing", "nobody@example.com", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.Find(tt.email)
			if tt.wantFound {
				if err != nil || got == nil {
					t.Fatalf("Find(%q) = %v, %v; want account", tt.email, got, err)
				}
				return
			}
			if !errors.Is(err, ErrAccountNotFound) {
				t.Fatalf("Find(%q) err = %v, want ErrAccountNotFound", tt.email, err)
			}
		})
	}
}

// The upsert lives in SettingsService.SaveAccount (which touches the keyring), so
// this mirrors its config-level steps: Find -> overwrite, or append, then Save/Load.
func TestUpsertAndRoundTrip(t *testing.T) {
	isolate(t)

	upsert := func(c *Config, a Account) {
		existing, err := c.Find(a.Email)
		switch {
		case err == nil:
			*existing = a
		case errors.Is(err, ErrAccountNotFound):
			c.Accounts = append(c.Accounts, a)
		default:
			t.Fatal(err)
		}
	}

	c, err := Load()
	if err != nil || len(c.Accounts) != 0 {
		t.Fatalf("Load on missing file = %+v, %v; want empty", c, err)
	}

	upsert(c, Account{Email: "a@x.com", Name: "first", IMAPHost: "imap.x.com", IMAPPort: 993})
	upsert(c, Account{Email: "b@x.com", Name: "second"})
	upsert(c, Account{Email: "A@x.com", Name: "renamed", IMAPPort: 143}) // existing -> overwrite
	c.Theme = "dark"

	if len(c.Accounts) != 2 {
		t.Fatalf("got %d accounts, want 2", len(c.Accounts))
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if p, _ := Path(); filepath.Base(p) != "config.json" {
		t.Fatalf("unexpected path %q", p)
	}

	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "dark" || len(got.Accounts) != 2 {
		t.Fatalf("round trip lost data: %+v", got)
	}
	if a := got.Accounts[0]; a.Name != "renamed" || a.IMAPPort != 143 || a.IMAPHost != "" {
		t.Errorf("overwrite did not replace whole account: %+v", a)
	}
	if got.Accounts[1].Name != "second" {
		t.Errorf("second account wrong: %+v", got.Accounts[1])
	}
}
