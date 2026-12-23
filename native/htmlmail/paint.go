package htmlmail

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"
)

// slant is the shear of italics: the main font has none.
const slant = .2

// Paint draws the part of the page that starts at top and is view pixels
// large, with its corner at the origin. scale is device pixels per CSS pixel,
// before the zoom of the page; top is in device pixels too. im may be nil.
func (d *Doc) Paint(ops *op.Ops, sh *text.Shaper, im *Images, view image.Point, top int, scale float32) {
	k := scale * d.Zoom
	defer clip.Rect{Max: view}.Push(ops).Pop()
	paint.FillShape(ops, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, clip.Rect{Max: view}.Op())
	if im != nil {
		im.begin()
	}
	bounds := image.Rectangle{Max: view}
	round := func(v float32) int { return int(math.Round(float64(v))) }
	box := func(x, y, w, h float32) image.Rectangle {
		r := image.Rect(round(x*k), round(y*k)-top, round((x+w)*k), round((y+h)*k)-top)
		if w == h { // round things stay round
			r.Max.Y = r.Min.Y + r.Dx()
		}
		// A thin line stays visible.
		r.Max.X, r.Max.Y = max(r.Max.X, r.Min.X+1), max(r.Max.Y, r.Min.Y+1)
		return r
	}
	for i := range d.rects {
		r := &d.rects[i]
		y0, y1 := r.y*k-float32(top), (r.y+r.h)*k-float32(top)
		if im != nil && r.img != 0 && y1 > float32(-view.Y) && y0 < float32(2*view.Y) {
			// Near enough to be decoded.
			b := box(r.x, r.y, r.w, r.h)
			if pic, ok := im.get(r.img, b.Size()); ok && b.Overlaps(bounds) {
				drawImage(ops, pic, b, r.radius.on(b, k))
				continue
			}
		}
		if y1 < 0 || y0 > float32(view.Y) {
			continue
		}
		b := box(r.x, r.y, r.w, r.h)
		if r.img != 0 { // not decoded yet
			paint.FillShape(ops, placeFill, clip.Rect(b.Intersect(bounds)).Op())
			continue
		}
		rr := r.radius.on(b, k)
		switch {
		case r.ring > 0:
			ring := float32(max(1, round(r.ring*k)))
			if r.radius == (corners{}) {
				outline(ops, b, int(ring), r.c)
				continue
			}
			ringPath(ops, rr, ring, r.c)
		case r.radius != (corners{}):
			paint.FillShape(ops, r.c, rr.Op(ops))
		default:
			paint.FillShape(ops, r.c, clip.Rect(b.Intersect(bounds)).Op())
		}
	}
	var glyphs []text.Glyph
	for i := range d.runs {
		r := &d.runs[i]
		look := &d.looks[r.look]
		size := look.size * k
		y := r.base*k - float32(top)
		if y+size < 0 || y-size*1.5 > float32(view.Y) || r.x*k > float32(view.X) {
			continue
		}
		p := text.Parameters{Font: fontOf(d.face, look.bold), PxPerEm: fixed.Int26_6(size * 64), MaxWidth: 1 << 24}
		if look.rtl {
			p.Locale.Direction = system.RTL
		}
		sh.LayoutString(p, d.text[r.off:r.off+r.n])
		glyphs = glyphs[:0]
		var x0 fixed.Int26_6
		for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
			if len(glyphs) == 0 || g.X < x0 {
				x0 = g.X
			}
			glyphs = append(glyphs, g)
		}
		// Shape puts the first glyph at the origin.
		at := f32.AffineId()
		if look.italic {
			at = at.Shear(f32.Point{}, -float32(math.Atan(slant)), 0)
		}
		at = at.Offset(f32.Pt(r.x*k, float32(round(y))))
		t := op.Affine(at).Push(ops)
		paint.FillShape(ops, look.fg, clip.Outline{Path: sh.Shape(glyphs)}.Op())
		if c := sh.Bitmaps(glyphs); c != (op.CallOp{}) {
			c.Add(ops)
		}
		t.Pop()
		line := func(dy float32) {
			h := max(1, round(size/16))
			y := round(y + dy*size)
			paint.FillShape(ops, look.fg, clip.Rect(image.Rect(round(r.x*k), y, round((r.x+r.w)*k), y+h).Intersect(bounds)).Op())
		}
		if look.under {
			line(.12)
		}
		if look.strike {
			line(-.28)
		}
	}
}

// outline draws a square cornered border without a stroke.
func outline(ops *op.Ops, b image.Rectangle, w int, c color.NRGBA) {
	for _, r := range []image.Rectangle{
		{b.Min, image.Pt(b.Max.X, b.Min.Y+w)},
		{image.Pt(b.Min.X, b.Max.Y-w), b.Max},
		{image.Pt(b.Min.X, b.Min.Y+w), image.Pt(b.Min.X+w, b.Max.Y-w)},
		{image.Pt(b.Max.X-w, b.Min.Y+w), image.Pt(b.Max.X, b.Max.Y-w)},
	} {
		if r.Dx() > 0 && r.Dy() > 0 {
			paint.FillShape(ops, c, clip.Rect(r).Op())
		}
	}
}

// on is the rounded rectangle b, k pixels per CSS pixel.
func (c corners) on(b image.Rectangle, k float32) clip.RRect {
	r := func(i int) int { return min(int(float32(c[i])*k+.5), b.Dx()/2, b.Dy()/2) }
	return clip.RRect{Rect: b, NW: r(0), NE: r(1), SE: r(2), SW: r(3)}
}

// ringPath draws the outline of rr, w wide and inside it.
func ringPath(ops *op.Ops, rr clip.RRect, w float32, c color.NRGBA) {
	// The middle of the line, which may be between pixels.
	var p clip.Path
	p.Begin(ops)
	h := w / 2
	x0, y0, x1, y1 := float32(rr.Rect.Min.X)+h, float32(rr.Rect.Min.Y)+h, float32(rr.Rect.Max.X)-h, float32(rr.Rect.Max.Y)-h
	nw, ne, se, sw := max(0, float32(rr.NW)-h), max(0, float32(rr.NE)-h), max(0, float32(rr.SE)-h), max(0, float32(rr.SW)-h)
	const q = 1 - .5522847 // of a quarter circle as a cubic curve
	p.MoveTo(f32.Pt(x0+nw, y0))
	p.LineTo(f32.Pt(x1-ne, y0))
	p.CubeTo(f32.Pt(x1-ne*q, y0), f32.Pt(x1, y0+ne*q), f32.Pt(x1, y0+ne))
	p.LineTo(f32.Pt(x1, y1-se))
	p.CubeTo(f32.Pt(x1, y1-se*q), f32.Pt(x1-se*q, y1), f32.Pt(x1-se, y1))
	p.LineTo(f32.Pt(x0+sw, y1))
	p.CubeTo(f32.Pt(x0+sw*q, y1), f32.Pt(x0, y1-sw*q), f32.Pt(x0, y1-sw))
	p.LineTo(f32.Pt(x0, y0+nw))
	p.CubeTo(f32.Pt(x0, y0+nw*q), f32.Pt(x0+nw*q, y0), f32.Pt(x0+nw, y0))
	p.Close()
	paint.FillShape(ops, c, clip.Stroke{Path: p.End(), Width: w}.Op())
}

func drawImage(ops *op.Ops, pic paint.ImageOp, b image.Rectangle, shape clip.RRect) {
	s := pic.Size()
	defer shape.Push(ops).Pop()
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(float32(b.Dx())/float32(s.X), float32(b.Dy())/float32(s.Y))).
		Offset(f32.Pt(float32(b.Min.X), float32(b.Min.Y)))).Push(ops).Pop()
	pic.Add(ops)
	paint.PaintOp{}.Add(ops)
}
