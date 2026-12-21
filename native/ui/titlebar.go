package ui

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// TitleBar is a slim window bar for compositors that draw no decorations of
// their own: the title on the left, minimise, maximise and close on the right.
// Dragging the empty part moves the window. Colours are all theme tokens.
//
// The bar only reports what the user asked for; the caller performs it. It
// knows nothing about mail, drafts or sending.
//
// Keep a TitleBar in a struct field; do not copy it after first use.
type TitleBar struct {
	minimize, maximize, close Hit
}

// TitleBarHeight is the bar height.
const TitleBarHeight = unit.Dp(24)

const titleBtnWidth = unit.Dp(36)

// Layout draws the bar at the top of gtx.Constraints.Max.X wide and
// TitleBarHeight high. maximized says whether the window is maximised now (the
// middle button then restores). The returned action is 0 when nothing was
// clicked.
func (t *TitleBar) Layout(gtx layout.Context, env *Env, title string, maximized bool) (layout.Dimensions, system.Action) {
	th := env.Th
	w, h := gtx.Constraints.Max.X, gtx.Dp(TitleBarHeight)
	bw := gtx.Dp(titleBtnWidth)
	line := max(1, gtx.Dp(th.BorderThickness))

	FillRect(gtx, image.Rect(0, 0, w, h), th.Bg4)
	FillRect(gtx, image.Rect(0, h-line, w, h), th.Border)

	// Drag area: everything left of the buttons.
	dragW := max(0, w-3*bw)
	func() {
		defer clip.Rect(image.Rect(0, 0, dragW, h)).Push(gtx.Ops).Pop()
		system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	}()

	// Title.
	pad := gtx.Dp(th.PanelPad)
	func() {
		defer clip.Rect(image.Rect(pad, 0, max(pad, dragW), h)).Push(gtx.Ops).Pop()
		g := gtx
		g.Constraints = layout.Exact(image.Pt(max(0, dragW-pad), h))
		cell := layout.Inset{Left: unit.Dp(float32(pad) / gtx.Metric.PxPerDp)}
		cell.Layout(g, func(g layout.Context) layout.Dimensions {
			return layout.W.Layout(g, func(g layout.Context) layout.Dimensions {
				g.Constraints.Min = image.Point{}
				return env.Small(g, title, th.Text4)
			})
		})
	}()

	// Buttons.
	var act system.Action
	btn := func(i int, hit *Hit, draw func(gtx layout.Context, r image.Rectangle)) bool {
		r := image.Rect(w-(3-i)*bw, 0, w-(2-i)*bw, h-line)
		off := op.Offset(r.Min).Push(gtx.Ops)
		hit.Add(gtx, r.Size(), false, true)
		off.Pop()
		if hit.Hovered() {
			bg := th.Hover
			if i == 2 {
				bg = th.Red
			}
			FillRect(gtx, r, bg)
		}
		draw(gtx, r)
		return hit.Clicked()
	}
	ink := func(i int, hit *Hit) (c color.NRGBA) {
		c = th.Text3
		if hit.Hovered() {
			c = th.Text1
			if i == 2 {
				c = th.Bg4
			}
		}
		return c
	}
	if btn(0, &t.minimize, func(gtx layout.Context, r image.Rectangle) {
		c := ink(0, &t.minimize)
		cx, cy := r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2
		half := gtx.Dp(5)
		FillRect(gtx, image.Rect(cx-half, cy+gtx.Dp(3), cx+half, cy+gtx.Dp(3)+line), c)
	}) {
		act |= system.ActionMinimize
	}
	if btn(1, &t.maximize, func(gtx layout.Context, r image.Rectangle) {
		c := ink(1, &t.maximize)
		cx, cy := r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2
		half := gtx.Dp(5)
		box := image.Rect(cx-half, cy-half, cx+half, cy+half)
		if maximized {
			// Restore glyph: two overlapping outlines.
			off := gtx.Dp(2)
			outline(gtx, image.Rect(box.Min.X, box.Min.Y+off, box.Max.X-off, box.Max.Y), line, c)
			outline(gtx, image.Rect(box.Min.X+off, box.Min.Y, box.Max.X, box.Max.Y-off), line, c)
			return
		}
		outline(gtx, box, line, c)
	}) {
		if maximized {
			act |= system.ActionUnmaximize
		} else {
			act |= system.ActionMaximize
		}
	}
	if btn(2, &t.close, func(gtx layout.Context, r image.Rectangle) {
		c := ink(2, &t.close)
		cx, cy := float32(r.Min.X+r.Dx()/2), float32(r.Min.Y+r.Dy()/2)
		half := float32(gtx.Dp(5))
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(f32.Pt(cx-half, cy-half))
		p.LineTo(f32.Pt(cx+half, cy+half))
		p.MoveTo(f32.Pt(cx+half, cy-half))
		p.LineTo(f32.Pt(cx-half, cy+half))
		area := clip.Stroke{Path: p.End(), Width: float32(line)}.Op().Push(gtx.Ops)
		paint.ColorOp{Color: c}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		area.Pop()
	}) {
		act |= system.ActionClose
	}
	return layout.Dimensions{Size: image.Pt(w, h)}, act
}

// outline strokes the rectangle r with lines of thickness t.
func outline(gtx layout.Context, r image.Rectangle, t int, c color.NRGBA) {
	FillRect(gtx, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+t), c)
	FillRect(gtx, image.Rect(r.Min.X, r.Max.Y-t, r.Max.X, r.Max.Y), c)
	FillRect(gtx, image.Rect(r.Min.X, r.Min.Y, r.Min.X+t, r.Max.Y), c)
	FillRect(gtx, image.Rect(r.Max.X-t, r.Min.Y, r.Max.X, r.Max.Y), c)
}
