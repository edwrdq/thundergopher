package mail

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// SMTP TLS policy. Servers here run on 127.0.0.1, but the account names a
// non-loopback host (mail.example.test) that dialTCP maps to them, so the
// non-loopback rules are what is exercised.

const smtpName = "mail.example.test"

type tlsSMTP struct {
	addr  string
	auths atomic.Int32 // AUTH attempts: must stay 0 when TLS was refused
	mails atomic.Int32
}

type tlsSess struct{ f *tlsSMTP }

func (s tlsSess) Reset()                               {}
func (s tlsSess) Logout() error                        { return nil }
func (s tlsSess) Mail(string, *smtp.MailOptions) error { s.f.mails.Add(1); return nil }
func (s tlsSess) Rcpt(string, *smtp.RcptOptions) error { return nil }
func (s tlsSess) Data(r io.Reader) error               { _, err := io.Copy(io.Discard, r); return err }
func (s tlsSess) AuthMechanisms() []string             { return []string{sasl.Plain} }
func (s tlsSess) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, u, p string) error {
		s.f.auths.Add(1)
		if u != fakeUser || p != fakePass {
			return errors.New("bad credentials")
		}
		return nil
	}), nil
}

// startTLSSMTP serves on loopback. implicit: TLS from the first byte. Else
// with cert set it offers STARTTLS; with cert nil it is plaintext only and
// does not offer STARTTLS (and would take AUTH in clear if the client asked).
func startTLSSMTP(t *testing.T, implicit bool, cert *tls.Certificate) *tlsSMTP {
	t.Helper()
	f := &tlsSMTP{}
	srv := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return tlsSess{f}, nil }))
	srv.Domain = "localhost"
	if cert != nil {
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{*cert}}
	} else {
		srv.AllowInsecureAuth = true
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.addr = ln.Addr().String()
	var l net.Listener = ln
	if implicit {
		l = tls.NewListener(ln, srv.TLSConfig)
	}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return f
}

func smtpAcct(startTLS bool) Account {
	return Account{SMTPHost: smtpName + ":587", SMTPStartTLS: startTLS, User: fakeUser, Pass: fakePass, From: fakeUser}
}

func TestSMTPSelfSignedNonLoopbackFails(t *testing.T) {
	for _, startTLS := range []bool{false, true} {
		cert, _ := selfSignedFor(t, smtpName) // valid name, but NOT trusted
		f := startTLSSMTP(t, !startTLS, &cert)
		mapHost(t, smtpName+":587", f.addr)
		if err := CheckSMTP(smtpAcct(startTLS)); err == nil {
			t.Fatalf("startTLS=%v: self-signed certificate accepted for a non-loopback host", startTLS)
		}
		if f.auths.Load() != 0 {
			t.Fatalf("startTLS=%v: credentials were sent before the certificate was verified", startTLS)
		}
	}
}

func TestSMTPTrustedCertNonLoopbackWorks(t *testing.T) {
	for _, startTLS := range []bool{false, true} {
		cert, pool := selfSignedFor(t, smtpName)
		trust(t, pool)
		f := startTLSSMTP(t, !startTLS, &cert)
		mapHost(t, smtpName+":587", f.addr)
		if err := CheckSMTP(smtpAcct(startTLS)); err != nil {
			t.Fatalf("startTLS=%v: %v", startTLS, err)
		}
		if f.auths.Load() != 1 {
			t.Fatalf("startTLS=%v: want one AUTH after TLS, got %d", startTLS, f.auths.Load())
		}
	}
}

func TestSMTPWrongServerNameFails(t *testing.T) {
	cert, pool := selfSignedFor(t, "other.example.test") // trusted, but for another name
	trust(t, pool)
	f := startTLSSMTP(t, false, &cert)
	mapHost(t, smtpName+":587", f.addr)
	if err := CheckSMTP(smtpAcct(true)); err == nil {
		t.Fatal("certificate for another name accepted: ServerName is not being checked")
	}
	if f.auths.Load() != 0 {
		t.Fatal("credentials sent despite a name mismatch")
	}
}

// A server that does not offer STARTTLS must make the client fail: it must
// never carry on in plaintext, and must never send credentials.
func TestSMTPStartTLSRequiredNeverFallsBack(t *testing.T) {
	f := startTLSSMTP(t, false, nil)
	mapHost(t, smtpName+":587", f.addr)
	err := CheckSMTP(smtpAcct(true))
	if err == nil {
		t.Fatal("connected without STARTTLS")
	}
	if f.auths.Load() != 0 || f.mails.Load() != 0 {
		t.Fatalf("credentials or mail sent in plaintext (auth=%d mail=%d)", f.auths.Load(), f.mails.Load())
	}
	// And the real send path (not only the check) refuses as well.
	a := smtpAcct(true)
	if _, err := SendMsg(a, Outgoing{To: []string{"a@example.test"}, Subject: "s", Body: "b"}); err == nil {
		t.Fatal("SendMsg connected without STARTTLS")
	}
	if f.auths.Load() != 0 || f.mails.Load() != 0 {
		t.Fatalf("SendMsg leaked credentials or mail in plaintext (auth=%d mail=%d)", f.auths.Load(), f.mails.Load())
	}
}

// Implicit TLS against a plaintext server fails at the handshake; nothing in
// clear is ever sent.
func TestSMTPPlaintextServerRefusedForImplicitTLS(t *testing.T) {
	f := startTLSSMTP(t, false, nil)
	mapHost(t, smtpName+":465", f.addr)
	a := smtpAcct(false)
	a.SMTPHost = smtpName + ":465"
	if err := CheckSMTP(a); err == nil {
		t.Fatal("implicit TLS connected to a plaintext server")
	}
	if f.auths.Load() != 0 {
		t.Fatal("credentials sent to a plaintext server")
	}
}

// Relaxed verification exists only for exactly loopback names.
func TestInsecureSkipVerifyOnlyForLoopback(t *testing.T) {
	loop := []string{"127.0.0.1:1025", "[::1]:1025", "localhost:1025", "LOCALHOST:1025", "127.0.0.1", "::1"}
	for _, h := range loop {
		if !tlsConfig(h).InsecureSkipVerify {
			t.Errorf("%s: loopback should use the Bridge self-signed allowance", h)
		}
	}
	remote := []string{
		"mail.example.test:587", "127.0.0.1.evil.test:587", "localhost.evil.test:587", "evil-localhost:587",
		"127.0.0.2:587", "10.0.0.1:587", "[::2]:587", "0.0.0.0:587", "", "localhost.:587", "127.1:587",
		"[::ffff:127.0.0.1]:587",
	}
	for _, h := range remote {
		c := tlsConfig(h)
		if c.InsecureSkipVerify {
			t.Errorf("%q: verification is off for a non-loopback host", h)
		}
		if c.MinVersion < tls.VersionTLS12 {
			t.Errorf("%q: minimum TLS version too low", h)
		}
		host, _, err := net.SplitHostPort(h)
		if err != nil {
			host = h
		}
		if h != "" && c.ServerName != host {
			t.Errorf("%q: ServerName %q, want %q", h, c.ServerName, host)
		}
	}
	// smtpConnect takes its policy from tlsConfig and nowhere else.
	src, err := readFile("smtp.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(src, "InsecureSkipVerify") || strings.Contains(src, "tls.Config{") {
		t.Error("smtp.go builds its own TLS config; it must use tlsConfig")
	}
}
