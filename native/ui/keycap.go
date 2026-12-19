package ui

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
)

// Keycap is a small key hint chip: Text4 text in a 1px Border outline. It is
// the bordered version of .help-keys / .key-hint, used in the idle view and
// the help overlay. FsSM text, so it stays subtle.
type Keycap struct{ Key string }

// Layout draws the chip; it is at least as wide as it is tall.
func (k Keycap) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	px := gtx.Dp(th.EmDp(0.4)) // horizontal padding
	py := gtx.Dp(1)
	line := gtx.Dp(1) // .input / .btn use a 1px border
	g := gtx
	g.Constraints.Min = image.Point{}
	g.Constraints.Max.X = max(0, gtx.Constraints.Max.X-2*(px+line))
	rec := op.Record(gtx.Ops)
	d := env.Text(g, k.Key, th.FsSM, BodyWeight, th.Text4)
	call := rec.Stop()
	h := d.Size.Y + 2*(py+line)
	w := max(d.Size.X+2*(px+line), h)
	StrokeRect(gtx, image.Rect(0, 0, w, h), line, th.Border)
	off := op.Offset(image.Pt((w-d.Size.X)/2, py+line)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: image.Pt(w, h), Baseline: d.Baseline + py + line}
}

// KeyHint is one line of the key help (.idle-key): the key caps, then what
// they do.
type KeyHint struct {
	Keys []string
	Desc string
}

// Layout draws the caps in a column at least 7ch wide, then the description.
func (k KeyHint) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	ch := env.Ch(gtx, th.FsSM, BodyWeight)
	gap := ch / 2
	var kids []layout.FlexChild
	for i, key := range k.Keys {
		key := key
		if i > 0 {
			kids = append(kids, layout.Rigid(layout.Spacer{Width: pxDp(gtx, gap)}.Layout))
		}
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return Keycap{key}.Layout(gtx, env)
		}))
	}
	col := func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = 0
		d := layout.Flex{Alignment: layout.Baseline}.Layout(gtx, kids...)
		d.Size.X = max(d.Size.X, 7*ch)
		return d
	}
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
		layout.Rigid(col),
		layout.Rigid(layout.Spacer{Width: pxDp(gtx, ch)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return env.Small(gtx, k.Desc, th.Text3)
		}),
	)
}
