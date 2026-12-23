package screens

import (
	"fmt"
	"image"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/theme"
	"github.com/edwrdq/thundergopher/native/ui"
)

// setupTestTimeout is how long the view waits for a connection test before it
// shows "timed out". The backend call is not cancellable, so a late answer is
// simply ignored.
const setupTestTimeout = 45 * time.Second

// setupUI is the wizard's widgets and the glue between the Setup state
// machine and the App. It exists only while the wizard runs: App.setup is nil
// before and after, so none of this stays in memory.
type setupUI struct {
	app *App
	m   *Setup

	pMain, pKeys ui.Panel
	in           [6]ui.Input // indexed by SetupField
	imapTLS      Checkbox
	smtpTLS      Checkbox
	mcpBox       Checkbox
	back         ui.Button
	primary      ui.Button
	secondary    ui.Button
	rows         []navItem
	list         layout.List

	loadedPreset string
	focusWanted  bool
	scrollTo     bool
	testStart    time.Time
	// The theme chosen at the save, for the app to adopt afterwards.
	chosenTheme string
}

func newSetupUI(a *App, mode SetupMode) *setupUI {
	u := &setupUI{app: a, m: NewSetup(mode, a.themeName)}
	u.in[FieldEmail].Placeholder = "you@example.com"
	u.in[FieldIMAPHost].Placeholder = "imap.example.com"
	u.in[FieldSMTPHost].Placeholder = "smtp.example.com (blank: no sending)"
	u.in[FieldPassword].Password = true
	u.in[FieldPassword].Placeholder = "app password"
	u.back.Label = "back"
	u.list.Axis = layout.Vertical
	return u
}

// ---- starting and stopping ----

// startSetup opens the wizard. Nothing happens if it is already open.
func (a *App) startSetup(mode SetupMode) {
	if a.setup != nil {
		return
	}
	u := newSetupUI(a, mode)
	u.m.SetReading(ReadingChoice{HTMLView: a.settings.HTMLView, RemotePictures: a.settings.RemotePictures})
	a.setup = u
	a.help = false
	a.view = viewSetup
	go func() {
		infos, _ := theme.List()
		a.post(func() {
			if a.setup == u {
				u.m.SetThemes(infos)
				u.scrollTo = true
			}
		})
	}()
}

// endSetup drops the wizard and everything in it (password input included).
func (a *App) endSetup(back view) {
	if u := a.setup; u != nil {
		u.m.Wipe()
		u.in[FieldPassword].SetText("")
	}
	a.setup = nil
	a.view = back
	a.previewGen++ // a preview still loading must not land
	a.trimLater()
}

// previewTheme shows a theme without saving it. Only the newest request lands.
func (a *App) previewTheme(name string) {
	if name == "" {
		name = theme.DefaultName
	}
	a.previewGen++
	gen := a.previewGen
	go func() {
		t, err := theme.LoadOrDefault(name)
		a.post(func() {
			if gen == a.previewGen {
				a.SetTheme(t, err)
			}
		})
	}()
}

func (u *setupUI) inputFocused(gtx layout.Context) bool {
	for i := range u.in {
		if u.in[i].Focused(gtx) {
			return true
		}
	}
	return false
}

func (u *setupUI) widgetFocused(gtx layout.Context) bool {
	return u.back.Focused(gtx) || u.primary.Focused(gtx) || u.secondary.Focused(gtx) ||
		u.imapTLS.Focused(gtx) || u.smtpTLS.Focused(gtx) || u.mcpBox.Focused(gtx)
}

// push hands what is typed to the state machine.
func (u *setupUI) push() {
	if u.m.Step() != SetupCredentials {
		return
	}
	for _, f := range u.m.Fields() {
		u.m.SetField(f, u.in[f].Text())
	}
	u.m.SetSecurity(u.imapTLS.Checked, u.smtpTLS.Checked)
}

// setupEvent feeds one event to the wizard and carries out what comes back.
func (a *App) setupEvent(gtx layout.Context, ev SetupEvent) {
	u := a.setup
	if u == nil {
		return
	}
	u.push()
	u.apply(gtx, u.m.Handle(ev))
}

func (a *App) runSetup(gtx layout.Context, act Action) {
	u := a.setup
	if u == nil {
		return
	}
	switch act {
	case ActOpen:
		a.setupEvent(gtx, EvNext)
	case ActDown:
		a.setupEvent(gtx, EvDown)
	case ActUp:
		a.setupEvent(gtx, EvUp)
	case ActSetupToggle:
		if u.m.Step() == SetupMCP {
			u.mcpBox.Checked = !u.mcpBox.Checked
		}
		a.setupEvent(gtx, EvToggle)
	case ActSetupRetry:
		a.setupEvent(gtx, EvRetry)
	case ActSetupSaveAnyway:
		a.setupEvent(gtx, EvSaveAnyway)
	}
}

func (u *setupUI) apply(gtx layout.Context, fx []SetupEffect) {
	a := u.app
	for _, e := range fx {
		switch e.Kind {
		case EffStartTest:
			u.startTest(e.Gen)
		case EffCancelTest:
			// The backend call runs on; its answer is dropped by the machine.
		case EffPreviewTheme:
			a.previewTheme(e.Name)
			u.scrollTo = true
		case EffRevertTheme:
			a.previewTheme(e.Name)
		case EffStartSave:
			u.startSave(e.Gen)
		case EffClearSecret:
			u.in[FieldPassword].SetText("")
		case EffFocusField:
			u.focusWanted = true
		case EffCancel:
			back := viewMail
			if u.m.Mode() == SetupAdd {
				back = viewSettings
			}
			a.endSetup(back)
			if u.m.Mode() == SetupFirstRun {
				a.say("setup skipped: press a to add an account", false)
			}
			return
		case EffDone:
			a.finishSetup(u)
			return
		}
	}
	// Nothing but the account step has a text field.
	if u.m.Step() != SetupCredentials && u.inputFocused(gtx) {
		gtx.Execute(key.FocusCmd{Tag: nil})
	}
}

func (u *setupUI) startTest(gen int) {
	a := u.app
	u.testStart = a.Now()
	acct, pw := u.m.TestRequest()
	go func() {
		err := a.be.CheckConnection(acct, pw)
		a.post(func() {
			if a.setup == u {
				u.m.TestFinished(gen, err)
			}
		})
	}()
}

func (u *setupUI) startSave(gen int) {
	a := u.app
	req := u.m.SaveRequest()
	u.chosenTheme = req.Theme
	go func() {
		err := a.be.SaveAccount(req.Account, req.Password)
		var warn []string
		var saved *core.Settings
		if err == nil {
			if req.Theme != "" || req.Reading != nil {
				// Load first, so settings this wizard does not know survive.
				a.settingsMu.Lock()
				st, serr := a.be.LoadSettings()
				if serr == nil {
					if req.Theme != "" {
						st.Theme = req.Theme
					}
					if c := req.Reading; c != nil {
						st.HTMLView, st.RemotePictures = c.HTMLView, c.RemotePictures
					}
					serr = a.be.SaveSettings(st)
				}
				a.settingsMu.Unlock()
				if serr != nil {
					what := "settings"
					if req.Reading == nil {
						what = "theme"
					}
					warn = append(warn, what+" not saved: "+firstLine(serr.Error()))
				} else {
					saved = &st
				}
			}
			if req.MCP {
				if merr := a.be.EnableMCP(req.Account.Email); merr != nil {
					warn = append(warn, "MCP access not enabled: "+firstLine(merr.Error()))
				}
			}
			a.be.Invalidate()
		}
		w := strings.Join(warn, "; ")
		a.post(func() {
			if saved != nil {
				a.applySettings(*saved)
				a.set.syncPrefs()
			}
			if a.setup != u {
				return
			}
			u.apply(layout.Context{}, u.m.SaveFinished(gen, err, w))
		})
	}()
}

// finishSetup closes the wizard after the account was saved.
func (a *App) finishSetup(u *setupUI) {
	email, mode, warn := u.m.Email(), u.m.Mode(), u.m.Warning()
	if u.chosenTheme != "" {
		a.themeName = u.chosenTheme
		if a.watcher != nil {
			a.watcher.SetName(u.chosenTheme)
		}
	}
	a.endSetup(viewMail)
	a.active, a.all = email, false
	a.closeMessage()
	a.loadAccounts()
	switch {
	case warn != "":
		a.say("account added: "+email+" ("+warn+")", true)
	case mode == SetupAdd:
		a.say("account added: "+email, false)
	default:
		a.say("all set: "+email, false)
	}
}

// ---- layout ----

func (u *setupUI) statusLine(gtx layout.Context) ui.StatusLine {
	a := u.app
	s := ui.StatusLine{Mode: "SETUP"}
	if a.typing(gtx) {
		s.Mode = "INSERT"
	}
	s.Message, s.Error = a.status, a.statusErr
	s.Right = append(s.Right,
		ui.Segment{Text: fmt.Sprintf("step %d/%d", u.m.Number(), u.m.Steps())},
		ui.Segment{Text: a.Env.Th.Name},
		ui.Segment{Text: "? keys", Click: &a.hitKeys})
	return s
}

// layoutSetupWindow draws the wizard over the whole window.
func (a *App) layoutSetupWindow(gtx layout.Context) layout.Dimensions {
	u := a.setup
	env := &a.Env
	th := env.Th
	ws := gtx.Constraints.Max
	ui.FillRect(gtx, image.Rectangle{Max: ws}, th.Bg3)

	if u.m.TestRunning() {
		// Nobody waits forever on a server that does not answer.
		deadline := u.testStart.Add(setupTestTimeout)
		if a.Now().After(deadline) {
			u.m.TestFinished(u.m.testGen, &mail.CheckError{Stage: "imap", Cause: mail.ErrTimeout})
		} else {
			gtx.Execute(op.InvalidateCmd{At: time.Now().Add(deadline.Sub(a.Now()))})
		}
	}

	gap := gtx.Dp(th.Gap)
	left, top, bottom := gap, gap*3/2, gap
	rowGap := gap * 3 / 2
	areaW := max(0, ws.X-2*left)

	status := u.statusLine(gtx)
	sg := gtx
	sg.Constraints = layout.Constraints{Max: image.Pt(areaW, 1<<20)}
	m := op.Record(gtx.Ops)
	statusH := status.Layout(sg, env).Size.Y
	m.Stop()

	W := min(areaW, gtx.Sp(th.Em(54)))
	x0 := left + (areaW-W)/2

	// The keys panel is measured first; the main panel takes the rest.
	hintRows := u.hints()
	u.pKeys.Label = "keys"
	kg := gtx
	kg.Constraints = layout.Constraints{Max: image.Pt(W, 1<<20)}
	rec := op.Record(gtx.Ops)
	keysH := u.pKeys.Layout(kg, env, func(gtx layout.Context) layout.Dimensions { return u.layoutHints(gtx, hintRows) }).Size.Y
	rec.Stop()

	statusY := ws.Y - bottom - statusH
	mainH := max(0, statusY+gap*3/4-rowGap-top-rowGap-keysH)
	u.syncWidgets(gtx)

	place := func(x, y, w, h int, f func(gtx layout.Context)) {
		st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Constraints{Min: image.Pt(w, h), Max: image.Pt(w, h)}
		f(cg)
		st.Pop()
	}
	u.pMain.Label = fmt.Sprintf("setup · %s", u.m.Step())
	u.pMain.Focused = true
	place(x0, top, W, mainH, func(gtx layout.Context) {
		u.pMain.Layout(gtx, env, u.layoutStep)
	})
	place(x0, top+mainH+rowGap, W, keysH, func(gtx layout.Context) {
		gtx.Constraints.Min.Y = 0
		u.pKeys.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions { return u.layoutHints(gtx, hintRows) })
	})
	st := op.Offset(image.Pt(left, statusY)).Push(gtx.Ops)
	sg.Constraints = layout.Constraints{Max: image.Pt(areaW, statusH)}
	status.Layout(sg, env)
	st.Pop()
	if a.hitKeys.Clicked() {
		a.run(gtx, ActHelp)
	}

	u.pollWidgets(gtx)
	if a.help {
		a.layoutHelp(gtx)
		if a.hitScrim.Clicked() {
			a.help = false
		}
		a.hitHelp.Clicked()
	} else {
		a.hitScrim.Clicked()
	}
	return layout.Dimensions{Size: ws}
}

// syncWidgets keeps the widgets and the machine in step before drawing.
func (u *setupUI) syncWidgets(gtx layout.Context) {
	if u.m.Step() != SetupCredentials {
		return
	}
	if p := u.m.Preset().ID; p != u.loadedPreset {
		u.loadedPreset = p
		ih, ip, sh, sp, it, st := u.m.Servers()
		u.in[FieldIMAPHost].SetText(ih)
		u.in[FieldIMAPPort].SetText(ip)
		u.in[FieldSMTPHost].SetText(sh)
		u.in[FieldSMTPPort].SetText(sp)
		u.imapTLS.Checked, u.smtpTLS.Checked = it, st
	}
	fields := u.m.Fields()
	if u.focusWanted {
		u.focusWanted = false
		u.in[fields[u.m.Field()]].Focus(gtx)
	}
	for i, f := range fields {
		if u.in[f].Focused(gtx) {
			u.m.SetFocusField(i)
		}
	}
}

// pollWidgets reads submits and button clicks after the frame is drawn.
func (u *setupUI) pollWidgets(gtx layout.Context) {
	a := u.app
	if u.m.Step() == SetupCredentials {
		for _, f := range u.m.Fields() {
			in := &u.in[f]
			in.Changed()
			if in.Submitted() {
				a.setupEvent(gtx, EvNext)
				return
			}
		}
	}
	if u.m.Step() == SetupMCP && u.mcpBox.Checked != u.m.MCP() {
		a.setupEvent(gtx, EvToggle)
	}
	if u.back.Clicked(gtx) {
		a.setupEvent(gtx, EvBack)
		return
	}
	if u.secondary.Clicked(gtx) {
		a.setupEvent(gtx, EvSaveAnyway)
		return
	}
	if u.primary.Clicked(gtx) {
		switch {
		case u.m.TestFailed():
			a.setupEvent(gtx, EvRetry)
		default:
			a.setupEvent(gtx, EvNext)
		}
	}
}

// hints are the keys of the current step.
func (u *setupUI) hints() [][2]string {
	k := func(a Action) string { return keysFor(a) }
	enter, esc := "Enter", "Escape"
	switch m := u.m; m.Step() {
	case SetupWelcome:
		return [][2]string{{enter, "start"}, {esc, "cancel"}}
	case SetupProvider:
		rows := [][2]string{{k(ActDown) + " / " + k(ActUp), "move"}, {enter, "choose"}}
		if m.Mode() == SetupAdd {
			return append(rows, [2]string{esc, "cancel (your accounts stay as they are)"})
		}
		return append(rows, [2]string{esc, "back"})
	case SetupCredentials:
		return [][2]string{{"Tab", "next field"}, {enter, "next field, then test the connection"}, {esc, "back (forgets the password)"}}
	case SetupTest:
		switch {
		case m.TestRunning():
			return [][2]string{{esc, "cancel the test"}}
		case m.TestOK():
			return [][2]string{{enter, "continue"}, {esc, "back"}}
		}
		return [][2]string{{k(ActSetupRetry), "test again"}, {k(ActSetupSaveAnyway), "continue anyway, without a working connection"}, {esc, "back and fix the details"}}
	case SetupTheme:
		return [][2]string{{k(ActDown) + " / " + k(ActUp), "preview a theme"}, {enter, "use it"}, {esc, "back (puts your theme back)"}}
	case SetupReading:
		return [][2]string{{k(ActDown) + " / " + k(ActUp), "move"}, {k(ActSetupToggle), "turn it on or off"}, {enter, "continue"}, {esc, "back"}}
	case SetupMCP:
		return [][2]string{{k(ActSetupToggle), "turn MCP access on or off"}, {enter, "save the account"}, {esc, "back"}}
	}
	if u.m.Saving() {
		return [][2]string{{"", "saving..."}}
	}
	return [][2]string{{k(ActSetupRetry) + " / " + enter, "try saving again"}, {esc, "back"}}
}

func (u *setupUI) layoutHints(gtx layout.Context, rows [][2]string) layout.Dimensions {
	env := &u.app.Env
	th := env.Th
	keyW := 0
	for _, r := range rows {
		keyW = max(keyW, env.Measure(gtx, r[0], th.FontSize, ui.BodyWeight).X)
	}
	keyW += gtx.Dp(12)
	kids := make([]layout.FlexChild, 0, len(rows))
	for _, r := range rows {
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints = layout.Constraints{Min: image.Pt(keyW, 0), Max: image.Pt(keyW, 1<<20)}
					return env.Body(gtx, r[0], th.Text4)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return wrapText(gtx, env, r[1], th.Text3) }),
			)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (u *setupUI) para(text string, red bool) layout.FlexChild {
	env := &u.app.Env
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		c := env.Th.Text3
		if red {
			c = env.Th.Red
		}
		return layout.Inset{Bottom: dp(gtx, gtx.Dp(8))}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return wrapText(gtx, env, text, c)
		})
	})
}

func (u *setupUI) small(text string) layout.FlexChild {
	env := &u.app.Env
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Bottom: dp(gtx, gtx.Dp(8))}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return wrapSmall(gtx, env, text, env.Th.Text4)
		})
	})
}

func (u *setupUI) layoutStep(gtx layout.Context) layout.Dimensions {
	var kids []layout.FlexChild
	switch u.m.Step() {
	case SetupWelcome:
		kids = u.welcome()
	case SetupProvider:
		kids = u.providerStep()
	case SetupCredentials:
		kids = u.credentials()
	case SetupTest:
		kids = u.testStep()
	case SetupTheme:
		kids = u.themeStep()
	case SetupReading:
		kids = u.readingStep()
	case SetupMCP:
		kids = u.mcpStep()
	default:
		kids = u.savingStep()
	}
	// Buttons sit at the bottom of the panel.
	buttons := u.buttons()
	kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: dp(gtx, gtx.Dp(6))}.Layout(gtx, buttons)
	}))
	g := gtx
	g.Constraints.Min = image.Point{}
	return layout.Flex{Axis: layout.Vertical}.Layout(g, kids...)
}

func (u *setupUI) buttons() layout.Widget {
	env := &u.app.Env
	m := u.m
	u.back.Label = "back"
	u.back.Disabled = m.Saving()
	u.primary.Disabled = false
	u.secondary.Label = ""
	switch m.Step() {
	case SetupWelcome:
		u.back.Label, u.primary.Label = "cancel", "start"
	case SetupProvider:
		u.primary.Label = "choose"
		if m.Mode() == SetupAdd {
			u.back.Label = "cancel"
		}
	case SetupCredentials:
		u.primary.Label = "test connection"
	case SetupTest:
		switch {
		case m.TestRunning():
			u.back.Label, u.primary.Label, u.primary.Disabled = "cancel test", "testing...", true
		case m.TestOK():
			u.primary.Label = "continue"
		default:
			u.primary.Label, u.secondary.Label = "test again", "continue anyway"
		}
	case SetupTheme:
		u.primary.Label = "use this theme"
	case SetupReading:
		u.primary.Label = "continue"
	case SetupMCP:
		u.primary.Label = "save account"
	default:
		u.primary.Label, u.primary.Disabled = "try again", m.Saving()
	}
	return func(gtx layout.Context) layout.Dimensions {
		kids := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.back.Layout(gtx, env) }),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				u.primary.Emphasis = true
				return u.primary.Layout(gtx, env)
			}),
		}
		if u.secondary.Label != "" {
			kids = append(kids, layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.secondary.Layout(gtx, env) }))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
	}
}

func (u *setupUI) welcome() []layout.FlexChild {
	return []layout.FlexChild{
		u.para("Welcome. This takes about a minute: pick your mail provider, enter your address and an app password, check the connection, and choose a look.", false),
		u.para("Your password is kept only in your operating system's keyring. It is never written to a file by this app.", false),
		u.para("This app reads mail over IMAP and sends only when you press the confirm button in a message you wrote. Nothing in setup sends mail.", false),
	}
}

// listRows runs a list of n rows with a cursor, scrolled to keep it in view.
func (u *setupUI) listRows(gtx layout.Context, n, cursor int, item func(gtx layout.Context, i int, active bool) layout.Dimensions) layout.Dimensions {
	for len(u.rows) < n {
		u.rows = append(u.rows, navItem{})
	}
	if u.scrollTo {
		u.scrollTo = false
		u.list.ScrollTo(max(0, cursor-max(1, u.list.Position.Count/2)))
	}
	return u.list.Layout(gtx, n, func(gtx layout.Context, i int) layout.Dimensions {
		return u.rows[i].Layout(gtx, &u.app.Env, i == cursor, false, func(gtx layout.Context) layout.Dimensions {
			return item(gtx, i, i == cursor)
		})
	})
}

func (u *setupUI) providerStep() []layout.FlexChild {
	env := &u.app.Env
	th := env.Th
	m := u.m
	ps := m.Presets()
	kids := []layout.FlexChild{
		u.para("Which provider is your mail with?", false),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			g := gtx
			g.Constraints.Max.Y = min(gtx.Constraints.Max.Y, len(ps)*(gtx.Sp(th.FontSize)*2+gtx.Dp(8))+gtx.Dp(8))
			d := u.listRows(g, len(ps), m.Cursor(), func(gtx layout.Context, i int, active bool) layout.Dimensions {
				p := ps[i]
				c := th.Text3
				label := p.Name
				if p.Unsupported {
					c, label = th.Text4, p.Name+"  (not supported)"
				}
				return env.Body(gtx, label, c)
			})
			for i := range ps {
				if u.rows[i].Clicked(gtx) {
					u.apply(gtx, m.SetCursor(i))
				}
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Dp(8)) }),
	}
	cur := ps[m.Cursor()]
	switch {
	case cur.Unsupported:
		kids = append(kids, u.para(cur.UnsupportedReason+" It cannot be chosen.", true))
	case m.Notice() != "":
		kids = append(kids, u.para(m.Notice(), true))
	}
	return kids
}

func (u *setupUI) credentials() []layout.FlexChild {
	env := &u.app.Env
	th := env.Th
	m := u.m
	p := m.Preset()
	field := func(caption string, f SetupField) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: dp(gtx, gtx.Dp(8))}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, caption, th.Text4) }),
					layout.Rigid(layout.Spacer{Height: 2}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.in[f].Layout(gtx, env) }),
				)
			})
		})
	}
	hostRow := func(hostCap string, host, port SetupField, tls *Checkbox) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: dp(gtx, gtx.Dp(8))}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.End}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, hostCap, th.Text4) }),
							layout.Rigid(layout.Spacer{Height: 2}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.in[host].Layout(gtx, env) }))
					}),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						w := gtx.Sp(th.Em(6))
						gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, "port", th.Text4) }),
							layout.Rigid(layout.Spacer{Height: 2}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.in[port].Layout(gtx, env) }))
					}),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						tls.Label = "starttls"
						return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return tls.Layout(gtx, env) })
					}),
				)
			})
		})
	}
	kids := []layout.FlexChild{u.para(p.Name, false)}
	if p.Help != "" {
		kids = append(kids, u.para(p.Help, false))
	}
	if p.HelpURL != "" {
		// Plain text: copy it into a browser. Setup never opens one.
		kids = append(kids, u.small("Help page (copy it into your browser): "+p.HelpURL))
	}
	kids = append(kids, field("email address", FieldEmail))
	if m.Custom() {
		kids = append(kids, hostRow("imap host (incoming)", FieldIMAPHost, FieldIMAPPort, &u.imapTLS),
			hostRow("smtp host (outgoing)", FieldSMTPHost, FieldSMTPPort, &u.smtpTLS))
	}
	kids = append(kids, field("app password", FieldPassword))
	if e := m.FormError(); e != "" {
		kids = append(kids, u.para(e, true))
	}
	return kids
}

func (u *setupUI) testStep() []layout.FlexChild {
	m := u.m
	kids := []layout.FlexChild{u.para("Checking the connection for "+m.Email()+". This only signs in; it sends nothing.", false)}
	switch {
	case m.TestRunning():
		kids = append(kids, u.para("testing... (Escape cancels)", false))
	case m.TestOK():
		kids = append(kids, u.para("Connection works. Press Enter to continue.", false))
	case m.TestFailed():
		kids = append(kids, u.para(m.TestMessage(), true),
			u.para("Fix the details with Escape, or test again. You can also continue without a working connection ("+
				keysFor(ActSetupSaveAnyway)+"): the account will be saved unverified and may not receive or send mail until the details are right.", false))
	}
	return kids
}

func (u *setupUI) themeStep() []layout.FlexChild {
	env := &u.app.Env
	th := env.Th
	m := u.m
	ts := m.Themes()
	// Rows: a heading before each group, then its themes.
	type row struct {
		head string
		idx  int
	}
	var rows []row
	cursorRow := 0
	for i, t := range ts {
		if i == 0 || ts[i-1].Dark != t.Dark {
			rows = append(rows, row{head: map[bool]string{true: "dark", false: "light"}[t.Dark], idx: -1})
		}
		if i == m.ThemeCursor() {
			cursorRow = len(rows)
		}
		rows = append(rows, row{idx: i})
	}
	kids := []layout.FlexChild{u.para("Pick a look. It changes as you move; Escape puts your theme back.", false)}
	if len(ts) == 0 {
		return append(kids, u.para("loading themes...", false))
	}
	return append(kids, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		d := u.listRows(gtx, len(rows), cursorRow, func(gtx layout.Context, i int, active bool) layout.Dimensions {
			r := rows[i]
			if r.idx < 0 {
				return ui.SectionHead(gtx, env, r.head)
			}
			t := ts[r.idx]
			label := t.Title
			if t.Title != t.Name {
				label += "  (" + t.Name + ")"
			}
			return env.Body(gtx, label, th.Text3)
		})
		for i, r := range rows {
			if r.idx >= 0 && i < len(u.rows) && u.rows[i].Clicked(gtx) {
				u.apply(gtx, m.SetCursor(r.idx))
			}
		}
		return d
	}))
}

func (u *setupUI) readingStep() []layout.FlexChild {
	env := &u.app.Env
	th := env.Th
	m := u.m
	c := m.Reading()
	rows := []struct {
		on          bool
		label, hint string
	}{{c.HTMLView, htmlViewLabel, htmlViewHint}, {c.RemotePictures, picturesLabel, picturesHint}}
	return []layout.FlexChild{
		u.para("How should mail open? You can change both later in the settings.", false),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			d := u.listRows(gtx, len(rows), m.ReadingCursor(), func(gtx layout.Context, i int, _ bool) layout.Dimensions {
				mark := "[ ] "
				if rows[i].on {
					mark = "[x] "
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Body(gtx, mark+rows[i].label, th.Text3) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return env.TextWrap(gtx, rows[i].hint, th.Em(0.8), ui.BodyWeight, th.Text4)
					}))
			})
			for i := range rows {
				if u.rows[i].Clicked(gtx) {
					m.ToggleReading(i)
					gtx.Execute(op.InvalidateCmd{})
				}
			}
			return d
		}),
	}
}

func (u *setupUI) mcpStep() []layout.FlexChild {
	env := &u.app.Env
	kids := []layout.FlexChild{
		u.para("MCP lets an AI assistant that you run on this computer work with your mail through a small local program (thundergopher-mcp).", false),
		u.para("If you turn it on, the assistant can read your inbox and save drafts for you to review. It can never send mail, delete it or move it: it has no such tool.", false),
		u.para("It is off unless you turn it on. You can change it later in the config file (docs/mcp.md).", false),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			u.mcpBox.Label = "allow MCP access to this account (" + keysFor(ActSetupToggle) + ")"
			return u.mcpBox.Layout(gtx, env)
		}),
	}
	return kids
}

func (u *setupUI) savingStep() []layout.FlexChild {
	m := u.m
	switch {
	case m.Saving():
		return []layout.FlexChild{u.para("Saving "+m.Email()+"...", false)}
	case m.SaveError() != "":
		return []layout.FlexChild{u.para("Not saved.", true), u.para(m.SaveError(), true)}
	}
	return []layout.FlexChild{u.para("Saving...", false)}
}
