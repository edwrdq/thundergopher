package screens

import (
	"go/parser"
	"go/token"
	"image"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/htmlmail"
)

// newsletter opens the demo's newsletter, which is HTML only.
func (h *composeHarness) newsletter() {
	h.t.Helper()
	a := h.a
	h.settleAll()
	h.frame()
	for i, it := range a.items {
		if !it.Divider && a.mails[it.Index].UID == demoNewsletterUID {
			a.list.SetCursor(i)
			a.openItem(i)
			h.settleAll()
			h.frame()
			if a.msg == nil || a.msg.html == "" {
				h.t.Fatal("newsletter did not open")
			}
			return
		}
	}
	h.t.Fatal("no newsletter in the demo")
}

// showHTML puts html on screen in the HTML view.
func (h *composeHarness) showHTML(html string) {
	h.t.Helper()
	h.a.msg = newMessageView(&mail.Message{Subject: "s", Text: "the plain text", RawHTML: html})
	h.a.msg.acct, h.a.msg.folder = h.a.active, inboxName
	h.a.reader.reset()
	h.a.sel.ok = true
	h.frame()
	h.keys("H")
	h.wait(func() bool { return !h.a.reader.html.loading })
	h.frame()
}

func TestHTMLViewToggle(t *testing.T) {
	h := newHTMLHarness(t)
	a, v := h.a, &h.a.reader.html
	h.keys("H")
	if a.status != "E: no message open" || v.on {
		t.Fatalf("without a message: %q", a.status)
	}
	h.open(false)
	h.keys("H")
	if v.on || a.status != "this message has no HTML part" {
		t.Fatalf("a message without HTML: %q", a.status)
	}
	h.open(true)
	if v.on || v.page != nil {
		t.Fatal("plain text must be the default")
	}
	h.keys("H")
	h.settleAll()
	h.frame()
	if !v.shown() || v.doc == nil {
		t.Fatal("H did not show the HTML")
	}
	h.keys("H")
	if v.on || v.page != nil || v.doc != nil || v.images != nil {
		t.Fatal("the second H must go back to plain text and free the page")
	}
	// Every other message starts as plain text again.
	h.keys("H")
	h.settleAll()
	h.open(true)
	if v.on || v.page != nil {
		t.Fatal("opening a message must start with plain text")
	}
	h.keys("H")
	h.settleAll()
	a.closeMessage()
	if v.on || v.page != nil {
		t.Fatal("closing the message must free the page")
	}
	h.untouched("the HTML view")
}

// The window is woken when the page is there and when a picture is, and drawing
// asks for no more frames by itself.
func TestHTMLViewWakes(t *testing.T) {
	h := newComposeHarness(t)
	woken := make(chan struct{}, 100)
	h.newsletter()
	h.a.SetInvalidate(func() { woken <- struct{}{} })
	next := func(what string) {
		t.Helper()
		select {
		case <-woken:
		case <-time.After(5 * time.Second):
			t.Fatalf("not woken for %s", what)
		}
		h.a.drain()
		h.r.WakeupTime() // reading it clears it
		h.frame()
	}
	h.keys("H")
	next("the page")
	v := &h.a.reader.html
	for v.doc == nil || v.images.Bytes() == 0 {
		next("the picture")
	}
	h.frame()
	if at, ok := h.r.WakeupTime(); ok {
		t.Errorf("asks for another frame, at %v", at)
	}
}

func TestHTMLViewKeys(t *testing.T) {
	h := newComposeHarness(t)
	h.showHTML(strings.Repeat("<p>paragraph</p>", 300))
	v := &h.a.reader.html
	end := v.pixels() - v.height
	if !v.shown() || end < 1000 {
		t.Fatalf("shown %v, %d px to scroll", v.shown(), end)
	}
	press := func(n key.Name, m key.Modifiers) int { h.combo(n, m); return v.top }
	// No click first: the view has the keyboard.
	if at := press(key.NameDownArrow, 0); at <= 0 {
		t.Errorf("down: %d", at)
	}
	if at := press(key.NameUpArrow, 0); at != 0 {
		t.Errorf("up: %d", at)
	}
	page := press(key.NamePageDown, 0)
	if page < v.height/2 || page > v.height {
		t.Errorf("page down: %d of %d", page, v.height)
	}
	if at := press(key.NameSpace, 0); at != 2*page {
		t.Errorf("space: %d", at)
	}
	press(key.NameSpace, key.ModShift)
	if at := press(key.NamePageUp, 0); at != 0 {
		t.Errorf("page up: %d", at)
	}
	if at := press(key.NameEnd, 0); at != end {
		t.Errorf("end: %d, want %d", at, end)
	}
	if at := press(key.NameHome, 0); at != 0 {
		t.Errorf("home: %d", at)
	}
	if at := press("D", key.ModCtrl); at < v.height/3 || at > v.height*2/3 {
		t.Errorf("ctrl-d: %d of %d", at, v.height)
	}
	if at := press("U", key.ModCtrl); at != 0 {
		t.Errorf("ctrl-u: %d", at)
	}
	// The list's keys still reach the list.
	c := h.a.cursorMail()
	h.keys("j")
	if h.a.cursorMail() != c+1 {
		t.Error("j did not move the list")
	}
}

// Links open nothing: a click asks first, with the whole address, and only for
// http, https and mailto.
func TestHTMLViewLinks(t *testing.T) {
	const u = "https://example.org/a?b=1"
	for _, tc := range []struct{ href, want string }{
		{u, u},
		{"mailto:someone@example.org", "mailto:someone@example.org"},
		{"javascript:alert(1)", ""},
		{"file:///etc/passwd", ""},
		{"data:text/html,x", ""},
		{"ftp://example.org/x", ""},
	} {
		h := newComposeHarness(t)
		fo := newFakeOpener()
		h.a.reader.opener = fo
		h.showHTML(`<a href="` + tc.href + `" style="display:block;height:4000px;background:#eee">all of it</a>`)
		// The middle of the reader panel.
		for x := 1200; x > 700 && h.a.reader.confirmURL == ""; x -= 60 {
			h.click(image.Pt(x, 500))
		}
		if got := h.a.reader.confirmURL; got != tc.want {
			t.Errorf("%s: asks for %q, want %q", tc.href, got, tc.want)
		}
		time.Sleep(5 * time.Millisecond)
		if len(fo.calls()) != 0 {
			t.Errorf("%s: opened without asking", tc.href)
		}
	}
}

// HTML the parser refuses is shown as plain text, with a note.
func TestHTMLViewRefused(t *testing.T) {
	h := newComposeHarness(t)
	for _, c := range []struct{ html, why string }{
		{strings.Repeat("<div>", 5000) + "x", "nested"},
		{"<p>" + strings.Repeat("word ", 400_000), "too long"},
	} {
		h.showHTML(c.html)
		if h.a.reader.html.on || !h.a.statusErr || !strings.Contains(h.a.status, "plain text") || !strings.Contains(h.a.status, c.why) {
			t.Errorf("on %v, status %q, want %q", h.a.reader.html.on, h.a.status, c.why)
		}
		if len(h.a.msg.blocks) == 0 {
			t.Error("no plain text to show")
		}
	}
}

// Whatever the sanitizer lets through can be laid out and painted, and has no
// link it would not have.
func TestHTMLViewHostile(t *testing.T) {
	sh := fonts.NewShaperNoSystem()
	for _, body := range []string{
		hostileAll, "<style></style>" + escapedRefresh + hostileAll, "<plaintext>" + hostileAll,
		"<svg><style>" + hostileAll + "</style></svg>", "<style><!--</style>" + hostileAll,
		"<table>" + hostileAll + "<td rowspan=99999999 colspan=99999999>x</table>",
		`<table width="99999999999px" cellpadding="-5"><tr><td width="-1" style="padding:1e30px;line-height:1e-30">x</table>`,
		`<img src="data:image/png;base64,AAAA" width="1e9" height="1e9"><img src="data:image/svg+xml,<svg/>">`,
		`<a href="javascript:alert(1)">j</a><a href="//x.invalid">k</a>`,
	} {
		page, err := htmlmail.NewPage(cleanPage(body))
		if err != nil {
			t.Fatalf("%.60q: %v", body, err)
		}
		for _, w := range []float32{0, 1, 300, 900} {
			doc, err := page.Layout(sh, "DM Mono", w)
			if err != nil {
				t.Fatalf("%.60q: %v", body, err)
			}
			im := htmlmail.NewImages(page, func() {})
			var ops op.Ops
			doc.Paint(&ops, sh, im, image.Pt(900, 700), 0, 1)
			for im.Wait() {
				ops.Reset()
				doc.Paint(&ops, sh, im, image.Pt(900, 700), 0, 1)
			}
			for y := float32(0); y < min(doc.Height, 2000); y += 7 {
				for x := float32(0); x < min(w, 900); x += 11 {
					if u := doc.LinkAt(x, y); u != "" {
						if _, ok := absoluteLink(u); !ok {
							t.Fatalf("%.60q: link %q", body, u)
						}
					}
				}
			}
		}
	}
}

// The renderer cannot reach the network, a file or another program: it imports
// nothing that could.
func TestHTMLMailImports(t *testing.T) {
	ok := wordSet("bufio bytes cmp encoding/base64 encoding/binary errors image image/color image/draw image/gif image/jpeg image/png " +
		"io maps math slices strconv strings sync unicode unicode/utf8 " +
		"golang.org/x/image/colornames golang.org/x/image/draw golang.org/x/image/math/fixed golang.org/x/image/webp golang.org/x/net/html golang.org/x/net/html/atom " +
		"gioui.org/f32 gioui.org/font gioui.org/io/system gioui.org/op gioui.org/op/clip gioui.org/op/paint gioui.org/text")
	files, _ := filepath.Glob("../htmlmail/*.go")
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		p, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		seen++
		for _, im := range p.Imports {
			if path, _ := strconv.Unquote(im.Path.Value); !ok[path] {
				t.Errorf("%s imports %s", f, path)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no files")
	}
}
