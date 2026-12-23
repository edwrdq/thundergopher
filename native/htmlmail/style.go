package htmlmail

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

// corners are radii in px, clockwise from the top left. A box is never rounder
// than half its size, so 255 is as round as it gets.
type corners [4]uint8

// unit of a length.
const (
	uNone uint8 = iota
	uPx
	uPct
	uAuto
	uEm // default margins, until the font size is known
)

type length struct {
	v float32
	u uint8
}

func px(v float32) length { return length{v, uPx} }

// of resolves l against base; none and auto are 0.
func (l length) of(base float32) float32 {
	switch l.u {
	case uPx:
		return l.v
	case uPct:
		return l.v * base / 100
	}
	return 0
}

// sides, in CSS order.
const (
	top = iota
	right
	bottom
	left
)

type display uint8

const (
	dInline display = iota
	dBlock
	dInlineBlock
	dTable
	dGroup
	dRow
	dCell
	dCaption
	dColumn
	dColumns
	dNone
)

type align uint8

const (
	aStart align = iota
	aLeft
	aCenter
	aRight
)

type valign uint8

const (
	vBaseline valign = iota
	vTop
	vMiddle
	vBottom
)

type space uint8 // white-space

const (
	wsNormal space = iota
	wsNowrap
	wsPre
	wsPreWrap
	wsPreLine
)

// style is the computed style of a box. It is comparable, so equal styles are
// kept once.
type style struct {
	// Inherited.
	fg            color.NRGBA
	size          float32
	raise         float32 // baseline shift of <sup> and <sub>, upwards
	lh            length  // uPct is a multiple of size, none is "normal"
	bold, italic  bool
	under, strike bool
	rtl           bool
	align         align
	// blockAlign is set by align attributes and <center>, which move blocks
	// and tables too.
	blockAlign align
	ws         space

	// Not inherited.
	disp      display
	valign    valign
	bg        color.NRGBA
	pad, mar  [4]length
	w, h      length
	maxw      length
	bw        [4]float32
	bc        [4]color.NRGBA
	radius    corners
	spacing   float32
	collapse  bool
	cellpad   length // table: padding of the cells
	cellEdge  bool   // table: the cells have a border (border attribute)
	borderBox bool   // width includes padding and border
}

// inherited is the style a child starts with.
func (s *style) inherited() style {
	return style{fg: s.fg, size: s.size, raise: s.raise, lh: s.lh, bold: s.bold, italic: s.italic, under: s.under,
		strike: s.strike, rtl: s.rtl, align: s.align, blockAlign: s.blockAlign, ws: s.ws}
}

func (s *style) lineHeight(f *measure) float32 {
	switch s.lh.u {
	case uPx:
		return s.lh.v
	case uPct:
		return s.lh.v * s.size / 100
	}
	return s.size * (f.asc + f.desc)
}

// edges is the padding and border on the left and right.
func (s *style) edges(base float32) float32 {
	return s.pad[left].of(base) + s.pad[right].of(base) + s.bw[left] + s.bw[right]
}

// sideShows reports a border side that is seen: the background is under the
// border, so one in its colour is not.
func (s *style) sideShows(i int) bool {
	return s.bw[i] > 0 && s.bc[i].A > 0 && (s.bc[i] != s.bg || s.bg.A < 255)
}

func (s *style) wraps() bool { return s.ws != wsNowrap && s.ws != wsPre }

// ---- values ----

func hexColor(s string) (color.NRGBA, bool) {
	if len(s) == 3 || len(s) == 4 {
		var b []byte
		for i := range len(s) {
			b = append(b, s[i], s[i])
		}
		s = string(b)
	}
	if len(s) == 6 {
		s += "ff"
	}
	if len(s) != 8 {
		return color.NRGBA{}, false
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	return color.NRGBA{R: uint8(n >> 24), G: uint8(n >> 16), B: uint8(n >> 8), A: uint8(n)}, true
}

// parseColor reads what the sanitizer lets through. cur is the element's own
// text colour and up the parent's.
func parseColor(s string, cur, up color.NRGBA) (color.NRGBA, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "":
		return color.NRGBA{}, false
	case "transparent":
		return color.NRGBA{}, true
	case "currentcolor":
		return cur, true
	case "inherit":
		return up, true
	case "rebeccapurple":
		return color.NRGBA{R: 0x66, G: 0x33, B: 0x99, A: 255}, true
	}
	if s[0] == '#' {
		return hexColor(s[1:])
	}
	if c, ok := colornames.Map[s]; ok {
		return color.NRGBA(c), true
	}
	name, args, ok := strings.Cut(strings.TrimSuffix(s, ")"), "(")
	if !ok {
		return hexColor(s) // bgcolor may lack the #
	}
	f := strings.FieldsFunc(args, func(r rune) bool { return r == ',' || r == ' ' })
	if len(f) < 3 {
		return color.NRGBA{}, false
	}
	num := func(i int, full float64) float64 { // full is what 100% means
		v, _ := strconv.ParseFloat(strings.TrimSuffix(f[i], "%"), 64)
		if strings.HasSuffix(f[i], "%") {
			v = v * full / 100
		}
		return v
	}
	b := func(v float64) uint8 { return uint8(math.Round(max(0, min(255, v)))) }
	a := uint8(255)
	if len(f) > 3 {
		a = b(num(3, 1) * 255)
	}
	if strings.HasPrefix(name, "rgb") {
		return color.NRGBA{R: b(num(0, 255)), G: b(num(1, 255)), B: b(num(2, 255)), A: a}, true
	}
	h, sat, l := math.Mod(num(0, 360), 360), min(1, num(1, 1)), min(1, num(2, 1))
	if !strings.HasSuffix(f[1], "%") {
		sat = min(1, sat/100)
	}
	if !strings.HasSuffix(f[2], "%") {
		l = min(1, l/100)
	}
	ch := func(n float64) uint8 {
		k := math.Mod(n+h/30, 12)
		return b(255 * (l - sat*min(l, 1-l)*max(-1, min(k-3, 9-k, 1))))
	}
	return color.NRGBA{R: ch(0), G: ch(8), B: ch(4), A: a}, true
}

func parseLength(s string, em float32) length {
	s = strings.TrimSpace(s)
	if s == "auto" {
		return length{0, uAuto}
	}
	i := len(s)
	for i > 0 && (s[i-1] < '0' || s[i-1] > '9') && s[i-1] != '.' {
		i--
	}
	f, err := strconv.ParseFloat(s[:i], 32)
	if err != nil || f < 0 || f > 1e5 {
		return length{}
	}
	v := float32(f)
	switch s[i:] {
	case "%":
		return length{v, uPct}
	case "em":
		v *= em
	case "rem":
		v *= rootSize
	case "ex":
		v *= em / 2
	case "pt":
		v *= 4. / 3
	case "pc":
		v *= 16
	case "in":
		v *= 96
	case "cm":
		v *= 96 / 2.54
	case "mm":
		v *= 9.6 / 2.54
	}
	return px(v)
}

// four spreads one to four values over the sides.
func four[T any](v string, parse func(string) T) (r [4]T, ok bool) {
	f := splitValues(v)
	if len(f) == 0 {
		return r, false
	}
	idx := [][4]int{{0, 0, 0, 0}, {0, 1, 0, 1}, {0, 1, 2, 1}, {0, 1, 2, 3}}[min(len(f), 4)-1]
	for i := range r {
		r[i] = parse(f[idx[i]])
	}
	return r, true
}

// splitValues splits at spaces outside parentheses.
func splitValues(v string) (out []string) {
	depth, start := 0, 0
	for i := 0; i <= len(v); i++ {
		if i == len(v) || v[i] == ' ' && depth == 0 {
			if i > start {
				out = append(out, v[start:i])
			}
			start = i + 1
			continue
		}
		switch v[i] {
		case '(':
			depth++
		case ')':
			depth--
		}
	}
	return out
}

var sideNames = map[string]int{"top": top, "right": right, "bottom": bottom, "left": left}

var fontSizes = map[string]float32{"xx-small": 9, "x-small": 10, "small": 13, "medium": 16, "large": 18, "x-large": 24, "xx-large": 32}

var displays = map[string]display{
	"none": dNone, "block": dBlock, "inline": dInline, "inline-block": dInlineBlock, "table": dTable,
	"inline-table": dInlineBlock, "table-row": dRow, "table-cell": dCell, "table-row-group": dGroup,
	"table-header-group": dGroup, "table-footer-group": dGroup, "table-column": dColumn,
	"table-column-group": dColumns, "table-caption": dCaption,
}

// ---- declarations ----

// edge is a border side while its declarations are read. The style decides
// whether there is a border at all, whichever order the parts come in.
type edge struct {
	w    float32
	on   bool
	c    color.NRGBA
	cset bool
}

func borderWidth(s string, em float32) (float32, bool) {
	switch s {
	case "thin":
		return 1, true
	case "medium":
		return 3, true
	case "thick":
		return 5, true
	}
	if s[0] == '.' || s[0] >= '0' && s[0] <= '9' {
		return parseLength(s, em).of(0), true
	}
	return 0, false
}

func borderStyle(s string) (on, ok bool) {
	switch s {
	case "none", "hidden":
		return false, true
	case "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset":
		return true, true
	}
	return false, false
}

// decls applies a cleaned style attribute. edges are the borders so far.
type decls struct {
	st, up *style
	edges  [4]edge
	// under and strike are the element's own decorations.
	under, strike bool
}

func (d *decls) apply(attr string) {
	type decl struct{ k, v string }
	var list, important []decl
	for _, s := range strings.Split(attr, ";") {
		k, v, ok := strings.Cut(s, ":")
		if !ok || v == "" {
			continue
		}
		if t, ok := strings.CutSuffix(v, " !important"); ok {
			important = append(important, decl{k, t})
		} else {
			list = append(list, decl{k, v})
		}
	}
	list = append(list, important...)
	// em and currentcolor depend on these two.
	for _, first := range []bool{true, false} {
		for _, c := range list {
			if (c.k == "font-size" || c.k == "color") == first {
				d.set(c.k, c.v)
			}
		}
	}
}

func (d *decls) set(k, v string) {
	st, em := d.st, d.st.size
	len1 := func(s string) length { return parseLength(s, em) }
	switch k {
	case "color":
		if c, ok := parseColor(v, d.up.fg, d.up.fg); ok {
			st.fg = c
		}
	case "background-color":
		if c, ok := parseColor(v, st.fg, d.up.bg); ok {
			st.bg = c
		}
	case "font-size":
		switch l := parseLength(v, d.up.size); {
		case v == "inherit":
			st.size = d.up.size
		case v == "smaller":
			st.size = d.up.size / 1.2
		case v == "larger":
			st.size = d.up.size * 1.2
		case l.u == uPx:
			st.size = l.v
		case l.u == uPct:
			st.size = d.up.size * l.v / 100
		case fontSizes[v] > 0:
			st.size = fontSizes[v]
		}
		st.size = min(st.size, maxFontSize)
	case "font-weight":
		switch v {
		case "inherit":
			st.bold = d.up.bold
		case "bold", "bolder", "600", "700", "800", "900":
			st.bold = true
		default:
			st.bold = false
		}
	case "font-style":
		st.italic = v == "italic" || v == "oblique" || v == "inherit" && d.up.italic
	case "text-align":
		st.blockAlign = aStart
		switch v {
		case "left":
			st.align = aLeft
		case "center":
			st.align = aCenter
		case "right":
			st.align = aRight
		case "end":
			st.align = aRight
			if st.rtl {
				st.align = aLeft
			}
		case "inherit":
			st.align, st.blockAlign = d.up.align, d.up.blockAlign
		default:
			st.align = aStart
		}
	case "text-decoration":
		d.under, d.strike = strings.Contains(v, "underline"), strings.Contains(v, "line-through")
	case "line-height":
		switch l := len1(v); {
		case v == "normal":
			st.lh = length{}
		case v == "inherit" || l.u != uPx && l.u != uPct:
		case v[len(v)-1] >= '0' && v[len(v)-1] <= '9': // a multiple, inherited as such
			st.lh = length{l.v * 100, uPct}
		case l.u == uPct:
			st.lh = px(l.v * em / 100)
		default:
			st.lh = l
		}
	case "padding":
		st.pad, _ = four(v, len1)
	case "margin":
		st.mar, _ = four(v, len1)
	case "width":
		st.w = len1(v)
	case "height":
		st.h = len1(v)
	case "max-width":
		st.maxw = len1(v)
	case "border-radius":
		r, _ := four(v, len1)
		for i := range r {
			if r[i].u == uPct {
				r[i].v *= 4 // of an unknown size: round enough for a pill
			}
			st.radius[i] = uint8(min(255, r[i].v+.5))
		}
	case "border-spacing":
		r, _ := four(v, len1)
		st.spacing = r[0].of(0)
	case "border-collapse":
		st.collapse = v == "collapse"
	case "vertical-align":
		switch v {
		case "top", "text-top":
			st.valign = vTop
		case "middle":
			st.valign = vMiddle
		case "bottom", "text-bottom":
			st.valign = vBottom
		case "super":
			st.raise = d.up.raise + d.up.size/3
		case "sub":
			st.raise = d.up.raise - d.up.size/5
		default:
			st.valign = vBaseline
		}
	case "white-space":
		st.ws = map[string]space{"nowrap": wsNowrap, "pre": wsPre, "pre-wrap": wsPreWrap, "break-spaces": wsPreWrap, "pre-line": wsPreLine}[v]
	case "display":
		if x, ok := displays[v]; ok {
			st.disp = x
		}
	default:
		d.setSide(k, v)
	}
}

// setSide handles border and the properties that name a side.
func (d *decls) setSide(k, v string) {
	em := d.st.size
	prop, rest, _ := strings.Cut(k, "-")
	from, to := 0, 4
	name, part, _ := strings.Cut(rest, "-")
	if i, ok := sideNames[name]; ok {
		from, to = i, i+1
	} else {
		part = name
	}
	switch prop {
	case "padding", "margin":
		if to-from != 1 {
			return
		}
		l := parseLength(v, em)
		if prop == "padding" {
			d.st.pad[from] = l
		} else {
			d.st.mar[from] = l
		}
		return
	case "border":
	default:
		return
	}
	vals := splitValues(v)
	if len(vals) == 0 {
		return
	}
	if part == "" { // the shorthand resets what it does not name
		e := edge{w: 3}
		for _, t := range vals {
			if on, ok := borderStyle(t); ok {
				e.on = on
			} else if w, ok := borderWidth(t, em); ok {
				e.w = w
			} else if c, ok := parseColor(t, d.st.fg, d.up.fg); ok {
				e.c, e.cset = c, true
			}
		}
		for i := from; i < to; i++ {
			d.edges[i] = e
		}
		return
	}
	each, _ := four(v, func(s string) string { return s })
	for i := from; i < to; i++ {
		t := each[i]
		if to-from == 1 {
			t = vals[0]
		}
		e := &d.edges[i]
		switch part {
		case "width":
			if w, ok := borderWidth(t, em); ok {
				e.w = w
			}
		case "style":
			if on, ok := borderStyle(t); ok {
				e.on = on
			}
		case "color":
			if c, ok := parseColor(t, d.st.fg, d.up.fg); ok {
				e.c, e.cset = c, true
			}
		}
	}
}

// finish writes the borders and decorations to the style.
func (d *decls) finish() {
	for i, e := range d.edges {
		d.st.bw[i], d.st.bc[i] = 0, color.NRGBA{}
		if !e.on || e.w <= 0 {
			continue
		}
		if !e.cset {
			e.c = d.st.fg
		}
		d.st.bw[i], d.st.bc[i] = e.w, e.c
	}
	for i, m := range d.st.mar {
		if m.u == uEm {
			d.st.mar[i] = px(m.v * d.st.size)
		}
	}
	// A decoration of the parent runs on under its children.
	d.st.under = d.up.under || d.under
	d.st.strike = d.up.strike || d.strike
}
