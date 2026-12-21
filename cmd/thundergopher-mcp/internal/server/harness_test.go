package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"math/big"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	keyring "github.com/zalando/go-keyring"
	"golang.org/x/time/rate"

	"github.com/edwrdq/thundergopher/cmd/thundergopher-mcp/internal/audit"
	"github.com/edwrdq/thundergopher/config"
)

const (
	testUser = "owner@example.test"
	testPass = "test-only-not-a-secret"
	// draftsName is deliberately not "Drafts": only the attribute may find it.
	draftsName = "Zwischenablage"
)

// countingListener counts accepted connections.
type countingListener struct {
	net.Listener
	n *atomic.Int32
}

func (l countingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.n.Add(1)
	}
	return c, err
}

// record is what the fake IMAP server was asked to do.
type record struct {
	mu          sync.Mutex
	selects     []bool // ReadOnly of each SELECT / EXAMINE
	bodyFetches []bool // Peek of each body section fetched
	stores      int
	appends     []string
	logins      int
	specialUse  []bool // whether LIST asked for RETURN (SPECIAL-USE)
}

type imapFake struct {
	rec         *record
	conns       atomic.Int32
	user        *imapmemserver.User
	addr        string
	noDrafts    bool
	plainDrafts bool
	gmail       bool
	noAttr      bool
	caps        imap.CapSet
}

type spy struct {
	imapserver.SessionIMAP4rev2
	f *imapFake
}

func (s spy) Login(u, p string) error {
	s.f.rec.mu.Lock()
	s.f.rec.logins++
	s.f.rec.mu.Unlock()
	return s.SessionIMAP4rev2.Login(u, p)
}

func (s spy) Select(name string, o *imap.SelectOptions) (*imap.SelectData, error) {
	s.f.rec.mu.Lock()
	s.f.rec.selects = append(s.f.rec.selects, o != nil && o.ReadOnly)
	s.f.rec.mu.Unlock()
	return s.SessionIMAP4rev2.Select(name, o)
}

func (s spy) Fetch(w *imapserver.FetchWriter, set imap.NumSet, o *imap.FetchOptions) error {
	s.f.rec.mu.Lock()
	for _, sec := range o.BodySection {
		s.f.rec.bodyFetches = append(s.f.rec.bodyFetches, sec.Peek)
	}
	s.f.rec.mu.Unlock()
	return s.SessionIMAP4rev2.Fetch(w, set, o)
}

func (s spy) Store(w *imapserver.FetchWriter, set imap.NumSet, flags *imap.StoreFlags, o *imap.StoreOptions) error {
	s.f.rec.mu.Lock()
	s.f.rec.stores++
	s.f.rec.mu.Unlock()
	return s.SessionIMAP4rev2.Store(w, set, flags, o)
}

func (s spy) Append(box string, r imap.LiteralReader, o *imap.AppendOptions) (*imap.AppendData, error) {
	s.f.rec.mu.Lock()
	s.f.rec.appends = append(s.f.rec.appends, box)
	s.f.rec.mu.Unlock()
	return s.SessionIMAP4rev2.Append(box, r, o)
}

// List replaces the memory server's, which never reports special uses. A
// mailbox named "Drafts" without the attribute tempts a lookup by name.
func (s spy) List(w *imapserver.ListWriter, ref string, patterns []string, o *imap.ListOptions) error {
	s.f.rec.mu.Lock()
	s.f.rec.specialUse = append(s.f.rec.specialUse, o.ReturnSpecialUse)
	s.f.rec.mu.Unlock()
	if s.f.gmail {
		var ga []imap.MailboxAttr
		if !s.f.noAttr {
			ga = []imap.MailboxAttr{imap.MailboxAttrDrafts}
		}
		boxes := []imap.ListData{{Mailbox: "INBOX", Delim: '/'}, {Mailbox: "Drafts", Delim: '/'},
			{Mailbox: "[Gmail]/Drafts", Delim: '/', Attrs: ga}}
		for i := range boxes {
			if err := w.WriteList(&boxes[i]); err != nil {
				return err
			}
		}
		return nil
	}
	// "Old Drafts" is a decoy that is not exactly "Drafts"; the exact name is
	// listed only when the test asks for the last-resort fallback.
	boxes := []imap.ListData{{Mailbox: "INBOX", Delim: '/'}, {Mailbox: "Old Drafts", Delim: '/'}}
	if s.f.plainDrafts {
		boxes = append(boxes, imap.ListData{Mailbox: "Drafts", Delim: '/'})
	}
	attrs := []imap.MailboxAttr{imap.MailboxAttrDrafts}
	if s.f.noDrafts {
		attrs = nil
	}
	boxes = append(boxes, imap.ListData{Mailbox: draftsName, Delim: '/', Attrs: attrs})
	for i := range boxes {
		if err := w.WriteList(&boxes[i]); err != nil {
			return err
		}
	}
	return nil
}

func selfSigned(t testing.TB) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

type discard struct{}

func (discard) Printf(string, ...any) {}

type literal struct {
	io.Reader
	n int64
}

func (l literal) Size() int64 { return l.n }

type imapSetup struct {
	startTLS, plain, noDrafts bool
	// plainDrafts lists a mailbox named exactly "Drafts" without the attribute.
	plainDrafts bool
	// gmail lists "[Gmail]/Drafts" (with the \Drafts attribute unless
	// gmailNoAttr) instead of the usual boxes.
	gmail, gmailNoAttr bool
	caps               imap.CapSet
}

// startIMAP runs an in-process server whose INBOX holds raws, UIDs 1..n.
func startIMAP(t testing.TB, setup imapSetup, raws ...string) *imapFake {
	t.Helper()
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(testUser, testPass)
	for _, box := range []string{"INBOX", "Drafts", "Old Drafts", draftsName, "[Gmail]/Drafts"} {
		if err := u.Create(box, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range raws {
		if _, err := u.Append("INBOX", literal{strings.NewReader(raw), int64(len(raw))}, &imap.AppendOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddUser(u)
	f := &imapFake{rec: &record{}, user: u, noDrafts: setup.noDrafts, plainDrafts: setup.plainDrafts, gmail: setup.gmail, noAttr: setup.gmailNoAttr, caps: setup.caps}
	if f.caps == nil {
		f.caps = imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}}
	}
	tlsConf := &tls.Config{Certificates: []tls.Certificate{selfSigned(t)}}
	opts := &imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return spy{mem.NewSession().(imapserver.SessionIMAP4rev2), f}, nil, nil
		},
		Caps:   f.caps,
		Logger: discard{},
	}
	if setup.startTLS {
		opts.TLSConfig = tlsConf
	}
	if setup.plain {
		opts.InsecureAuth = true
	}
	srv := imapserver.New(opts)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.addr = ln.Addr().String()
	var l net.Listener = countingListener{ln, &f.conns}
	if !setup.startTLS && !setup.plain {
		l = tls.NewListener(l, tlsConf)
	}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return f
}

type stored struct {
	flags []imap.Flag
	raw   []byte
}

// contents reads a mailbox with a separate client, without changing flags.
func (f *imapFake) contents(t testing.TB, box string) []stored {
	t.Helper()
	c, err := imapclient.DialTLS(f.addr, &imapclient.Options{TLSConfig: &tls.Config{InsecureSkipVerify: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login(testUser, testPass).Wait(); err != nil {
		t.Fatal(err)
	}
	data, err := c.Select(box, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		t.Fatal(err)
	}
	if data.NumMessages == 0 {
		return nil
	}
	var seq imap.SeqSet
	seq.AddRange(1, data.NumMessages)
	sec := &imap.FetchItemBodySection{Peek: true}
	msgs, err := c.Fetch(seq, &imap.FetchOptions{Flags: true, BodySection: []*imap.FetchItemBodySection{sec}}).Collect()
	if err != nil {
		t.Fatal(err)
	}
	var out []stored
	for _, m := range msgs {
		slices.Sort(m.Flags)
		out = append(out, stored{m.Flags, bytes.Clone(m.FindBodySection(sec))})
	}
	return out
}

// env is an isolated config, keyring and audit log.
type env struct {
	t       testing.TB
	logPath string
}

func isolate(t testing.TB) *env {
	t.Helper()
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", t.TempDir())
	p, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, dir) {
		t.Fatalf("config path %q escapes temp dir %q", p, dir)
	}
	if err := config.SetPassword(testUser, testPass); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, logPath: filepath.Join(dir, "thundergopher", "mcp-audit.log")}
}

func account(t testing.TB, addr string) config.Account {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return config.Account{Name: "Real Name", Email: testUser, IMAPHost: host, IMAPPort: n}
}

// grant allowlists the synthetic recipients the tests address.
func grant(drafts bool) *config.MCPConfig {
	recipients := []string{"friend@example.test", "other@example.test", "to@secretdomain.test"}
	for i := range maxRecipients {
		recipients = append(recipients, fmt.Sprintf("r%d@example.test", i))
	}
	return &config.MCPConfig{
		Accounts:        []config.MCPAccount{{Email: testUser, Label: "work", Drafts: drafts}},
		DraftRecipients: recipients,
	}
}

func (e *env) save(a config.Account, m *config.MCPConfig) {
	e.t.Helper()
	c := &config.Config{Accounts: []config.Account{a}, MCP: m}
	if err := c.Save(); err != nil {
		e.t.Fatal(err)
	}
}

// connect starts a server with opts and returns a client session to it.
func (e *env) connect(opts Options) *mcp.ClientSession {
	t := e.t
	t.Helper()
	if opts.Audit == nil {
		log, err := audit.Open(e.logPath)
		if err != nil {
			t.Fatal(err)
		}
		opts.Audit = log
	}
	if opts.RatePerMinute == 0 {
		opts.RatePerMinute, opts.Burst = 60000, 10000
	}
	srv, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close(); ss.Wait() })
	return cs
}

type args = map[string]any

// call returns the tool's text and whether it is an error.
func call(t testing.TB, cs *mcp.ClientSession, name string, a args) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: a})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.StructuredContent != nil || len(res.Content) != 1 {
		t.Fatalf("%s: want exactly one text block, got %d and %v", name, len(res.Content), res.StructuredContent)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func ok(t testing.TB, cs *mcp.ClientSession, name string, a args) string {
	t.Helper()
	text, isErr := call(t, cs, name, a)
	if isErr {
		t.Fatalf("%s failed: %s", name, text)
	}
	return text
}

func refused(t testing.TB, cs *mcp.ClientSession, name string, a args, want toolError) {
	t.Helper()
	text, isErr := call(t, cs, name, a)
	if !isErr || text != string(want) {
		t.Errorf("%s: got error=%v %q, want %q", name, isErr, text, want)
	}
}

func plainMail(from, subject, body string) string {
	return "From: " + from + "\r\nTo: " + testUser + "\r\nSubject: " + subject +
		"\r\nDate: Mon, 02 Jan 2026 15:04:05 +0000\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body
}

func draftArgs() args {
	return args{"account": "work", "to": "Friend <friend@example.test>", "subject": "Hello", "body": "Line one\nLine two"}
}

// everyTool is one valid call of each tool.
func everyTool() map[string]args {
	return map[string]args{
		"list_accounts": {},
		"list_inbox":    {"account": "work"},
		"search":        {"account": "work", "query": "needle"},
		"read_message":  {"account": "work", "uid": 1},
		"create_draft":  draftArgs(),
	}
}

func newUnlimited() *rate.Limiter { return rate.NewLimiter(rate.Inf, 1) }
