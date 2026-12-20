package screens

import (
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/edwrdq/thundergopher/mail"
)

const (
	pgUp = key.NamePageUp
	pgDn = key.NamePageDown
)

// scrolled is how far the body is scrolled from the top, for a body of equal
// lines lh high with no quote toggles (24 lines a chunk).
func scrolled(b *bodyHarness, lh int) int {
	p := b.a.reader.list.Position
	return p.First*blockLines*lh + p.Offset
}

// lineStep is the distance between two baselines of the body.
func lineStep(t *testing.T, b *bodyHarness) int {
	t.Helper()
	_, g := shapeAt(b, 0)
	l := g.lines()
	return l[1].top - l[0].top
}

func TestArrowsAndPagesScroll(t *testing.T) {
	const n, h = 300, 300
	b := newBody(t, 600, h, numbered(n))
	lh := lineStep(t, b)
	size, _ := shapeAt(b, 0)
	last, _ := shapeAt(b, len(b.a.msg.blocks)-1)
	max := (len(b.a.msg.blocks)-1)*size.Y + last.Y - h
	b.at(0, 2)
	b.key(end, shift)
	sel := b.a.selectedText()
	if sel == "" {
		t.Fatal("nothing selected")
	}
	head, anchor := b.a.reader.sel.head, b.a.reader.sel.anchor
	want := func(what string, y int) {
		t.Helper()
		if got := scrolled(b, size.Y/blockLines); got != y {
			t.Fatalf("%s: scrolled %d, want %d (line %d)", what, got, y, lh)
		}
		if s := b.a.reader.sel; s.head != head || s.anchor != anchor || b.a.selectedText() != sel {
			t.Fatalf("%s: the selection changed: %+v %+v", what, s.anchor, s.head)
		}
		if !b.r.Source().Focused(&b.a.reader.sel) {
			t.Fatalf("%s: focus lost", what)
		}
	}
	b.key(up, 0)
	want("up at the top", 0)
	b.key(pgUp, 0)
	want("page up at the top", 0)
	b.key(down, 0)
	want("down", lh)
	b.key(down, 0)
	want("down again", 2*lh)
	b.key(up, 0)
	want("up", lh)
	b.key(pgDn, 0)
	want("page down", lh+h-lh)
	b.key(pgUp, 0)
	want("page up", lh)
	// Far down, over several chunks, and back.
	for i := range 12 {
		b.key(pgDn, 0)
		want("page "+itoa(i), lh+(i+1)*(h-lh))
	}
	for i := range 12 {
		b.key(pgUp, 0)
		want("page back "+itoa(i), lh+(11-i)*(h-lh))
	}
	b.key(up, 0)
	want("top", 0)
	// Clamped at the end.
	for range 40 {
		b.key(pgDn, 0)
	}
	want("end", max)
	b.key(down, 0)
	want("down at the end", max)
	b.key(up, 0)
	want("up from the end", max-lh)
	// Several keys before one frame add up, and stay clamped.
	for range 3 {
		b.r.Queue(key.Event{Name: up, State: key.Press})
	}
	b.frame()
	want("three at once", max-4*lh)
	for range 50 {
		b.r.Queue(key.Event{Name: pgDn, State: key.Press})
	}
	b.frame()
	want("fifty pages at once", max)
	// Shift+Down still extends from the caret, and brings it back.
	b.key(down, shift)
	b.headOnScreen("shift+down after scrolling")
	if got := b.a.reader.sel.head.rune; b.a.reader.sel.anchor != anchor || got <= head.rune {
		t.Fatalf("shift+down: %+v %+v", b.a.reader.sel.anchor, b.a.reader.sel.head)
	}
}

func TestScrollKeysWhenTheMessageFits(t *testing.T) {
	b := newBody(t, 600, 400, "one\ntwo\nthree")
	b.at(0, 1)
	for _, k := range []key.Name{down, up, pgDn, pgUp} {
		b.key(k, 0)
		b.frame()
		p := b.a.reader.list.Position
		if p.First != 0 || p.Offset != 0 {
			t.Fatalf("%s: %+v", k, p)
		}
		if row, ok := rowOf(b, 0); !ok || row.top != 0 {
			t.Fatalf("%s: row %+v", k, row)
		}
	}
	b.key(right, shift)
	b.want("caret unmoved", "n")
}

func TestScrollKeysWithCollapsedQuotes(t *testing.T) {
	quote := strings.TrimSuffix(strings.Repeat("> quoted\n", 30), "\n")
	body := numbered(20) + "\n" + quote + "\n" + numbered(20)
	b := newBody(t, 600, 200, body)
	b.at(0, 0)
	bottom := func(what string) {
		t.Helper()
		last := len(b.a.msg.blocks) - 1
		row, ok := rowOf(b, last)
		if !ok || row.top+row.height != b.h {
			t.Fatalf("%s: last row %+v %v, body %d", what, row, ok, b.h)
		}
	}
	for _, open := range []bool{false, true} {
		b.a.reader.expanded = map[int]bool{1: open}
		b.a.reader.list.Position.First, b.a.reader.list.Position.Offset = 0, 0
		b.frame()
		// Line by line over the toggle (and the quote, when open) to the end.
		for i := range 90 {
			b.key(down, 0)
			if i == 25 && b.a.reader.list.Position.First == 0 {
				t.Fatalf("open=%v: did not scroll past the first chunk: %+v", open, b.a.reader.list.Position)
			}
		}
		b.frame()
		bottom("down")
		for range 90 {
			b.key(up, 0)
		}
		if p := b.a.reader.list.Position; p.First != 0 || p.Offset != 0 {
			t.Fatalf("open=%v: up: %+v", open, p)
		}
		for range 30 {
			b.key(pgDn, 0)
		}
		bottom("page down")
		for range 30 {
			b.key(pgUp, 0)
		}
		if p := b.a.reader.list.Position; p.First != 0 || p.Offset != 0 {
			t.Fatalf("open=%v: page up: %+v", open, p)
		}
	}
}

func TestArrowsMoveTheCaret(t *testing.T) {
	b := newBody(t, 600, 400, "alpha  beta gamma\nnext one")
	s := &b.a.reader.sel
	check := func(what string, p bodyPos) {
		t.Helper()
		if s.head != p || s.anchor != p {
			t.Fatalf("%s: %+v %+v, want %+v", what, s.anchor, s.head, p)
		}
		b.want(what, "")
	}
	b.at(0, 3)
	b.key(right, 0)
	check("right", bodyPos{0, 4})
	b.key(left, 0)
	check("left", bodyPos{0, 3})
	b.key(right, word)
	check("word right", bodyPos{0, 5})
	b.key(right, word)
	check("two words", bodyPos{0, 11})
	b.key(left, word)
	check("word left", bodyPos{0, 7})
	b.key(right, shift)
	b.want("shift starts at the caret", "b")
	// A selection collapses at its moving end, which then moves, as in
	// widget.Selectable.
	b.key(right, shift|word)
	b.key(right, 0)
	check("collapse", bodyPos{0, 12})
	b.key(right, shift|word)
	b.key(left, 0)
	check("collapse left", bodyPos{0, 16})
	// Down keeps the caret, so Shift+arrows go on from it.
	b.key(down, 0)
	check("down leaves the caret", bodyPos{0, 16})
	// Sideways gives up the column of Shift+Up/Down.
	b.at(0, 9)
	b.key(down, shift)
	b.key(left, 0)
	if s.hasGoal {
		t.Fatal("goal column kept")
	}

	// A cluster is one step.
	b = newBody(t, 600, 400, "e\u0301\U0001F1EB\U0001F1F7z")
	b.at(0, 0)
	b.key(right, 0)
	if b.a.reader.sel.head.rune != 2 {
		t.Fatalf("over the accent: %+v", b.a.reader.sel.head)
	}
	b.key(right, 0)
	if b.a.reader.sel.head.rune != 4 {
		t.Fatalf("over the flag: %+v", b.a.reader.sel.head)
	}
}

func TestArrowsScrollTheCaretIntoViewAndSkipQuotes(t *testing.T) {
	b := newBody(t, 600, 200, numbered(100))
	b.at(0, 2)
	for range 5 {
		b.key(pgDn, 0)
	}
	if _, ok := rowOf(b, 0); ok {
		t.Fatal("the caret's chunk is still on screen")
	}
	b.key(right, 0)
	b.headOnScreen("right after scrolling away")
	for range 5 {
		b.key(pgDn, 0)
	}
	b.key(left, word)
	b.headOnScreen("word left after scrolling away")

	b = newBody(t, 600, 800, "before\n> 1\n> 2\n> 3\n> 4\nafter")
	last := len(b.a.msg.blocks) - 1
	b.at(0, 6)
	b.key(right, 0)
	if h := b.a.reader.sel.head; h != (bodyPos{last, 0}) {
		t.Fatalf("right over the folded quote: %+v", h)
	}
	b.key(left, 0)
	if h := b.a.reader.sel.head; h != (bodyPos{0, 6}) {
		t.Fatalf("left over the folded quote: %+v", h)
	}
}

// Modified Up, Down and pages are not taken.
func TestScrollKeysIgnoreModifiers(t *testing.T) {
	b := newBody(t, 600, 200, numbered(100))
	b.at(0, 2)
	for _, k := range []key.Name{down, pgDn} {
		b.key(k, ctrl)
		b.key(k, key.ModAlt)
	}
	b.key(pgDn, shift)
	if p := b.a.reader.list.Position; p.First != 0 || p.Offset != 0 {
		t.Fatalf("scrolled: %+v", p)
	}
}

func TestScrollKeysNeedBodyFocus(t *testing.T) {
	b := newBody(t, 600, 200, numbered(100))
	for _, k := range []key.Name{down, pgDn, right} {
		b.key(k, 0)
	}
	if p := b.a.reader.list.Position; p.First != 0 || p.Offset != 0 || b.a.reader.sel.head != (bodyPos{}) {
		t.Fatalf("moved without focus: %+v %+v", p, b.a.reader.sel.head)
	}
}

// In the whole app the mail list and the search field keep their own arrows,
// and the body keeps them while it has focus.
func TestArrowsBelongToTheFocusedWidget(t *testing.T) {
	h, _ := newLinkApp(t, 1000, 500)
	h.a.msg = newMessageView(&mail.Message{Text: numbered(300)})
	h.a.reader.reset()
	h.frame()
	h.frame()
	s := &h.a.reader.sel
	press := func(name key.Name) {
		h.r.Queue(key.Event{Name: name, State: key.Press})
		h.frame()
		h.frame()
	}
	click := func(x, y int) {
		p := f32.Pt(float32(x), float32(y))
		at := time.Duration(time.Now().UnixNano())
		h.r.Queue(pointer.Event{Kind: pointer.Press, Position: p, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Time: at},
			pointer.Event{Kind: pointer.Release, Position: p, Source: pointer.Mouse, Time: at})
		h.frame()
		h.frame()
	}
	pos := func() [2]int {
		p := h.a.reader.list.Position
		return [2]int{p.First, p.Offset}
	}
	for y := 80; y < 450 && !h.r.Source().Focused(s); y += 8 {
		click(700, y)
	}
	if !h.r.Source().Focused(s) {
		t.Fatal("could not focus the body")
	}

	// The body: the message moves, the list cursor does not.
	cur := h.a.list.Cursor
	press(down)
	one := pos()
	press(pgDn)
	if one == ([2]int{}) || pos() == one || h.a.list.Cursor != cur {
		t.Fatalf("body keys: %v then %v, cursor %d -> %d", one, pos(), cur, h.a.list.Cursor)
	}
	head := s.head
	press(right)
	if s.head == head || h.a.list.Cursor != cur || !h.r.Source().Focused(s) {
		t.Fatalf("right: head %+v, cursor %d", s.head, h.a.list.Cursor)
	}

	// The mail list (focused from code: a click would also open a message).
	h.a.list.Focus(layoutContext(h))
	h.frame()
	h.frame()
	if !h.r.Source().Focused(&h.a.list) {
		t.Fatal("list not focused")
	}
	at, head := pos(), s.head
	cur = h.a.list.Cursor
	press(down)
	if h.a.list.Cursor <= cur {
		t.Fatalf("list down: cursor %d -> %d", cur, h.a.list.Cursor)
	}
	press(up)
	if h.a.list.Cursor != cur {
		t.Fatalf("list up: cursor %d, want %d", h.a.list.Cursor, cur)
	}
	press(pgDn)
	if h.a.list.Cursor <= cur {
		t.Fatalf("list page down: cursor %d", h.a.list.Cursor)
	}
	press(pgUp)
	press(left)
	press(right)
	if pos() != at || s.head != head {
		t.Fatalf("list keys moved the body: %v %+v", pos(), s.head)
	}

	// The search field: the arrows move its caret.
	press("/")
	if !h.a.search.Focused(layoutContext(h)) {
		t.Fatal("search not focused")
	}
	h.a.search.SetText("abc")
	h.frame()
	cur = h.a.list.Cursor
	// Where the search field's caret is shows in what Backspace takes.
	press(end)
	press(left)
	press(left)
	press(right)
	press(key.NameDeleteBackward)
	if got := h.a.search.Text(); got != "ac" {
		t.Fatalf("search text %q, want %q", got, "ac")
	}
	for _, k := range []key.Name{down, up, pgDn, pgUp} {
		press(k)
	}
	if pos() != at || s.head != head || h.a.list.Cursor != cur {
		t.Fatalf("search keys moved something else: %v %+v %d", pos(), s.head, h.a.list.Cursor)
	}

	// A compose field.
	press(key.NameEscape)
	h.a.openCompose(nil)
	h.frame()
	c := h.a.compose
	c.body.SetText("first line\nsecond line\nthird line")
	c.body.Focus(layoutContext(h))
	h.frame()
	h.frame()
	if !c.body.Focused(layoutContext(h)) {
		t.Fatal("compose body not focused")
	}
	caret := func(what string, line, col int) {
		t.Helper()
		if l, c := c.body.CaretPos(); l != line || c != col {
			t.Fatalf("compose %s: caret %d,%d, want %d,%d", what, l, c, line, col)
		}
	}
	press(right)
	press(right)
	caret("right", 0, 2)
	press(down)
	caret("down", 1, 2)
	press(left)
	caret("left", 1, 1)
	press(up)
	caret("up", 0, 1)
	press(pgDn)
	press(pgUp)
	if pos() != at || s.head != head {
		t.Fatalf("compose keys moved the message: %v %+v", pos(), s.head)
	}
}
