package htmlmail

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const (
	rootSize    = 16
	maxFontSize = 400
	// maxSpan bounds colspan and rowspan, so that work on a table stays
	// proportional to its cells.
	maxSpan = 100
	pageGap = 8 // the margin browsers give <body>
)

var (
	black       = color.NRGBA{A: 255}
	linkBlue    = color.NRGBA{B: 238, A: 255}
	rule        = color.NRGBA{R: 154, G: 154, B: 154, A: 255}
	ruleLight   = color.NRGBA{R: 238, G: 238, B: 238, A: 255}
	placeEdge   = color.NRGBA{R: 200, G: 200, B: 200, A: 255}
	placeFill   = color.NRGBA{A: 10}
	placeText   = color.NRGBA{R: 110, G: 110, B: 110, A: 255}
	markYellow  = color.NRGBA{R: 255, G: 255, A: 255}
	placeSize   = float32(13)
	trackerSize = float32(3) // an image this small or smaller is a tracking pixel
)

// box is a node of the layout tree, which lives only while a page is laid out.
type box struct {
	st   *style
	kids []*box
	text string // a text node when textual
	href int32  // 1 + index into Doc.links
	img  int32  // 1 + index into Page.images
	span,
	rows uint16
	marker  string
	textual bool
	br      bool
	wbr     bool
	// link is set on the box of an <a> element: all of it can be clicked.
	link bool
	// clip drops lines that do not fit the height (the text of a placeholder).
	clip bool

	// Memos. Each is computed once per box, so that nesting costs nothing
	// extra: see layout.go.
	block, blank memo
	flowed       bool
	measured     bool
	margined     bool
	min, max     float32
	mt, mb       float32
	items        []item
	itemized     bool
	grid         *grid
}

// Markers of list items that are drawn, not written.
const (
	markDisc   = "disc"
	markCircle = "circle"
	markSquare = "square"
)

type memo uint8

const (
	unknown memo = iota
	yes
	no
)

func memoOf(b bool) memo {
	if b {
		return yes
	}
	return no
}

type builder struct {
	page   *Page
	links  []string
	styles map[style]*style
	remote []string
}

func (b *builder) intern(s style) *style {
	if p := b.styles[s]; p != nil {
		return p
	}
	p := new(style)
	*p = s
	b.styles[s] = p
	return p
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func attrInt(n *html.Node, k string, hi int) (int, bool) {
	v, err := strconv.Atoi(attr(n, k))
	return min(v, hi), err == nil && v >= 0
}

// attrLength reads width="600", "600px" or "50%".
func attrLength(n *html.Node, k string) length {
	v := attr(n, k)
	if v == "" {
		return length{}
	}
	return parseLength(v, 0)
}

var headings = map[string][2]float32{ // size and margin, in em
	"h1": {2, .67}, "h2": {1.5, .83}, "h3": {1.17, 1}, "h4": {1, 1.33}, "h5": {.83, 1.67}, "h6": {.67, 2.33},
}

// build turns the parsed document into boxes. The parser refuses elements
// nested more than 512 deep, so the recursion is bounded and nothing below it
// has to be left out.
func (b *builder) build(root *html.Node) *box {
	st := style{fg: black, size: rootSize, disp: dBlock}
	for i := range st.mar {
		st.mar[i] = px(pageGap)
	}
	out := &box{st: b.intern(st)}
	b.children(out, root, 0)
	return out
}

func (b *builder) children(p *box, n *html.Node, list int) {
	num := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (c.Data == "html" || c.Data == "body" || c.Data == "head") {
			b.children(p, c, list)
			continue
		}
		k := b.node(c, p, list)
		if k == nil {
			continue
		}
		if c.Data == "li" && c.Type == html.ElementNode {
			num++
			k.marker = [...]string{markDisc, markDisc, markCircle, markSquare}[min(list, 3)]
			if n.Data == "ol" {
				k.marker = strconv.Itoa(num) + "."
			}
		}
		p.kids = append(p.kids, k)
	}
}

func (b *builder) textBox(s string, st *style, href int32) *box {
	return &box{st: b.intern(st.inherited()), text: s, textual: true, href: href}
}

func (b *builder) node(n *html.Node, up *box, list int) *box {
	if n.Type == html.TextNode {
		if n.Data == "" {
			return nil
		}
		return b.textBox(n.Data, up.st, up.href)
	}
	if n.Type != html.ElementNode {
		return nil
	}
	st := up.st.inherited()
	bx := &box{href: up.href, span: 1, rows: 1}
	d := decls{st: &st, up: up.st}
	tag := n.Data
	border := func(w float32, c color.NRGBA) {
		for i := range d.edges {
			d.edges[i] = edge{w: w, on: w > 0, c: c, cset: true}
		}
	}
	for i := range d.edges {
		d.edges[i].w = 3 // "medium", should only a style be given
	}
	block := func(mv float32) {
		st.disp = dBlock
		st.mar[top], st.mar[bottom] = length{mv, uEm}, length{mv, uEm}
	}
	switch tag {
	case "div", "section", "article", "aside", "header", "footer", "main", "nav", "li", "dt", "figcaption":
		block(0)
	case "p", "dl":
		block(1)
	case "dd":
		block(0)
		st.mar[left] = px(40)
	case "address":
		block(0)
		st.italic = true
	case "center":
		block(0)
		st.align, st.blockAlign = aCenter, aCenter
	case "blockquote", "figure":
		block(1)
		st.mar[left], st.mar[right] = px(40), px(40)
	case "ul", "ol":
		m := float32(1)
		if list > 0 {
			m = 0
		}
		block(m)
		st.pad[left] = px(40)
		list++
	case "pre":
		block(1)
		st.ws = wsPre
	case "h1", "h2", "h3", "h4", "h5", "h6":
		h := headings[tag]
		st.size *= h[0]
		st.bold = true
		block(h[1])
	case "hr":
		block(.5)
		border(1, rule)
		d.edges[right].c, d.edges[bottom].c = ruleLight, ruleLight
	case "b", "strong":
		st.bold = true
	case "i", "em", "cite", "dfn", "var":
		st.italic = true
	case "u", "ins":
		d.under = true
	case "s", "strike", "del":
		d.strike = true
	case "small":
		st.size /= 1.2
	case "big":
		st.size *= 1.2
	case "mark":
		st.bg = markYellow
		st.fg = black
	case "sup", "sub":
		st.size /= 1.2
		if tag == "sup" {
			st.raise += up.st.size / 3
		} else {
			st.raise -= up.st.size / 5
		}
	case "br":
		bx.br = true
	case "wbr":
		bx.wbr = true
	case "a":
		if h := attr(n, "href"); h != "" {
			b.links = append(b.links, h)
			bx.href, bx.link = int32(len(b.links)), true
			st.fg = linkBlue
			d.under = true
		}
	case "font":
		if c, ok := parseColor(attr(n, "color"), st.fg, st.fg); ok {
			st.fg = c
		}
		if v := attr(n, "size"); v != "" {
			k, _ := strconv.Atoi(v)
			if v[0] == '+' || v[0] == '-' {
				k += 3
			}
			st.size = []float32{10, 13, 16, 18, 24, 32, 48}[max(0, min(6, k-1))]
		}
	case "table":
		st.disp, st.borderBox = dTable, true
		st.spacing, st.cellpad = 2, px(1)
		// <center> and align move the table, not the text in it.
		if st.blockAlign != aStart {
			st.align, st.blockAlign = aStart, aStart
		}
		if v, ok := attrInt(n, "cellpadding", 999); ok {
			st.cellpad = px(float32(v))
		}
		if v, ok := attrInt(n, "cellspacing", 999); ok {
			st.spacing = float32(v)
		}
		if v, ok := attrInt(n, "border", 999); ok && v > 0 {
			border(float32(v), rule)
			st.cellEdge = true
		}
	case "caption":
		st.disp, st.align = dCaption, aCenter
	case "colgroup":
		st.disp = dColumns
	case "col":
		st.disp = dColumn
	case "tbody", "thead", "tfoot", "tr":
		st.disp = dGroup
		if tag == "tr" {
			st.disp = dRow
		}
		st.cellpad, st.cellEdge = up.st.cellpad, up.st.cellEdge
		st.valign = vMiddle
		if up.st.disp == dGroup {
			st.valign = up.st.valign
		}
	case "td", "th":
		st.disp = dCell
		st.valign = vMiddle
		if up.st.disp == dRow {
			st.valign = up.st.valign
			st.pad = [4]length{up.st.cellpad, up.st.cellpad, up.st.cellpad, up.st.cellpad}
			if up.st.cellEdge {
				border(1, rule)
			}
		}
		if tag == "th" {
			st.bold = true
			if st.align == aStart {
				st.align = aCenter
			}
		}
		if v, ok := attrInt(n, "colspan", maxSpan); ok && v > 1 {
			bx.span = uint16(v)
		}
		if v, ok := attrInt(n, "rowspan", maxSpan); ok && v > 1 {
			bx.rows = uint16(v)
		}
	}

	if v := attr(n, "bgcolor"); v != "" {
		if c, ok := parseColor(v, st.fg, st.fg); ok {
			st.bg = c
		}
	}
	switch strings.ToLower(attr(n, "dir")) {
	case "rtl":
		st.rtl = true
	case "ltr":
		st.rtl = false
	}
	if tag != "font" && tag != "hr" || attr(n, "width") != "" {
		st.w, st.h = attrLength(n, "width"), attrLength(n, "height")
	}
	switch strings.ToLower(attr(n, "valign")) {
	case "top", "baseline":
		st.valign = vTop
	case "middle":
		st.valign = vMiddle
	case "bottom":
		st.valign = vBottom
	}
	d.align(tag, strings.ToLower(attr(n, "align")))
	if s := attr(n, "style"); s != "" {
		d.apply(s)
	}
	d.finish()
	if st.disp == dNone {
		return nil
	}
	if st.disp == dTable {
		if st.collapse {
			st.spacing = 0
		}
		st.borderBox = true
	}
	bx.st = b.intern(st)
	switch {
	case tag == "img":
		return b.image(n, bx, st)
	case bx.br || bx.wbr:
		return bx
	case tag == "q":
		bx.kids = append(bx.kids, b.textBox("“", bx.st, bx.href))
	}
	b.children(bx, n, list)
	if tag == "q" {
		bx.kids = append(bx.kids, b.textBox("”", bx.st, bx.href))
	}
	return bx
}

// align applies an align attribute.
func (d *decls) align(tag, v string) {
	var a align
	switch v {
	case "left":
		a = aLeft
	case "right":
		a = aRight
	case "center", "middle":
		a = aCenter
	case "top":
		if tag == "img" {
			d.st.valign = vTop
		}
		return
	default:
		return
	}
	switch tag {
	case "img":
		if v == "middle" {
			d.st.valign = vMiddle
		}
	case "table", "hr":
		if a != aLeft {
			d.st.mar[left] = length{0, uAuto}
		}
		if a == aCenter {
			d.st.mar[right] = length{0, uAuto}
		}
	case "p", "h1", "h2", "h3", "h4", "h5", "h6":
		d.st.align = a
	default:
		d.st.align, d.st.blockAlign = a, a
	}
}

// image makes the box of an <img>: the picture when the message carries it,
// otherwise a placeholder with the alternative text.
func (b *builder) image(n *html.Node, bx *box, st style) *box {
	alt := strings.TrimSpace(attr(n, "alt"))
	remote := ""
	if i, err := strconv.Atoi(attr(n, "src")); err == nil && i < len(b.page.images) {
		if b.page.images[i].w > 0 {
			bx.img = int32(i + 1)
			return bx
		}
		remote = b.page.images[i].remote
	}
	w, h := st.w, st.h
	small := func(l length) bool { return l.u == uPx && l.v <= trackerSize }
	known := w.u == uPx && h.u == uPx
	if remote != "" && !small(w) && !small(h) && !slices.Contains(b.remote, remote) {
		b.remote = append(b.remote, remote)
	}
	switch {
	case small(w) && small(h): // a tracking pixel
		return nil
	case small(w) || small(h): // a spacer: keep its room, draw nothing
		if !known {
			return nil
		}
		if st.disp == dInline {
			st.disp = dInlineBlock
			bx.st = b.intern(st)
		}
		return bx
	case alt == "" && !known:
		return nil
	}
	st.bg, st.fg = placeFill, placeText
	st.size, st.lh, st.raise = placeSize, length{}, 0
	st.bold, st.italic, st.under, st.strike = false, false, false, false
	st.borderBox = true
	for i := range st.bw {
		if st.bw[i] == 0 {
			st.bw[i], st.bc[i] = 1, placeEdge
		}
		if st.pad[i].of(0) == 0 {
			st.pad[i] = px(3)
		}
	}
	if h.u != uPx {
		st.h = length{}
	} else {
		bx.clip = true
	}
	if w.u != uPx && w.u != uPct {
		st.w = length{}
	}
	if st.disp == dInline && (st.w.u != uNone || bx.clip) {
		st.disp = dInlineBlock
	}
	st.align, st.blockAlign = aStart, aStart
	bx.st = b.intern(st)
	if alt != "" {
		bx.kids = []*box{b.textBox(alt, bx.st, bx.href)}
	}
	return bx
}
