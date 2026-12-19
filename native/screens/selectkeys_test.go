package screens

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
)

const (
	left  = key.NameLeftArrow
	right = key.NameRightArrow
	up    = key.NameUpArrow
	down  = key.NameDownArrow
	home  = key.NameHome
	end   = key.NameEnd
	shift = key.ModShift
	word  = key.ModShortcutAlt
	ctrl  = key.ModShortcut
)

// key presses a key and draws the frame that handles it.
func (b *bodyHarness) key(name key.Name, mods key.Modifiers) {
	b.r.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
	b.frame()
}

// at focuses the body with a click and puts the caret at p.
func (b *bodyHarness) at(chunk, rune int) {
	if !b.r.Source().Focused(&b.a.reader.sel) {
		b.now = b.now.Add(time.Second)
		b.mouse(pointer.Press, 1, 2, 0)
		b.mouse(pointer.Release, 1, 2, 0)
		b.frame()
	}
	s := &b.a.reader.sel
	s.anchor, s.head = bodyPos{chunk, rune}, bodyPos{chunk, rune}
	s.upper, s.hasGoal = false, false
}

func (b *bodyHarness) want(what, sel string) {
	b.t.Helper()
	if got := b.a.selectedText(); got != sel {
		b.t.Fatalf("%s: selected %q, want %q", what, got, sel)
	}
}

// headOnScreen fails unless the line of the moving end is inside the body.
func (b *bodyHarness) headOnScreen(what string) {
	b.t.Helper()
	b.frame()
	s := &b.a.reader.sel
	row, ok := rowOf(b, s.head.chunk)
	if !ok {
		b.t.Fatalf("%s: chunk %d is not on a row", what, s.head.chunk)
	}
	_, g := shapeAt(b, s.head.chunk)
	lines := g.lines()
	l := lines[lineOf(lines, s.head.rune, s.upper)]
	if row.top+l.top < 0 || row.top+l.bottom > b.h {
		b.t.Fatalf("%s: line at %d..%d, body is %d", what, row.top+l.top, row.top+l.bottom, b.h)
	}
}

func TestShiftArrowsByClusterAndWord(t *testing.T) {
	// A combining accent, a ZWJ family and a flag are one step each.
	clusters := []string{"a", "e\u0301", "\U0001F468\u200d\U0001F469\u200d\U0001F467", "\U0001F1EB\U0001F1F7", "z"}
	b := newBody(t, 600, 400, strings.Join(clusters, ""))
	b.at(0, 0)
	for i := range clusters {
		b.key(right, shift)
		b.want("right "+itoa(i), strings.Join(clusters[:i+1], ""))
	}
	b.key(right, shift) // at the end
	b.want("past the end", strings.Join(clusters, ""))
	for i := len(clusters) - 1; i >= 0; i-- {
		b.key(left, shift)
		b.want("left "+itoa(i), strings.Join(clusters[:i], ""))
	}

	b = newBody(t, 600, 400, "alpha  beta gamma\nnext one")
	b.at(0, 0)
	b.key(right, shift|word)
	b.want("word", "alpha")
	b.key(right, shift|word)
	b.want("two words", "alpha  beta")
	b.key(right, shift|word)
	b.key(right, shift|word)
	b.want("over the newline", "alpha  beta gamma\nnext")
	b.key(left, shift|word)
	b.key(left, shift|word)
	b.want("back", "alpha  beta ")
	b.key(left, shift|word)
	b.key(left, shift|word)
	b.key(left, shift|word) // at the start
	b.want("all back", "")
	// The clipboard gets what the keys selected.
	b.key(right, shift|word)
	if got := b.copy(); got != "alpha" {
		t.Fatalf("copy: %q", got)
	}
}

func TestShiftKeysCrossChunks(t *testing.T) {
	b := newBody(t, 600, 2000, numbered(60)) // 24 lines a chunk
	n := len(b.a.msg.blocks[0].text)
	b.at(0, n-3)
	for _, want := range []string{"0", "02", "023", "023\n", "023\nl"} {
		b.key(right, shift)
		b.want("right", want)
	}
	b.key(left, shift)
	b.key(left, shift)
	b.want("back over the boundary", "023")
	b.key(right, shift|word)
	b.want("word over the boundary", "023\nline")

	b.at(0, n-3)
	b.key(down, shift)
	if got := b.a.reader.sel.head; got != (bodyPos{1, 5}) {
		t.Fatalf("down over the boundary: %+v", got)
	}
	b.want("down", "023\nline ")
	b.key(up, shift)
	b.want("up again", "")

	b.at(1, 3)
	b.key(left, shift)
	b.key(left, shift)
	b.key(left, shift)
	b.key(left, shift)
	b.want("left over the boundary", "\nlin")

	lines := strings.Split(numbered(60), "\n")
	b.at(1, 0)
	b.key(end, shift|ctrl)
	b.want("ctrl+shift+end", strings.Join(lines[24:], "\n"))
	b.key(home, shift|ctrl)
	b.want("ctrl+shift+home", strings.Join(lines[:24], "\n")+"\n")
}

func TestShiftUpDownKeepsTheColumn(t *testing.T) {
	b := newBody(t, 600, 800, "0123456789\nab\n\nABCDEFGHIJ\nx")
	b.at(0, 7)
	b.key(down, shift)
	b.want("short line", "789\nab")
	b.key(down, shift)
	b.want("empty line", "789\nab\n")
	b.key(down, shift)
	b.want("column kept", "789\nab\n\nABCDEFG")
	b.key(down, shift)
	b.key(down, shift) // already on the last line
	b.want("last line", "789\nab\n\nABCDEFGHIJ\nx")
	b.key(up, shift)
	b.want("back up", "789\nab\n\nABCDEFG")
	// A sideways move gives up the column.
	b.key(left, shift)
	b.key(up, shift)
	b.key(up, shift)
	b.want("new column", "789\nab")
	b.key(up, shift)
	b.want("column 6", "6")

	b.at(0, 3)
	b.key(up, shift) // first line: stays, as widget.Selectable does
	b.want("up on the first line", "")
}

func TestHomeEnd(t *testing.T) {
	b := newBody(t, 600, 800, "alpha beta\nsecond line\nthird")
	b.at(0, 3)
	b.key(end, shift)
	b.want("shift+end", "ha beta")
	b.key(home, shift)
	b.want("shift+home", "alp")
	// Without Shift both ends go to the new place: nothing stays selected,
	// and the next Shift key starts from there.
	b.key(end, shift)
	b.key(end, 0)
	b.want("end", "")
	if s := b.a.reader.sel; s.head != (bodyPos{0, 10}) || s.anchor != s.head {
		t.Fatalf("end: %+v %+v", s.anchor, s.head)
	}
	b.key(home, shift)
	b.want("from the end", "alpha beta")
	b.key(home, 0)
	b.key(right, shift)
	b.want("from the start", "a")
	// After End, Down keeps to line ends.
	b.at(0, 0)
	b.key(end, 0)
	b.key(down, shift)
	b.want("down at the end", "\nsecond line")
	// Ctrl without Shift is not taken, as in widget.Selectable.
	before := b.a.reader.sel.head
	b.key(end, ctrl)
	if got := b.a.reader.sel.head; got != before {
		t.Fatalf("ctrl+end moved to %+v", got)
	}
}

func TestHomeEndOnWrappedLines(t *testing.T) {
	for name, body := range map[string]string{
		"words":    strings.Repeat("word ", 60),
		"no space": strings.Repeat("abcdefghij", 30),
	} {
		b := newBody(t, 300, 800, body)
		lines := b.a.reader.glyphs.lines()
		if len(lines) < 4 {
			t.Fatalf("%s: %d lines", name, len(lines))
		}
		l0, l1 := lines[0], lines[1]
		b.at(0, 2)
		b.key(end, shift)
		b.want(name+" end", body[2:l0.end])
		b.key(end, shift) // stays on the upper line
		b.want(name+" end twice", body[2:l0.end])
		b.key(down, shift)
		b.want(name+" down from the end", body[2:l1.end])
		b.key(home, shift)
		b.want(name+" home of line 2", body[2:l1.start])
		b.key(end, shift)
		b.key(home, shift)
		b.want(name+" home again", body[2:l1.start])
		// Down by one visual line, not one line of the message.
		b.at(0, 4)
		b.key(down, shift)
		b.want(name+" visual down", body[4:l1.start+4])
		// A click past the end of a wrapped line is on that line.
		row, _ := rowOf(b, 0)
		b.now = b.now.Add(time.Second)
		b.mouse(pointer.Press, 299, row.top+l1.top+2, 0)
		b.mouse(pointer.Release, 299, row.top+l1.top+2, 0)
		b.key(home, shift)
		// (A click lands before a trimmed space, which has no width.)
		b.want(name+" home after a click at the end", strings.TrimRight(body[l1.start:l1.end], " "))
	}
}

func TestShiftKeysRightToLeftText(t *testing.T) {
	// Logical order, as widget.Selectable in a left to right locale.
	b := newBody(t, 600, 400, "\u05d0\u05d1\u05d2\u05d3\nabcd")
	b.at(0, 0)
	b.key(right, shift)
	b.want("first letter", "\u05d0")
	b.key(down, shift)
	if h := b.a.reader.sel.head; h.rune < 5 || h.rune > 9 {
		t.Fatalf("down: %+v", h)
	}
}

func TestShiftKeysSkipCollapsedQuote(t *testing.T) {
	b := newBody(t, 600, 800, "before\n> 1\n> 2\n> 3\n> 4\nafter")
	last := len(b.a.msg.blocks) - 1
	b.at(0, 4)
	b.key(right, shift)
	b.key(right, shift)
	b.key(right, shift)
	b.want("over the quote", "re\n")
	if h := b.a.reader.sel.head; h != (bodyPos{last, 0}) {
		t.Fatalf("head %+v", h)
	}
	b.key(left, shift)
	b.want("back", "re")
	b.at(0, 2)
	b.key(down, shift)
	b.want("down", "fore\naf")
	b.key(up, shift)
	b.want("up", "")
	b.at(0, 0)
	b.key(end, shift|ctrl)
	b.want("end", "before\nafter")

	// The end was left in a quote that was folded afterwards.
	b.a.reader.expanded = map[int]bool{1: true}
	b.frame()
	b.at(0, 0)
	b.a.reader.sel.head = bodyPos{1, 2}
	b.a.reader.expanded = nil
	b.frame()
	b.key(right, shift)
	b.want("from a folded quote", "before\na")

	// Expanded, it is walked through like the rest.
	b.a.reader.expanded = map[int]bool{1: true}
	b.at(0, 0) // the key is handled before the next frame's rows are built
	b.key(down, shift)
	b.want("expanded", "before\n")

	// A body that is all folded has nothing to move over.
	b = newBody(t, 600, 800, "> 1\n> 2\n> 3\n> 4")
	b.a.reader.sel.clear()
	b.key(end, shift)
	b.want("nothing shown", "")
}

func TestShiftKeysScrollTheMovingEndIntoView(t *testing.T) {
	body := numbered(300)
	b := newBody(t, 600, 300, body)
	b.at(0, 2)
	for i := range 80 {
		b.key(down, shift)
		b.headOnScreen("down " + itoa(i))
	}
	want := strings.Split(body, "\n")
	b.want("80 down", body[2:80*9+2])
	if b.a.reader.list.Position.First == 0 {
		t.Fatal("did not scroll")
	}
	for i := range 80 {
		b.key(up, shift)
		b.headOnScreen("up " + itoa(i))
	}
	b.want("and back", "")
	// Jumps to chunks that are far off screen.
	b.key(end, shift|ctrl)
	b.headOnScreen("ctrl+shift+end")
	b.want("to the end", body[2:])
	b.key(home, shift|ctrl)
	b.headOnScreen("ctrl+shift+home")
	b.want("to the start", want[0][:2])
	// Several keys before a frame.
	for range 30 {
		b.r.Queue(key.Event{Name: down, Modifiers: shift, State: key.Press})
	}
	b.frame()
	b.headOnScreen("30 at once")
	// The user scrolls away; the next key comes back.
	b.a.reader.list.Position.First, b.a.reader.list.Position.Offset = 10, 0
	b.frame()
	b.key(right, shift)
	b.headOnScreen("after scrolling away")
}

func TestShiftKeysNeedBodyFocus(t *testing.T) {
	b := newBody(t, 600, 400, numbered(5))
	b.key(right, shift)
	b.key(end, shift)
	b.want("not focused", "")
}

// With the body focused the keymap still works, and keys typed in the search
// field do not move the body's selection.
func TestSelectionKeysLeaveTheKeymapAlone(t *testing.T) {
	h, _ := newLinkApp(t, 1000, 700)
	s := &h.a.reader.sel
	press := func(name key.Name, mods key.Modifiers) {
		h.r.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
		h.frame()
		h.frame()
	}
	for y := 80; y < 600 && !h.r.Source().Focused(s); y += 8 {
		p := f32.Pt(700, float32(y))
		h.r.Queue(pointer.Event{Kind: pointer.Press, Position: p, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary},
			pointer.Event{Kind: pointer.Release, Position: p, Source: pointer.Mouse})
		h.frame()
		h.frame()
	}
	if !h.r.Source().Focused(s) {
		t.Fatal("could not focus the body")
	}
	press(right, shift|word)
	if h.a.selectedText() == "" {
		t.Fatal("nothing selected")
	}
	start := h.a.list.Cursor
	press("J", 0)
	down1 := h.a.list.Cursor
	press("K", 0)
	up1 := h.a.list.Cursor
	press("G", shift)
	last := h.a.list.Cursor
	press("G", 0)
	press("G", 0)
	if down1 <= start || up1 != start || last <= down1 || h.a.list.Cursor != h.a.firstRow() {
		t.Fatalf("cursor: start %d, j %d, k %d, G %d, gg %d", start, down1, up1, last, h.a.list.Cursor)
	}
	if !h.r.Source().Focused(s) {
		t.Fatal("body lost focus")
	}
	head := s.head
	press("/", 0)
	if !h.a.search.Focused(layoutContext(h)) {
		t.Fatal("search not focused")
	}
	press(right, shift)
	press(end, shift)
	press(home, 0)
	if s.head != head {
		t.Fatalf("keys in the search field moved the body selection: %+v -> %+v", head, s.head)
	}
}

// keyCostBodies are about 200 KB: ordinary lines, one line with no break
// (a single chunk, the worst case) and the same without ASCII.
func keyCostBodies() map[string]string {
	lines := []string{}
	for i := range 2600 {
		lines = append(lines, fmt.Sprintf("line %05d %s", i, spacedText(66)))
	}
	cjk := strings.Repeat("\u6f22\u5b57\u4eee\u540d", 200_000/12)
	return map[string]string{
		"lines":     strings.Join(lines, "\n"),
		"one-line":  spacedText(200_000),
		"one-cjk":   cjk,
		"one-ascii": unspacedText(200_000),
	}
}

// BenchmarkSelectionKey is one key press with the frame that handles and draws
// it, against the same frame without a key.
func BenchmarkSelectionKey(b *testing.B) {
	for name, body := range keyCostBodies() {
		h := newBody(&testing.T{}, 600, 400, body)
		mid := len(h.a.msg.blocks) / 2
		n := utf8.RuneCountInString(h.a.msg.blocks[mid].text) / 2
		h.a.reader.list.ScrollTo(mid)
		h.frame()
		h.at(mid, n)
		h.frame()
		for _, c := range []struct {
			what string
			key  key.Name
			mods key.Modifiers
		}{
			{"frame-only", "", 0}, {"right", right, shift}, {"word", right, shift | word},
			{"down", down, shift}, {"end", end, shift},
		} {
			b.Run(name+"/"+c.what, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					h.a.reader.sel.head = bodyPos{mid, n}
					h.a.reader.sel.hasGoal = false
					if c.key != "" {
						h.r.Queue(key.Event{Name: c.key, Modifiers: c.mods, State: key.Press})
					}
					h.frame()
				}
			})
		}
	}
}

// A key on a long body shapes the chunk under the moving end, not the body.
func TestSelectionKeyDoesNotShapeTheWholeBody(t *testing.T) {
	body := keyCostBodies()["lines"]
	b := newBody(t, 600, 400, body)
	b.at(0, 0)
	allocs := testing.AllocsPerRun(20, func() { b.key(right, shift) })
	if allocs > 2000 {
		t.Fatalf("%v allocations for one key", allocs)
	}
	b.key(end, shift|ctrl)
	b.want("end of 200 KB", body)
}

// layoutContext is enough of a context to ask the router about focus.
func layoutContext(h *appHarness) layout.Context { return layout.Context{Source: h.r.Source()} }
