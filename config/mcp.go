package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// MCPConfig controls what the MCP server may access. It is off by default: a
// nil value, or an empty account list, grants nothing.
type MCPConfig struct {
	// ReadOnly forbids draft creation for every account.
	ReadOnly bool         `json:"read_only"`
	Accounts []MCPAccount `json:"accounts"`
	// DraftRecipients are the addresses, besides the account's own, that drafts
	// may be addressed to.
	DraftRecipients []string `json:"draft_recipients,omitempty"`
}

// MCPAccount grants read access to one configured account.
type MCPAccount struct {
	Email string `json:"email"`
	Label string `json:"label"`
	// Drafts also allows creating drafts.
	Drafts bool `json:"drafts"`
}

// MCPGrant is an entry of MCPConfig matched to a configured account.
type MCPGrant struct {
	Account Account
	Label   string
	Drafts  bool
	// DraftRecipients is a copy of MCPConfig.DraftRecipients.
	DraftRecipients []string
}

var (
	mcpLabel         = regexp.MustCompile(`^[A-Za-z0-9 _.-]{1,32}$`)
	mcpFallbackLabel = regexp.MustCompile(`(?i)^account-[0-9]+$`)
)

// MCPGrants returns the accounts the MCP server may access, in the order of
// mcp.accounts. Entries whose email is not in Accounts grant nothing. If an
// email is listed more than once, drafts need every entry to allow them.
//
// A label is the configured one when it is well formed and unique, and
// "account-N" (1-based position in mcp.accounts) otherwise. It is never taken
// from Account.Name.
func (c *Config) MCPGrants() []MCPGrant {
	if c.MCP == nil {
		return nil
	}
	uses := map[string]int{}
	for _, e := range c.MCP.Accounts {
		uses[strings.ToLower(e.Label)]++
	}
	var out []MCPGrant
	index := map[string]int{}
	for i, e := range c.MCP.Accounts {
		key := Normalize(e.Email)
		if key == "" {
			continue
		}
		if j, ok := index[key]; ok {
			out[j].Drafts = out[j].Drafts && e.Drafts
			continue
		}
		a, err := c.Find(e.Email)
		if err != nil {
			continue
		}
		fallback := fmt.Sprintf("account-%d", i+1)
		label := e.Label
		if !mcpLabel.MatchString(label) || label != strings.TrimSpace(label) ||
			uses[strings.ToLower(label)] > 1 ||
			// A label shaped like a fallback could collide with one.
			(mcpFallbackLabel.MatchString(label) && !strings.EqualFold(label, fallback)) {
			label = fallback
		}
		index[key] = len(out)
		out = append(out, MCPGrant{
			Account:         *a,
			Label:           label,
			Drafts:          e.Drafts,
			DraftRecipients: slices.Clone(c.MCP.DraftRecipients),
		})
	}
	return out
}
