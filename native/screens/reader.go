package screens

import (
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/ui"
)

// PlainViewMarker is the one-line notice shown above a body that was made
// from HTML (the H key shows the HTML itself).
const PlainViewMarker = "HTML mail, plain view"

// messageView is an opened message, prepared on the worker goroutine so the
// frame loop does no text processing.
type messageView struct {
	Subject, From, FromAddr string
	Date                    time.Time
	Body                    string
	FromHTML                bool
	// parts and blocks are the body split into plain and quoted runs and
	// into drawable chunks; built on the worker goroutine (see buildBody).
	parts  []bodyPart
	blocks []bodyChunk
	// html is the message's HTML as received (hostile), kept only for the
	// HTML view and the open-in-browser key, which sanitize it; it goes when
	// the message is closed. Backends without RawHTML (demo) give their HTML instead.
	html string

	// Where the message came from, for the actions that need it, and its
	// attachments (names are already sanitized).
	acct, folder string
	uid          uint32
	validity     uint32
	atts         []attView
}

func newMessageView(m *mail.Message) *messageView {
	body, fromHTML := core.PlainBody(m)
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	body = strings.ReplaceAll(body, "\t", "    ")
	source := m.RawHTML
	if source == "" {
		source = m.HTML
	}
	mv := &messageView{
		Subject: m.Subject, From: m.From, FromAddr: m.FromAddr, Date: m.Date,
		Body: body, FromHTML: fromHTML, html: source,
		validity: m.UIDValidity, atts: attViews(m),
	}
	mv.parts, mv.blocks = buildBody(body)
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

// readerState holds the scroll position and selection state of the body, the
// collapsed quotes and the link being confirmed.
type readerState struct {
	list layout.List
	sel  bodySelection

	// expanded holds the quoted parts the user opened (by part index).
	expanded map[int]bool
	// confirmURL is the address waiting for "open in browser" / "cancel"; ""
	// when none. Nothing is opened before the user confirms it.
	confirmURL         string
	openBtn, cancelBtn ui.Button
	// opener opens a confirmed address; nil means xdg-open. Tests set a fake.
	opener URLOpener

	links   map[[3]int]*gesture.Click // by chunk, link, region
	toggles map[int]*gesture.Click    // by part
	vis     []visItem

	// Geometry of the last frame, for hit testing the selection: the height
	// of each row laid out, the visible chunk rows and their width limits.
	heights []int
	rows    []bodyRow
	rowW    layout.Constraints
	// glyphs is scratch space for shaping one chunk at a time.
	glyphs shapedText

	// html is the HTML view, off until the H key.
	html htmlView

	// att is the chosen attachment; attClicks are its row click areas.
	att       int
	attClicks []gesture.Click
}

// visItem is one row of the body list: a quote toggle (chunk -1) or a chunk.
type visItem struct{ part, chunk int }

func (r *readerState) reset() {
	r.list = layout.List{Axis: layout.Vertical}
	r.sel.clear()
	r.rows, r.heights, r.glyphs = r.rows[:0], r.heights[:0], nil
	r.expanded = nil
	r.confirmURL = ""
	r.links, r.toggles = nil, nil
	r.att, r.attClicks = 0, nil
	r.html.drop()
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
	mk := m.Marker()
	if a.reader.html.shown() {
		mk = a.reader.html.marker()
	}
	if mk != "" {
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

	// Attachments: a labeled block under the header.
	if len(m.atts) > 0 {
		ag := gtx
		off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		y += a.layoutAttachments(ag, W) + gap
		off.Pop()
	}

	// Body: wrapping, scrollable, selectable text.
	bh := max(0, H-y)
	off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	switch v := &a.reader.html; {
	case v.loading && v.auto: // for a moment; the plain text would only flash
	case v.shown() && a.layoutHTML(gtx, W, bh):
	default:
		a.layoutBody(gtx, W, bh)
	}
	off.Pop()
	return layout.Dimensions{Size: image.Pt(W, H)}
}

// ---- links ----

// askLink shows the confirm bar (layoutLinkBar) for a clicked link. It opens
// nothing.
func (a *App) askLink(u string) {
	if a.pending == nil {
		a.reader.confirmURL = u
	}
}

// cancelLink closes the confirm bar and reports whether one was open (the
// key handler can use it for Escape).
func (a *App) cancelLink() bool {
	had := a.reader.confirmURL != ""
	a.reader.confirmURL = ""
	return had
}

// openPendingLink is "open in browser": it validates the confirmed address
// (http, https or mailto only) and hands it to the opener off the UI
// goroutine. The address is never logged; the status line says only whether it
// worked.
func (a *App) openPendingLink() {
	r := &a.reader
	u := r.confirmURL
	r.confirmURL = ""
	if u == "" {
		return
	}
	v, err := validateOpenURL(u)
	if err != nil {
		a.say("E: link not opened: only http, https and mailto addresses are allowed", true)
		return
	}
	var opener URLOpener = xdgOpener{}
	if r.opener != nil {
		opener = r.opener
	}
	a.say("opening link in your browser...", false)
	go func() {
		err := opener.Open(v)
		a.post(func() {
			if err != nil {
				a.say("E: could not open the link in a browser", true)
			} else {
				a.say("link sent to your browser", false)
			}
		})
	}()
}

// ---- body ----

func (a *App) layoutBody(gtx layout.Context, w, h int) {
	env := &a.Env
	th := env.Th
	r := &a.reader
	m := a.msg
	r.list.Axis = layout.Vertical
	if r.links == nil {
		r.links = map[[3]int]*gesture.Click{}
		r.toggles = map[int]*gesture.Click{}
	}
	// The rows: a toggle for each big quote, then its chunks unless collapsed.
	r.vis = r.vis[:0]
	for pi, p := range m.parts {
		if p.collapsible() {
			r.vis = append(r.vis, visItem{part: pi, chunk: -1})
			if !r.expanded[pi] {
				continue
			}
		}
		for ci := p.first; ci < p.end; ci++ {
			r.vis = append(r.vis, visItem{part: pi, chunk: ci})
		}
	}
	// Selection input before drawing, against the rows of the last frame.
	a.updateSelection(gtx, h)
	bg := gtx
	bg.Constraints = layout.Constraints{Min: image.Pt(w, h), Max: image.Pt(w, h)}
	var mats [nStyles]op.CallOp
	mats[stBase] = colorMat(gtx, th.Text3)
	// Quotes: Text4 for one level, half way to Text5 for deeper ones (plain
	// Text5 is too faint on both built-in themes). Links: Accent.
	mats[stQuote1] = colorMat(gtx, th.Text4)
	mats[stQuote2] = colorMat(gtx, ui.MixColors(th.Text4, th.Text5, 0.5))
	mats[stLink] = colorMat(gtx, th.Accent)

	// The selection area is the parent of everything in the body, so it sees
	// the pointer as well as the links and toggles inside it.
	area := clip.Rect(image.Rectangle{Max: image.Pt(w, h)}).Push(gtx.Ops)
	r.sel.add(gtx)
	r.heights = append(r.heights[:0], make([]int, len(r.vis))...)
	r.list.Layout(bg, len(r.vis), func(gtx layout.Context, i int) layout.Dimensions {
		it := r.vis[i]
		var d layout.Dimensions
		if it.chunk < 0 {
			d = a.layoutQuoteToggle(gtx, it.part)
		} else {
			r.rowW = gtx.Constraints
			d = a.layoutChunk(gtx, it.chunk, &mats)
		}
		r.heights[i] = d.Size.Y
		return d
	})
	area.Pop()
	r.rows = r.rows[:0]
	p := r.list.Position
	y := -p.Offset
	for i := p.First; i < min(p.First+p.Count, len(r.vis)); i++ {
		if ci := r.vis[i].chunk; ci >= 0 {
			r.rows = append(r.rows, bodyRow{chunk: ci, top: y, height: r.heights[i]})
		}
		y += r.heights[i]
	}
	// Scroll indicator, as in ui.List.
	if p.Length > h && p.Length > 0 && len(r.vis) > 0 {
		item := float32(p.Length) / float32(len(r.vis))
		start := (float32(p.First)*item + float32(p.Offset)) / float32(p.Length)
		size := float32(h) / float32(p.Length)
		hh := max(gtx.Dp(12), int(size*float32(h)))
		y := max(0, min(int(start*float32(h)), h-hh))
		bw := gtx.Dp(3)
		ui.FillRect(gtx, image.Rect(w-bw, y, w, y+hh), th.Border)
	}
}

// layoutChunk draws one chunk: the selection under it, the coloured text, and
// an underline and a click area for each link. A click only asks for
// confirmation.
func (a *App) layoutChunk(gtx layout.Context, ci int, mats *[nStyles]op.CallOp) layout.Dimensions {
	env := &a.Env
	th := env.Th
	r := &a.reader
	ch := &a.msg.blocks[ci]
	size := a.shapeChunk(gtx, ci)
	sh := env.ShaperFor(ch.text)
	if start, end, ok := r.sel.within(ci); ok && gtx.Focused(&r.sel) {
		selc := ui.WithAlpha(th.Border, 0.4)
		r.glyphs.spans(start, end, func(s textSpan) { ui.FillRect(gtx, s.bounds, selc) })
	}
	paintStyled(gtx, sh, r.glyphs, ch.styles, mats)
	line := max(1, gtx.Dp(1))
	for li, l := range ch.links {
		ri := 0
		r.glyphs.spans(l.start, l.end, func(s textSpan) {
			by := s.baseline + gtx.Dp(2)
			ui.FillRect(gtx, image.Rect(s.bounds.Min.X, by, s.bounds.Max.X, by+line), th.Accent)
			k := [3]int{ci, li, ri}
			ri++
			g := r.links[k]
			if g == nil {
				g = new(gesture.Click)
				r.links[k] = g
			}
			for {
				e, ok := g.Update(gtx.Source)
				if !ok {
					break
				}
				if e.Kind == gesture.KindClick {
					a.askLink(l.url)
					// The bar is measured before the body: draw again.
					gtx.Execute(op.InvalidateCmd{})
				}
			}
			area := clip.Rect(s.bounds).Push(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			g.Add(gtx.Ops)
			area.Pop()
		})
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(size)}
}

// shapeChunk shapes chunk ci at the width of gtx into the scratch glyphs and
// returns the size of the text.
func (a *App) shapeChunk(gtx layout.Context, ci int) image.Point {
	env := &a.Env
	th := env.Th
	txt := a.msg.blocks[ci].text
	return a.reader.glyphs.shape(gtx, env.ShaperFor(txt), env.Font(ui.BodyWeight), th.FontSize, th.FontSize, th.LineHeight, txt)
}

// layoutQuoteToggle is the one-line "+ 12 quoted lines" row of a collapsed
// quote ("-" while open). Plain ASCII: DM Mono has no triangle glyphs.
func (a *App) layoutQuoteToggle(gtx layout.Context, pi int) layout.Dimensions {
	env := &a.Env
	th := env.Th
	r := &a.reader
	g := r.toggles[pi]
	if g == nil {
		g = new(gesture.Click)
		r.toggles[pi] = g
	}
	for {
		e, ok := g.Update(gtx.Source)
		if !ok {
			break
		}
		if e.Kind == gesture.KindClick {
			if r.expanded == nil {
				r.expanded = map[int]bool{}
			}
			r.expanded[pi] = !r.expanded[pi]
		}
	}
	mark, n := "+", a.msg.parts[pi].lines
	if r.expanded[pi] {
		mark = "-"
	}
	label := mark + " " + itoa(n) + " quoted line"
	if n != 1 {
		label += "s"
	}
	w := gtx.Constraints.Max.X
	cg := gtx
	cg.Constraints.Min = image.Point{}
	rec := op.Record(gtx.Ops)
	d := env.Text(cg, label, th.FontSize, ui.BodyWeight, th.Text4)
	call := rec.Stop()
	size := image.Pt(w, d.Size.Y)
	if g.Hovered() {
		ui.FillRect(gtx, image.Rectangle{Max: size}, th.Hover)
	}
	call.Add(gtx.Ops)
	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	pointer.CursorPointer.Add(gtx.Ops)
	g.Add(gtx.Ops)
	area.Pop()
	return layout.Dimensions{Size: size}
}
