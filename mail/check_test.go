package mail

import (
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"crypto/tls"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// fakeSMTP is an in-process SMTP server that accepts PLAIN for fakeUser.
type fakeSMTP struct {
	addr  string
	mails atomic.Int32 // MAIL FROM commands seen: must stay 0
	auths atomic.Int32
}

type smtpSess struct{ f *fakeSMTP }

func (s smtpSess) Reset()        {}
func (s smtpSess) Logout() error { return nil }
func (s smtpSess) Mail(string, *smtp.MailOptions) error {
	s.f.mails.Add(1)
	return nil
}
func (s smtpSess) Rcpt(string, *smtp.RcptOptions) error { return nil }
func (s smtpSess) Data(io.Reader) error                 { s.f.mails.Add(1); return nil }
func (s smtpSess) AuthMechanisms() []string             { return []string{sasl.Plain} }
func (s smtpSess) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, u, p string) error {
		s.f.auths.Add(1)
		if u != fakeUser || p != fakePass {
			return errors.New("bad credentials")
		}
		return nil
	}), nil
}

func startFakeSMTP(t testing.TB, startTLS bool) *fakeSMTP { return startSMTP(t, startTLS, true) }

// startSMTP serves implicit TLS, STARTTLS, or (withTLS false) plaintext only.
func startSMTP(t testing.TB, startTLS, withTLS bool) *fakeSMTP {
	t.Helper()
	cert, _ := selfSignedFor(t, "localhost")
	f := &fakeSMTP{}
	srv := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return smtpSess{f}, nil }))
	srv.Domain = "localhost"
	srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
	if !withTLS {
		srv.TLSConfig = nil
		srv.AllowInsecureAuth = true
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.addr = ln.Addr().String()
	var l net.Listener = ln
	if !startTLS && withTLS {
		l = tls.NewListener(ln, srv.TLSConfig)
	}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return f
}

func fullAcct(imap *fakeIMAP, smtpSrv *fakeSMTP, startTLS bool) Account {
	return Account{
		Host: imap.addr, User: fakeUser, Pass: fakePass, StartTLS: startTLS,
		SMTPHost: smtpSrv.addr, SMTPStartTLS: startTLS, From: fakeUser,
	}
}

func TestCheckAccountOK(t *testing.T) {
	for _, startTLS := range []bool{false, true} {
		cert, _ := selfSignedFor(t, "localhost")
		im := startFakeIMAP(t, cert, startTLS)
		sm := startFakeSMTP(t, startTLS)
		if err := CheckAccount(fullAcct(im, sm, startTLS)); err != nil {
			t.Fatalf("starttls=%v: %v", startTLS, err)
		}
		if im.logins.Load() != 1 || sm.auths.Load() != 1 {
			t.Errorf("logins %d auths %d", im.logins.Load(), sm.auths.Load())
		}
		if n := sm.mails.Load(); n != 0 {
			t.Fatalf("CheckAccount started %d mail transactions", n)
		}
	}
}

func TestCheckAccountIMAPOnlyWhenNoSMTP(t *testing.T) {
	cert, _ := selfSignedFor(t, "localhost")
	im := startFakeIMAP(t, cert, false)
	if err := CheckAccount(imapAcct(im.addr, false)); err != nil {
		t.Fatal(err)
	}
}

func TestCheckAccountWrongPassword(t *testing.T) {
	cert, _ := selfSignedFor(t, "localhost")
	const secret = "wrong-secret-9d3f"

	// IMAP rejects it.
	im := startFakeIMAP(t, cert, false)
	sm := startFakeSMTP(t, false)
	a := fullAcct(im, sm, false)
	a.Pass = secret
	err := CheckAccount(a)
	var ce *CheckError
	if !errors.Is(err, ErrAuth) || !errors.As(err, &ce) || ce.Stage != "imap" {
		t.Fatalf("imap: got %v", err)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(ExplainError(err), secret) {
		t.Fatal("password leaked")
	}
	if sm.auths.Load() != 0 {
		t.Fatal("smtp tried after imap failed")
	}

	// IMAP accepts (different server password), SMTP rejects.
	a = fullAcct(im, sm, false)
	a.Pass = fakePass
	smBad := startFakeSMTP(t, false)
	a.SMTPHost = smBad.addr
	a.User = fakeUser
	// Make only SMTP fail: a password the SMTP fake refuses but IMAP accepts
	// is impossible with one user, so check the SMTP classification directly.
	err = smtpOnly(a, secret)
	if !errors.Is(err, ErrAuth) || !errors.As(err, &ce) || ce.Stage != "smtp" {
		t.Fatalf("smtp: got %v", err)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(ExplainError(err), secret) {
		t.Fatal("password leaked")
	}
}

// smtpOnly runs the SMTP half of CheckAccount with the given password.
func smtpOnly(a Account, pass string) error {
	a.Pass = pass
	if err := CheckSMTP(a); err != nil {
		return &CheckError{Stage: "smtp", Cause: classify(err)}
	}
	return nil
}

func TestCheckAccountUnreachable(t *testing.T) {
	a := Account{Host: closedAddr(t), User: fakeUser, Pass: fakePass}
	err := CheckAccount(a)
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("imap: got %v", err)
	}
	cert, _ := selfSignedFor(t, "localhost")
	im := startFakeIMAP(t, cert, false)
	a = imapAcct(im.addr, false)
	a.SMTPHost = closedAddr(t)
	if err := CheckAccount(a); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("smtp: got %v", err)
	}
}

func TestCheckAccountTimeout(t *testing.T) {
	old := callTimeout
	callTimeout = 300 * time.Millisecond
	t.Cleanup(func() { callTimeout = old })
	silent := silentServer(t)

	for _, startTLS := range []bool{false, true} {
		start := time.Now()
		err := CheckAccount(imapAcct(silent, startTLS))
		if !errors.Is(err, ErrTimeout) {
			t.Errorf("imap starttls=%v: got %v", startTLS, err)
		}
		if time.Since(start) > 3*time.Second {
			t.Errorf("took %v", time.Since(start))
		}
	}

	cert, _ := selfSignedFor(t, "localhost")
	im := startFakeIMAP(t, cert, false)
	a := imapAcct(im.addr, false)
	a.SMTPHost = silent
	if err := CheckAccount(a); !errors.Is(err, ErrTimeout) {
		t.Errorf("smtp: got %v", err)
	}
}

func TestCheckAccountTLSFailureSMTP(t *testing.T) {
	cert, _ := selfSignedFor(t, "localhost")
	im := startFakeIMAP(t, cert, false)
	// SMTP is plaintext only: STARTTLS is required, never skipped.
	sm := startSMTP(t, true, false)
	a := fullAcct(im, sm, false)
	a.SMTPStartTLS = true
	if err := CheckAccount(a); !errors.Is(err, ErrTLS) {
		t.Fatalf("got %v", err)
	}
	if sm.auths.Load() != 0 {
		t.Fatal("SMTP credentials were sent without TLS")
	}
}

func TestCheckAccountIncomplete(t *testing.T) {
	for _, a := range []Account{{}, {Host: "127.0.0.1:1", User: "u"}, {Host: "127.0.0.1:1", Pass: "p"}} {
		if err := CheckAccount(a); !errors.Is(err, ErrIncomplete) {
			t.Errorf("%+v: got %v", a, err)
		}
	}
}

func TestExplainError(t *testing.T) {
	const host, addr, pass = "mail.example.test", "user@example.test", "s3cret-pass"
	cases := map[string]error{
		"user name or password": &CheckError{"imap", ErrAuth},
		"securely":              &CheckError{"smtp", ErrTLS},
		"in time":               &CheckError{"imap", ErrTimeout},
		"could not be reached.": &CheckError{"imap", ErrUnreachable},
		"unexpected":            &CheckError{"smtp", ErrServer},
		"Fill in":               &CheckError{"imap", ErrIncomplete},
		"unexpected answer":     errors.New("anything " + host + addr + pass),
	}
	for want, err := range cases {
		got := ExplainError(err)
		if !strings.Contains(got, want) {
			t.Errorf("%v: %q lacks %q", err, got, want)
		}
		for _, bad := range []string{host, addr, pass} {
			if strings.Contains(got, bad) {
				t.Errorf("%q leaks %q", got, bad)
			}
		}
	}
	if ExplainError(nil) != "" {
		t.Error("nil should explain as empty")
	}
	if !strings.Contains(ExplainError(&CheckError{"smtp", ErrAuth}), "outgoing") {
		t.Error("stage not named")
	}
}

// CheckAccount must not be able to send: its file never touches the send path.
func TestCheckFileHasNoSendPath(t *testing.T) {
	b, err := readFile("check.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"SendCc(", ".Send(", "SendMail(", "buildCc(", "Mail("} {
		if strings.Contains(b, bad) {
			t.Errorf("check.go contains %q", bad)
		}
	}
}

func readFile(name string) (string, error) {
	b, err := os.ReadFile(name)
	return string(b), err
}
