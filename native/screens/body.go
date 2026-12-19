package screens

import (
	"strings"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"golang.org/x/image/math/fixed"
)

// blockLines is how many lines of the body go into one selectable chunk. The
// reader list only lays out the visible chunks.
const blockLines = 24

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

// bodyChunk is up to blockLines lines of the body, ready to draw: the text
// exactly as in the message, one style per rune and the links in it.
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
		for k := i; k < j; k += blockLines {
			chunks = append(chunks, makeChunk(lines[k:min(k+blockLines, j)]))
		}
		p.end = len(chunks)
		parts = append(parts, p)
		i = j
	}
	return parts, chunks
}

func makeChunk(lines []string) bodyChunk {
	var c bodyChunk
	c.text = strings.Join(lines, "\n")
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

// paintStyled draws txt with the same shaping parameters a widget.Selectable
// with the given settings uses (so every glyph lands where the selectable
// thinks it is), switching the paint material per rune style. The selectable
// itself is laid out with a transparent material and only provides the size,
// the selection and the pointer handling.
func paintStyled(gtx layout.Context, sh *text.Shaper, fnt font.Font, size, lineHeight unit.Sp, lhScale float32,
	txt string, styles []style, mats *[nStyles]op.CallOp) {
	params := text.Parameters{
		Font:            fnt,
		PxPerEm:         fixed.I(gtx.Sp(size)),
		MaxWidth:        gtx.Constraints.Max.X,
		MinWidth:        gtx.Constraints.Min.X,
		Locale:          gtx.Locale,
		LineHeight:      fixed.I(gtx.Sp(lineHeight)),
		LineHeightScale: lhScale,
	}
	sh.LayoutString(params, txt)
	var line []text.Glyph
	var off f32.Point
	cur := stBase
	flush := func() {
		if len(line) == 0 {
			return
		}
		t := op.Affine(f32.AffineId().Offset(off)).Push(gtx.Ops)
		outline := clip.Outline{Path: sh.Shape(line)}.Op().Push(gtx.Ops)
		mats[cur].Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		outline.Pop()
		if call := sh.Bitmaps(line); call != (op.CallOp{}) {
			call.Add(gtx.Ops)
		}
		t.Pop()
		line = line[:0]
	}
	ri := 0
	for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
		st := stBase
		if ri < len(styles) {
			st = styles[ri]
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
		ri += int(g.Runes)
	}
	flush()
}
