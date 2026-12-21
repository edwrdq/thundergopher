package mail

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestAppendSentFlagsAndFolder(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts", "Sent")
	raw, id, err := BuildDraft(sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	if err := AppendSent(s.acct, raw); err != nil {
		t.Fatal(err)
	}
	st := s.state(t, "Sent")
	wantUIDs(t, st, 1)
	if !hasFlag(st[1], imap.FlagSeen) || hasFlag(st[1], imap.FlagDraft) {
		t.Errorf("flags %v", st[1])
	}
	wantUIDs(t, s.state(t, "Drafts"))
	wantUIDs(t, s.state(t, "INBOX"))
	if !HasMessageID(s.acct, "Sent", id) {
		t.Error("appended message not found by Message-ID")
	}
}

func TestAppendSentNoSentFolder(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	if err := AppendSent(s.acct, []byte(plainMsg("x"))); !errors.Is(err, ErrNoFolder) {
		t.Fatalf("got %v", err)
	}
}

func TestHasMessageID(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Sent")
	s.put(t, "Sent", "Message-ID: <one@example.test>\r\n"+plainMsg("one"))
	s.put(t, "Sent", "Message-ID: <two@example.test>\r\n"+plainMsg("two"))
	s.put(t, "INBOX", "Message-ID: <inbox@example.test>\r\n"+plainMsg("three"))
	for id, want := range map[string]bool{
		"<one@example.test>": true, "<two@example.test>": true, "<three@example.test>": false,
		"<inbox@example.test>": false, "": false,
	} {
		if got := HasMessageID(s.acct, "Sent", id); got != want {
			t.Errorf("HasMessageID(%q) = %v", id, got)
		}
	}
	if HasMessageID(s.acct, "", "<one@example.test>") || HasMessageID(s.acct, "Nope", "<one@example.test>") {
		t.Error("missing folder reported a hit")
	}
}

func TestOpenInReadsThreadingHeaders(t *testing.T) {
	s := startActIMAP(t, capsFull)
	raw := "From: Ann <ann@example.test>\r\nTo: Me <" + fakeUser + ">, \"Doe, Jo\" <jo@example.test>\r\nCc: cc@example.test\r\n" +
		"Reply-To: Lists <list@example.test>\r\nSubject: hi\r\nMessage-ID: <m3@example.test>\r\n" +
		"In-Reply-To: <m2@example.test>\r\nReferences: <m1@example.test>\r\n\t<m2@example.test>\r\n" +
		"Date: Mon, 02 Jan 2006 15:04:05 +0000\r\n\r\nbody\r\n"
	uid := s.put(t, "INBOX", raw)
	m, err := OpenIn(s.acct, "INBOX", uid)
	if err != nil {
		t.Fatal(err)
	}
	if m.MessageID != "<m3@example.test>" || m.InReplyTo != "<m2@example.test>" ||
		!slices.Equal(m.References, []string{"<m1@example.test>", "<m2@example.test>"}) {
		t.Errorf("ids: %q %q %q", m.MessageID, m.InReplyTo, m.References)
	}
	if !slices.Equal(m.To, []string{"Me <" + fakeUser + ">", "jo@example.test"}) ||
		!slices.Equal(m.Cc, []string{"cc@example.test"}) || !slices.Equal(m.ReplyTo, []string{"Lists <list@example.test>"}) {
		t.Errorf("addresses: %q %q %q", m.To, m.Cc, m.ReplyTo)
	}
	if !strings.Contains(m.Text, "body") {
		t.Errorf("text %q", m.Text)
	}
}
