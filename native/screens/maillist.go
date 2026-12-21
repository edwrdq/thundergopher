package screens

import (
	"fmt"
	"regexp"
	"strings"

	"gioui.org/layout"

	"github.com/edwrdq/thundergopher/native/ui"
)

// clip cuts s to n runes with an ellipsis (panel labels are plain text).
func ellipsize(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

var reUnreachable = regexp.MustCompile(`(?i)connection refused|dial`)

// mailErrorText is the readable text for a failed mail call (App.tsx).
func mailErrorText(err string) string {
	if reUnreachable.MatchString(err) {
		return "couldn't reach the mail server (is Proton Bridge running?)"
	}
	return "couldn't load mail"
}

func (a *App) searchHeight(gtx layout.Context) int {
	th := a.Env.Th
	inputH := a.Env.LineHeightPx(gtx, th.FontSize) + 2*(gtx.Dp(4)+gtx.Dp(1))
	return inputH + 2*(gtx.Dp(th.BorderThickness)+gtx.Dp(th.PanelPad))
}

func (a *App) layoutSearch(gtx layout.Context) {
	env := &a.Env
	a.pSearch.Label = "search"
	a.pSearch.Focused = a.search.Focused(gtx)
	a.pSearch.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		return a.search.Layout(gtx, env)
	})
	a.search.Changed()
	if a.search.Submitted() {
		a.submitSearch()
	}
}

// mailLabel is the live panel label ("inbox — 50 · 3 new").
func (a *App) mailLabel() string {
	base := a.folderTitle()
	if a.query != "" && !a.all {
		base = "results: " + ellipsize(a.query, 24)
	}
	if (a.active == "" && !a.all) || (a.loading && len(a.mails) == 0) {
		return base
	}
	s := fmt.Sprintf("%s — %d", base, len(a.mails))
	if a.unread > 0 {
		s += fmt.Sprintf(" · %d new", a.unread)
	}
	if n := len(a.marks); a.selecting && n > 0 {
		s += fmt.Sprintf(" · %d ticked", n)
	}
	return s
}

func (a *App) layoutMailPanel(gtx layout.Context) {
	env := &a.Env
	th := env.Th
	a.pMail.Label = a.mailLabel()
	a.pMail.Focused = a.panelFocused(gtx, areaMail)
	a.pMail.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		if len(a.items) == 0 {
			return a.layoutNotice(gtx)
		}
		a.list.Gutter = th.PanelPad
		d := a.list.Layout(gtx, env, len(a.items), func(gtx layout.Context, st ui.ItemState) layout.Dimensions {
			it := a.items[st.Index]
			if it.Divider {
				return ui.DateDivider{Text: string(it.Label), First: st.Index == 0}.Layout(gtx, env)
			}
			m := a.mails[it.Index]
			acct := a.summaryAccount(m)
			from := m.From
			if strings.EqualFold(m.FromAddr, acct) {
				from = "me"
			}
			r := ui.Row{
				From: from, Subject: m.Subject, Date: ShortDate(m.Date, a.listData),
				Unread: m.Unread, Selected: a.isSelected(m), Cursor: st.Cursor, Hovered: st.Hovered,
				Flagged: m.Flagged, Select: a.selecting, Marked: a.selecting && a.marked(m),
			}
			if a.all {
				r.Swatch, r.Acct = true, a.acctIndexOf(acct)
			}
			return r.Layout(gtx, env)
		})
		a.pollList()
		return d
	})
}

func (a *App) acctIndexOf(email string) int {
	for i, ac := range a.accounts {
		if strings.EqualFold(ac.Email, email) {
			return i
		}
	}
	return 0
}

// layoutNotice is the loading, error and empty copy of the mail panel.
func (a *App) layoutNotice(gtx layout.Context) layout.Dimensions {
	env := &a.Env
	th := env.Th
	line := func(s string, red bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			c := th.Text4
			if red {
				c = th.Red
			}
			return wrapText(gtx, env, s, c)
		})
	}
	var kids []layout.FlexChild
	switch {
	case a.accountsErr != "":
		kids = append(kids, line("couldn't load accounts: "+a.accountsErr, true))
	case !a.accountsLoaded:
		kids = append(kids, line("loading accounts...", false))
	case len(a.accounts) == 0:
		kids = append(kids,
			line("no accounts yet · open settings", false),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				defer func() {
					if a.openSettingsBtn.Clicked(gtx) {
						a.view = viewSettings
					}
				}()
				return layout.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.openSettingsBtn.Layout(gtx, env)
				})
			}),
		)
	case a.listErr != "":
		kids = append(kids, line(mailErrorText(a.listErr), true),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return wrapSmall(gtx, env, a.listErr, th.Text4)
			}))
	case a.loading:
		if a.query != "" {
			kids = append(kids, line("searching...", false))
		} else {
			kids = append(kids, line("loading mail...", false))
		}
	case a.query != "":
		kids = append(kids, line(fmt.Sprintf("no matches for '%s' · esc clears", ellipsize(a.query, 30)), false))
	case a.listFolder() != inboxName:
		kids = append(kids, line("no messages in "+a.folderTitle(), false))
	default:
		kids = append(kids, line("no mail in the last 14 days", false))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}
