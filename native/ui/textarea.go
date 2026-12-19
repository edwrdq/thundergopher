package ui

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
)

// TextArea is `.input.compose-body`: a multi-line text field with the same
// look as Input (transparent background, 1px Border outline, BorderHover while
// focused, Text3 text, padding 4px 6px). It is built on widget.Editor: text
// wraps at the width, the content scrolls vertically when it is longer than
// the box, and Enter inserts a newline.
//
// Editing keys come from widget.Editor (Gio v0.10.3): arrows, Home/End,
// ctrl+Home/End, ctrl+arrows (by word), ctrl+Backspace/Delete (by word; the
// editor drops those two on Linux and Windows, see ctrlWordDelete), shift to select, ctrl+A/C/X/V. ctrl+Z undoes and ctrl+shift+Z or ctrl+Y
// redoes, a word or a pause at a time, from the TextArea's own history (see
// history.go). Tab is not
// taken by the editor: it moves focus to the next widget.
//
// Height: the box is gtx.Constraints.Min.Y high when that is set (the compose
// body asks for 14em), otherwise as high as its text, up to Max.Y.
//
// Keep a TextArea in a struct field; do not copy it after first use.
type TextArea struct {
	Placeholder string
	// ShowFocus draws the focused outline without keyboard focus (galleries,
	// screenshots).
	ShowFocus bool
	// ReadOnly lets the text be selected and copied but not edited. The caret
	// is hidden.
	ReadOnly bool

	ed      widget.Editor
	click   gesture.Click
	changed bool
	hist    history
}

// Text returns the current content.
func (t *TextArea) Text() string { return t.ed.Text() }

// SetText replaces the content and puts the caret at the start. The undo
// history starts over: ctrl+Z cannot take a prefill away.
func (t *TextArea) SetText(s string) {
	t.ed.SetText(s)
	t.hist.reset()
}

// Len is the content length in runes.
func (t *TextArea) Len() int { return t.ed.Len() }

// Insert inserts s at the caret, replacing the selection.
func (t *TextArea) Insert(s string) { t.ed.Insert(s) }

// Selection returns the caret and the other end of the selection, in runes.
func (t *TextArea) Selection() (start, end int) { return t.ed.Selection() }

// SetCaret sets the selection ends, in runes.
func (t *TextArea) SetCaret(start, end int) { t.ed.SetCaret(start, end) }

// SelectedText returns the selected text.
func (t *TextArea) SelectedText() string { return t.ed.SelectedText() }

// CaretPos returns the line and column of the caret (visual lines).
func (t *TextArea) CaretPos() (line, col int) { return t.ed.CaretPos() }

// Focus asks for keyboard focus.
func (t *TextArea) Focus(gtx layout.Context) { gtx.Execute(key.FocusCmd{Tag: &t.ed}) }

// Focused reports keyboard focus.
func (t *TextArea) Focused(gtx layout.Context) bool { return gtx.Focused(&t.ed) }

// Changed reports (once) whether the user changed the text since the last call.
func (t *TextArea) Changed() bool { c := t.changed; t.changed = false; return c }

// Layout draws the text area across gtx.Constraints.Max.X.
func (t *TextArea) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	t.ed.SingleLine = false
	t.ed.Submit = false
	t.ed.ReadOnly = t.ReadOnly
	t.ed.LineHeight = th.FontSize
	t.ed.LineHeightScale = th.LineHeight

	// Anything set from outside since the last frame is a step of its own.
	start, end := t.ed.Selection()
	t.hist.observe(t.ed.Text(), start, end, gtx.Now, true)
	if editKeys(gtx, &t.ed, &t.hist) {
		t.changed = true
	}
	for {
		ev, ok := t.ed.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			t.changed = true
			start, end := t.ed.Selection()
			t.hist.observe(t.ed.Text(), start, end, gtx.Now, false)
		}
	}
	t.hist.selStart, t.hist.selEnd = t.ed.Selection()
	for {
		e, ok := t.click.Update(gtx.Source)
		if !ok {
			break
		}
		if e.Kind == gesture.KindPress {
			t.Focus(gtx)
		}
	}

	line := gtx.Dp(1)
	px, py := gtx.Dp(6), gtx.Dp(4)
	W := gtx.Constraints.Max.X
	innerW := max(0, W-2*(px+line))
	pad := 2 * (py + line)
	g := gtx
	g.Constraints = layout.Constraints{
		Min: image.Pt(innerW, max(0, gtx.Constraints.Min.Y-pad)),
		Max: image.Pt(innerW, max(0, gtx.Constraints.Max.Y-pad)),
	}

	textM := colorMacro(gtx, th.Text3)
	selM := colorMacro(gtx, WithAlpha(th.Border, 0.4))

	rec := op.Record(gtx.Ops)
	sh := env.ShaperFor(t.hist.last)
	d := t.ed.Layout(g, sh, env.Font(BodyWeight), th.FontSize, textM, selM)
	call := rec.Stop()
	size := image.Pt(W, max(d.Size.Y+pad, gtx.Constraints.Min.Y))

	col := th.Border
	if gtx.Focused(&t.ed) || t.ShowFocus {
		col = th.BorderHover
	}
	StrokeRect(gtx, image.Rectangle{Max: size}, line, col)
	// Clicking anywhere in the box (padding included) focuses the field; the
	// area sits below the editor so the editor keeps its own pointer handling.
	st := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	t.click.Add(gtx.Ops)
	st.Pop()
	off := op.Offset(image.Pt(px+line, py+line)).Push(gtx.Ops)
	if t.ed.Len() == 0 && t.Placeholder != "" {
		pg := g
		pg.Constraints.Min = image.Point{}
		env.Text(pg, t.Placeholder, th.FontSize, BodyWeight, th.Text4)
	}
	call.Add(gtx.Ops)
	off.Pop()

	return layout.Dimensions{Size: size, Baseline: d.Baseline + py + line}
}
