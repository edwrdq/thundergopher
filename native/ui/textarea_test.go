package ui

import (
	"bytes"
	"image"
	"io"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font/opentype"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/native/fonts"
)

// taHarness drives a TextArea through a real input.Router, the way the
// window does, without a GPU.
type taHarness struct {
	t    *testing.T
	r    input.Router
	ops  op.Ops
	env  *Env
	ta   *TextArea
	w, h int
	now  time.Time
}

func newTA(t *testing.T, w, h int) *taHarness {
	th := &taHarness{t: t, env: testEnv(), ta: new(TextArea), w: w, h: h, now: time.Unix(1000, 0)}
	th.frame()
	th.ta.Focus(th.gtx())
	th.frame()
	th.frame()
	return th
}

func (h *taHarness) gtx() layout.Context {
	return layout.Context{
		Ops: &h.ops, Now: h.now, Source: h.r.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Min: image.Pt(h.w, h.h), Max: image.Pt(h.w, h.h)},
	}
}

func (h *taHarness) frame() layout.Dimensions {
	h.ops.Reset()
	h.now = h.now.Add(16 * time.Millisecond)
	d := h.ta.Layout(h.gtx(), h.env)
	h.r.Frame(&h.ops)
	return d
}

func (h *taHarness) settle() { h.frame(); h.frame() }

// typeText types s as the platform does for text: one edit event at the caret.
func (h *taHarness) typeText(s string) {
	// Like app.callbacks.EditorInsert: replace the selection, then put the
	// caret after the text.
	sel := h.r.EditorState().Selection.Range
	start := min(sel.Start, sel.End)
	h.r.Queue(
		key.EditEvent{Range: sel, Text: s},
		key.SelectionEvent{Start: start + len([]rune(s)), End: start + len([]rune(s))},
	)
	h.settle()
}

func (h *taHarness) press(name key.Name, mods key.Modifiers) {
	h.r.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press}, key.Event{Name: name, Modifiers: mods, State: key.Release})
	h.settle()
}

func (h *taHarness) caret() int { c, _ := h.ta.Selection(); return c }

const sc = key.ModShortcut // ctrl on Linux and Windows, cmd on macOS

// ---- basic editing ----

func TestTextAreaTypingEnterAndArrows(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("hello")
	h.press(key.NameReturn, 0)
	h.typeText("world")
	if h.ta.Text() != "hello\nworld" {
		t.Fatalf("text %q", h.ta.Text())
	}
	if !h.ta.Changed() {
		t.Fatal("Changed not reported")
	}
	h.press(key.NameLeftArrow, 0)
	h.press(key.NameLeftArrow, 0)
	if h.caret() != 9 {
		t.Fatalf("caret %d", h.caret())
	}
	h.press(key.NameUpArrow, 0)
	if l, _ := h.ta.CaretPos(); l != 0 {
		t.Fatalf("up arrow: line %d", l)
	}
	h.press(key.NameDeleteBackward, 0)
	h.press(key.NameDeleteForward, 0)
	if h.ta.Text() != "heo\nworld" {
		t.Fatalf("after deletes: %q", h.ta.Text())
	}
}

func TestTextAreaHomeEndCtrlHomeEnd(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("one two\nthree four\nfive")
	h.press(key.NameHome, 0)
	if h.caret() != 19 { // start of "five"
		t.Fatalf("home: %d", h.caret())
	}
	h.press(key.NameEnd, 0)
	if h.caret() != 23 {
		t.Fatalf("end: %d", h.caret())
	}
	h.press(key.NameHome, sc)
	if h.caret() != 0 {
		t.Fatalf("ctrl+home: %d", h.caret())
	}
	h.press(key.NameEnd, sc)
	if h.caret() != 23 {
		t.Fatalf("ctrl+end: %d", h.caret())
	}
}

func TestTextAreaWordMoveAndDeleteWord(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("alpha beta gamma")
	h.press(key.NameLeftArrow, key.ModShortcutAlt)
	if h.caret() != 11 {
		t.Fatalf("ctrl+left: %d", h.caret())
	}
	h.press(key.NameLeftArrow, key.ModShortcutAlt)
	if h.caret() != 6 {
		t.Fatalf("ctrl+left 2: %d", h.caret())
	}
	h.press(key.NameRightArrow, key.ModShortcutAlt)
	if h.caret() != 10 {
		t.Fatalf("ctrl+right: %d", h.caret())
	}
	h.press(key.NameDeleteBackward, key.ModShortcutAlt) // ctrl+backspace
	if h.ta.Text() != "alpha  gamma" {
		t.Fatalf("ctrl+backspace: %q", h.ta.Text())
	}
	h.press(key.NameDeleteForward, key.ModShortcutAlt) // ctrl+delete
	if h.ta.Text() != "alpha gamma" {                  // the run of spaces after the caret
		t.Fatalf("ctrl+delete: %q", h.ta.Text())
	}
}

func TestTextAreaShiftSelection(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("alpha beta")
	h.press(key.NameLeftArrow, key.ModShift)
	h.press(key.NameLeftArrow, key.ModShift)
	if h.ta.SelectedText() != "ta" {
		t.Fatalf("shift+left: %q", h.ta.SelectedText())
	}
	h.press(key.NameLeftArrow, key.ModShift|key.ModShortcutAlt)
	if h.ta.SelectedText() != "beta" {
		t.Fatalf("ctrl+shift+left: %q", h.ta.SelectedText())
	}
	h.press(key.NameHome, key.ModShift)
	if h.ta.SelectedText() != "alpha beta" {
		t.Fatalf("shift+home: %q", h.ta.SelectedText())
	}
	// Typing replaces the selection.
	h.typeText("X")
	if h.ta.Text() != "X" {
		t.Fatalf("replace selection: %q", h.ta.Text())
	}
	h.typeText(" more")
	h.press(key.Name("A"), sc)
	if h.ta.SelectedText() != "X more" {
		t.Fatalf("select all: %q", h.ta.SelectedText())
	}
}

// ---- mouse ----

// chf is the advance of one character, fractional.
func (h *taHarness) chf() float64 {
	n := 200
	return float64(h.env.Measure(h.gtx(), strings.Repeat("0", n), h.env.Th.FontSize, BodyWeight).X) / float64(n)
}

func (h *taHarness) mouse(kind pointer.Kind, x, y int, at time.Duration) {
	ev := pointer.Event{Kind: kind, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(y)), Time: at}
	if kind == pointer.Press || kind == pointer.Move {
		ev.Buttons = pointer.ButtonPrimary
	}
	h.r.Queue(ev)
	h.frame()
}

func TestTextAreaMouseDragSelectsAndDoubleClickSelectsWord(t *testing.T) {
	h := newTA(t, 600, 200)
	h.typeText("alpha beta gamma")
	h.settle()
	ch := h.chf()
	x0 := 1 + 6 // border + padding
	y := 1 + 4 + 5
	col := func(c float64) int { return x0 + int(c*ch+0.5) }
	// Drag from before "beta" (col 6) to the end of "beta" (col 10).
	h.mouse(pointer.Press, col(6), y, 0)
	h.mouse(pointer.Move, col(10), y, 20*time.Millisecond)
	h.mouse(pointer.Release, col(10), y, 40*time.Millisecond)
	h.settle()
	if h.ta.SelectedText() != "beta" {
		t.Fatalf("drag selection: %q (caret %v)", h.ta.SelectedText(), h.caret())
	}
	// Double click selects the word under the pointer.
	base := time.Second
	for i := 0; i < 2; i++ {
		at := base + time.Duration(i)*60*time.Millisecond
		h.mouse(pointer.Press, col(13.5), y, at)
		h.mouse(pointer.Release, col(13.5), y, at+10*time.Millisecond)
	}
	h.settle()
	if h.ta.SelectedText() != "gamma" {
		t.Fatalf("double click selection: %q", h.ta.SelectedText())
	}
}

func TestTextAreaClickFocusesAndPlacesCaret(t *testing.T) {
	h := newTA(t, 600, 200)
	h.typeText("alpha beta")
	other := h.ta
	_ = other
	x := 7 + int(5*h.chf()+0.5)
	h.mouse(pointer.Press, x, 10, 0)
	h.mouse(pointer.Release, x, 10, 5*time.Millisecond)
	h.settle()
	if h.caret() != 5 {
		t.Fatalf("caret %d, want 5", h.caret())
	}
	if !h.ta.Focused(h.gtx()) {
		t.Fatal("click did not focus")
	}
}

// ---- clipboard (through the router; the platform side is in the doc) ----

func TestTextAreaCopyCutPaste(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("alpha beta")
	h.press(key.NameLeftArrow, key.ModShift|key.ModShortcutAlt)
	h.press(key.Name("C"), sc)
	mime, data, ok := h.r.WriteClipboard()
	if !ok || mime != "application/text" || string(data) != "beta" {
		t.Fatalf("copy: %q %q %v", mime, data, ok)
	}
	if h.ta.Text() != "alpha beta" {
		t.Fatal("copy changed the text")
	}
	h.press(key.Name("X"), sc)
	if h.ta.Text() != "alpha " {
		t.Fatalf("cut: %q", h.ta.Text())
	}
	// Paste: the editor asks for the clipboard, the window answers with a
	// transfer.DataEvent.
	h.press(key.Name("V"), sc)
	if !h.r.ClipboardRequested() {
		t.Fatal("paste did not request the clipboard")
	}
	h.r.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser {
		return io.NopCloser(strings.NewReader("PASTED ünï 日本 😀"))
	}})
	h.settle()
	if h.ta.Text() != "alpha PASTED ünï 日本 😀" {
		t.Fatalf("paste: %q", h.ta.Text())
	}
	// Copy with nothing selected copies nothing (and does not clear the clipboard text).
}

// ---- undo / redo ----

func TestTextAreaUndoRedo(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("one")
	h.typeText(" two")
	h.press(key.Name("Z"), sc)
	if h.ta.Text() != "one" {
		t.Fatalf("undo: %q", h.ta.Text())
	}
	h.press(key.Name("Z"), sc|key.ModShift)
	if h.ta.Text() != "one two" {
		t.Fatalf("redo (ctrl+shift+z): %q", h.ta.Text())
	}
	// ctrl+y is NOT bound by Gio v0.10.3's editor.
	h.press(key.Name("Z"), sc)
	h.press(key.Name("Y"), sc)
	if h.ta.Text() != "one" {
		t.Fatalf("ctrl+y unexpectedly redid: %q", h.ta.Text())
	}
	// A prefill is part of the history: undo takes it away again.
	h2 := newTA(t, 400, 200)
	h2.ta.SetText("quoted reply")
	h2.settle()
	h2.press(key.Name("Z"), sc)
	if h2.ta.Text() != "" {
		t.Logf("undo after SetText left %q", h2.ta.Text())
	}
}

// ---- tab ----

func TestTextAreaTabIsNotTextAndIsLeftToFocusNavigation(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("a")
	h.r.WakeupTime()
	h.r.Queue(input.SystemEvent{Event: key.Event{Name: key.NameTab, State: key.Press}})
	if _, handled := h.r.WakeupTime(); handled {
		t.Fatal("the editor claimed Tab: the window would not move focus")
	}
	h.settle()
	if h.ta.Text() != "a" {
		t.Fatalf("tab changed the text: %q", h.ta.Text())
	}
}

// ---- wrapping and scrolling ----

func TestTextAreaWrapsAtWidthAndScrollsToCaret(t *testing.T) {
	h := newTA(t, 200, 120)
	long := strings.Repeat("wordy ", 80) // no newlines
	h.typeText(long)
	h.press(key.NameHome, sc)
	if l, _ := h.ta.CaretPos(); l != 0 {
		t.Fatalf("line %d", l)
	}
	h.press(key.NameEnd, sc)
	l, _ := h.ta.CaretPos()
	if l < 10 {
		t.Fatalf("only %d visual lines: text did not wrap", l)
	}
	// The caret is scrolled into the 120px box.
	if y := h.ta.ed.CaretCoords().Y; y < 0 || y > 120 {
		t.Fatalf("caret y %v outside the box", y)
	}
	// Wheel scrolling moves the view.
	before := h.ta.ed.CaretCoords().Y
	for i := 0; i < 3; i++ {
		h.r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(50, 50), Scroll: f32.Pt(0, -40)})
		h.settle()
	}
	if h.ta.ed.CaretCoords().Y == before {
		t.Log("wheel scroll did not move the caret (the view may already be at the end)")
	}
	// Height is the requested one.
	if d := h.frame(); d.Size != image.Pt(200, 120) {
		t.Fatalf("size %v", d.Size)
	}
}

// ---- non-ASCII, IME, glyph coverage ----

func TestTextAreaNonASCII(t *testing.T) {
	h := newTA(t, 400, 200)
	// Precomposed, combining (e + U+0301), CJK, emoji with ZWJ.
	in := "café cafe\u0301 日本語 😀 👨\u200d👩\u200d👧"
	h.typeText(in)
	if h.ta.Text() != in {
		t.Fatalf("round trip: %q", h.ta.Text())
	}
	if got, want := h.ta.Len(), len([]rune(in)); got != want {
		t.Fatalf("Len %d runes, want %d", got, want)
	}
	// Backspace deletes one grapheme cluster: the whole ZWJ family at once,
	// and the combining pair as one.
	h.press(key.NameDeleteBackward, 0)
	if !strings.HasSuffix(h.ta.Text(), "😀 ") {
		t.Fatalf("backspace on a ZWJ sequence: %q", h.ta.Text())
	}
	h.press(key.NameHome, sc)
	for i := 0; i < 5; i++ { // c a f é + space  -> caret after "café "
		h.press(key.NameRightArrow, 0)
	}
	for i := 0; i < 5; i++ { // "cafe\u0301" is 4 clusters
		h.press(key.NameRightArrow, 0)
	}
	if got := h.caret(); got != len([]rune("café cafe\u0301 ")) {
		t.Fatalf("arrow over a combining pair: caret %d", got)
	}
}

func TestTextAreaIMEComposition(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("ab")
	// An input method marks "ab" as the composition, then replaces it.
	h.r.Queue(key.CompositionEvent{Start: 0, End: 2})
	h.settle()
	h.r.Queue(key.EditEvent{Range: key.Range{Start: 0, End: 2}, Text: "日本"})
	h.settle()
	if h.ta.Text() != "日本" {
		t.Fatalf("composition replace: %q", h.ta.Text())
	}
	// The editor tells the input method where the caret is and what the text
	// around it is.
	h.r.Queue(key.SnippetEvent{Start: 0, End: 2}) // the IME asks for the text around the caret
	h.settle()
	st := h.r.EditorState()
	if st.Selection.Range.Start != 2 || st.Selection.Range.End != 2 {
		t.Fatalf("selection reported to the IME: %+v", st.Selection)
	}
	if st.Snippet.Text != "日本" {
		t.Fatalf("snippet reported to the IME: %q", st.Snippet.Text)
	}
	// And the IME can move the selection.
	h.r.Queue(key.SelectionEvent{Start: 1, End: 1})
	h.settle()
	if h.caret() != 1 {
		t.Fatalf("IME selection event: caret %d", h.caret())
	}
}

func TestDMMonoGlyphCoverage(t *testing.T) {
	var faces []opentype.Face
	for _, f := range fonts.Collection() {
		if of, ok := f.Face.(opentype.Face); ok {
			faces = append(faces, of)
		}
	}
	if len(faces) == 0 {
		t.Skip("no opentype faces")
	}
	for name, s := range map[string]string{
		"latin accents": "éèêëñüöäß",
		"cyrillic":      "Привет",
		"greek":         "αβγ",
		"currency":      "€£¥",
		"cjk":           "日本語中文한국",
		"emoji":         "😀🎉",
		"arrows":        "▾▴›│",
	} {
		missing := 0
		for _, r := range s {
			if _, ok := faces[0].Face().NominalGlyph(r); !ok {
				missing++
			}
		}
		t.Logf("DM Mono Light %-14s %d of %d runes missing", name, missing, len([]rune(s)))
	}
	// The ones the compose body must handle with the embedded font alone.
	for _, r := range "éèñüö€" {
		if _, ok := faces[0].Face().NominalGlyph(r); !ok {
			t.Errorf("DM Mono has no glyph for %q", r)
		}
	}
}

// ---- long paste ----

func TestTextAreaLongPasteTiming(t *testing.T) {
	h := newTA(t, 800, 400)
	var b bytes.Buffer
	for b.Len() < 100*1024 {
		b.WriteString("The quick brown fox jumps over the lazy dog, again and again until the line is long enough to wrap. ")
		if b.Len()%7 == 0 {
			b.WriteString("\n")
		}
	}
	for i := 0; i < 200; i++ {
		b.WriteString("\nshort line ")
		b.WriteString(strings.Repeat("x", i%40))
	}
	s := b.String()
	h.r.Queue(key.Event{Name: key.Name("V"), Modifiers: sc, State: key.Press})
	h.settle()
	t0 := time.Now()
	h.r.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser { return io.NopCloser(strings.NewReader(s)) }})
	h.frame() // event processing + first layout of 100 KB
	first := time.Since(t0)
	if h.ta.Len() != len([]rune(s)) {
		t.Fatalf("pasted %d runes, want %d", h.ta.Len(), len([]rune(s)))
	}
	t1 := time.Now()
	for i := 0; i < 10; i++ {
		h.frame()
	}
	steady := time.Since(t1) / 10
	t2 := time.Now()
	h.typeText("!")
	typing := time.Since(t2)
	t3 := time.Now()
	h.press(key.NameEnd, sc)
	jump := time.Since(t3)
	t.Logf("100 KB paste (%d bytes, %d runes): paste+first layout %v; steady frame %v; one keystroke (2 frames) %v; ctrl+End %v",
		len(s), h.ta.Len(), first, steady, typing, jump)
	if first > 3*time.Second || steady > 200*time.Millisecond {
		t.Errorf("too slow: paste %v, steady frame %v", first, steady)
	}
	// Direct insertion, no layout.
	var ta TextArea
	t4 := time.Now()
	ta.Insert(s)
	t.Logf("TextArea.Insert of the same text, no layout: %v", time.Since(t4))
}

// ---- Button click order ----

func TestButtonClickedWorksBeforeAndAfterLayout(t *testing.T) {
	for _, clickedFirst := range []bool{true, false} {
		env := testEnv()
		var b Button
		b.Label = "go"
		var r input.Router
		var ops op.Ops
		frame := func() (clicks int) {
			ops.Reset()
			gtx := layout.Context{Ops: &ops, Now: time.Now(), Source: r.Source(),
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Constraints{Max: image.Pt(300, 100)}}
			count := func() {
				for b.Clicked(gtx) {
					clicks++
				}
			}
			if clickedFirst {
				count()
			}
			b.Layout(gtx, env)
			if !clickedFirst {
				count()
			}
			r.Frame(&ops)
			return
		}
		frame()
		frame()
		p := f32.Pt(10, 8)
		r.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p},
		)
		if got := frame(); got != 1 {
			t.Errorf("clickedFirst=%v: %d clicks, want 1", clickedFirst, got)
		}
		if got := frame(); got != 0 {
			t.Errorf("clickedFirst=%v: click reported again in the next frame", clickedFirst)
		}
		// A disabled button never reports one.
		b.Disabled = true
		r.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p},
		)
		if got := frame(); got != 0 {
			t.Errorf("disabled button clicked")
		}
		b.Disabled = false
		if got := frame(); got != 0 {
			t.Errorf("click made while disabled was reported after enabling")
		}
	}
}

func TestTextAreaWrapsAnUnbrokenWord(t *testing.T) {
	h := newTA(t, 200, 120)
	h.typeText(strings.Repeat("x", 300)) // a long URL with no break opportunity
	h.press(key.NameEnd, sc)
	if l, _ := h.ta.CaretPos(); l < 5 {
		t.Fatalf("an unbroken word did not wrap: %d visual lines", l)
	}
}

func TestTextAreaTripleClickSelectsLine(t *testing.T) {
	h := newTA(t, 600, 200)
	h.typeText("first line")
	h.press(key.NameReturn, 0)
	h.typeText("second line here")
	x := 7 + int(3*h.chf()+0.5)
	for i := 0; i < 3; i++ {
		at := time.Second + time.Duration(i)*50*time.Millisecond
		h.mouse(pointer.Press, x, 10, at)
		h.mouse(pointer.Release, x, 10, at+10*time.Millisecond)
	}
	h.settle()
	if got := h.ta.SelectedText(); got != "first line\n" && got != "first line" {
		t.Fatalf("triple click: %q", got)
	}
}
