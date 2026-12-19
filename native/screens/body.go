package screens

import (
	"image"
	"io"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"golang.org/x/image/math/fixed"
)

// blockLines is how many lines of the body go into one chunk. The reader list
// only shapes and draws the visible chunks; selection spans them.
const blockLines = 24

// chunkBytes ends a chunk early when its lines are long. A visible chunk is
// shaped and painted whole, off-screen lines included, so this bounds the
// memory and time of a frame (docs/native-memory.md). Chunks only break
// between lines: a single longer line stays one chunk.
const chunkBytes = 800

// collapseOver is the quoted block size above which a block starts collapsed.
const collapseOver = 3

// style is how one rune of the body is drawn.
type style uint8

const (
	stBase   style = iota // normal text
	stQuote1              // quoted once (> ...)
	stQuote2              // quoted twice or more (> > ...)
	stLink                // a link
	nStyles
)

// linkRange is a link inside a chunk, in runes of the chunk text.
type linkRange struct {
	start, end int
	url        string
}

// bodyChunk is a few lines of the body (see blockLines and chunkBytes), ready
// to draw: the text exactly as in the message, one style per rune and the
// links in it.
type bodyChunk struct {
	text   string
	styles []style
	links  []linkRange
}

// bodyPart is a run of plain lines or a run of quoted lines. chunks[first:end]
// are its chunks.
type bodyPart struct {
	quote      bool
	lines      int
	first, end int
}

// collapsible reports whether the part gets a "+ N quoted lines" toggle.
func (p bodyPart) collapsible() bool { return p.quote && p.lines > collapseOver }

// quoteDepth is the nesting of a quoted line: the number of ">" in its prefix
// (spaces allowed between them), 0 for a normal line.
func quoteDepth(line string) int {
	d := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ', '\t':
		case '>':
			d++
		default:
			return d
		}
	}
	return d
}

// buildBody splits a body into parts and chunks. It does all the text work
// (quote depth, links, styles) so the frame loop only draws.
func buildBody(body string) ([]bodyPart, []bodyChunk) {
	body = strings.TrimRight(body, "\n")
	if body == "" {
		return nil, nil
	}
	lines := strings.Split(body, "\n")
	var parts []bodyPart
	var chunks []bodyChunk
	for i := 0; i < len(lines); {
		quote := quoteDepth(lines[i]) > 0
		j := i
		for j < len(lines) && (quoteDepth(lines[j]) > 0) == quote {
			j++
		}
		p := bodyPart{quote: quote, lines: j - i, first: len(chunks)}
		for k := i; k < j; {
			end := chunkEnd(lines[:j], k)
			chunks = append(chunks, makeChunk(lines[k:end]))
			k = end
		}
		p.end = len(chunks)
		parts = append(parts, p)
		i = j
	}
	return parts, chunks
}

// chunkEnd is where the chunk that starts at lines[start] ends. Empty lines
// cost nothing and never make a chunk of their own.
func chunkEnd(lines []string, start int) int {
	end, size := start+1, len(lines[start])
	for end < len(lines) && end-start < blockLines &&
		(size == 0 || lines[end] == "" || size+1+len(lines[end]) <= chunkBytes) {
		size += 1 + len(lines[end])
		end++
	}
	return end
}

func makeChunk(lines []string) bodyChunk {
	var c bodyChunk
	c.text = strings.Join(lines, "\n")
	if len(lines) == 1 {
		// Join returns the line itself, a slice of the whole body. The shaper
		// caches the text it shapes, which would keep the body alive after
		// the message is closed.
		c.text = strings.Clone(c.text)
	}
	c.styles = make([]style, 0, utf8.RuneCountInString(c.text))
	off := 0 // rune offset of the current line
	for li, line := range lines {
		base := stBase
		switch d := quoteDepth(line); {
		case d == 1:
			base = stQuote1
		case d > 1:
			base = stQuote2
		}
		n := utf8.RuneCountInString(line)
		for k := 0; k < n; k++ {
			c.styles = append(c.styles, base)
		}
		if li < len(lines)-1 {
			c.styles = append(c.styles, base) // the newline
		}
		for _, m := range findLinks(line) {
			s := off + utf8.RuneCountInString(line[:m.Start])
			e := s + utf8.RuneCountInString(m.Text)
			for k := s; k < e; k++ {
				c.styles[k] = stLink
			}
			c.links = append(c.links, linkRange{start: s, end: e, url: m.URL})
		}
		off += n + 1
	}
	return c
}

// shapedGlyph is a glyph with the runes of the cluster it belongs to.
type shapedGlyph struct {
	g text.Glyph
	// start is the first rune of the cluster; runes is its length, set on the
	// cluster's last glyph only (as text.Glyph.Runes).
	start, runes int
}

// shapedText is one chunk after shaping: what is needed to draw it, to find
// the rune under the pointer and to outline a range of runes. widget.Selectable
// cannot do this across chunks, and has no public hit test.
type shapedText []shapedGlyph

// shape fills t and returns the size of the text, measured the way
// widget.Label and widget.Selectable measure it.
func (t *shapedText) shape(gtx layout.Context, sh *text.Shaper, fnt font.Font, size, lineHeight unit.Sp, lhScale float32, txt string) image.Point {
	sh.LayoutString(text.Parameters{
		Font:            fnt,
		PxPerEm:         fixed.I(gtx.Sp(size)),
		MaxWidth:        gtx.Constraints.Max.X,
		MinWidth:        gtx.Constraints.Min.X,
		Locale:          gtx.Locale,
		LineHeight:      fixed.I(gtx.Sp(lineHeight)),
		LineHeightScale: lhScale,
	}, txt)
	*t = (*t)[:0]
	var bounds image.Rectangle
	runes := 0
	// Glyphs arrive in logical order, right-to-left runs included (their X
	// goes down), as widget's own glyph index assumes.
	for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
		r := glyphBox(g)
		if len(*t) == 0 {
			bounds = r
		} else {
			bounds.Min.X, bounds.Min.Y = min(bounds.Min.X, r.Min.X), min(bounds.Min.Y, r.Min.Y)
			bounds.Max.X, bounds.Max.Y = max(bounds.Max.X, r.Max.X), max(bounds.Max.Y, r.Max.Y)
		}
		*t = append(*t, shapedGlyph{g: g, start: runes, runes: int(g.Runes)})
		runes += int(g.Runes)
	}
	return bounds.Size()
}

// glyphBox is the logical box of a glyph: its advance by its line height.
func glyphBox(g text.Glyph) image.Rectangle {
	return image.Rect(g.X.Floor(), int(g.Y)-g.Ascent.Ceil(), (g.X + g.Advance).Ceil(), int(g.Y)+g.Descent.Ceil())
}

// textSpan is the box of a run of adjacent glyphs on one line.
type textSpan struct {
	bounds   image.Rectangle
	baseline int
}

// spans calls f for the boxes that cover runes [start, end).
func (t shapedText) spans(start, end int, f func(textSpan)) {
	var s textSpan
	open := false
	for _, sg := range t {
		g := sg.g
		in := sg.start >= start && sg.start < end
		if in && g.Advance > 0 {
			r := glyphBox(g)
			if !open {
				s, open = textSpan{bounds: r, baseline: int(g.Y)}, true
			} else {
				s.bounds = s.bounds.Union(r)
			}
		}
		if open && (!in || g.Flags&text.FlagLineBreak != 0) {
			f(s)
			open = false
		}
	}
	if open {
		f(s)
	}
}

// runeAt is the rune boundary nearest to (x, y): on the line at that height
// (the first or last line beyond the text), beside the cluster closest to x, on
// the side x is on.
func (t shapedText) runeAt(x, y int) int {
	fx := fixed.I(x)
	for first := 0; first < len(t); {
		last := first
		for last < len(t)-1 && t[last].g.Flags&text.FlagLineBreak == 0 {
			last++
		}
		end := t[last]
		if y >= int(end.g.Y)+end.g.Descent.Ceil() && last < len(t)-1 {
			first = last + 1
			continue
		}
		at, best := end.start, fixed.Int26_6(math.MaxInt32)
		for i := first; i <= last; i++ {
			g := t[i].g
			// A newline has no width: the line ends before it.
			if g.Flags&text.FlagParagraphBreak != 0 {
				continue
			}
			dist := max(g.X-fx, fx-g.X-g.Advance, 0)
			if dist >= best {
				continue
			}
			best, at = dist, t[i].start
			// Past the middle of a glyph is after it, which in right-to-left
			// text is its left half.
			if (fx >= g.X+g.Advance/2) != (g.Flags&text.FlagTowardOrigin != 0) {
				at += t.clusterRunes(i)
			}
		}
		return at
	}
	return 0
}

// clusterRunes is the rune length of the cluster glyph i belongs to.
func (t shapedText) clusterRunes(i int) int {
	for i < len(t)-1 && t[i].g.Flags&text.FlagClusterBreak == 0 {
		i++
	}
	return t[i].runes
}

// paintStyled draws shaped text, switching the paint material per rune style.
func paintStyled(gtx layout.Context, sh *text.Shaper, t shapedText, styles []style, mats *[nStyles]op.CallOp) {
	var line []text.Glyph
	var off f32.Point
	cur := stBase
	flush := func() {
		if len(line) == 0 {
			return
		}
		tr := op.Affine(f32.AffineId().Offset(off)).Push(gtx.Ops)
		outline := clip.Outline{Path: sh.Shape(line)}.Op().Push(gtx.Ops)
		mats[cur].Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		outline.Pop()
		if call := sh.Bitmaps(line); call != (op.CallOp{}) {
			call.Add(gtx.Ops)
		}
		tr.Pop()
		line = line[:0]
	}
	for _, sg := range t {
		g := sg.g
		st := stBase
		if sg.start < len(styles) {
			st = styles[sg.start]
		}
		if len(line) > 0 && st != cur {
			flush()
		}
		if len(line) == 0 {
			off = f32.Point{X: float32(g.X) / 64, Y: float32(g.Y)}
			cur = st
		}
		line = append(line, g)
		if g.Flags&text.FlagLineBreak != 0 {
			flush()
		}
	}
	flush()
}

// ---- selection ----

// bodyPos is a place in the body: a rune boundary of a chunk.
type bodyPos struct{ chunk, rune int }

func (p bodyPos) before(q bodyPos) bool {
	return p.chunk < q.chunk || p.chunk == q.chunk && p.rune < q.rune
}

// bodyRow is a visible chunk row of the last frame, in body coordinates.
type bodyRow struct{ chunk, top, height int }

// bodySelection is the selected range of the body, across chunks. Its address
// is the body's event and focus tag.
type bodySelection struct {
	anchor, head bodyPos
	dragging     bool
	pointer      image.Point // last drag position
	scrolled     time.Time   // last automatic scroll step
	click        gesture.Click
	drag         gesture.Drag
}

func (s *bodySelection) clear() {
	s.anchor, s.head, s.dragging = bodyPos{}, bodyPos{}, false
}

// add registers the selection's input area in the current clip.
func (s *bodySelection) add(gtx layout.Context) {
	event.Op(gtx.Ops, s)
	pointer.CursorText.Add(gtx.Ops)
	s.click.Add(gtx.Ops)
	s.drag.Add(gtx.Ops)
}

// span is the selection with its ends in order.
func (s *bodySelection) span() (from, to bodyPos) {
	if s.head.before(s.anchor) {
		return s.head, s.anchor
	}
	return s.anchor, s.head
}

// within is the selected rune range of chunk ci.
func (s *bodySelection) within(ci int) (start, end int, ok bool) {
	from, to := s.span()
	if from == to || ci < from.chunk || ci > to.chunk {
		return 0, 0, false
	}
	start, end = 0, math.MaxInt
	if ci == from.chunk {
		start = from.rune
	}
	if ci == to.chunk {
		end = to.rune
	}
	return start, end, start < end
}

// posAt is the body position under p, from the rows of the last frame.
func (a *App) posAt(gtx layout.Context, p image.Point) (bodyPos, bool) {
	r := &a.reader
	for i, row := range r.rows {
		if p.Y >= row.top+row.height && i < len(r.rows)-1 {
			continue
		}
		n := utf8.RuneCountInString(a.msg.blocks[row.chunk].text)
		switch {
		case p.Y < row.top:
			return bodyPos{row.chunk, 0}, true
		case p.Y >= row.top+row.height:
			return bodyPos{row.chunk, n}, true
		}
		gtx.Constraints = r.rowW
		a.shapeChunk(gtx, row.chunk)
		return bodyPos{row.chunk, min(n, r.glyphs.runeAt(p.X, p.Y-row.top))}, true
	}
	return bodyPos{}, false
}

// autoScrollEvery paces scrolling while a selection is dragged past an edge.
const autoScrollEvery = 30 * time.Millisecond

// updateSelection applies this frame's pointer and key events to the
// selection. h is the height of the body.
func (a *App) updateSelection(gtx layout.Context, h int) {
	r := &a.reader
	s := &r.sel
	for {
		e, ok := s.click.Update(gtx.Source)
		if !ok {
			break
		}
		if !(e.Kind == gesture.KindPress && e.Source == pointer.Mouse || e.Kind == gesture.KindClick && e.Source != pointer.Mouse) {
			continue
		}
		p, ok := a.posAt(gtx, e.Position)
		if !ok {
			continue
		}
		gtx.Execute(key.FocusCmd{Tag: s})
		s.dragging, s.pointer = false, e.Position
		switch {
		case e.Modifiers == key.ModShift:
			s.head = p
		case e.NumClicks == 2:
			txt := []rune(a.msg.blocks[p.chunk].text)
			s.anchor, s.head = p, p
			for s.anchor.rune > 0 && !unicode.IsSpace(txt[s.anchor.rune-1]) {
				s.anchor.rune--
			}
			for s.head.rune < len(txt) && !unicode.IsSpace(txt[s.head.rune]) {
				s.head.rune++
			}
		case e.NumClicks >= 3:
			txt := []rune(a.msg.blocks[p.chunk].text)
			s.anchor, s.head = p, p
			for s.anchor.rune > 0 && txt[s.anchor.rune-1] != '\n' {
				s.anchor.rune--
			}
			for s.head.rune < len(txt) && txt[s.head.rune] != '\n' {
				s.head.rune++
			}
		default:
			s.anchor, s.head = p, p
			s.dragging = e.Source == pointer.Mouse
		}
	}
	for {
		e, ok := s.drag.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		if !s.dragging {
			continue
		}
		switch e.Kind {
		case pointer.Drag, pointer.Release:
			s.pointer = e.Position.Round()
			if p, ok := a.posAt(gtx, s.pointer); ok {
				s.head = p
			}
			s.dragging = e.Kind == pointer.Drag
		case pointer.Cancel:
			s.dragging = false
		}
	}
	if s.dragging {
		// The text may have scrolled under a pointer that did not move.
		if p, ok := a.posAt(gtx, s.pointer); ok {
			s.head = p
		}
		edge, d := gtx.Dp(8), 0
		switch {
		case s.pointer.Y < edge:
			d = max(s.pointer.Y-edge, -h/4)
		case s.pointer.Y > h-edge:
			d = min(s.pointer.Y-(h-edge), h/4)
		}
		if d != 0 {
			if gtx.Now.Sub(s.scrolled) >= autoScrollEvery {
				s.scrolled = gtx.Now
				r.list.Position.Offset += d
				r.list.Position.BeforeEnd = true
			}
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(autoScrollEvery)})
		}
	}
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: s},
			key.Filter{Focus: s, Name: "C", Required: key.ModShortcut},
			key.Filter{Focus: s, Name: "X", Required: key.ModShortcut},
			key.Filter{Focus: s, Name: "A", Required: key.ModShortcut},
		)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		if ke.Name == "A" {
			if n := len(a.msg.blocks); n > 0 {
				s.anchor = bodyPos{}
				s.head = bodyPos{n - 1, utf8.RuneCountInString(a.msg.blocks[n-1].text)}
			}
		} else if txt := a.selectedText(); txt != "" {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(txt))})
		}
	}
}

// selectedText is the selected part of the body as it is shown: the lines of a
// collapsed quote are left out.
func (a *App) selectedText() string {
	r := &a.reader
	var b strings.Builder
	n := 0
	for pi, p := range a.msg.parts {
		if p.collapsible() && !r.expanded[pi] {
			continue
		}
		for ci := p.first; ci < p.end; ci++ {
			from, to := r.sel.span()
			if from == to || ci < from.chunk || ci > to.chunk {
				continue
			}
			txt := []rune(a.msg.blocks[ci].text)
			start, end := 0, len(txt)
			if ci == from.chunk {
				start = min(from.rune, end)
			}
			if ci == to.chunk {
				end = min(to.rune, end)
			}
			if n > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(string(txt[start:max(start, end)]))
			n++
		}
	}
	return b.String()
}
