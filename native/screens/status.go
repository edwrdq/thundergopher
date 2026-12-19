package screens

import (
	"fmt"

	"gioui.org/layout"

	"github.com/edwrdq/thundergopher/native/ui"
)

// busyText is what the status line says while a request is in flight.
func (a *App) busyText() string {
	switch {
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
	if a.typing(gtx) {
		s.Mode = "INSERT"
	}
	switch {
	case a.status != "":
		s.Message, s.Error = a.status, a.statusErr
	case a.themeErr.Load() != nil:
		s.Message, s.Error = "theme error: "+firstLine(*a.themeErr.Load()), true
	default:
		s.Message = a.busyText()
	}

	if a.sentNote != "" {
		s.Right = append(s.Right, ui.Segment{Text: a.sentNote})
	}
	if n := len(a.mails); n > 0 {
		label := "inbox"
		switch {
		case a.all:
			label = "all"
		case a.query != "":
			label = "results"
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
