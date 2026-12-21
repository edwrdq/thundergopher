package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

type lit struct {
	*strings.Reader
}

func (l lit) Size() int64 { return l.Reader.Size() }

// memIMAP serves loopback implicit-TLS IMAP over the in-memory backend and
// returns the user, so tests can add messages. Account is already saved.
func memIMAP(t *testing.T, s *Service, boxes ...string) *imapmemserver.User {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(5), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(chkUser, chkPass)
	for _, b := range append([]string{"INBOX"}, boxes...) {
		if err := u.Create(b, nil); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddUser(u)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:   imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		Logger: chkLog{},
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}))
	t.Cleanup(func() { srv.Close(); mail.InvalidateAllFolders() })
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	if err := s.SaveAccount(config.Account{Email: chkUser, IMAPHost: "127.0.0.1", IMAPPort: p}, chkPass); err != nil {
		t.Fatal(err)
	}
	return u
}

func addMsg(t *testing.T, u *imapmemserver.User, box, subject string) {
	t.Helper()
	raw := "From: S <s@example.test>\r\nTo: " + chkUser + "\r\nSubject: " + subject +
		"\r\nDate: Mon, 02 Jan 2006 15:04:05 +0000\r\n\r\nhello body\r\n"
	if _, err := u.Append(box, lit{strings.NewReader(raw)}, &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
}

func unreadOf(t *testing.T, s *Service, box string) uint32 {
	t.Helper()
	st, err := s.FolderStatus(chkUser, []string{box})
	if err != nil || st[0].Err != nil {
		t.Fatalf("status: %v %v", err, st)
	}
	return st[0].Unread
}

func TestOpenDefaultKeepsUnreadAndMarkReadOnOpenSetsSeen(t *testing.T) {
	s := setup(t)
	u := memIMAP(t, s)
	addMsg(t, u, "INBOX", "one")
	addMsg(t, u, "INBOX", "two")

	if st, _ := s.LoadSettings(); st.MarkReadOnOpen {
		t.Fatal("MarkReadOnOpen must default to false")
	}
	m, err := s.Open(chkUser, 1)
	if err != nil || m.UIDValidity == 0 {
		t.Fatalf("%v %v", m, err)
	}
	if n := unreadOf(t, s, "INBOX"); n != 2 {
		t.Fatalf("default open changed unread: %d, want 2", n)
	}

	if err := s.SaveSettings(Settings{MarkReadOnOpen: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(chkUser, 1); err != nil {
		t.Fatal(err)
	}
	if n := unreadOf(t, s, "INBOX"); n != 1 {
		t.Fatalf("MarkReadOnOpen: unread = %d, want 1", n)
	}
	// A failed open sets nothing and fails.
	if _, err := s.Open(chkUser, 99); err == nil {
		t.Fatal("want error for a missing message")
	}
}

func TestCoreActionsRoundTrip(t *testing.T) {
	s := setup(t)
	t.Cleanup(mail.InvalidateAllFolders)
	u := memIMAP(t, s, "Trash", "Archive")
	addMsg(t, u, "INBOX", "a")
	addMsg(t, u, "INBOX", "b")
	addMsg(t, u, "INBOX", "c")

	list, err := s.FolderMessages(chkUser, "INBOX")
	if err != nil || len(list) != 3 || list[0].UIDValidity == 0 {
		t.Fatalf("%v %v", list, err)
	}
	v := list[0].UIDValidity
	folders, err := s.ListFolders(chkUser)
	if err != nil || len(folders) != 3 || folders[0].Role != mail.RoleInbox {
		t.Fatalf("%v %v", folders, err)
	}

	if err := s.SetSeen(chkUser, "INBOX", v, []uint32{1}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFlagged(chkUser, "INBOX", v, []uint32{2}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSeen(chkUser, "INBOX", v+1, []uint32{1}, false); !errors.Is(err, mail.ErrUIDValidity) {
		t.Fatalf("got %v", err)
	}
	if err := s.Archive(chkUser, "INBOX", v, []uint32{1}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(chkUser, "INBOX", v, []uint32{2}); err != nil {
		t.Fatal(err)
	}
	if err := s.PermanentDelete(chkUser, "INBOX", v, []uint32{3}); !errors.Is(err, mail.ErrNotTrash) {
		t.Fatalf("got %v", err)
	}
	counts, _ := s.FolderStatus(chkUser, []string{"INBOX", "Archive", "Trash"})
	if counts[0].Total != 1 || counts[1].Total != 1 || counts[2].Total != 1 {
		t.Fatalf("%+v", counts)
	}
	tr, _ := s.FolderMessages(chkUser, "Trash")
	if err := s.PermanentDelete(chkUser, "Trash", tr[0].UIDValidity, []uint32{tr[0].UID}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(chkUser, "Trash", tr[0].UIDValidity, []uint32{1}); !errors.Is(err, mail.ErrInTrash) {
		t.Fatalf("got %v", err)
	}
	if c, _ := s.FolderStatus(chkUser, []string{"Trash"}); c[0].Total != 0 {
		t.Fatalf("trash not empty: %+v", c)
	}
}

func TestDefaultDownloadDir(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		name string
		env  map[string]string
		home string
		want string
	}{
		{"xdg", map[string]string{"XDG_DOWNLOAD_DIR": "/data/dl"}, "/home/u", "/data/dl"},
		{"xdg with $HOME", map[string]string{"XDG_DOWNLOAD_DIR": "$HOME/Got"}, "/home/u", "/home/u/Got"},
		{"xdg relative ignored", map[string]string{"XDG_DOWNLOAD_DIR": "dl"}, "/home/u", "/home/u/Downloads"},
		{"xdg cleaned", map[string]string{"XDG_DOWNLOAD_DIR": "/a/../b/"}, "/home/u", "/b"},
		{"default", nil, "/home/u", "/home/u/Downloads"},
		{"no home", nil, "", ""},
		{"relative home", nil, "u", ""},
	}
	for _, tc := range tests {
		if got := DefaultDownloadDir(env(tc.env), tc.home); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDownloadDirSetting(t *testing.T) {
	s := setup(t)
	dir := t.TempDir()
	if err := s.SaveSettings(Settings{DownloadDir: dir}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.DownloadDir(); err != nil || got != dir {
		t.Fatalf("%q %v", got, err)
	}
	s.SaveSettings(Settings{DownloadDir: "relative"})
	if _, err := s.DownloadDir(); err == nil {
		t.Fatal("relative setting accepted")
	}
	t.Setenv("XDG_DOWNLOAD_DIR", filepath.Join(dir, "xdg"))
	s.SaveSettings(Settings{})
	if got, _ := s.DownloadDir(); got != filepath.Join(dir, "xdg") {
		t.Fatalf("env default: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "xdg")); err == nil {
		t.Fatal("DownloadDir created the folder")
	}
}

func TestSaveAttachmentCreatesDefaultDir(t *testing.T) {
	s := setup(t)
	u := memIMAP(t, s)
	raw := "From: S <s@example.test>\r\nTo: " + chkUser + "\r\nSubject: x\r\nDate: Mon, 02 Jan 2006 15:04:05 +0000\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=B\r\n\r\n--B\r\nContent-Type: text/plain\r\n\r\nhi\r\n" +
		"--B\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"../a.bin\"\r\nContent-Transfer-Encoding: base64\r\n\r\naGVsbG8=\r\n--B--\r\n"
	if _, err := u.Append("INBOX", lit{strings.NewReader(raw)}, &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	dl := filepath.Join(t.TempDir(), "new", "dl")
	if err := s.SaveSettings(Settings{DownloadDir: dl}); err != nil {
		t.Fatal(err)
	}
	m, err := s.Open(chkUser, 1)
	if err != nil || len(m.Attachments) != 1 {
		t.Fatalf("%v %v", m, err)
	}
	p, err := s.SaveAttachment(chkUser, "INBOX", m.UIDValidity, 1, 0, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "hello" || filepath.Dir(p) != dl || filepath.Base(p) != "a.bin" {
		t.Fatalf("%q %q", p, b)
	}
	if _, err := s.SaveAttachment(chkUser, "INBOX", m.UIDValidity, 1, 0, "", false); !errors.Is(err, mail.ErrExists) {
		t.Fatalf("got %v", err)
	}
}
