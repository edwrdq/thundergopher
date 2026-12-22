// Command native-gallery renders every widget of native/ui in every state with
// synthetic data. Run it as a window (press t to cycle themes, j/k to move in
// the list) or render one frame to a PNG:
//
//	native-gallery -png out.png [-theme gruvbox-light] [-size 1280x800] [-scale 1]
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"sync/atomic"

	"gioui.org/app"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/render"
	"github.com/edwrdq/thundergopher/native/theme"
	"github.com/edwrdq/thundergopher/native/ui"
)

func main() {
	pngPath := flag.String("png", "", "render one frame to this PNG and exit")
	themeName := flag.String("theme", theme.DefaultName, "theme to use")
	sizeStr := flag.String("size", "1280x800", "window size, WxH")
	scale := flag.Float64("scale", 1, "pixels per dp for -png")
	flag.Parse()

	var w, h int
	if _, err := fmt.Sscanf(*sizeStr, "%dx%d", &w, &h); err != nil || w <= 0 || h <= 0 {
		log.Fatalf("bad -size %q", *sizeStr)
	}

	g := newGallery(*themeName)
	if *pngPath != "" {
		if err := g.renderPNG(*pngPath, w, h, float32(*scale)); err != nil {
			log.Fatal(err)
		}
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	win := new(app.Window)
	win.Option(app.Title("thundergopher native gallery"), app.Size(unit.Dp(w), unit.Dp(h)), render.Option())
	g.startWatcher(ctx, win)
	go func() {
		err := g.run(win)
		if err != nil {
			log.Println(err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

// gallery holds the demo state.
type gallery struct {
	env    ui.Env
	theme  atomic.Pointer[theme.Theme]
	errMsg atomic.Pointer[string]

	names   []string
	current int
	watcher *theme.Watcher

	panelLeft, panelMid, panelOff, panelFocus, panelHover, panelForm, panelKeys ui.Panel
	list                                                                        ui.List
	items                                                                       []item
	opened                                                                      int

	inEmpty, inFilled, inFocus, inPass ui.Input
	pickClosed, pickOpen               ui.Picker
	btn, btnHover, btnEmph, btnOff     ui.Button
	themeNote                          string
	clicks                             int
}

type item struct {
	divider bool
	text    string // divider text
	first   bool

	from, subject, date string
	unread, swatch      bool
	acct                int
	forceHover          bool
}

func newGallery(name string) *gallery {
	g := &gallery{opened: 5}
	g.env.Fallback = fonts.NewFallback()
	infos, _ := theme.List()
	for i, in := range infos {
		g.names = append(g.names, in.Name)
		if in.Name == name {
			g.current = i
		}
	}
	t, err := theme.LoadOrDefault(name)
	g.setTheme(t, err)

	g.items = sampleItems()
	g.list.Selectable = func(i int) bool { return !g.items[i].divider }
	g.list.Gutter = 0 // set from the theme at layout time
	g.list.Cursor = 2

	g.panelFocus.Focused = true
	g.panelMid.Focused = true
	g.panelHover.ForceHover = true

	g.inEmpty.Placeholder = "search mail"
	g.inFilled.SetText("grace@example.org")
	g.inFocus.SetText("typing here")
	g.inFocus.ShowFocus = true
	g.inPass.Password = true
	g.inPass.SetText("hunter2hunter2")

	opts := []ui.PickerOption{
		{Value: "ada", Label: "Ada Lovelace <ada@example.org>"},
		{Value: "alan", Label: "Alan Turing <alan@example.net>"},
		{Value: "grace", Label: "Grace Hopper <grace@example.com>"},
	}
	g.pickClosed.Options, g.pickClosed.Value = opts, "ada"
	g.pickOpen.Options, g.pickOpen.Value = opts, "alan"
	g.pickOpen.SetOpen(true)

	g.btn.Label = "save"
	g.btnHover.Label, g.btnHover.ShowHover = "hover", true
	g.btnEmph.Label, g.btnEmph.Emphasis = "send", true
	g.btnOff.Label, g.btnOff.Disabled = "disabled", true
	return g
}

func (g *gallery) setTheme(t *theme.Theme, err error) {
	g.theme.Store(t)
	if err != nil {
		s := err.Error()
		g.errMsg.Store(&s)
	} else {
		g.errMsg.Store(nil)
	}
}

func (g *gallery) startWatcher(ctx context.Context, win *app.Window) {
	name := g.names[g.current]
	g.watcher = theme.NewWatcher(name, func(t *theme.Theme, err error) {
		g.setTheme(t, err)
		win.Invalidate()
	})
	if t, err := g.watcher.Start(ctx); true {
		g.setTheme(t, err)
	}
}

func (g *gallery) cycleTheme() {
	infos, _ := theme.List()
	g.names = g.names[:0]
	for _, in := range infos {
		g.names = append(g.names, in.Name)
	}
	if len(g.names) == 0 {
		return
	}
	g.current = (g.current + 1) % len(g.names)
	name := g.names[g.current]
	t, err := theme.LoadOrDefault(name)
	g.setTheme(t, err)
	if g.watcher != nil {
		g.watcher.SetName(name)
	}
}

func (g *gallery) run(win *app.Window) error {
	g.env.Fallback.SetInvalidate(win.Invalidate)
	var ops op.Ops
	for {
		switch e := win.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			g.layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

func (g *gallery) renderPNG(path string, w, h int, scale float32) error {
	win, err := render.Headless(w, h)
	if err != nil {
		return fmt.Errorf("headless window: %w", err)
	}
	defer win.Release()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(w, h)),
	}
	gtx.Metric.PxPerDp, gtx.Metric.PxPerSp = scale, scale
	g.layout(gtx)
	// Fallback fonts load in the background: draw again until none are new.
	for g.env.Fallback.Wait() {
		ops.Reset()
		g.layout(gtx)
	}
	if err := win.Frame(&ops); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func (g *gallery) layout(gtx layout.Context) {
	th := g.theme.Load()
	g.env.Th = th
	env := &g.env
	ui.FillRect(gtx, image.Rectangle{Max: gtx.Constraints.Max}, th.Bg3)

	// Global keys: t cycles the theme (not while typing in an input).
	typing := g.inEmpty.Focused(gtx) || g.inFilled.Focused(gtx) || g.inFocus.Focused(gtx) || g.inPass.Focused(gtx)
	for {
		ev, ok := gtx.Event(key.Filter{Name: "T"})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press && !typing {
			g.cycleTheme()
		}
	}

	gap := gtx.Dp(th.Gap)
	ws := gtx.Constraints.Max
	// .layout: padding gap*1.5 gap gap; grid 200px 1fr 1.6fr; gap gap*1.5 gap.
	left, top, right, bottom := gap, gap*3/2, gap, gap
	colGap := gap
	rowGap := gap * 3 / 2

	status := g.status(gtx, th)
	var statusH int
	{
		sg := gtx
		sg.Constraints = layout.Constraints{Max: image.Pt(ws.X-left-right, 1<<20)}
		m := op.Record(gtx.Ops)
		statusH = status.Layout(sg, env).Size.Y
		m.Stop()
	}
	areaH := ws.Y - top - bottom - statusH - rowGap + gap*3/4 // .status margin-top: -0.75 gap
	areaW := ws.X - left - right - 2*colGap
	c1 := gtx.Dp(200)
	c2 := (areaW - c1) * 10 / 26
	c3 := areaW - c1 - c2

	place := func(x, y, w, h int, f func(gtx layout.Context)) {
		st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Constraints{Min: image.Pt(w, h), Max: image.Pt(w, h)}
		f(cg)
		st.Pop()
	}
	place(left, top, c1, areaH, func(gtx layout.Context) { g.folders(gtx, env) })
	place(left+c1+colGap, top, c2, areaH, func(gtx layout.Context) { g.inbox(gtx, env) })
	// Right column: three panel states, form, keys.
	x3 := left + c1 + c2 + 2*colGap
	trioH := gtx.Dp(70)
	formH := areaH * 55 / 100
	g3 := func(gtx layout.Context) {
		third := (c3 - 2*colGap) / 3
		for i, p := range []*ui.Panel{&g.panelOff, &g.panelFocus, &g.panelHover} {
			labels := []string{"unfocused", "focused", "hovered"}
			p.Label = labels[i]
			place(x3+i*(third+colGap), top, third, trioH, func(gtx layout.Context) {
				p.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
					return env.Body(gtx, "panel body", th.Text3)
				})
			})
		}
	}
	g3(gtx)
	formY := top + trioH + rowGap
	// Keys panel is drawn first so that the open picker overlay (deferred) is
	// on top of it either way.
	keysY := formY + formH + rowGap
	place(x3, keysY, c3, top+areaH-keysY, func(gtx layout.Context) { g.keys(gtx, env) })
	place(x3, formY, c3, formH, func(gtx layout.Context) { g.form(gtx, env) })

	// Status line.
	st := op.Offset(image.Pt(left, ws.Y-bottom-statusH)).Push(gtx.Ops)
	sg := gtx
	sg.Constraints = layout.Constraints{Max: image.Pt(ws.X-left-right, statusH)}
	status.Layout(sg, env)
	st.Pop()
}

func (g *gallery) status(gtx layout.Context, th *theme.Theme) ui.StatusLine {
	s := ui.StatusLine{Mode: "GALLERY"}
	if p := g.errMsg.Load(); p != nil {
		s.Message, s.Error = "theme error: "+*p, true
	} else {
		s.Message = "theme: " + th.Name + "  (t = next theme)"
	}
	s.Right = []ui.Segment{
		{Text: "ada@example.org", Muted: "1/3", Swatch: true, Acct: 0},
		{Text: fmt.Sprintf("%d themes", len(g.names))},
		{Text: fmt.Sprintf("%d opens", g.clicks)},
		{Text: "j/k move · enter open"},
	}
	return s
}

func (g *gallery) folders(gtx layout.Context, env *ui.Env) {
	th := env.Th
	g.panelLeft.Label = "folders"
	g.panelLeft.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		row := func(label, count string, active, badge bool) layout.FlexChild {
			return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				w := gtx.Constraints.Max.X
				pad := gtx.Dp(4)
				// .list li: padding 4px 8px.
				d := layout.Dimensions{}
				m := op.Record(gtx.Ops)
				g2 := gtx
				g2.Constraints.Max.X = w - 2*gtx.Dp(8)
				g2.Constraints.Min.X = 0
				d = layout.Flex{Alignment: layout.Middle}.Layout(g2,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						c := th.Text5
						if active {
							c = th.Accent
						}
						return env.Body(gtx, "▸ ", c)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, label, th.Text3) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if badge {
							return ui.Badge(gtx, env, count)
						}
						return env.Small(gtx, count, th.Text4)
					}),
				)
				call := m.Stop()
				h := d.Size.Y + 2*pad
				if active {
					ui.FillRect(gtx, image.Rect(0, 0, w, h), th.Active)
				}
				st := op.Offset(image.Pt(gtx.Dp(8), pad)).Push(gtx.Ops)
				call.Add(gtx.Ops)
				st.Pop()
				return layout.Dimensions{Size: image.Pt(w, h)}
			})
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			row("Inbox", "3", true, true),
			row("Sent", "128", false, false),
			row("Drafts", "2", false, false),
			row("Archive", "4096", false, false),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return ui.SectionHead(gtx, env, "Accounts") }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return acctLine(gtx, env, 0, "ada@example.org")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return acctLine(gtx, env, 1, "alan@example.net")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return acctLine(gtx, env, 2, "grace@example.com")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return ui.SectionHead(gtx, env, "Buttons") }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 8, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return g.btn.Layout(gtx, env) })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 8, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return g.btnHover.Layout(gtx, env) })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 8, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return g.btnEmph.Layout(gtx, env) })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return g.btnOff.Layout(gtx, env) })
			}),
		)
	})
	if g.btn.Clicked(gtx) {
		g.clicks++
	}
}

func acctLine(gtx layout.Context, env *ui.Env, i int, email string) layout.Dimensions {
	return layout.Inset{Left: 8, Top: 2, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return ui.Swatch(gtx, env, i, env.Th.FontSize) }),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return env.Small(gtx, email, env.Th.Text2)
			}),
		)
	})
}

func (g *gallery) inbox(gtx layout.Context, env *ui.Env) {
	th := env.Th
	unread := 0
	n := 0
	for _, it := range g.items {
		if !it.divider {
			n++
			if it.unread {
				unread++
			}
		}
	}
	g.panelMid.Label = fmt.Sprintf("inbox — %d · %d new", n, unread)
	g.list.Gutter = th.PanelPad
	g.panelMid.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		d := g.list.Layout(gtx, env, len(g.items), func(gtx layout.Context, st ui.ItemState) layout.Dimensions {
			it := g.items[st.Index]
			if it.divider {
				return ui.DateDivider{Text: it.text, First: it.first}.Layout(gtx, env)
			}
			return ui.Row{
				From: it.from, Subject: it.subject, Date: it.date,
				Unread: it.unread, Selected: st.Index == g.opened, Cursor: st.Cursor,
				Hovered: st.Hovered || it.forceHover, Swatch: it.swatch, Acct: it.acct,
			}.Layout(gtx, env)
		})
		for {
			ev, ok := g.list.Poll()
			if !ok {
				break
			}
			if ev.Kind == ui.ListActivated {
				g.opened = ev.Index
			}
		}
		return d
	})
}

func (g *gallery) form(gtx layout.Context, env *ui.Env) {
	th := env.Th
	g.panelForm.Label = "inputs, picker"
	g.panelForm.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		field := func(caption string, w layout.Widget) layout.FlexChild {
			return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, caption, th.Text4) }),
						layout.Rigid(layout.Spacer{Height: 2}.Layout),
						layout.Rigid(w),
					)
				})
			})
		}
		half := func(gtx layout.Context, a, b layout.Widget) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Flexed(1, a), layout.Rigid(layout.Spacer{Width: 12}.Layout), layout.Flexed(1, b))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return half(gtx,
						func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, "empty (placeholder)", th.Text4) }),
								layout.Rigid(layout.Spacer{Height: 2}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.inEmpty.Layout(gtx, env) }))
						},
						func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, "filled", th.Text4) }),
								layout.Rigid(layout.Spacer{Height: 2}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.inFilled.Layout(gtx, env) }))
						})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return half(gtx,
						func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, "focused", th.Text4) }),
								layout.Rigid(layout.Spacer{Height: 2}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.inFocus.Layout(gtx, env) }))
						},
						func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, "password", th.Text4) }),
								layout.Rigid(layout.Spacer{Height: 2}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.inPass.Layout(gtx, env) }))
						})
				})
			}),
			field("picker, closed", func(gtx layout.Context) layout.Dimensions { return g.pickClosed.Layout(gtx, env) }),
			field("picker, open", func(gtx layout.Context) layout.Dimensions { return g.pickOpen.Layout(gtx, env) }),
		)
	})
}

func (g *gallery) keys(gtx layout.Context, env *ui.Env) {
	g.panelKeys.Label = "keys"
	hints := []ui.KeyHint{
		{Keys: []string{"j", "k"}, Desc: "next / previous message"},
		{Keys: []string{"enter"}, Desc: "open message"},
		{Keys: []string{"c"}, Desc: "compose"},
		{Keys: []string{"ctrl", "r"}, Desc: "reply"},
		{Keys: []string{"?"}, Desc: "all keys"},
		{Keys: []string{"t"}, Desc: "next theme (gallery)"},
	}
	g.panelKeys.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		kids := make([]layout.FlexChild, 0, len(hints))
		for _, h := range hints {
			h := h
			kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return h.Layout(gtx, env) })
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
}

func sampleItems() []item {
	m := func(from, subject, date string, unread bool) item {
		return item{from: from, subject: subject, date: date, unread: unread, acct: -1}
	}
	sw := func(it item, acct int) item { it.swatch, it.acct = true, acct; return it }
	return []item{
		{divider: true, text: "Today", first: true},
		sw(m("Ada Lovelace", "Notes on the analytical engine, draft 3", "09:41", true), 0),
		sw(m("Grace Hopper", "Re: nanosecond cable lengths for the new rack", "08:15", false), 1),
		sw(m("Alan Turing", "Meeting moved to Thursday", "07:02", true), 2),
		{divider: true, text: "Yesterday"},
		m("Margaret Hamilton", "Guidance software review: priority displays and a long tail of detail that must be cut off", "Dec 18", false),
		m("Edsger Dijkstra", "Re: structured programming, a short rebuttal", "Dec 18", true),
		func() item {
			it := m("Barbara Liskov", "Substitution principle examples (hovered row)", "Dec 18", false)
			it.forceHover = true
			return it
		}(),
		m("Katherine Johnson", "Trajectory check", "Dec 18", false),
		{divider: true, text: "Earlier this week"},
		m("Donald Knuth", "Re: reward check", "Dec 15", false),
		m("Ken Thompson", "Fwd: plan 9 notes", "Dec 15", true),
		m("Rob Pike", "Re: a very long thread subject that goes on", "Dec 14", false),
		m("Radia Perlman", "Spanning tree, again", "Dec 14", false),
		m("Frances Allen", "Optimizing compilers reading list", "Dec 13", false),
		m("John Backus", "Notes", "Dec 13", false),
		m("Niklaus Wirth", "Re: Wirth's law", "Dec 12", false),
		m("Dennis Ritchie", "Re: C draft", "Dec 12", false),
		m("Leslie Lamport", "Clock ordering", "Dec 11", false),
		m("Tony Hoare", "Re: null", "Dec 11", false),
	}
}
