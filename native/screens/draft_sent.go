package screens

import (
	"errors"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

// draftAfterSend removes the stored draft a message was written from, once
// that message was sent. It deletes exactly the one UID this client stored
// and never reports an error: a draft that stays behind is harmless. It does
// not send anything and is not part of the send path.
func (a *App) draftAfterSend(c *composeState) {
	if c == nil || c.draft == nil || a.be == nil {
		return
	}
	ref, email := core.DraftRef{Folder: c.draft.folder, UID: c.draft.uid, Validity: c.draft.validity}, c.draft.account
	be := a.be
	go func() { _ = be.DeleteDraft(email, ref) }()
}

// removeStaleDraft deletes the draft a save stored after its message was
// already sent. It is a no-op when that save failed and stored nothing.
func (a *App) removeStaleDraft(email string, ref core.DraftRef, err error) {
	if ref.UID == 0 || (err != nil && !errors.Is(err, mail.ErrOldDraftKept)) || a.be == nil {
		return
	}
	be := a.be
	go func() { _ = be.DeleteDraft(email, ref) }()
}
