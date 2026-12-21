package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/providers"
)

// countIMAP is memIMAP with the account's provider settings chosen by the
// test and a count of the TCP connections the server accepted.
func countIMAP(t *testing.T, s *Service, acct config.Account, boxes ...string) (*imapmemserver.User, *atomic.Int32) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: "127.0.0.1"},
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
	conns := &atomic.Int32{}
	go srv.Serve(tls.NewListener(&countListener{ln, conns}, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}))
	t.Cleanup(func() { srv.Close(); mail.InvalidateAllFolders() })
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	acct.Email, acct.IMAPHost, acct.IMAPPort = chkUser, "127.0.0.1", p
	if err := s.SaveAccount(acct, chkPass); err != nil {
		t.Fatal(err)
	}
	return u, conns
}

type countListener struct {
	net.Listener
	n *atomic.Int32
}

func (l *countListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.n.Add(1)
	}
	return c, err
}

func sentCount(t *testing.T, u *imapmemserver.User) int {
	t.Helper()
	d, err := u.Status("Sent", &imap.StatusOptions{NumMessages: true})
	if err != nil {
		t.Fatal(err)
	}
	return int(*d.NumMessages)
}

func rawWithID(id string) []byte {
	return []byte("From: " + chkUser + "\r\nTo: a@example.test\r\nSubject: s\r\nMessage-ID: " + id +
		"\r\nDate: Mon, 02 Jan 2006 15:04:05 +0000\r\n\r\nbody\r\n")
}

func fastSentWait(t *testing.T) {
	t.Helper()
	old := sentCopyWait
	sentCopyWait = time.Millisecond
	t.Cleanup(func() { sentCopyWait = old })
}

func TestSentCopyPolicy(t *testing.T) {
	for _, c := range []struct {
		acct config.Account
		want providers.Tri
	}{
		{config.Account{ProviderID: providers.Gmail}, providers.Yes},
		{config.Account{ProviderID: providers.ProtonBridge}, providers.Yes},
		{config.Account{ProviderID: providers.Fastmail, SMTPHost: "127.0.0.1"}, providers.Unknown},
		{config.Account{ProviderID: providers.ICloud}, providers.Unknown},
		{config.Account{SMTPHost: "127.0.0.1"}, providers.Yes},
		{config.Account{SMTPHost: "localhost"}, providers.Yes},
		{config.Account{SMTPHost: "::1"}, providers.Yes},
		{config.Account{SMTPHost: "smtp.example.test"}, providers.Unknown},
		{config.Account{SMTPHost: "127.0.0.1.evil.test"}, providers.Unknown},
		{config.Account{}, providers.Unknown},
		{config.Account{ProviderID: "not-a-preset", SMTPHost: "smtp.example.test"}, providers.Unknown},
	} {
		if got := sentCopyPolicy(c.acct); got != c.want {
			t.Errorf("%+v: %v, want %v", c.acct, got, c.want)
		}
	}
}

func TestEnsureSentCopyYesMakesNoIMAPConnection(t *testing.T) {
	fastSentWait(t)
	for name, acct := range map[string]config.Account{
		"gmail preset":    {ProviderID: providers.Gmail},
		"inferred proton": {SMTPHost: "127.0.0.1", SMTPPort: 1025},
	} {
		t.Run(name, func(t *testing.T) {
			s := setup(t)
			u, conns := countIMAP(t, s, acct, "Sent")
			before := conns.Load() // saving the account made none, but be exact
			s.EnsureSentCopy(chkUser, rawWithID("<a@example.test>"), "<a@example.test>")
			if n := conns.Load() - before; n != 0 {
				t.Fatalf("%d IMAP connections for a provider that saves the copy", n)
			}
			if sentCount(t, u) != 0 {
				t.Fatal("a copy was added")
			}
		})
	}
}

func TestEnsureSentCopyNoAppendsOnce(t *testing.T) {
	old := lookupPreset
	lookupPreset = func(id string) (providers.Preset, bool) {
		if id == "nocopy" {
			return providers.Preset{ID: id, SavesSentCopy: providers.No}, true
		}
		return old(id)
	}
	t.Cleanup(func() { lookupPreset = old })
	s := setup(t)
	u, _ := countIMAP(t, s, config.Account{ProviderID: "nocopy"}, "Sent")
	s.EnsureSentCopy(chkUser, rawWithID("<b@example.test>"), "<b@example.test>")
	if sentCount(t, u) != 1 {
		t.Fatalf("sent has %d messages, want 1", sentCount(t, u))
	}
	if !mailHas(t, s, "<b@example.test>") {
		t.Error("the copy is not the message")
	}
}

func mailHas(t *testing.T, s *Service, id string) bool {
	t.Helper()
	a, err := s.resolve(chkUser)
	if err != nil {
		t.Fatal(err)
	}
	return mail.HasMessageID(a, "Sent", id)
}

func TestEnsureSentCopyUnknownAppendsWhenAbsent(t *testing.T) {
	fastSentWait(t)
	s := setup(t)
	u, _ := countIMAP(t, s, config.Account{ProviderID: providers.Fastmail}, "Sent")
	raw := rawWithID("<c@example.test>")
	s.EnsureSentCopy(chkUser, raw, "<c@example.test>")
	if sentCount(t, u) != 1 || !mailHas(t, s, "<c@example.test>") {
		t.Fatalf("copy missing (%d)", sentCount(t, u))
	}
	// Called again (a retry, or the server saved it after all): no duplicate.
	s.EnsureSentCopy(chkUser, raw, "<c@example.test>")
	if sentCount(t, u) != 1 {
		t.Fatalf("duplicate: %d messages", sentCount(t, u))
	}
}

func TestEnsureSentCopyUnknownKeepsTheServersOwnCopy(t *testing.T) {
	fastSentWait(t)
	s := setup(t)
	u, _ := countIMAP(t, s, config.Account{ProviderID: providers.Yahoo}, "Sent")
	// The server saved its copy during the wait.
	if _, err := u.Append("Sent", lit{strings.NewReader(string(rawWithID("<d@example.test>")))}, &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	s.EnsureSentCopy(chkUser, rawWithID("<d@example.test>"), "<d@example.test>")
	if sentCount(t, u) != 1 {
		t.Fatalf("sent has %d messages, want the server's one only", sentCount(t, u))
	}
}

func TestEnsureSentCopyUnknownWaitsBeforeLooking(t *testing.T) {
	old := sentCopyWait
	sentCopyWait = 150 * time.Millisecond
	t.Cleanup(func() { sentCopyWait = old })
	s := setup(t)
	u, conns := countIMAP(t, s, config.Account{ProviderID: providers.ICloud}, "Sent")
	start := time.Now()
	done := make(chan struct{})
	go func() { s.EnsureSentCopy(chkUser, rawWithID("<e@example.test>"), "<e@example.test>"); close(done) }()
	time.Sleep(50 * time.Millisecond)
	if conns.Load() != 0 {
		t.Error("looked in Sent before the wait was over")
	}
	<-done
	if time.Since(start) < 150*time.Millisecond || sentCount(t, u) != 1 {
		t.Errorf("waited %v, sent=%d", time.Since(start), sentCount(t, u))
	}
}

func TestEnsureSentCopyUnknownWithoutMessageIDOrSentFolderAddsNothing(t *testing.T) {
	fastSentWait(t)
	s := setup(t)
	u, _ := countIMAP(t, s, config.Account{ProviderID: providers.Fastmail}, "Sent")
	s.EnsureSentCopy(chkUser, rawWithID("<f@example.test>"), "")
	if sentCount(t, u) != 0 {
		t.Fatal("added a copy that could not be checked for duplicates")
	}
	s2 := setup(t)
	u2, _ := countIMAP(t, s2, config.Account{ProviderID: providers.Fastmail}) // no Sent folder
	s2.EnsureSentCopy(chkUser, rawWithID("<g@example.test>"), "<g@example.test>")
	if d, _ := u2.Status("INBOX", &imap.StatusOptions{NumMessages: true}); *d.NumMessages != 0 {
		t.Fatal("copy went to the wrong folder")
	}
}
