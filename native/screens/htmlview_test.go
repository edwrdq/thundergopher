package screens

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/key"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"golang.org/x/net/html"

	"github.com/edwrdq/thundergopher/mail"
)

type fakePages struct {
	mu    sync.Mutex
	paths []string
}

func (f *fakePages) OpenFile(p string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, p)
	return nil
}

func (f *fakePages) opened() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

func testStore(t *testing.T) *PageStore {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	return NewPageStore()
}

func mustMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != want {
		t.Fatalf("mode %v, want %v", fi.Mode().Perm(), want)
	}
}

func TestPageCSPAndHead(t *testing.T) {
	const csp = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src 'none'; script-src 'none'; connect-src 'none'; frame-src 'none'; child-src 'none'; worker-src 'none'; object-src 'none'; media-src 'none'; manifest-src 'none'; base-uri 'none'; form-action 'none'"
	if pageCSP != csp {
		t.Fatalf("CSP changed: %q", pageCSP)
	}
	want := "<!DOCTYPE html>\n<html><head><meta charset=\"utf-8\">" +
		"<meta http-equiv=\"Content-Security-Policy\" content=\"" + csp + "\">" +
		"<meta name=\"referrer\" content=\"no-referrer\">" +
		"<meta http-equiv=\"x-dns-prefetch-control\" content=\"off\">" +
		"<title>mail</title></head><body>\nBODY\n</body></html>\n"
	if got := wrapPage("BODY"); got != want {
		t.Fatalf("page:\n%s", got)
	}
}

// openSanitized runs body through the real mail.Open (and so its sanitizer),
// against an in-memory IMAP server on 127.0.0.1.
func openSanitized(t *testing.T, bodies []string) []string {
	t.Helper()
	const user, pass = "u@example.test", "pw"
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(user, pass)
	if err := u.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	for _, b := range bodies {
		raw := []byte("From: a@example.test\r\nSubject: s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + b)
		if _, err := u.Append("INBOX", literal{bytes.NewReader(raw), int64(len(raw))}, &imap.AppendOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddUser(u)
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:   imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		Logger: log.New(io.Discard, "", 0),
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: k}}}))
	t.Cleanup(func() { srv.Close() })
	var out []string
	for i := range bodies {
		m, err := mail.Open(mail.Account{Host: ln.Addr().String(), User: user, Pass: pass}, uint32(i+1))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m.HTML)
	}
	return out
}

type literal struct {
	io.Reader
	n int64
}

func (l literal) Size() int64 { return l.n }

// The sanitizer writes <style> content raw, so this parses the finished page
// the way a browser would and checks what really became an element.
func TestSanitizedPageHasNoActiveTags(t *testing.T) {
	const evil = `<meta http-equiv="refresh" content="0;url=http://x.invalid"><base href="http://x.invalid/"><link rel="preload" href="http://x.invalid/a"><script>alert(1)</script><iframe src="http://x.invalid"></iframe><form action="http://x.invalid"></form>`
	bodies := []string{
		evil,
		"</body></html></head>" + evil,
		"<style>" + evil + "</style>",
		"<style></style>" + evil,
		"<style x=1></style>" + evil,
		"<style x=1>" + evil + "</style>",
		"<style/>" + evil,
		"<style>" + evil,
		"<svg><style>" + evil + "</style></svg>",
		"<math><style></math>" + evil,
		"<title><style></title>" + evil,
		"<textarea><style></textarea>" + evil,
		"<noscript><style></noscript>" + evil,
		"<select><style></select>" + evil,
		"<table><style></table>" + evil,
		"<p><style></p>" + evil + "</style>" + evil,
		"<!--<style>-->" + evil,
		`<img src="http://x.invalid/pixel.png"><p>hi</p>`,
	}
	for i, clean := range openSanitized(t, bodies) {
		doc, err := html.Parse(strings.NewReader(wrapPage(clean)))
		if err != nil {
			t.Fatal(err)
		}
		metas := 0
		var walk func(n *html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.ElementNode {
				switch n.Data {
				case "meta":
					metas++
				case "base", "link", "script", "iframe", "frame", "form", "object", "embed", "svg", "math":
					t.Errorf("case %d: live <%s> in %q", i, n.Data, clean)
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc)
		if metas != 4 {
			t.Errorf("case %d: %d meta elements, want our 4: %q", i, metas, clean)
		}
		// The last case shows why the policy is needed.
		if i == len(bodies)-1 && !strings.Contains(clean, "http://x.invalid/pixel.png") {
			t.Errorf("remote image expected to survive the sanitizer: %q", clean)
		}
	}
}

func TestPageFilePermissionsAndName(t *testing.T) {
	s := testStore(t)
	const secret = "SECRETSUBJECT alice@example.org"
	p, err := s.write(wrapPage(secret))
	if err != nil {
		t.Fatal(err)
	}
	mustMode(t, filepath.Dir(p), 0o700)
	mustMode(t, p, 0o600)
	if filepath.Dir(filepath.Dir(p)) != os.Getenv("XDG_RUNTIME_DIR") {
		t.Fatal("not under XDG_RUNTIME_DIR")
	}
	name := filepath.Base(p)
	if m := pageFileRe.FindStringSubmatch(name); m == nil || m[1] != strconv.Itoa(os.Getpid()) {
		t.Fatalf("name %q", name)
	}
	if strings.Contains(p, "SECRET") || strings.Contains(p, "alice") {
		t.Fatal("content in the path")
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != wrapPage(secret) {
		t.Fatal("content", err)
	}
}

func TestPageDirFallsBackToTemp(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	for _, xdg := range []string{"", "relative", filepath.Join(tmp, "missing")} {
		t.Setenv("XDG_RUNTIME_DIR", xdg)
		if got := filepath.Dir(NewPageStore().dir); got != tmp {
			t.Fatalf("XDG %q: base %q", xdg, got)
		}
	}
}

func TestPageDirRefused(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"symlink": func(t *testing.T, dir string) {
			target := t.TempDir()
			os.Chmod(target, 0o700)
			if err := os.Symlink(target, dir); err != nil {
				t.Fatal(err)
			}
		},
		"open mode": func(t *testing.T, dir string) {
			os.Mkdir(dir, 0o700)
			os.Chmod(dir, 0o755)
		},
		"file": func(t *testing.T, dir string) { os.WriteFile(dir, nil, 0o700) },
	}
	for name, plant := range cases {
		t.Run(name, func(t *testing.T) {
			s := testStore(t)
			plant(t, s.dir)
			before, _ := os.Lstat(s.dir)
			if p, err := s.write("x"); err == nil {
				t.Fatalf("wrote %s", p)
			}
			after, _ := os.Lstat(s.dir)
			if before.Mode() != after.Mode() {
				t.Fatal("the planted entry was changed")
			}
			if e, _ := os.ReadDir(s.dir); len(e) != 0 {
				t.Fatal("something was written")
			}
		})
	}
	fi, err := os.Lstat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !ownedBy(fi, os.Getuid()) || ownedBy(fi, os.Getuid()+1) {
		t.Fatal("owner check")
	}
}

func TestPageCleanup(t *testing.T) {
	s := testStore(t)
	mine, err := s.write("x")
	if err != nil {
		t.Fatal(err)
	}
	plant := func(name string) string {
		p := filepath.Join(s.dir, name)
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	dead := plant("p999999999-1.html") // above the kernel's pid limit
	other := plant("p1-1.html")        // pid 1 is always running
	unrelated := plant("notes.txt")

	// Startup: leftovers go, a running instance keeps its page.
	s.Sweep()
	if exists(dead) || exists(mine) || !exists(other) || !exists(unrelated) {
		t.Fatal("startup sweep")
	}
	// Exit: only ours go, and nothing is written afterwards.
	mine, err = s.write("x")
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if exists(mine) || !exists(other) || !exists(unrelated) {
		t.Fatal("exit cleanup")
	}
	if _, err := s.write("x"); err == nil {
		t.Fatal("wrote after Close")
	}
}

// ---- only the key ----

type htmlHarness struct {
	*composeHarness
	store *PageStore
	pages *fakePages
}

func newHTMLHarness(t *testing.T) *htmlHarness {
	s := testStore(t)
	h := &htmlHarness{composeHarness: newComposeHarness(t), store: s, pages: &fakePages{}}
	h.a.SetPageOpener(s, h.pages)
	return h
}

// open opens the first message with (or without) an HTML part.
func (h *htmlHarness) open(withHTML bool) {
	h.t.Helper()
	a := h.a
	a.view, a.compose, a.help = viewMail, nil, false
	a.clearSearch()
	h.settleAll()
	h.frame()
	for i, it := range a.items {
		if !it.Divider && (a.mails[it.Index].UID%4 == 0) == withHTML {
			a.list.SetCursor(i)
			a.openItem(i)
			h.settleAll()
			h.frame()
			if a.msg == nil || (a.msg.html != "") != withHTML {
				h.t.Fatalf("open: html=%v", withHTML)
			}
			return
		}
	}
	h.t.Fatal("no such demo message")
}

// untouched fails if anything was written or launched.
func (h *htmlHarness) untouched(when string) {
	h.t.Helper()
	time.Sleep(5 * time.Millisecond)
	if _, err := os.Lstat(h.store.dir); err == nil || len(h.pages.opened()) != 0 {
		h.t.Fatalf("%s wrote or opened a page", when)
	}
}

func TestHTMLOnlyOnKey(t *testing.T) {
	h := newHTMLHarness(t)
	a := h.a
	h.untouched("loading")
	h.open(true)
	h.now = h.now.Add(time.Hour)
	h.frame()
	h.untouched("opening and waiting")

	// Every other key, alone, shifted and with ctrl, and every other bind.
	press := func(n key.Name, m key.Modifiers) {
		h.open(true)
		h.combo(n, m)
		h.untouched("key " + string(n))
	}
	names := []key.Name{key.NameReturn, key.NameEnter, key.NameEscape, key.NameSpace, key.NameTab,
		key.NameUpArrow, key.NameDownArrow, key.NamePageUp, key.NamePageDown, key.NameHome, key.NameEnd, "/", "?"}
	for c := '0'; c <= 'Z'; c++ {
		if c <= '9' || c >= 'A' {
			names = append(names, key.Name(string(c)))
		}
	}
	for _, n := range names {
		for _, m := range []key.Modifiers{0, key.ModShift, key.ModCtrl, key.ModAlt} {
			if n != "B" || m != 0 {
				press(n, m)
			}
		}
	}
	for _, b := range binds() {
		if b.Action == ActOpenHTML {
			continue
		}
		h.open(true)
		h.keys(splitKeys(b.Keys)...)
		h.untouched("bind " + b.Keys)
		a.run(h.gtx, b.Action)
		h.frame()
		h.untouched("action " + string(b.Action))
	}

	// Behind help, typing in search, typing in compose, in settings.
	h.open(true)
	h.keys("?", "b")
	h.untouched("b under help")
	h.open(true)
	h.keys("/")
	h.keys("b")
	h.typeText("b")
	h.untouched("b in search")
	h.keys("Escape")
	h.open(true)
	c := h.openNew()
	for _, f := range []func(){func() { c.to.SetTextEnd("") }, func() {}} {
		f()
		h.frame()
		h.keys("b")
		h.insert(0, "b")
		a.run(h.gtx, ActOpenHTML)
		h.untouched("b in compose")
	}
	h.open(true)
	h.keys("g", "s", "b")
	h.untouched("b in settings")
}

func TestHTMLKeyOpensPage(t *testing.T) {
	h := newHTMLHarness(t)
	a := h.a

	h.keys("b")
	if !a.statusErr || a.status != "E: no message open" {
		t.Fatalf("status %q", a.status)
	}
	h.open(false)
	h.keys("b")
	if a.status != "this message has no HTML part" {
		t.Fatalf("status %q", a.status)
	}
	h.untouched("b without HTML")

	h.open(true)
	want := wrapPage(a.msg.html)
	h.keys("b")
	h.keys("b") // key repeat: swallowed
	h.wait(func() bool { return len(h.pages.opened()) > 0 })
	time.Sleep(20 * time.Millisecond)
	got := h.pages.opened()
	if len(got) != 1 {
		t.Fatalf("%d opens", len(got))
	}
	mustMode(t, got[0], 0o600)
	if b, err := os.ReadFile(got[0]); err != nil || string(b) != want {
		t.Fatal("page content", err)
	}
	h.now = h.now.Add(2 * time.Second)
	h.keys("b")
	h.wait(func() bool { return len(h.pages.opened()) == 2 })

	a.closeMessage()
	if a.msg != nil {
		t.Fatal("the HTML outlived the message")
	}
}

func TestHTMLDisabledWithoutOpener(t *testing.T) {
	h := newHTMLHarness(t)
	h.a.SetPageOpener(nil, nil)
	h.open(true)
	h.keys("b")
	if h.a.status != "E: cannot open a browser here" {
		t.Fatalf("status %q", h.a.status)
	}
	h.untouched("no opener")
}

// The native binds are outside Keymap, so the send guard's walk over Keymap
// does not press them: press them here with the confirm gate open.
func TestNativeBindsNeverSend(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	for _, b := range NativeKeymap {
		a.openCompose(nil)
		c := h.fill()
		c.focus = focusNone
		a.composeToConfirm()
		c.confirmAt = h.now.Add(-time.Second)
		h.frame()
		a.run(h.gtx, b.Action)
		h.keys(splitKeys(b.Keys)...)
		h.frame()
		a.drain()
	}
	time.Sleep(20 * time.Millisecond)
	a.drain()
	if n := h.snd.count(); n != 0 {
		t.Fatalf("%d Send calls from native binds", n)
	}
}

// Both cheat sheets show the native binds.
func TestNativeBindsAreListed(t *testing.T) {
	for _, rows := range [][][2]string{allHelpRows(), allIdleRows()} {
		if !slices.ContainsFunc(rows, func(r [2]string) bool { return r[0] == "b" }) {
			t.Errorf("no row for b in %v", rows)
		}
	}
}
