package screens

import (
	"image"
	"strings"
	"testing"
	"unicode/utf8"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/native/ui"
)

// spacedText is n runes of ASCII words separated by spaces.
func spacedText(n int) string {
	const pattern = "word alpha beta gamma delta epsilon "
	return strings.Repeat(pattern, n/len(pattern)+1)[:n]
}

// unspacedText is n runes with no space at all.
func unspacedText(n int) string {
	return strings.Repeat("abcdefghij", n/10+1)[:n]
}

// shapeAt shapes the chunk ci exactly as layoutChunk does, at the width the
// reader laid its rows out at, and returns the size and a copy of the glyphs.
func shapeAt(b *bodyHarness, ci int) (image.Point, shapedText) {
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: b.now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: b.a.reader.rowW}
	size := b.a.shapeChunk(gtx, ci)
	return size, append(shapedText(nil), b.a.reader.glyphs...)
}

// shapeString shapes an arbitrary text at the same width, as a chunk would be.
func shapeString(b *bodyHarness, txt string) (image.Point, shapedText) {
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: b.now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: b.a.reader.rowW}
	env := &b.a.Env
	th := env.Th
	size := b.a.reader.glyphs.shape(gtx, env.ShaperFor(txt), env.Font(ui.BodyWeight), th.FontSize, th.FontSize, th.LineHeight, txt)
	return size, append(shapedText(nil), b.a.reader.glyphs...)
}

// checkCovered fails unless the glyphs of a shaped text cover every rune of
// txt: the runes of the clusters add up to the rune count, in order.
func checkCovered(t *testing.T, what string, g shapedText, txt string) {
	t.Helper()
	want := utf8.RuneCountInString(txt)
	got := 0
	for i, sg := range g {
		if sg.start != got {
			t.Fatalf("%s: glyph %d starts at rune %d, want %d", what, i, sg.start, got)
		}
		got += sg.runes
	}
	if len(g) == 0 || got != want {
		t.Fatalf("%s: glyphs cover %d runes of %d", what, got, want)
	}
}

// rowOf is the laid-out row of chunk ci in the last frame, if it is visible.
func rowOf(b *bodyHarness, ci int) (bodyRow, bool) {
	for _, row := range b.a.reader.rows {
		if row.chunk == ci {
			return row, true
		}
	}
	return bodyRow{}, false
}

// scrollToEnd moves the list so the last item ends at the bottom of the
// body, then draws again.
func scrollToEnd(b *bodyHarness) {
	r := &b.a.reader
	last := len(r.vis) - 1
	r.list.Position = layout.Position{BeforeEnd: true, First: last}
	b.frame()
	b.frame()
	off := max(0, r.heights[last]-b.h)
	r.list.Position = layout.Position{BeforeEnd: true, First: last, Offset: off}
	b.frame()
	b.frame()
}

// checkWhole checks every chunk of a body: its glyphs cover its runes, its
// height is positive, and the chunks put back together are the whole body.
func checkWhole(t *testing.T, b *bodyHarness, body string) {
	t.Helper()
	want := strings.TrimRight(body, "\n")
	var parts []string
	for ci, ch := range b.a.msg.blocks {
		size, g := shapeAt(b, ci)
		checkCovered(t, "chunk "+itoa(ci), g, ch.text)
		if size.Y <= 0 {
			t.Fatalf("chunk %d: height %d", ci, size.Y)
		}
		parts = append(parts, ch.text)
	}
	if got := strings.Join(parts, "\n"); got != want {
		t.Fatalf("chunks are %d bytes, body is %d", len(got), len(want))
	}
}

// selectAll takes the whole body with the keyboard, as a user would.
func selectAll(b *bodyHarness) string {
	b.drag(1, 2, 1, 2) // focus the body
	b.press("A")
	return b.copy()
}

func TestWholeBodySingleLongLineWithSpaces(t *testing.T) {
	body := spacedText(100000)
	b := newBody(t, 600, 400, body)
	if len(b.a.msg.blocks) != 1 || b.a.msg.blocks[0].text != body {
		t.Fatalf("%d chunks; the line must stay one chunk, whole", len(b.a.msg.blocks))
	}
	checkWhole(t, b, body)

	// Height grows with the length, at the real width.
	prev := 0
	for _, n := range []int{1000, 10000, 50000, 100000} {
		size, g := shapeString(b, body[:n])
		checkCovered(t, "prefix "+itoa(n), g, body[:n])
		if size.Y <= prev {
			t.Fatalf("%d runes: height %d, not more than %d", n, size.Y, prev)
		}
		prev = size.Y
	}

	// Drawn: the one row is laid out from the top, its height is the text's.
	row, ok := rowOf(b, 0)
	if !ok || row.height <= 0 || row.top != 0 {
		t.Fatalf("row %+v visible %v", row, ok)
	}
	size, _ := shapeAt(b, 0)
	if row.height != size.Y {
		t.Fatalf("row height %d, shaped height %d", row.height, size.Y)
	}
	if got := selectAll(b); got != body {
		t.Fatalf("select all copied %d bytes, body is %d", len(got), len(body))
	}
}

func TestWholeBodySingleLongLineWithoutSpaces(t *testing.T) {
	body := unspacedText(20000)
	b := newBody(t, 600, 400, body)
	if len(b.a.msg.blocks) != 1 || b.a.msg.blocks[0].text != body {
		t.Fatalf("%d chunks; the line must stay one chunk, whole", len(b.a.msg.blocks))
	}
	checkWhole(t, b, body)

	prev := 0
	for _, n := range []int{1000, 5000, 20000} {
		size, g := shapeString(b, body[:n])
		checkCovered(t, "prefix "+itoa(n), g, body[:n])
		if size.Y <= prev {
			t.Fatalf("%d runes: height %d, not more than %d", n, size.Y, prev)
		}
		prev = size.Y
	}

	row, ok := rowOf(b, 0)
	if !ok || row.height <= 0 {
		t.Fatalf("row %+v visible %v", row, ok)
	}
	if got := selectAll(b); got != body {
		t.Fatalf("select all copied %d bytes, body is %d", len(got), len(body))
	}
}

func TestWholeBodyLongParagraphsMixedWithLinesAndQuotes(t *testing.T) {
	long := spacedText(10000)
	// A paragraph of 10000 runes in lines of about 333 runes: several chunks.
	var wrapped []string
	for i := 0; i < 10000; i += 333 {
		wrapped = append(wrapped, long[i:min(i+333, len(long))])
	}
	body := strings.Join([]string{
		"short intro",
		long,
		"",
		"> quoted short one",
		"> quoted two",
		"> quoted three",
		"> quoted four",
		unspacedText(10000),
		"",
		"> " + spacedText(10000),
		"tail line",
		strings.Join(wrapped, "\n"),
		"> > " + unspacedText(10000),
		"> nested quote",
		"end",
	}, "\n")
	b := newBody(t, 600, 400, body)
	checkWhole(t, b, body)

	// The long paragraphs are longer than any short line: taller chunks.
	shortH := -1
	longH := -1
	for ci, ch := range b.a.msg.blocks {
		size, _ := shapeAt(b, ci)
		switch {
		case ch.text == "short intro":
			shortH = size.Y
		case strings.HasPrefix(ch.text, long):
			if size.Y <= shortH {
				t.Fatalf("chunk %d: 10000 runes is %d high, short line %d", ci, size.Y, shortH)
			}
			longH = size.Y
		}
	}
	if shortH <= 0 || longH <= 0 {
		t.Fatalf("short %d, long %d: the chunks were not found", shortH, longH)
	}

	// Quotes longer than collapseOver start folded: open them all, so the
	// whole body is in the list and selected.
	for pi, p := range b.a.msg.parts {
		if p.collapsible() {
			if b.a.reader.expanded == nil {
				b.a.reader.expanded = map[int]bool{}
			}
			b.a.reader.expanded[pi] = true
		}
	}
	b.frame()
	b.frame()

	// Scroll to the end: the last chunk is laid out and on screen.
	scrollToEnd(b)
	last := len(b.a.msg.blocks) - 1
	row, ok := rowOf(b, last)
	if !ok || row.top+row.height <= 0 || row.top >= b.h {
		t.Fatalf("last chunk %d not visible after scrolling: row %+v visible %v", last, row, ok)
	}
	if got := selectAll(b); got != strings.TrimRight(body, "\n") {
		t.Fatalf("select all copied %d bytes, body is %d", len(got), len(body))
	}
}

func TestWholeBodyEndMarkerIsDisplayed(t *testing.T) {
	const marker = "ZEBRA-MARKER-7731"
	body := strings.Join([]string{
		"intro",
		spacedText(10000),
		"> " + unspacedText(3000),
		"> more",
		unspacedText(10000),
		"tail words " + marker,
	}, "\n")
	b := newBody(t, 600, 400, body)
	checkWhole(t, b, body)
	for pi := range b.a.msg.parts {
		if b.a.msg.parts[pi].collapsible() {
			if b.a.reader.expanded == nil {
				b.a.reader.expanded = map[int]bool{}
			}
			b.a.reader.expanded[pi] = true
		}
	}
	b.frame()
	b.frame()

	last := len(b.a.msg.blocks) - 1
	if !strings.HasSuffix(b.a.msg.blocks[last].text, marker) {
		t.Fatalf("last chunk ends %q", b.a.msg.blocks[last].text[max(0, len(b.a.msg.blocks[last].text)-40):])
	}
	scrollToEnd(b)
	row, ok := rowOf(b, last)
	if !ok {
		t.Fatalf("last chunk %d is not laid out after scrolling", last)
	}
	// The marker's line, in screen coordinates, is inside the body.
	_, g := shapeAt(b, last)
	txt := b.a.msg.blocks[last].text
	mstart := utf8.RuneCountInString(txt) - utf8.RuneCountInString(marker)
	found := false
	b.a.reader.glyphs.spans(mstart, mstart+utf8.RuneCountInString(marker), func(s textSpan) {
		found = true
		if top, bot := row.top+s.bounds.Min.Y, row.top+s.bounds.Max.Y; bot <= 0 || top >= b.h {
			t.Fatalf("marker box %d..%d is off the %d px body", top, bot, b.h)
		}
	})
	if !found || len(g) == 0 {
		t.Fatal("the marker has no glyphs")
	}
	if got := selectAll(b); got != strings.TrimRight(body, "\n") {
		t.Fatalf("select all copied %d bytes, body is %d", len(got), len(body))
	}
	if !strings.HasSuffix(b.a.selectedText(), marker) {
		t.Fatal("selection does not end with the marker")
	}
}
