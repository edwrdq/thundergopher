package screens

import (
	"image"
	"io"
	"math"
	"slices"
	"sort"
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
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"github.com/go-text/typesetting/segmenter"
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
	// upper says that head, at a soft wrap, is the end of the upper line and
	// not the start of the lower one: the two are the same rune offset.
	// hitUpper is that answer for the last posAt.
	upper, hitUpper bool
	// goal is the column (x in the chunk) that Up and Down aim for.
	goal    fixed.Int26_6
	hasGoal bool
}

func (s *bodySelection) clear() {
	s.anchor, s.head, s.dragging = bodyPos{}, bodyPos{}, false
	s.upper, s.hasGoal = false, false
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
	r.sel.hitUpper = false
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
		at := min(n, r.glyphs.runeAt(p.X, p.Y-row.top))
		lines := r.glyphs.lines()
		for i, l := range lines {
			if p.Y-row.top < l.bottom || i == len(lines)-1 {
				r.sel.hitUpper = l.soft && at == l.end
				break
			}
		}
		return bodyPos{row.chunk, at}, true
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
		s.upper, s.hasGoal = s.hitUpper, false
		switch {
		case e.Modifiers == key.ModShift:
			s.head = p
		case e.NumClicks == 2:
			txt := []rune(a.msg.blocks[p.chunk].text)
			s.anchor, s.head, s.upper = p, p, false
			for s.anchor.rune > 0 && !unicode.IsSpace(txt[s.anchor.rune-1]) {
				s.anchor.rune--
			}
			for s.head.rune < len(txt) && !unicode.IsSpace(txt[s.head.rune]) {
				s.head.rune++
			}
		case e.NumClicks >= 3:
			txt := []rune(a.msg.blocks[p.chunk].text)
			s.anchor, s.head, s.upper = p, p, false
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
				s.head, s.upper, s.hasGoal = p, s.hitUpper, false
			}
			s.dragging = e.Kind == pointer.Drag
		case pointer.Cancel:
			s.dragging = false
		}
	}
	if s.dragging {
		// The text may have scrolled under a pointer that did not move.
		if p, ok := a.posAt(gtx, s.pointer); ok {
			s.head, s.upper = p, s.hitUpper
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
			// The caret and the selection, as widget.Selectable did: with the
			// word modifier by word. Only asked for while the body has focus,
			// and none of these are in the keymap.
			key.Filter{Focus: s, Name: key.NameLeftArrow, Optional: key.ModShift | key.ModShortcutAlt},
			key.Filter{Focus: s, Name: key.NameRightArrow, Optional: key.ModShift | key.ModShortcutAlt},
			key.Filter{Focus: s, Name: key.NameUpArrow, Required: key.ModShift, Optional: key.ModShortcutAlt},
			key.Filter{Focus: s, Name: key.NameDownArrow, Required: key.ModShift, Optional: key.ModShortcutAlt},
			// Home and End also without Shift, as in widget.Selectable.
			key.Filter{Focus: s, Name: key.NameHome, Optional: key.ModShift},
			key.Filter{Focus: s, Name: key.NameEnd, Optional: key.ModShift},
			key.Filter{Focus: s, Name: key.NameHome, Required: key.ModShift | key.ModShortcut},
			key.Filter{Focus: s, Name: key.NameEnd, Required: key.ModShift | key.ModShortcut},
			// Without Shift these scroll the message.
			key.Filter{Focus: s, Name: key.NameUpArrow},
			key.Filter{Focus: s, Name: key.NameDownArrow},
			key.Filter{Focus: s, Name: key.NamePageUp},
			key.Filter{Focus: s, Name: key.NamePageDown},
		)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		if scrollsBody(ke) {
			a.scrollBody(gtx, h, ke.Name)
		} else if ke.Name != "A" && ke.Name != "C" && ke.Name != "X" {
			a.moveSelection(gtx, h, ke)
		} else if ke.Name == "A" {
			s.upper, s.hasGoal = false, false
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

// ---- keyboard scrolling ----

// scrollsBody reports whether k scrolls the message: PageUp and PageDown, and
// Up and Down without Shift.
func scrollsBody(k key.Event) bool {
	switch k.Name {
	case key.NamePageUp, key.NamePageDown:
		return true
	case key.NameUpArrow, key.NameDownArrow:
		return !k.Modifiers.Contain(key.ModShift)
	}
	return false
}

// scrollBody scrolls by one line (arrows) or by the body height less one line
// (PageUp and PageDown). The selection and its caret stay. h is the height of
// the body; the list stops at both ends when it lays out.
func (a *App) scrollBody(gtx layout.Context, h int, name key.Name) {
	r := &a.reader
	if len(r.vis) == 0 {
		return
	}
	th := a.Env.Th
	// The distance between two baselines, as the shaper computes it.
	scale := th.LineHeight
	if scale == 0 {
		scale = 1.2
	}
	d := max(1, int(math.Round(float64(gtx.Sp(th.FontSize))*float64(scale))))
	if name == key.NamePageUp || name == key.NamePageDown {
		d = max(d, h-d)
	}
	if name == key.NameUpArrow || name == key.NamePageUp {
		d = -d
	}
	r.scrollBy(d)
}

// scrollBy moves the body down by d pixels (negative: up).
func (r *readerState) scrollBy(d int) {
	r.list.Position.Offset += d
	r.list.Position.BeforeEnd = true
	// For a second key in the same frame.
	for i := range r.rows {
		r.rows[i].top -= d
	}
}

// ---- keyboard selection ----

// The keys that move the selection do what widget.Selectable's do (Gio v0.10.3 widget/selectable.go,
// processKey and command, and widget/text.go, MoveLines, MoveLineStart,
// MoveLineEnd and MoveWord), over the chunks on screen: a collapsed quote is
// stepped over, and chunks are joined by one newline, as in selectedText. Only
// the chunks the moving end is in are shaped.

// shown reports whether chunk ci is on a row: not in a collapsed quote.
func (a *App) shown(ci int) bool {
	parts := a.msg.parts
	pi := sort.Search(len(parts), func(i int) bool { return parts[i].end > ci })
	return pi < len(parts) && (!parts[pi].collapsible() || a.reader.expanded[pi])
}

// nextShown is the nearest shown chunk after (dir 1) or before (-1) ci.
func (a *App) nextShown(ci, dir int) (int, bool) {
	for ci += dir; ci >= 0 && ci < len(a.msg.blocks); ci += dir {
		if a.shown(ci) {
			return ci, true
		}
	}
	return 0, false
}

// chunkRunes is the runes of a chunk and its grapheme cluster boundaries,
// found for a window at a time.
type chunkRunes struct {
	r      []rune
	lo, hi int
	bound  []bool // bound[i-lo]: a cluster starts at rune i
}

// sureBoundary reports a boundary that needs no look at the neighbours: the
// ends of the text, beside a newline, or between two ASCII runes (the body has
// no carriage returns).
func (c *chunkRunes) sureBoundary(i int) bool {
	return i <= 0 || i >= len(c.r) || c.r[i-1] == '\n' || c.r[i] == '\n' || c.r[i-1] < 0x80 && c.r[i] < 0x80
}

// boundary reports whether a grapheme cluster starts at rune i.
func (c *chunkRunes) boundary(i int) bool {
	if c.sureBoundary(i) {
		return true
	}
	if i <= c.lo || i >= c.hi {
		c.lo, c.hi = i-1, i+1
		for !c.sureBoundary(c.lo) {
			c.lo--
		}
		for !c.sureBoundary(c.hi) {
			c.hi++
		}
		c.bound = make([]bool, c.hi-c.lo)
		var seg segmenter.Segmenter
		seg.Init(c.r[c.lo:c.hi])
		for it := seg.GraphemeIterator(); it.Next(); {
			c.bound[it.Grapheme().Offset] = true
		}
	}
	return c.bound[i-c.lo]
}

// mover moves the selection's head for one key press.
type mover struct {
	a     *App
	gtx   layout.Context
	runes map[int]*chunkRunes
}

func (m *mover) chunk(ci int) *chunkRunes {
	c := m.runes[ci]
	if c == nil {
		c = &chunkRunes{r: []rune(m.a.msg.blocks[ci].text)}
		m.runes[ci] = c
	}
	return c
}

// peek is the rune after p (dir 1) or before it (-1), if there is one.
func (m *mover) peek(p bodyPos, dir int) (rune, bool) {
	txt := m.chunk(p.chunk).r
	i := p.rune
	if dir < 0 {
		i--
	}
	if i >= 0 && i < len(txt) {
		return txt[i], true
	}
	_, ok := m.a.nextShown(p.chunk, dir)
	return '\n', ok
}

// step moves p by one grapheme cluster; at the edge of a chunk that is the
// newline to the next shown one.
func (m *mover) step(p bodyPos, dir int) bodyPos {
	c := m.chunk(p.chunk)
	if dir > 0 && p.rune < len(c.r) || dir < 0 && p.rune > 0 {
		p.rune += dir
		for !c.boundary(p.rune) {
			p.rune += dir
		}
		return p
	}
	ci, ok := m.a.nextShown(p.chunk, dir)
	if !ok {
		return p
	}
	if dir > 0 {
		return bodyPos{ci, 0}
	}
	return bodyPos{ci, len(m.chunk(ci).r)}
}

// word moves p past the spaces and the word in direction dir.
func (m *mover) word(p bodyPos, dir int) bodyPos {
	space := func(want bool) bool {
		r, ok := m.peek(p, dir)
		return ok && unicode.IsSpace(r) == want
	}
	for space(true) {
		p = m.step(p, dir)
	}
	p = m.step(p, dir)
	for space(false) {
		p = m.step(p, dir)
	}
	return p
}

// visLine is one line of a shaped chunk, as wrapped on screen.
type visLine struct {
	first, last int  // glyphs
	start, end  int  // runes; end is before the newline, if there is one
	soft        bool // wrapped: end is also the next line's start
	top, bottom int
}

// lines splits shaped text into its visual lines; at least one.
func (t shapedText) lines() []visLine {
	var out []visLine
	first := 0
	for i, sg := range t {
		r := glyphBox(sg.g)
		if i == first {
			out = append(out, visLine{first: i, start: sg.start, top: r.Min.Y, bottom: r.Max.Y})
		}
		l := &out[len(out)-1]
		l.top, l.bottom = min(l.top, r.Min.Y), max(l.bottom, r.Max.Y)
		if sg.g.Flags&text.FlagLineBreak == 0 && i < len(t)-1 {
			continue
		}
		l.last, l.end = i, sg.start
		if sg.g.Flags&text.FlagParagraphBreak == 0 {
			l.end += t.clusterRunes(i)
			l.soft = i < len(t)-1
		}
		first = i + 1
	}
	if out == nil {
		out = []visLine{{last: -1}}
	}
	return out
}

// lineOf is the line rune boundary at is on; upper chooses at a soft wrap.
func lineOf(lines []visLine, at int, upper bool) int {
	for i, l := range lines {
		if at < l.end || at == l.end && (upper || !l.soft) {
			return i
		}
	}
	return len(lines) - 1
}

// clusters calls f for each cluster of a line: its first rune, rune count and
// the x of its leading and trailing edges (leading is the right one in right
// to left text).
func (t shapedText) clusters(l visLine, f func(start, n int, lead, trail fixed.Int26_6)) {
	for i := l.first; i <= l.last; i++ {
		left, right := t[i].g.X, t[i].g.X+t[i].g.Advance
		for i < l.last && t[i].g.Flags&text.FlagClusterBreak == 0 {
			i++
			left, right = min(left, t[i].g.X), max(right, t[i].g.X+t[i].g.Advance)
		}
		if t[i].g.Flags&text.FlagTowardOrigin != 0 {
			left, right = right, left
		}
		f(t[i].start, t[i].runes, left, right)
	}
}

// xOf is the x of rune boundary at on line l.
func (t shapedText) xOf(l visLine, at int) fixed.Int26_6 {
	var x fixed.Int26_6
	found := false
	t.clusters(l, func(start, n int, lead, trail fixed.Int26_6) {
		switch {
		case found:
		case at == start:
			x, found = lead, true
		case at > start && at < start+n:
			x, found = lead+(trail-lead)*fixed.Int26_6(at-start)/fixed.Int26_6(n), true
		case at == start+n:
			x = trail
		}
	})
	return x
}

// atX is the grapheme boundary of line l closest to x; of two at the same x
// (a trimmed trailing space has no width) the later one.
func (t shapedText) atX(l visLine, x fixed.Int26_6, c *chunkRunes) int {
	at, best := l.start, fixed.Int26_6(math.MaxInt32)
	t.clusters(l, func(start, n int, lead, trail fixed.Int26_6) {
		for k := 0; k <= n; k++ {
			px := lead
			if n > 0 {
				px += (trail - lead) * fixed.Int26_6(k) / fixed.Int26_6(n)
			}
			d := max(px-x, x-px)
			if p := start + k; p <= l.end && d <= best && c.boundary(p) {
				at, best = p, d
			}
		}
	})
	return at
}

// farRight is the goal column after End: every Down or Up stays at line ends.
const farRight = fixed.Int26_6(math.MaxInt32 / 2)

// moveSelection applies Left, Right, Home, End or a Shift arrow. h is the
// height of the body. With Shift the selection is extended; without it both
// ends go to the new place (Selectable's selectionClear).
func (a *App) moveSelection(gtx layout.Context, h int, k key.Event) {
	r := &a.reader
	s := &r.sel
	if r.rowW.Max.X <= 0 || len(a.msg.blocks) == 0 {
		return // no text has been laid out
	}
	m := &mover{a: a, gtx: gtx, runes: map[int]*chunkRunes{}}
	m.gtx.Constraints = r.rowW
	dir := 1
	switch k.Name {
	case key.NameUpArrow, key.NameLeftArrow, key.NameHome:
		dir = -1
	}
	if (k.Name == key.NameLeftArrow || k.Name == key.NameRightArrow) && gtx.Locale.Direction.Progression() == system.TowardOrigin {
		dir = -dir
	}
	head := s.head
	// The end may be inside a quote folded since it was put there.
	if !a.shown(head.chunk) {
		ci, ok := a.nextShown(head.chunk, dir)
		d := dir
		if !ok {
			d = -dir
			if ci, ok = a.nextShown(head.chunk, d); !ok {
				return
			}
		}
		head = bodyPos{ci, 0}
		if d < 0 {
			head.rune = len(m.chunk(ci).r)
		}
		s.upper = false
	}
	// The last chunk shaped, kept for showHead: a long one is not cheap.
	var lines []visLine
	var size image.Point
	shaped := -1
	shape := func(ci int) {
		if ci != shaped {
			size, shaped = a.shapeChunk(m.gtx, ci), ci
			lines = r.glyphs.lines()
		}
	}
	vertical := false
	upper := false
	switch k.Name {
	case key.NameLeftArrow, key.NameRightArrow:
		if k.Modifiers.Contain(key.ModShortcutAlt) {
			head = m.word(head, dir)
		} else {
			head = m.step(head, dir)
		}
	case key.NameUpArrow, key.NameDownArrow:
		vertical = true
		shape(head.chunk)
		i := lineOf(lines, head.rune, s.upper)
		if !s.hasGoal {
			s.goal, s.hasGoal = r.glyphs.xOf(lines[i], head.rune), true
		}
		upper = s.upper
		i += dir
		if i < 0 || i >= len(lines) {
			ci, ok := a.nextShown(head.chunk, dir)
			if !ok {
				break // already on the first or last line
			}
			head.chunk = ci
			shape(ci)
			i = 0
			if dir < 0 {
				i = len(lines) - 1
			}
		}
		head.rune = r.glyphs.atX(lines[i], s.goal, m.chunk(head.chunk))
		upper = lines[i].soft && head.rune == lines[i].end
	case key.NameHome, key.NameEnd:
		s.goal, s.hasGoal = 0, true
		if dir > 0 {
			s.goal = farRight
		}
		if k.Modifiers.Contain(key.ModShortcut) {
			// The first or last shown chunk.
			from := -1
			if dir > 0 {
				from = len(a.msg.blocks)
			}
			ci, ok := a.nextShown(from, -dir)
			if !ok {
				return
			}
			head = bodyPos{ci, 0}
			if dir > 0 {
				head.rune = len(m.chunk(ci).r)
			}
			break
		}
		shape(head.chunk)
		l := lines[lineOf(lines, head.rune, s.upper)]
		head.rune = l.start
		if dir > 0 {
			head.rune, upper = l.end, l.soft
		}
	}
	s.head, s.upper = head, upper
	if !vertical && k.Name != key.NameHome && k.Name != key.NameEnd {
		s.hasGoal = false
	}
	if !k.Modifiers.Contain(key.ModShift) {
		s.anchor = head
	}
	shape(head.chunk)
	a.showHead(h, dir, lines, size)
}

// showHead scrolls so the line of the moving end is in view. dir is the way it
// moved: a chunk that is off screen comes in at that edge. lines and size are
// those of the chunk it is in.
func (a *App) showHead(h, dir int, lines []visLine, size image.Point) {
	r := &a.reader
	ci := r.sel.head.chunk
	l := lines[lineOf(lines, r.sel.head.rune, r.sel.upper)]
	for _, row := range r.rows {
		if row.chunk != ci {
			continue
		}
		d := 0
		switch {
		case row.top+l.top < 0:
			d = row.top + l.top
		case row.top+l.bottom > h:
			d = row.top + l.bottom - h
		}
		if d != 0 {
			r.scrollBy(d)
		}
		return
	}
	i := slices.IndexFunc(r.vis, func(v visItem) bool { return v.chunk == ci })
	if i < 0 {
		return
	}
	off := l.top
	if dir > 0 {
		off = l.bottom - h
	}
	r.list.Position.First, r.list.Position.Offset, r.list.Position.BeforeEnd = i, off, true
	r.rows = append(r.rows[:0], bodyRow{chunk: ci, top: -off, height: size.Y})
}
