package mail

import (
	"crypto/tls"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// draftSession can hide APPENDUID, like a server without UIDPLUS data in its
// APPEND answer.
type draftSession struct {
	actSession
	noUID bool
}

func (x draftSession) Append(mb string, r imap.LiteralReader, o *imap.AppendOptions) (*imap.AppendData, error) {
	d, err := x.actSession.Append(mb, r, o)
	if x.noUID {
		return nil, err
	}
	return d, err
}

func startDraftIMAP(t testing.TB, caps imap.CapSet, noUID bool, boxes ...string) *actIMAP {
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
			return draftSession{actSession{mem.NewSession().(imapserver.SessionIMAP4rev2), s}, noUID}, nil, nil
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

func sampleDraft() DraftMessage {
	return DraftMessage{
		From:       "ada@example.org",
		To:         []string{"Grace Hopper <grace@example.net>", "alan@example.net"},
		Cc:         []string{"cc@example.net"},
		Bcc:        []string{"secret@example.net"},
		Subject:    "Re: lunch? — café",
		Body:       "Friday at noon?\r\n\r\n> quoted line\nÅda",
		InReplyTo:  "<orig@example.net>",
		References: []string{"<a@example.net>", "<orig@example.net>"},
	}
}

func TestBuildDraftShape(t *testing.T) {
	raw, id, err := BuildDraft(sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{
		"\r\nBcc: secret@example.net\r\n", "\r\nTo: ", "\r\nCc: cc@example.net\r\n",
		"\r\nMessage-ID: " + id + "\r\n", "\r\nIn-Reply-To: <orig@example.net>\r\n",
		"\r\nReferences: <a@example.net> <orig@example.net>\r\n", "\r\nMIME-Version: 1.0\r\n",
		"charset=UTF-8", "\r\nDate: ",
	} {
		if !strings.Contains("\r\n"+s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if !strings.HasSuffix(strings.SplitN(id, "@", 2)[1], "example.org>") || !strings.HasPrefix(id, "<") {
		t.Errorf("message id %q", id)
	}
	if strings.Contains(s, "café") || strings.Contains(strings.SplitN(s, "\r\n\r\n", 2)[0], "—") {
		t.Errorf("non-ASCII subject must be encoded:\n%s", s)
	}
	for _, l := range strings.Split(strings.SplitN(s, "\r\n\r\n", 2)[0], "\r\n") {
		if len(l) > 78+10 {
			t.Errorf("header line too long (%d): %q", len(l), l)
		}
	}
	// No Bcc header when there are no Bcc recipients.
	d := sampleDraft()
	d.Bcc = nil
	raw, _, _ = BuildDraft(d)
	if strings.Contains(string(raw), "Bcc:") {
		t.Error("Bcc header without Bcc recipients")
	}
}

func TestBuildDraftLongAddressListFolds(t *testing.T) {
	d := sampleDraft()
	d.To = nil
	for i := 0; i < 12; i++ {
		d.To = append(d.To, "someone"+strings.Repeat("x", i)+"@example.net")
	}
	raw, _, err := BuildDraft(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.SplitN(string(raw), "\r\n\r\n", 2)[0], "\r\n") {
		if len(l) > 78 {
			t.Errorf("unfolded line %d: %q", len(l), l)
		}
	}
	back, err := parseDraft(raw)
	if err != nil || len(back.To) != 12 {
		t.Fatalf("parse back: %v %v", back.To, err)
	}
}

func TestDraftHeaderInjectionTable(t *testing.T) {
	bad := []string{
		"x\r\nBcc: evil@example.net", "x\nBcc: evil@example.net", "x\rBcc: e", "a\x00b",
		"a\u2028b", "a\u2029b", "a\u0085b", "a\x0bb", "a\x7fb",
		// Encoded-words that decode to a line break or NUL.
		"=?utf-8?q?a=0D=0ABcc:_evil@example.net?=",
		"=?UTF-8?B?YQ0KQmNjOiBldmlsQGV4YW1wbGUubmV0?=",
		"=?utf-8?q?a=00b?=",
		"=?iso-8859-1?q?a=0Ab?=",
		"=?utf-8?q?a=E2=80=A8b?=", // U+2028
		"=?utf-8?q?a=C2=85b?=",    // U+0085
	}
	set := map[string]func(d *DraftMessage, v string){
		"from":        func(d *DraftMessage, v string) { d.From = v },
		"to":          func(d *DraftMessage, v string) { d.To = []string{v} },
		"cc":          func(d *DraftMessage, v string) { d.Cc = []string{v} },
		"bcc":         func(d *DraftMessage, v string) { d.Bcc = []string{v} },
		"subject":     func(d *DraftMessage, v string) { d.Subject = v },
		"in-reply-to": func(d *DraftMessage, v string) { d.InReplyTo = v },
		"references":  func(d *DraftMessage, v string) { d.References = []string{v} },
	}
	for field, put := range set {
		for _, v := range bad {
			vals := []string{v}
			if field != "subject" && field != "in-reply-to" && field != "references" {
				// In an address: bare, as the local part's neighbour, and as a display name.
				vals = append(vals, v+"@example.net", `"`+v+`" <a@example.net>`, "N <"+v+"@example.net>")
			}
			for _, val := range vals {
				d := sampleDraft()
				put(&d, val)
				raw, _, err := BuildDraft(d)
				if err == nil {
					t.Errorf("%s %q accepted:\n%s", field, val, raw)
					continue
				}
				if raw != nil {
					t.Errorf("%s %q: bytes returned with an error", field, val)
				}
				if !errors.Is(err, ErrDraftHeader) && !errors.Is(err, ErrDraftInvalid) {
					t.Errorf("%s %q: unexpected error %v", field, val, err)
				}
			}
		}
	}
	// A literal "=?" in a subject is accepted, but is encoded, never passed on.
	d := sampleDraft()
	d.Subject = "=?utf-8?q?hello?="
	raw, _, err := BuildDraft(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.SplitN(string(raw), "\r\n\r\n", 2)[0], "Subject: =?utf-8?q?hello") {
		t.Error("literal encoded-word passed through unencoded")
	}
	back, _ := parseDraft(raw)
	if back.Subject != d.Subject {
		t.Errorf("subject round trip %q", back.Subject)
	}
	// Body with NUL; no From.
	d = sampleDraft()
	d.Body = "a\x00b"
	if _, _, err := BuildDraft(d); err == nil {
		t.Error("NUL in body accepted")
	}
	d = sampleDraft()
	d.From = ""
	if _, _, err := BuildDraft(d); err == nil {
		t.Error("no From accepted")
	}
}

func TestAppendDraftFlagsAndUID(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts", "Sent")
	uid, val, err := AppendDraft(s.acct, "", sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	if val != s.validity(t, "Drafts") || uid == 0 {
		t.Fatalf("uid %d validity %d", uid, val)
	}
	st := s.state(t, "Drafts")
	wantUIDs(t, st, uid)
	if !hasFlag(st[uid], imap.FlagDraft) || !hasFlag(st[uid], imap.FlagSeen) || hasFlag(st[uid], imap.FlagDeleted) {
		t.Errorf("flags %v", st[uid])
	}
	wantUIDs(t, s.state(t, "INBOX"))
	wantUIDs(t, s.state(t, "Sent"))
	// Naming the right folder is fine, another folder is refused untouched.
	if _, _, err := AppendDraft(s.acct, "Drafts", sampleDraft()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := AppendDraft(s.acct, "INBOX", sampleDraft()); !errors.Is(err, ErrNotDrafts) {
		t.Fatalf("INBOX: %v", err)
	}
	wantUIDs(t, s.state(t, "INBOX"))
}

func TestAppendDraftWithoutAppendUIDSearchesMessageID(t *testing.T) {
	s := startDraftIMAP(t, capsFull, true, "Drafts")
	s.put(t, "Drafts", plainMsg("older"), imap.FlagDraft)
	uid, val, err := AppendDraft(s.acct, "", sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	if uid != 2 || val != s.validity(t, "Drafts") {
		t.Fatalf("uid %d validity %d", uid, val)
	}
	// And it is really that message.
	back, err := ReadDraft(s.acct, "Drafts", uid, val)
	if err != nil || back.Subject != sampleDraft().Subject {
		t.Fatalf("%+v %v", back, err)
	}
}

func TestAppendDraftNoDraftsFolder(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Archive")
	if _, _, err := AppendDraft(s.acct, "", sampleDraft()); !errors.Is(err, ErrNoFolder) {
		t.Fatalf("got %v", err)
	}
	if _, _, err := ReplaceDraft(s.acct, "", 1, 1, sampleDraft()); !errors.Is(err, ErrNoFolder) {
		t.Fatalf("replace: %v", err)
	}
}

func TestReplaceDraftRemovesOnlyTheOldUID(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	s.put(t, "Drafts", plainMsg("other draft"), imap.FlagDraft)
	old, val, err := AppendDraft(s.acct, "", sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	// Another message already flagged \Deleted (not expunged yet) must survive.
	pend := s.put(t, "Drafts", plainMsg("pending delete"), imap.FlagDeleted)
	s.put(t, "Drafts", plainMsg("later"), imap.FlagDraft)

	d2 := sampleDraft()
	d2.Subject, d2.Body = "second version", "new text"
	nu, nval, err := ReplaceDraft(s.acct, "Drafts", old, val, d2)
	if err != nil {
		t.Fatal(err)
	}
	if nval != val || nu == old || nu == 0 {
		t.Fatalf("new ref %d/%d old %d/%d", nu, nval, old, val)
	}
	st := s.state(t, "Drafts")
	if _, ok := st[old]; ok {
		t.Error("old draft still there")
	}
	if !hasFlag(st[pend], imap.FlagDeleted) {
		t.Error("the other \\Deleted message was expunged")
	}
	if !hasFlag(st[nu], imap.FlagDraft) || hasFlag(st[nu], imap.FlagDeleted) {
		t.Errorf("new flags %v", st[nu])
	}
	wantUIDs(t, st, 1, pend, pend+1, nu)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.plainExpung != 0 || len(s.uidExpunges) != 1 || !slices.Equal(s.uidExpunges[0], []uint32{old}) {
		t.Errorf("expunges: plain %d, uid %v", s.plainExpung, s.uidExpunges)
	}
}

func TestReplaceDraftChain(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	var uid, val uint32
	for i := 0; i < 4; i++ {
		d := sampleDraft()
		d.Body = strings.Repeat("v", i+1)
		var err error
		uid, val, err = ReplaceDraft(s.acct, "", uid, val, d)
		if err != nil {
			t.Fatal(err)
		}
	}
	wantUIDs(t, s.state(t, "Drafts"), uid)
}

func TestReplaceDraftUIDValidityChangedOnlyAppends(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	old, val, err := AppendDraft(s.acct, "", sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	nu, nval, err := ReplaceDraft(s.acct, "", old, val+7, sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	wantUIDs(t, s.state(t, "Drafts"), old, nu)
	if nval != val {
		t.Errorf("validity %d", nval)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.plainExpung != 0 || len(s.uidExpunges) != 0 {
		t.Errorf("something was expunged: %d %v", s.plainExpung, s.uidExpunges)
	}
}

func TestReplaceDraftWithoutUIDPlusKeepsTheOldCopy(t *testing.T) {
	s := startDraftIMAP(t, capsNothing, false, "Drafts")
	old, val, err := AppendDraft(s.acct, "", sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	pend := s.put(t, "Drafts", plainMsg("pending"), imap.FlagDeleted)
	nu, nval, err := ReplaceDraft(s.acct, "", old, val, sampleDraft())
	if !errors.Is(err, ErrOldDraftKept) || !errors.Is(err, ErrNoSafeExpunge) {
		t.Fatalf("err = %v", err)
	}
	if nu == 0 || nval != val {
		t.Fatalf("the new ref must still be returned: %d %d", nu, nval)
	}
	wantUIDs(t, s.state(t, "Drafts"), old, pend, nu)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.plainExpung != 0 || len(s.uidExpunges) != 0 {
		t.Errorf("expunge happened: %d %v", s.plainExpung, s.uidExpunges)
	}
}

func TestReplaceDraftLeavesANonDraftAlone(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	notDraft := s.put(t, "Drafts", plainMsg("not a draft"))
	nu, _, err := ReplaceDraft(s.acct, "", notDraft, s.validity(t, "Drafts"), sampleDraft())
	if !errors.Is(err, ErrOldDraftKept) {
		t.Fatalf("err = %v", err)
	}
	wantUIDs(t, s.state(t, "Drafts"), notDraft, nu)
}

func TestReplaceDraftOldAlreadyGone(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	old, val, _ := AppendDraft(s.acct, "", sampleDraft())
	if err := PermanentDeleteForTest(s, old); err != nil {
		t.Fatal(err)
	}
	nu, _, err := ReplaceDraft(s.acct, "", old, val, sampleDraft())
	if err != nil {
		t.Fatal(err)
	}
	wantUIDs(t, s.state(t, "Drafts"), nu)
}

// PermanentDeleteForTest removes uid from Drafts directly in the server.
func PermanentDeleteForTest(s *actIMAP, uid uint32) error {
	c, err := dial(s.acct)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Login(s.acct.User, s.acct.Pass).Wait(); err != nil {
		return err
	}
	if _, err := c.Select("Drafts", nil).Wait(); err != nil {
		return err
	}
	set := imap.UIDSetNum(imap.UID(uid))
	if err := c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Close(); err != nil {
		return err
	}
	return c.UIDExpunge(set).Close()
}

func TestDraftRoundTrip(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	in := sampleDraft()
	uid, val, err := AppendDraft(s.acct, "", in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ReadDraft(s.acct, "Drafts", uid, val)
	if err != nil {
		t.Fatal(err)
	}
	if out.Lossy {
		t.Error("a plain draft is not lossy")
	}
	if out.Subject != in.Subject || out.InReplyTo != in.InReplyTo || !slices.Equal(out.References, in.References) {
		t.Errorf("headers: %+v", out)
	}
	if out.Body != "Friday at noon?\n\n> quoted line\nÅda" {
		t.Errorf("body %q", out.Body)
	}
	if !slices.Equal(out.To, []string{"Grace Hopper <grace@example.net>", "alan@example.net"}) &&
		!slices.Equal(out.To, []string{`"Grace Hopper" <grace@example.net>`, "alan@example.net"}) {
		t.Errorf("to %q", out.To)
	}
	if len(out.Cc) != 1 || !strings.Contains(out.Cc[0], "cc@example.net") || len(out.Bcc) != 1 || !strings.Contains(out.Bcc[0], "secret@example.net") {
		t.Errorf("cc %q bcc %q", out.Cc, out.Bcc)
	}
	if !strings.Contains(out.From, "ada@example.org") {
		t.Errorf("from %q", out.From)
	}
	// Reading does not change flags.
	if st := s.state(t, "Drafts"); !hasFlag(st[uid], imap.FlagDraft) {
		t.Errorf("flags %v", st[uid])
	}
	// A stale UIDVALIDITY (or none) is refused.
	for _, v := range []uint32{0, val + 1} {
		if _, err := ReadDraft(s.acct, "Drafts", uid, v); !errors.Is(err, ErrUIDValidity) {
			t.Errorf("validity %d: %v", v, err)
		}
	}
	if _, err := ReadDraft(s.acct, "Drafts", uid+50, val); err == nil {
		t.Error("missing uid read")
	}
}

func TestReadDraftOfAnotherClientsMultipart(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	raw := "From: Ada <ada@example.org>\r\nTo: a@example.net\r\nSubject: =?utf-8?q?caf=C3=A9?=\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=XX\r\n\r\n" +
		"--XX\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nplain text\r\n" +
		"--XX\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>html</p>\r\n--XX--\r\n"
	uid := s.put(t, "Drafts", raw, imap.FlagDraft)
	out, err := ReadDraft(s.acct, "Drafts", uid, s.validity(t, "Drafts"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Subject != "café" || strings.TrimSpace(out.Body) != "plain text" || !out.Lossy {
		t.Errorf("%+v", out)
	}
}

func TestDeleteDraftOnlyThatUID(t *testing.T) {
	s := startDraftIMAP(t, capsFull, false, "Drafts")
	a, val, _ := AppendDraft(s.acct, "", sampleDraft())
	b, _, _ := AppendDraft(s.acct, "", sampleDraft())
	pend := s.put(t, "Drafts", plainMsg("pending"), imap.FlagDeleted)
	if err := DeleteDraft(s.acct, "Drafts", a, val+1); err != nil {
		t.Fatal(err) // another generation: nothing happens
	}
	wantUIDs(t, s.state(t, "Drafts"), a, b, pend)
	if err := DeleteDraft(s.acct, "", a, val); err != nil {
		t.Fatal(err)
	}
	wantUIDs(t, s.state(t, "Drafts"), b, pend)
	if err := DeleteDraft(s.acct, "INBOX", b, val); !errors.Is(err, ErrNotDrafts) {
		t.Fatalf("%v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.plainExpung != 0 || len(s.uidExpunges) != 1 {
		t.Errorf("expunges %d %v", s.plainExpung, s.uidExpunges)
	}
}
