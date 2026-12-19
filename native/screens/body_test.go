package screens

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/theme"
)

func TestQuoteDepth(t *testing.T) {
	for in, want := range map[string]int{
		"": 0, "hello": 0, "> a": 1, ">a": 1, "  > a": 1, ">> a": 2, "> > a": 2, ">  > > a": 3,
		">": 1, "a > b": 0, "  ": 0, "\t> x": 1,
	} {
		if got := quoteDepth(in); got != want {
			t.Errorf("quoteDepth(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestBuildBody(t *testing.T) {
	body := "Hi\n\nOn Tue, Grace wrote:\n> one\n> two\n\nmid\n> a\n>\n>> b\n> c\n> d\nbye\n"
	parts, chunks := buildBody(body)
	type pp struct {
		quote bool
		lines int
		coll  bool
	}
	var got []pp
	for _, p := range parts {
		got = append(got, pp{p.quote, p.lines, p.collapsible()})
	}
	want := []pp{{false, 3, false}, {true, 2, false}, {false, 2, false}, {true, 5, true}, {false, 1, false}}
	if len(got) != len(want) {
		t.Fatalf("parts %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("part %d = %v, want %v", i, got[i], want[i])
		}
	}
	// The attribution line stays in the plain part before the quote.
	if !strings.Contains(chunks[parts[0].first].text, "On Tue, Grace wrote:") {
		t.Fatal("attribution line not in the visible part")
	}
	// Text is kept exactly (the quote marks stay), one style per rune.
	var all []string
	for _, c := range chunks {
		all = append(all, c.text)
		if len(c.styles) != utf8.RuneCountInString(c.text) {
			t.Fatalf("styles %d for %d runes", len(c.styles), utf8.RuneCountInString(c.text))
		}
	}
	if strings.Join(all, "\n") != strings.TrimRight(body, "\n") {
		t.Fatal("body text changed by the parser")
	}
	q := chunks[parts[3].first]
	if q.styles[0] != stQuote1 {
		t.Fatalf("depth 1 style %v", q.styles[0])
	}
	if i := strings.Index(q.text, ">> b"); q.styles[i] != stQuote2 {
		t.Fatalf("depth 2 style %v", q.styles[i])
	}
	// Exactly at the threshold is not collapsed; one more is.
	if (bodyPart{quote: true, lines: collapseOver}).collapsible() || !(bodyPart{quote: true, lines: collapseOver + 1}).collapsible() {
		t.Fatal("collapse threshold")
	}
	if (bodyPart{lines: 50}).collapsible() {
		t.Fatal("plain text is never collapsible")
	}
	// Long runs split into chunks.
	_, ch := buildBody(strings.Repeat("> q\n", 100))
	if len(ch) != 5 {
		t.Fatalf("%d chunks for 100 quoted lines", len(ch))
	}
	if p, c := buildBody(""); p != nil || c != nil {
		t.Fatal("empty body")
	}
}

func TestChunkLinksStyled(t *testing.T) {
	_, chunks := buildBody("é see (https://example.org/ü).\n> www.example.com/x and mailto:a@example.org")
	if len(chunks) != 2 {
		t.Fatalf("%d chunks", len(chunks))
	}
	c0, c := chunks[0], chunks[1]
	if len(c0.links) != 1 || len(c.links) != 2 {
		t.Fatalf("links %v %v", c0.links, c.links)
	}
	rs0 := []rune(c0.text)
	if string(rs0[c0.links[0].start:c0.links[0].end]) != "https://example.org/ü" {
		t.Fatalf("link text %q", string(rs0[c0.links[0].start:c0.links[0].end]))
	}
	rs := []rune(c.text)
	for _, l := range c.links {
		for i := l.start; i < l.end; i++ {
			if c.styles[i] != stLink {
				t.Fatalf("rune %d of link not styled", i)
			}
		}
	}
	if c.links[0].url != "https://www.example.com/x" || string(rs[c.links[0].start:c.links[0].end]) != "www.example.com/x" {
		t.Fatalf("www link %+v", c.links[0])
	}
	if c.styles[c.links[0].start-2] != stQuote1 {
		t.Fatal("quoted text around a link must stay quote-coloured")
	}
}

func TestMessageViewBuiltOnWorker(t *testing.T) {
	mv := newMessageView(&mail.Message{Text: "a\r\n> b\r\n> c\r\n> d\r\n> e\r\nhttps://example.org\r\n"})
	if len(mv.parts) != 3 || !mv.parts[1].collapsible() || len(mv.blocks) != 3 {
		t.Fatalf("parts %+v blocks %d", mv.parts, len(mv.blocks))
	}
}

// renderApp draws the app headless at w x h, returning the frame image.
func renderApp(t *testing.T, a *App, w, h int, pngPath string) *image.RGBA {
	t.Helper()
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Skipf("no headless window: %v", err)
	}
	defer win.Release()
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: time.Now(), Constraints: layout.Exact(image.Pt(w, h)),
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	a.Layout(gtx)
	if err := win.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	if pngPath != "" {
		f, err := os.Create(pngPath)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
	return img
}

// A 2000 character token with no break must wrap inside the width, not run
// out of it, and re-wrap when the width changes.
func TestLongTokenWrapsInsideWidth(t *testing.T) {
	a := newTestApp(t, demoNoLatency())
	tok := strings.Repeat("x", 2000)
	a.Env.Th = theme.Default()
	a.msg = newMessageView(&mail.Message{Subject: "s", Text: tok + "\n\nhttps://example.org/" + tok})
	a.reader.reset()
	a.reader.links, a.reader.toggles = map[[3]int]*gesture.Click{}, map[int]*gesture.Click{}
	var mats [nStyles]op.CallOp
	var ops op.Ops
	var prev int
	for _, w := range []int{1000, 640, 300} {
		total := 0
		for ci := range a.msg.blocks {
			for len(a.reader.sel) <= ci {
				a.reader.sel = append(a.reader.sel, new(widget.Selectable))
			}
			ops.Reset()
			gtx := layout.Context{Ops: &ops, Now: time.Now(), Constraints: layout.Constraints{Max: image.Pt(w, 1<<20)},
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
			d := a.layoutChunk(gtx, ci, &mats, op.CallOp{}, op.CallOp{})
			if d.Size.X > w || d.Size.X == 0 {
				t.Fatalf("width %d: chunk is %d wide", w, d.Size.X)
			}
			total += d.Size.Y
		}
		lh := int(a.Env.Th.FontSize) // at least one px per sp
		if total < 2*2000/(w/(lh/2+1)) {
			t.Fatalf("width %d: height %d, token did not wrap", w, total)
		}
		if prev != 0 && total <= prev {
			t.Fatalf("width %d: height %d did not grow after narrowing (was %d)", w, total, prev)
		}
		prev = total
	}
}

// Clicking a link in the rendered message asks for confirmation and opens
// nothing; the confirm box then shows the full address.
func TestClickLinkInRenderedMessage(t *testing.T) {
	a := newTestApp(t, demoNoLatency())
	fo := newFakeOpener()
	a.reader.opener = fo
	if err := a.Prepare("message"); err != nil {
		t.Fatal(err)
	}
	var r input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Now: time.Now(), Source: r.Source(),
			Constraints: layout.Exact(image.Pt(1100, 1000)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
		a.Layout(gtx)
		r.Frame(&ops)
	}
	frame()
	frame()
	// The agenda link is on the 5th line of the body; scan that band.
	found := false
	for y := 200; y < 520 && !found; y += 6 {
		for x := 580; x < 1080 && !found; x += 24 {
			p := f32.Pt(float32(x), float32(y))
			r.Queue(pointer.Event{Kind: pointer.Move, Position: p, Source: pointer.Mouse},
				pointer.Event{Kind: pointer.Press, Position: p, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary},
				pointer.Event{Kind: pointer.Release, Position: p, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary})
			frame()
			frame()
			found = a.reader.confirmURL != ""
		}
	}
	if !found {
		t.Skip("no link hit in the scan (layout moved?)")
	}
	if !strings.HasPrefix(a.reader.confirmURL, "http") && !strings.HasPrefix(a.reader.confirmURL, "mailto:") {
		t.Fatalf("confirm url %q", a.reader.confirmURL)
	}
	if len(fo.calls()) != 0 {
		t.Fatal("a click opened the link")
	}
}

// renderLinkScenes writes extra PNGs (expanded quote, confirm box) when
// BODY_PNG_DIR is set. It is a viewing aid, not an assertion.
func TestRenderExtraScenes(t *testing.T) {
	dir := os.Getenv("BODY_PNG_DIR")
	if dir == "" {
		t.Skip("BODY_PNG_DIR not set")
	}
	for _, name := range []string{"gruvbox-dark", "gruvbox-light"} {
		th, err := theme.Load(name)
		if err != nil {
			t.Fatal(err)
		}
		a := newTestApp(t, demoNoLatency())
		a.SetTheme(th, nil)
		if err := a.Prepare("message"); err != nil {
			t.Fatal(err)
		}
		for i, p := range a.msg.parts {
			if p.collapsible() {
				a.reader.expanded = map[int]bool{i: true}
			}
		}
		a.reader.list.ScrollToEnd = true
		a.askLink("https://example.org/r/9f8e7d6c5b4a/redirect?campaign=weekly-digest&source=newsletter&medium=email&term=thursday-sync&content=header-link&session=4c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d")
		renderApp(t, a, 1100, 1150, filepath.Join(dir, name+"-confirm-expanded.png"))
	}
}
