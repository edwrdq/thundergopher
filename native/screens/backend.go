// Package screens holds the real screens of the native thundergopher UI: the
// folders panel, mail list, reader, search, settings and status line, wired
// together in App.
//
// Rules this package keeps:
//   - Nothing in the frame loop blocks. Every Backend call runs on its own
//     goroutine; its result is posted back with App.post and applied at the
//     start of the next frame, after a generation check that drops stale
//     results.
//   - The only send path is compose_confirm.go's doSend, reached only from the
//     compose confirm button (see core/sendguard_test.go).
//   - Passwords and message content are never logged or printed.
//   - Colours and sizes come from the theme (native/theme) via ui.Env.
package screens

import (
	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

// Backend is what the screens need from the outside world. *core.Service
// satisfies it; Demo is an in-memory stand-in with fake data.
type Backend interface {
	Accounts() ([]config.Account, error)
	Inbox(email string) ([]mail.Summary, error)
	Search(email, query string) ([]mail.Summary, error)
	InboxAll() ([]mail.Summary, error)
	Open(email string, uid uint32) (*mail.Message, error)
	SaveAccount(account config.Account, password string) error
	DeleteAccount(email string) error
	HasPassword(email string) (bool, error)
	Invalidate()
	LoadSettings() (core.Settings, error)
	SaveSettings(core.Settings) error
	// CheckConnection tests the IMAP login and SMTP sign-in of an account
	// that is not saved yet. It never sends mail and never touches the
	// keyring or the config.
	CheckConnection(account config.Account, password string) error
	// EnableMCP lets the MCP server read the account and create drafts. The
	// setup wizard calls it only when the person turned MCP on.
	EnableMCP(email string) error
}

var _ Backend = (*core.Service)(nil)
