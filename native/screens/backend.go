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

	// Folders, status and message actions. Every action takes the folder, the
	// UIDVALIDITY the UI saw (Summary.UIDValidity / Message.UIDValidity) and
	// UIDs; a mismatch returns mail.ErrUIDValidity and changes nothing.
	// Errors worth a message of their own: mail.ErrUIDValidity,
	// mail.ErrNoSafeExpunge, mail.ErrNotTrash, mail.ErrInTrash,
	// mail.ErrNoFolder, mail.ErrSameFolder.

	// ListFolders lists the selectable folders, INBOX first, with roles.
	ListFolders(email string) ([]mail.FolderInfo, error)
	// FolderStatus returns unread/total counts via IMAP STATUS, in the order
	// of names; a folder the server refused has Err set.
	FolderStatus(email string, names []string) ([]mail.FolderCount, error)
	// FolderMessages lists the newest messages of any folder.
	FolderMessages(email, folder string) ([]mail.Summary, error)
	// OpenIn is Open for any folder. It marks the message read only when the
	// MarkReadOnOpen setting is on.
	OpenIn(email, folder string, uid uint32) (*mail.Message, error)
	SetSeen(email, folder string, validity uint32, uids []uint32, seen bool) error
	SetFlagged(email, folder string, validity uint32, uids []uint32, flagged bool) error
	Move(email, from, to string, validity uint32, uids []uint32) error
	// Archive moves to the Archive folder, or All Mail when there is none.
	Archive(email, from string, validity uint32, uids []uint32) error
	// Delete moves to Trash; in Trash it returns mail.ErrInTrash.
	Delete(email, from string, validity uint32, uids []uint32) error
	// PermanentDelete is only allowed in the Trash folder. The UI must
	// confirm first.
	PermanentDelete(email, folder string, validity uint32, uids []uint32) error

	// DownloadDir is the default attachment folder (setting or XDG/Downloads).
	DownloadDir() (string, error)
	// SaveAttachment saves Message.Attachments[index] of message uid into
	// destDir ("" = DownloadDir) and returns the path. mail.ErrExists when the
	// file exists and overwrite is false (ask the person, then retry with
	// overwrite true); mail.ErrSymlink is final.
	SaveAttachment(email, folder string, validity, uid uint32, index int, destDir string, overwrite bool) (string, error)

	// SaveDraft stores d in the Drafts folder of the account email. With old
	// set, the new version replaces that stored draft (the new one is stored
	// first; only the old UID is removed). When the new version was stored
	// but the old copy could not be removed, the new ref is returned together
	// with an error wrapping mail.ErrOldDraftKept. It never sends mail.
	SaveDraft(email string, d mail.DraftMessage, old *core.DraftRef) (core.DraftRef, error)
	// OpenDraft reads a stored draft back for editing. A stale validity gives
	// mail.ErrUIDValidity.
	OpenDraft(email, folder string, uid, validity uint32) (mail.DraftMessage, error)
	// DeleteDraft removes one stored draft by UID, for example the draft that
	// a message was written from, once that message was sent.
	DeleteDraft(email string, ref core.DraftRef) error
}

var _ Backend = (*core.Service)(nil)
