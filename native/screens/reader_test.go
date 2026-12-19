package screens

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/theme"
)

// bodyHarness drives the message body alone, at the origin, through a real
// input.Router.
type bodyHarness struct {
	t    *testing.T
	a    *App
	r    input.Router
	ops  op.Ops
	now  time.Time
	w, h int
}

func newBody(t *testing.T, w, h int, text string) *bodyHarness {
	a := newTestApp(t, demoNoLatency())
	a.Env.Th = theme.Default()
	a.msg = newMessageView(&mail.Message{Text: text})
	a.reader.reset()
	b := &bodyHarness{t: t, a: a, w: w, h: h, now: time.Unix(1000, 0)}
	b.frame()
	b.frame()
	return b
}

func (b *bodyHarness) frame() {
	b.ops.Reset()
	b.now = b.now.Add(40 * time.Millisecond)
	gtx := layout.Context{Ops: &b.ops, Now: b.now, Source: b.r.Source(),
		Constraints: layout.Exact(image.Pt(b.w, b.h)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	b.a.layoutBody(gtx, b.w, b.h)
	b.r.Frame(&b.ops)
}

func (b *bodyHarness) mouse(k pointer.Kind, x, y int, mods key.Modifiers) {
	e := pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(y)), Modifiers: mods,
		Time: time.Duration(b.now.UnixNano())}
	if k != pointer.Release {
		e.Buttons = pointer.ButtonPrimary
	}
	b.r.Queue(e)
	b.frame()
}

func (b *bodyHarness) drag(x0, y0, x1, y1 int) {
	b.now = b.now.Add(time.Second) // not a double click
	b.mouse(pointer.Press, x0, y0, 0)
	b.mouse(pointer.Move, x1, y1, 0)
	b.mouse(pointer.Release, x1, y1, 0)
	b.frame()
}

func (b *bodyHarness) press(name key.Name) {
	b.r.Queue(key.Event{Name: name, Modifiers: key.ModShortcut, State: key.Press})
	b.frame()
	b.frame()
}

func (b *bodyHarness) copy() string {
	b.press("C")
	_, data, ok := b.r.WriteClipboard()
	if !ok {
		return ""
	}
	return string(data)
}

// rowY is the middle of visual line n, for bodies without wrapping.
func (b *bodyHarness) rowY(n int) int {
	lh := b.a.reader.rows[0].height / strings.Count(b.a.msg.blocks[b.a.reader.rows[0].chunk].text+"\n", "\n")
	return n*lh + lh/2
}

func numbered(n int) string {
	var l []string
	for i := range n {
		l = append(l, fmt.Sprintf("line %03d", i))
	}
	return strings.Join(l, "\n")
}

func TestSelectionCrossesChunks(t *testing.T) {
	body := numbered(60)
	b := newBody(t, 600, 2000, body)
	if len(b.a.msg.blocks) != 3 {
		t.Fatalf("%d chunks", len(b.a.msg.blocks))
	}
	b.drag(1, b.rowY(0), 590, b.rowY(59))
	if got := b.copy(); got != body {
		t.Fatalf("copied %d lines: %q", strings.Count(got, "\n")+1, got)
	}
	// Backwards, across one boundary.
	b.drag(590, b.rowY(30), 1, b.rowY(20))
	want := strings.Join(strings.Split(body, "\n")[20:31], "\n")
	if got := b.copy(); got != want {
		t.Fatalf("backwards: %q", got)
	}
	// Part of a line: the monospace cell tells the column.
	cell := int(b.a.reader.glyphs[0].g.Advance.Round())
	b.drag(5*cell, b.rowY(1), 7*cell, b.rowY(1))
	if got := b.copy(); got != "00" {
		t.Fatalf("columns: %q", got)
	}
	// Ctrl+A takes the whole body.
	b.press("A")
	if got := b.copy(); got != body {
		t.Fatalf("select all: %d bytes", len(got))
	}
}

func TestSelectionWordLineAndShiftClick(t *testing.T) {
	b := newBody(t, 600, 800, "alpha beta gamma\nsecond line\nthird")
	cell := int(b.a.reader.glyphs[0].g.Advance.Round())
	click := func(x, y int, mods key.Modifiers) {
		b.mouse(pointer.Press, x, y, mods)
		b.mouse(pointer.Release, x, y, mods)
		b.frame()
	}
	b.now = b.now.Add(time.Second)
	click(7*cell, b.rowY(0), 0)
	click(7*cell, b.rowY(0), 0)
	if got := b.copy(); got != "beta" {
		t.Fatalf("double click: %q", got)
	}
	b.now = b.now.Add(time.Second)
	click(7*cell, b.rowY(0), 0)
	click(7*cell, b.rowY(0), 0)
	click(7*cell, b.rowY(0), 0)
	if got := b.copy(); got != "alpha beta gamma" {
		t.Fatalf("triple click: %q", got)
	}
	b.now = b.now.Add(time.Second)
	click(1, b.rowY(1), 0)
	click(599, b.rowY(2), key.ModShift)
	if got := b.copy(); got != "second line\nthird" {
		t.Fatalf("shift click: %q", got)
	}
}

func TestSelectionWrappedAndRightToLeft(t *testing.T) {
	long := strings.Repeat("word ", 80)
	b := newBody(t, 300, 800, long+"\nnext")
	b.drag(0, 2, 299, 799)
	if got := b.copy(); got != long+"\nnext" {
		t.Fatalf("wrapped: %q", got)
	}
	// Hebrew runs right to left: the left edge of the line is its end.
	rtl := "\u05d0\u05d1\u05d2\u05d3"
	b = newBody(t, 600, 400, rtl+"\nx")
	g := b.a.reader.glyphs
	g.spans(0, 1, func(first textSpan) {
		g.spans(3, 4, func(last textSpan) {
			if first.bounds.Min.X <= last.bounds.Min.X {
				t.Errorf("first rune at %v, last at %v", first.bounds, last.bounds)
			}
		})
		// Drag over the first letter only (the rightmost).
		b.drag(first.bounds.Max.X-1, b.rowY(0), first.bounds.Min.X+1, b.rowY(0))
	})
	if got := b.copy(); got != "\u05d0" {
		t.Fatalf("rtl: %q", got)
	}
}

func TestSelectionSkipsCollapsedQuote(t *testing.T) {
	b := newBody(t, 600, 800, "before\n> 1\n> 2\n> 3\n> 4\nafter")
	b.drag(1, 2, 599, 799)
	if got := b.copy(); got != "before\nafter" {
		t.Fatalf("collapsed: %q", got)
	}
	b.a.reader.expanded = map[int]bool{1: true}
	b.frame()
	if got := b.copy(); got != b.a.msg.Body {
		t.Fatalf("expanded: %q", got)
	}
}

// Dragging past the bottom scrolls and keeps selecting, past a screenful.
func TestSelectionAutoScroll(t *testing.T) {
	body := numbered(300)
	b := newBody(t, 600, 300, body)
	b.mouse(pointer.Press, 1, 2, 0)
	b.mouse(pointer.Move, 590, 380, 0)
	for range 400 {
		b.frame() // the pointer stays still
	}
	b.mouse(pointer.Release, 590, 380, 0)
	b.frame()
	if b.a.reader.list.Position.First == 0 {
		t.Fatal("did not scroll")
	}
	if got := b.copy(); got != body {
		t.Fatalf("copied %d of 300 lines", strings.Count(got, "\n")+1)
	}
}

func TestNewMessageClearsSelection(t *testing.T) {
	b := newBody(t, 600, 400, numbered(5))
	b.press("A") // not focused yet: nothing
	b.drag(1, 2, 590, 100)
	b.a.reader.reset()
	b.frame()
	if got := b.copy(); got != "" {
		t.Fatalf("selection survived: %q", got)
	}
}

// ---- the link confirm bar ----

// appHarness lays out the whole app through a real input.Router.
type appHarness struct {
	a    *App
	r    input.Router
	ops  op.Ops
	w, h int
}

func (h *appHarness) frame() {
	h.ops.Reset()
	gtx := layout.Context{Ops: &h.ops, Now: time.Now(), Source: h.r.Source(),
		Constraints: layout.Exact(image.Pt(h.w, h.h)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	h.a.Layout(gtx)
	h.r.Frame(&h.ops)
}

const testLink = "https://example.org/a/very/long/path?with=a&query=that-goes-on&and=on&and=on&and=on&until=it-wraps-over-several-lines-of-the-window-and-more-and-more-and-more"

func newLinkApp(t *testing.T, w, h int) (*appHarness, *fakeOpener) {
	a := newTestApp(t, demoNoLatency())
	fo := newFakeOpener()
	a.reader.opener = fo
	if err := a.Prepare("message"); err != nil {
		t.Fatal(err)
	}
	ah := &appHarness{a: a, w: w, h: h}
	ah.frame()
	ah.frame()
	return ah, fo
}

func TestLinkBarShrinksPanelsAndEscapeCancels(t *testing.T) {
	h, fo := newLinkApp(t, 1000, 700)
	before := h.a.readerH
	h.a.askLink(testLink)
	h.frame()
	h.frame()
	if h.a.readerH >= before {
		t.Fatalf("reader %d -> %d: the panels must shrink for the bar", before, h.a.readerH)
	}
	h.r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	h.frame()
	h.frame()
	if h.a.reader.confirmURL != "" || h.a.readerH != before {
		t.Fatalf("escape: %q, reader %d want %d", h.a.reader.confirmURL, h.a.readerH, before)
	}
	if len(fo.calls()) != 0 {
		t.Fatal("opened")
	}
}

// Clicking across the bottom of the window finds the two buttons; only "open
// in browser" may reach the opener.
func TestLinkBarButtons(t *testing.T) {
	h, fo := newLinkApp(t, 1000, 700)
	opened, cancelled := false, false
	for y := 690; y > 500 && !(opened && cancelled); y -= 8 {
		for x := 990; x > 500 && !(opened && cancelled); x -= 20 {
			h.a.askLink(testLink)
			h.frame()
			n := len(fo.calls())
			p := f32.Pt(float32(x), float32(y))
			h.r.Queue(pointer.Event{Kind: pointer.Press, Position: p, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary},
				pointer.Event{Kind: pointer.Release, Position: p, Source: pointer.Mouse})
			h.frame()
			h.frame()
			if h.a.reader.confirmURL != "" {
				continue
			}
			select {
			case <-fo.ch:
				opened = true
			case <-time.After(50 * time.Millisecond):
				if len(fo.calls()) == n {
					cancelled = true
				}
			}
		}
	}
	if !opened || !cancelled {
		t.Fatalf("open found %v, cancel found %v", opened, cancelled)
	}
	for _, u := range fo.calls() {
		if u != testLink {
			t.Fatalf("opened %q", u)
		}
	}
}

func TestLinkBarClearedWhenReaderLeft(t *testing.T) {
	h, _ := newLinkApp(t, 1000, 700)
	for name, leave := range map[string]func(){
		"settings": func() { h.a.view = viewSettings },
		"compose":  func() { h.a.openCompose(nil) },
		"close":    func() { h.a.closeMessage() },
		"other":    func() { h.a.openItem(h.a.firstRow()) },
	} {
		h.a.view, h.a.compose = viewMail, nil
		if err := h.a.settle(time.Second); err != nil {
			t.Fatal(err)
		}
		if h.a.msg == nil {
			h.a.openItem(h.a.firstRow())
			if err := h.a.settle(time.Second); err != nil {
				t.Fatal(err)
			}
		}
		h.a.askLink(testLink)
		h.frame()
		if h.a.reader.confirmURL == "" {
			t.Fatalf("%s: no bar to start with", name)
		}
		leave()
		h.frame()
		if h.a.reader.confirmURL != "" {
			t.Errorf("%s: link still pending", name)
		}
	}
}

// The bar offers to open only when all of the address is on screen.
func TestLinkBarNeverOffersAHiddenAddress(t *testing.T) {
	a := newTestApp(t, demoNoLatency())
	a.Env.Th = theme.Default()
	a.askLink("https://example.org/" + strings.Repeat("x", 1500))
	var ops op.Ops
	bar := func(maxH int) int {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Min: image.Pt(600, 0), Max: image.Pt(600, maxH)}}
		return a.layoutLinkBar(gtx).Size.Y
	}
	full := bar(2000)
	if full < 200 {
		t.Fatalf("bar %d high: the address was not wrapped in full", full)
	}
	if small := bar(120); small > 120 {
		t.Fatalf("small window: bar %d high", small)
	}
}

// A selection drag that starts on a link selects; it does not ask to open it.
func TestDragFromLinkDoesNotAskToOpen(t *testing.T) {
	b := newBody(t, 600, 400, "https://example.org/a-long-enough-link\nnext line")
	b.drag(5, b.rowY(0), 500, b.rowY(1))
	if b.a.reader.confirmURL != "" {
		t.Fatalf("asked to open %q", b.a.reader.confirmURL)
	}
	if got := b.copy(); !strings.HasSuffix(got, "next line") {
		t.Fatalf("copied %q", got)
	}
	b.now = b.now.Add(time.Second)
	b.mouse(pointer.Press, 5, b.rowY(0), 0)
	b.mouse(pointer.Release, 5, b.rowY(0), 0)
	if b.a.reader.confirmURL == "" {
		t.Fatal("a plain click must still ask")
	}
}
