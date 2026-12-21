package screens

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/native/ui"
)

// layoutActionBar draws the question bar of a pending action above the status
// line (same look as the link bar: Bg4, 1px Border): the question and the yes
// and cancel buttons, then detail lines, then the optional input. Nothing
// runs before yes is clicked or y pressed; Escape and cancel drop it.
func (a *App) layoutActionBar(gtx layout.Context) layout.Dimensions {
	env := &a.Env
	th := env.Th
	p := a.pending
	W := gtx.Constraints.Max.X
	px, py, bl := gtx.Dp(8), gtx.Dp(3), gtx.Dp(1)
	tg := gtx
	tg.Constraints = layout.Constraints{Max: image.Pt(max(0, W-2*(px+bl)), 1<<20)}

	hint := keysFor(ActConfirm) + " yes · esc no"
	rec := op.Record(gtx.Ops)
	d := layout.Flex{Axis: layout.Vertical}.Layout(tg,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return env.TextWrap(gtx, p.title, th.Em(0.95), ui.BodyWeight, th.Text2)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return env.Text(gtx, hint, th.Em(0.8), ui.BodyWeight, th.Text4)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return p.yesBtn.Layout(gtx, env)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.noBtn.Layout(gtx, env) }),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var kids []layout.FlexChild
			for _, line := range p.details {
				line := line
				kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return env.TextWrap(gtx, line, th.Em(0.9), ui.BodyWeight, th.Text3)
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.input == nil {
				return layout.Dimensions{}
			}
			return layout.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return env.Small(gtx, p.inLabel, th.Text4)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return p.input.Layout(gtx, env) }),
				)
			})
		}),
	)
	call := rec.Stop()
	size := image.Pt(W, d.Size.Y+2*(py+bl))
	ui.FillRect(gtx, image.Rectangle{Max: size}, th.Bg4)
	ui.StrokeRect(gtx, image.Rectangle{Max: size}, bl, th.Border)
	off := op.Offset(image.Pt(px+bl, py+bl)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()

	if p.input != nil {
		p.input.Changed()
		if p.input.Submitted() {
			a.confirmPending()
			gtx.Execute(op.InvalidateCmd{})
			return layout.Dimensions{Size: size}
		}
	}
	switch {
	case p.yesBtn.Clicked(gtx):
		a.confirmPending()
		gtx.Execute(op.InvalidateCmd{})
	case p.noBtn.Clicked(gtx):
		a.cancelPending()
		gtx.Execute(op.InvalidateCmd{})
	}
	return layout.Dimensions{Size: size}
}

// layoutMove draws the move-to-folder modal: a scrim, a small panel and the
// themed Picker, open. Enter picks, Escape or a click outside cancels.
func (a *App) layoutMove(gtx layout.Context) {
	env := &a.Env
	th := env.Th
	st := a.move
	ws := gtx.Constraints.Max
	ui.FillRect(gtx, image.Rectangle{Max: ws}, th.Backdrop)
	a.hitMoveScrim.Add(gtx, ws, false, false)

	bw := gtx.Dp(th.BorderThickness)
	padX, padY := gtx.Dp(16), gtx.Dp(12)
	inner := min(gtx.Sp(th.Em(28)), max(0, ws.X-4*gtx.Dp(th.Gap)-2*(padX+bw)))
	room := gtx.Dp(th.EmDp(14)) + gtx.Dp(8) // the open list needs this much below the button

	cg := gtx
	cg.Constraints = layout.Constraints{Min: image.Pt(inner, 0), Max: image.Pt(inner, 1<<20)}
	title := "move " + msgs(st.job.n) + " to..."
	rec := op.Record(gtx.Ops)
	d := layout.Flex{Axis: layout.Vertical}.Layout(cg,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.Text(gtx, title, th.FontSize, th.LabelFontWeight, th.Text3)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.Small(gtx, "up/down choose · enter move · esc cancel", th.Text4)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Dp(8)) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return st.picker.Layout(gtx, env) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, room) }),
	)
	call := rec.Stop()
	size := image.Pt(inner+2*(padX+bw), d.Size.Y+2*(padY+bw))
	pos := image.Pt(max(0, (ws.X-size.X)/2), max(0, (ws.Y-size.Y)/3))
	func() {
		defer op.Offset(pos).Push(gtx.Ops).Pop()
		r := image.Rectangle{Max: size}
		ui.FillRect(gtx, r, th.Bg4)
		ui.StrokeRect(gtx, r, bw, th.Border)
		func() {
			defer op.Offset(image.Pt(padX+bw, padY+bw)).Push(gtx.Ops).Pop()
			call.Add(gtx.Ops)
		}()
	}()
	if v, ok := st.picker.Changed(); ok {
		a.finishMove(v)
		gtx.Execute(op.InvalidateCmd{})
	} else if !st.picker.Open() {
		a.move = nil // Escape, or a click outside
		gtx.Execute(op.InvalidateCmd{})
	}
	a.hitMoveScrim.Clicked()
}
