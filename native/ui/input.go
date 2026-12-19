package ui

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
)

// PasswordMask is the rune shown instead of each character of a password.
const PasswordMask = '•'

// Input is .input: a single-line text field with a transparent background, a
// 1px Border outline (BorderHover while focused), Text3 text, Text4
// placeholder and padding 4px 6px. It is built on widget.Editor.
//
// Keep an Input in a struct field; do not copy it after first use.
type Input struct {
	Placeholder string
	// Password masks the text with PasswordMask.
	Password bool
	// ShowFocus draws the focused outline without keyboard focus (galleries,
	// screenshots).
	ShowFocus bool

	ed        widget.Editor
	click     gesture.Click
	changed   bool
	submitted bool
	hist      history // unused for passwords
}

// Text returns the current content.
func (in *Input) Text() string { return in.ed.Text() }

// SetText replaces the content and starts the undo history over. A password
// field also gets a fresh editor, which drops the editor's own copy of what
// was typed.
func (in *Input) SetText(s string) {
	if in.Password {
		in.ed = widget.Editor{}
	}
	in.ed.SetText(s)
	in.hist.reset()
}

// Focus asks for keyboard focus.
func (in *Input) Focus(gtx layout.Context) { gtx.Execute(key.FocusCmd{Tag: &in.ed}) }

// Focused reports keyboard focus.
func (in *Input) Focused(gtx layout.Context) bool { return gtx.Focused(&in.ed) }

// Changed reports (once) whether the text changed since the last call.
func (in *Input) Changed() bool { c := in.changed; in.changed = false; return c }

// Submitted reports (once) whether Enter was pressed since the last call.
func (in *Input) Submitted() bool { c := in.submitted; in.submitted = false; return c }

// Layout draws the input across gtx.Constraints.Max.X, one line high.
func (in *Input) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	in.ed.SingleLine = true
	in.ed.Submit = true
	in.ed.Mask = 0
	if in.Password {
		in.ed.Mask = PasswordMask
	}
	in.ed.LineHeight = th.FontSize
	in.ed.LineHeightScale = th.LineHeight

	// Passwords get no history: nothing of them is kept here.
	var hist *history
	if in.Password {
		in.hist.reset()
	} else {
		hist = &in.hist
		// Anything set from outside since the last frame is a step of its own.
		start, end := in.ed.Selection()
		hist.observe(in.ed.Text(), start, end, gtx.Now, true)
	}
	if editKeys(gtx, &in.ed, hist) {
		in.changed = true
	}
	for {
		ev, ok := in.ed.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			in.changed = true
			if hist != nil {
				start, end := in.ed.Selection()
				hist.observe(in.ed.Text(), start, end, gtx.Now, false)
			}
		case widget.SubmitEvent:
			in.submitted = true
		}
	}
	if hist != nil {
		hist.selStart, hist.selEnd = in.ed.Selection()
	}
	for {
		e, ok := in.click.Update(gtx.Source)
		if !ok {
			break
		}
		if e.Kind == gesture.KindPress {
			in.Focus(gtx)
		}
	}

	line := gtx.Dp(1)
	px, py := gtx.Dp(6), gtx.Dp(4)
	W := gtx.Constraints.Max.X
	innerW := max(0, W-2*(px+line))
	g := gtx
	g.Constraints = layout.Constraints{Min: image.Pt(innerW, 0), Max: image.Pt(innerW, gtx.Constraints.Max.Y)}

	textM := colorMacro(gtx, th.Text3)
	selM := colorMacro(gtx, WithAlpha(th.Border, 0.4)) // selection tint derived from the theme

	rec := op.Record(gtx.Ops)
	shown := in.ed.Text()
	if in.Password && shown != "" {
		shown = string(PasswordMask) // only the mask is drawn
	}
	sh := env.ShaperFor(shown)
	d := in.ed.Layout(g, sh, env.Font(BodyWeight), th.FontSize, textM, selM)
	call := rec.Stop()
	size := image.Pt(W, d.Size.Y+2*(py+line))

	focused := gtx.Focused(&in.ed)
	col := th.Border
	if focused || in.ShowFocus {
		col = th.BorderHover
	}
	StrokeRect(gtx, image.Rectangle{Max: size}, line, col)
	// Clicking anywhere in the box (padding included) focuses the field.
	// The area is registered below the editor so the editor keeps its own
	// pointer handling.
	st := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	in.click.Add(gtx.Ops)
	st.Pop()
	off := op.Offset(image.Pt(px+line, py+line)).Push(gtx.Ops)
	if in.ed.Len() == 0 && in.Placeholder != "" {
		pg := g
		pg.Constraints.Min = image.Point{}
		env.Text(pg, in.Placeholder, th.FontSize, BodyWeight, th.Text4)
	}
	call.Add(gtx.Ops)
	off.Pop()

	return layout.Dimensions{Size: size, Baseline: d.Baseline + py + line}
}

// colorMacro records a solid colour as a paint material.
func colorMacro(gtx layout.Context, c nrgba) op.CallOp {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	return m.Stop()
}
