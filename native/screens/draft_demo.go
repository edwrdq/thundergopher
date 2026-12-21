package screens

import (
	"fmt"
	"slices"
	"strings"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

// The demo's drafts: kept in memory, shown in its Drafts folder, never
// written anywhere and never sent.

func draftKey(email string, uid uint32) string {
	return fmt.Sprintf("%s\x00%d", config.Normalize(email), uid)
}

// fillHeadersLocked gives a demo message the headers a reply needs.
func (d *Demo) fillHeadersLocked(msg *mail.Message, email string, uid uint32) {
	msg.MessageID = fmt.Sprintf("<demo-%d@example.org>", uid)
	msg.To = []string{email}
	if uid%3 == 0 {
		msg.Cc = []string{"Katherine Johnson <katherine@example.org>"}
	}
	if strings.HasPrefix(strings.ToLower(msg.Subject), "re:") {
		msg.References = []string{"<demo-root@example.org>"}
	}
}

// SaveDraft stores d in the demo's Drafts folder of the account. With old set
// the earlier version is removed, but only that one and only when it is in the
// Drafts folder with the demo's validity; otherwise it is left alone.
func (d *Demo) SaveDraft(email string, dm mail.DraftMessage, old *core.DraftRef) (core.DraftRef, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.hasAccount(email) {
		return core.DraftRef{}, fmt.Errorf("account %q: %w", email, config.ErrAccountNotFound)
	}
	if dm.From == "" {
		dm.From = email
	}
	// The same checks the real store does, so the demo refuses what it would.
	if _, _, err := mail.BuildDraft(dm); err != nil {
		return core.DraftRef{}, err
	}
	if d.nextDraft == 0 {
		d.nextDraft = 9000
	}
	d.nextDraft++
	uid := d.nextDraft
	box := d.boxLocked(email, "Drafts")
	if old != nil && old.Folder == "Drafts" && old.Validity == demoValidity {
		box = slices.DeleteFunc(slices.Clone(box), func(m mail.Summary) bool { return m.UID == old.UID })
		delete(d.drafts, draftKey(email, old.UID))
	}
	if d.drafts == nil {
		d.drafts = map[string]mail.DraftMessage{}
	}
	d.drafts[draftKey(email, uid)] = dm
	subject := dm.Subject
	if strings.TrimSpace(subject) == "" {
		subject = "(no subject)"
	}
	sum := mail.Summary{UID: uid, From: email, FromAddr: email, Subject: subject, Date: d.now, UIDValidity: demoValidity}
	d.setBoxLocked(email, "Drafts", append([]mail.Summary{sum}, box...))
	return core.DraftRef{Folder: "Drafts", UID: uid, Validity: demoValidity}, nil
}

// OpenDraft returns a draft saved with SaveDraft, or a plain draft made from
// the demo message when it was not (the fixed demo draft).
func (d *Demo) OpenDraft(email, folder string, uid, validity uint32) (mail.DraftMessage, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkLocked(email, folder, validity); err != nil {
		return mail.DraftMessage{}, err
	}
	if dm, ok := d.drafts[draftKey(email, uid)]; ok && folder == "Drafts" {
		dm.To, dm.Cc, dm.Bcc = slices.Clone(dm.To), slices.Clone(dm.Cc), slices.Clone(dm.Bcc)
		return dm, nil
	}
	for _, m := range d.boxLocked(email, folder) {
		if m.UID == uid {
			return mail.DraftMessage{From: email, Subject: m.Subject, Body: demoText(m.From)}, nil
		}
	}
	return mail.DraftMessage{}, fmt.Errorf("message %d not found", uid)
}

// DraftsOf returns the drafts the demo holds for an account, for tests.
func (d *Demo) DraftsOf(email string) []mail.DraftMessage {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []mail.DraftMessage
	for _, m := range d.boxLocked(email, "Drafts") {
		if dm, ok := d.drafts[draftKey(email, m.UID)]; ok {
			out = append(out, dm)
		}
	}
	return out
}

// DeleteDraft removes one demo draft, and only that one.
func (d *Demo) DeleteDraft(email string, ref core.DraftRef) error {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if ref.Folder != "Drafts" || ref.Validity != demoValidity {
		return nil
	}
	box := d.boxLocked(email, "Drafts")
	d.setBoxLocked(email, "Drafts", slices.DeleteFunc(slices.Clone(box), func(m mail.Summary) bool { return m.UID == ref.UID }))
	delete(d.drafts, draftKey(email, ref.UID))
	return nil
}
