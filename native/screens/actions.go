package screens

import (
	"errors"
	"fmt"

	"gioui.org/layout"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/ui"
)

// Message actions: read/unread, star, archive, delete, move, and the same on
// several ticked messages. None of them can send mail. Rules:
//
//   - Every action runs on a goroutine and carries the UIDVALIDITY of the list
//     it came from. The result is applied after the call succeeded, only if
//     the list on screen is still the same one.
//   - Moving to Trash is reversible and asks nothing. Deleting inside Trash
//     removes for good and always asks first, naming the count. So does every
//     action on ticked messages.
//   - Messages shown to the person never include addresses or content, only
//     counts and folder names.

// markKey identifies a ticked message: account (normalized) and UID.
type markKey struct {
	acct string
	uid  uint32
}

func keyOf(acct string, uid uint32) markKey { return markKey{config.Normalize(acct), uid} }

type actKind uint8

const (
	actRead actKind = iota
	actStar
	actArchive
	actDelete
	actMove
)

// target is the messages of one account and one UIDVALIDITY in one folder:
// what a single backend call needs.
type target struct {
	acct, folder string
	validity     uint32
	uids         []uint32
}

// job is one action on one or more targets.
type job struct {
	kind    actKind
	flag    bool   // read: mark read; star: starred
	perm    bool   // delete: permanent
	to      string // move: target folder
	toLabel string
	groups  []target
	n       int
	owner   string // list owner when the action started
	verb    string // for the generic error: "archive", "delete", ...
}

func (j *job) call(be Backend, g target) error {
	switch j.kind {
	case actRead:
		return be.SetSeen(g.acct, g.folder, g.validity, g.uids, j.flag)
	case actStar:
		return be.SetFlagged(g.acct, g.folder, g.validity, g.uids, j.flag)
	case actArchive:
		return be.Archive(g.acct, g.folder, g.validity, g.uids)
	case actDelete:
		if j.perm {
			return be.PermanentDelete(g.acct, g.folder, g.validity, g.uids)
		}
		return be.Delete(g.acct, g.folder, g.validity, g.uids)
	case actMove:
		return be.Move(g.acct, g.folder, j.to, g.validity, g.uids)
	}
	return nil
}

func (j *job) removes() bool { return j.kind != actRead && j.kind != actStar }

func msgs(n int) string {
	if n == 1 {
		return "1 message"
	}
	return fmt.Sprintf("%d messages", n)
}

// outcome is the status text after success: "moved to Trash" for one message,
// "3 messages moved to Trash" for several.
func (j *job) outcome() string {
	var s string
	switch j.kind {
	case actRead:
		s = "marked unread"
		if j.flag {
			s = "marked read"
		}
	case actStar:
		s = "unstarred"
		if j.flag {
			s = "starred"
		}
	case actArchive:
		s = "archived"
	case actDelete:
		s = "moved to Trash"
		if j.perm {
			s = "deleted permanently"
		}
	case actMove:
		s = "moved to " + j.toLabel
	}
	if j.n > 1 {
		return msgs(j.n) + " " + s
	}
	return s
}

// question is the confirm bar text for the job.
func (j *job) question() string {
	m := msgs(j.n)
	switch j.kind {
	case actRead:
		if j.flag {
			return "mark " + m + " read?"
		}
		return "mark " + m + " unread?"
	case actStar:
		if j.flag {
			return "star " + m + "?"
		}
		return "unstar " + m + "?"
	case actArchive:
		return "archive " + m + "?"
	case actDelete:
		if j.perm {
			return "delete " + m + " permanently?"
		}
		return "move " + m + " to Trash?"
	case actMove:
		return "move " + m + " to " + j.toLabel + "?"
	}
	return "go ahead?"
}

// actionErrText is the human text of a failed action. It never includes the
// raw error: that can name hosts or addresses.
func actionErrText(err error, verb string) string {
	switch {
	case errors.Is(err, mail.ErrUIDValidity):
		return "the folder changed on the server; the list was refreshed, nothing was changed. try again"
	case errors.Is(err, mail.ErrNoSafeExpunge):
		return "this server can't move or delete safely (no MOVE or UIDPLUS); nothing was changed"
	case errors.Is(err, mail.ErrNotTrash):
		return "permanent delete only works inside the Trash folder"
	case errors.Is(err, mail.ErrInTrash):
		return "already in Trash: delete again to remove it for good"
	case errors.Is(err, mail.ErrNoFolder):
		return "this account has no folder for that (Trash, Archive or the one you picked)"
	case errors.Is(err, mail.ErrSameFolder):
		return "it is already in that folder"
	case errors.Is(err, mail.ErrExists):
		return "a file with that name already exists"
	case errors.Is(err, mail.ErrSymlink):
		return "not saved: the destination is a symbolic link"
	case errors.Is(err, mail.ErrNoAttachment):
		return "that attachment is no longer there"
	}
	if verb == "" {
		verb = "do that"
	}
	if reUnreachable.MatchString(err.Error()) {
		return "couldn't " + verb + ": the mail server can't be reached"
	}
	return "couldn't " + verb
}

// ---- ticking ----

func (a *App) clearMarks() { a.marks = nil }

func (a *App) marked(m mail.Summary) bool {
	_, ok := a.marks[keyOf(a.summaryAccount(m), m.UID)]
	return ok
}

func (a *App) toggleSelectMode() {
	a.selecting = !a.selecting
	if !a.selecting {
		a.clearMarks()
	}
}

func (a *App) tickRow() {
	ci := a.cursorMail()
	if ci < 0 {
		a.say("E: no message under the cursor", true)
		return
	}
	a.selecting = true
	k := keyOf(a.summaryAccount(a.mails[ci]), a.mails[ci].UID)
	if _, ok := a.marks[k]; ok {
		delete(a.marks, k)
		return
	}
	if a.marks == nil {
		a.marks = map[markKey]struct{}{}
	}
	a.marks[k] = struct{}{}
}

func (a *App) tickAll() {
	if len(a.mails) == 0 {
		return
	}
	a.selecting = true
	if len(a.marks) == len(a.mails) {
		a.marks = nil
		return
	}
	a.marks = make(map[markKey]struct{}, len(a.mails))
	for _, m := range a.mails {
		a.marks[keyOf(a.summaryAccount(m), m.UID)] = struct{}{}
	}
}

// ---- what an action applies to ----

type picked struct {
	sums  []mail.Summary // Account filled in
	batch bool           // the ticked ones
}

// pickTargets is the ticked messages; else the open one when the keyboard is
// on the reader; else the one under the list cursor.
func (a *App) pickTargets() picked {
	if a.selecting && len(a.marks) > 0 {
		var out []mail.Summary
		for _, m := range a.mails {
			if a.marked(m) {
				m.Account = a.summaryAccount(m)
				out = append(out, m)
			}
		}
		return picked{sums: out, batch: true}
	}
	if a.focus == areaReader && a.sel.ok {
		for _, m := range a.mails {
			if a.isSelected(m) {
				m.Account = a.summaryAccount(m)
				return picked{sums: []mail.Summary{m}}
			}
		}
		if a.msg != nil && a.msg.uid != 0 {
			return picked{sums: []mail.Summary{{UID: a.msg.uid, Account: a.msg.acct, UIDValidity: a.msg.validity}}}
		}
		return picked{}
	}
	if ci := a.cursorMail(); ci >= 0 {
		m := a.mails[ci]
		m.Account = a.summaryAccount(m)
		return picked{sums: []mail.Summary{m}}
	}
	return picked{}
}

// groupsOf splits messages into one target per (account, UIDVALIDITY).
func (a *App) groupsOf(sums []mail.Summary) []target {
	folder := a.listFolder()
	var out []target
next:
	for _, m := range sums {
		for i := range out {
			if sameAccount(out[i].acct, m.Account) && out[i].validity == m.UIDValidity {
				out[i].uids = append(out[i].uids, m.UID)
				continue next
			}
		}
		out = append(out, target{acct: m.Account, folder: folder, validity: m.UIDValidity, uids: []uint32{m.UID}})
	}
	return out
}

// ---- running an action ----

// act is the entry of every read/star/archive/delete key.
func (a *App) act(k actKind) {
	if a.acting {
		a.say("E: still working on the last action", true)
		return
	}
	p := a.pickTargets()
	if len(p.sums) == 0 {
		a.say("E: no message selected", true)
		return
	}
	j := &job{kind: k, groups: a.groupsOf(p.sums), n: len(p.sums), owner: a.ownerKey()}
	switch k {
	case actRead:
		for _, m := range p.sums {
			j.flag = j.flag || m.Unread // any unread: mark them all read
		}
		j.verb = "change read state"
	case actStar:
		for _, m := range p.sums {
			j.flag = j.flag || !m.Flagged // any unstarred: star them all
		}
		j.verb = "change the star"
	case actArchive:
		j.verb = "archive"
	case actDelete:
		j.perm = a.inTrash()
		j.verb = "delete"
	}
	a.dispatch(j, p.batch)
}

// dispatch runs j, after a question when it is permanent or on ticked
// messages.
func (a *App) dispatch(j *job, batch bool) {
	if !j.perm && !batch {
		a.startJob(j)
		return
	}
	p := &pendingBar{title: j.question(), yesLabel: "yes", yes: func(a *App) { a.startJob(j) }}
	if j.perm {
		p.yesLabel = "delete forever"
		p.details = []string{"this cannot be undone: the messages are removed from the server, not moved."}
	}
	a.ask(p)
}

func (a *App) startJob(j *job) {
	if a.acting {
		return
	}
	a.acting = true
	be := a.be
	go func() {
		var done []target
		var err error
		for _, g := range j.groups {
			if err = j.call(be, g); err != nil {
				break
			}
			done = append(done, g)
		}
		a.post(func() { a.finishJob(j, done, err) })
	}()
}

func (a *App) finishJob(j *job, done []target, err error) {
	a.acting = false
	if len(done) > 0 {
		a.applyJob(j, done)
		a.refreshCounts()
	}
	if err != nil {
		a.say("E: "+actionErrText(err, j.verb), true)
		if errors.Is(err, mail.ErrUIDValidity) {
			a.clearMarks()
			a.loadFolders()
			a.reloadList()
		}
		return
	}
	if a.marks != nil {
		a.selecting = false
		a.clearMarks()
	}
	a.say(j.outcome(), false)
}

// applyJob shows the result in the list, if it is still the list the action
// started from.
func (a *App) applyJob(j *job, done []target) {
	if a.ownerKey() != j.owner {
		return
	}
	hit := map[markKey]bool{}
	for _, g := range done {
		for _, u := range g.uids {
			hit[keyOf(g.acct, u)] = true
		}
	}
	if !j.removes() {
		for i := range a.mails {
			if !hit[keyOf(a.summaryAccount(a.mails[i]), a.mails[i].UID)] {
				continue
			}
			if j.kind == actRead {
				a.mails[i].Unread = !j.flag
			} else {
				a.mails[i].Flagged = j.flag
			}
		}
		a.rebuildItems()
		return
	}
	ci := a.cursorMail()
	kept := make([]mail.Summary, 0, len(a.mails))
	before := 0 // kept messages above the cursor
	for i, m := range a.mails {
		if hit[keyOf(a.summaryAccount(m), m.UID)] {
			delete(a.marks, keyOf(a.summaryAccount(m), m.UID))
			continue
		}
		if i < ci {
			before++
		}
		kept = append(kept, m)
	}
	if a.msg != nil && hit[keyOf(a.sel.acct, a.sel.uid)] {
		a.closeMessage()
	}
	a.mails = kept
	a.rebuildItems()
	a.placeCursor(before)
}

// placeCursor puts the list cursor on message idx (clamped), so removing the
// message under it leaves the cursor on the one that took its place.
func (a *App) placeCursor(idx int) {
	if len(a.mails) == 0 {
		a.list.SetCursor(-1)
		return
	}
	idx = max(0, min(idx, len(a.mails)-1))
	for i, it := range a.items {
		if !it.Divider && it.Index == idx {
			a.list.SetCursor(i)
			return
		}
	}
}

// ---- the question bar ----

// pendingBar is the one confirm bar above the status line: a question, the
// yes and cancel buttons, optional detail lines and an optional input (the
// attachment destination). Nothing happens before yes.
type pendingBar struct {
	title    string
	details  []string
	input    *ui.Input // destination folder of an attachment; nil otherwise
	inLabel  string
	yesLabel string
	yes      func(a *App)

	yesBtn, noBtn ui.Button
}

// ask shows p. A link question gives way to it.
func (a *App) ask(p *pendingBar) {
	a.cancelLink()
	if p.yesLabel == "" {
		p.yesLabel = "yes"
	}
	p.yesBtn.Label, p.noBtn.Label = p.yesLabel, "cancel"
	a.pending = p
}

// confirmPending is yes (the y key or the button).
func (a *App) confirmPending() {
	p := a.pending
	a.pending = nil
	if p != nil && p.yes != nil {
		p.yes(a)
	}
}

func (a *App) cancelPending() bool {
	had := a.pending != nil || a.move != nil
	a.pending, a.move = nil, nil
	return had
}

// ---- move to a folder ----

// moveState is the folder picker: a modal Picker, open for as long as the
// modal is. Picking a folder moves (after a question, for ticked messages);
// Escape or a click outside closes it.
type moveState struct {
	picker ui.Picker
	job    *job
	batch  bool
	labels map[string]string
	gotFoc bool
}

func (a *App) askMove() {
	if a.acting {
		a.say("E: still working on the last action", true)
		return
	}
	if a.all {
		a.say("E: moving needs one account: pick an account first", true)
		return
	}
	p := a.pickTargets()
	if len(p.sums) == 0 {
		a.say("E: no message selected", true)
		return
	}
	cur := a.listFolder()
	st := &moveState{
		job:    &job{kind: actMove, groups: a.groupsOf(p.sums), n: len(p.sums), owner: a.ownerKey(), verb: "move"},
		batch:  p.batch,
		labels: map[string]string{},
	}
	for _, f := range a.folders {
		if f.Name != cur {
			st.picker.Options = append(st.picker.Options, ui.PickerOption{Value: f.Name, Label: folderLabel(f)})
			st.labels[f.Name] = folderLabel(f)
		}
	}
	if len(st.picker.Options) == 0 {
		a.say("E: no other folder to move to (the folder list is still loading)", true)
		return
	}
	st.picker.SetOpen(true)
	a.move = st
}

// finishMove runs after a folder was picked.
func (a *App) finishMove(to string) {
	st := a.move
	a.move = nil
	if st == nil {
		return
	}
	st.job.to, st.job.toLabel = to, st.labels[to]
	a.dispatch(st.job, st.batch)
}

// ---- settings copy ----

// loadSettings reads the settings once at start (mark-on-open decides what the
// UI does after an open).
func (a *App) loadSettings() {
	go func() {
		st, err := a.be.LoadSettings()
		a.post(func() {
			if err == nil {
				a.applySettings(st)
				a.set.syncPrefs()
			}
		})
	}()
}

// updateSettings loads, changes and saves the settings on a goroutine, so
// fields this caller does not know survive. failed runs on the frame
// goroutine when saving did not work.
//
// The changes are made one at a time and in order: two that load the same settings would undo each
// other, and switch on again what the person just switched off.
func (a *App) updateSettings(change func(*core.Settings), failed func()) {
	a.settingsGen++
	gen := a.settingsGen
	before, done := a.settingsDone, make(chan struct{})
	a.settingsDone = done
	go func() {
		defer close(done)
		if before != nil {
			<-before
		}
		a.settingsMu.Lock()
		defer a.settingsMu.Unlock()
		st, err := a.be.LoadSettings()
		if err == nil {
			change(&st)
			err = a.be.SaveSettings(st)
		}
		a.post(func() {
			if err != nil {
				a.say("E: couldn't save settings: "+firstLine(err.Error()), true)
				if failed != nil {
					failed()
				}
				return
			}
			if gen == a.settingsGen { // else a newer change is on its way
				a.applySettings(st)
			}
		})
	}()
}

// applySettings takes over settings that were loaded or saved.
func (a *App) applySettings(st core.Settings) {
	a.settings, a.settingsLoaded = st, true
	if !st.RemotePictures {
		a.stopPictures()
	}
}

// afterOpen runs when a message finished opening. The backend marks it read
// only when MarkReadOnOpen is on; the list then shows it read. With the
// setting off (the default) nothing changes.
func (a *App) afterOpen(mv *messageView) {
	if !a.settings.MarkReadOnOpen {
		return
	}
	for i := range a.mails {
		m := &a.mails[i]
		if m.UID == mv.uid && sameAccount(a.summaryAccount(*m), mv.acct) && m.Unread {
			m.Unread = false
			a.rebuildItems()
			a.refreshCounts()
			return
		}
	}
}

// ---- keys ----

// runMailAction handles the action keys of this file; it reports whether act
// was one of them.
func (a *App) runMailAction(gtx layout.Context, act Action) bool {
	switch act {
	case ActToggleRead:
		a.act(actRead)
	case ActStar:
		a.act(actStar)
	case ActArchive:
		a.act(actArchive)
	case ActDelete:
		a.act(actDelete)
	case ActMove:
		a.askMove()
		if a.move != nil {
			a.move.picker.Focus(gtx)
		}
	case ActSelectMode:
		a.toggleSelectMode()
	case ActTickRow:
		a.tickRow()
	case ActTickAll:
		a.tickAll()
	case ActConfirm:
		a.confirmPending()
	case ActNextAtt:
		a.stepAttachment(1)
	case ActPrevAtt:
		a.stepAttachment(-1)
	case ActSaveAtt:
		a.askSaveAttachment()
	case ActNextFolder:
		a.cycleFolder(1)
	case ActPrevFolder:
		a.cycleFolder(-1)
	case ActInbox:
		a.setFolder(inboxName)
	case ActEditDraft:
		a.editDraft()
	default:
		return false
	}
	return true
}

// mailKeys are the actions that only work with the mail view on screen.
func isMailKey(act Action) bool {
	switch act {
	case ActToggleRead, ActStar, ActArchive, ActDelete, ActMove, ActSelectMode, ActTickRow, ActTickAll,
		ActNextAtt, ActPrevAtt, ActSaveAtt, ActNextFolder, ActPrevFolder, ActInbox, ActEditDraft:
		return true
	}
	return false
}
