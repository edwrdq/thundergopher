package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type Account struct {
	Name  string `json:"name"`
	Email string `json:"email"`

	IMAPHost     string `json:"imap_host"`
	IMAPPort     int    `json:"imap_port"`
	IMAPStartTLS bool   `json:"imap_starttls"`

	SMTPHost     string `json:"smtp_host"`
	SMTPPort     int    `json:"smtp_port"`
	SMTPStartTLS bool   `json:"smtp_starttls"`

	// ProviderID names the preset the account was set up from, such as
	// "gmail". It is informational: connection settings above are what is
	// used. Empty for accounts that predate presets (such as Proton Bridge).
	ProviderID string `json:"provider,omitempty"`
}

type Config struct {
	Accounts []Account `json:"accounts"`
	Theme    string    `json:"theme"`
	// MCP grants agents access to accounts. Nil means no access.
	MCP *MCPConfig `json:"mcp,omitempty"`
}

func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "thundergopher", "config.json"), nil
}

func Load() (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &c, nil
}

// Save writes the config, keeping any keys of the existing file that this build
// does not know.
func (c *Config) Save() error {
	path, err := Path()
	if err != nil {
		return err
	}
	return save(path, c)
}

func save(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data, err = preserve(path, data, reflect.TypeOf(v))
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, data, "", "  "); err != nil {
		return err
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var ErrAccountNotFound = errors.New("account not found")

func Normalize(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (c *Config) Find(email string) (*Account, error) {
	want := Normalize(email)
	for i := range c.Accounts {
		if Normalize(c.Accounts[i].Email) == want {
			return &c.Accounts[i], nil
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrAccountNotFound, email)
}
