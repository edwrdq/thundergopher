package mail

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// actIMAP is an in-process IMAP server (implicit TLS on 127.0.0.1) over the
// go-imap in-memory backend. Its capability set is chosen per test, and it
// records the commands the tests care about.
type actIMAP struct {
	acct Account
	user *imapmemserver.User

	mu          sync.Mutex
	moves       int
	plainExpung int // EXPUNGE without a UID set
	uidExpunges [][]uint32
	logins      atomic.Int32
	selects     atomic.Int32
	fetches     atomic.Int32
}

var (
	capsFull    = imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapMove: {}, imap.CapUIDPlus: {}}
	capsNoMove  = imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}}
	capsNothing = imap.CapSet{imap.CapIMAP4rev1: {}}
)

type actSession struct {
	imapserver.SessionIMAP4rev2
	s *actIMAP
}

func (x actSession) Login(u, p string) error {
	x.s.logins.Add(1)
	return x.SessionIMAP4rev2.Login(u, p)
}

func (x actSession) Select(n string, o *imap.SelectOptions) (*imap.SelectData, error) {
	x.s.selects.Add(1)
	return x.SessionIMAP4rev2.Select(n, o)
}

func (x actSession) Move(w *imapserver.MoveWriter, n imap.NumSet, dest string) error {
	x.s.mu.Lock()
	x.s.moves++
	x.s.mu.Unlock()
	return x.SessionIMAP4rev2.Move(w, n, dest)
}

func (x actSession) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	x.s.mu.Lock()
	if uids == nil {
		x.s.plainExpung++
	} else {
		var l []uint32
		for _, r := range *uids {
			for u := r.Start; u <= r.Stop; u++ {
				l = append(l, uint32(u))
			}
		}
		x.s.uidExpunges = append(x.s.uidExpunges, l)
	}
	x.s.mu.Unlock()
	return x.SessionIMAP4rev2.Expunge(w, uids)
}

func startActIMAP(t testing.TB, caps imap.CapSet, boxes ...string) *actIMAP {
	t.Helper()
	cert, _ := selfSignedFor(t, "localhost")
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(fakeUser, fakePass)
	for _, b := range append([]string{"INBOX"}, boxes...) {
		if err := u.Create(b, nil); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddUser(u)
	s := &actIMAP{user: u}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return actSession{mem.NewSession().(imapserver.SessionIMAP4rev2), s}, nil, nil
		},
		Caps:   caps,
		Logger: quiet{},
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}}))
	t.Cleanup(func() { srv.Close() })
	s.acct = imapAcct(ln.Addr().String(), false)
	InvalidateFolders(s.acct)
	t.Cleanup(func() { InvalidateFolders(s.acct) })
	return s
}

func plainMsg(subject string) string {
	return "From: Sender <sender@example.test>\r\nTo: " + fakeUser + "\r\nSubject: " + subject +
		"\r\nDate: Mon, 02 Jan 2006 15:04:05 +0000\r\n\r\nbody of " + subject + "\r\n"
}

// put appends a message and returns its UID.
func (s *actIMAP) put(t testing.TB, box, raw string, flags ...imap.Flag) uint32 {
	t.Helper()
	d, err := s.user.Append(box, memLiteral{strings.NewReader(raw), int64(len(raw))},
		&imap.AppendOptions{Flags: flags})
	if err != nil {
		t.Fatal(err)
	}
	return uint32(d.UID)
}

// validity returns the UIDVALIDITY of a folder (via STATUS).
func (s *actIMAP) validity(t testing.TB, box string) uint32 {
	t.Helper()
	d, err := s.user.Status(box, &imap.StatusOptions{UIDValidity: true})
	if err != nil {
		t.Fatal(err)
	}
	return d.UIDValidity
}

// state returns uid -> flags for a folder, read over IMAP.
func (s *actIMAP) state(t testing.TB, box string) map[uint32][]imap.Flag {
	t.Helper()
	c, err := dial(s.acct)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login(s.acct.User, s.acct.Pass).Wait(); err != nil {
		t.Fatal(err)
	}
	sel, err := c.Select(box, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		t.Fatal(err)
	}
	out := map[uint32][]imap.Flag{}
	if sel.NumMessages == 0 {
		return out
	}
	var set imap.UIDSet
	set.AddRange(1, 0)
	msgs, err := c.Fetch(set, &imap.FetchOptions{UID: true, Flags: true}).Collect()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		out[uint32(m.UID)] = m.Flags
	}
	return out
}

func uidsOf(m map[uint32][]imap.Flag) []uint32 {
	var l []uint32
	for u := range m {
		l = append(l, u)
	}
	slices.Sort(l)
	return l
}

func hasFlag(fl []imap.Flag, f imap.Flag) bool { return slices.Contains(fl, f) }

func wantUIDs(t *testing.T, got map[uint32][]imap.Flag, want ...uint32) {
	t.Helper()
	if g := uidsOf(got); !slices.Equal(g, want) {
		t.Fatalf("uids = %v, want %v", g, want)
	}
}

func TestFolderStatusCounts(t *testing.T) {
	s := startActIMAP(t, capsFull, "Drafts", "Empty")
	s.put(t, "INBOX", plainMsg("a"))
	s.put(t, "INBOX", plainMsg("b"), imap.FlagSeen)
	s.put(t, "INBOX", plainMsg("c"))
	s.put(t, "Drafts", plainMsg("d"), imap.FlagSeen)

	got, err := FolderStatus(s.acct, []string{"INBOX", "Drafts", "Empty", "Missing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d results", len(got))
	}
	for i, w := range []struct{ unread, total uint32 }{{2, 3}, {0, 1}, {0, 0}} {
		if got[i].Err != nil || got[i].Unread != w.unread || got[i].Total != w.total || got[i].UIDValidity == 0 {
			t.Errorf("%s: %+v, want %+v", got[i].Name, got[i], w)
		}
	}
	if got[3].Err == nil {
		t.Error("missing folder should report an error, not fail the others")
	}
	if n := s.logins.Load(); n != 1 {
		t.Errorf("logins = %d, want 1 connection", n)
	}
	if n := s.selects.Load(); n != 0 {
		t.Errorf("selects = %d: STATUS must not select", n)
	}
	// Unread counts follow flag changes.
	if err := SetSeen(s.acct, "INBOX", s.validity(t, "INBOX"), []uint32{1}, true); err != nil {
		t.Fatal(err)
	}
	got, _ = FolderStatus(s.acct, []string{"INBOX"})
	if got[0].Unread != 1 {
		t.Errorf("unread after SetSeen = %d", got[0].Unread)
	}
}

func TestListFoldersRoles(t *testing.T) {
	s := startActIMAP(t, capsFull, "Trash", "Archive", "Drafts", "Sent", "Work", "Junk")
	got, err := ListFolders(s.acct)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	roles := map[string]string{}
	for _, f := range got {
		names = append(names, f.Name)
		roles[f.Name] = f.Role
	}
	want := []string{"INBOX", "Drafts", "Sent", "Archive", "Junk", "Trash", "Work"}
	if !slices.Equal(names, want) {
		t.Fatalf("order = %v, want %v", names, want)
	}
	for n, r := range map[string]string{"INBOX": RoleInbox, "Drafts": RoleDrafts, "Sent": RoleSent,
		"Archive": RoleArchive, "Junk": RoleJunk, "Trash": RoleTrash, "Work": ""} {
		if roles[n] != r {
			t.Errorf("role of %s = %q, want %q", n, roles[n], r)
		}
	}
}

func TestBuildFolderInfosSkipsUnselectable(t *testing.T) {
	got := buildFolderInfos([]ListEntry{
		{Name: "[Gmail]", Attrs: []string{`\Noselect`}},
		{Name: "inbox"}, {Name: "[Gmail]/All Mail"}, {Name: "[Gmail]/Trash"}, {Name: "Zed"}, {Name: "alpha"},
	}, Account{Host: "x", User: "gmailstyle"})
	InvalidateFolders(Account{Host: "x", User: "gmailstyle"})
	var names []string
	for _, f := range got {
		names = append(names, f.Name+"="+f.Role)
	}
	want := []string{"inbox=inbox", "[Gmail]/All Mail=all", "[Gmail]/Trash=trash", "alpha=", "Zed="}
	if !slices.Equal(names, want) {
		t.Fatalf("got %v want %v", names, want)
	}
}

func TestSetSeenAndFlagged(t *testing.T) {
	s := startActIMAP(t, capsFull)
	u1 := s.put(t, "INBOX", plainMsg("a"))
	u2 := s.put(t, "INBOX", plainMsg("b"))
	v := s.validity(t, "INBOX")

	if err := SetSeen(s.acct, "INBOX", v, []uint32{u1}, true); err != nil {
		t.Fatal(err)
	}
	st := s.state(t, "INBOX")
	if !hasFlag(st[u1], imap.FlagSeen) || hasFlag(st[u2], imap.FlagSeen) {
		t.Fatalf("seen flags wrong: %v", st)
	}
	if err := SetSeen(s.acct, "INBOX", v, []uint32{u1}, false); err != nil {
		t.Fatal(err)
	}
	if hasFlag(s.state(t, "INBOX")[u1], imap.FlagSeen) {
		t.Fatal("still seen after unread")
	}
	if err := SetFlagged(s.acct, "INBOX", v, []uint32{u2, u1}, true); err != nil {
		t.Fatal(err)
	}
	st = s.state(t, "INBOX")
	if !hasFlag(st[u1], imap.FlagFlagged) || !hasFlag(st[u2], imap.FlagFlagged) {
		t.Fatalf("flagged wrong: %v", st)
	}
	if err := SetFlagged(s.acct, "INBOX", v, []uint32{u2}, false); err != nil {
		t.Fatal(err)
	}
	st = s.state(t, "INBOX")
	if hasFlag(st[u2], imap.FlagFlagged) || !hasFlag(st[u1], imap.FlagFlagged) {
		t.Fatalf("unflag wrong: %v", st)
	}
	// Empty list: no connection at all.
	before := s.logins.Load()
	if err := SetSeen(s.acct, "INBOX", v, nil, true); err != nil || s.logins.Load() != before {
		t.Fatalf("empty: %v logins %d->%d", err, before, s.logins.Load())
	}
}

func TestListFolderCarriesValidityAndFlags(t *testing.T) {
	s := startActIMAP(t, capsFull, "Trash")
	s.put(t, "Trash", plainMsg("old"), imap.FlagFlagged, imap.FlagSeen)
	got, err := ListFolder(s.acct, "Trash", 10, 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].UIDValidity != s.validity(t, "Trash") || got[0].UIDValidity == 0 || !got[0].Flagged || got[0].Unread {
		t.Fatalf("%+v", got[0])
	}
	in, err := Inbox(s.acct, 10, 14)
	if err != nil || len(in) != 0 {
		t.Fatalf("%v %v", in, err)
	}
}

// moveSetup puts 4 messages in INBOX; message 3 is already flagged \Deleted.
func moveSetup(t *testing.T, caps imap.CapSet) (*actIMAP, uint32) {
	s := startActIMAP(t, caps, "Archive", "Trash")
	s.put(t, "INBOX", plainMsg("1"))
	s.put(t, "INBOX", plainMsg("2"))
	s.put(t, "INBOX", plainMsg("3"), imap.FlagDeleted)
	s.put(t, "INBOX", plainMsg("4"))
	return s, s.validity(t, "INBOX")
}

func TestMoveUsesMOVE(t *testing.T) {
	s, v := moveSetup(t, capsFull)
	if err := Move(s.acct, "INBOX", "Archive", v, []uint32{1, 2}); err != nil {
		t.Fatal(err)
	}
	if s.moves != 1 || s.plainExpung != 0 || len(s.uidExpunges) != 0 {
		t.Fatalf("moves=%d plain=%d uid=%v", s.moves, s.plainExpung, s.uidExpunges)
	}
	src := s.state(t, "INBOX")
	wantUIDs(t, src, 3, 4)
	if !hasFlag(src[3], imap.FlagDeleted) {
		t.Fatal("other \\Deleted message lost its flag")
	}
	wantUIDs(t, s.state(t, "Archive"), 1, 2)
}

func TestMoveCopyFallbackExpungesOnlyTargetUIDs(t *testing.T) {
	s, v := moveSetup(t, capsNoMove)
	if err := Move(s.acct, "INBOX", "Archive", v, []uint32{1, 2}); err != nil {
		t.Fatal(err)
	}
	if s.moves != 0 {
		t.Fatal("MOVE used on a server without it")
	}
	if s.plainExpung != 0 {
		t.Fatal("plain EXPUNGE sent")
	}
	if len(s.uidExpunges) != 1 || !slices.Equal(s.uidExpunges[0], []uint32{1, 2}) {
		t.Fatalf("uid expunges = %v", s.uidExpunges)
	}
	src := s.state(t, "INBOX")
	wantUIDs(t, src, 3, 4) // the unrelated \Deleted message 3 survived
	if !hasFlag(src[3], imap.FlagDeleted) || hasFlag(src[4], imap.FlagDeleted) {
		t.Fatalf("flags: %v", src)
	}
	dst := s.state(t, "Archive")
	if len(dst) != 2 {
		t.Fatalf("archive has %v", dst)
	}
	for _, fl := range dst {
		if hasFlag(fl, imap.FlagDeleted) {
			t.Fatal("copy carries \\Deleted")
		}
	}
}

func TestMoveRefusedWithoutMoveAndUIDPlus(t *testing.T) {
	s, v := moveSetup(t, capsNothing)
	err := Move(s.acct, "INBOX", "Archive", v, []uint32{1})
	if !errors.Is(err, ErrNoSafeExpunge) {
		t.Fatalf("got %v", err)
	}
	wantUIDs(t, s.state(t, "INBOX"), 1, 2, 3, 4)
	wantUIDs(t, s.state(t, "Archive"))
	if s.plainExpung != 0 {
		t.Fatal("plain EXPUNGE sent")
	}
}

func TestUIDValidityMismatchDoesNothing(t *testing.T) {
	s, v := moveSetup(t, capsFull)
	acts := map[string]func(v uint32) error{
		"seen":    func(v uint32) error { return SetSeen(s.acct, "INBOX", v, []uint32{1}, true) },
		"flag":    func(v uint32) error { return SetFlagged(s.acct, "INBOX", v, []uint32{1}, true) },
		"move":    func(v uint32) error { return Move(s.acct, "INBOX", "Archive", v, []uint32{1}) },
		"archive": func(v uint32) error { return Archive(s.acct, "INBOX", v, []uint32{1}) },
		"delete":  func(v uint32) error { return Delete(s.acct, "INBOX", v, []uint32{1}) },
	}
	for name, f := range acts {
		for _, bad := range []uint32{v + 1, 0} {
			if err := f(bad); !errors.Is(err, ErrUIDValidity) {
				t.Errorf("%s validity %d: got %v", name, bad, err)
			}
		}
	}
	st := s.state(t, "INBOX")
	wantUIDs(t, st, 1, 2, 3, 4)
	if hasFlag(st[1], imap.FlagSeen) || hasFlag(st[1], imap.FlagFlagged) {
		t.Fatalf("flags changed: %v", st[1])
	}
	wantUIDs(t, s.state(t, "Archive"))
	wantUIDs(t, s.state(t, "Trash"))
	if s.moves != 0 {
		t.Fatal("a move was sent")
	}
	// SaveAttachment honours it too.
	if _, err := SaveAttachment(s.acct, "INBOX", 1, v+1, 0, t.TempDir(), false); !errors.Is(err, ErrUIDValidity) {
		t.Errorf("SaveAttachment: %v", err)
	}
}

func TestPermanentDeleteOnlyInTrash(t *testing.T) {
	s := startActIMAP(t, capsFull, "Trash", "Work")
	s.put(t, "INBOX", plainMsg("i"))
	s.put(t, "Work", plainMsg("w"))
	vi, vw := s.validity(t, "INBOX"), s.validity(t, "Work")
	for _, c := range []struct {
		box string
		v   uint32
	}{{"INBOX", vi}, {"Work", vw}, {"trash", 1}, {"", 1}} {
		if err := PermanentDelete(s.acct, c.box, c.v, []uint32{1}); !errors.Is(err, ErrNotTrash) {
			t.Errorf("%q: got %v, want ErrNotTrash", c.box, err)
		}
	}
	wantUIDs(t, s.state(t, "INBOX"), 1)
	wantUIDs(t, s.state(t, "Work"), 1)
	if len(s.uidExpunges) != 0 || s.plainExpung != 0 {
		t.Fatal("expunge sent outside Trash")
	}

	// In Trash: only the named UIDs go; another \Deleted message survives.
	s.put(t, "Trash", plainMsg("t1"))
	s.put(t, "Trash", plainMsg("t2"), imap.FlagDeleted)
	s.put(t, "Trash", plainMsg("t3"))
	vt := s.validity(t, "Trash")
	if err := PermanentDelete(s.acct, "Trash", vt+1, []uint32{1}); !errors.Is(err, ErrUIDValidity) {
		t.Fatalf("validity: %v", err)
	}
	if err := PermanentDelete(s.acct, "Trash", vt, []uint32{1, 3, 3}); err != nil {
		t.Fatal(err)
	}
	st := s.state(t, "Trash")
	wantUIDs(t, st, 2)
	if !hasFlag(st[2], imap.FlagDeleted) {
		t.Fatal("unrelated \\Deleted message changed")
	}
	if s.plainExpung != 0 || len(s.uidExpunges) != 1 || !slices.Equal(s.uidExpunges[0], []uint32{1, 3}) {
		t.Fatalf("expunges: plain=%d uid=%v", s.plainExpung, s.uidExpunges)
	}
}

func TestPermanentDeleteRefusedWithoutUIDPlus(t *testing.T) {
	s := startActIMAP(t, capsNothing, "Trash")
	s.put(t, "Trash", plainMsg("t1"))
	if err := PermanentDelete(s.acct, "Trash", s.validity(t, "Trash"), []uint32{1}); !errors.Is(err, ErrNoSafeExpunge) {
		t.Fatalf("got %v", err)
	}
	wantUIDs(t, s.state(t, "Trash"), 1)
}

func TestBatchMoveDedupes(t *testing.T) {
	s := startActIMAP(t, capsNoMove, "Archive")
	for i := range 6 {
		s.put(t, "INBOX", plainMsg(fmt.Sprint(i)))
	}
	v := s.validity(t, "INBOX")
	if err := Move(s.acct, "INBOX", "Archive", v, []uint32{2, 4, 5, 4, 0, 2}); err != nil {
		t.Fatal(err)
	}
	wantUIDs(t, s.state(t, "INBOX"), 1, 3, 6)
	if len(s.state(t, "Archive")) != 3 {
		t.Fatal("archive count")
	}
	if err := Move(s.acct, "INBOX", "INBOX", v, []uint32{1}); !errors.Is(err, ErrSameFolder) {
		t.Fatalf("same folder: %v", err)
	}
}

func TestArchiveAndDelete(t *testing.T) {
	t.Run("archive folder", func(t *testing.T) {
		s := startActIMAP(t, capsFull, "Archive", "Trash")
		s.put(t, "INBOX", plainMsg("a"))
		if err := Archive(s.acct, "INBOX", s.validity(t, "INBOX"), []uint32{1}); err != nil {
			t.Fatal(err)
		}
		wantUIDs(t, s.state(t, "Archive"), 1)
		wantUIDs(t, s.state(t, "INBOX"))
	})
	t.Run("gmail style all mail", func(t *testing.T) {
		s := startActIMAP(t, capsFull, "[Gmail]/All Mail", "[Gmail]/Trash")
		s.put(t, "INBOX", plainMsg("a"))
		if err := Archive(s.acct, "INBOX", s.validity(t, "INBOX"), []uint32{1}); err != nil {
			t.Fatal(err)
		}
		wantUIDs(t, s.state(t, "[Gmail]/All Mail"), 1)
	})
	t.Run("no archive at all", func(t *testing.T) {
		s := startActIMAP(t, capsFull)
		s.put(t, "INBOX", plainMsg("a"))
		if err := Archive(s.acct, "INBOX", s.validity(t, "INBOX"), []uint32{1}); !errors.Is(err, ErrNoFolder) {
			t.Fatalf("got %v", err)
		}
		if err := Delete(s.acct, "INBOX", s.validity(t, "INBOX"), []uint32{1}); !errors.Is(err, ErrNoFolder) {
			t.Fatalf("delete without trash: %v", err)
		}
		wantUIDs(t, s.state(t, "INBOX"), 1)
	})
	t.Run("delete goes to trash, not permanent", func(t *testing.T) {
		s := startActIMAP(t, capsNoMove, "Trash")
		s.put(t, "INBOX", plainMsg("a"))
		if err := Delete(s.acct, "INBOX", s.validity(t, "INBOX"), []uint32{1}); err != nil {
			t.Fatal(err)
		}
		wantUIDs(t, s.state(t, "Trash"), 1)
		// Already in Trash: the caller must use PermanentDelete.
		if err := Delete(s.acct, "Trash", s.validity(t, "Trash"), []uint32{1}); !errors.Is(err, ErrInTrash) {
			t.Fatalf("got %v", err)
		}
		wantUIDs(t, s.state(t, "Trash"), 1)
	})
}

func TestOpenDoesNotSetSeen(t *testing.T) {
	s := startActIMAP(t, capsFull, "Work")
	s.put(t, "INBOX", plainMsg("hello"))
	s.put(t, "Work", plainMsg("in work"))
	m, err := Open(s.acct, 1)
	if err != nil || !strings.Contains(m.Text, "body of hello") {
		t.Fatalf("%v %v", m, err)
	}
	if m.UIDValidity == 0 || m.UIDValidity != s.validity(t, "INBOX") {
		t.Fatalf("validity %d", m.UIDValidity)
	}
	if hasFlag(s.state(t, "INBOX")[1], imap.FlagSeen) {
		t.Fatal("Open set \\Seen")
	}
	w, err := OpenIn(s.acct, "Work", 1)
	if err != nil || !strings.Contains(w.Text, "in work") || w.UIDValidity != s.validity(t, "Work") {
		t.Fatalf("%+v %v", w, err)
	}
	if hasFlag(s.state(t, "Work")[1], imap.FlagSeen) {
		t.Fatal("OpenIn set \\Seen")
	}
}

// Every spam folder is known as one, not only the first.
func TestJunkFolders(t *testing.T) {
	got := buildFolderInfos([]ListEntry{
		{Name: "INBOX"}, {Name: "Junk", Attrs: []string{`\Junk`}}, {Name: "Verdacht", Attrs: []string{`\junk`}},
		{Name: "Quarantaine", Attrs: []string{`\Spam`}}, {Name: "INBOX.Spam"}, {Name: "Junk E-mail"}, {Name: "Spam/2024"},
		{Name: "Projects"}, {Name: "Trash"},
	}, Account{Host: "junk.test", User: "u"})
	want := map[string]bool{"Junk": true, "Verdacht": true, "Quarantaine": true, "INBOX.Spam": true, "Junk E-mail": true, "Spam/2024": true}
	roles := 0
	for _, f := range got {
		if f.IsJunk() != want[f.Name] {
			t.Errorf("%s: junk %v", f.Name, f.IsJunk())
		}
		if f.Role == RoleJunk {
			roles++
		}
	}
	if roles != 1 {
		t.Errorf("%d folders have the junk role, want 1 as before", roles)
	}
}
