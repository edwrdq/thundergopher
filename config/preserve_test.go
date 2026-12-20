package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	p, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func readFile(t *testing.T, p string) []byte {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// at returns the compacted JSON found by following object keys and list
// indexes, or "" if there is nothing there.
func at(t *testing.T, data []byte, path ...any) string {
	t.Helper()
	cur := json.RawMessage(data)
	for _, step := range path {
		switch s := step.(type) {
		case string:
			var m map[string]json.RawMessage
			if err := json.Unmarshal(cur, &m); err != nil {
				t.Fatalf("step %q: %v", s, err)
			}
			v, ok := m[s]
			if !ok {
				return ""
			}
			cur = v
		case int:
			var l []json.RawMessage
			if err := json.Unmarshal(cur, &l); err != nil {
				t.Fatalf("step %d: %v", s, err)
			}
			if s >= len(l) {
				return ""
			}
			cur = l[s]
		}
	}
	var b bytes.Buffer
	if err := json.Compact(&b, cur); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

const unknownEverywhere = `{
  "future_top": {"nested": [1, 2, {"x": null}]},
  "accounts": [
    {"name": "A", "email": "A@example.test", "future_account": "keep-a"},
    {"name": "B", "email": "b@example.test", "future_account": "keep-b"}
  ],
  "theme": "light",
  "mcp": {
    "read_only": true,
    "future_mcp": true,
    "accounts": [
      {"email": "a@example.test", "label": "work", "drafts": true, "future_grant": 7}
    ]
  }
}`

func TestSaveWithoutMCPFieldKeepsMCPSection(t *testing.T) {
	isolate(t)
	p := writeConfig(t, unknownEverywhere)
	before := readFile(t, p)

	// An older build, from before the mcp section existed.
	type legacyAccount struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	type legacy struct {
		Accounts []legacyAccount `json:"accounts"`
		Theme    string          `json:"theme"`
	}
	old := &legacy{
		Accounts: []legacyAccount{{Name: "A2", Email: "a@example.test"}},
		Theme:    "dark",
	}
	if err := save(p, old); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	for _, key := range []string{"mcp", "future_top"} {
		if want := at(t, before, key); at(t, got, key) != want {
			t.Errorf("%s = %s, want %s", key, at(t, got, key), want)
		}
	}
	if at(t, got, "theme") != `"dark"` || at(t, got, "accounts", 0, "name") != `"A2"` {
		t.Error("known fields were not written")
	}
	if at(t, got, "accounts", 0, "future_account") != `"keep-a"` {
		t.Error("unknown account key lost")
	}
	if at(t, got, "accounts", 1) != "" {
		t.Error("removed account came back")
	}
}

func TestLoadModifySaveKeepsUnknownKeys(t *testing.T) {
	isolate(t)
	p := writeConfig(t, unknownEverywhere)
	before := readFile(t, p)

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.Theme = "dark"
	c.Accounts[0].Name = "renamed"
	c.MCP.ReadOnly = false
	c.MCP.Accounts[0].Label = "home"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)

	for _, path := range [][]any{
		{"future_top"},
		{"accounts", 0, "future_account"},
		{"accounts", 1, "future_account"},
		{"mcp", "future_mcp"},
		{"mcp", "accounts", 0, "future_grant"},
	} {
		if want := at(t, before, path...); want == "" || at(t, got, path...) != want {
			t.Errorf("%v = %q, want %q", path, at(t, got, path...), want)
		}
	}
	for want, path := range map[string][]any{
		`"dark"`:    {"theme"},
		`"renamed"`: {"accounts", 0, "name"},
		`false`:     {"mcp", "read_only"},
		`"home"`:    {"mcp", "accounts", 0, "label"},
	} {
		if at(t, got, path...) != want {
			t.Errorf("%v = %q, want %q", path, at(t, got, path...), want)
		}
	}
}

func TestSaveAccountReplaceAndDelete(t *testing.T) {
	isolate(t)
	p := writeConfig(t, unknownEverywhere)

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// Replace one account with a fresh value, delete the other.
	c.Accounts = []Account{{Email: "b@example.test", Name: "fresh"}}
	c.MCP = nil
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	if at(t, got, "accounts", 0, "future_account") != `"keep-b"` {
		t.Error("replaced account lost its unknown key, or took another's")
	}
	if at(t, got, "accounts", 1) != "" || strings.Contains(string(got), "keep-a") {
		t.Error("deleted account left data behind")
	}
	// mcp is known to this build, so clearing it removes it.
	if at(t, got, "mcp") != "" {
		t.Error("cleared mcp came back")
	}
}

func TestSaveCaseVariantsAndLargeNumbers(t *testing.T) {
	isolate(t)
	p := writeConfig(t, `{"Theme":"old","ACCOUNTS":[{"Email":"a@example.test","Name":"old","big":9007199254740993}],"huge":123456789012345678901234567890,"float":1.50e+400}`)

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.Theme = "new"
	c.Accounts[0].Name = "new"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	for _, key := range []string{`"Theme"`, `"ACCOUNTS"`, `"Email"`, `"Name"`} {
		if bytes.Contains(got, []byte(key)) {
			t.Errorf("case variant %s of a known key was kept", key)
		}
	}
	for want, path := range map[string][]any{
		"9007199254740993":               {"accounts", 0, "big"},
		"123456789012345678901234567890": {"huge"},
		"1.50e+400":                      {"float"},
	} {
		if at(t, got, path...) != want {
			t.Errorf("%v = %q, want %q", path, at(t, got, path...), want)
		}
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Theme != "new" || loaded.Accounts[0].Name != "new" {
		t.Error("saved values are shadowed on load")
	}
}

func TestSaveRefusesUnreadableFile(t *testing.T) {
	for name, content := range map[string]string{
		"truncated":  `{"mcp":{"secretmarker":`,
		"trailing":   `{} secretmarker`,
		"not object": `["secretmarker"]`,
		"whitespace": "  \n",
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			p := writeConfig(t, content)
			err := (&Config{Theme: "dark"}).Save()
			if err == nil {
				t.Fatal("Save overwrote an invalid file")
			}
			if strings.Contains(err.Error(), "secretmarker") {
				t.Error("error includes file content")
			}
			if string(readFile(t, p)) != content {
				t.Error("file changed")
			}
		})
	}

	t.Run("unreadable", func(t *testing.T) {
		isolate(t)
		p, err := Path()
		if err != nil {
			t.Fatal(err)
		}
		// A directory in place of the file cannot be read.
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := (&Config{}).Save(); err == nil {
			t.Fatal("Save succeeded")
		}
	})

	t.Run("empty file", func(t *testing.T) {
		isolate(t)
		writeConfig(t, "")
		if err := (&Config{Theme: "dark"}).Save(); err != nil {
			t.Fatal(err)
		}
	})
}
