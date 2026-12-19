package screens

import (
	"fmt"
	"image"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/native/ui"
)

// soonFolders are listed dimmed and cannot be clicked (App.tsx `folders`).
var soonFolders = []string{"drafts", "sent", "starred", "trash"}

// layoutFolders is the folders panel: the compose entry, then the mailboxes,
// accounts and app lists.
func (a *App) layoutFolders(gtx layout.Context) {
	env := &a.Env
	th := env.Th
	a.pFolders.Label = "folders"
	a.pFolders.Focused = a.panelFocused(gtx, areaFolders)
	for len(a.navAccts) < len(a.accounts) {
		a.navAccts = append(a.navAccts, navItem{})
	}

	glyph := func(gtx layout.Context, active bool, dim bool) layout.Dimensions {
		c := th.Text5
		if active && !dim {
			c = th.Accent
		}
		return env.Body(gtx, "# ", c)
	}
	count := func(gtx layout.Context, unread, total int) layout.Dimensions {
		if total == 0 {
			return layout.Dimensions{}
		}
		if unread > 0 {
			return ui.Badge(gtx, env, fmt.Sprint(unread))
		}
		return env.Small(gtx, fmt.Sprint(total), th.Text4)
	}

	a.pFolders.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		var kids []layout.FlexChild
		row := func(w layout.Widget) { kids = append(kids, layout.Rigid(w)) }

		// The compose entry (.compose-entry): a list-style row, "+", the word
		// and the key. It only opens compose; sending is never reachable here.
		row(func(gtx layout.Context) layout.Dimensions {
			d := a.navCompose.Layout(gtx, env, false, false, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, "+", th.Accent) }),
					layout.Rigid(layout.Spacer{Width: dp(gtx, env.Ch(gtx, th.FontSize, ui.BodyWeight))}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, "compose", th.Text3) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return env.Small(gtx, keysFor(ActCompose), th.Text4)
					}),
				)
			})
			if a.navCompose.Clicked(gtx) {
				a.openCompose(nil)
			}
			return d
		})

		// "mailboxes" follows with margin-top 8px (.compose-entry + .section-head)
		// instead of the usual gap.
		row(func(gtx layout.Context) layout.Dimensions {
			rec := op.Record(gtx.Ops)
			d := ui.SectionHead(gtx, env, "mailboxes")
			call := rec.Stop()
			up := max(0, gtx.Dp(th.Gap)-gtx.Dp(8))
			off := op.Offset(image.Pt(0, -up)).Push(gtx.Ops)
			call.Add(gtx.Ops)
			off.Pop()
			return layout.Dimensions{Size: image.Pt(d.Size.X, d.Size.Y-up)}
		})

		inboxActive := !a.all && a.query == "" && a.active != ""
		row(func(gtx layout.Context) layout.Dimensions {
			d := a.navInbox.Layout(gtx, env, inboxActive, false, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return glyph(gtx, inboxActive, false) }),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, "inbox", th.Text3) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if a.all || a.query != "" {
							return layout.Dimensions{}
						}
						return count(gtx, a.unread, len(a.mails))
					}),
				)
			})
			if a.navInbox.Clicked(gtx) && a.active != "" {
				a.guarded(func() {
					a.view = viewMail
					a.all = false
					a.setQuery("")
					a.closeMessage()
					a.reloadList()
				})
			}
			return d
		})
		for i := range soonFolders {
			name := soonFolders[i]
			var n navItem // never clickable, no state to keep
			row(func(gtx layout.Context) layout.Dimensions {
				return n.Layout(gtx, env, false, true, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return glyph(gtx, false, true) }),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, name, th.Text5) }),
					)
				})
			})
		}

		row(func(gtx layout.Context) layout.Dimensions { return ui.SectionHead(gtx, env, "accounts") })
		for i := range a.accounts {
			i := i
			acct := a.accounts[i]
			active := !a.all && a.activeIndex() == i
			row(func(gtx layout.Context) layout.Dimensions {
				name := acct.Name
				if name == "" {
					name = acct.Email
				}
				d := a.navAccts[i].Layout(gtx, env, active, false, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return ui.Swatch(gtx, env, i, th.FontSize)
						}),
						layout.Rigid(layout.Spacer{Width: dp(gtx, env.Ch(gtx, th.FontSize, ui.BodyWeight))}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, name, th.Text3) }),
					)
				})
				if a.navAccts[i].Clicked(gtx) {
					a.switchAccount(acct.Email)
				}
				return d
			})
		}
		if len(a.accounts) > 1 {
			row(func(gtx layout.Context) layout.Dimensions {
				d := a.navAll.Layout(gtx, env, a.all, false, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return glyph(gtx, a.all, false) }),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, "all accounts", th.Text3) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !a.all {
								return layout.Dimensions{}
							}
							return count(gtx, a.unread, len(a.mails))
						}),
					)
				})
				if a.navAll.Clicked(gtx) {
					a.selectAll()
				}
				return d
			})
		}

		row(func(gtx layout.Context) layout.Dimensions { return ui.SectionHead(gtx, env, "app") })
		row(func(gtx layout.Context) layout.Dimensions {
			active := a.view == viewSettings
			d := a.navSettings.Layout(gtx, env, active, false, func(gtx layout.Context) layout.Dimensions {
				return env.Body(gtx, "settings", th.Text3)
			})
			if a.navSettings.Clicked(gtx) {
				a.guarded(func() {
					if a.view == viewSettings {
						a.view = viewMail
					} else {
						a.view = viewSettings
					}
				})
			}
			return d
		})
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
}
