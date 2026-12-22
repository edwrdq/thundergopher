package htmlmail

import (
	"slices"
)

// grid is a table with every cell at its row and column.
type grid struct {
	captions []*box
	rows     []*box
	cells    []cell
	cols     []column
}

type cell struct {
	b          *box
	row, col   int
	span, rows int
}

// column is what the cells of a column ask for.
type column struct {
	min, max float32
	pct      float32 // share of the table, or 0
	fixed    bool    // a width in px was given; max is it
}

// maxColumns bounds the columns that colspan alone can make.
const maxColumns = 1000

// gather collects the rows of a table, and wraps what is not in one.
func (g *grid) gather(b *box, defs *[]*box) {
	var loose []*box
	flush := func() {
		if len(loose) > 0 {
			g.rows = append(g.rows, anonymous(b, dRow, loose))
			loose = nil
		}
	}
	for _, k := range b.kids {
		if k.textual || k.br || k.img != 0 {
			if !isBlank(k) {
				loose = append(loose, k)
			}
			continue
		}
		switch k.st.disp {
		case dGroup:
			flush()
			from := len(g.rows)
			g.gather(k, defs)
			if k.st.bg.A > 0 {
				for _, r := range g.rows[from:] {
					if r.st.bg.A == 0 {
						st := *r.st
						st.bg = k.st.bg
						r.st = &st
					}
				}
			}
		case dRow:
			flush()
			g.rows = append(g.rows, k)
		case dCaption:
			g.captions = append(g.captions, k)
		case dColumns:
			if len(k.kids) == 0 {
				*defs = append(*defs, k)
			}
			for _, c := range k.kids {
				if c.st.disp == dColumn {
					*defs = append(*defs, c)
				}
			}
		case dColumn:
			*defs = append(*defs, k)
		default:
			if !isBlank(k) {
				loose = append(loose, k)
			}
		}
	}
	flush()
}

// wrapCells makes every child of a row a cell.
func wrapCells(row *box) {
	var out, loose []*box
	flush := func() {
		if len(loose) > 0 {
			out = append(out, anonymous(row, dCell, loose))
			loose = nil
		}
	}
	for _, k := range row.kids {
		switch {
		case !k.textual && k.st.disp == dCell:
			flush()
			out = append(out, k)
		case len(loose) > 0 || !isBlank(k):
			loose = append(loose, k)
		}
	}
	flush()
	row.kids = out
}

func (l *layouter) gridOf(b *box) *grid {
	if b.grid != nil {
		return b.grid
	}
	g := &grid{}
	b.grid = g
	var defs []*box
	g.gather(b, &defs)
	var busy []int // by column: the first row it is free in again
	for r, row := range g.rows {
		wrapCells(row)
		c := 0
		for _, k := range row.kids {
			for c < len(busy) && busy[c] > r {
				c++
			}
			span := min(max(1, int(k.span)), max(1, maxColumns-c))
			rows := min(max(1, int(k.rows)), len(g.rows)-r)
			for len(busy) < c+span {
				busy = append(busy, 0)
			}
			for i := range span {
				busy[c+i] = r + rows
			}
			g.cells = append(g.cells, cell{b: k, row: r, col: c, span: span, rows: rows})
			c += span
		}
	}
	g.cols = make([]column, len(busy))
	if b.st.collapse {
		collapse(g, b.st)
	}
	for i, d := range defs {
		if i < len(g.cols) {
			g.cols[i].want(d.st.w, 0)
		}
	}
	l.measureColumns(g, b.st.spacing)
	return g
}

// collapse leaves out the borders that a collapsed table would draw twice.
func collapse(g *grid, table *style) {
	below := make([]float32, len(g.cols)) // bottom border of the cell above
	after := make([]float32, len(g.cols)+1)
	afterRow := make([]int, len(g.cols)+1)
	for i := range afterRow {
		afterRow[i] = -1
	}
	for i := range g.cells {
		c := &g.cells[i]
		st := *c.b.st
		if c.col == 0 && table.bw[left] > 0 || afterRow[c.col] == c.row && after[c.col] >= st.bw[left] {
			st.bw[left] = 0
		}
		if c.row == 0 && table.bw[top] > 0 || c.row > 0 && below[c.col] >= st.bw[top] {
			st.bw[top] = 0
		}
		if c.col+c.span == len(g.cols) && table.bw[right] > 0 {
			st.bw[right] = 0
		}
		if c.row+c.rows == len(g.rows) && table.bw[bottom] > 0 {
			st.bw[bottom] = 0
		}
		after[c.col+c.span], afterRow[c.col+c.span] = st.bw[right], c.row
		for j := range c.span {
			below[c.col+j] = st.bw[bottom]
		}
		c.b.st = &st
	}
}

// want notes a width given for the column; pad is what comes on top of it.
func (c *column) want(w length, pad float32) {
	switch w.u {
	case uPct:
		c.pct = max(c.pct, min(w.v, 100))
	case uPx:
		if w.v > 0 {
			c.fixed = true
			c.max = max(c.max, w.v+pad)
		}
	}
}

func (l *layouter) measureColumns(g *grid, spacing float32) {
	var spans []cell
	for _, c := range g.cells {
		if c.span > 1 {
			spans = append(spans, c)
			continue
		}
		lo, hi := l.widths(c.b)
		k := &g.cols[c.col]
		w := c.b.st.w
		k.min = max(k.min, lo)
		switch {
		case w.u == uPx && w.v > 0 && !k.fixed: // a given width wins over content
			k.fixed, k.max = true, hi
		case k.fixed && w.u != uPx:
		default:
			k.max = max(k.max, hi)
		}
		if w.u == uPct {
			k.want(w, 0)
		}
		k.max = max(k.max, k.min)
	}
	slices.SortStableFunc(spans, func(a, b cell) int { return a.span - b.span })
	for _, c := range spans {
		lo, hi := l.widths(c.b)
		cols := g.cols[c.col : c.col+c.span]
		var smin, smax, spct, free float32
		for _, k := range cols {
			smin, smax, spct = smin+k.min, smax+k.max, spct+k.pct
			if k.pct == 0 {
				free += k.max + 1
			}
		}
		if w := c.b.st.w; w.u == uPct && free > 0 && w.v > spct {
			for i := range cols {
				if k := &cols[i]; k.pct == 0 {
					k.pct = (min(w.v, 100) - spct) * (k.max + 1) / free
				}
			}
		}
		gaps := spacing * float32(c.span-1)
		share(cols, lo-smin-gaps, func(k *column, v float32) { k.min += v })
		share(cols, hi-smax-gaps, func(k *column, v float32) { k.max += v })
		for i := range cols {
			cols[i].max = max(cols[i].max, cols[i].min)
		}
	}
}

// share spreads extra over columns by their widest width, sparing those with
// a given width while there are others.
func share(cols []column, extra float32, add func(*column, float32)) {
	if extra <= 0 {
		return
	}
	loose := false
	for _, k := range cols {
		loose = loose || !k.fixed
	}
	var sum float32
	for _, k := range cols {
		if !loose || !k.fixed {
			sum += k.max + 1
		}
	}
	for i := range cols {
		if k := &cols[i]; !loose || !k.fixed {
			add(k, extra*(k.max+1)/sum)
		}
	}
}

// tableWidths is widths for a table.
func (l *layouter) tableWidths(b *box) (lo, hi float32) {
	g := l.gridOf(b)
	var rest, pct, byPct float32
	for _, c := range g.cols {
		lo += c.min
		hi += c.max
		if c.pct > 0 {
			pct += c.pct
			byPct = max(byPct, c.max*100/c.pct)
		} else {
			rest += c.max
		}
	}
	// Wide enough for the shares to be what they say.
	if pct > 0 && pct < 100 {
		byPct = max(byPct, rest*100/(100-pct))
	}
	hi = max(hi, min(byPct, 1e5))
	for _, c := range g.captions {
		a, _ := l.widths(c)
		lo = max(lo, a)
	}
	p := b.st.spacing*float32(len(g.cols)+1) + b.st.edges(0)
	return lo + p, max(lo, hi) + p
}

// columnWidths shares avail out, as CSS automatic table layout does: every
// column gets at least its narrowest width, then shares in per cent are met,
// then widths in px, then the content; what is left goes to the columns that
// asked for nothing.
func columnWidths(cols []column, avail float32) []float32 {
	n := len(cols)
	guess := func(level int) []float32 {
		w := make([]float32, n)
		for i, c := range cols {
			w[i] = c.min
			switch {
			case c.pct > 0:
				if level > 0 {
					w[i] = max(c.min, c.pct*avail/100)
				}
			case c.fixed && level > 1, level > 2:
				w[i] = c.max
			}
		}
		return w
	}
	sum := func(w []float32) (s float32) {
		for _, v := range w {
			s += v
		}
		return s
	}
	cur := guess(0)
	have := sum(cur)
	if have >= avail {
		return cur
	}
	for level := 1; level <= 3; level++ {
		next := guess(level)
		s := sum(next)
		if s >= avail {
			if s > have {
				f := (avail - have) / (s - have)
				for i := range cur {
					cur[i] += (next[i] - cur[i]) * f
				}
			}
			return cur
		}
		cur, have = next, s
	}
	extra := avail - have
	for _, pick := range []func(column) float32{
		func(c column) float32 {
			if c.fixed || c.pct > 0 {
				return 0
			}
			return c.max + .01
		},
		func(c column) float32 {
			if c.pct > 0 {
				return 0
			}
			return c.max + .01
		},
		func(c column) float32 { return c.pct },
	} {
		var total float32
		for _, c := range cols {
			total += pick(c)
		}
		if total > 0 {
			for i, c := range cols {
				cur[i] += extra * pick(c) / total
			}
			break
		}
	}
	return cur
}

// table lays out the rows of b in the content box at x, y. fixed is the least
// height.
func (l *layouter) table(b *box, x, y, w, fixed float32) (height, base float32) {
	g := l.gridOf(b)
	sp := b.st.spacing
	y0 := y
	for _, c := range g.captions {
		h, _, _ := l.block(c, x, y, w)
		y += h
	}
	if len(g.cols) == 0 || len(g.rows) == 0 {
		return max(y-y0, fixed), 0
	}
	ws := columnWidths(g.cols, max(0, w-sp*float32(len(g.cols)+1)))
	xs := make([]float32, len(ws)+1)
	xs[0] = x + sp
	for i, v := range ws {
		xs[i+1] = xs[i] + v + sp
	}
	rows := make([]struct {
		bg   int
		h, y float32
	}, len(g.rows))
	for i, r := range g.rows {
		rows[i].bg = -1
		rows[i].h = r.st.h.of(0)
		if r.st.h.u != uPx {
			rows[i].h = 0
		}
		if r.st.bg.A > 0 {
			rows[i].bg = l.rect(x+sp, 0, xs[len(ws)]-sp-x-sp, 0, corners{}, r.st.bg)
		}
	}
	// All cells are laid out at y and moved to their row once the heights are
	// known.
	places := make([]place, len(g.cells))
	bases := make([]float32, len(g.cells))
	at := func(c cell) float32 {
		if b.st.rtl { // the first column is on the right
			return x + xs[len(ws)] - xs[c.col+c.span] + sp
		}
		return xs[c.col]
	}
	width := func(c cell) float32 { return max(0, xs[c.col+c.span]-xs[c.col]-sp) }
	var tall []int
	for i, c := range g.cells {
		_, bases[i], places[i] = l.block(c.b, at(c), y, width(c))
		if c.rows == 1 {
			rows[c.row].h = max(rows[c.row].h, places[i].h)
		} else {
			tall = append(tall, i)
		}
	}
	grow := func(from, to int, extra float32) {
		if extra <= 0 {
			return
		}
		var sum float32
		for _, r := range rows[from:to] {
			sum += r.h
		}
		if sum == 0 {
			rows[to-1].h += extra
			return
		}
		for i := from; i < to; i++ {
			rows[i].h += extra * rows[i].h / sum
		}
	}
	slices.SortStableFunc(tall, func(a, b int) int { return g.cells[a].rows - g.cells[b].rows })
	for _, i := range tall {
		c := g.cells[i]
		have := sp * float32(c.rows-1)
		for _, r := range rows[c.row : c.row+c.rows] {
			have += r.h
		}
		grow(c.row, c.row+c.rows, places[i].h-have)
	}
	total := sp * float32(len(rows)+1)
	for _, r := range rows {
		total += r.h
	}
	grow(0, len(rows), fixed-(y-y0)-total)
	cy := y + sp
	for i := range rows {
		r := &rows[i]
		r.y = cy
		if r.bg >= 0 {
			l.d.rects[r.bg].y, l.d.rects[r.bg].h = cy, r.h
		}
		cy += r.h + sp
	}
	for i, c := range g.cells {
		p := &places[i]
		last := rows[c.row+c.rows-1]
		h := last.y + last.h - rows[c.row].y
		extra := h - p.h
		if extra > 0 {
			l.resize(p, at(c), width(c), h, c.b.st)
			switch c.b.st.valign {
			case vMiddle:
				l.move(p.inner, p.to, extra/2)
			case vBottom:
				l.move(p.inner, p.to, extra)
			}
		}
		l.move(p.from, p.to, rows[c.row].y-y)
	}
	return cy - y0, rows[0].y - y0 + bases[0]
}
