package core

import (
	"github.com/edwrdq/thundergopher/mail"
)

// Message actions and folder queries for the native UI. Every action takes
// the folder, the UIDVALIDITY the UI saw (mail.Summary.UIDValidity or
// mail.Message.UIDValidity) and UIDs; a mismatch returns mail.ErrUIDValidity
// and changes nothing. None of these can send mail.

// OpenIn fetches one message of folder without marking it read, unless the
// MarkReadOnOpen setting is on: then \Seen is set after a successful read
// (a failure to set it never fails the open). The message's HTML is empty: use
// PlainBody, SanitizedHTML or RawHTML.
func (s *Service) OpenIn(email, folder string, uid uint32) (*mail.Message, error) {
	a, err := s.resolve(email)
	if err != nil {
		return nil, err
	}
	m, err := mail.OpenUnsanitized(a, folder, uid)
	if err != nil {
		return nil, err
	}
	if st, serr := s.LoadSettings(); serr == nil && st.MarkReadOnOpen {
		_ = mail.SetSeen(a, folder, m.UIDValidity, []uint32{uid}, true)
	}
	return m, nil
}

// FolderMessages lists the newest messages of any folder (no date limit).
func (s *Service) FolderMessages(email, folder string) ([]mail.Summary, error) {
	a, err := s.resolve(email)
	if err != nil {
		return nil, err
	}
	return mail.ListFolder(a, folder, inboxLimit, 0)
}

// ListFolders lists every selectable folder with its role, for a picker.
func (s *Service) ListFolders(email string) ([]mail.FolderInfo, error) {
	a, err := s.resolve(email)
	if err != nil {
		return nil, err
	}
	return mail.ListFolders(a)
}

// FolderStatus returns unread and total counts of the named folders using
// IMAP STATUS on one connection. It is not cached: the caller decides how
// often to ask.
func (s *Service) FolderStatus(email string, names []string) ([]mail.FolderCount, error) {
	a, err := s.resolve(email)
	if err != nil {
		return nil, err
	}
	return mail.FolderStatus(a, names)
}

// SetSeen marks messages read (true) or unread (false).
func (s *Service) SetSeen(email, folder string, validity uint32, uids []uint32, seen bool) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	return mail.SetSeen(a, folder, validity, uids, seen)
}

// SetFlagged stars or unstars messages.
func (s *Service) SetFlagged(email, folder string, validity uint32, uids []uint32, flagged bool) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	return mail.SetFlagged(a, folder, validity, uids, flagged)
}

// Move moves messages between folders.
func (s *Service) Move(email, from, to string, validity uint32, uids []uint32) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	return mail.Move(a, from, to, validity, uids)
}

// Archive moves messages to Archive (or All Mail on Gmail-style accounts).
func (s *Service) Archive(email, from string, validity uint32, uids []uint32) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	return mail.Archive(a, from, validity, uids)
}

// Delete moves messages to Trash (reversible). In Trash it returns
// mail.ErrInTrash: use PermanentDelete after confirming.
func (s *Service) Delete(email, from string, validity uint32, uids []uint32) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	return mail.Delete(a, from, validity, uids)
}

// PermanentDelete erases messages for good. Only allowed with folder equal to
// the account's Trash folder (mail.ErrNotTrash otherwise). The UI must ask
// for confirmation first.
func (s *Service) PermanentDelete(email, folder string, validity uint32, uids []uint32) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	return mail.PermanentDelete(a, folder, validity, uids)
}
