package screens

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

func TestDemoActions(t *testing.T) {
	d := demoNoLatency()
	const acct = "ada@example.org"
	in, _ := d.Inbox(acct)
	n := uint32(len(in))
	var unread uint32
	for _, m := range in {
		if m.Unread {
			unread++
		}
	}
	st, err := d.FolderStatus(acct, []string{"INBOX", "Trash", "Nope"})
	if err != nil || st[0].Total != n || st[0].Unread != unread || st[1].Total != 0 || st[2].Err == nil {
		t.Fatalf("%+v %v", st, err)
	}
	uid := in[0].UID
	v := in[0].UIDValidity
	if v == 0 {
		t.Fatal("demo summaries carry no UIDValidity")
	}
	if err := d.SetFlagged(acct, "INBOX", v, []uint32{uid}, true); err != nil {
		t.Fatal(err)
	}
	if in, _ = d.Inbox(acct); !in[0].Flagged {
		t.Fatal("not flagged")
	}
	if err := d.SetSeen(acct, "INBOX", v+1, []uint32{uid}, true); !errors.Is(err, mail.ErrUIDValidity) {
		t.Fatalf("got %v", err)
	}
	if err := d.PermanentDelete(acct, "INBOX", v, []uint32{uid}); !errors.Is(err, mail.ErrNotTrash) {
		t.Fatalf("got %v", err)
	}
	if err := d.Delete(acct, "INBOX", v, []uint32{uid}); err != nil {
		t.Fatal(err)
	}
	if err := d.Delete(acct, "Trash", v, []uint32{uid}); !errors.Is(err, mail.ErrInTrash) {
		t.Fatalf("got %v", err)
	}
	if tr, _ := d.FolderMessages(acct, "Trash"); len(tr) != 1 {
		t.Fatalf("trash: %v", tr)
	}
	if err := d.Archive(acct, "Trash", v, []uint32{uid}); err != nil {
		t.Fatal(err)
	}
	if err := d.Move(acct, "Archive", "Archive", v, []uint32{uid}); !errors.Is(err, mail.ErrSameFolder) {
		t.Fatalf("got %v", err)
	}
	if err := d.Move(acct, "Archive", "Trash", v, []uint32{uid}); err != nil {
		t.Fatal(err)
	}
	if err := d.PermanentDelete(acct, "Trash", v, []uint32{uid}); err != nil {
		t.Fatal(err)
	}
	if st, _ = d.FolderStatus(acct, []string{"INBOX", "Trash", "Archive"}); st[0].Total != n-1 || st[1].Total != 0 || st[2].Total != 2 { // Archive holds two demo messages already
		t.Fatalf("%+v", st)
	}
	// Default open keeps unread; MarkReadOnOpen reads.
	var un uint32
	for _, m := range in {
		if m.Unread && m.UID != uid {
			un = m.UID
			break
		}
	}
	d.OpenIn(acct, "INBOX", un)
	if st, _ = d.FolderStatus(acct, []string{"INBOX"}); st[0].Unread != unread-boolU(in[0].Unread) {
		t.Fatalf("open changed unread: %+v", st)
	}
	d.SaveSettings(core.Settings{MarkReadOnOpen: true})
	d.OpenIn(acct, "INBOX", un)
	if st, _ = d.FolderStatus(acct, []string{"INBOX"}); st[0].Unread != unread-boolU(in[0].Unread)-1 {
		t.Fatalf("MarkReadOnOpen: %+v", st)
	}
}

func boolU(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func TestDemoSaveAttachmentOnlyWritesToGivenDir(t *testing.T) {
	d := demoNoLatency()
	in, _ := d.Inbox("ada@example.org")
	var uid uint32
	for _, m := range in {
		if m.UID%5 == 2 {
			uid = m.UID
			break
		}
	}
	if uid == 0 {
		t.Skip("no demo message with attachments")
	}
	msg, err := d.Open("ada@example.org", uid)
	if err != nil || len(msg.Attachments) != 2 {
		t.Fatalf("%v %v", msg, err)
	}
	if _, err := d.SaveAttachment("ada@example.org", "INBOX", msg.UIDValidity, uid, 0, "", false); err == nil {
		t.Fatal("saved with no destination")
	}
	dir := t.TempDir()
	p, err := d.SaveAttachment("ada@example.org", "INBOX", msg.UIDValidity, uid, 1, dir, false)
	if err != nil || filepath.Dir(p) != dir || filepath.Base(p) != "notes.txt" {
		t.Fatalf("%q %v", p, err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveAttachment("ada@example.org", "INBOX", msg.UIDValidity, uid, 1, dir, false); !errors.Is(err, mail.ErrExists) {
		t.Fatalf("got %v", err)
	}
}
