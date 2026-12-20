package screens

import (
	"image"
	"image/color"
	"strconv"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/native/ui"
)

// dp converts a pixel count to Dp for the current metric.
func dp(gtx layout.Context, px int) unit.Dp { return unit.Dp(float32(px) / gtx.Metric.PxPerDp) }

// navItem is a clickable `.list li`: padding 4px 8px, Hover background under
// the pointer, Active background when current. It is not focusable, so a click
// never takes keyboard focus away from the list.
type navItem struct {
	click gesture.Click
}

// Clicked reports (once) a click since the last call.
func (n *navItem) Clicked(gtx layout.Context) bool {
	clicked := false
	for {
		e, ok := n.click.Update(gtx.Source)
		if !ok {
			return clicked
		}
		if e.Kind == gesture.KindClick {
			clicked = true
		}
	}
}

// Layout draws the item across gtx.Constraints.Max.X. disabled items ("soon")
// have no hover and no click area.
func (n *navItem) Layout(gtx layout.Context, env *ui.Env, active, disabled bool, content layout.Widget) layout.Dimensions {
	w := gtx.Constraints.Max.X
	px, py := gtx.Dp(8), gtx.Dp(4)
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(max(0, w-2*px), 1<<20)}
	rec := op.Record(gtx.Ops)
	d := content(g)
	call := rec.Stop()
	size := image.Pt(w, d.Size.Y+2*py)
	switch {
	case active:
		ui.FillRect(gtx, image.Rectangle{Max: size}, env.Th.Active)
	case !disabled && n.click.Hovered():
		ui.FillRect(gtx, image.Rectangle{Max: size}, env.Th.Hover)
	}
	off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	if !disabled {
		defer clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops).Pop()
		pointer.CursorPointer.Add(gtx.Ops)
		n.click.Add(gtx.Ops)
	}
	return layout.Dimensions{Size: size}
}

// Checkbox is `.check`: a small box in Border (BorderHover when hovered or
// focused) filled with BorderHover when on (accent-color: var(--border-hover)),
// then its label in Text4 at FsSM. Space toggles it while focused.
type Checkbox struct {
	Label   string
	Checked bool

	click gesture.Click
}

// Focused reports keyboard focus.
func (c *Checkbox) Focused(gtx layout.Context) bool { return gtx.Focused(c) }

// Layout draws the checkbox at its natural size.
func (c *Checkbox) Layout(gtx layout.Context, env *ui.Env) layout.Dimensions {
	th := env.Th
	for {
		e, ok := c.click.Update(gtx.Source)
		if !ok {
			break
		}
		switch e.Kind {
		case gesture.KindPress:
			gtx.Execute(key.FocusCmd{Tag: c})
		case gesture.KindClick:
			c.Checked = !c.Checked
		}
	}
	for {
		ev, ok := gtx.Event(key.FocusFilter{Target: c}, key.Filter{Focus: c, Name: key.NameSpace})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press && ke.Name == key.NameSpace {
			c.Checked = !c.Checked
		}
	}

	focused := gtx.Focused(c)
	box := gtx.Sp(th.Em(0.8))
	line := gtx.Dp(1)
	gap := gtx.Dp(4)
	g := gtx
	g.Constraints.Min = image.Point{}
	rec := op.Record(gtx.Ops)
	d := env.Small(g, c.Label, th.Text4)
	call := rec.Stop()
	h := max(box, d.Size.Y)
	size := image.Pt(box+gap+d.Size.X, h)

	col := th.Border
	if focused || c.click.Hovered() {
		col = th.BorderHover
	}
	by := (h - box) / 2
	ui.StrokeRect(gtx, image.Rect(0, by, box, by+box), line, col)
	if c.Checked {
		in := line + gtx.Dp(2)
		ui.FillRect(gtx, image.Rect(in, by+in, box-in, by+box-in), th.BorderHover)
	}
	off := op.Offset(image.Pt(box+gap, (h-d.Size.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()

	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	c.click.Add(gtx.Ops)
	event.Op(gtx.Ops, c)
	area.Pop()
	return layout.Dimensions{Size: size, Baseline: h}
}

// muted draws one wrapped line group in colour c at body size.
func wrapText(gtx layout.Context, env *ui.Env, s string, c color.NRGBA) layout.Dimensions {
	return env.TextWrap(gtx, s, env.Th.FontSize, ui.BodyWeight, c)
}

func wrapSmall(gtx layout.Context, env *ui.Env, s string, c color.NRGBA) layout.Dimensions {
	return env.TextWrap(gtx, s, env.Th.FsSM, ui.BodyWeight, c)
}

// vgap is a vertical spacer of px pixels.
func vgap(gtx layout.Context, px int) layout.Dimensions {
	return layout.Dimensions{Size: image.Pt(0, px)}
}

func itoa(n int) string { return strconv.Itoa(n) }
