package screens

import (
	"errors"
	"strings"

	"github.com/edwrdq/thundergopher/mail"
)

// Editing a stored draft: in a Drafts folder the key E opens the draft under
// the cursor (or the open one) in compose with all its fields. The compose
// keeps the draft's reference, so every further save replaces that draft
// (the new version is stored first, then only the old UID is removed).
// Opening only fills the form; nothing is sent.

// inDrafts says whether the list on screen is the account's Drafts folder.
func (a *App) inDrafts() bool {
	if a.all || a.query != "" {
		return false
	}
	f, ok := a.folderInfo(a.listFolder())
	return ok && f.Role == mail.RoleDrafts
}

// editDraft is the E key.
func (a *App) editDraft() {
	switch {
	case !a.inDrafts():
		a.say("E: edit works on a message in a Drafts folder (gn / gp switch folders)", true)
		return
	case a.composeActive() || a.compose != nil: // also one that is not on screen
		a.say("E: finish or discard the open draft first", true)
		return
	}
	p := a.pickTargets()
	if len(p.sums) != 1 || p.batch {
		a.say("E: pick one draft to edit", true)
		return
	}
	m := p.sums[0]
	acct, folder, uid, validity := m.Account, a.listFolder(), m.UID, m.UIDValidity
	ds := a.dx()
	ds.editGen++
	gen := ds.editGen
	ds.editing = true
	be := a.be
	go func() {
		d, err := be.OpenDraft(acct, folder, uid, validity)
		a.post(func() { a.applyEditDraft(gen, acct, folder, uid, validity, d, err) })
	}()
}

func (a *App) applyEditDraft(gen int, acct, folder string, uid, validity uint32, d mail.DraftMessage, err error) {
	ds := a.dx()
	if gen != ds.editGen {
		return
	}
	ds.editing = false
	if err != nil {
		if errors.Is(err, mail.ErrUIDValidity) {
			a.say("E: the folder changed on the server; refresh and try again", true)
		} else if errors.Is(err, mail.ErrDraftTooLarge) {
			a.say("E: this draft is too large to edit here", true)
		} else {
			a.say("E: couldn't open the draft", true)
		}
		return
	}
	if a.view != viewMail || a.composeActive() || a.compose != nil {
		return
	}
	a.openCompose(&composeInit{
		account: acct,
		to:      strings.Join(d.To, ", "), cc: strings.Join(d.Cc, ", "), bcc: strings.Join(d.Bcc, ", "),
		subject: d.Subject, body: d.Body,
		inReplyTo: d.InReplyTo, references: d.References,
		draft: &draftRef{account: acct, folder: folder, uid: uid, validity: validity}, label: "draft",
	})
	if d.Lossy {
		a.say("note: attachments or an HTML version in this draft are not kept when you save", false)
	}
}
