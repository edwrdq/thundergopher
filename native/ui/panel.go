package ui

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
)

// Panel is .panel: Bg4 background, a border, and a label cut into the top
// border. The border turns BorderHover (and the label Text3) while the panel
// is Focused (.panel.focused) or the pointer is over it (.panel:hover), faded
// over Theme.BorderHoverTransition.
type Panel struct {
	// Label is drawn on the top border; it may be live text.
	Label string
	// Focused marks the panel the keyboard drives.
	Focused bool
	// ForceHover draws the hovered look without a pointer (galleries,
	// screenshots).
	ForceHover bool

	hover   gesture.Hover
	hovered bool
	fade    fade
}

// Hovered reports whether the pointer was over the panel at the last Layout.
func (p *Panel) Hovered() bool { return p.hovered }

// Layout draws the panel and calls content inside it, padded by PanelPad.
//
// The label overhangs the top edge by about half its height, so leave room
// above the panel (app.css: .layout padding-top gap*1.5).
//
// Size: the width is gtx.Constraints.Max.X. The height is the content height
// plus padding and border, but at least gtx.Constraints.Min.Y, so give the
// panel a Min.Y == Max.Y to make it fill a grid cell.
func (p *Panel) Layout(gtx layout.Context, env *Env, content layout.Widget) layout.Dimensions {
	th := env.Th
	bw := gtx.Dp(th.BorderThickness)
	pad := gtx.Dp(th.PanelPad)

	hovered := p.hover.Update(gtx.Source)
	p.hovered = hovered
	k := p.fade.step(gtx, p.Focused || p.ForceHover || hovered, th.BorderHoverTransition)
	borderCol := lerpColor(th.Border, th.BorderHover, k)
	labelCol := lerpColor(th.LabelColor, th.Text3, k)

	width := gtx.Constraints.Max.X
	inset := bw + pad
	// Content.
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{
		Min: image.Point{},
		Max: image.Pt(max(0, width-2*inset), max(0, gtx.Constraints.Max.Y-2*inset)),
	}
	if gtx.Constraints.Min.Y > 0 {
		cgtx.Constraints.Min.Y = max(0, gtx.Constraints.Min.Y-2*inset)
	}
	rec := op.Record(gtx.Ops)
	cd := content(cgtx)
	call := rec.Stop()
	height := max(cd.Size.Y+2*inset, gtx.Constraints.Min.Y)
	size := image.Pt(width, height)
	r := image.Rectangle{Max: size}

	FillRect(gtx, r, th.Bg4)
	StrokeRect(gtx, r, bw, borderCol)
	func() {
		defer clip.Rect(image.Rect(bw, bw, size.X-bw, size.Y-bw)).Push(gtx.Ops).Pop()
		defer op.Offset(image.Pt(inset, inset)).Push(gtx.Ops).Pop()
		call.Add(gtx.Ops)
	}()

	// The label sits on the top border, vertically centred on the border line.
	if p.Label != "" {
		lp := gtx.Dp(th.LabelPad)
		lgtx := gtx
		lgtx.Constraints = layout.Constraints{Max: image.Pt(max(0, size.X-2*(bw+gtx.Dp(th.LabelInset)+lp)), 1<<20)}
		rec := op.Record(gtx.Ops)
		ld := env.Text(lgtx, p.Label, th.FontSize, th.LabelFontWeight, labelCol)
		lcall := rec.Stop()
		// CSS: left: 8px from the padding box, i.e. after the border.
		x := bw + gtx.Dp(th.LabelInset)
		y := bw/2 - ld.Size.Y/2
		FillRect(gtx, image.Rect(x, y, x+ld.Size.X+2*lp, y+ld.Size.Y), th.Bg4)
		stack := op.Offset(image.Pt(x+lp, y)).Push(gtx.Ops)
		lcall.Add(gtx.Ops)
		stack.Pop()
	}

	// Hover area on top of everything, letting events pass to the content.
	pass := pointer.PassOp{}.Push(gtx.Ops)
	cl := clip.Rect(r).Push(gtx.Ops)
	p.hover.Add(gtx.Ops)
	cl.Pop()
	pass.Pop()

	return layout.Dimensions{Size: size}
}
