package screens

import (
	"errors"
	"hash/fnv"
	netmail "net/mail"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

// Saving the draft being written: ctrl-s (manual) and a debounced autosave.
// A save stores the draft in the account's Drafts folder over IMAP (the new
// version first, then only the old UID is removed). Nothing here sends mail,
// and nothing here is reachable from the confirm step's send button.
//
// Rules of the autosave:
//   - it runs only while a compose is open, the draft is dirty and its content
//     changed since the last save, and only autosaveDelay after the last change;
//   - one save is in flight at a time, on its own goroutine; its result is
//     applied on the frame goroutine only if the compose is still the one it
//     was started for (generation guard);
//   - the clock is App.Now, so tests drive it;
//   - after a failure it waits autosaveBackoff before trying again.

const (
	autosaveDelay   = 3 * time.Second
	autosaveBackoff = 30 * time.Second
)

// fingerprint is a hash of everything a saved draft contains.
func (c *composeState) fingerprint() uint64 {
	h := fnv.New64a()
	for _, s := range []string{c.from.Value, c.to.Text(), c.cc.Text(), c.bcc.Text(), c.subject.Text(), c.body.Text()} {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return h.Sum64()
}

// empty says the draft has no content at all (nothing worth storing).
func (c *composeState) empty() bool {
	return strings.TrimSpace(c.to.Text()+c.cc.Text()+c.bcc.Text()+c.subject.Text()+c.body.Text()) == ""
}

// recipientList splits a recipient field and keeps the entries that are valid
// addresses; skipped counts the others (an address half typed).
func recipientList(s string) (ok []string, skipped int) {
	for _, r := range splitRecipients(s) {
		if _, err := netmail.ParseAddress(r); err != nil {
			skipped++
			continue
		}
		ok = append(ok, r)
	}
	return ok, skipped
}

// headerSafe replaces characters that cannot be inside a header value with a
// space.
func headerSafe(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return r
		case r < 0x20, r == 0x7f, r == 0x85, r == 0x2028, r == 0x2029, r == 0xfeff:
			return ' '
		}
		return r
	}, s)
}

// draftMessage turns the compose form into a draft to store. Recipients that
// are not valid addresses yet are left out (and counted); the subject and body
// are made safe for the message, so a half-written draft always saves.
func (c *composeState) draftMessage() (d mail.DraftMessage, skipped int) {
	var n int
	d.From = c.from.Value
	d.To, n = recipientList(c.to.Text())
	skipped += n
	d.Cc, n = recipientList(c.cc.Text())
	skipped += n
	d.Bcc, n = recipientList(c.bcc.Text())
	skipped += n
	d.Subject = headerSafe(c.subject.Text())
	d.Body = strings.ReplaceAll(c.body.Text(), "\x00", "")
	d.InReplyTo = c.inReplyTo
	d.References = slices.Clone(c.references)
	return d, skipped
}

// draftSnap is the form's text when a save started, to rebase the discard
// guard on after the save.
type draftSnap struct{ to, cc, bcc, subject, body string }

// syncDraftState makes the autosave state belong to the open compose. A new
// compose starts clean: what it opened with (empty, a reply prefill, a stored
// draft) counts as saved, so nothing is stored until the person changes it.
func (a *App) syncDraftState() *draftUI {
	ds := a.dx()
	c := a.compose
	if !a.composeActive() {
		if ds.c != nil {
			ds.c = nil // let go of the closed draft
			ds.saveGen++
			ds.inflight, ds.again = false, false
		}
		return ds
	}
	if ds.c != c {
		ds.c = c
		ds.saveGen++
		ds.inflight, ds.again, ds.off, ds.backoff = false, false, false, time.Time{}
		ds.cur = c.fingerprint()
		ds.saved, ds.changedAt = ds.cur, time.Time{}
	}
	return ds
}

// draftTick runs once per frame (from handleKeys). It starts the autosave
// when its time has come and asks for a frame at that time.
func (a *App) draftTick(gtx layout.Context) {
	ds := a.syncDraftState()
	if !a.composeActive() {
		return
	}
	c := a.compose
	now := a.Now()
	if fp := c.fingerprint(); fp != ds.cur {
		ds.cur, ds.changedAt = fp, now
	}
	if ds.cur == ds.saved || ds.off || ds.inflight || c.sending || c.done || c.sent {
		return
	}
	due := ds.changedAt.Add(autosaveDelay)
	if ds.backoff.After(due) {
		due = ds.backoff
	}
	if now.Before(due) {
		gtx.Execute(op.InvalidateCmd{At: due})
		return
	}
	if !c.dirty() {
		return
	}
	a.startDraftSave(false)
}

// saveDraftKey is ctrl-s: save the draft now.
func (a *App) saveDraftKey() {
	if !a.composeActive() {
		return
	}
	c := a.compose
	ds := a.syncDraftState()
	if c.sending || c.done || c.sent {
		return
	}
	if ds.inflight {
		ds.again = true
		a.say("saving the draft...", false)
		return
	}
	ds.cur = c.fingerprint()
	switch {
	case c.empty():
		a.say("nothing to save yet", false)
	case ds.cur == ds.saved && c.draft != nil:
		a.say("draft saved", false) // nothing changed since the last save
	default:
		a.startDraftSave(true)
	}
}

// startDraftSave stores the form on a goroutine. At most one runs per
// compose.
func (a *App) startDraftSave(manual bool) {
	c := a.compose
	ds := a.dx()
	if c == nil || ds.inflight || c.sent {
		return
	}
	from := c.from.Value
	if core.AcctIndex(a.accounts, from) < 0 {
		if manual {
			a.say("E: pick an account in from to save the draft", true)
		}
		return
	}
	d, skipped := c.draftMessage()
	var old *core.DraftRef
	if c.draft != nil && sameAccount(c.draft.account, from) {
		old = &core.DraftRef{Folder: c.draft.folder, UID: c.draft.uid, Validity: c.draft.validity}
	}
	fp := c.fingerprint()
	snap := draftSnap{c.to.Text(), c.cc.Text(), c.bcc.Text(), c.subject.Text(), c.body.Text()}
	ds.inflight = true
	gen := ds.saveGen
	be := a.be
	go func() {
		ref, err := be.SaveDraft(from, d, old)
		a.post(func() { a.draftSaved(c, gen, fp, snap, from, ref, err, skipped) })
	}()
}

// draftSaved applies a save's result on the frame goroutine.
func (a *App) draftSaved(c *composeState, gen int, fp uint64, snap draftSnap, from string, ref core.DraftRef, err error, skipped int) {
	if c.sent {
		// The message was sent while this save was running: the draft it just
		// stored is stale, remove it (only that UID).
		a.removeStaleDraft(from, ref, err)
		return
	}
	ds := a.dx()
	if gen != ds.saveGen || a.compose != c {
		return // the draft was closed or replaced meanwhile
	}
	ds.inflight = false
	kept := errors.Is(err, mail.ErrOldDraftKept) && ref.UID != 0
	if err != nil && !kept {
		ds.again = false
		ds.backoff = a.Now().Add(autosaveBackoff)
		if errors.Is(err, mail.ErrNoFolder) {
			ds.off = true
			a.say("E: this account has no Drafts folder: the draft is not saved", true)
			return
		}
		a.say("E: couldn't save the draft ("+draftErrText(err)+")", true)
		return
	}
	c.draft = &draftRef{account: from, folder: ref.Folder, uid: ref.UID, validity: ref.Validity}
	c.saved = &snap
	ds.saved = fp
	if c.reply {
		// Leaving a draft that was saved and not touched since needs no
		// question: what was saved is now the baseline of the discard guard.
		// (A plain new message has no baseline in compose.go; see the report.)
		c.initTo, c.initCc, c.initBcc, c.initSubject, c.initBody = snap.to, snap.cc, snap.bcc, snap.subject, snap.body
	}
	switch {
	case kept:
		a.say("draft saved (the previous copy could not be removed)", false)
	case skipped > 0:
		a.say("draft saved (an address that is not complete yet was left out)", false)
	default:
		a.say("draft saved", false)
	}
	if ds.again {
		ds.again = false
		if c.fingerprint() != ds.saved {
			a.startDraftSave(true)
		}
	}
}

// draftErrText is a short reason for the status line; it never includes
// server text, addresses or message content.
func draftErrText(err error) string {
	switch {
	case errors.Is(err, mail.ErrUIDValidity):
		return "the Drafts folder changed"
	case errors.Is(err, mail.ErrDraftHeader), errors.Is(err, mail.ErrDraftInvalid):
		return "the draft has text that cannot be stored"
	case reUnreachable.MatchString(err.Error()):
		return "the mail server can't be reached"
	}
	return "see the account settings"
}
