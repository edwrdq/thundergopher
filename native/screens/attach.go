package screens

import (
	"errors"
	"fmt"
	"image"
	"strings"

	"gioui.org/gesture"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/ui"
)

// Attachments in the reader: listed (name, type, size) in a labeled block;
// one is chosen with n / N or a click and saved with S after a confirm bar
// that shows the sanitized name and the destination folder. Saving never
// overwrites without a second question, never follows a symbolic link, and
// nothing is ever opened or run.

// maxAttShown is how many attachment rows the block shows at once.
const maxAttShown = 6

// attView is one attachment as shown.
type attView struct {
	Index int // Message.Attachments index, for SaveAttachment
	Name  string
	Type  string
	Size  int64
}

func attViews(m *mail.Message) []attView {
	if len(m.Attachments) == 0 {
		return nil
	}
	out := make([]attView, len(m.Attachments))
	for i, at := range m.Attachments {
		out[i] = attView{Index: at.Index, Name: mail.SanitizeFilename(at.Filename), Type: at.ContentType, Size: at.Size}
	}
	return out
}

// humanSize is a size like "182 KB".
func humanSize(n int64) string {
	switch {
	case n < 0:
		return "?"
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1_000_000:
		return fmt.Sprintf("%.0f KB", float64(n)/1000)
	case n < 1_000_000_000:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// stepAttachment moves the chosen attachment.
func (a *App) stepAttachment(dir int) {
	if a.msg == nil || len(a.msg.atts) == 0 {
		a.say("E: no attachments in this message", true)
		return
	}
	n := len(a.msg.atts)
	a.reader.att = (a.reader.att + dir + n) % n
}

// askSaveAttachment opens the confirm bar for the chosen attachment. The
// default folder comes from the backend, off the frame loop.
func (a *App) askSaveAttachment() {
	m := a.msg
	if m == nil || len(m.atts) == 0 {
		a.say("E: no attachment to save (open a message that has one)", true)
		return
	}
	if a.acting {
		a.say("E: still working on the last action", true)
		return
	}
	at := m.atts[min(a.reader.att, len(m.atts)-1)]
	gen := a.openGen
	go func() {
		dir, err := a.be.DownloadDir()
		a.post(func() {
			if gen != a.openGen || a.msg != m {
				return // another message is open now
			}
			if err != nil {
				a.say("E: no default download folder: type one in the bar", true)
				dir = ""
			}
			a.openSaveBar(m, at, dir)
		})
	}()
}

// openSaveBar shows the save question for attachment at of m, with dir as the
// default destination.
func (a *App) openSaveBar(m *messageView, at attView, dir string) {
	in := &ui.Input{}
	in.SetText(dir)
	in.Placeholder = "absolute path of the folder"
	p := &pendingBar{
		title:    "save this attachment?",
		details:  []string{"file: " + at.Name + " (" + humanSize(at.Size) + ")"},
		input:    in,
		inLabel:  "to folder:",
		yesLabel: "save",
	}
	p.yes = func(a *App) {
		dest := strings.TrimSpace(in.Text())
		if dest == "" && dir == "" {
			a.say("E: type the folder to save into", true)
			return
		}
		if dest == dir {
			dest = "" // untouched: the backend's own default
		}
		a.saveAttachment(m, at, dest, dir, false)
	}
	a.ask(p)
}

// saveAttachment saves on a goroutine. Without overwrite an existing file
// opens a second question.
func (a *App) saveAttachment(m *messageView, at attView, dest, shown string, overwrite bool) {
	if a.acting {
		return
	}
	a.acting = true
	a.say("saving "+at.Name+"...", false)
	be := a.be
	go func() {
		path, err := be.SaveAttachment(m.acct, m.folder, m.validity, m.uid, at.Index, dest, overwrite)
		a.post(func() {
			a.acting = false
			switch {
			case err == nil:
				a.say("saved to "+path, false)
			case errors.Is(err, mail.ErrExists) && !overwrite:
				where := dest
				if where == "" {
					where = shown
				}
				a.ask(&pendingBar{
					title:    "a file named " + at.Name + " already exists. overwrite it?",
					details:  []string{"folder: " + where},
					yesLabel: "overwrite",
					yes:      func(a *App) { a.saveAttachment(m, at, dest, shown, true) },
				})
			case errors.Is(err, mail.ErrUIDValidity):
				a.say("E: "+actionErrText(err, "save"), true)
				a.loadFolders()
				a.reloadList()
			default:
				a.say("E: "+actionErrText(err, "save the attachment"), true)
			}
		})
	}()
}

// layoutAttachments draws the labeled block and returns its height. The
// label hangs over the top border, so room is left above it.
func (a *App) layoutAttachments(gtx layout.Context, w int) int {
	env := &a.Env
	th := env.Th
	m := a.msg
	r := &a.reader
	n := len(m.atts)
	if len(r.attClicks) < n {
		r.attClicks = append(r.attClicks, make([]gesture.Click, n-len(r.attClicks))...)
	}
	r.att = max(0, min(r.att, n-1))
	a.pAtt.Label = fmt.Sprintf("attachments — %d", n)
	start := 0
	if r.att >= maxAttShown {
		start = r.att - maxAttShown + 1
	}
	end := min(n, start+maxAttShown)

	lh := env.LineHeightPx(gtx, th.FontSize)
	overhang := lh / 2
	pg := gtx
	pg.Constraints = layout.Constraints{Max: image.Pt(w, 1<<20)}
	off := op.Offset(image.Pt(0, overhang)).Push(gtx.Ops)
	d := a.pAtt.Layout(pg, env, func(gtx layout.Context) layout.Dimensions {
		var kids []layout.FlexChild
		for i := start; i < end; i++ {
			i := i
			kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.layoutAttRow(gtx, i) }))
		}
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			hint := keysFor(ActNextAtt) + "/" + keysFor(ActPrevAtt) + " choose · " + keysFor(ActSaveAtt) + " save (asks first, never opens it)"
			if end-start < n {
				hint = fmt.Sprintf("%d-%d of %d · ", start+1, end, n) + hint
			}
			return layout.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return wrapSmall(gtx, env, hint, th.Text4)
			})
		}))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
	off.Pop()
	return overhang + d.Size.Y
}

func (a *App) layoutAttRow(gtx layout.Context, i int) layout.Dimensions {
	env := &a.Env
	th := env.Th
	r := &a.reader
	at := a.msg.atts[i]
	for {
		e, ok := r.attClicks[i].Update(gtx.Source)
		if !ok {
			break
		}
		if e.Kind == gesture.KindClick {
			r.att = i
		}
	}
	W := gtx.Constraints.Max.X
	px, py := gtx.Dp(4), gtx.Dp(2)
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(max(0, W-2*px), 1<<20)}
	rec := op.Record(gtx.Ops)
	sel := i == r.att
	d := layout.Flex{Alignment: layout.Baseline}.Layout(g,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if sel {
				return env.Body(gtx, "> ", th.Accent)
			}
			return env.Body(gtx, "  ", th.Text5)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, at.Name, th.Text3) }),
		layout.Rigid(layout.Spacer{Width: dp(gtx, gtx.Dp(8))}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, W/3)
			return env.Small(gtx, at.Type, th.Text4)
		}),
		layout.Rigid(layout.Spacer{Width: dp(gtx, gtx.Dp(8))}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, humanSize(at.Size), th.Text4) }),
	)
	call := rec.Stop()
	size := image.Pt(W, d.Size.Y+2*py)
	switch {
	case sel:
		ui.FillRect(gtx, image.Rectangle{Max: size}, th.Active)
	case r.attClicks[i].Hovered():
		ui.FillRect(gtx, image.Rectangle{Max: size}, th.Hover)
	}
	o := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	o.Pop()
	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	r.attClicks[i].Add(gtx.Ops)
	area.Pop()
	return layout.Dimensions{Size: size}
}
