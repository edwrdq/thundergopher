package core

import (
	"errors"
	"testing"

	"github.com/edwrdq/thundergopher/mail"
)

func draftOf(body string) mail.DraftMessage {
	return mail.DraftMessage{
		From: chkUser, To: []string{"a@example.test"}, Bcc: []string{"hidden@example.test"},
		Subject: "plan", Body: body,
	}
}

func draftBoxCount(t *testing.T, s *Service, box string) int {
	t.Helper()
	l, err := s.FolderStatus(chkUser, []string{box})
	if err != nil || l[0].Err != nil {
		t.Fatalf("%v %v", err, l)
	}
	return int(l[0].Total)
}

func TestSaveDraftReplacesPreviousVersion(t *testing.T) {
	s := setup(t)
	memIMAP(t, s, "Drafts", "Sent")
	r1, err := s.SaveDraft(chkUser, draftOf("one"), nil)
	if err != nil || r1.UID == 0 || r1.Validity == 0 || r1.Folder != "Drafts" {
		t.Fatalf("%+v %v", r1, err)
	}
	r2, err := s.SaveDraft(chkUser, draftOf("two"), &r1)
	if err != nil || r2.UID == r1.UID || r2.Folder != "Drafts" {
		t.Fatalf("%+v %v", r2, err)
	}
	r3, err := s.SaveDraft(chkUser, draftOf("three"), &r2)
	if err != nil {
		t.Fatal(err)
	}
	if n := draftBoxCount(t, s, "Drafts"); n != 1 {
		t.Fatalf("Drafts has %d messages, want 1", n)
	}
	if n := draftBoxCount(t, s, "Sent"); n != 0 {
		t.Fatalf("Sent has %d messages", n)
	}
	got, err := s.OpenDraft(chkUser, r3.Folder, r3.UID, r3.Validity)
	if err != nil || got.Body != "three" || got.Subject != "plan" || len(got.Bcc) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.OpenDraft(chkUser, r3.Folder, r3.UID, r3.Validity+1); !errors.Is(err, mail.ErrUIDValidity) {
		t.Fatalf("stale validity: %v", err)
	}
}

func TestSaveDraftNoDraftsFolder(t *testing.T) {
	s := setup(t)
	memIMAP(t, s, "Sent")
	if ref, err := s.SaveDraft(chkUser, draftOf("x"), nil); !errors.Is(err, mail.ErrNoFolder) || ref.UID != 0 {
		t.Fatalf("%+v %v", ref, err)
	}
	if _, err := s.SaveDraft("nobody@example.test", draftOf("x"), nil); err == nil {
		t.Fatal("unknown account saved")
	}
}

func TestSaveDraftRejectsInjection(t *testing.T) {
	s := setup(t)
	memIMAP(t, s, "Drafts")
	d := draftOf("x")
	d.Subject = "a\r\nBcc: evil@example.test"
	if _, err := s.SaveDraft(chkUser, d, nil); !errors.Is(err, mail.ErrDraftHeader) {
		t.Fatalf("%v", err)
	}
	if n := draftBoxCount(t, s, "Drafts"); n != 0 {
		t.Fatalf("Drafts has %d", n)
	}
}

func TestDeleteDraft(t *testing.T) {
	s := setup(t)
	memIMAP(t, s, "Drafts")
	r, err := s.SaveDraft(chkUser, draftOf("x"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDraft(chkUser, r); err != nil {
		t.Fatal(err)
	}
	if n := draftBoxCount(t, s, "Drafts"); n != 0 {
		t.Fatalf("Drafts has %d", n)
	}
}
