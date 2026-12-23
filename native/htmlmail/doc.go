// Package htmlmail lays out and draws the HTML of a mail message with Gio
// operations. It is not a browser engine: it knows blocks, inline text, lists,
// tables and data: pictures, styled by attributes and inline styles.
//
// Its input is the output of the sanitizer in native/screens (cleanPage) and
// nothing else. The package opens no files and no connections; a picture that
// is not in the message itself is drawn as a box with its alternative text.
//
// A page is laid out once per width. What stays is a flat list of rectangles
// and pieces of text: the parsed document and the layout tree are dropped.
// Text is shaped when it is drawn, and only what is on screen.
package htmlmail

import (
	"errors"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/text"
	"golang.org/x/net/html"
)

// maxSource is the most HTML, without pictures, that is laid out.
const maxSource = 1 << 20

// ErrTooBig and ErrNested are why a page is not drawn. Show the plain text.
var (
	ErrTooBig = errors.New("the HTML is too long")
	ErrNested = errors.New("the HTML is nested too deeply")
)

// Page is a sanitized message, ready to be laid out at any width.
type Page struct {
	src    string // the HTML, with each data: picture replaced by its number
	images []imageData
}

const dataSrc = ` src="data:image/`

// NewPage prepares sanitized HTML. It reads the size of the pictures but does
// not decode them. It can be called from any goroutine.
func NewPage(clean string) (*Page, error) { return NewPageRemote(clean, nil) }

// NewPageRemote is NewPage for a message with pictures that are elsewhere. The
// sanitizer lets no address of a picture through, so such a picture has a data:
// address that stands for it; remote maps these to the real addresses. This
// package fetches nothing: see Doc.Remote and Page.SetPicture.
func NewPageRemote(clean string, remote map[string]string) (*Page, error) {
	p := &Page{}
	// The sanitizer escapes every quote in text and in values, so this string
	// occurs only as an attribute.
	if strings.Contains(clean, dataSrc) {
		var b strings.Builder
		for {
			i := strings.Index(clean, dataSrc)
			if i < 0 {
				break
			}
			i += len(` src="`)
			n := strings.IndexByte(clean[i:], '"')
			if n < 0 {
				break
			}
			b.WriteString(clean[:i])
			b.WriteString(strconv.Itoa(len(p.images)))
			if address, ok := remote[clean[i:i+n]]; ok {
				p.images = append(p.images, imageData{remote: address})
			} else {
				p.images = append(p.images, newImageData(clean[i:i+n]))
			}
			clean = clean[i+n:]
		}
		b.WriteString(clean)
		clean = b.String()
	}
	if len(clean) > maxSource {
		return nil, ErrTooBig
	}
	p.src = clean
	return p, nil
}

// Doc is a page laid out at one width. Lengths are CSS pixels.
type Doc struct {
	Width, Height float32
	// Zoom is 1, or less when the page is wider than the room there is.
	Zoom float32

	face  font.Typeface
	rects []rect
	runs  []run
	hits  []hit
	looks []look
	text  string
	links []string

	remote []string
}

type rect struct {
	x, y, w, h float32
	ring       float32 // width of the outline, or 0 for a filled one
	img        int32
	radius     corners
	c          color.NRGBA
}

type run struct {
	x, base, w float32
	off, n     uint32
	look       int32
}

// hit is an area of a link.
type hit struct {
	x, y, w, h float32
	href       int32
}

type look struct {
	fg            color.NRGBA
	size          float32
	bold, italic  bool
	under, strike bool
	rtl           bool
}

// minZoom is how far a page that is too wide is made smaller. What is still
// too wide is cut off on the right.
const minZoom = .5

// Layout lays the page out for a column of width CSS pixels. It uses sh, so
// call it where sh may be used.
func (p *Page) Layout(sh *text.Shaper, face font.Typeface, width float32) (*Doc, error) {
	root, err := html.Parse(strings.NewReader(p.src))
	if err != nil {
		return nil, ErrNested
	}
	b := &builder{page: p, styles: map[style]*style{}}
	tree := b.build(root)
	root = nil
	d := &Doc{Width: width, Zoom: 1, face: face, links: b.links, remote: b.remote}
	l := &layouter{d: d, page: p, m: newMeasure(sh, face), looks: map[look]int32{}}
	width = max(width, 1)
	if lo, _ := l.widths(tree); lo+2*pageGap > width+1 {
		d.Zoom = max(minZoom, width/(lo+2*pageGap))
		d.Width = width / d.Zoom
	}
	mt, mb := l.margins(tree, d.Width)
	h, _, _ := l.block(tree, pageGap, mt, max(0, d.Width-2*pageGap))
	d.Height = mt + h + mb
	l.settle()
	d.text = l.text.String()
	d.compact()
	return d, nil
}

// compact drops what draws nothing and the spare room of the lists.
func (d *Doc) compact() {
	n := 0
	for _, r := range d.rects {
		if r.w > 0 && r.h > 0 && (r.c.A > 0 || r.img != 0) {
			n++
		}
	}
	rects := make([]rect, 0, n)
	for _, r := range d.rects {
		if r.w > 0 && r.h > 0 && (r.c.A > 0 || r.img != 0) {
			rects = append(rects, r)
		}
	}
	d.rects = rects
	d.runs = append([]run(nil), d.runs...)
	d.hits = append([]hit(nil), d.hits...)
	d.text = strings.Clone(d.text)
	links := make([]string, len(d.links))
	for i, s := range d.links { // not pieces of the parsed document
		links[i] = strings.Clone(s)
	}
	d.links = links
}

// LinkAt returns the address of the link at x, y, or "".
func (d *Doc) LinkAt(x, y float32) string {
	for i := len(d.hits) - 1; i >= 0; i-- {
		if h := &d.hits[i]; x >= h.x && x < h.x+h.w && y >= h.y && y < h.y+h.h {
			return d.links[h.href-1]
		}
	}
	return ""
}

// ASCII reports whether the text needs no font but the main one.
func (d *Doc) ASCII() bool {
	for i := range len(d.text) {
		if d.text[i] >= 0x80 {
			return false
		}
	}
	return true
}

// Remote is the addresses of the pictures the page has room for but does not
// have, each once. Pictures that are hidden and tracking pixels are not there.
func (d *Doc) Remote() []string { return d.remote }

// Source is the HTML without the pictures, to choose fonts by.
func (p *Page) Source() string { return p.src }
