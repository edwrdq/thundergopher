package ui

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
)

// Swatch draws .swatch: a square of 0.65 of size in the colour of account
// acct (0-based, wraps), with its bottom on the text baseline (Dimensions.Baseline is measured from the bottom, so 0)
// (vertical-align: baseline). size is the font size of the surrounding text.
func Swatch(gtx layout.Context, env *Env, acct int, size unit.Sp) layout.Dimensions {
	s := gtx.Sp(unit.Sp(float32(size) * 0.65))
	FillRect(gtx, image.Rect(0, 0, s, s), env.Th.Acct(acct))
	return layout.Dimensions{Size: image.Pt(s, s)} // Baseline 0: Gio measures it up from the bottom
}

// SectionHead is .section-head: FsXS Text4 small caps with a top margin of
// Gap and 4px below, padded 0 8px. Lay it out over the full width.
func SectionHead(gtx layout.Context, env *Env, label string) layout.Dimensions {
	th := env.Th
	top := gtx.Dp(th.Gap)
	bottom := gtx.Dp(4)
	px := gtx.Dp(rowPadX)
	g := gtx
	g.Constraints.Min = image.Point{}
	g.Constraints.Max.X = max(0, gtx.Constraints.Max.X-2*px)
	rec := op.Record(gtx.Ops)
	d := SmallCaps(g, env, label, th.FsXS, BodyWeight, th.Text4)
	call := rec.Stop()
	off := op.Offset(image.Pt(px, top)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, top+d.Size.Y+bottom)}
}

// Badge draws .folders .badge: an Accent pill-less box with Bg4 text in FsXS
// at LabelFontWeight, padded 0 5px. Its width is its content.
func Badge(gtx layout.Context, env *Env, label string) layout.Dimensions {
	th := env.Th
	px := gtx.Dp(5)
	g := gtx
	g.Constraints.Min = image.Point{}
	rec := op.Record(gtx.Ops)
	d := env.Text(g, label, th.FsXS, th.LabelFontWeight, th.Bg4)
	call := rec.Stop()
	size := image.Pt(d.Size.X+2*px, d.Size.Y)
	FillRect(gtx, image.Rectangle{Max: size}, th.Accent)
	off := op.Offset(image.Pt(px, 0)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: size, Baseline: d.Baseline}
}

// Button is .btn: transparent, a 1px Border outline that turns BorderHover on
// hover and keyboard focus, Text3 text, padding 2px 10px. Disabled dims the
// text to Text4. Emphasis is the compose "send" look (BorderHover border
// always).
type Button struct {
	Label    string
	Disabled bool
	Emphasis bool
	// ShowHover draws the hovered look without a pointer (galleries,
	// screenshots).
	ShowHover bool

	click widget.Clickable
	fade  fade
}

// Clicked reports (once) whether the button was clicked, or activated with
// Enter/Space while focused, since the last call.
func (b *Button) Clicked(gtx layout.Context) bool {
	if b.Disabled {
		return false
	}
	return b.click.Clicked(gtx)
}

// Focused reports keyboard focus.
func (b *Button) Focused(gtx layout.Context) bool { return gtx.Focused(&b.click) }

// Layout draws the button at its natural size.
func (b *Button) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	if b.Disabled {
		gtx = gtx.Disabled()
	}
	return b.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		hot := !b.Disabled && (b.click.Hovered() || gtx.Focused(&b.click) || b.Emphasis || b.ShowHover)
		k := b.fade.step(gtx, hot, th.BorderHoverTransition)
		line := gtx.Dp(1)
		px, py := gtx.Dp(10), gtx.Dp(2)
		g := gtx
		g.Constraints.Min = image.Point{}
		g.Constraints.Max.X = max(0, gtx.Constraints.Max.X-2*(px+line))
		col := th.Text3
		if b.Disabled {
			col = th.Text4
		}
		rec := op.Record(gtx.Ops)
		d := env.Text(g, b.Label, th.FontSize, BodyWeight, col)
		call := rec.Stop()
		size := image.Pt(d.Size.X+2*(px+line), d.Size.Y+2*(py+line))
		StrokeRect(gtx, image.Rectangle{Max: size}, line, lerpColor(th.Border, th.BorderHover, k))
		off := op.Offset(image.Pt(px+line, py+line)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: size, Baseline: d.Baseline + py + line}
	})
}
