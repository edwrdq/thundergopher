package ui

import (
	"image"
	"sort"

	"gioui.org/layout"
	"gioui.org/op"
)

// Segment is one piece of the right side of the status line (.seg).
type Segment struct {
	Text string
	// Muted is appended after Text in Text4 (like the "1/3" account counter).
	Muted string
	// Swatch shows the colour of account Acct before the text.
	Swatch bool
	Acct   int
	// Click makes the segment a button (the "? keys" hint): hovering lifts
	// its text to Text3 and shows a hand; read Click.Clicked after the frame.
	Click *Hit
}

// StatusLine is .status: a mode block and a message on the left, segments
// separated by "│" on the right. FsSM text. Overflowing parts ellipsize.
type StatusLine struct {
	// Mode is the block with the Active background ("NORMAL", "theme"...).
	// Empty hides it.
	Mode string
	// Message follows the mode block. With Error it is drawn in Red.
	Message string
	Error   bool
	Right   []Segment
}

// Layout draws the line across gtx.Constraints.Max.X, one text line high.
func (s StatusLine) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	size := th.FsSM
	W := gtx.Constraints.Max.X
	lh := env.Measure(gtx, "0", size, BodyWeight).Y
	ch := env.Ch(gtx, size, BodyWeight)
	huge := layout.Constraints{Max: image.Pt(1<<20, lh)}

	msgCol := th.Text3
	if s.Error {
		msgCol = th.Red
	}
	// Mode block: padding 0 6px (CSS px, so Dp).
	modePad := gtx.Dp(6)
	modeW := 0
	if s.Mode != "" {
		modeW = env.Measure(gtx, s.Mode, size, th.LabelFontWeight).X + 2*modePad
	}
	msgW := 0
	if s.Message != "" {
		msgW = env.Measure(gtx, s.Message, size, BodyWeight).X
	}
	leftGap := 0
	if modeW > 0 && msgW > 0 {
		leftGap = ch // .status-left { gap: 1ch }
	}
	leftNat := modeW + leftGap + msgW

	// Right side natural widths.
	nat := make([]int, len(s.Right))
	for i, seg := range s.Right {
		g := gtx
		g.Constraints = huge
		rec := op.Record(gtx.Ops)
		nat[i] = s.segment(g, env, seg).Size.X
		rec.Stop()
	}
	sepW := 3 * ch // 1ch margin, the glyph, 1ch margin
	sepTotal := 0
	if len(nat) > 1 {
		sepTotal = (len(nat) - 1) * sepW
	}
	rightNat := sepTotal
	for _, n := range nat {
		rightNat += n
	}
	if len(nat) == 0 {
		rightNat = 0
	}

	gap := 2 * ch
	leftW, rightW := leftNat, rightNat
	if leftNat+rightNat+gap > W {
		leftW = min(leftNat, max(W-rightNat-gap, W*4/10))
		rightW = min(rightNat, max(0, W-leftW-gap))
	}

	// Left.
	x := 0
	if modeW > 0 {
		w := min(modeW, leftW)
		FillRect(gtx, image.Rect(0, 0, w, lh), th.Active)
		off := op.Offset(image.Pt(modePad, 0)).Push(gtx.Ops)
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(max(0, w-2*modePad), lh)}
		env.Text(g, s.Mode, size, th.LabelFontWeight, th.Text3)
		off.Pop()
		x = w + leftGap
	}
	if msgW > 0 && leftW-x > 0 {
		off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(leftW-x, lh)}
		env.Text(g, s.Message, size, BodyWeight, msgCol)
		off.Pop()
	}

	// Right, right-aligned.
	if len(nat) > 0 && rightW > 0 {
		avail := rightW - sepTotal
		widths := FitWidths(nat, max(0, avail))
		x := W - rightW
		if rightW < rightNat {
			x = W - rightW
		}
		for i, seg := range s.Right {
			if i > 0 {
				off := op.Offset(image.Pt(x+ch, 0)).Push(gtx.Ops)
				g := gtx
				g.Constraints = layout.Constraints{Max: image.Pt(ch, lh)}
				env.Text(g, "│", size, BodyWeight, th.Border)
				off.Pop()
				x += sepW
			}
			off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
			g := gtx
			g.Constraints = layout.Constraints{Max: image.Pt(widths[i], lh)}
			d := s.segment(g, env, seg)
			if seg.Click != nil {
				seg.Click.Add(g, d.Size, false, true)
			}
			off.Pop()
			x += widths[i]
		}
	}
	return layout.Dimensions{Size: image.Pt(W, lh)}
}

// segment lays out one segment within gtx.Constraints.Max.X.
func (s StatusLine) segment(gtx layout.Context, env *Env, seg Segment) layout.Dimensions {
	th := env.Th
	size := th.FsSM
	ch := env.Ch(gtx, size, BodyWeight)
	gtx.Constraints.Min = image.Point{}
	children := []layout.FlexChild{}
	if seg.Swatch {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return Swatch(gtx, env, seg.Acct, size) }),
			layout.Rigid(layout.Spacer{Width: pxDp(gtx, ch)}.Layout),
		)
	}
	col := th.Text3
	if seg.Click != nil && !seg.Click.Hovered() {
		col = th.Text4
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return env.Text(gtx, seg.Text, size, BodyWeight, col)
	}))
	if seg.Muted != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.Text(gtx, " "+seg.Muted, size, BodyWeight, th.Text4)
		}))
	}
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx, children...)
}

// FitWidths shrinks natural widths so they sum to at most avail, cutting the
// widest ones first (every segment keeps a fair share instead of the last one
// being squeezed to nothing). Widths that already fit are returned unchanged.
func FitWidths(natural []int, avail int) []int {
	out := append([]int(nil), natural...)
	sum := 0
	for _, n := range natural {
		sum += n
	}
	if sum <= avail || len(natural) == 0 {
		return out
	}
	idx := make([]int, len(natural))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return natural[idx[a]] < natural[idx[b]] })
	remaining, left := avail, len(idx)
	for p, i := range idx {
		if natural[i]*left <= remaining {
			remaining -= natural[i]
			left--
			continue
		}
		cap := remaining / left
		for _, j := range idx[p:] {
			out[j] = cap
		}
		break
	}
	return out
}
