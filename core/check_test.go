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

const (
	chkUser = "me@example.test"
	chkPass = "right-password-4711"
)

type chkLog struct{}

func (chkLog) Printf(string, ...any) {}

// loopbackIMAP serves implicit-TLS IMAP on 127.0.0.1 with a throwaway
// self-signed certificate and the given mailboxes. It returns host and port.
func loopbackIMAP(t *testing.T, boxes ...string) (string, int) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: "127.0.0.1"},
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
	t.Cleanup(func() { srv.Close() })
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	return "127.0.0.1", p
}

func TestCheckConnectionUsesSuppliedPasswordNotKeyring(t *testing.T) {
	s := setup(t)
	host, port := loopbackIMAP(t)
	a := config.Account{Email: " Me@Example.test ", IMAPHost: host, IMAPPort: port}

	if err := s.CheckConnection(a, chkPass); err != nil {
		t.Fatal(err)
	}
	// Nothing was stored.
	if has, _ := config.HasPassword(chkUser); has {
		t.Fatal("CheckConnection wrote the keyring")
	}
	cfgPath, _ := config.Path()
	if _, err := os.Stat(cfgPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("CheckConnection wrote the config: %v", err)
	}

	// A different password in the keyring is not consulted.
	if err := config.SetPassword(chkUser, "stale-keyring-password"); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckConnection(a, chkPass); err != nil {
		t.Fatalf("keyring password used instead of supplied one: %v", err)
	}
	const wrong = "wrong-password-0042"
	err := s.CheckConnection(a, wrong)
	if !errors.Is(err, mail.ErrAuth) {
		t.Fatalf("got %v, want ErrAuth", err)
	}
	if strings.Contains(err.Error(), wrong) || strings.Contains(mail.ExplainError(err), wrong) {
		t.Fatal("password in error")
	}
}

func TestCheckConnectionValidatesSettings(t *testing.T) {
	s := setup(t)
	for _, a := range []config.Account{
		{Email: chkUser},
		{Email: chkUser, IMAPHost: "127.0.0.1", IMAPPort: 0},
		{Email: chkUser, IMAPHost: "127.0.0.1", IMAPPort: 993, SMTPHost: "x", SMTPPort: 70000},
	} {
		if err := s.CheckConnection(a, "p"); !errors.Is(err, mail.ErrIncomplete) {
			t.Errorf("%+v: got %v", a, err)
		}
	}
}

func TestFoldersCachedAndInvalidated(t *testing.T) {
	s := setup(t)
	t.Cleanup(mail.InvalidateAllFolders)
	host, port := loopbackIMAP(t, "Drafts", "Sent Items", "Deleted Items")
	acct := config.Account{Email: chkUser, IMAPHost: host, IMAPPort: port}
	if err := s.SaveAccount(acct, chkPass); err != nil {
		t.Fatal(err)
	}
	f, err := s.Folders(chkUser)
	if err != nil {
		t.Fatal(err)
	}
	want := mail.Folders{Drafts: "Drafts", Sent: "Sent Items", Trash: "Deleted Items"}
	if f != want {
		t.Fatalf("got %+v want %+v", f, want)
	}
	if _, err := s.Folders("nobody@example.test"); !errors.Is(err, config.ErrAccountNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
}

// An old Bridge-only config (no "provider" key) resolves to the same mail
// account as before and is written back unchanged.
func TestOldBridgeConfigResolvesAndRoundTrips(t *testing.T) {
	s := setup(t)
	old := `{
  "accounts": [
    {
      "name": "Proton",
      "email": "me@proton.test",
      "imap_host": "127.0.0.1",
      "imap_port": 1143,
      "imap_starttls": true,
      "smtp_host": "127.0.0.1",
      "smtp_port": 1025,
      "smtp_starttls": true
    }
  ],
  "theme": "system24"
}`
	path, _ := config.Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.SetPassword("me@proton.test", "bridge-pass"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ca, err := cfg.Find("me@proton.test")
	if err != nil || ca.ProviderID != "" {
		t.Fatalf("%v %+v", err, ca)
	}
	got, err := toMailAccount(ca)
	if err != nil {
		t.Fatal(err)
	}
	want := mail.Account{
		Host: "127.0.0.1:1143", User: "me@proton.test", Pass: "bridge-pass", StartTLS: true,
		SMTPHost: "127.0.0.1:1025", SMTPStartTLS: true, From: "me@proton.test",
	}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if _, err := s.resolve("me@proton.test"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.TrimSpace(string(b)) != old {
		t.Fatalf("config changed on save:\n%s", b)
	}
}
