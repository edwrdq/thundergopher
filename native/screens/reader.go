package screens

import (
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/ui"
)

// PlainViewMarker is the one-line notice shown above a body that was made
// from HTML (the reader never renders HTML).
const PlainViewMarker = "HTML mail, plain view"

// blockLines is how many lines of the body go into one selectable block. The
// reader list only lays out the visible blocks.
const blockLines = 24

// messageView is an opened message, prepared on the worker goroutine so the
// frame loop does no text processing.
type messageView struct {
	Subject, From, FromAddr string
	Date                    time.Time
	Body                    string
	FromHTML                bool
	blocks                  []string
}

func newMessageView(m *mail.Message) *messageView {
	body, fromHTML := core.PlainBody(m)
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	body = strings.ReplaceAll(body, "\t", "    ")
	mv := &messageView{
		Subject: m.Subject, From: m.From, FromAddr: m.FromAddr, Date: m.Date,
		Body: body, FromHTML: fromHTML,
	}
	lines := strings.Split(body, "\n")
	for i := 0; i < len(lines); i += blockLines {
		mv.blocks = append(mv.blocks, strings.Join(lines[i:min(i+blockLines, len(lines))], "\n"))
	}
	return mv
}

// Marker is the plain-view notice for this message, or "" for a real
// plain-text message.
func (m *messageView) Marker() string {
	if m.FromHTML {
		return PlainViewMarker
	}
	return ""
}

// Title is the subject, or "(no subject)".
func (m *messageView) Title() string {
	if strings.TrimSpace(m.Subject) == "" {
		return "(no subject)"
	}
	return m.Subject
}

// readerState holds the scroll position and selection state of the body.
type readerState struct {
	list layout.List
	sel  []*widget.Selectable
}

func (r *readerState) reset() {
	r.list = layout.List{Axis: layout.Vertical}
	r.sel = nil
}

func colorMat(gtx layout.Context, c color.NRGBA) op.CallOp {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	return m.Stop()
}

func (a *App) layoutReader(gtx layout.Context) {
	env := &a.Env
	th := env.Th
	a.pReader.Label = "message"
	if a.msg != nil {
		a.pReader.Label = "message — " + a.msg.Title()
	}
	a.pReader.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		switch {
		case a.msgErr != "":
			errText := strings.Replace(mailErrorText(a.msgErr), "load mail", "open email", 1)
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return wrapText(gtx, env, errText, th.Red) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return wrapSmall(gtx, env, a.msgErr, th.Text4) }),
			)
		case a.msg != nil:
			return a.layoutMessage(gtx)
		case a.opening:
			return wrapText(gtx, env, "opening...", th.Text4)
		}
		return a.layoutIdle(gtx)
	})
}

func (a *App) layoutMessage(gtx layout.Context) layout.Dimensions {
	env := &a.Env
	th := env.Th
	m := a.msg
	gap := gtx.Dp(12)
	W, H := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	var y int

	// Header: subject (1.05em, weight 500), sender, date; a 1px Active rule
	// under it after 12px of padding.
	hg := gtx
	hg.Constraints = layout.Constraints{Max: image.Pt(W, 1<<20)}
	rec := op.Record(gtx.Ops)
	hd := layout.Flex{Axis: layout.Vertical}.Layout(hg,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.TextWrap(gtx, m.Title(), th.Em(1.05), font.Medium, th.Text3)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Dp(8)) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			name := m.From
			if name == "" {
				name = m.FromAddr
			}
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return env.Body(gtx, name, th.Text3)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if m.From == "" {
						return layout.Dimensions{}
					}
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, W*6/10)
					return env.Text(gtx, " <"+m.FromAddr+">", th.Em(0.8), ui.BodyWeight, th.Text4)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Dp(2)) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.Text(gtx, FullDate(m.Date), th.Em(0.8), ui.BodyWeight, th.Text4)
		}),
	)
	call := rec.Stop()
	call.Add(gtx.Ops)
	pad := gap
	line := max(1, gtx.Dp(1))
	ui.FillRect(gtx, image.Rect(0, hd.Size.Y+pad, W, hd.Size.Y+pad+line), th.Active)
	y = hd.Size.Y + pad + line + gap

	// The plain-view marker (.remote-banner look: 1px Border, Text4, 0.8em),
	// pulled 6px up like the CSS margin-top: -6px.
	if mk := m.Marker(); mk != "" {
		y -= gtx.Dp(6)
		off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		bg := gtx
		bg.Constraints = layout.Constraints{Max: image.Pt(W, 1<<20)}
		px, py, bl := gtx.Dp(8), gtx.Dp(3), gtx.Dp(1)
		tg := bg
		tg.Constraints.Max.X = max(0, W-2*(px+bl))
		rec := op.Record(gtx.Ops)
		td := env.Text(tg, mk, th.Em(0.8), ui.BodyWeight, th.Text4)
		tcall := rec.Stop()
		size := image.Pt(W, td.Size.Y+2*(py+bl))
		ui.StrokeRect(gtx, image.Rectangle{Max: size}, bl, th.Border)
		o2 := op.Offset(image.Pt(px+bl, py+bl)).Push(gtx.Ops)
		tcall.Add(gtx.Ops)
		o2.Pop()
		off.Pop()
		y += size.Y + gap
	}

	// Body: wrapping, scrollable, selectable text.
	bh := max(0, H-y)
	off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	a.layoutBody(gtx, W, bh)
	off.Pop()
	return layout.Dimensions{Size: image.Pt(W, H)}
}

func (a *App) layoutBody(gtx layout.Context, w, h int) {
	env := &a.Env
	th := env.Th
	r := &a.reader
	r.list.Axis = layout.Vertical
	for len(r.sel) < len(a.msg.blocks) {
		r.sel = append(r.sel, new(widget.Selectable))
	}
	bg := gtx
	bg.Constraints = layout.Constraints{Min: image.Pt(w, h), Max: image.Pt(w, h)}
	text := colorMat(gtx, th.Text3)
	selc := colorMat(gtx, ui.WithAlpha(th.Border, 0.4))
	d := r.list.Layout(bg, len(a.msg.blocks), func(gtx layout.Context, i int) layout.Dimensions {
		s := r.sel[i]
		s.SetText(a.msg.blocks[i])
		s.LineHeight = th.FontSize
		s.LineHeightScale = th.LineHeight
		return s.Layout(gtx, env.Shaper, env.Font(ui.BodyWeight), th.FontSize, text, selc)
	})
	_ = d
	// Scroll indicator, as in ui.List.
	p := r.list.Position
	if p.Length > h && p.Length > 0 && len(a.msg.blocks) > 0 {
		item := float32(p.Length) / float32(len(a.msg.blocks))
		start := (float32(p.First)*item + float32(p.Offset)) / float32(p.Length)
		size := float32(h) / float32(p.Length)
		hh := max(gtx.Dp(12), int(size*float32(h)))
		y := max(0, min(int(start*float32(h)), h-hh))
		bw := gtx.Dp(3)
		ui.FillRect(gtx, image.Rect(w-bw, y, w, y+hh), th.Border)
	}
}

// keyHints are the keys that work in this build, and nothing else.
var keyHints = []ui.KeyHint{
	{Keys: []string{"j", "k"}, Desc: "next / previous"},
	{Keys: []string{"enter"}, Desc: "open"},
	{Keys: []string{"/"}, Desc: "search"},
	{Keys: []string{"c"}, Desc: "compose"},
	{Keys: []string{"r"}, Desc: "reply"},
	{Keys: []string{"esc"}, Desc: "back"},
}

// layoutIdle is the reader's view when nothing is open (Idle.tsx).
func (a *App) layoutIdle(gtx layout.Context) layout.Dimensions {
	env := &a.Env
	th := env.Th
	gap := gtx.Dp(th.Gap)
	W := gtx.Constraints.Max.X

	scope := "inbox"
	switch {
	case a.all:
		scope = "all accounts"
	case a.query != "":
		scope = "results: " + a.query
	}
	var kids []layout.FlexChild
	add := func(w layout.Widget) { kids = append(kids, layout.Rigid(w)) }
	gapw := func() { add(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gap) }) }

	switch {
	case a.all:
		add(func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, "all accounts", th.Text2) })
	case a.activeIndex() >= 0:
		i := a.activeIndex()
		acct := a.accounts[i]
		name := acct.Name
		if name == "" {
			name = acct.Email
		}
		add(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return ui.Swatch(gtx, env, i, th.FontSize) }),
				layout.Rigid(layout.Spacer{Width: dp(gtx, env.Ch(gtx, th.FontSize, ui.BodyWeight))}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, name, th.Text2) }),
			)
		})
		if acct.Name != "" {
			add(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Dp(2)) })
			add(func(gtx layout.Context) layout.Dimensions {
				return env.Text(gtx, acct.Email, th.Em(0.8), ui.BodyWeight, th.Text4)
			})
		}
	}
	if a.all || a.activeIndex() >= 0 {
		gapw()
		add(func(gtx layout.Context) layout.Dimensions {
			s := "loading..."
			if !(a.loading && len(a.mails) == 0) {
				n := len(a.mails)
				plural := "s"
				if n == 1 {
					plural = ""
				}
				s = scope + " — " + itoa(n) + " message" + plural + " · " + itoa(a.unread) + " unread"
			}
			return wrapText(gtx, env, s, th.Text4)
		})
	} else if a.accountsLoaded {
		add(func(gtx layout.Context) layout.Dimensions {
			return wrapText(gtx, env, "no accounts yet · open settings", th.Text4)
		})
	}

	gapw()
	// Key list: border-top 1px Active, padding-top gap, grid of >=14em cells.
	add(func(gtx layout.Context) layout.Dimensions {
		line := max(1, gtx.Dp(1))
		ui.FillRect(gtx, image.Rect(0, 0, W, line), th.Active)
		colW := gtx.Sp(th.Em(14))
		n := max(1, (W+gap)/(colW+gap))
		cell := (W - (n-1)*gap) / n
		var rows []layout.FlexChild
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, line+gap) }))
		for i := 0; i < len(keyHints); i += n {
			i := i
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var cells []layout.FlexChild
				for j := i; j < min(i+n, len(keyHints)); j++ {
					j := j
					if j > i {
						cells = append(cells, layout.Rigid(layout.Spacer{Width: dp(gtx, gap)}.Layout))
					}
					cells = append(cells, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints = layout.Constraints{Min: image.Pt(cell, 0), Max: image.Pt(cell, 1<<20)}
						return keyHints[j].Layout(gtx, env)
					}))
				}
				return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx, cells...)
				})
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}
