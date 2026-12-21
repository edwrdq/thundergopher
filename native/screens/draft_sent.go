package screens

import "github.com/edwrdq/thundergopher/core"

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
