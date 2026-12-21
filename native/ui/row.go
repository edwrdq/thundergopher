package ui

import (
	"image"
	"unicode"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// Structural constants copied from app.css (these are CSS px, i.e. dp).
const (
	rowBarW      unit.Dp = 2 // .row border-left / .row.selected inset shadow
	rowPadX      unit.Dp = 8 // .row padding: var(--row-pad) 8px
	rowTopGap    unit.Dp = 12
	rowLineGap   unit.Dp = 1  // .row gap: 1px
	rowUnreadW   unit.Dp = 3  // .row.unread::before width
	rowUnreadPct         = 40 // ... height: 40%
	rowUnreadOff unit.Dp = 2  // .panel-body padding minus the bar offset (-10px of 12px)
)

// Row is .row: a mail row of two lines. The widget is stateless: the owner
// (List item func) says which states apply.
//
//	top:    from (left, ellipsized) .......... date (FsSM, Text4)
//	bottom: subject (FsSM, 65% Text3 + 35% Text4)
//
// Unread draws the sender in Text2 at LabelFontWeight and a short Accent bar
// outside the row's left edge, in the panel padding (see List.Gutter).
// Selected is the open message (Active background and an Accent bar inside the
// left edge); Cursor is the keyboard position (BorderHover left border);
// Hovered gives the Hover background, never the selected colour.
type Row struct {
	From, Subject, Date string

	Unread, Selected, Cursor, Hovered bool

	// Swatch shows the colour of account Acct before the sender (used by the
	// all-accounts inbox).
	Swatch bool
	Acct   int

	// Flagged draws a "*" in Accent before the sender (starred message).
	Flagged bool
	// Select shows a "[ ]" / "[x]" box before the sender (multi-select
	// mode); Marked fills it.
	Select, Marked bool
}

// Layout draws the row across gtx.Constraints.Max.X.
func (r Row) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	W := gtx.Constraints.Max.X
	bar := gtx.Dp(rowBarW)
	px := gtx.Dp(rowPadX)
	py := gtx.Dp(th.RowPad)
	gap := gtx.Dp(rowLineGap)
	line := gtx.Dp(1) // border-bottom: 1px solid var(--active)
	inner := max(0, W-bar-2*px)

	fromCol, fromW := th.Text3, BodyWeight
	if r.Unread {
		fromCol, fromW = th.Text2, th.LabelFontWeight
	}

	// Date first: it never shrinks.
	dg := gtx
	dg.Constraints = layout.Constraints{Max: image.Pt(inner, 1<<20)}
	rec := op.Record(gtx.Ops)
	dd := env.Text(dg, r.Date, th.FsSM, BodyWeight, th.Text4)
	dateCall := rec.Stop()

	fg := gtx
	fg.Constraints = layout.Constraints{Max: image.Pt(max(0, inner-dd.Size.X-gtx.Dp(rowTopGap)), 1<<20)}
	rec = op.Record(gtx.Ops)
	fd := layout.Flex{Alignment: layout.Baseline}.Layout(fg,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !r.Select {
				return layout.Dimensions{}
			}
			if r.Marked {
				return env.Body(gtx, "[x] ", th.Accent)
			}
			return env.Body(gtx, "[ ] ", th.Text4)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !r.Flagged {
				return layout.Dimensions{}
			}
			return env.Body(gtx, "* ", th.Accent)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !r.Swatch {
				return layout.Dimensions{}
			}
			d := Swatch(gtx, env, r.Acct, th.FontSize)
			d.Size.X += env.Ch(gtx, th.FontSize, BodyWeight) // the space after it
			return d
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return env.Text(gtx, r.From, th.FontSize, fromW, fromCol)
		}),
	)
	fromCall := rec.Stop()

	sg := gtx
	sg.Constraints = layout.Constraints{Max: image.Pt(inner, 1<<20)}
	rec = op.Record(gtx.Ops)
	sd := env.Text(sg, r.Subject, th.FsSM, BodyWeight, SubjectColor(th))
	subjCall := rec.Stop()

	topH := max(fd.Size.Y, dd.Size.Y)
	H := py + topH + gap + sd.Size.Y + py + line // incl. the bottom border
	pb := H - line                               // padding box height

	// Backgrounds.
	switch {
	case r.Selected:
		FillRect(gtx, image.Rect(0, 0, W, pb), th.Active)
	case r.Hovered:
		FillRect(gtx, image.Rect(0, 0, W, pb), th.Hover)
	}
	FillRect(gtx, image.Rect(0, pb, W, H), th.Active) // border-bottom
	if r.Selected {
		FillRect(gtx, image.Rect(bar, 0, 2*bar, pb), th.Accent) // inset 2px shadow
	}
	if r.Cursor {
		FillRect(gtx, image.Rect(0, 0, bar, pb), th.BorderHover)
	}
	if r.Unread {
		bh := pb * rowUnreadPct / 100
		x := bar - (gtx.Dp(th.PanelPad) - gtx.Dp(rowUnreadOff))
		y := (pb - bh) / 2
		FillRect(gtx, image.Rect(x, y, x+gtx.Dp(rowUnreadW), y+bh), th.Accent)
	}

	// Text.
	x0 := bar + px
	off := op.Offset(image.Pt(x0, py)).Push(gtx.Ops)
	fromCall.Add(gtx.Ops)
	off.Pop()
	off = op.Offset(image.Pt(x0+inner-dd.Size.X, py)).Push(gtx.Ops)
	dateCall.Add(gtx.Ops)
	off.Pop()
	off = op.Offset(image.Pt(x0, py+topH+gap)).Push(gtx.Ops)
	subjCall.Add(gtx.Ops)
	off.Pop()

	return layout.Dimensions{Size: image.Pt(W, H)}
}

// DateDivider is .divider: a small label (FsXS, Text4) followed by a 1px
// Active line that fills the rest of the row.
//
// Small caps: CSS font-variant: small-caps. DM Mono has no smcp feature, so
// the browser synthesised them (lowercase letters become capitals at 0.7 of
// the size, capitals keep full size). This does the same: runs of lowercase
// are drawn upper-cased at 0.7 FsXS. The CSS letter-spacing of 0.05em is not
// reproduced.
type DateDivider struct {
	Text string
	// First drops the top padding (.divider:first-child).
	First bool
}

const smallCapsScale = 0.7

// Layout draws the divider across gtx.Constraints.Max.X.
func (d DateDivider) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	W := gtx.Constraints.Max.X
	px := gtx.Dp(rowPadX)
	top := gtx.Dp(8)
	if d.First {
		top = 0
	}
	bottom := gtx.Dp(2)
	ch := env.Ch(gtx, th.FsXS, BodyWeight)
	lh := env.Measure(gtx, "0", th.FsXS, BodyWeight).Y

	// Text runs.
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(max(0, W-2*px), lh)}
	rec := op.Record(gtx.Ops)
	td := SmallCaps(g, env, d.Text, th.FsXS, BodyWeight, th.Text4)
	call := rec.Stop()

	H := top + lh + bottom
	off := op.Offset(image.Pt(px, top)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	lineX := px + td.Size.X + ch
	if lineX < W-px {
		y := top + lh/2
		FillRect(gtx, image.Rect(lineX, y, W-px, y+max(1, gtx.Dp(1))), th.Active)
	}
	return layout.Dimensions{Size: image.Pt(W, H)}
}

// SmallCaps draws s in the small-caps approximation described on DateDivider.
func SmallCaps(gtx layout.Context, env *Env, s string, size unit.Sp, w fontWeight, c nrgba) layout.Dimensions {
	type run struct {
		s     string
		small bool
	}
	var runs []run
	for _, r := range s {
		small := unicode.IsLower(r)
		if len(runs) == 0 || runs[len(runs)-1].small != small {
			runs = append(runs, run{small: small})
		}
		if small {
			r = unicode.ToUpper(r)
		}
		runs[len(runs)-1].s += string(r)
	}
	kids := make([]layout.FlexChild, 0, len(runs))
	for _, r := range runs {
		r := r
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := size
			if r.small {
				sz = unit.Sp(float32(size) * smallCapsScale)
			}
			return env.Text(gtx, r.s, sz, w, c)
		}))
	}
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx, kids...)
}
