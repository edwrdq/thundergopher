package screens

import (
	"fmt"
	"image"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/native/theme"
	"github.com/edwrdq/thundergopher/native/ui"
)

// acctButtons are the per-account buttons of the settings list.
type acctButtons struct{ use, edit, del, yes, no ui.Button }

// settingsState is the settings view: accounts list, add/edit form, theme.
type settingsState struct {
	app *App

	pOuter, pAccounts, pForm, pTheme ui.Panel
	scroll                           layout.List
	back                             ui.Button
	addWizard                        ui.Button // opens the setup wizard

	rows       []acctButtons
	confirmDel string // email awaiting delete confirmation
	deleting   bool
	delErr     string

	name, email, imapHost, imapPort, smtpHost, smtpPort, pw ui.Input
	imapTLS, smtpTLS                                        Checkbox
	editing                                                 string // email being edited; "" adds a new one
	formErr                                                 string
	saving                                                  bool
	save, cancel                                            ui.Button
	pwHint                                                  string
	pwGen                                                   int

	// Preferences: three switches (all default off) and the download folder.
	pPrefs     ui.Panel
	markRead   Checkbox
	htmlView   Checkbox
	pictures   Checkbox
	dlDir      ui.Input
	dlDefault  string // what an empty download folder means, from the backend
	prefsSaved bool   // the switches and dlDir hold the loaded settings

	picker       ui.Picker
	themeName    string
	infos        []theme.Info
	themeDir     string
	themesLoaded bool
	visible      bool
}

func (s *settingsState) init(a *App) {
	s.app = a
	s.back.Label = "back"
	s.addWizard.Label = "add account..."
	s.save.Label, s.cancel.Label = "save", "cancel"
	s.name.Placeholder = "personal"
	s.email.Placeholder = "you@example.com"
	s.pw.Password = true
	s.markRead.Label = "mark messages read when I open them"
	s.htmlView.Label = htmlViewLabel
	s.pictures.Label = picturesLabel
	s.dlDir.Placeholder = "default download folder"
	s.scroll.Axis = layout.Vertical
	s.resetForm()
}

// resetForm clears the form to the Proton Bridge defaults (AccountsSettings.tsx).
func (s *settingsState) resetForm() {
	s.name.SetText("")
	s.email.SetText("")
	s.imapHost.SetText("127.0.0.1")
	s.imapPort.SetText("1143")
	s.imapTLS.Checked = true
	s.smtpHost.SetText("127.0.0.1")
	s.smtpPort.SetText("1025")
	s.smtpTLS.Checked = true
	s.pw.SetText("")
	s.editing, s.formErr, s.pwHint = "", "", ""
	s.pwGen++
}

func (s *settingsState) inputs() []*ui.Input {
	return []*ui.Input{&s.name, &s.email, &s.imapHost, &s.imapPort, &s.smtpHost, &s.smtpPort, &s.pw}
}

func (s *settingsState) inputFocused(gtx layout.Context) bool {
	for _, in := range s.inputs() {
		if in.Focused(gtx) {
			return true
		}
	}
	return s.dlDir.Focused(gtx)
}

func (s *settingsState) widgetFocused(gtx layout.Context) bool {
	if s.back.Focused(gtx) || s.addWizard.Focused(gtx) || s.save.Focused(gtx) || s.cancel.Focused(gtx) || s.picker.Focused(gtx) ||
		s.imapTLS.Focused(gtx) || s.smtpTLS.Focused(gtx) ||
		s.markRead.Focused(gtx) || s.htmlView.Focused(gtx) || s.pictures.Focused(gtx) {
		return true
	}
	for i := range s.rows {
		r := &s.rows[i]
		if r.use.Focused(gtx) || r.edit.Focused(gtx) || r.del.Focused(gtx) || r.yes.Focused(gtx) || r.no.Focused(gtx) {
			return true
		}
	}
	return false
}

func (s *settingsState) startEdit(ac config.Account) {
	a := s.app
	s.resetForm()
	s.editing = ac.Email
	s.name.SetText(ac.Name)
	s.email.SetText(ac.Email)
	s.imapHost.SetText(ac.IMAPHost)
	s.imapPort.SetText(strconv.Itoa(ac.IMAPPort))
	s.imapTLS.Checked = ac.IMAPStartTLS
	s.smtpHost.SetText(ac.SMTPHost)
	if ac.SMTPPort != 0 {
		s.smtpPort.SetText(strconv.Itoa(ac.SMTPPort))
	} else {
		s.smtpPort.SetText("")
	}
	s.smtpTLS.Checked = ac.SMTPStartTLS
	s.pwHint = "leave blank to keep current password"
	gen := s.pwGen
	email := ac.Email
	go func() {
		has, err := a.be.HasPassword(email)
		a.post(func() {
			if gen != s.pwGen || err != nil {
				return
			}
			if !has {
				s.pwHint = "no saved password: enter one"
			}
		})
	}()
}

// submit saves the form on a goroutine. The password is read once here; a
// blank one keeps the existing password when editing (the backend rejects a
// blank one for a new account).
func (s *settingsState) submit() {
	a := s.app
	if s.saving {
		return
	}
	atoi := func(in *ui.Input) int {
		n, _ := strconv.Atoi(strings.TrimSpace(in.Text()))
		return n
	}
	acct := config.Account{
		Name:         strings.TrimSpace(s.name.Text()),
		Email:        strings.TrimSpace(s.email.Text()),
		IMAPHost:     strings.TrimSpace(s.imapHost.Text()),
		IMAPPort:     atoi(&s.imapPort),
		IMAPStartTLS: s.imapTLS.Checked,
		SMTPHost:     strings.TrimSpace(s.smtpHost.Text()),
		SMTPPort:     atoi(&s.smtpPort),
		SMTPStartTLS: s.smtpTLS.Checked,
	}
	pw := s.pw.Text()
	s.formErr = ""
	s.saving = true
	go func() {
		err := a.be.SaveAccount(acct, pw)
		a.be.Invalidate()
		a.post(func() {
			s.saving = false
			if err != nil {
				s.formErr = err.Error()
				return
			}
			s.resetForm()
			a.say("account saved: "+acct.Email, false)
			a.loadAccounts()
		})
	}()
}

func (s *settingsState) doDelete(email string) {
	a := s.app
	if s.deleting {
		return
	}
	s.delErr = ""
	s.deleting = true
	go func() {
		err := a.be.DeleteAccount(email)
		a.be.Invalidate()
		a.post(func() {
			s.deleting = false
			if err != nil {
				s.delErr = err.Error()
				return
			}
			s.confirmDel = ""
			if s.editing != "" && strings.EqualFold(s.editing, email) {
				s.resetForm()
			}
			if strings.EqualFold(a.active, email) {
				a.closeMessage()
				a.mails, a.items, a.unread = nil, nil, 0
			}
			a.say("deleted "+email, false)
			a.loadAccounts()
		})
	}()
}

// loadThemes lists the available themes on a goroutine (it reads the themes
// folder).
func (s *settingsState) loadThemes() {
	a := s.app
	go func() {
		infos, _ := theme.List()
		dir, _ := theme.Dir()
		a.post(func() {
			s.infos, s.themeDir, s.themesLoaded = infos, dir, true
			opts := make([]ui.PickerOption, 0, len(infos))
			for _, in := range infos {
				if in.Err == nil {
					opts = append(opts, ui.PickerOption{Value: in.Name, Label: in.Name})
				}
			}
			s.picker.Options = opts
		})
	}()
}

// pickTheme switches the theme live, keeps the watcher on it and saves the
// choice, all off the frame loop.
func (s *settingsState) pickTheme(name string) {
	a := s.app
	a.themeName = name
	if a.watcher != nil {
		a.watcher.SetName(name)
	}
	go func() {
		t, err := theme.LoadOrDefault(name)
		a.SetTheme(t, err)
	}()
	// Load, change, save: the other settings must survive.
	a.updateSettings(func(st *core.Settings) { st.Theme = name }, nil)
}

// The two switches of the HTML view, here and in the setup wizard.
const (
	htmlViewLabel = "open HTML mail in the HTML view"
	htmlViewHint  = "off by default: mail opens as plain text. H switches the open message either way"
	picturesLabel = "load pictures from the internet"
	picturesHint  = "off by default: loading them tells the sender that you opened the mail, when, and your IP address. " +
		"only in the HTML view, never in junk. pictures the mail hides are left out, but not every tracking picture can be told apart"
)

// prefSwitch is a switch of the preferences and the setting it is for.
type prefSwitch struct {
	box     *Checkbox
	setting func(*core.Settings) *bool
	hint    string
}

func (s *settingsState) switches() []prefSwitch {
	return []prefSwitch{
		{&s.markRead, func(st *core.Settings) *bool { return &st.MarkReadOnOpen }, "off by default: opening a message leaves it unread"},
		{&s.htmlView, func(st *core.Settings) *bool { return &st.HTMLView }, htmlViewHint},
		{&s.pictures, func(st *core.Settings) *bool { return &st.RemotePictures }, picturesHint},
	}
}

// syncPrefs copies the loaded settings into the preference widgets.
func (s *settingsState) syncPrefs() {
	a := s.app
	for _, sw := range s.switches() {
		sw.box.Checked = *sw.setting(&a.settings)
	}
	s.dlDir.SetText(a.settings.DownloadDir)
	s.prefsSaved = true
}

// loadDownloadDefault asks the backend what the default download folder is
// (it may look at the file system, so not on the frame goroutine).
func (s *settingsState) loadDownloadDefault() {
	a := s.app
	go func() {
		dir, err := a.be.DownloadDir()
		a.post(func() {
			if err == nil {
				s.dlDefault = dir
				s.dlDir.Placeholder = dir
			}
		})
	}()
}

// saveDownloadDir stores the typed folder (empty = the default). It must be
// an absolute path.
func (s *settingsState) saveDownloadDir() {
	a := s.app
	dir := strings.TrimSpace(s.dlDir.Text())
	if dir != "" && !filepath.IsAbs(dir) {
		a.say("E: the download folder must be an absolute path (or empty for the default)", true)
		return
	}
	a.updateSettings(func(st *core.Settings) { st.DownloadDir = dir }, nil)
	a.say("download folder saved", false)
	s.loadDownloadDefault()
}

// ---- layout ----

func (a *App) layoutSettings(gtx layout.Context) {
	env := &a.Env
	th := env.Th
	s := &a.set
	if !s.visible {
		s.visible = true
		s.loadThemes()
		s.loadDownloadDefault()
		if a.settingsLoaded {
			s.syncPrefs()
		}
	}
	for len(s.rows) < len(a.accounts) {
		var r acctButtons
		r.use.Label, r.edit.Label, r.del.Label, r.yes.Label, r.no.Label = "use", "edit", "delete", "yes", "no"
		s.rows = append(s.rows, r)
	}
	s.picker.Value = a.themeName

	s.pOuter.Label = "settings"
	s.pOuter.Focused = a.panelFocused(gtx, areaReader)
	s.pOuter.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		sections := []layout.Widget{s.layoutBack, s.layoutAccounts, s.layoutForm, s.layoutTheme, s.layoutPrefs}
		g := gtx
		g.Constraints.Min = g.Constraints.Max
		return s.scroll.Layout(g, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
			top := gtx.Dp(th.Gap) * 3 / 2
			if i == 0 {
				top = gtx.Sp(th.Em(0.75)) // padding-top: 0.75em for the label overhang
			}
			return layout.Inset{Top: dp(gtx, top)}.Layout(gtx, sections[i])
		})
	})

	// Events.
	if s.back.Clicked(gtx) {
		a.view = viewMail
	}
	if s.addWizard.Clicked(gtx) {
		a.startSetup(SetupAdd)
	}
	for _, in := range s.inputs() {
		in.Changed()
		if in.Submitted() {
			s.submit()
		}
	}
	if s.save.Clicked(gtx) {
		s.submit()
	}
	if s.cancel.Clicked(gtx) {
		s.resetForm()
	}
	if name, ok := s.picker.Changed(); ok {
		s.pickTheme(name)
	}
	s.dlDir.Changed()
	if s.dlDir.Submitted() {
		s.saveDownloadDir()
	}
	for _, sw := range s.switches() {
		want := sw.box.Checked
		if !s.prefsSaved || want == *sw.setting(&a.settings) {
			continue
		}
		*sw.setting(&a.settings) = want // used at once; undone if saving fails
		if !a.settings.RemotePictures {
			a.stopPictures()
		}
		a.updateSettings(func(st *core.Settings) { *sw.setting(st) = want }, func() {
			*sw.setting(&a.settings) = !want
			sw.box.Checked = !want
		})
	}
	for i := range a.accounts {
		if i >= len(s.rows) {
			break
		}
		r, ac := &s.rows[i], a.accounts[i]
		if r.use.Clicked(gtx) {
			a.switchAccount(ac.Email)
			a.view = viewSettings
		}
		if r.edit.Clicked(gtx) {
			s.startEdit(ac)
		}
		if r.del.Clicked(gtx) {
			s.confirmDel, s.delErr = ac.Email, ""
		}
		if r.yes.Clicked(gtx) {
			s.doDelete(ac.Email)
		}
		if r.no.Clicked(gtx) {
			s.confirmDel = ""
		}
	}
}

func (s *settingsState) layoutBack(gtx layout.Context) layout.Dimensions {
	env := &s.app.Env
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return s.back.Layout(gtx, env) }),
		layout.Rigid(layout.Spacer{Width: 8}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.Text(gtx, "esc", env.Th.FsSM, ui.BodyWeight, env.Th.Text4)
		}),
	)
}

func (s *settingsState) layoutAccounts(gtx layout.Context) layout.Dimensions {
	a := s.app
	env := &a.Env
	th := env.Th
	s.pAccounts.Label = "accounts"
	return s.pAccounts.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		kids := make([]layout.FlexChild, 0, len(a.accounts)+2)
		if len(a.accounts) == 0 {
			kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return wrapText(gtx, env, "no accounts yet · add one with the wizard or the form below", th.Text4)
			}))
		}
		for i := range a.accounts {
			i := i
			kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return s.layoutAccountRow(gtx, i) }))
		}
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: dp(gtx, gtx.Dp(6)), Left: dp(gtx, gtx.Dp(8))}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return s.addWizard.Layout(gtx, env) }),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return env.Text(gtx, keysFor(ActAddAccount), th.FsSM, ui.BodyWeight, th.Text4)
					}))
			})
		}))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
}

func (s *settingsState) layoutAccountRow(gtx layout.Context, i int) layout.Dimensions {
	a := s.app
	env := &a.Env
	th := env.Th
	ac := a.accounts[i]
	r := &s.rows[i]
	active := !a.all && a.activeIndex() == i
	W := gtx.Constraints.Max.X
	px, py := gtx.Dp(8), gtx.Dp(6)
	name := ac.Name
	if name == "" {
		name = ac.Email
	}
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(max(0, W-2*px), 1<<20)}
	rec := op.Record(gtx.Ops)
	d := layout.Flex{Axis: layout.Vertical}.Layout(g,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return ui.Swatch(gtx, env, i, th.FontSize) }),
								layout.Rigid(layout.Spacer{Width: dp(gtx, env.Ch(gtx, th.FontSize, ui.BodyWeight))}.Layout),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									t := name
									if active {
										t += " (active)"
									}
									return env.Body(gtx, t, th.Text3)
								}),
							)
						}),
						layout.Rigid(layout.Spacer{Height: 2}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return env.Text(gtx, fmt.Sprintf("%s · %s:%d", ac.Email, ac.IMAPHost, ac.IMAPPort),
								th.Em(0.8), ui.BodyWeight, th.Text4)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Width: dp(gtx, gtx.Dp(th.Gap))}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					r.use.Disabled = active
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return r.use.Layout(gtx, env) }),
						layout.Rigid(layout.Spacer{Width: 6}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return r.edit.Layout(gtx, env) }),
						layout.Rigid(layout.Spacer{Width: 6}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return r.del.Layout(gtx, env) }),
					)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !strings.EqualFold(s.confirmDel, ac.Email) {
				return layout.Dimensions{}
			}
			r.yes.Disabled, r.no.Disabled = s.deleting, s.deleting
			r.yes.Label = "yes"
			if s.deleting {
				r.yes.Label = "deleting..."
			}
			return layout.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return wrapText(gtx, env, "delete "+ac.Email+"? this removes the saved password too.", th.Text3)
							}),
							layout.Rigid(layout.Spacer{Width: 8}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return r.yes.Layout(gtx, env) }),
							layout.Rigid(layout.Spacer{Width: 6}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return r.no.Layout(gtx, env) }),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if s.delErr == "" {
							return layout.Dimensions{}
						}
						return wrapText(gtx, env, s.delErr, th.Red)
					}),
				)
			})
		}),
	)
	call := rec.Stop()
	size := image.Pt(W, d.Size.Y+2*py)
	if active {
		ui.FillRect(gtx, image.Rectangle{Max: size}, th.Active)
	}
	off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: size}
}

// field is `.field`: a FsSM Text4 caption over a widget, 2px apart.
func (s *settingsState) field(gtx layout.Context, caption string, w layout.Widget) layout.Dimensions {
	env := &s.app.Env
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return env.Small(gtx, caption, env.Th.Text4) }),
		layout.Rigid(layout.Spacer{Height: 2}.Layout),
		layout.Rigid(w),
	)
}

// readonlyBox is the email of an account being edited: not editable, Text4.
func readonlyBox(gtx layout.Context, env *ui.Env, text string) layout.Dimensions {
	th := env.Th
	line := gtx.Dp(1)
	px, py := gtx.Dp(6), gtx.Dp(4)
	W := gtx.Constraints.Max.X
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(max(0, W-2*(px+line)), 1<<20)}
	rec := op.Record(gtx.Ops)
	d := env.Body(g, text, th.Text4)
	call := rec.Stop()
	size := image.Pt(W, d.Size.Y+2*(py+line))
	ui.StrokeRect(gtx, image.Rectangle{Max: size}, line, th.Border)
	off := op.Offset(image.Pt(px+line, py+line)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: size}
}

func (s *settingsState) layoutForm(gtx layout.Context) layout.Dimensions {
	a := s.app
	env := &a.Env
	th := env.Th
	s.pForm.Label = "add account"
	if s.editing != "" {
		s.pForm.Label = "edit: " + s.editing
	}
	s.pw.Placeholder = s.pwHint
	vspace := func(gtx layout.Context) layout.Dimensions { return vgap(gtx, gtx.Dp(10)) }

	// host | port (6em) | starttls, bottom aligned.
	hostRow := func(hostCap string, host, port *ui.Input, tls *Checkbox) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.End}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return s.field(gtx, hostCap, func(gtx layout.Context) layout.Dimensions { return host.Layout(gtx, env) })
				}),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := gtx.Sp(th.Em(6))
					gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
					return s.field(gtx, "port", func(gtx layout.Context) layout.Dimensions { return port.Layout(gtx, env) })
				}),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					tls.Label = "starttls"
					return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return tls.Layout(gtx, env) })
				}),
			)
		}
	}

	return s.pForm.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		kids := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.field(gtx, "name", func(gtx layout.Context) layout.Dimensions { return s.name.Layout(gtx, env) })
			}),
			layout.Rigid(vspace),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.field(gtx, "email", func(gtx layout.Context) layout.Dimensions {
					if s.editing != "" {
						return readonlyBox(gtx, env, s.editing)
					}
					return s.email.Layout(gtx, env)
				})
			}),
			layout.Rigid(vspace),
			layout.Rigid(hostRow("imap host", &s.imapHost, &s.imapPort, &s.imapTLS)),
			layout.Rigid(vspace),
			layout.Rigid(hostRow("smtp host", &s.smtpHost, &s.smtpPort, &s.smtpTLS)),
			layout.Rigid(vspace),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.field(gtx, "password", func(gtx layout.Context) layout.Dimensions { return s.pw.Layout(gtx, env) })
			}),
		}
		if s.formErr != "" {
			kids = append(kids, layout.Rigid(vspace), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return wrapText(gtx, env, s.formErr, th.Red)
			}))
		}
		kids = append(kids, layout.Rigid(vspace), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			s.save.Label = "save"
			if s.saving {
				s.save.Label = "saving..."
			}
			s.save.Disabled = s.saving
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return s.save.Layout(gtx, env) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if s.editing == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return s.cancel.Layout(gtx, env) })
				}),
			)
		}))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
}

func (s *settingsState) layoutTheme(gtx layout.Context) layout.Dimensions {
	a := s.app
	env := &a.Env
	th := env.Th
	s.pTheme.Label = "theme"
	return s.pTheme.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		kids := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.field(gtx, "colour theme", func(gtx layout.Context) layout.Dimensions { return s.picker.Layout(gtx, env) })
			}),
		}
		if s.themeDir != "" {
			kids = append(kids, layout.Rigid(layout.Spacer{Height: 6}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return env.TextWrap(gtx, "your themes: "+s.themeDir+"/*.json", th.Em(0.8), ui.BodyWeight, th.Text4)
			}))
		}
		if p := a.themeErr.Load(); p != nil {
			kids = append(kids, layout.Rigid(layout.Spacer{Height: 6}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return wrapSmall(gtx, env, "theme error: "+*p, th.Red)
			}))
		}
		for _, in := range s.infos {
			if in.Err == nil {
				continue
			}
			msg := in.Name + ": " + in.Err.Error()
			kids = append(kids, layout.Rigid(layout.Spacer{Height: 4}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return wrapSmall(gtx, env, msg, th.Red)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
}

func (s *settingsState) layoutPrefs(gtx layout.Context) layout.Dimensions {
	a := s.app
	env := &a.Env
	th := env.Th
	s.pPrefs.Label = "reading and saving"
	return s.pPrefs.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		var kids []layout.FlexChild
		for _, sw := range s.switches() {
			kids = append(kids,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return sw.box.Layout(gtx, env) }),
				layout.Rigid(layout.Spacer{Height: 2}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return env.TextWrap(gtx, sw.hint, th.Em(0.8), ui.BodyWeight, th.Text4)
				}),
				layout.Rigid(layout.Spacer{Height: 10}.Layout))
		}
		kids = append(kids,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.field(gtx, "download folder (enter saves; empty = default)", func(gtx layout.Context) layout.Dimensions {
					return s.dlDir.Layout(gtx, env)
				})
			}),
			layout.Rigid(layout.Spacer{Height: 4}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if s.dlDefault == "" {
					return layout.Dimensions{}
				}
				return env.TextWrap(gtx, "saving to: "+s.dlDefault, th.Em(0.8), ui.BodyWeight, th.Text4)
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
}
