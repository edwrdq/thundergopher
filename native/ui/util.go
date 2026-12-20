package ui

import (
	"image"

	"gioui.org/op"
	"image/color"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/unit"
)

// pxDp converts a pixel count to Dp for the current metric.
func pxDp(gtx layout.Context, px int) unit.Dp { return unit.Dp(float32(px) / gtx.Metric.PxPerDp) }

type (
	fontWeight = font.Weight
	nrgba      = color.NRGBA
)

type keyFilter = event.Filter

// keyArea registers tag as a keyboard focus target for the current clip area.
func keyArea(gtx layout.Context, tag event.Tag) { event.Op(gtx.Ops, tag) }

// opOffsetX translates the drawing by x pixels; call the result to undo it.
func opOffsetX(gtx layout.Context, x int) func() {
	s := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
	return s.Pop
}

func invalidate() op.InvalidateCmd { return op.InvalidateCmd{} }
