package core

import (
	"github.com/edwrdq/thundergopher/mail"
)

// Drafts for the native UI. Saving a draft only stores it in the account's
// Drafts folder over IMAP; nothing here can send mail.

// DraftRef names a stored draft: the folder it is in, the UID this client got
// when it stored it and the folder's UIDVALIDITY then. The zero value means
// "no draft stored yet".
type DraftRef struct {
	Folder   string
	UID      uint32
	Validity uint32
}

// DraftStore is the part of Service the draft UI needs.
type DraftStore interface {
	SaveDraft(email string, d mail.DraftMessage, old *DraftRef) (DraftRef, error)
	OpenDraft(email, folder string, uid, validity uint32) (mail.DraftMessage, error)
}

var _ DraftStore = (*Service)(nil)

// SaveDraft stores d in the Drafts folder of the account email. With old set
// (a ref returned by an earlier SaveDraft, or by opening a draft) the new
// version replaces that draft: the new one is stored first and then only the
// old UID is removed (see mail.ReplaceDraft for the safety rules).
//
// When the new version was stored but the old copy could not be removed, the
// new ref is returned together with an error wrapping mail.ErrOldDraftKept:
// the caller keeps the ref (so the next save replaces the right copy) and may
// tell the person.
func (s *Service) SaveDraft(email string, d mail.DraftMessage, old *DraftRef) (DraftRef, error) {
	a, err := s.resolve(email)
	if err != nil {
		return DraftRef{}, err
	}
	if d.From == "" {
		d.From = a.From
	}
	folder := ""
	var ouid, oval uint32
	if old != nil {
		folder, ouid, oval = old.Folder, old.UID, old.Validity
	}
	uid, val, err := mail.ReplaceDraft(a, folder, ouid, oval, d)
	if uid == 0 {
		return DraftRef{}, err
	}
	f, ferr := mail.DiscoverFolders(a) // cached by the call above
	if ferr != nil {
		return DraftRef{}, ferr
	}
	return DraftRef{Folder: f.Drafts, UID: uid, Validity: val}, err
}

// OpenDraft reads the stored draft uid of folder back (mail.ReadDraft).
func (s *Service) OpenDraft(email, folder string, uid, validity uint32) (mail.DraftMessage, error) {
	a, err := s.resolve(email)
	if err != nil {
		return mail.DraftMessage{}, err
	}
	return mail.ReadDraft(a, folder, uid, validity)
}

// DeleteDraft removes a stored draft (for example after the message written
// from it was sent). Only that UID is removed; see mail.DeleteDraft.
func (s *Service) DeleteDraft(email string, ref DraftRef) error {
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	return mail.DeleteDraft(a, ref.Folder, ref.UID, ref.Validity)
}
