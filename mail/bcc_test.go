package mail

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// capSMTP is a loopback SMTP server (implicit TLS) that records every RCPT TO
// and the DATA of each message.
type capSMTP struct {
	mu    sync.Mutex
	rcpts []string
	data  []string
	addr  string
}

type capSess struct{ f *capSMTP }

func (s capSess) Reset()                               {}
func (s capSess) Logout() error                        { return nil }
func (s capSess) Mail(string, *smtp.MailOptions) error { return nil }
func (s capSess) AuthMechanisms() []string             { return []string{sasl.Plain} }
func (s capSess) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, u, p string) error {
		if u != fakeUser || p != fakePass {
			return errors.New("bad credentials")
		}
		return nil
	}), nil
}
func (s capSess) Rcpt(to string, _ *smtp.RcptOptions) error {
	s.f.mu.Lock()
	s.f.rcpts = append(s.f.rcpts, to)
	s.f.mu.Unlock()
	return nil
}
func (s capSess) Data(r io.Reader) error {
	b, err := io.ReadAll(r)
	s.f.mu.Lock()
	s.f.data = append(s.f.data, string(b))
	s.f.mu.Unlock()
	return err
}

func startCapSMTP(t *testing.T) *capSMTP {
	t.Helper()
	cert, _ := selfSignedFor(t, "localhost")
	f := &capSMTP{}
	srv := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return capSess{f}, nil }))
	srv.Domain = "localhost"
	srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.addr = ln.Addr().String()
	go srv.Serve(tls.NewListener(ln, srv.TLSConfig))
	t.Cleanup(func() { srv.Close() })
	return f
}

func capAcct(f *capSMTP) Account {
	return Account{SMTPHost: f.addr, User: fakeUser, Pass: fakePass, From: "Me <" + fakeUser + ">"}
}

func headerBlock(msg string) string {
	h, _, _ := strings.Cut(strings.ReplaceAll(msg, "\r\n", "\n"), "\n\n")
	return h
}

func TestBccInEnvelopeNeverInHeaders(t *testing.T) {
	f := startCapSMTP(t)
	cp, err := SendMsg(capAcct(f), Outgoing{
		To:      []string{"Ann <ann@example.test>"},
		Cc:      []string{"cc@example.test"},
		Bcc:     []string{"secret@example.test", "Hidden <hidden2@example.test>", "ANN@example.test"},
		Subject: "hello",
		Body:    "body mentions secret@example.test only here",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	got := strings.Join(f.rcpts, ",")
	for _, want := range []string{"ann@example.test", "cc@example.test", "secret@example.test", "hidden2@example.test"} {
		if !strings.Contains(got, want) {
			t.Errorf("RCPT TO missing %s in %q", want, got)
		}
	}
	if len(f.rcpts) != 4 {
		t.Errorf("want 4 deduplicated RCPT TO, got %v", f.rcpts)
	}
	if len(f.data) != 1 {
		t.Fatalf("want one DATA, got %d", len(f.data))
	}
	h := headerBlock(f.data[0])
	if strings.Contains(strings.ToLower(h), "bcc") {
		t.Errorf("Bcc header on the wire:\n%s", h)
	}
	for _, hidden := range []string{"secret@example.test", "hidden2@example.test"} {
		if strings.Contains(h, hidden) {
			t.Errorf("%s visible in wire headers", hidden)
		}
	}
	for _, vis := range []string{"ann@example.test", "cc@example.test"} {
		if !strings.Contains(h, vis) {
			t.Errorf("%s must be visible in To/Cc headers:\n%s", vis, h)
		}
	}
	// The Sent copy may carry the Bcc header; the wire message must not.
	if !strings.Contains(headerBlock(string(cp.Raw)), "Bcc:") {
		t.Errorf("sent copy should keep the Bcc header")
	}
}

func TestNoBccMeansNoBccHeaderInCopy(t *testing.T) {
	f := startCapSMTP(t)
	cp, err := SendMsg(capAcct(f), Outgoing{To: []string{"a@example.test"}, Subject: "s", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(headerBlock(string(cp.Raw))), "bcc") {
		t.Error("unexpected Bcc header")
	}
}

func TestReplyHeadersOnWire(t *testing.T) {
	f := startCapSMTP(t)
	_, err := SendMsg(capAcct(f), Outgoing{
		To: []string{"a@example.test"}, Subject: "Re: x", Body: "b",
		InReplyTo: "<orig@example.test>", References: []string{"<first@example.test>", "orig@example.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := headerBlock(f.data[0])
	if !strings.Contains(h, "In-Reply-To: <orig@example.test>") || !strings.Contains(h, "References: <first@example.test> <orig@example.test>") {
		t.Errorf("reply headers wrong:\n%s", h)
	}
}

func TestHeaderInjectionRejectedEverywhere(t *testing.T) {
	ok := Outgoing{To: []string{"a@example.test"}, Subject: "s", Body: "b"}
	evil := []string{
		"x\r\nBcc: evil@example.test",
		"x\nBcc: evil@example.test",
		"x\rBcc: evil@example.test",
		"x\u2028Bcc: evil@example.test",
		"x\u0085y",
		"x\x00y",
		"=?utf-8?q?x=0D=0ABcc:_evil@example.test?=",
		"=?utf-8?b?eA0KQmNjOiBldmlsQGV4YW1wbGUudGVzdA==?=",
	}
	for _, e := range evil {
		cases := map[string]Outgoing{}
		set := func(name string, f func(*Outgoing)) {
			o := ok
			o.To = append([]string(nil), ok.To...)
			f(&o)
			cases[name] = o
		}
		set("subject", func(o *Outgoing) { o.Subject = e })
		set("to", func(o *Outgoing) { o.To = []string{e + " <a@example.test>"} })
		set("to-addr", func(o *Outgoing) { o.To = []string{"a@example.test" + e} })
		set("cc", func(o *Outgoing) { o.Cc = []string{"\"" + e + "\" <c@example.test>"} })
		set("bcc", func(o *Outgoing) { o.Bcc = []string{e} })
		set("inreplyto", func(o *Outgoing) { o.InReplyTo = e })
		set("references", func(o *Outgoing) { o.References = []string{e} })
		for name, o := range cases {
			if _, err := validateOutgoing("me@example.test", o); err == nil {
				t.Errorf("%s accepted %q", name, e)
			}
		}
		if _, err := validateOutgoing(e+" <me@example.test>", ok); err == nil {
			t.Errorf("from accepted %q", e)
		}
	}
	if _, err := validateOutgoing("me@example.test", ok); err != nil {
		t.Fatal(err)
	}
}
