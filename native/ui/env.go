// Package ui holds the themed Gio widgets of the native thundergopher UI.
//
// The look is the one of frontend/src/app.css (system24 style). Every colour
// and size comes from the *theme.Theme in Env; nothing here hardcodes either.
// Widgets are plain structs: persistent state (hover, focus, scroll, editor
// text) lives in the struct, and Layout(gtx, env, ...) draws it. They take
// plain data, no mail or network types.
//
// Known deviation from app.css: the CSS body uses letter-spacing -0.05ch and
// small-caps with 0.05em tracking; Gio's text shaper has no letter spacing,
// so both are not reproduced (see DateDivider for the small-caps stand-in).
package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/theme"
)

// BodyWeight is the weight of normal text (body font-weight: 300 in app.css).
const BodyWeight = font.Light

// Env bundles what every widget needs. Create a new Env (or just replace Th)
// when the theme changes; it is cheap.
type Env struct {
	Th *theme.Theme
	// Shaper is used only when Fallback is nil (deterministic tests). Widgets
	// must get their shaper from ShaperFor.
	Shaper *text.Shaper
	// Fallback, when set, loads system fonts in the background for glyphs DM
	// Mono lacks.
	Fallback *fonts.Fallback
}

// ShaperFor returns the text shaper to draw s with. With Fallback set it also
// asks for any font s still needs; it does not wait for it.
func (e *Env) ShaperFor(s string) *text.Shaper {
	if e.Fallback != nil {
		return e.Fallback.ShaperFor(s)
	}
	return e.Shaper
}

// Font returns the theme font at weight w.
func (e *Env) Font(w font.Weight) font.Font {
	return font.Font{Typeface: e.Th.Typeface, Weight: w}
}

// Text draws s on one line in the given size, weight and colour, ellipsizing
// with "…" when it does not fit gtx.Constraints.Max.X. The line height is the
// theme's line-height times the size (CSS unitless line-height).
func (e *Env) Text(gtx layout.Context, s string, size unit.Sp, w font.Weight, c color.NRGBA) layout.Dimensions {
	return e.text(gtx, s, size, w, c, 1)
}

// TextWrap is Text without the one line limit: it wraps at word boundaries.
func (e *Env) TextWrap(gtx layout.Context, s string, size unit.Sp, w font.Weight, c color.NRGBA) layout.Dimensions {
	return e.text(gtx, s, size, w, c, 0)
}

// Body draws normal body text (base size, weight 300) in colour c.
func (e *Env) Body(gtx layout.Context, s string, c color.NRGBA) layout.Dimensions {
	return e.Text(gtx, s, e.Th.FontSize, BodyWeight, c)
}

// Small draws FsSM text at body weight.
func (e *Env) Small(gtx layout.Context, s string, c color.NRGBA) layout.Dimensions {
	return e.Text(gtx, s, e.Th.FsSM, BodyWeight, c)
}

func (e *Env) text(gtx layout.Context, s string, size unit.Sp, w font.Weight, c color.NRGBA, maxLines int) layout.Dimensions {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	mat := m.Stop()
	lbl := widget.Label{
		MaxLines:        maxLines,
		Truncator:       "…",
		LineHeight:      size,
		LineHeightScale: e.Th.LineHeight,
	}
	if maxLines == 1 {
		// Cut at any character, like CSS text-overflow: ellipsis.
		lbl.WrapPolicy = text.WrapGraphemes
	}
	if chromeSymbol(s) {
		return e.symbol(gtx, lbl, s, size, w, c)
	}
	return lbl.Layout(gtx, e.ShaperFor(s), e.Font(w), size, s, mat)
}

// chromeSymbol reports the symbols the UI itself draws that DM Mono lacks: the
// picker arrows and the status line separator. They are painted as shapes, so
// that the app's own chrome never makes it read the system fonts.
func chromeSymbol(s string) bool { return s == "▾" || s == "▴" || s == "│" }

// symbol paints a chrome symbol in the cell a "0" would take.
func (e *Env) symbol(gtx layout.Context, lbl widget.Label, s string, size unit.Sp, w font.Weight, c color.NRGBA) layout.Dimensions {
	cell := gtx
	cell.Constraints.Min = image.Point{}
	m := op.Record(gtx.Ops)
	d := lbl.Layout(cell, e.ShaperFor("0"), e.Font(w), size, "0", op.CallOp{})
	m.Stop()
	width, height := float32(d.Size.X), float32(d.Size.Y)
	if s == "│" {
		x := d.Size.X / 2
		FillRect(gtx, image.Rect(x, 0, x+max(1, gtx.Dp(1)), d.Size.Y), c)
		d.Size = gtx.Constraints.Constrain(d.Size)
		return d
	}
	em := float32(gtx.Sp(size))
	half, tall := width/2, em*0.3
	top := height - float32(d.Baseline) - em*0.45
	base, tip := top, top+tall
	if s == "▴" {
		base, tip = tip, base
	}
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(width/2-half, base))
	p.LineTo(f32.Pt(width/2+half, base))
	p.LineTo(f32.Pt(width/2, tip))
	p.Close()
	area := clip.Outline{Path: p.End()}.Op().Push(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	area.Pop()
	d.Size = gtx.Constraints.Constrain(d.Size)
	return d
}

// Measure returns the size s would take on one line, without drawing it.
func (e *Env) Measure(gtx layout.Context, s string, size unit.Sp, w font.Weight) image.Point {
	gtx.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
	m := op.Record(gtx.Ops)
	d := e.Text(gtx, s, size, w, color.NRGBA{})
	m.Stop()
	return d.Size
}

// Ch returns the width of "0" at the given size, the CSS ch unit.
func (e *Env) Ch(gtx layout.Context, size unit.Sp, w font.Weight) int {
	return e.Measure(gtx, "0", size, w).X
}

// LineHeightPx is the height of one line of text at size.
func (e *Env) LineHeightPx(gtx layout.Context, size unit.Sp) int {
	return e.Measure(gtx, "0", size, BodyWeight).Y
}

// MixColors returns a*t + b*(1-t) per channel in sRGB, like
// color-mix(in srgb, a t*100%, b).
func MixColors(a, b color.NRGBA, t float32) color.NRGBA {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	// Premultiplied weights so that transparent colours do not bleed.
	aw := t * float32(a.A) / 255
	bw := (1 - t) * float32(b.A) / 255
	alpha := aw + bw
	if alpha <= 0 {
		return color.NRGBA{}
	}
	mix := func(x, y uint8) uint8 {
		return uint8((float32(x)*aw+float32(y)*bw)/alpha + 0.5)
	}
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: uint8(alpha*255 + 0.5)}
}

// SubjectColor is the colour of a mail row subject: 65% Text3 + 35% Text4,
// computed from the theme like the CSS color-mix in .row .subject.
func SubjectColor(th *theme.Theme) color.NRGBA { return MixColors(th.Text3, th.Text4, 0.65) }

// WithAlpha scales the alpha channel of c by f (0..1).
func WithAlpha(c color.NRGBA, f float32) color.NRGBA {
	c.A = uint8(float32(c.A)*f + 0.5)
	return c
}

// FillRect paints r in colour c.
func FillRect(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	if r.Empty() {
		return
	}
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// StrokeRect paints a border of width w inside r, in colour c.
func StrokeRect(gtx layout.Context, r image.Rectangle, w int, c color.NRGBA) {
	if w <= 0 || r.Empty() {
		return
	}
	FillRect(gtx, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+w), c)
	FillRect(gtx, image.Rect(r.Min.X, r.Max.Y-w, r.Max.X, r.Max.Y), c)
	FillRect(gtx, image.Rect(r.Min.X, r.Min.Y+w, r.Min.X+w, r.Max.Y-w), c)
	FillRect(gtx, image.Rect(r.Max.X-w, r.Min.Y+w, r.Max.X, r.Max.Y-w), c)
}

// lerpColor is MixColors with the argument order of an animation: t=0 gives a,
// t=1 gives b.
func lerpColor(a, b color.NRGBA, t float32) color.NRGBA { return MixColors(b, a, t) }

func smallCaps(s string) string { return strings.ToUpper(s) }
