package screens

import (
	"image"

	"gioui.org/layout"

	"github.com/edwrdq/thundergopher/native/ui"
)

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
			return wrapText(gtx, env, "no accounts yet · gs opens settings", th.Text4)
		})
	}

	gapw()
	// Key list: border-top 1px Active, padding-top gap, grid of >=14em cells.
	// Each cell is a key column (as wide as the widest key text, at least 7ch)
	// and the label. The keys come from Keymap.
	add(func(gtx layout.Context) layout.Dimensions {
		line := max(1, gtx.Dp(1))
		ui.FillRect(gtx, image.Rect(0, 0, W, line), th.Active)
		ch := env.Ch(gtx, th.FsSM, ui.BodyWeight)
		keyW := 7 * ch
		table := allIdleRows()
		texts := make([]string, len(table))
		for i, r := range table {
			texts[i] = r[0]
			keyW = max(keyW, env.Measure(gtx, texts[i], th.FsSM, ui.BodyWeight).X)
		}
		colW := gtx.Sp(th.Em(14))
		n := max(1, (W+gap)/(colW+gap))
		cell := (W - (n-1)*gap) / n
		var rows []layout.FlexChild
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, line+gap) }))
		for i := 0; i < len(table); i += n {
			i := i
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var cells []layout.FlexChild
				for j := i; j < min(i+n, len(table)); j++ {
					j := j
					if j > i {
						cells = append(cells, layout.Rigid(layout.Spacer{Width: dp(gtx, gap)}.Layout))
					}
					cells = append(cells, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints = layout.Constraints{Min: image.Pt(cell, 0), Max: image.Pt(cell, 1<<20)}
						return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints = layout.Constraints{Min: image.Pt(keyW, 0), Max: image.Pt(keyW, 1<<20)}
								return env.Small(gtx, texts[j], th.Text4)
							}),
							layout.Rigid(layout.Spacer{Width: dp(gtx, ch)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return env.Small(gtx, table[j][1], th.Text3)
							}),
						)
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
