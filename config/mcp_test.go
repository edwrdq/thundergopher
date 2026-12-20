package config

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestMCPOffByDefault(t *testing.T) {
	accounts := []Account{{Email: "a@example.test"}}
	for name, m := range map[string]*MCPConfig{
		"absent":          nil,
		"empty":           {},
		"unknown account": {Accounts: []MCPAccount{{Email: "other@example.test", Drafts: true}}},
		"empty email":     {Accounts: []MCPAccount{{Email: "  ", Drafts: true}}},
	} {
		c := &Config{Accounts: accounts, MCP: m}
		if g := c.MCPGrants(); len(g) != 0 {
			t.Errorf("%s: granted %d accounts, want none", name, len(g))
		}
	}
}

func TestMCPGrantsAndLabels(t *testing.T) {
	c := &Config{}
	var entries []MCPAccount
	add := func(email, label string) {
		c.Accounts = append(c.Accounts, Account{Email: email, Name: "Secret Real Name"})
		entries = append(entries, MCPAccount{Email: strings.ToUpper(email), Label: label, Drafts: true})
	}
	add("a@x.test", "Work")
	add("b@x.test", "")
	add("c@x.test", "dup")
	add("d@x.test", "DUP")
	add("e@x.test", "has@sign")
	add("f@x.test", strings.Repeat("a", 33))
	add("g@x.test", "account-1")
	add("h@x.test", "line\nbreak")
	add("i@x.test", " padded ")
	c.MCP = &MCPConfig{Accounts: entries}

	want := []string{"Work", "account-2", "account-3", "account-4", "account-5", "account-6", "account-7", "account-8", "account-9"}
	got := c.MCPGrants()
	if len(got) != len(want) {
		t.Fatalf("got %d grants, want %d", len(got), len(want))
	}
	for i, g := range got {
		if g.Label != want[i] {
			t.Errorf("grant %d label = %q, want %q", i, g.Label, want[i])
		}
	}
}

func TestMCPDuplicateEntriesOnlyTighten(t *testing.T) {
	c := &Config{
		Accounts: []Account{{Email: "a@x.test"}},
		MCP: &MCPConfig{Accounts: []MCPAccount{
			{Email: "a@x.test", Drafts: true},
			{Email: "A@x.test", Drafts: false},
		}},
	}
	g := c.MCPGrants()
	if len(g) != 1 || g[0].Drafts {
		t.Fatalf("grants = %+v, want one without drafts", g)
	}
}

// Other programs load, change and save the whole file; the grants must stay.
func TestMCPSurvivesSaveLoad(t *testing.T) {
	isolate(t)

	c := &Config{Accounts: []Account{{Email: "a@x.test"}}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	p, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["mcp"]; ok {
		t.Error("unset mcp was written to the file")
	}

	c.MCP = &MCPConfig{ReadOnly: true, Accounts: []MCPAccount{{Email: "a@x.test", Label: "L", Drafts: true}}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	other, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	other.Theme = "dark"
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.MCP == nil || !got.MCP.ReadOnly || len(got.MCP.Accounts) != 1 ||
		got.MCP.Accounts[0] != (MCPAccount{Email: "a@x.test", Label: "L", Drafts: true}) {
		t.Fatalf("mcp lost across save/load: %+v", got.MCP)
	}
}

func TestMCPGrantDraftRecipients(t *testing.T) {
	c := &Config{
		Accounts: []Account{{Email: "a@example.test"}, {Email: "b@example.test"}},
		MCP: &MCPConfig{
			Accounts:        []MCPAccount{{Email: "a@example.test"}, {Email: "b@example.test"}},
			DraftRecipients: []string{"friend@example.test"},
		},
	}
	g := c.MCPGrants()
	if len(g) != 2 {
		t.Fatalf("got %d grants, want 2", len(g))
	}
	for i := range g {
		if !slices.Equal(g[i].DraftRecipients, []string{"friend@example.test"}) {
			t.Fatalf("grant %d recipients not copied from the config", i)
		}
	}
	// Each grant owns its slice.
	g[0].DraftRecipients[0] = "changed@example.test"
	if c.MCP.DraftRecipients[0] != "friend@example.test" || g[1].DraftRecipients[0] != "friend@example.test" {
		t.Error("grants share the recipient slice")
	}

	c.MCP.DraftRecipients = nil
	if g := c.MCPGrants(); len(g[0].DraftRecipients) != 0 {
		t.Error("recipients granted without being configured")
	}
}
