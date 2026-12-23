package screens

import (
	"errors"
	"image"
	"math"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"

	"github.com/edwrdq/thundergopher/native/htmlmail"
	"github.com/edwrdq/thundergopher/native/ui"
)

// HTMLViewMarker is the notice shown above a message drawn as HTML.
const HTMLViewMarker = "HTML view, nothing is loaded from the network (H: plain text)"

// HTMLViewRemoteMarker is the notice when pictures are fetched.
const HTMLViewRemoteMarker = "HTML view, pictures are loaded from the internet (H: plain text)"

var errNoPicture = errors.New("no such picture")

// htmlView is the reader's HTML view of the open message. Plain text is the
// default; the H key switches, and a setting opens every message in it. It
// draws what cleanPage leaves of the message, the same HTML the browser page
// gets, and fetches nothing unless pictures are switched on
// (remote_pictures.go).
type htmlView struct {
	// on is what the user asked for; page follows from the worker.
	on, loading bool
	// auto is set when the setting asked for it and not the H key.
	auto   bool
	stale  bool            // a picture came: lay out again
	remote *remotePictures // nil: nothing is fetched
	page   *htmlmail.Page
	images *htmlmail.Images

	doc   *htmlmail.Doc
	sh    *text.Shaper // doc was measured with it
	width int
	scale float32

	top, height int // scroll position and height of the pane, in pixels
	click       gesture.Click
	scroll      gesture.Scroll
	pointer     image.Point
	overLink    bool
	focus       bool // take the keyboard with the next frame
}

// shown reports whether the HTML view is what the reader draws.
func (v *htmlView) shown() bool { return v.on && v.page != nil }

// drop goes back to plain text and frees the page.
func (v *htmlView) drop() {
	if v.images != nil {
		v.images.Close()
	}
	if v.remote != nil {
		v.remote.cancel()
	}
	*v = htmlView{}
}

// toggleHTML is the H key.
func (a *App) toggleHTML() {
	v := &a.reader.html
	switch {
	case a.view != viewMail || a.msg == nil:
		a.say("E: no message open", true)
		return
	case a.msg.html == "":
		a.say("this message has no HTML part", false)
		return
	case v.on:
		v.drop()
		a.trimLater()
		a.say("plain text", false)
		return
	}
	a.showHTML(false)
}

// marker is the notice above the page.
func (v *htmlView) marker() string {
	if v.remote != nil && len(v.remote.asked) > 0 {
		return HTMLViewRemoteMarker
	}
	return HTMLViewMarker
}

// showHTML opens the HTML view of the open message, which must have HTML.
func (a *App) showHTML(auto bool) {
	v := &a.reader.html
	v.on, v.loading, v.auto = true, true, auto
	m := a.msg
	fetch := a.mayFetch(m)
	go func() {
		in := m.html
		var remote map[string]string
		if fetch {
			in, remote = markRemote(in)
		}
		page, err := htmlmail.NewPageRemote(cleanPage(in), remote)
		a.post(func() {
			if a.msg != m || !v.loading {
				return
			}
			v.loading = false
			if err != nil {
				a.htmlFailed(err)
				return
			}
			// Opened by itself it leaves the keyboard where it was.
			v.page, v.focus = page, !v.auto
			if len(remote) > 0 && a.settings.RemotePictures {
				v.remote = newRemotePictures(a.pictures(maxRemoteBytes))
			}
			v.images = htmlmail.NewImages(page, a.wake)
			a.trimLater()
		})
	}()
}

// WaitPictures waits for the pictures of the HTML view that are being fetched
// or decoded and reports whether to draw again. For renders without a window.
func (a *App) WaitPictures() bool {
	v := &a.reader.html
	if v.remote != nil {
		v.remote.wait.Wait()
		a.drain()
	}
	return v.images != nil && v.images.Wait() || v.stale
}

// htmlFailed shows the plain text of a message whose HTML cannot be laid out.
func (a *App) htmlFailed(err error) {
	a.reader.html.drop()
	why := "it is too long"
	if errors.Is(err, htmlmail.ErrNested) {
		why = "it is nested too deeply"
	}
	a.say("showing plain text: the HTML of this message cannot be drawn, "+why, true)
}

// layoutHTML draws the page in a pane of w by h pixels. It reports false when
// the page turned out not to be drawable.
func (a *App) layoutHTML(gtx layout.Context, w, h int) bool {
	v := &a.reader.html
	env := &a.Env
	// The first call asks for the fonts the page needs, later ones pick them up.
	ask := ""
	if v.doc == nil {
		ask = v.page.Source()
	}
	sh := env.ShaperFor(ask)
	scale := gtx.Metric.PxPerDp
	if v.doc == nil || v.stale || v.width != w || v.scale != scale || v.sh != sh && !v.doc.ASCII() {
		doc, err := v.page.Layout(sh, env.Th.Typeface, float32(w)/scale)
		if err != nil {
			a.htmlFailed(err)
			return false
		}
		if v.doc != nil && v.doc.Height > 0 { // stay at about the same place
			v.top = int(float32(v.top) * doc.Height * doc.Zoom * scale / (v.doc.Height * v.doc.Zoom * v.scale))
		}
		v.doc, v.width, v.scale, v.stale = doc, w, scale, false
		if a.fetchPictures() {
			gtx.Execute(op.InvalidateCmd{}) // for the notice above
		}
	}
	v.sh, v.height = sh, h
	a.updateHTML(gtx)
	v.top = max(0, min(v.top, v.pixels()-h))

	area := clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops)
	v.doc.Paint(gtx.Ops, sh, v.images, image.Pt(w, h), v.top, scale)
	event.Op(gtx.Ops, v)
	v.click.Add(gtx.Ops)
	v.scroll.Add(gtx.Ops)
	if v.overLink {
		pointer.CursorPointer.Add(gtx.Ops)
	}
	area.Pop()
	if total := v.pixels(); total > h {
		hh := max(gtx.Dp(12), h*h/total)
		y := int(int64(v.top) * int64(h-hh) / int64(total-h))
		ui.FillRect(gtx, image.Rect(w-gtx.Dp(3), y, w, y+hh), env.Th.Border)
	}
	return true
}

// pixels is the height of the whole page on screen.
func (v *htmlView) pixels() int {
	return int(math.Ceil(float64(v.doc.Height * v.doc.Zoom * v.scale)))
}

func (v *htmlView) linkAt(p image.Point) string {
	k := v.scale * v.doc.Zoom
	return v.doc.LinkAt(float32(p.X)/k, float32(p.Y+v.top)/k)
}

// updateHTML handles the wheel, the scrolling keys and clicks on links.
func (a *App) updateHTML(gtx layout.Context) {
	v := &a.reader.html
	if v.focus { // so that the scrolling keys work without a click
		v.focus = false
		gtx.Execute(key.FocusCmd{Tag: v})
	}
	v.top += v.scroll.Update(gtx.Metric, gtx.Source, gtx.Now, gesture.Vertical, pointer.ScrollRange{},
		pointer.ScrollRange{Min: -v.top, Max: max(0, v.pixels()-v.height-v.top)})
	filters := []event.Filter{
		key.FocusFilter{Target: v},
		pointer.Filter{Target: v, Kinds: pointer.Move | pointer.Enter | pointer.Leave | pointer.Cancel},
	}
	for _, n := range []key.Name{key.NameUpArrow, key.NameDownArrow, key.NamePageUp, key.NamePageDown, key.NameHome, key.NameEnd, key.NameSpace} {
		filters = append(filters, key.Filter{Focus: v, Name: n, Optional: key.ModShift})
	}
	line := gtx.Sp(a.Env.Th.FontSize) * 3
	for {
		e, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		switch e := e.(type) {
		case pointer.Event:
			v.pointer = e.Position.Round()
			v.overLink = (e.Kind == pointer.Move || e.Kind == pointer.Enter) && v.linkAt(v.pointer) != ""
		case key.Event:
			if e.State != key.Press {
				continue
			}
			page := max(line, v.height-line)
			switch e.Name {
			case key.NameUpArrow:
				v.top -= line
			case key.NameDownArrow:
				v.top += line
			case key.NamePageUp:
				v.top -= page
			case key.NamePageDown:
				v.top += page
			case key.NameSpace:
				if e.Modifiers.Contain(key.ModShift) {
					page = -page
				}
				v.top += page
			case key.NameHome:
				v.top = 0
			case key.NameEnd:
				v.top = v.pixels()
			}
		}
	}
	for {
		e, ok := v.click.Update(gtx.Source)
		if !ok {
			break
		}
		switch e.Kind {
		case gesture.KindPress:
			gtx.Execute(key.FocusCmd{Tag: v})
		case gesture.KindClick:
			u := v.linkAt(e.Position)
			if u == "" {
				continue
			}
			// The same rules as for a link in plain text: nothing opens
			// before the whole address was shown and confirmed.
			if _, err := validateOpenURL(u); err != nil {
				a.say("E: this link is not opened: its address is too long or has unusual characters", true)
				continue
			}
			a.askLink(u)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}
