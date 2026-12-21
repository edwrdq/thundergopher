package screens

import (
	"fmt"
	"image"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/native/ui"
)

// busyText is what the status line says while a request is in flight.
func (a *App) busyText() string {
	switch {
	case a.acting:
		return "working..."
	case a.opening:
		return "opening..."
	case a.loading && a.query != "":
		return "searching..."
	case a.loading:
		return "loading..."
	}
	return ""
}

// statusLine is the bottom line: mode block, message, right segments.
func (a *App) statusLine(gtx layout.Context) ui.StatusLine {
	th := a.Env.Th
	s := ui.StatusLine{Mode: "NORMAL"}
	switch {
	case a.typing(gtx):
		s.Mode = "INSERT"
	case a.selecting:
		s.Mode = "SELECT"
	}
	switch {
	case a.status != "":
		s.Message, s.Error = a.status, a.statusErr
	case a.themeErr.Load() != nil:
		s.Message, s.Error = "theme error: "+firstLine(*a.themeErr.Load()), true
	case a.busyText() != "":
		s.Message = a.busyText()
	case a.selecting:
		s.Message = fmt.Sprintf("%d ticked · %s tick · %s all · %s done", len(a.marks),
			keysFor(ActTickRow), keysFor(ActTickAll), keysFor(ActSelectMode))
	}

	if a.sentNote != "" {
		s.Right = append(s.Right, ui.Segment{Text: a.sentNote})
	}
	if n := len(a.mails); n > 0 {
		label := a.folderTitle()
		if a.all {
			label = "all"
		}
		cur := a.cursorMail()
		if cur < 0 {
			cur = 0
		}
		s.Right = append(s.Right, ui.Segment{Text: fmt.Sprintf("%s %d/%d", label, cur+1, n)})
	}
	switch {
	case a.all:
		s.Right = append(s.Right, ui.Segment{Text: "all accounts", Muted: fmt.Sprintf("%d", len(a.accounts))})
	case a.active != "":
		seg := ui.Segment{Text: a.active, Swatch: true, Acct: max(0, a.activeIndex())}
		if len(a.accounts) > 1 {
			seg.Muted = fmt.Sprintf("%d/%d", a.activeIndex()+1, len(a.accounts))
		}
		s.Right = append(s.Right, seg)
	default:
		s.Right = append(s.Right, ui.Segment{Text: "no account"})
	}
	s.Right = append(s.Right, ui.Segment{Text: th.Name, Muted: ""})
	// "? keys" opens the help (App.tsx's last segment).
	s.Right = append(s.Right, ui.Segment{Text: "? keys", Click: &a.hitKeys})
	return s
}

// linkTooBig replaces the address when the window cannot show all of it.
const linkTooBig = "this window is too small to show the whole address: enlarge it to open the link"

// layoutLinkBar draws "open this link?" above the status line (1px Border,
// like the reader's notices): the two buttons, then the full address wrapped,
// never truncated. If it would not fit in gtx.Constraints.Max.Y there is no
// open button, so a link is only ever opened with all of it on screen. A click
// on "open in browser" is the only thing that ever starts the opener.
func (a *App) layoutLinkBar(gtx layout.Context) layout.Dimensions {
	env := &a.Env
	th := env.Th
	r := &a.reader
	W, maxH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	px, py, bl := gtx.Dp(8), gtx.Dp(3), gtx.Dp(1)
	tg := gtx
	tg.Constraints = layout.Constraints{Max: image.Pt(max(0, W-2*(px+bl)), 1<<20)}
	r.openBtn.Label, r.cancelBtn.Label = "open in browser", "cancel"

	// The address is measured first: it decides whether open is offered.
	rec := op.Record(gtx.Ops)
	ad := env.TextWrap(tg, r.confirmURL, th.Em(0.9), ui.BodyWeight, th.Text3)
	address := rec.Stop()
	head := func(open bool) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return env.TextWrap(gtx, "open this link in your browser?", th.Em(0.8), ui.BodyWeight, th.Text4)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !open {
						return layout.Dimensions{}
					}
					return layout.Inset{Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return r.openBtn.Layout(gtx, env)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return r.cancelBtn.Layout(gtx, env) }),
			)
		}
	}
	// Measure the header without input to know the total height.
	m := op.Record(gtx.Ops)
	hg := tg.Disabled()
	headH := head(true)(hg).Size.Y
	m.Stop()
	gapY := gtx.Dp(4)
	fits := headH+gapY+ad.Size.Y+2*(py+bl) <= maxH

	rec = op.Record(gtx.Ops)
	d := layout.Flex{Axis: layout.Vertical}.Layout(tg,
		layout.Rigid(head(fits)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gapY) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !fits {
				return env.TextWrap(gtx, linkTooBig, th.Em(0.9), ui.BodyWeight, th.Red)
			}
			address.Add(gtx.Ops)
			return ad
		}),
	)
	call := rec.Stop()
	size := image.Pt(W, d.Size.Y+2*(py+bl))
	ui.FillRect(gtx, image.Rectangle{Max: size}, th.Bg4)
	ui.StrokeRect(gtx, image.Rectangle{Max: size}, bl, th.Border)
	off := op.Offset(image.Pt(px+bl, py+bl)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()

	// Clicks are read after layout; a frame that hits one ends the bar.
	switch {
	case fits && r.openBtn.Clicked(gtx):
		a.openPendingLink()
		gtx.Execute(op.InvalidateCmd{})
	case r.cancelBtn.Clicked(gtx):
		a.cancelLink()
		gtx.Execute(op.InvalidateCmd{})
	}
	return layout.Dimensions{Size: size}
}
