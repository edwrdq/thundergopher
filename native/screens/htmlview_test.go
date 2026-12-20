package screens

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"io/fs"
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

// testRoots are all inside the test's own temp folder, so no test touches the
// real runtime, cache or temp directories. XDG runtime and /run/user exist
// with mode 0700.
func testRoots(t *testing.T) pageRoots {
	t.Helper()
	base := t.TempDir()
	r := pageRoots{
		xdgRuntime: filepath.Join(base, "xdg"),
		runUser:    filepath.Join(base, "run"),
		userCache:  filepath.Join(base, "cache"),
		temps:      []string{filepath.Join(base, "tmp")},
	}
	for _, d := range []string{r.xdgRuntime, r.runUser, r.temps[0]} {
		mkdirMode(t, d, 0o700)
	}
	return r
}

func mkdirMode(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
}

func testStore(t *testing.T) *PageStore {
	t.Helper()
	return newPageStore(testRoots(t))
}

// xdgDir is the folder a test store writes to when nothing is wrong.
func xdgDir(s *PageStore) string { return filepath.Join(s.roots.xdgRuntime, s.runtimeSub()) }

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
	const csp = "default-src 'none'; img-src data:; style-src 'none'; style-src-attr 'unsafe-inline'; font-src 'none'; script-src 'none'; connect-src 'none'; frame-src 'none'; child-src 'none'; worker-src 'none'; object-src 'none'; media-src 'none'; manifest-src 'none'; base-uri 'none'; form-action 'none'"
	if pageCSP != csp {
		t.Fatalf("CSP changed: %q", pageCSP)
	}
	want := "<!DOCTYPE html>\n<html><head>" +
		"<meta http-equiv=\"Content-Security-Policy\" content=\"" + csp + "\">" +
		"<meta charset=\"utf-8\">" +
		"<meta name=\"referrer\" content=\"no-referrer\">" +
		"<meta http-equiv=\"x-dns-prefetch-control\" content=\"off\">" +
		"<title>mail</title></head><body>\nBODY\n</body></html>\n"
	if got := wrapPage("BODY"); got != want {
		t.Fatalf("page:\n%s", got)
	}
	if i := strings.Index(want, `<meta charset="utf-8">`); i+len(`<meta charset="utf-8">`) > 1024 {
		t.Fatal("charset is past the first 1024 bytes")
	}
}

// openBodies runs each body through the real mail.Open, against an in-memory
// IMAP server on 127.0.0.1, and returns what the app hands to the page: the
// raw HTML part.
func openBodies(t *testing.T, bodies []string) []string {
	t.Helper()
	raws := make([]string, len(bodies))
	for i, b := range bodies {
		raws[i] = htmlMessage("utf-8", b)
	}
	return openRaw(t, raws)
}

func htmlMessage(charset, body string) string {
	return "From: a@example.test\r\nSubject: s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=" + charset + "\r\n\r\n" + body
}

// openRaw is openBodies for whole messages.
func openRaw(t *testing.T, raws []string) []string {
	t.Helper()
	const user, pass = "u@example.test", "pw"
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(user, pass)
	if err := u.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	for _, m := range raws {
		raw := []byte(m)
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
	for i := range raws {
		m, err := mail.Open(mail.Account{Host: ln.Addr().String(), User: user, Pass: pass}, uint32(i+1))
		if err != nil {
			t.Fatal(err)
		}
		if m.RawHTML == "" && m.HTML != "" {
			t.Fatal("no raw HTML")
		}
		out = append(out, m.RawHTML)
	}
	return out
}

type literal struct {
	io.Reader
	n int64
}

func (l literal) Size() int64 { return l.n }

// This parses the finished page the way a browser would and checks what really
// became an element.
func TestRawPageHasNoActiveTags(t *testing.T) {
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
	for i, raw := range openBodies(t, bodies) {
		doc, err := html.Parse(strings.NewReader(wrapPage(raw)))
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
				case "style", "base", "link", "script", "iframe", "frame", "form", "object", "embed", "svg", "math":
					t.Errorf("case %d: live <%s> from %q", i, n.Data, raw)
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc)
		if metas != 4 {
			t.Errorf("case %d: %d meta elements, want our 4: %q", i, metas, raw)
		}
		// The last case shows that the page's sanitizer is the only one.
		if i == len(bodies)-1 && (!strings.Contains(raw, "pixel.png") || strings.Contains(wrapPage(raw), "pixel.png")) {
			t.Errorf("remote image: raw %q", raw)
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
	if filepath.Dir(p) != xdgDir(s) {
		t.Fatal("not under XDG_RUNTIME_DIR: " + p)
	}
	name := filepath.Base(p)
	self, ok := procStat(os.Getpid())
	if !ok {
		t.Fatal("no /proc")
	}
	m := pageFileRe.FindStringSubmatch(name)
	if m == nil || m[1] != strconv.Itoa(os.Getpid()) || m[2] != self.start {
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

// The folder is the first of: XDG runtime dir, /run/user/<uid>, user cache.
func TestPageLocationOrder(t *testing.T) {
	unusable := map[string]func(t *testing.T, dir string){
		"unset":    nil,
		"missing":  func(t *testing.T, dir string) { os.RemoveAll(dir) },
		"mode 755": func(t *testing.T, dir string) { mkdirMode(t, dir, 0o755) },
		"mode 770": func(t *testing.T, dir string) { mkdirMode(t, dir, 0o770) },
		"file": func(t *testing.T, dir string) {
			os.RemoveAll(dir)
			os.WriteFile(dir, nil, 0o700)
		},
		"symlink": func(t *testing.T, dir string) {
			os.Rename(dir, dir+".real")
			if err := os.Symlink(dir+".real", dir); err != nil {
				t.Fatal(err)
			}
		},
	}
	wantDir := func(t *testing.T, s *PageStore, want string) {
		t.Helper()
		p, err := s.write("x")
		if err != nil || filepath.Dir(p) != want {
			t.Fatalf("wrote %q, %v; want in %q", p, err, want)
		}
		mustMode(t, want, 0o700)
		mustMode(t, p, 0o600)
	}
	for name, spoil := range unusable {
		t.Run(name, func(t *testing.T) {
			r := testRoots(t)
			if spoil == nil {
				r.xdgRuntime = "relative/dir"
			} else {
				spoil(t, r.xdgRuntime)
			}
			s := newPageStore(r)
			wantDir(t, s, filepath.Join(r.runUser, s.runtimeSub()))

			if spoil == nil {
				r.runUser = ""
			} else {
				spoil(t, r.runUser)
			}
			s = newPageStore(r)
			_, html := s.cacheDirs()
			wantDir(t, s, html)
			mustMode(t, filepath.Dir(html), 0o700)
		})
	}
}

// An existing <cache>/thundergopher that others can read is used as it is; the
// html folder inside is still 0700.
func TestPageCacheSharedParent(t *testing.T) {
	r := testRoots(t)
	r.xdgRuntime, r.runUser = "", ""
	s := newPageStore(r)
	app, html := s.cacheDirs()
	mkdirMode(t, app, 0o755)
	p, err := s.write("x")
	if err != nil || filepath.Dir(p) != html {
		t.Fatal(p, err)
	}
	mustMode(t, app, 0o755)
	mustMode(t, html, 0o700)
}

// With nothing private, nothing is written, least of all in a temp directory.
func TestPageNoPrivateLocation(t *testing.T) {
	cases := map[string]func(t *testing.T, s *PageStore){
		"nothing set": func(t *testing.T, s *PageStore) { s.roots.userCache = "" },
		"cache is shared": func(t *testing.T, s *PageStore) {
			mkdirMode(t, s.roots.userCache, 0o777|os.ModeSticky)
		},
		"all foreign": func(t *testing.T, s *PageStore) {
			mkdirMode(t, s.roots.userCache, 0o700)
			s.uid++
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			r := testRoots(t)
			t.Setenv("TMPDIR", r.temps[0])
			s := newPageStore(r)
			s.roots.xdgRuntime, s.roots.runUser = "", ""
			if name == "all foreign" {
				s.roots.xdgRuntime, s.roots.runUser = r.xdgRuntime, r.runUser
			}
			spoil(t, s)
			if p, err := s.write("x"); !errors.Is(err, errNoPageDir) {
				t.Fatalf("wrote %q, %v", p, err)
			}
			filepath.WalkDir(filepath.Dir(r.temps[0]), func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					t.Errorf("file written: %s", p)
				}
				return nil
			})
		})
	}
}

func TestPageDefaultRoots(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/some/runtime")
	t.Setenv("XDG_CACHE_HOME", "/some/cache")
	t.Setenv("TMPDIR", "/some/tmp")
	r := NewPageStore().roots
	if r.xdgRuntime != "/some/runtime" || r.userCache != "/some/cache" ||
		r.runUser != "/run/user/"+strconv.Itoa(os.Getuid()) || !slices.Equal(r.temps, []string{"/some/tmp", "/tmp"}) {
		t.Fatalf("%+v", r)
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
		"open mode": func(t *testing.T, dir string) { mkdirMode(t, dir, 0o755) },
		"file":      func(t *testing.T, dir string) { os.WriteFile(dir, nil, 0o700) },
	}
	where := map[string]func(t *testing.T, s *PageStore) (planted string){
		"runtime folder": func(t *testing.T, s *PageStore) string { return xdgDir(s) },
		"cache folder": func(t *testing.T, s *PageStore) string {
			s.roots.xdgRuntime, s.roots.runUser = "", ""
			app, html := s.cacheDirs()
			mkdirMode(t, app, 0o700)
			return html
		},
	}
	for place, at := range where {
		for name, plant := range cases {
			t.Run(place+" "+name, func(t *testing.T) {
				s := testStore(t)
				dir := at(t, s)
				plant(t, dir)
				before, _ := os.Lstat(dir)
				if p, err := s.write("x"); !errors.Is(err, errPageDir) {
					t.Fatalf("wrote %q, %v", p, err)
				}
				after, _ := os.Lstat(dir)
				if before.Mode() != after.Mode() {
					t.Fatal("the planted entry was changed")
				}
				if e, _ := os.ReadDir(dir); len(e) != 0 {
					t.Fatal("something was written")
				}
			})
		}
	}
	// <cache>/thundergopher as a symlink or writable by others.
	for name, plant := range map[string]func(t *testing.T, dir string){
		"symlink":  cases["symlink"],
		"writable": func(t *testing.T, dir string) { mkdirMode(t, dir, 0o777) },
	} {
		t.Run("cache parent "+name, func(t *testing.T) {
			s := testStore(t)
			s.roots.xdgRuntime, s.roots.runUser = "", ""
			app, _ := s.cacheDirs()
			mkdirMode(t, s.roots.userCache, 0o700)
			plant(t, app)
			if p, err := s.write("x"); !errors.Is(err, errPageDir) {
				t.Fatalf("wrote %q, %v", p, err)
			}
			if e, _ := os.ReadDir(app); len(e) != 0 {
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

func plantPage(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestPageCleanup(t *testing.T) {
	s := testStore(t)
	mine, err := s.write("x")
	if err != nil {
		t.Fatal(err)
	}
	init, ok := procStat(1)
	if !ok {
		t.Skip("cannot read /proc/1/stat")
	}
	dir := xdgDir(s)
	dead := plantPage(t, dir, "p999999999-5-1.html") // above the kernel's pid limit
	reused := plantPage(t, dir, "p1-"+init.start+"9-1.html")
	other := plantPage(t, dir, "p1-"+init.start+"-1.html") // pid 1 is always running
	oldDead := plantPage(t, dir, "p999999999-1.html")
	oldReused := plantPage(t, dir, "p1-1.html") // pid 1 is not this app
	unrelated := plantPage(t, dir, "notes.txt")

	// Startup: leftovers go, a running instance keeps its page.
	s.Sweep()
	for _, p := range []string{mine, dead, reused, oldDead, oldReused} {
		if exists(p) {
			t.Errorf("startup sweep kept %s", filepath.Base(p))
		}
	}
	if !exists(other) || !exists(unrelated) {
		t.Fatal("startup sweep removed too much")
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

// The startup sweep covers every folder any build may have used, and only
// folders that pass the checks.
func TestPageSweepEveryLocation(t *testing.T) {
	const old, cur = "p999999999-1.html", "p999999999-5-1.html"
	s := testStore(t)
	sub := s.runtimeSub()
	app, cache := s.cacheDirs()
	mkdirMode(t, app, 0o755)
	dirs := []string{filepath.Join(s.roots.xdgRuntime, sub), filepath.Join(s.roots.runUser, sub),
		cache, filepath.Join(s.roots.temps[0], sub)}
	var planted []string
	for _, d := range dirs {
		mkdirMode(t, d, 0o700)
		planted = append(planted, plantPage(t, d, old), plantPage(t, d, cur))
	}
	s.Sweep()
	for _, p := range planted {
		if exists(p) {
			t.Errorf("kept %s", p)
		}
	}

	// A temp folder that is open, or a symlink, is left alone.
	temp := dirs[len(dirs)-1]
	open := plantPage(t, temp, old)
	mkdirMode(t, temp, 0o755)
	s.Sweep()
	if !exists(open) {
		t.Error("swept an open folder")
	}
	mkdirMode(t, temp, 0o700)
	if err := os.Rename(temp, temp+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(temp+".real", temp); err != nil {
		t.Fatal(err)
	}
	s.Sweep()
	if !exists(open) {
		t.Error("swept through a symlink")
	}
}

func TestParseProcStat(t *testing.T) {
	const tail = " S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 424242 20 21\n"
	p, ok := parseProcStat("77 (a) b (c d)" + tail)
	if !ok || p.comm != "a) b (c d" || p.start != "424242" {
		t.Fatalf("%+v %v", p, ok)
	}
	for _, bad := range []string{"", "77 x S", "77 (x) S 1", "77 (x) Z" + tail[2:]} {
		if _, ok := parseProcStat(bad); ok {
			t.Errorf("accepted %q", bad)
		}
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
	if _, err := os.Lstat(xdgDir(h.store)); err == nil || len(h.pages.opened()) != 0 {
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
