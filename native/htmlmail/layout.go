package htmlmail

import (
	"image/color"
	"strings"
	"unicode/utf8"
)

// layouter turns a box tree into a Doc.
//
// Every box is measured once and laid out once. Moving what is already placed
// (a cell to the middle of its row) is noted and carried out for all of them
// in one pass at the end. So the work grows with the size of the page, not
// with how deep it is nested.
type layouter struct {
	d     *Doc
	page  *Page
	m     *measure
	looks map[look]int32
	text  strings.Builder
	moves []move
	line  []item // scratch
}

// mark is a position in the display list.
type mark struct{ rects, runs, hits int }

func (l *layouter) mark() mark { return mark{len(l.d.rects), len(l.d.runs), len(l.d.hits)} }

type move struct {
	from, to mark
	dy       float32
}

func (l *layouter) move(from, to mark, dy float32) {
	if dy != 0 && from != to {
		l.moves = append(l.moves, move{from, to, dy})
	}
}

// settle carries out the moves.
func (l *layouter) settle() {
	if len(l.moves) == 0 {
		return
	}
	d := l.d
	// Differences: what is added from an index on.
	r, t, h := make([]float64, len(d.rects)+1), make([]float64, len(d.runs)+1), make([]float64, len(d.hits)+1)
	for _, m := range l.moves {
		dy := float64(m.dy)
		r[m.from.rects] += dy
		r[m.to.rects] -= dy
		t[m.from.runs] += dy
		t[m.to.runs] -= dy
		h[m.from.hits] += dy
		h[m.to.hits] -= dy
	}
	var sum float64
	for i := range d.rects {
		sum += r[i]
		d.rects[i].y += float32(sum)
	}
	sum = 0
	for i := range d.runs {
		sum += t[i]
		d.runs[i].base += float32(sum)
	}
	sum = 0
	for i := range d.hits {
		sum += h[i]
		d.hits[i].y += float32(sum)
	}
}

func (l *layouter) rect(x, y, w, h float32, radius corners, c color.NRGBA) int {
	l.d.rects = append(l.d.rects, rect{x: x, y: y, w: w, h: h, radius: radius, c: c})
	return len(l.d.rects) - 1
}

// ---- box tree ----

func isBlock(b *box) bool {
	if b.block == unknown {
		is := false
		switch {
		case b.textual || b.br || b.wbr:
		case b.st.disp == dInline:
			if b.img == 0 {
				for _, k := range b.kids {
					is = is || isBlock(k)
				}
			}
		case b.st.disp != dInlineBlock:
			is = true
		}
		b.block = memoOf(is)
	}
	return b.block == yes
}

func isBlank(b *box) bool {
	if b.blank == unknown {
		is := false
		switch {
		case b.textual:
			is = b.st.ws != wsPre && b.st.ws != wsPreWrap && strings.Trim(b.text, " \n\t\r\f") == ""
		case b.br || b.img != 0:
		case b.st.disp == dInline:
			is = b.st.edges(0) == 0
			for _, k := range b.kids {
				is = is && isBlank(k)
			}
		}
		b.blank = memoOf(is)
	}
	return b.blank == yes
}

// anonymous is a box for loose content of p.
func anonymous(p *box, disp display, kids []*box) *box {
	st := p.st.inherited()
	st.disp = disp
	return &box{st: &st, kids: kids, href: p.href, span: 1, rows: 1}
}

// flow makes the kids of a block all blocks or all inline.
func flow(b *box) {
	if b.flowed {
		return
	}
	b.flowed = true
	any, parts := false, false
	for _, k := range b.kids {
		any = any || isBlock(k)
		parts = parts || k.st.disp >= dGroup && k.st.disp <= dColumns && !k.textual
	}
	if parts {
		wrapParts(b)
	}
	if !any {
		return
	}
	var out, run []*box
	flush := func() {
		for _, k := range run {
			if !isBlank(k) {
				out = append(out, anonymous(b, dBlock, run))
				break
			}
		}
		run = nil
	}
	for _, k := range b.kids {
		if !isBlock(k) {
			run = append(run, k)
			continue
		}
		flush()
		if k.st.disp == dInline { // an inline element around blocks
			st := *k.st
			st.disp = dBlock
			c := *k
			c.st = &st
			k = &c
		}
		out = append(out, k)
	}
	flush()
	b.kids = out
}

// wrapParts puts rows and cells that are outside a table (made with display)
// into one.
func wrapParts(b *box) {
	var out []*box
	var parts []*box
	flush := func() {
		if len(parts) > 0 {
			out = append(out, anonymous(b, dTable, parts))
			parts = nil
		}
	}
	for _, k := range b.kids {
		switch {
		case k.st.disp >= dGroup && k.st.disp <= dColumns && !k.textual:
			parts = append(parts, k)
		case len(parts) > 0 && isBlank(k):
		default:
			flush()
			out = append(out, k)
		}
	}
	flush()
	b.kids = out
}

// ---- margins ----

// margins returns the vertical margins of a block, joined with those of its
// first and last child where nothing is in between.
func (l *layouter) margins(b *box, base float32) (float32, float32) {
	if b.margined {
		return b.mt, b.mb
	}
	b.margined = true
	st := b.st
	b.mt, b.mb = st.mar[top].of(base), st.mar[bottom].of(base)
	if st.disp != dBlock || b.img != 0 {
		return b.mt, b.mb
	}
	flow(b)
	if n := len(b.kids); n > 0 && isBlock(b.kids[0]) {
		if joinsTop(st, base) {
			t, _ := l.margins(b.kids[0], base)
			b.mt = max(b.mt, t)
		}
		if joinsBottom(st, base) {
			_, t := l.margins(b.kids[n-1], base)
			b.mb = max(b.mb, t)
		}
	}
	return b.mt, b.mb
}

func joinsTop(st *style, base float32) bool {
	return st.disp == dBlock && st.bw[top] == 0 && st.pad[top].of(base) == 0
}

func joinsBottom(st *style, base float32) bool {
	return st.disp == dBlock && st.bw[bottom] == 0 && st.pad[bottom].of(base) == 0 && st.h.u != uPx
}

// ---- widths ----

// widths returns the narrowest and the widest useful width of b, padding and
// border included, margins not.
func (l *layouter) widths(b *box) (float32, float32) {
	if b.measured {
		return b.min, b.max
	}
	b.measured = true
	st := b.st
	var lo, hi float32
	switch {
	case b.img != 0:
		w, _ := l.imageSize(b, 0)
		lo, hi = w, w
		if st.w.u == uPct || st.maxw.u == uPct {
			lo = 0
		}
		b.min, b.max = lo, max(lo, hi)
		return b.min, b.max
	case st.disp == dTable:
		lo, hi = l.tableWidths(b)
	default:
		flow(b)
		if len(b.kids) > 0 && isBlock(b.kids[0]) {
			for _, k := range b.kids {
				a, z := l.widths(k)
				m := k.st.mar[left].of(0) + k.st.mar[right].of(0)
				lo, hi = max(lo, a+m), max(hi, z+m)
			}
			break
		}
		var line, word float32
		for _, it := range l.itemsOf(b) {
			if it.kind == itemBreak {
				hi, line, word = max(hi, line), 0, 0
				continue
			}
			a, z := it.w, it.w
			switch it.kind {
			case itemBox:
				a, z = l.widths(it.box)
				m := it.box.st.mar[left].of(0) + it.box.st.mar[right].of(0)
				a, z = a+m, z+m
			case itemText:
				// A long word is broken rather than let it stretch the page.
				a = min(a, longWord*it.st.size)
			}
			if it.brk {
				word = 0
			} else {
				word += it.space
			}
			if line > 0 {
				line += it.space
			}
			word += a
			line += z
			lo = max(lo, word)
		}
		hi = max(hi, line)
	}
	p := st.edges(0)
	if st.disp != dTable {
		lo, hi = lo+p, hi+p
	}
	if st.w.u == uPx {
		w := st.w.v
		if !st.borderBox {
			w += p
		}
		switch st.disp {
		case dTable: // never narrower than its content
			lo = max(lo, w)
			hi = lo
		case dCell: // may be squeezed to its content
			hi = max(lo, w)
		default:
			lo, hi = w, w
		}
	}
	if st.maxw.u == uPx && st.disp != dTable {
		m := st.maxw.v
		if !st.borderBox {
			m += p
		}
		lo, hi = min(lo, m), min(hi, m)
	}
	b.min, b.max = lo, max(lo, hi)
	return b.min, b.max
}

// outer is the width of block b, padding and border included, in a container
// of width cw.
func (l *layouter) outer(b *box, cw float32) float32 {
	st := b.st
	free := max(0, cw-st.mar[left].of(cw)-st.mar[right].of(cw))
	if b.img != 0 {
		w, _ := l.imageSize(b, cw)
		return w
	}
	p := st.edges(cw)
	if st.borderBox {
		p = 0
	}
	w := free
	set := st.w.u == uPx || st.w.u == uPct
	if set {
		w = st.w.of(cw) + p
	}
	if st.disp == dTable || st.disp == dInlineBlock {
		lo, hi := l.widths(b)
		if !set {
			w = max(lo, min(hi, free))
		} else if st.disp == dTable {
			w = max(w, lo)
		}
	}
	if st.maxw.u == uPx || st.maxw.u == uPct {
		w = min(w, st.maxw.of(cw)+p)
		if st.disp == dTable {
			lo, _ := l.widths(b)
			w = max(w, lo)
		}
	}
	return max(w, st.bw[left]+st.bw[right])
}

// imageSize is the display size of a picture in a container of width cw.
func (l *layouter) imageSize(b *box, cw float32) (w, h float32) {
	im := l.page.images[b.img-1]
	st := b.st
	iw, ih := float32(im.w), float32(im.h)
	setW := st.w.u == uPx || st.w.u == uPct && cw > 0
	setH := st.h.u == uPx
	switch {
	case setW && setH:
		w, h = st.w.of(cw), st.h.v
	case setW:
		w = st.w.of(cw)
		h = w * ih / iw
	case setH:
		h = st.h.v
		w = h * iw / ih
	default:
		w, h = iw, ih
	}
	if m := st.maxw.of(cw); (st.maxw.u == uPx || st.maxw.u == uPct && cw > 0) && w > m && w > 0 {
		if !setH {
			h = h * m / w
		}
		w = m
	}
	return w, h
}

// ---- blocks ----

// place is where a laid out box is in the display list, for what is only known
// later: the height of the row.
type place struct {
	from, inner, to mark
	bg, ring        int // rect index, or -1
	side            [4]int
	y, h            float32
}

// block lays b out with its top left corner at x, y and width w, all without
// margins. It returns its height and the baseline of its last line (from y).
func (l *layouter) block(b *box, x, y, w float32) (h, base float32, p place) {
	st := b.st
	p = place{from: l.mark(), bg: -1, ring: -1, side: [4]int{-1, -1, -1, -1}, y: y}
	if b.img != 0 {
		_, h = l.imageSize(b, w)
		if st.w.u == uPct || st.maxw.u == uPct { // w is what the percentage gave
			iw, ih := l.imageSize(b, 0)
			if iw > 0 && st.h.u != uPx {
				h = ih * w / iw
			}
		}
		r := l.rect(x, y, w, h, st.radius, color.NRGBA{})
		l.d.rects[r].img = b.img
		l.hit(b.href, x, y, w, h)
		p.inner, p.to, p.h = l.mark(), l.mark(), h
		return h, h, p
	}
	if st.bg.A > 0 {
		p.bg = l.rect(x, y, w, 0, st.radius, st.bg)
	}
	if l.ringed(st) {
		p.ring = l.rect(x, y, w, 0, st.radius, st.bc[0])
		l.d.rects[p.ring].ring = st.bw[0]
	} else {
		for i := range st.bw {
			if st.sideShows(i) {
				p.side[i] = l.rect(x, y, 0, 0, corners{}, st.bc[i])
			}
		}
	}
	hit := -1
	if b.link {
		hit = len(l.d.hits)
		l.hit(b.href, x, y, w, 0)
	}
	p.inner = l.mark()
	padTop := st.bw[top] + st.pad[top].of(w)
	padBottom := st.bw[bottom] + st.pad[bottom].of(w)
	cx, cw := x+st.bw[left]+st.pad[left].of(w), max(0, w-st.edges(w))
	var ch float32
	if st.disp == dTable {
		fixed := float32(0)
		if st.h.u == uPx {
			fixed = max(0, st.h.v-padTop-padBottom)
		}
		ch, base = l.table(b, cx, y+padTop, cw, fixed)
	} else {
		ch, base = l.content(b, cx, y+padTop, cw)
	}
	base += padTop
	h = ch + padTop + padBottom
	if st.h.u == uPx && st.disp != dTable {
		want := st.h.v
		if !st.borderBox {
			want += padTop + padBottom
		}
		if b.clip {
			h = want
			l.clip(p.inner, y+h-padBottom)
		} else {
			h = max(h, want)
		}
	}
	l.resize(&p, x, w, h, st)
	if hit >= 0 {
		l.d.hits[hit].h = h
	}
	p.to = l.mark()
	return h, base, p
}

// ringed reports whether the border can be drawn as one outline.
func (l *layouter) ringed(st *style) bool {
	for i := range st.bw {
		if st.bw[i] != st.bw[0] || st.bc[i] != st.bc[0] {
			return false
		}
	}
	return st.sideShows(0)
}

// resize sets the height of a box's background and border.
func (l *layouter) resize(p *place, x, w, h float32, st *style) {
	p.h = h
	rs := l.d.rects
	if p.bg >= 0 {
		rs[p.bg].h = h
	}
	if p.ring >= 0 {
		rs[p.ring].h = h
	}
	set := func(i int, x, y, w, h float32) {
		if n := p.side[i]; n >= 0 {
			rs[n].x, rs[n].y, rs[n].w, rs[n].h = x, y, w, h
		}
	}
	set(top, x, p.y, w, st.bw[top])
	set(right, x+w-st.bw[right], p.y, st.bw[right], h)
	set(bottom, x, p.y+h-st.bw[bottom], w, st.bw[bottom])
	set(left, x, p.y, st.bw[left], h)
}

// clip drops the last lines of text down to limit.
func (l *layouter) clip(from mark, limit float32) {
	d := l.d
	for n := len(d.runs); n > from.runs; n-- {
		if r := &d.runs[n-1]; r.base+d.looks[r.look].size*l.m.desc <= limit+1 {
			break
		}
		d.runs = d.runs[:n-1]
	}
}

func (l *layouter) hit(href int32, x, y, w, h float32) {
	if href > 0 {
		l.d.hits = append(l.d.hits, hit{x: x, y: y, w: w, h: h, href: href})
	}
}

// content lays out what is inside b in a column of width w. It returns the
// height and the baseline of the last line.
func (l *layouter) content(b *box, x, y, w float32) (float32, float32) {
	flow(b)
	if len(b.kids) == 0 || !isBlock(b.kids[0]) {
		return l.lines(b, x, y, w)
	}
	cy, prev, base := y, float32(0), float32(0)
	for i, k := range b.kids {
		st := k.st
		kw := l.outer(k, w)
		ml := st.mar[left].of(w)
		kx := x + ml
		if free := w - kw - ml - st.mar[right].of(w); free > 0 {
			autoL, autoR := st.mar[left].u == uAuto, st.mar[right].u == uAuto
			at := b.st.blockAlign
			if at == aStart && b.st.rtl {
				at = aRight
			}
			switch {
			case autoL && autoR:
				kx += free / 2
			case autoL:
				kx += free
			case autoR:
			case at == aCenter:
				kx += free / 2
			case at == aRight:
				kx += free
			}
		}
		mt, mb := l.margins(k, w)
		switch {
		case i > 0:
			cy += max(mt, prev)
		case !joinsTop(b.st, w):
			cy += mt
		}
		if k.marker != "" {
			l.marker(k, kx, cy)
		}
		h, kb, _ := l.block(k, kx, cy, kw)
		if kb > 0 {
			base = cy + kb - y
		}
		cy += h
		prev = mb
	}
	if !joinsBottom(b.st, w) {
		cy += prev
	}
	return cy - y, base
}

// marker draws the bullet or number of a list item left of it.
func (l *layouter) marker(b *box, x, y float32) {
	// It stands on the first line, below what padding there is.
	st := b.st
	for k := b; ; k = k.kids[0] {
		st = k.st
		y += st.bw[top] + st.pad[top].of(0)
		flow(k)
		if len(k.kids) == 0 || !isBlock(k.kids[0]) || k.kids[0].st.disp != dBlock || k.kids[0].img != 0 {
			break
		}
	}
	base := y + (st.lineHeight(l.m)+st.size*(l.m.asc-l.m.desc))/2
	if m := b.marker; m == markDisc || m == markCircle || m == markSquare {
		r := st.size * .17
		n := l.rect(x-st.size*.5-2*r-2, base-st.size*.3-r, 2*r, 2*r, corners{}, st.fg)
		if m != markSquare {
			l.d.rects[n].radius = corners{255, 255, 255, 255}
		}
		if m == markCircle {
			l.d.rects[n].ring = 1
		}
		return
	}
	w := l.m.width(b.marker, st.size, st.bold)
	l.run(b.marker, st, 0, x-w-st.size*.4, base, w)
}

// ---- inline content ----

type itemKind uint8

const (
	itemText  itemKind = iota
	itemBox            // an inline-block or a picture
	itemBreak          // <br> or a kept newline
	itemOpen           // the left edge of an inline element with padding, border or background
	itemClose
)

type item struct {
	kind  itemKind
	brk   bool // the line may break before it
	text  string
	st    *style
	box   *box
	href  int32
	w     float32
	space float32 // the collapsed space before it
}

// longWord is the length, in font sizes, from which a word may be broken
// anywhere: addresses mostly.
const longWord = 20

// tabWidth is what a tab is replaced by in preformatted text.
const tabWidth = "        "

type itemizer struct {
	l     *layouter
	out   []item
	space float32 // pending collapsed space
	brk   bool    // pending break opportunity
	start bool    // nothing on the line yet
}

func (l *layouter) itemsOf(b *box) []item {
	if !b.itemized {
		b.itemized = true
		z := itemizer{l: l, start: true}
		z.boxes(b.kids)
		b.items = z.out
	}
	return b.items
}

func (z *itemizer) add(it item) {
	it.space, it.brk = z.space, z.brk
	z.space, z.brk, z.start = 0, false, false
	z.out = append(z.out, it)
}

func (z *itemizer) newline(st *style) {
	z.out = append(z.out, item{kind: itemBreak, st: st})
	z.space, z.brk, z.start = 0, false, true
}

func (z *itemizer) boxes(kids []*box) {
	for _, k := range kids {
		st := k.st
		switch {
		case k.textual:
			z.words(k)
		case k.br:
			z.newline(st)
		case k.wbr:
			z.brk = true
		case k.img == 0 && st.disp == dInline:
			framed := st.bg.A > 0 || st.edges(0) > 0 || st.bw[top] > 0 || st.bw[bottom] > 0
			ml, mr := st.mar[left].of(0), st.mar[right].of(0)
			framed = framed || ml+mr > 0
			if framed {
				z.add(item{kind: itemOpen, st: st, href: k.href, w: ml + st.bw[left] + st.pad[left].of(0)})
			}
			z.boxes(k.kids)
			if framed {
				// The space before the edge stays pending: it goes outside.
				z.out = append(z.out, item{kind: itemClose, st: st, w: mr + st.bw[right] + st.pad[right].of(0)})
			}
		default:
			z.brk = z.brk || !z.start && st.wraps()
			z.add(item{kind: itemBox, st: st, box: k, href: k.href})
			z.brk = st.wraps()
		}
	}
}

func isSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '\f' }

// breaksAround reports scripts that are written without spaces.
func breaksAround(r rune) bool {
	return r >= 0x2E80 && r < 0xAC00 && r != 0x3000 || r >= 0xF900 && r < 0xFB00 || r >= 0xFF00 && r < 0xFFE0 || r >= 0x20000 && r < 0x40000
}

// notAtStart are marks that stay on the line of the character before.
const notAtStart = "、。，．！？：；）」』】〉》ー々"

// dropped are characters that draw nothing. Mail pads hidden text with them.
var dropped = strings.NewReplacer("\u00ad", "", "\ufeff", "", "\u034f", "", "\u2060", "", "\u2061", "", "\u2062", "", "\u2063", "", "\u2064", "")

func (z *itemizer) word(b *box, s string) {
	s = dropped.Replace(s)
	if s == "" {
		return
	}
	z.add(item{kind: itemText, text: s, st: b.st, href: b.href, w: z.l.m.width(s, b.st.size, b.st.bold)})
}

func (z *itemizer) words(b *box) {
	st, s := b.st, b.text
	if st.ws == wsPre || st.ws == wsPreWrap {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\t", tabWidth)
		for i := 0; len(s) > 0; i++ {
			line, rest, more := strings.Cut(s, "\n")
			if st.ws == wsPre {
				z.word(b, line)
			}
			for st.ws == wsPreWrap && line != "" {
				n := strings.IndexByte(line, ' ')
				if n < 0 {
					n = len(line)
				}
				for n < len(line) && line[n] == ' ' {
					n++
				}
				z.word(b, line[:n])
				z.brk = true
				line = line[n:]
			}
			if more {
				z.newline(st)
			}
			s = rest
		}
		return
	}
	for i := 0; i < len(s); {
		if isSpace(s[i]) {
			if s[i] == '\n' && st.ws == wsPreLine {
				z.newline(st)
			} else if !z.start {
				z.space = z.l.m.width(" ", st.size, st.bold)
				z.brk = z.brk || st.wraps()
			}
			i++
			continue
		}
		j := i
		for j < len(s) && !isSpace(s[j]) {
			r, n := utf8.DecodeRuneInString(s[j:])
			if r == 0x200B { // zero width space
				break
			}
			if breaksAround(r) {
				if j == i {
					j += n
					for j < len(s) {
						m, k := utf8.DecodeRuneInString(s[j:])
						if !strings.ContainsRune(notAtStart, m) {
							break
						}
						j += k
					}
				}
				break
			}
			j += n
			if r == '-' && j-i > 1 && j < len(s) && s[j]|0x20 >= 'a' && s[j]|0x20 <= 'z' {
				break
			}
		}
		if j == i { // zero width space
			z.brk = st.wraps()
			i += 3
			continue
		}
		first, _ := utf8.DecodeRuneInString(s[i:])
		if breaksAround(first) && !z.start {
			z.brk = z.brk || st.wraps()
		}
		z.word(b, s[i:j])
		if last := s[j-1]; j < len(s) && (last == '-' || breaksAround(first)) {
			z.brk = st.wraps()
		}
		i = j
	}
}

// inlineBox is an inline element with a background, border or padding, while
// the lines it is on are filled.
type inlineBox struct {
	st    *style
	href  int32
	x     float32
	rects int  // the first of the six reserved for the line
	first bool // the line has its left edge
}

// maxOpen bounds the inline boxes drawn on one line, so that the work per line
// is bounded too.
const maxOpen = 8

// lines fills lines of width w with the inline content of b.
func (l *layouter) lines(b *box, x, y, w float32) (float32, float32) {
	its := l.itemsOf(b)
	cy, base := y, float32(0)
	var open []inlineBox
	for i := 0; i < len(its); {
		// Find the end of the line, j, and what is on it.
		// The scratch list is taken away while a box on the line may need one.
		line := l.line[:0]
		l.line = nil
		var used float32
		j, last, lastLen, lastUsed := i, -1, 0, float32(0)
		for ; j < len(its) && its[j].kind != itemBreak; j++ {
			it := its[j]
			if it.kind == itemBox {
				st := it.box.st
				it.w = l.outer(it.box, w) + st.mar[left].of(w) + st.mar[right].of(w)
			}
			if len(line) == 0 {
				it.space = 0
			}
			if it.brk && len(line) > 0 {
				last, lastLen, lastUsed = j, len(line), used
			}
			if used+it.space+it.w > w+.5 && b.st.wraps() {
				if last > i {
					j, line, used = last, line[:lastLen], lastUsed
					break
				}
				if it.kind == itemText && it.w > w {
					// A word longer than the line: cut it.
					if n := l.m.fit(it.text, it.st.size, it.st.bold, w-used-it.space); n > 0 && n < len(it.text) {
						rest := its[j]
						rest.text, rest.brk, rest.space = it.text[n:], false, 0
						it.text = it.text[:n]
						it.w = l.m.width(it.text, it.st.size, it.st.bold)
						rest.w = max(0, rest.w-it.w)
						line = append(line, it)
						used += it.space + it.w
						its[j] = rest
						break
					}
				}
			}
			line = append(line, it)
			used += it.space + it.w
		}
		h, lb := l.placeLine(b, line, &open, x, cy, w, used)
		base = cy + lb - y
		cy += h
		l.line = line[:0]
		i = j
		if i < len(its) && its[i].kind == itemBreak {
			i++
		}
	}
	return cy - y, base
}

// extent is how far an item reaches above and below the baseline.
func (l *layouter) extent(st *style) (up, down float32) {
	lh := st.lineHeight(l.m)
	a, d := st.size*l.m.asc, st.size*l.m.desc
	half := (lh - a - d) / 2
	return a + half + st.raise, d + half - st.raise
}

type placedBox struct {
	mt, up, down float32
	at           place
	// floating boxes are aligned with the line, not with the baseline.
	floating, fromBottom bool
}

type fragment struct {
	inlineBox
	end  float32
	last bool // the line has its right edge
}

// placeLine draws one line with its top at y and returns its height and
// baseline.
func (l *layouter) placeLine(b *box, line []item, open *[]inlineBox, x, y, w, used float32) (height, base float32) {
	lx := x
	at := b.st.align
	if at == aStart && b.st.rtl {
		at = aRight
	}
	switch at {
	case aCenter:
		lx += max(0, w-used) / 2
	case aRight:
		lx += max(0, w-used)
	}
	// The line is never lower than one in the block's own font.
	up, down := l.extent(b.st)
	for i := range *open { // continued from the line before
		ib := &(*open)[i]
		ib.x, ib.first = lx, false
		l.reserve(ib)
	}
	var boxes []placedBox
	var frames []fragment
	cx := lx
	for k := range line {
		it := &line[k]
		cx += it.space
		switch it.kind {
		case itemText:
			a, d := l.extent(it.st)
			up, down = max(up, a), max(down, d)
		case itemOpen:
			if len(*open) < maxOpen {
				ib := inlineBox{st: it.st, href: it.href, x: cx + it.st.mar[left].of(0), first: true}
				l.reserve(&ib)
				*open = append(*open, ib)
			}
		case itemClose:
			if n := len(*open); n > 0 && (*open)[n-1].st == it.st {
				frames = append(frames, fragment{(*open)[n-1], cx + it.w - it.st.mar[right].of(0), true})
				*open = (*open)[:n-1]
			}
		case itemBox:
			pb := l.placeBox(b, it.box, cx, y, w, it.w)
			if !pb.floating {
				up, down = max(up, pb.up), max(down, pb.down)
			}
			boxes = append(boxes, pb)
		}
		cx += it.w
	}
	for i := range *open {
		frames = append(frames, fragment{(*open)[i], cx, false})
	}
	height = up + down
	for _, pb := range boxes {
		if pb.floating {
			height = max(height, pb.up+pb.down)
		}
	}
	for _, pb := range boxes {
		dy := up - pb.up
		if pb.fromBottom {
			dy = height - pb.up - pb.down
		} else if pb.floating {
			dy = 0
		}
		l.move(pb.at.from, pb.at.to, dy+pb.mt)
	}
	for i := range frames {
		l.frame(&frames[i], y+up)
	}
	// The text, words of the same style joined.
	cx = lx
	joined := false
	for k := range line {
		it := &line[k]
		cx += it.space
		if it.kind == itemText && it.st.size >= 1 && it.w > 0 {
			if joined && line[k-1].st == it.st && line[k-1].href == it.href {
				r := &l.d.runs[len(l.d.runs)-1]
				if it.space > 0 {
					l.text.WriteByte(' ')
					r.n++
				}
				l.text.WriteString(it.text)
				r.n += uint32(len(it.text))
				r.w = cx + it.w - r.x
				if it.href > 0 {
					l.d.hits[len(l.d.hits)-1].w = r.w
				}
			} else {
				l.run(it.text, it.st, it.href, cx, y+up-it.st.raise, it.w)
			}
			joined = true
		} else {
			joined = false
		}
		cx += it.w
	}
	return height, up
}

// placeBox lays out an inline-block or picture on a line whose top is y.
func (l *layouter) placeBox(b, k *box, x, y, w, kw float32) placedBox {
	st := k.st
	ml, mr := st.mar[left].of(w), st.mar[right].of(w)
	mt, mb := st.mar[top].of(w), st.mar[bottom].of(w)
	h, base, at := l.block(k, x+ml, y, kw-ml-mr)
	if base <= 0 || k.img != 0 || k.clip {
		base = h + mb
	}
	total := h + mt + mb
	pb := placedBox{mt: mt, at: at}
	switch st.valign {
	case vBaseline:
		pb.up = mt + base + b.st.raise
	case vMiddle:
		pb.up = total/2 + b.st.size*.25
	default:
		pb.floating, pb.fromBottom = true, st.valign == vBottom
	}
	pb.down = total - pb.up
	return pb
}

// reserve makes room in the display list for the frame of an inline element,
// under what is drawn on the line.
func (l *layouter) reserve(ib *inlineBox) {
	ib.rects = len(l.d.rects)
	for range 6 {
		l.rect(0, 0, 0, 0, corners{}, color.NRGBA{})
	}
}

// frame draws the background and border of an inline element on one line. Its
// padding does not make the line higher, as in browsers.
func (l *layouter) frame(f *fragment, base float32) {
	st := f.st
	base -= st.raise
	y0 := base - st.size*l.m.asc - st.pad[top].of(0) - st.bw[top]
	y1 := base + st.size*l.m.desc + st.pad[bottom].of(0) + st.bw[bottom]
	w, h := f.end-f.x, y1-y0
	if w <= 0 || h <= 0 {
		return
	}
	rs := l.d.rects[f.rects : f.rects+6]
	if st.bg.A > 0 {
		rs[0] = rect{x: f.x, y: y0, w: w, h: h, radius: st.radius, c: st.bg}
	}
	if f.first && f.last && l.ringed(st) {
		rs[1] = rect{x: f.x, y: y0, w: w, h: h, radius: st.radius, c: st.bc[0], ring: st.bw[0]}
	} else {
		bw := st.bw
		for i := range bw {
			if !st.sideShows(i) {
				bw[i] = 0
			}
		}
		rs[2] = rect{x: f.x, y: y0, w: w, h: bw[top], c: st.bc[top]}
		rs[3] = rect{x: f.x, y: y1 - bw[bottom], w: w, h: bw[bottom], c: st.bc[bottom]}
		if f.first {
			rs[4] = rect{x: f.x, y: y0, w: bw[left], h: h, c: st.bc[left]}
		}
		if f.last {
			rs[5] = rect{x: f.end - bw[right], y: y0, w: bw[right], h: h, c: st.bc[right]}
		}
	}
	l.hit(f.href, f.x, y0, w, h)
}

// run adds a piece of text.
func (l *layouter) run(s string, st *style, href int32, x, base, w float32) {
	k := look{fg: st.fg, size: st.size, bold: st.bold, italic: st.italic, under: st.under, strike: st.strike, rtl: st.rtl}
	i, ok := l.looks[k]
	if !ok {
		i = int32(len(l.d.looks))
		l.looks[k] = i
		l.d.looks = append(l.d.looks, k)
	}
	l.d.runs = append(l.d.runs, run{x: x, base: base, w: w, off: uint32(l.text.Len()), n: uint32(len(s)), look: i})
	l.text.WriteString(s)
	l.hit(href, x, base-st.size*l.m.asc, w, st.size*(l.m.asc+l.m.desc))
}
