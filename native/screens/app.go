package screens

import (
	"fmt"
	"image"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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
	viewSetup
)

// statusTTL is how long a status message stays (App.tsx: 4 s).
const statusTTL = 4 * time.Second

// trimDelay is how long after the last open or close of a message the freed
// memory is handed back to the system.
const trimDelay = 2 * time.Second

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
	// browser is the open-HTML-in-browser action (htmlview.go).
	browser htmlBrowser

	// Memory trimming (trimLater). freeMemory and trimDelay are fields so
	// tests can replace them.
	trimTimer  *time.Timer
	trimDelay  time.Duration
	freeMemory func()

	view view

	// setup is the setup wizard; non-nil exactly while view == viewSetup.
	// setupOffered is set once the first accounts load has decided whether to
	// open the wizard on its own.
	setup        *setupUI
	setupOffered bool
	previewGen   int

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

	// Folders of the active account and their unread counts (folderlist.go).
	// Both belong to one account at a time and are dropped when it changes.
	folder         string // folder the list shows; "" means INBOX
	folders        []mail.FolderInfo
	foldersOf      string // normalized account the folders belong to
	foldersGen     int
	foldersLoading bool
	counts         map[string]mail.FolderCount
	countsGen      int
	countsLoading  bool
	navFolders     []navItem
	foldersList    layout.List

	// Message actions (actions.go): multi-select, the one question bar, the
	// move picker, and the UI's copy of the settings.
	selecting      bool
	marks          map[markKey]struct{}
	acting         bool
	pending        *pendingBar
	move           *moveState
	hitMoveScrim   ui.Hit
	pAtt           ui.Panel
	settings       core.Settings
	settingsLoaded bool
	settingsMu     sync.Mutex // held while the file is changed
	settingsGen    int
	settingsDone   chan struct{} // closed when the newest change was made
	pictures       OpenPictures  // of the HTML view; nil: none are fetched

	// Keys and focus (keys.go, help.go).
	km   matcher
	help bool
	// helpList scrolls the help rows when they do not fit.
	helpList layout.List
	// focus is the panel the keyboard drives (.panel.focused); a click on a
	// panel sets it. It changes how panels are drawn, not what keys do.
	focus    area
	prevView view
	// hits are the mouse areas over the three columns (they only note presses,
	// events still reach what is inside) and the help overlay.
	hitFolders, hitMail, hitReader ui.Hit
	hitScrim, hitHelp              ui.Hit
	hitKeys                        ui.Hit
	navCompose                     navItem
	// readerH is the height of the reader panel's content, for half-page
	// scrolling of the open message.
	readerH int
}

// New builds the app. The theme is applied with SetTheme (before the first
// frame) and kept live by SetWatcher.
func New(be Backend) *App {
	a := &App{be: be, Now: time.Now, trimDelay: trimDelay, freeMemory: debug.FreeOSMemory}
	a.search.Placeholder = "search messages... (/)"
	a.list.Selectable = func(i int) bool { return i >= 0 && i < len(a.items) && !a.items[i].Divider }
	a.list.Cursor = -1
	a.openSettingsBtn.Label = "open settings"
	a.set.init(a)
	a.folder = inboxName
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
func (a *App) Start() {
	a.loadSettings()
	a.loadAccounts()
}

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
	// First run: no accounts at all opens the wizard, once.
	if !a.setupOffered {
		a.setupOffered = true
		if len(accts) == 0 && a.setup == nil {
			a.startSetup(SetupFirstRun)
		}
	}
	if core.AcctIndex(a.accounts, a.active) < 0 {
		old := a.active
		a.active = ""
		if len(a.accounts) > 0 {
			a.active = a.accounts[0].Email
		}
		a.folder = inboxName
		if old != "" {
			a.closeMessage()
			a.mails, a.items, a.unread = nil, nil, 0
		}
	}
	if len(a.accounts) == 0 {
		a.all = false
	}
	a.ensureFolders()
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
	a.active, a.all, a.folder = email, false, inboxName
	a.closeMessage()
	a.ensureFolders()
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
	a.ensureFolders()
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
	return "acct:" + config.Normalize(a.active) + "\x00" + a.listFolder()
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
		a.clearMarks()
		a.list.SetCursor(-1)
	}
	if !a.all && a.active == "" {
		a.loading = false
		a.mails, a.items, a.unread = nil, nil, 0
		return
	}
	a.loading = true
	all, email, q, folder := a.all, a.active, a.query, a.listFolder()
	go func() {
		var m []mail.Summary
		var err error
		switch {
		case all:
			m, err = a.be.InboxAll()
		case q != "":
			m, err = a.be.Search(email, q)
		case folder != inboxName:
			m, err = a.be.FolderMessages(email, folder)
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

// trimLater returns freed memory to the system once opening and closing
// messages has paused. An idle app allocates nothing, so no collection would
// run and the garbage of the last open would stay resident. The work runs on
// the timer's goroutine, never on the frame goroutine.
func (a *App) trimLater() {
	if a.trimTimer == nil {
		a.trimTimer = time.AfterFunc(a.trimDelay, a.freeMemory)
		return
	}
	a.trimTimer.Reset(a.trimDelay)
}

func (a *App) closeMessage() {
	a.openGen++
	a.cancelLink()
	a.cancelPending()
	if a.msg != nil {
		a.trimLater()
	}
	a.sel, a.msg, a.opening, a.msgErr = selection{}, nil, false, ""
	a.reader.html.drop()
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
	a.cancelLink()
	a.msg, a.msgErr, a.opening = nil, "", true
	a.reader.html.drop()
	a.openGen++
	gen := a.openGen
	uid, folder := m.UID, a.listFolder()
	go func() {
		msg, err := a.be.OpenIn(acct, folder, uid)
		var mv *messageView
		if err == nil && msg != nil {
			mv = newMessageView(msg)
			mv.acct, mv.folder, mv.uid = acct, folder, uid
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
	if a.settings.HTMLView && mv.html != "" {
		a.showHTML(true)
	}
	a.trimLater()
	a.afterOpen(mv)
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
	if a.pending != nil && a.pending.input != nil && a.pending.input.Focused(gtx) {
		return true
	}
	if a.view == viewSetup && a.setup != nil {
		return a.setup.inputFocused(gtx)
	}
	return a.view == viewSettings && a.set.inputFocused(gtx)
}

// otherFocus reports whether a widget that handles Enter itself (a button, the
// theme picker, a checkbox) has focus.
func (a *App) otherFocus(gtx layout.Context) bool {
	if a.openSettingsBtn.Focused(gtx) {
		return true
	}
	if p := a.pending; p != nil && (p.yesBtn.Focused(gtx) || p.noBtn.Focused(gtx)) {
		return true
	}
	if a.move != nil && a.move.picker.Focused(gtx) {
		return true
	}
	if a.composeActive() && a.compose.widgetFocused(gtx) {
		return true
	}
	if a.view == viewSetup && a.setup != nil {
		return a.setup.widgetFocused(gtx)
	}
	return a.view == viewSettings && a.set.widgetFocused(gtx)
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

// updateFocus moves the focus look with the view: opening compose or settings
// puts it on the reader panel, coming back puts it on the mail list.
func (a *App) updateFocus() {
	if a.view == a.prevView {
		return
	}
	if a.view == viewMail {
		a.focus = areaMail
	} else {
		a.focus = areaReader
	}
	a.prevView = a.view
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
	if env.Fallback != nil {
		defer env.Fallback.EndFrame()
	}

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
	a.updateFocus()
	a.handleKeys(gtx)
	if a.view == viewSetup && a.setup != nil {
		return a.layoutSetupWindow(gtx)
	}
	// A pending link belongs to the message on screen.
	if a.view != viewMail || a.msg == nil {
		a.cancelLink()
	}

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

	areaW := max(0, ws.X-left-right)
	searchH := a.searchHeight(gtx)
	// The question bar (an action to confirm, or an open-link question) sits
	// on top of the status line. The panels shrink for it, so it covers
	// nothing.
	var linkBar op.CallOp
	linkH := 0
	if a.pending != nil || a.reader.confirmURL != "" {
		lg := gtx
		lg.Constraints = layout.Constraints{Min: image.Pt(areaW, 0), Max: image.Pt(areaW,
			max(0, ws.Y-bottom-statusH-top-searchH-rowGap-gap/2))}
		rec := op.Record(gtx.Ops)
		if a.pending != nil {
			linkH = a.layoutActionBar(lg).Size.Y
		} else {
			linkH = a.layoutLinkBar(lg).Size.Y
		}
		linkBar = rec.Stop()
	}

	place := func(x, y, w, h int, hit *ui.Hit, f func(gtx layout.Context)) {
		st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		cg := gtx
		cg.Constraints = layout.Constraints{Min: image.Pt(w, h), Max: image.Pt(w, h)}
		f(cg)
		if hit != nil {
			// Above the panel, letting events through: a press anywhere in it
			// focuses the panel.
			hit.Add(cg, image.Pt(w, h), true, false)
		}
		st.Pop()
	}

	// Row 1: search, as tall as its content.
	place(left, top, areaW, searchH, nil, func(gtx layout.Context) { a.layoutSearch(gtx) })

	// Row 2 starts after the search row and a row gap; row 3 (status) sits at
	// the bottom with margin-top -0.75 gap.
	y2 := top + searchH + rowGap
	statusY := ws.Y - bottom - statusH
	h2 := max(0, statusY+gap*3/4-rowGap-y2)
	linkY := statusY - gap/2 - linkH
	if linkH > 0 {
		h2 = max(0, linkY-gap/2-y2)
	}

	// Columns: 200px | minmax(260px, 1fr) | minmax(0, 1.6fr).
	inner := max(0, areaW-2*colGap)
	c1 := min(gtx.Dp(200), inner)
	rest := inner - c1
	c2 := min(rest, max(gtx.Dp(260), rest*10/26))
	c3 := rest - c2

	place(left, y2, c1, h2, &a.hitFolders, func(gtx layout.Context) { a.layoutFolders(gtx) })
	place(left+c1+colGap, y2, c2, h2, &a.hitMail, func(gtx layout.Context) { a.layoutMailPanel(gtx) })
	place(left+c1+c2+2*colGap, y2, c3, h2, &a.hitReader, func(gtx layout.Context) {
		a.readerH = max(0, h2-2*(gtx.Dp(a.Env.Th.BorderThickness)+gtx.Dp(a.Env.Th.PanelPad)))
		a.pReader.Focused = a.panelFocused(gtx, areaReader)
		switch {
		case a.view == viewSettings:
			a.layoutSettings(gtx)
		case a.composeActive():
			a.layoutCompose(gtx)
		default:
			a.layoutReader(gtx)
		}
	})

	if linkH > 0 {
		off := op.Offset(image.Pt(left, linkY)).Push(gtx.Ops)
		linkBar.Add(gtx.Ops)
		off.Pop()
	}
	st := op.Offset(image.Pt(left, statusY)).Push(gtx.Ops)
	sg.Constraints = layout.Constraints{Max: image.Pt(areaW, statusH)}
	status.Layout(sg, env)
	st.Pop()
	if a.hitKeys.Clicked() {
		a.run(gtx, ActHelp)
	}

	if a.hitFolders.Pressed() {
		a.focus = areaFolders
	}
	if a.hitMail.Pressed() {
		a.focus = areaMail
	}
	if a.hitReader.Pressed() {
		a.focus = areaReader
	}
	if a.move != nil {
		a.layoutMove(gtx)
	}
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

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
