package mail

// Test fixtures for TLS, check and folder tests: certificates generated here,
// and in-process servers on 127.0.0.1 only. No real network is used; a made
// up host name such as mail.example.test is mapped to a local listener by
// replacing dialTCP.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

const (
	fakeUser = "user@example.test"
	fakePass = "correct-horse-battery-staple"
	fakeHost = "mail.example.test"
)

// selfSignedFor makes a self-signed certificate valid for the given DNS names
// (and 127.0.0.1), plus a pool that trusts it.
func selfSignedFor(t testing.TB, names ...string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber:          big.NewInt(7),
		Subject:               pkix.Name{CommonName: "test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		DNSNames:              names,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

// mapHost makes dialTCP send connections for name to the local address.
func mapHost(t testing.TB, name, local string) {
	t.Helper()
	old := dialTCP
	dialTCP = func(addr string, timeout time.Duration) (net.Conn, error) {
		if addr == name {
			addr = local
		}
		return old(addr, timeout)
	}
	t.Cleanup(func() { dialTCP = old })
}

// trust makes pool a trusted root for non-loopback hosts during the test.
func trust(t testing.TB, pool *x509.CertPool) {
	t.Helper()
	extraRoots = pool
	t.Cleanup(func() { extraRoots = nil })
}

type quiet struct{}

func (quiet) Printf(string, ...any) {}

type memLiteral struct {
	io.Reader
	n int64
}

func (l memLiteral) Size() int64 { return l.n }

// fakeIMAP is an in-process IMAP server with one user.
type fakeIMAP struct {
	addr   string
	logins atomic.Int32
	mu     sync.Mutex
	list   []imap.ListData // when non-nil, LIST returns exactly this
}

type fakeSession struct {
	imapserver.SessionIMAP4rev2
	f *fakeIMAP
}

func (s fakeSession) Login(u, p string) error {
	s.f.logins.Add(1)
	return s.SessionIMAP4rev2.Login(u, p)
}

func (s fakeSession) List(w *imapserver.ListWriter, ref string, patterns []string, o *imap.ListOptions) error {
	s.f.mu.Lock()
	list := s.f.list
	s.f.mu.Unlock()
	if list == nil {
		return s.SessionIMAP4rev2.List(w, ref, patterns, o)
	}
	for i := range list {
		if err := w.WriteList(&list[i]); err != nil {
			return err
		}
	}
	return nil
}

// startFakeIMAP serves IMAP with implicit TLS (startTLS false) or STARTTLS.
func startFakeIMAP(t testing.TB, cert tls.Certificate, startTLS bool, boxes ...string) *fakeIMAP {
	t.Helper()
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(fakeUser, fakePass)
	for _, b := range append([]string{"INBOX"}, boxes...) {
		if err := u.Create(b, nil); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddUser(u)
	f := &fakeIMAP{}
	tc := &tls.Config{Certificates: []tls.Certificate{cert}}
	opts := &imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return fakeSession{mem.NewSession().(imapserver.SessionIMAP4rev2), f}, nil, nil
		},
		Caps:   imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		Logger: quiet{},
	}
	if startTLS {
		opts.TLSConfig = tc
	}
	srv := imapserver.New(opts)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var l net.Listener = ln
	if !startTLS {
		l = tls.NewListener(ln, tc)
	}
	f.addr = ln.Addr().String()
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return f
}

// rawIMAP is a scripted plaintext IMAP server that records every byte the
// client sends, to prove no credential was sent. mode: "nostarttls" answers
// STARTTLS with NO; "lie" answers OK and keeps speaking plaintext.
type rawIMAP struct {
	addr string
	mu   sync.Mutex
	got  strings.Builder
}

func startRawIMAP(t testing.TB, mode string) *rawIMAP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &rawIMAP{addr: ln.Addr().String()}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				io.WriteString(c, "* OK [CAPABILITY IMAP4rev1 LOGINDISABLED] hi\r\n")
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					r.mu.Lock()
					r.got.Write(buf[:n])
					r.mu.Unlock()
					if err != nil {
						return
					}
					line := string(buf[:n])
					switch {
					case strings.Contains(line, "CAPABILITY"):
						io.WriteString(c, "* CAPABILITY IMAP4rev1\r\n"+tagOf(line)+" OK done\r\n")
					case strings.Contains(strings.ToUpper(line), "STARTTLS") && mode == "lie":
						io.WriteString(c, tagOf(line)+" OK begin TLS\r\n")
					case strings.Contains(strings.ToUpper(line), "STARTTLS"):
						io.WriteString(c, tagOf(line)+" NO no tls here\r\n")
					default:
						io.WriteString(c, tagOf(line)+" NO nope\r\n")
					}
				}
			}()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return r
}

func tagOf(line string) string {
	if line == "" || line[0] < 'A' || line[0] > 'z' { // not a tagged command (e.g. a TLS hello)
		return "*"
	}
	if i := strings.IndexByte(line, ' '); i > 0 {
		return line[:i]
	}
	return "*"
}

// sawCredentials reports whether LOGIN/AUTHENTICATE or the password reached
// the server.
func (r *rawIMAP) sawCredentials() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := strings.ToUpper(r.got.String())
	return strings.Contains(s, "LOGIN") || strings.Contains(s, "AUTHENTICATE") ||
		strings.Contains(r.got.String(), fakePass)
}
