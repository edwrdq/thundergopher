package screens

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/native/ui"
)

// helpNote is the last line of the help overlay (App.tsx).
const helpNote = "mail is only ever sent by clicking send; no key sends mail."

// layoutHelp draws the help overlay (.help-backdrop > .help) over the whole
// window: a Backdrop scrim, and a centred panel titled "keys" with one row per
// Keymap entry, the key text in Text4 and the description beside it, in two
// aligned columns. Clicking the scrim closes it; clicking the panel does not.
func (a *App) layoutHelp(gtx layout.Context) {
	env := &a.Env
	th := env.Th
	ws := gtx.Constraints.Max
	ui.FillRect(gtx, image.Rectangle{Max: ws}, th.Backdrop)
	// The scrim goes first (below), the panel's own area after it (above), so
	// a click on the panel never reaches the scrim.
	a.hitScrim.Add(gtx, ws, false, false)

	bw := gtx.Dp(th.BorderThickness)
	padX, padY := gtx.Dp(16), gtx.Dp(12)
	colGap := gtx.Dp(8)
	rowPad := gtx.Dp(2)

	keyW, descW := 0, 0
	table := allHelpRows()
	for _, r := range table {
		keyW = max(keyW, env.Measure(gtx, r[0], th.FontSize, ui.BodyWeight).X)
		descW = max(descW, env.Measure(gtx, r[1], th.FontSize, ui.BodyWeight).X)
	}
	title := env.Measure(gtx, "keys", th.FontSize, th.LabelFontWeight).X
	note := env.Measure(gtx, helpNote, th.FsSM, ui.BodyWeight).X
	inner := max(title, note, keyW+colGap+descW)
	margin := gtx.Dp(th.Gap) * 2
	inner = max(0, min(inner, ws.X-2*margin-2*(padX+bw)))

	// The rows scroll (mouse wheel) when the window is too short for them.
	titleH := env.Measure(gtx, "keys", th.FontSize, th.LabelFontWeight).Y + gtx.Dp(8)
	noteH := env.Measure(gtx, helpNote, th.FsSM, ui.BodyWeight).Y + gtx.Sp(th.FontSize)
	listMax := max(gtx.Dp(60), ws.Y-2*margin-2*(padY+bw)-titleH-noteH)
	a.helpList.Axis = layout.Vertical
	rows := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.Text(gtx, "keys", th.FontSize, th.LabelFontWeight, th.Text3)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Dp(8)) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.Y = listMax
			return a.helpList.Layout(gtx, len(table), func(gtx layout.Context, i int) layout.Dimensions {
				r := table[i]
				return layout.Inset{Top: dp(gtx, rowPad), Bottom: dp(gtx, rowPad)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints = layout.Constraints{Min: image.Pt(keyW+colGap, 0), Max: image.Pt(keyW+colGap, 1<<20)}
							return env.Body(gtx, r[0], th.Text4)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return env.TextWrap(gtx, r[1], th.FontSize, ui.BodyWeight, th.Text3)
						}),
					)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Sp(th.FontSize)) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.TextWrap(gtx, helpNote, th.FsSM, ui.BodyWeight, th.Text4)
		}),
	}

	cg := gtx
	cg.Constraints = layout.Constraints{Min: image.Pt(inner, 0), Max: image.Pt(inner, 1<<20)}
	rec := op.Record(gtx.Ops)
	d := layout.Flex{Axis: layout.Vertical}.Layout(cg, rows...)
	call := rec.Stop()

	size := image.Pt(inner+2*(padX+bw), d.Size.Y+2*(padY+bw))
	pos := image.Pt(max(0, (ws.X-size.X)/2), max(0, (ws.Y-size.Y)/2))
	defer op.Offset(pos).Push(gtx.Ops).Pop()
	r := image.Rectangle{Max: size}
	ui.FillRect(gtx, r, th.Bg4)
	ui.StrokeRect(gtx, r, bw, th.Border)
	func() {
		defer op.Offset(image.Pt(padX+bw, padY+bw)).Push(gtx.Ops).Pop()
		call.Add(gtx.Ops)
	}()
	a.hitHelp.Add(gtx, size, false, false)
}
