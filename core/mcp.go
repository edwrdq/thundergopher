package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/edwrdq/thundergopher/config"
)

var labelJunk = regexp.MustCompile(`[^A-Za-z0-9 _.-]+`)

// EnableMCP grants the MCP server access to one configured account: read
// access plus draft creation, which is all the server can ever do (it has no
// send tool). It adds an entry to the mcp.accounts list and changes nothing
// else; an account that is already listed is left as it is. It sends no mail.
func (s *Service) EnableMCP(email string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	acct, err := cfg.Find(email)
	if err != nil {
		return err
	}
	if cfg.MCP == nil {
		cfg.MCP = &config.MCPConfig{}
	}
	for _, e := range cfg.MCP.Accounts {
		if config.Normalize(e.Email) == config.Normalize(acct.Email) {
			return nil
		}
	}
	label := strings.TrimSpace(labelJunk.ReplaceAllString(acct.Name, ""))
	if len(label) > 32 {
		label = strings.TrimSpace(label[:32])
	}
	if label == "" {
		label = "mail"
	}
	base, n := label, 1
	for taken(cfg.MCP.Accounts, label) {
		n++
		suffix := fmt.Sprintf("-%d", n)
		label = strings.TrimSpace(base[:min(len(base), 32-len(suffix))]) + suffix
		if n > 1000 {
			return errors.New("no free MCP label")
		}
	}
	cfg.MCP.Accounts = append(cfg.MCP.Accounts, config.MCPAccount{Email: acct.Email, Label: label, Drafts: true})
	return cfg.Save()
}

func taken(list []config.MCPAccount, label string) bool {
	for _, e := range list {
		if strings.EqualFold(e.Label, label) {
			return true
		}
	}
	return false
}
