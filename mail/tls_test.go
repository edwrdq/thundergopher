package mail

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTLSConfigPolicy(t *testing.T) {
	for _, h := range []string{"127.0.0.1:993", "[::1]:993", "localhost:993", "LOCALHOST:1143"} {
		if !tlsConfig(h).InsecureSkipVerify {
			t.Errorf("%s: loopback should be relaxed", h)
		}
	}
	for _, h := range []string{
		"mail.example.test:993", "127.0.0.2:993", "localhost.evil.test:993",
		"10.0.0.5:993", "[::2]:993", "0.0.0.0:993", "imap.gmail.com:993",
	} {
		c := tlsConfig(h)
		if c.InsecureSkipVerify {
			t.Errorf("%s: must be verified", h)
		}
		if c.ServerName == "" || c.MinVersion < 0x0303 {
			t.Errorf("%s: server name %q min %x", h, c.ServerName, c.MinVersion)
		}
	}
}

// Verification can only be switched off in account.go, and only for loopback.
func TestNoInsecureKnobInSource(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "account.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "InsecureSkipVerify") {
			t.Errorf("%s mentions InsecureSkipVerify", f)
		}
	}
}

func imapAcct(host string, startTLS bool) Account {
	return Account{Host: host, User: fakeUser, Pass: fakePass, StartTLS: startTLS}
}

func TestSelfSignedOnNonLoopbackFails(t *testing.T) {
	for _, startTLS := range []bool{false, true} {
		cert, _ := selfSignedFor(t, fakeHost)
		f := startFakeIMAP(t, cert, startTLS)
		mapHost(t, fakeHost+":993", f.addr)
		// Deliberately not trusted: a self-signed certificate on a remote name.
		err := CheckAccount(imapAcct(fakeHost+":993", startTLS))
		if !errors.Is(err, ErrTLS) {
			t.Errorf("starttls=%v: got %v, want ErrTLS", startTLS, err)
		}
		if n := f.logins.Load(); n != 0 {
			t.Errorf("starttls=%v: %d logins reached the server", startTLS, n)
		}
	}
}

func TestTrustedCertOnNonLoopbackWorks(t *testing.T) {
	for _, startTLS := range []bool{false, true} {
		cert, pool := selfSignedFor(t, fakeHost)
		f := startFakeIMAP(t, cert, startTLS)
		mapHost(t, fakeHost+":993", f.addr)
		trust(t, pool)
		if err := CheckAccount(imapAcct(fakeHost+":993", startTLS)); err != nil {
			t.Errorf("starttls=%v: %v", startTLS, err)
		}
		if f.logins.Load() != 1 {
			t.Errorf("starttls=%v: logins = %d", startTLS, f.logins.Load())
		}
	}
}

func TestWrongNameOnNonLoopbackFails(t *testing.T) {
	cert, pool := selfSignedFor(t, "other.example.test")
	f := startFakeIMAP(t, cert, false)
	mapHost(t, fakeHost+":993", f.addr)
	trust(t, pool)
	if err := CheckAccount(imapAcct(fakeHost+":993", false)); !errors.Is(err, ErrTLS) {
		t.Fatalf("got %v, want ErrTLS", err)
	}
	if f.logins.Load() != 0 {
		t.Fatal("login reached the server")
	}
}

func TestSelfSignedOnLoopbackAllowed(t *testing.T) {
	for _, startTLS := range []bool{false, true} {
		cert, _ := selfSignedFor(t, "irrelevant")
		f := startFakeIMAP(t, cert, startTLS)
		if err := CheckAccount(imapAcct(f.addr, startTLS)); err != nil {
			t.Errorf("starttls=%v: %v", startTLS, err)
		}
	}
}

// STARTTLS is required and verified: no plaintext fallback, on any host, and
// no credential is sent before the connection is secure.
func TestPlaintextIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mode     string
		startTLS bool
		host     string // "" = the server's loopback address
	}{
		{"non-loopback, no STARTTLS offered", "nostarttls", true, fakeHost + ":143"},
		{"non-loopback, server lies about STARTTLS", "lie", true, fakeHost + ":143"},
		{"non-loopback, implicit TLS against plaintext", "nostarttls", false, fakeHost + ":993"},
		{"loopback, no STARTTLS offered", "nostarttls", true, ""},
		{"loopback, implicit TLS against plaintext", "nostarttls", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := startRawIMAP(t, tc.mode)
			host := tc.host
			if host == "" {
				host = r.addr
			} else {
				mapHost(t, host, r.addr)
			}
			err := CheckAccount(imapAcct(host, tc.startTLS))
			if !errors.Is(err, ErrTLS) {
				t.Fatalf("got %v, want ErrTLS", err)
			}
			if r.sawCredentials() {
				t.Fatal("credentials reached a plaintext server")
			}
		})
	}
}
