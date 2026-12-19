package screens

import (
	"fmt"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/theme"
	"github.com/edwrdq/thundergopher/native/ui"
)

type view uint8

const (
	viewMail view = iota
	viewSettings
	viewCompose
)

// statusTTL is how long a status message stays (App.tsx: 4 s).
const statusTTL = 4 * time.Second

// selection identifies the open message: account plus UID.
type selection struct {
	acct string
	uid  uint32
	ok   bool
}

// App is the whole native UI. Everything except post, SetTheme and the
// exported setters is called from the frame goroutine only.
type App struct {
	be Backend
	// Now is the clock; tests and demos can replace it.
	Now func() time.Time

	// Env.Th is refreshed from the theme pointer at the start of each frame.
	Env      ui.Env
	th       atomic.Pointer[theme.Theme]
	themeErr atomic.Pointer[string]
	watcher  *theme.Watcher
	// themeName is the file name of the chosen theme (the picker value).
	themeName string

	invalidate atomic.Pointer[func()]
	qmu        sync.Mutex
	queue      []func()

	// Accounts and what is shown.
	accounts       []config.Account
	accountsLoaded bool
	accountsErr    string
	acctGen        int
	active         string // email of the active account
	all            bool   // all-accounts mode
	query          string // committed search; "" means the inbox

	// The list.
	mails    []mail.Summary
	items    []Item
	unread   int
	loading  bool
	listErr  string
	listGen  int
	listOwn  string
	partial  string
	listData time.Time // Now() when items were built (date buckets)

	// The reader.
	sel     selection
	opening bool
	openGen int
	msgErr  string
	msg     *messageView

	view view

	// Compose. compose is non-nil exactly while view == viewCompose.
	compose *composeState
	// sender is what the confirm step sends through (see compose_confirm.go).
	sender core.Sender
	// sentTo are the addresses sent to this session (autofill contacts).
	sentTo []string
	// sentNote is the "sent to ..." status segment, shown until sentUntil.
	sentNote  string
	sentUntil time.Time
	// quit closes the window (after a discarded draft blocked a close).
	quit func()

	status      string
	statusErr   bool
	statusUntil time.Time

	// Widgets.
	pSearch, pFolders, pMail, pReader ui.Panel
	search                            ui.Input
	list                              ui.List
	navInbox, navAll, navSettings     navItem
	navAccts                          []navItem
	openSettingsBtn                   ui.Button
	reader                            readerState
	set                               settingsState
}

// New builds the app. The theme is applied with SetTheme (before the first
// frame) and kept live by SetWatcher.
func New(be Backend) *App {
	a := &App{be: be, Now: time.Now}
	a.search.Placeholder = "search messages... (/)"
	a.list.Selectable = func(i int) bool { return i >= 0 && i < len(a.items) && !a.items[i].Divider }
	a.list.Cursor = -1
	a.openSettingsBtn.Label = "open settings"
	a.set.init(a)
	return a
}

// SetSender sets what the compose confirm step sends through. Without one,
// a send fails with the generic message.
func (a *App) SetSender(s core.Sender) { a.sender = s }

// SetInvalidate sets the function that wakes the window (window.Invalidate).
func (a *App) SetInvalidate(f func()) { a.invalidate.Store(&f) }

// SetThemeName records which theme is in use (shown in the settings picker
// and the status line).
func (a *App) SetThemeName(name string) { a.themeName = name }

// SetWatcher gives the app the theme watcher, so picking a theme in the
// settings switches it live.
func (a *App) SetWatcher(w *theme.Watcher) { a.watcher = w }

// SetTheme stores the theme (and its load error, shown in the status line) and
// wakes the window. Safe from any goroutine; it is the watcher callback.
func (a *App) SetTheme(t *theme.Theme, err error) {
	if t == nil {
		t = theme.Default()
	}
	a.th.Store(t)
	if err != nil {
		s := err.Error()
		a.themeErr.Store(&s)
	} else {
		a.themeErr.Store(nil)
	}
	a.wake()
}

func (a *App) wake() {
	if f := a.invalidate.Load(); f != nil {
		(*f)()
	}
}

// post queues fn to run on the frame goroutine at the start of the next frame
// and wakes the window. Safe from any goroutine.
func (a *App) post(fn func()) {
	a.qmu.Lock()
	a.queue = append(a.queue, fn)
	a.qmu.Unlock()
	a.wake()
}

// drain runs the queued results. Called at the start of every frame.
func (a *App) drain() {
	a.qmu.Lock()
	q := a.queue
	a.queue = nil
	a.qmu.Unlock()
	for _, fn := range q {
		fn()
	}
}

// Start kicks off the first accounts load.
func (a *App) Start() { a.loadAccounts() }

func (a *App) say(text string, isErr bool) {
	a.status, a.statusErr = text, isErr
	a.statusUntil = a.Now().Add(statusTTL)
}

// ---- accounts ----

func (a *App) loadAccounts() {
	a.acctGen++
	gen := a.acctGen
	go func() {
		accts, err := a.be.Accounts()
		a.post(func() { a.applyAccounts(gen, accts, err) })
	}()
}

func (a *App) applyAccounts(gen int, accts []config.Account, err error) {
	if gen != a.acctGen {
		return
	}
	a.accountsLoaded = true
	if err != nil {
		a.accountsErr = err.Error()
		return
	}
	a.accountsErr = ""
	a.accounts = accts
	if core.AcctIndex(a.accounts, a.active) < 0 {
		old := a.active
		a.active = ""
		if len(a.accounts) > 0 {
			a.active = a.accounts[0].Email
		}
		if old != "" {
			a.closeMessage()
			a.mails, a.items, a.unread = nil, nil, 0
		}
	}
	if len(a.accounts) == 0 {
		a.all = false
	}
	a.reloadList()
}

func (a *App) activeIndex() int { return core.AcctIndex(a.accounts, a.active) }

// switchAccount makes email the active account (leaving all-accounts mode).
func (a *App) switchAccount(email string) {
	if !a.guard(func() { a.switchAccount(email) }) {
		return
	}
	a.view = viewMail
	if !a.all && config.Normalize(email) == config.Normalize(a.active) {
		return
	}
	a.active, a.all = email, false
	a.closeMessage()
	a.reloadList()
	a.say(fmt.Sprintf("switched to %s [%d/%d]", email, a.activeIndex()+1, len(a.accounts)), false)
}

// selectAll shows the combined inbox of every account.
func (a *App) selectAll() {
	if !a.guard(a.selectAll) {
		return
	}
	a.view = viewMail
	if a.all || len(a.accounts) == 0 {
		return
	}
	a.all = true
	a.setQuery("")
	a.closeMessage()
	a.reloadList()
}

// ---- list ----

func (a *App) setQuery(q string) {
	a.query = q
	if a.search.Text() != q {
		a.search.SetText(q)
	}
}

func (a *App) ownerKey() string {
	if a.all {
		return "*all"
	}
	return "acct:" + config.Normalize(a.active)
}

// reloadList fetches the inbox, the search results or the combined inbox, on
// a goroutine. Only the newest request may land (listGen).
func (a *App) reloadList() {
	a.listGen++
	gen := a.listGen
	a.listErr, a.partial = "", ""
	if own := a.ownerKey(); a.listOwn != own {
		a.listOwn = own
		a.mails, a.items, a.unread = nil, nil, 0
		a.list.SetCursor(-1)
	}
	if !a.all && a.active == "" {
		a.loading = false
		a.mails, a.items, a.unread = nil, nil, 0
		return
	}
	a.loading = true
	all, email, q := a.all, a.active, a.query
	go func() {
		var m []mail.Summary
		var err error
		switch {
		case all:
			m, err = a.be.InboxAll()
		case q != "":
			m, err = a.be.Search(email, q)
		default:
			m, err = a.be.Inbox(email)
		}
		a.post(func() { a.applyList(gen, m, err) })
	}()
}

func (a *App) applyList(gen int, m []mail.Summary, err error) {
	if gen != a.listGen {
		return // a newer request exists; this answer is stale
	}
	a.loading = false
	a.mails = m
	if err != nil {
		if len(m) == 0 {
			a.listErr = err.Error()
		} else {
			a.partial = err.Error()
			a.say("some accounts failed: "+firstLine(err.Error()), true)
		}
	}
	a.rebuildItems()
	a.list.SetCursor(a.firstRow())
}

func (a *App) rebuildItems() {
	now := a.Now()
	a.items = WithDividers(a.mails, now)
	a.unread = 0
	for _, m := range a.mails {
		if m.Unread {
			a.unread++
		}
	}
	a.listData = now
}

func (a *App) firstRow() int {
	for i, it := range a.items {
		if !it.Divider {
			return i
		}
	}
	return -1
}

// cursorMail is the position (0-based) of the cursor among the mails, or -1.
func (a *App) cursorMail() int {
	c := a.list.Cursor
	if c < 0 || c >= len(a.items) || a.items[c].Divider {
		return -1
	}
	return a.items[c].Index
}

// ---- reader ----

func (a *App) closeMessage() {
	a.openGen++
	a.sel, a.msg, a.opening, a.msgErr = selection{}, nil, false, ""
}

// summaryAccount is the account a summary belongs to.
func (a *App) summaryAccount(m mail.Summary) string {
	if m.Account != "" {
		return m.Account
	}
	return a.active
}

// openItem opens the message under list item idx. Core's Open peeks, so
// nothing is marked read.
func (a *App) openItem(idx int) {
	if idx < 0 || idx >= len(a.items) || a.items[idx].Divider {
		return
	}
	if !a.guard(func() { a.openItem(idx) }) {
		return
	}
	m := a.mails[a.items[idx].Index]
	a.view = viewMail
	acct := a.summaryAccount(m)
	a.sel = selection{acct: acct, uid: m.UID, ok: true}
	a.msg, a.msgErr, a.opening = nil, "", true
	a.openGen++
	gen := a.openGen
	uid := m.UID
	go func() {
		msg, err := a.be.Open(acct, uid)
		var mv *messageView
		if err == nil && msg != nil {
			mv = newMessageView(msg)
		}
		a.post(func() { a.applyOpen(gen, mv, err) })
	}()
}

func (a *App) applyOpen(gen int, mv *messageView, err error) {
	if gen != a.openGen {
		return
	}
	a.opening = false
	if err != nil {
		a.msgErr = err.Error()
		return
	}
	a.msg = mv
	a.reader.reset()
}

func (a *App) isSelected(m mail.Summary) bool {
	return a.sel.ok && a.sel.uid == m.UID && config.Normalize(a.sel.acct) == config.Normalize(a.summaryAccount(m))
}

// ---- search ----

func (a *App) submitSearch() {
	if !a.guard(a.submitSearch) {
		return
	}
	q := strings.TrimSpace(a.search.Text())
	a.view = viewMail
	if q == "" {
		a.clearSearch()
		return
	}
	if a.all {
		a.say("search needs one account: pick an account first", true)
		return
	}
	a.query = q
	a.closeMessage()
	a.reloadList()
}

// clearSearch returns to the inbox.
func (a *App) clearSearch() {
	had := a.query != ""
	a.setQuery("")
	if had {
		a.closeMessage()
		a.reloadList()
	}
}

// ---- keys ----

// typing reports whether a text input has focus (INSERT mode: the global
// keys stay out of the way).
func (a *App) typing(gtx layout.Context) bool {
	if a.search.Focused(gtx) {
		return true
	}
	if a.composeActive() && a.compose.typing(gtx) {
		return true
	}
	return a.view == viewSettings && a.set.inputFocused(gtx)
}

// otherFocus reports whether a widget that handles Enter itself (a button, the
// theme picker, a checkbox) has focus.
func (a *App) otherFocus(gtx layout.Context) bool {
	if a.openSettingsBtn.Focused(gtx) {
		return true
	}
	if a.composeActive() && a.compose.widgetFocused(gtx) {
		return true
	}
	return a.view == viewSettings && a.set.widgetFocused(gtx)
}

// handleKeys is the one place the global keys live. It runs at the top of the
// frame, before any widget asks for events, with filters that do not name a
// focus tag, so it works when the list or nothing has focus. A key.Event is
// consumed by the first Event call whose filter matches it, so what this asks
// for must not collide with a focused widget:
//
//   - while typing, only Escape is requested: the editor keeps Enter and
//     the letters (letters arrive as edit events, not as these key events);
//   - Enter is requested only when no button, picker or checkbox has focus;
//   - Escape is not requested while the theme picker is open, so it can close.
//
// The keys: j/k move the cursor, Enter opens, "/" focuses search, c composes,
// r replies, Escape leaves an input, closes settings or compose (compose asks
// before discarding a draft) or clears the search.
//
// All key handling is here and in onKey, so the full keymap can move later.
func (a *App) handleKeys(gtx layout.Context) {
	typing := a.typing(gtx)
	inCompose := a.composeActive()
	var filters []event.Filter
	if !typing {
		// While composing, the list keys stay off: j/k and Enter must not move
		// or open anything behind the draft.
		if !inCompose {
			filters = append(filters,
				key.Filter{Name: "J"}, key.Filter{Name: "K"}, key.Filter{Name: "/"})
			if !a.otherFocus(gtx) {
				filters = append(filters, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
			}
		}
		// c and r only open compose (nothing is sent by them).
		filters = append(filters, key.Filter{Name: "C"}, key.Filter{Name: "R"})
	}
	if !(a.view == viewSettings && a.set.picker.Open()) && !(inCompose && a.compose.ownsEscape()) {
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
		a.onKey(gtx, ke.Name, typing)
	}
}

// onKey applies one global key press. typing is whether an input had focus.
func (a *App) onKey(gtx layout.Context, name key.Name, typing bool) {
	switch name {
	case key.NameEscape:
		switch {
		case typing:
			wasSearch := a.search.Focused(gtx)
			gtx.Execute(key.FocusCmd{Tag: nil})
			if wasSearch {
				a.clearSearch()
			}
		case a.view == viewCompose:
			a.composeEscape()
		case a.view == viewSettings:
			a.view = viewMail
		case a.query != "":
			a.clearSearch()
		}
	case "/":
		if !typing {
			a.search.Focus(gtx)
		}
	case "C":
		if !typing {
			a.openCompose(nil)
		}
	case "R":
		if !typing {
			a.replyToOpen()
		}
	case "J", "K", key.NameReturn, key.NameEnter:
		if typing {
			return
		}
		a.list.HandleKey(name, len(a.items))
		a.pollList()
	}
}

// pollList applies the list's events (a row activated opens its message).
func (a *App) pollList() {
	for {
		ev, ok := a.list.Poll()
		if !ok {
			return
		}
		if ev.Kind == ui.ListActivated {
			a.openItem(ev.Index)
		}
	}
}

// ---- layout ----

// Layout draws one frame.
func (a *App) Layout(gtx layout.Context) layout.Dimensions {
	th := a.th.Load()
	if th == nil {
		th = theme.Default()
	}
	a.Env.Th = th
	env := &a.Env

	a.drain()
	if !a.statusUntil.IsZero() {
		if a.Now().After(a.statusUntil) {
			a.status, a.statusErr, a.statusUntil = "", false, time.Time{}
		} else {
			gtx.Execute(op.InvalidateCmd{At: a.statusUntil})
		}
	}
	if a.sentNote != "" {
		if a.Now().After(a.sentUntil) {
			a.sentNote, a.sentUntil = "", time.Time{}
		} else {
			gtx.Execute(op.InvalidateCmd{At: a.sentUntil})
		}
	}
	if a.view != viewSettings {
		a.set.visible = false
	}
	a.handleKeys(gtx)

	ws := gtx.Constraints.Max
	ui.FillRect(gtx, image.Rectangle{Max: ws}, th.Bg3)

	// .layout: padding gap*1.5 gap gap; grid gap gap*1.5 gap.
	gap := gtx.Dp(th.Gap)
	left, top, right, bottom := gap, gap*3/2, gap, gap
	colGap, rowGap := gap, gap*3/2

	status := a.statusLine(gtx)
	sg := gtx
	sg.Constraints = layout.Constraints{Max: image.Pt(max(0, ws.X-left-right), 1<<20)}
	m := op.Record(gtx.Ops)
	statusH := status.Layout(sg, env).Size.Y
	m.Stop()

	place := func(x, y, w, h int, f func(gtx layout.Context)) {
		st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Constraints{Min: image.Pt(w, h), Max: image.Pt(w, h)}
		f(cg)
		st.Pop()
	}

	areaW := max(0, ws.X-left-right)
	// Row 1: search, as tall as its content.
	searchH := a.searchHeight(gtx)
	place(left, top, areaW, searchH, func(gtx layout.Context) { a.layoutSearch(gtx) })

	// Row 2 starts after the search row and a row gap; row 3 (status) sits at
	// the bottom with margin-top -0.75 gap.
	y2 := top + searchH + rowGap
	statusY := ws.Y - bottom - statusH
	h2 := max(0, statusY+gap*3/4-rowGap-y2)

	// Columns: 200px | minmax(260px, 1fr) | minmax(0, 1.6fr).
	inner := max(0, areaW-2*colGap)
	c1 := min(gtx.Dp(200), inner)
	rest := inner - c1
	c2 := min(rest, max(gtx.Dp(260), rest*10/26))
	c3 := rest - c2

	place(left, y2, c1, h2, func(gtx layout.Context) { a.layoutFolders(gtx) })
	place(left+c1+colGap, y2, c2, h2, func(gtx layout.Context) { a.layoutMailPanel(gtx) })
	place(left+c1+c2+2*colGap, y2, c3, h2, func(gtx layout.Context) {
		switch {
		case a.view == viewSettings:
			a.layoutSettings(gtx)
		case a.composeActive():
			a.layoutCompose(gtx)
		default:
			a.layoutReader(gtx)
		}
	})

	st := op.Offset(image.Pt(left, statusY)).Push(gtx.Ops)
	sg.Constraints = layout.Constraints{Max: image.Pt(areaW, statusH)}
	status.Layout(sg, env)
	st.Pop()
	return layout.Dimensions{Size: ws}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
