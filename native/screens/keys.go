package screens

import (
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
)

// area is a panel that can hold the keyboard focus look.
type area uint8

const (
	areaMail area = iota
	areaFolders
	areaReader
	areaSearch
)

// panelFocused says whether panel ar is the one the keyboard drives: the
// search panel while its input has focus, the reader panel while a compose or
// settings field has focus, otherwise the panel last clicked (the mail list
// by default).
func (a *App) panelFocused(gtx layout.Context, ar area) bool {
	switch {
	case a.search.Focused(gtx):
		return ar == areaSearch
	case a.typing(gtx):
		return ar == areaReader
	}
	return a.focus == ar
}

// ---- which keys are live ----

// actionActive says whether act does anything in the current state.
//
//   - With the help overlay open only help and close work.
//   - While composing the list keys stay off: j/k and Enter must not move or
//     open anything behind the draft, and "/" must not pull focus out of it.
//     Navigation that leaves compose (gt, gT, gs, c, r) still works, through
//     the discard guard.
func (a *App) actionActive(act Action) bool {
	if a.help {
		return act == ActHelp || act == ActClose
	}
	if a.view == viewSetup {
		// The wizard has its own small set; the mail keys stay off.
		switch act {
		case ActDown, ActUp, ActOpen, ActClose, ActHelp, ActSetupToggle, ActSetupRetry, ActSetupSaveAnyway:
			return true
		}
		return false
	}
	switch act {
	case ActSetupToggle, ActSetupRetry, ActSetupSaveAnyway:
		return false // wizard keys
	}
	// A question or the move picker on screen: only yes (a question only),
	// no and help work, so nothing moves behind it.
	switch {
	case a.pending != nil:
		return act == ActHelp || act == ActClose || act == ActConfirm
	case a.move != nil:
		return act == ActHelp || act == ActClose
	case act == ActConfirm:
		return false
	}
	// Saving the draft works only while one is open.
	if act == ActSaveDraft {
		return a.composeActive()
	}
	// The mail actions work on the mail view only: not under settings or a
	// draft.
	if isMailKey(act) && (a.view != viewMail || a.composeActive()) {
		return false
	}
	if a.composeActive() {
		switch act {
		case ActDown, ActUp, ActFirst, ActLast, ActOpen, ActSearch, ActHalfDown, ActHalfUp, ActOpenHTML, ActViewHTML:
			return false
		}
	}
	return true
}

// activeBinds are the binds that can fire now. enterOK is false while a
// widget that handles Enter itself (a button, a picker) has focus.
func (a *App) activeBinds(enterOK bool) []Bind {
	var out []Bind
	for _, b := range binds() {
		if !a.actionActive(b.Action) {
			continue
		}
		if !enterOK && b.Keys == "Enter" {
			continue
		}
		out = append(out, b)
	}
	return out
}

// handleKeys is the one place the global keys are read. It runs at the top of
// the frame, before any widget asks for events, with filters that do not name
// a focus tag, so it works when the list or nothing has focus. A key.Event is
// consumed by the first Event call whose filter matches it, so what this asks
// for must not collide with a focused widget:
//
//   - while typing, only Escape is requested: the editor keeps Enter and
//     the letters (letters arrive as edit events, not as these key events);
//   - Enter is requested only when no button, picker or checkbox has focus;
//   - Escape is not requested while the theme picker is open, so it can close.
//
// The filters are built from binds() (the active ones), and each key press is
// matched against it by dispatchKey. Nothing here can send mail: no action
// reaches the send path (see compose_confirm.go).
func (a *App) handleKeys(gtx layout.Context) {
	a.draftTick(gtx) // the autosave of an open draft; stores only, never sends
	typing := a.typing(gtx)
	var filters []event.Filter
	if typing && a.composeActive() && !a.help {
		// ctrl-s saves the draft even from inside a field.
		filters = append(filters, key.Filter{Name: "S", Required: key.ModCtrl})
	}
	if !typing {
		seen := map[key.Filter]bool{}
		for _, b := range a.activeBinds(!a.otherFocus(gtx)) {
			for _, k := range splitKeys(b.Keys) {
				if k == "Escape" {
					continue
				}
				name, mods := gioKey(k)
				f := key.Filter{Name: name, Required: mods}
				if mods&key.ModCtrl == 0 {
					f.Optional = key.ModShift &^ mods
				}
				if !seen[f] {
					seen[f] = true
					filters = append(filters, f)
				}
				if k == "?" { // Shift+/ on platforms that name the key by its base
					g := key.Filter{Name: "/", Required: key.ModShift}
					if !seen[g] {
						seen[g] = true
						filters = append(filters, g)
					}
				}
			}
		}
	}
	pickerOpen := (a.view == viewSettings && a.set.picker.Open() || a.move != nil && a.move.picker.Focused(gtx)) && !a.help
	if !pickerOpen && !(a.composeActive() && a.compose.ownsEscape() && !a.help) {
		filters = append(filters, key.Filter{Name: key.NameEscape})
	}
	if len(filters) == 0 {
		return
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		if k := keyName(ke.Name, ke.Modifiers); k != "" {
			a.dispatchKey(gtx, k)
		}
	}
}

func splitKeys(keys string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(keys); i++ {
		if i == len(keys) || keys[i] == ' ' {
			if i > start {
				out = append(out, keys[start:i])
			}
			start = i + 1
		}
	}
	return out
}

// dispatchKey applies one key press (keyName's form) to the keymap. Keys never
// fire while an input has focus (INSERT mode), except Escape.
func (a *App) dispatchKey(gtx layout.Context, k string) {
	if a.typing(gtx) {
		a.km.reset()
		switch k {
		case "Escape":
			a.run(gtx, ActClose)
		case "C-s":
			a.run(gtx, ActSaveDraft)
		}
		return
	}
	b, r := a.km.feed(k, a.Now(), a.activeBinds(!a.otherFocus(gtx)))
	if r == matchDone {
		a.run(gtx, b.Action)
	}
}

// run performs an action, if it is live in the current state. None of them
// sends mail: compose and reply only open the compose view.
func (a *App) run(gtx layout.Context, act Action) {
	if !a.actionActive(act) {
		return
	}
	if a.view == viewSetup && act != ActClose && act != ActHelp {
		a.runSetup(gtx, act)
		return
	}
	n := len(a.items)
	switch act {
	case ActDown:
		a.list.HandleKey("J", n)
		a.pollList()
	case ActUp:
		a.list.HandleKey("K", n)
		a.pollList()
	case ActFirst:
		a.list.HandleKey(key.NameHome, n)
		a.pollList()
	case ActLast:
		a.list.HandleKey(key.NameEnd, n)
		a.pollList()
	case ActOpen:
		a.list.HandleKey(key.NameReturn, n)
		a.pollList()
	case ActSearch:
		a.search.Focus(gtx)
	case ActHalfDown:
		a.scrollReader(0.5)
	case ActHalfUp:
		a.scrollReader(-0.5)
	case ActLoadRemote:
		// The native reader never loads remote content: this key only says so. It fetches nothing.
		a.say("remote content is never loaded here", false)
	case ActHelp:
		a.help = !a.help
	case ActClose:
		a.closeKey(gtx)
	case ActNextAccount:
		a.cycleAccount(1)
	case ActPrevAccount:
		a.cycleAccount(-1)
	case ActSettings:
		a.guarded(func() {
			if a.view == viewSettings {
				a.view = viewMail
			} else {
				a.view = viewSettings
			}
		})
	case ActCompose:
		a.openCompose(nil)
	case ActReply:
		a.replyToOpen()
	case ActReplyAll:
		a.openReply(replyAll)
	case ActForward:
		a.openReply(replyForward)
	case ActSaveDraft:
		a.saveDraftKey()
	case ActOpenHTML:
		a.openHTML()
	case ActViewHTML:
		a.toggleHTML()
	case ActAddAccount:
		a.guarded(func() { a.startSetup(SetupAdd) })
	default:
		a.runMailAction(gtx, act)
	}
}

// closeKey is Escape: close help; else leave a field (clearing the search if
// it was the search field); else close compose (asking before it discards a
// draft), cancel a pending open-link confirm, close settings, or clear the
// search results.
func (a *App) closeKey(gtx layout.Context) {
	switch {
	case a.help:
		a.help = false
	case a.pending != nil || a.move != nil:
		gtx.Execute(key.FocusCmd{Tag: nil})
		a.cancelPending()
	case a.view == viewSetup:
		a.setupEvent(gtx, EvBack)
	case a.typing(gtx):
		wasSearch := a.search.Focused(gtx)
		gtx.Execute(key.FocusCmd{Tag: nil})
		a.focus = areaMail
		if wasSearch {
			a.clearSearch()
		}
	case a.view == viewCompose:
		a.composeEscape()
	case a.reader.confirmURL != "":
		a.cancelLink()
	case a.view == viewSettings:
		a.view = viewMail
	case a.query != "":
		a.clearSearch()
	}
}

// cycleAccount is gt / gT (App.tsx cycleAccount). The cycle covers the
// accounts only: "all accounts" is not a stop, matching the web app, which has
// no such mode. From all-accounts, gt goes to the first account and gT to the
// last.
func (a *App) cycleAccount(dir int) {
	n := len(a.accounts)
	switch {
	case n == 0:
		a.say("E: no accounts (gs opens settings)", true)
		return
	case n == 1:
		a.say("E: only one account ("+a.accounts[0].Email+")", true)
		return
	}
	i := a.activeIndex()
	switch {
	case a.all && dir > 0:
		i = 0
	case a.all:
		i = n - 1
	case i < 0:
		i = 0
	default:
		i = (i + dir + n) % n
	}
	a.switchAccount(a.accounts[i].Email)
}

// scrollReader scrolls the open message by frac of a panel (negative: up).
// Nothing happens without an open message
// or while another view is shown.
func (a *App) scrollReader(frac float32) {
	if v := &a.reader.html; v.shown() && a.view == viewMail {
		v.top += int(frac * float32(v.height)) // bounded when it is drawn
		return
	}
	if a.msg == nil || a.view != viewMail || len(a.msg.blocks) == 0 {
		return
	}
	p := a.reader.list.Position
	if p.Length <= 0 || a.readerH <= 0 {
		return
	}
	avg := float32(p.Length) / float32(len(a.msg.blocks))
	a.reader.list.ScrollBy(frac * float32(a.readerH) / avg)
}
