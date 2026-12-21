package config

import (
	"encoding/json"
	"reflect"
	"testing"
)

// An old Bridge-only config has no "provider" key. It must load, keep
// ProviderID empty and save back with the same content: no new key appears
// and nothing, known or unknown, is lost.
const oldBridgeConfig = `{
  "accounts": [
    {
      "name": "Proton",
      "email": "me@proton.test",
      "imap_host": "127.0.0.1",
      "imap_port": 1143,
      "imap_starttls": true,
      "smtp_host": "127.0.0.1",
      "smtp_port": 1025,
      "smtp_starttls": true,
      "from_the_future": {"a": [1, 2]}
    }
  ],
  "theme": "system24",
  "newer_section": {"x": true}
}`

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}

func TestOldBridgeConfigRoundTripsUnchanged(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := writeConfig(t, oldBridgeConfig)

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	a, err := c.Find("me@proton.test")
	if err != nil {
		t.Fatal(err)
	}
	if a.ProviderID != "" || a.IMAPPort != 1143 || !a.IMAPStartTLS || a.SMTPPort != 1025 {
		t.Fatalf("loaded %+v", *a)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, p); !jsonEqual(t, got, []byte(oldBridgeConfig)) {
		t.Fatalf("round trip changed the file:\n%s", got)
	}
}

func TestProviderIDSavedAndKept(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := writeConfig(t, oldBridgeConfig)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.Accounts[0].ProviderID = "protonbridge"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	data := readFile(t, p)
	if got := at(t, data, "accounts", 0, "provider"); got != `"protonbridge"` {
		t.Fatalf("provider = %s", got)
	}
	if got := at(t, data, "newer_section"); got != `{"x":true}` {
		t.Fatalf("unknown section lost: %s", got)
	}
	if got := at(t, data, "accounts", 0, "from_the_future"); got != `{"a":[1,2]}` {
		t.Fatalf("unknown account key lost: %s", got)
	}
	c2, err := Load()
	if err != nil || c2.Accounts[0].ProviderID != "protonbridge" {
		t.Fatalf("reload: %v %+v", err, c2)
	}
}
