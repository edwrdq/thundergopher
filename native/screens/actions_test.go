package screens

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

// ---- a recording backend ----

type call struct {
	name, acct, folder, to string
	validity               uint32
	uids                   []uint32
	flag, overwrite        bool
	index                  int
	dest                   string
}

// recBackend records every action and folder query, can fail a method on
// demand and can hold FolderStatus back; otherwise it is the Demo.
type recBackend struct {
	*Demo
	mu      sync.Mutex
	calls   []call
	errs    map[string][]error // by method; consumed one per call
	gateFor map[string]chan struct{}
}

func newRec() *recBackend {
	return &recBackend{Demo: demoNoLatency(), errs: map[string][]error{}, gateFor: map[string]chan struct{}{}}
}

func (r *recBackend) rec(c call) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
	if e := r.errs[c.name]; len(e) > 0 {
		r.errs[c.name] = e[1:]
		return e[0]
	}
	return nil
}

func (r *recBackend) named(name string) []call {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []call
	for _, c := range r.calls {
		if c.name == name {
			out = append(out, c)
		}
	}
	return out
}

func (r *recBackend) total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func (r *recBackend) SetSeen(e, f string, v uint32, u []uint32, seen bool) error {
	if err := r.rec(call{name: "SetSeen", acct: e, folder: f, validity: v, uids: u, flag: seen}); err != nil {
		return err
	}
	return r.Demo.SetSeen(e, f, v, u, seen)
}

func (r *recBackend) SetFlagged(e, f string, v uint32, u []uint32, fl bool) error {
	if err := r.rec(call{name: "SetFlagged", acct: e, folder: f, validity: v, uids: u, flag: fl}); err != nil {
		return err
	}
	return r.Demo.SetFlagged(e, f, v, u, fl)
}

func (r *recBackend) Move(e, from, to string, v uint32, u []uint32) error {
	if err := r.rec(call{name: "Move", acct: e, folder: from, to: to, validity: v, uids: u}); err != nil {
		return err
	}
	return r.Demo.Move(e, from, to, v, u)
}

func (r *recBackend) Archive(e, f string, v uint32, u []uint32) error {
	if err := r.rec(call{name: "Archive", acct: e, folder: f, validity: v, uids: u}); err != nil {
		return err
	}
	return r.Demo.Archive(e, f, v, u)
}

func (r *recBackend) Delete(e, f string, v uint32, u []uint32) error {
	if err := r.rec(call{name: "Delete", acct: e, folder: f, validity: v, uids: u}); err != nil {
		return err
	}
	return r.Demo.Delete(e, f, v, u)
}

func (r *recBackend) PermanentDelete(e, f string, v uint32, u []uint32) error {
	if err := r.rec(call{name: "PermanentDelete", acct: e, folder: f, validity: v, uids: u}); err != nil {
		return err
	}
	return r.Demo.PermanentDelete(e, f, v, u)
}

func (r *recBackend) ListFolders(e string) ([]mail.FolderInfo, error) {
	if err := r.rec(call{name: "ListFolders", acct: e}); err != nil {
		return nil, err
	}
	return r.Demo.ListFolders(e)
}

// DownloadDir takes a moment, as looking at a disk does.
func (r *recBackend) DownloadDir() (string, error) {
	time.Sleep(20 * time.Millisecond)
	return r.Demo.DownloadDir()
}

func (r *recBackend) FolderStatus(e string, names []string) ([]mail.FolderCount, error) {
	r.rec(call{name: "FolderStatus", acct: e, index: len(names)})
	r.mu.Lock()
	g := r.gateFor[e]
	r.mu.Unlock()
	if g != nil {
		<-g
	}
	return r.Demo.FolderStatus(e, names)
}

func (r *recBackend) SaveAttachment(e, f string, v, uid uint32, idx int, dest string, ow bool) (string, error) {
	if err := r.rec(call{name: "SaveAttachment", acct: e, folder: f, validity: v, uids: []uint32{uid}, index: idx, dest: dest, overwrite: ow}); err != nil {
		return "", err
	}
	return r.Demo.SaveAttachment(e, f, v, uid, idx, dest, ow)
}

func (r *recBackend) SaveSettings(st core.Settings) error {
	if err := r.rec(call{name: "SaveSettings"}); err != nil {
		return err
	}
	return r.Demo.SaveSettings(st)
}

func (r *recBackend) OpenIn(e, f string, uid uint32) (*mail.Message, error) {
	r.rec(call{name: "OpenIn", acct: e, folder: f, uids: []uint32{uid}})
	return r.Demo.OpenIn(e, f, uid)
}

// newRecHarness is a harness over a recording backend (downloads go to a temp
// dir).
func newRecHarness(t *testing.T) (*composeHarness, *recBackend) {
	t.Helper()
	be := newRec()
	be.DownloadTo = t.TempDir()
	h := &composeHarness{harness: &harness{t: t, a: newTestApp(t, be)}, snd: &fakeSender{}, now: testNow}
	h.a.Now = func() time.Time { return h.now }
	h.a.SetSender(h.snd)
	h.a.Start()
	if err := h.a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	h.frame()
	h.frame()
	return h, be
}

// eventually runs frames until cond holds (false after 1 s).
func (h *composeHarness) eventually(cond func() bool) bool {
	deadline := time.Now().Add(time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		h.a.drain()
		h.frame()
		time.Sleep(time.Millisecond)
	}
	return true
}

func (h *composeHarness) idle() {
	h.t.Helper()
	if !h.eventually(func() bool {
		a := h.a
		return !a.acting && !a.loading && !a.opening && !a.foldersLoading && !a.countsLoading
	}) {
		h.t.Fatal("did not settle")
	}
	h.frame()
}

// press sends a keymap key and lets the result land.
func (h *composeHarness) pressKeys(ks ...string) {
	h.keys(ks...)
	h.idle()
}

// askSave presses S and waits for the question. It comes once the backend said
// which folder is the default, and nothing in the app shows that it is asked.
func (h *composeHarness) askSave() {
	h.t.Helper()
	h.keys("S")
	h.wait(func() bool { return h.a.pending != nil })
	h.idle()
}

func (h *composeHarness) cursorSummary() mail.Summary { return h.a.mails[h.a.cursorMail()] }

// openWithAttachments opens the first message that has attachments.
func openWithAttachments(h *composeHarness) {
	h.t.Helper()
	for i, m := range h.a.mails {
		if m.UID%5 == 2 {
			openMessage(h, i)
			if h.a.msg == nil || len(h.a.msg.atts) != 2 {
				h.t.Fatalf("message %d has no attachments", i)
			}
			return
		}
	}
	h.t.Fatal("no demo message with attachments")
}

// ---- folders ----

func TestFolderPanelListsFoldersWithLazyCounts(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	if len(a.folders) != len(demoFolders) {
		t.Fatalf("%d folders", len(a.folders))
	}
	if c := a.counts[inboxName]; c.Total != uint32(len(a.mails)) || c.Unread != uint32(a.unread) {
		t.Fatalf("inbox count %+v for %d mails %d unread", c, len(a.mails), a.unread)
	}
	if c := a.counts["Sent"]; c.Total != 3 {
		t.Fatalf("sent count %+v", c)
	}
	// One account, one STATUS call, only that account's folders.
	st := be.named("FolderStatus")
	if len(st) != 1 || st[0].acct != "ada@example.org" || st[0].index != len(demoFolders) {
		t.Fatalf("status calls %+v", st)
	}
	// Combined view: nothing is asked and nothing is kept.
	a.selectAll()
	h.idle()
	if a.counts != nil || a.folders != nil || len(be.named("FolderStatus")) != 1 {
		t.Fatalf("combined view keeps folder state: %v %v", a.counts, a.folders)
	}
	// Another account: its folders only.
	a.switchAccount("grace@work.example.org")
	h.idle()
	st = be.named("FolderStatus")
	if len(st) != 2 || st[1].acct != "grace@work.example.org" || a.foldersOf != "grace@work.example.org" {
		t.Fatalf("status calls %+v", st)
	}
	if a.counts[inboxName].Total != uint32(len(a.mails)) || a.counts["Sent"].Total != 0 {
		t.Fatalf("counts of the wrong account: %+v", a.counts)
	}
	h.frame() // the panel draws
}

func TestStaleFolderCountsAreDropped(t *testing.T) {
	be := newRec()
	gate := make(chan struct{})
	be.gateFor["ada@example.org"] = gate
	h := &composeHarness{harness: &harness{t: t, a: newTestApp(t, be)}, snd: &fakeSender{}, now: testNow}
	h.a.Start()
	a := h.a
	h.wait(func() bool { return len(be.named("FolderStatus")) == 1 })
	a.switchAccount("grace@work.example.org")
	h.wait(func() bool { return a.counts != nil })
	want := a.counts[inboxName].Total
	close(gate) // the answer for the first account arrives late
	time.Sleep(20 * time.Millisecond)
	a.drain()
	if a.counts[inboxName].Total != want || a.counts["Sent"].Total != 0 {
		t.Fatalf("stale counts landed: %+v", a.counts)
	}
	if a.countsLoading {
		t.Fatal("still waiting for counts")
	}
}

func TestSwitchingFoldersLoadsThatFolder(t *testing.T) {
	h, _ := newRecHarness(t)
	a := h.a
	a.setFolder("Sent")
	h.idle()
	if a.folder != "Sent" || len(a.mails) != 3 || a.folderTitle() != "sent" || a.mailLabel() != "sent — 3" {
		t.Fatalf("folder %q mails %d title %q label %q", a.folder, len(a.mails), a.folderTitle(), a.mailLabel())
	}
	// A message opens from that folder.
	a.openItem(a.firstRow())
	h.idle()
	if a.msg == nil || a.msg.folder != "Sent" {
		t.Fatalf("msg %+v", a.msg)
	}
	a.setFolder(inboxName)
	h.idle()
	if len(a.mails) != 22 || a.msg != nil {
		t.Fatalf("back to inbox: %d mails, msg %v", len(a.mails), a.msg)
	}
	// g n / g p walk the list.
	h.keys("g", "n")
	h.idle()
	if a.folder != "Drafts" {
		t.Fatalf("g n: %q", a.folder)
	}
	h.keys("g", "p")
	h.idle()
	h.keys("g", "p")
	h.idle()
	if a.folder != "Projects" {
		t.Fatalf("g p wraps to %q", a.folder)
	}
	h.keys("g", "i")
	h.idle()
	if a.folder != inboxName {
		t.Fatalf("g i: %q", a.folder)
	}
}

func TestAllInboxesStillWorks(t *testing.T) {
	h, _ := newRecHarness(t)
	a := h.a
	a.setFolder("Sent")
	h.idle()
	a.selectAll()
	h.idle()
	if !a.all || a.listFolder() != inboxName || len(a.mails) < 30 {
		t.Fatalf("all=%v folder=%q mails=%d", a.all, a.listFolder(), len(a.mails))
	}
	a.setFolder(inboxName) // the single inbox entry leaves the combined view
	h.idle()
	if a.all || a.active != "ada@example.org" || len(a.mails) != 22 {
		t.Fatalf("all=%v active=%q mails=%d", a.all, a.active, len(a.mails))
	}
}

// ---- actions ----

func TestEachActionCallsBackendWithValidityAndUIDs(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	m := h.cursorSummary()
	if m.UIDValidity == 0 {
		t.Fatal("summary without UIDVALIDITY")
	}
	check := func(c call, name string) {
		t.Helper()
		if c.name != name || c.acct != "ada@example.org" || c.folder != inboxName || c.validity != m.UIDValidity ||
			len(c.uids) != 1 || c.uids[0] != m.UID {
			t.Fatalf("%s call: %+v (want uid %d validity %d)", name, c, m.UID, m.UIDValidity)
		}
	}
	// u: the first message is unread -> read.
	h.pressKeys("u")
	c := be.named("SetSeen")
	if len(c) != 1 || !c[0].flag {
		t.Fatalf("SetSeen %+v", c)
	}
	check(c[0], "SetSeen")
	if h.cursorSummary().Unread {
		t.Fatal("row still unread")
	}
	// u again: back to unread.
	h.pressKeys("u")
	if c = be.named("SetSeen"); len(c) != 2 || c[1].flag || !h.cursorSummary().Unread {
		t.Fatalf("SetSeen %+v", c)
	}
	// s: star, then unstar.
	h.pressKeys("s")
	c = be.named("SetFlagged")
	check(c[0], "SetFlagged")
	if !c[0].flag || !h.cursorSummary().Flagged {
		t.Fatalf("not starred: %+v", c)
	}
	h.pressKeys("s")
	if c = be.named("SetFlagged"); len(c) != 2 || c[1].flag {
		t.Fatalf("not unstarred: %+v", c)
	}
	// e: archive.
	n := len(a.mails)
	h.pressKeys("e")
	check(be.named("Archive")[0], "Archive")
	if len(a.mails) != n-1 || a.status != "archived" {
		t.Fatalf("mails %d status %q", len(a.mails), a.status)
	}
	// d: delete moves to Trash, reversible, no question.
	m = h.cursorSummary()
	h.pressKeys("d")
	check(be.named("Delete")[0], "Delete")
	if a.pending != nil || a.status != "moved to Trash" || len(be.named("PermanentDelete")) != 0 {
		t.Fatalf("pending %v status %q", a.pending, a.status)
	}
	// m: the picker, then Enter on the first folder (Drafts).
	m = h.cursorSummary()
	h.keys("m")
	if a.move == nil {
		t.Fatal("m did not open the folder picker")
	}
	h.frame()
	h.press(key.NameReturn)
	h.idle()
	mv := be.named("Move")
	if len(mv) != 1 || mv[0].to != "Drafts" || a.move != nil {
		t.Fatalf("move %+v", mv)
	}
	check(mv[0], "Move")
	if a.status != "moved to drafts" {
		t.Fatalf("status %q", a.status)
	}
}

func TestDeleteKeepsTheCursorOnTheNextMessage(t *testing.T) {
	h, _ := newRecHarness(t)
	a := h.a
	a.placeCursor(3)
	h.frame()
	idx := a.cursorMail()
	want := a.mails[idx+1].UID
	h.pressKeys("d")
	if a.cursorMail() != idx || a.mails[idx].UID != want {
		t.Fatalf("cursor at %d on uid %d, want uid %d at %d", a.cursorMail(), a.mails[a.cursorMail()].UID, want, idx)
	}
	// The open message goes away with it.
	h.keys("Enter")
	h.idle()
	if a.msg == nil {
		t.Fatal("not open")
	}
	h.pressKeys("d")
	if a.msg != nil || a.sel.ok {
		t.Fatal("the deleted message is still open")
	}
}

func TestReaderActionsTargetTheOpenMessage(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	openMessage(h, 1)
	open := a.mails[1]
	a.list.SetCursor(a.firstRow()) // the cursor is elsewhere
	a.focus = areaReader
	h.pressKeys("s")
	c := be.named("SetFlagged")
	if len(c) != 1 || c[0].uids[0] != open.UID {
		t.Fatalf("acted on %+v, want uid %d", c, open.UID)
	}
}

func TestPermanentDeleteInTrashNeedsConfirm(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	h.pressKeys("d") // one message to Trash
	a.setFolder("Trash")
	h.idle()
	if !a.inTrash() || len(a.mails) != 1 {
		t.Fatalf("trash: %v %d", a.inTrash(), len(a.mails))
	}
	uid := a.mails[0].UID
	// d asks; Escape says no and nothing is called.
	h.pressKeys("d")
	if a.pending == nil || !strings.Contains(a.pending.title, "delete 1 message permanently") {
		t.Fatalf("pending %+v", a.pending)
	}
	h.pressKeys("Escape")
	if a.pending != nil || len(be.named("PermanentDelete")) != 0 || len(a.mails) != 1 {
		t.Fatal("Escape did not cancel cleanly")
	}
	// Other keys do nothing behind the question.
	h.pressKeys("d")
	h.pressKeys("e")
	if len(be.named("Archive")) != 0 || a.pending == nil {
		t.Fatal("a key worked behind the question")
	}
	// y says yes.
	h.pressKeys("y")
	pd := be.named("PermanentDelete")
	if len(pd) != 1 || pd[0].folder != "Trash" || pd[0].uids[0] != uid || pd[0].validity != demoValidity {
		t.Fatalf("PermanentDelete %+v", pd)
	}
	if len(a.mails) != 0 || a.status != "deleted permanently" {
		t.Fatalf("mails %d status %q", len(a.mails), a.status)
	}
}

func TestBatchActionsAskAndNameTheCount(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	h.keys("v")
	h.keys("t")
	h.keys("j")
	h.keys("t")
	if !a.selecting || len(a.marks) != 2 || a.statusLine(h.gtx).Mode != "SELECT" {
		t.Fatalf("selecting=%v marks=%d", a.selecting, len(a.marks))
	}
	u1, u2 := a.mails[0].UID, a.mails[1].UID
	h.pressKeys("e")
	if a.pending == nil || a.pending.title != "archive 2 messages?" || len(be.named("Archive")) != 0 {
		t.Fatalf("pending %+v", a.pending)
	}
	h.pressKeys("Escape")
	if a.pending != nil || len(be.named("Archive")) != 0 || len(a.marks) != 2 {
		t.Fatal("Escape should cancel without calling and keep the ticks")
	}
	// Even a plain delete (to Trash) asks for ticked messages.
	h.pressKeys("d")
	if a.pending == nil || a.pending.title != "move 2 messages to Trash?" || len(be.named("Delete")) != 0 {
		t.Fatalf("pending %+v", a.pending)
	}
	h.pressKeys("Escape")
	h.pressKeys("e")
	h.pressKeys("y")
	ar := be.named("Archive")
	if len(ar) != 1 || len(ar[0].uids) != 2 || ar[0].uids[0] != u1 || ar[0].uids[1] != u2 {
		t.Fatalf("Archive %+v", ar)
	}
	if a.selecting || len(a.marks) != 0 || a.status != "2 messages archived" {
		t.Fatalf("selecting=%v marks=%d status %q", a.selecting, len(a.marks), a.status)
	}
}

func TestBatchAcrossAccountsMakesOneCallPerAccount(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	a.selectAll()
	h.idle()
	h.keys("A")
	if len(a.marks) != len(a.mails) {
		t.Fatalf("%d ticked of %d", len(a.marks), len(a.mails))
	}
	h.pressKeys("s")
	if a.pending == nil || !strings.HasPrefix(a.pending.title, "star ") {
		t.Fatalf("pending %+v", a.pending)
	}
	h.pressKeys("y")
	c := be.named("SetFlagged")
	if len(c) != 3 {
		t.Fatalf("%d calls, want one per account: %+v", len(c), c)
	}
	seen := map[string]bool{}
	total := 0
	for _, x := range c {
		seen[x.acct] = true
		total += len(x.uids)
		if x.folder != inboxName || x.validity != demoValidity {
			t.Fatalf("call %+v", x)
		}
	}
	if len(seen) != 3 || total != len(a.mails) {
		t.Fatalf("accounts %v uids %d of %d", seen, total, len(a.mails))
	}
}

func TestUIDValidityErrorRefreshesAndExplains(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	be.errs["Archive"] = []error{mail.ErrUIDValidity}
	lists := len(be.named("ListFolders"))
	n := len(a.mails)
	h.pressKeys("e")
	if !a.statusErr || !strings.Contains(a.status, "folder changed on the server") {
		t.Fatalf("status %q", a.status)
	}
	if len(a.mails) != n {
		t.Fatal("the list changed although nothing was archived")
	}
	if len(be.named("ListFolders")) != lists+1 {
		t.Fatal("folder list not refreshed")
	}
	for _, bad := range []string{"@", "example", "127.0.0.1"} {
		if strings.Contains(a.status, bad) {
			t.Fatalf("status leaks %q: %q", bad, a.status)
		}
	}
}

func TestHumanErrorTexts(t *testing.T) {
	for _, e := range []error{mail.ErrNoSafeExpunge, mail.ErrNotTrash, mail.ErrInTrash, mail.ErrNoFolder, mail.ErrSameFolder,
		mail.ErrExists, mail.ErrSymlink, mail.ErrNoAttachment, errors.New("dial tcp 10.1.2.3:993: connection refused for bob@example.org")} {
		s := actionErrText(e, "archive")
		if s == "" || strings.Contains(s, "bob@") || strings.Contains(s, "10.1.2.3") {
			t.Errorf("%v -> %q", e, s)
		}
	}
}

func TestActionsOffOutsideTheMailView(t *testing.T) {
	h, be := newRecHarness(t)
	h.a.view = viewSettings
	h.frame()
	for _, k := range []string{"d", "e", "u", "s", "m", "v", "t", "A"} {
		h.keys(k)
	}
	h.a.view = viewMail
	h.a.openCompose(nil)
	h.a.compose.focus = focusNone
	h.frame()
	for _, k := range []string{"d", "e", "u", "s", "m"} {
		h.keys(k)
	}
	for _, c := range be.calls { // only the queries made at start
		if c.name != "ListFolders" && c.name != "FolderStatus" {
			t.Fatalf("an action ran outside the mail view: %+v", c)
		}
	}
	if h.a.selecting || h.a.move != nil {
		t.Fatal("select mode or picker opened")
	}
}

func TestMoveEscapeCancelsWithoutCalling(t *testing.T) {
	h, be := newRecHarness(t)
	h.keys("m")
	h.frame()
	if h.a.move == nil {
		t.Fatal("no picker")
	}
	h.press(key.NameEscape)
	h.frame()
	if h.a.move != nil || len(be.named("Move")) != 0 {
		t.Fatalf("move=%v calls=%v", h.a.move, be.named("Move"))
	}
	// A batch move asks once more after the folder is picked.
	h.keys("A")
	h.keys("m")
	h.frame()
	h.press(key.NameDownArrow)
	h.press(key.NameReturn)
	h.frame()
	if h.a.pending == nil || !strings.Contains(h.a.pending.title, "to sent?") || len(be.named("Move")) != 0 {
		t.Fatalf("pending %+v", h.a.pending)
	}
	h.pressKeys("Escape")
	if len(be.named("Move")) != 0 || h.a.pending != nil {
		t.Fatal("cancel called the backend")
	}
}

// ---- attachments ----

func TestAttachmentsSaveAndOverwriteFlow(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	openWithAttachments(h)
	if a.msg.atts[1].Name != "notes.txt" {
		t.Fatalf("name not sanitized: %q", a.msg.atts[1].Name)
	}
	h.keys("n")
	if a.reader.att != 1 {
		t.Fatalf("att %d", a.reader.att)
	}
	h.askSave()
	p := a.pending
	if p == nil || p.input == nil || p.title != "save this attachment?" || !strings.Contains(p.details[0], "notes.txt") {
		t.Fatalf("pending %+v", p)
	}
	if p.input.Text() != be.DownloadTo {
		t.Fatalf("default folder %q", p.input.Text())
	}
	if len(be.named("SaveAttachment")) != 0 {
		t.Fatal("saved before the answer")
	}
	// Escape: nothing saved.
	h.pressKeys("Escape")
	if a.pending != nil || len(be.named("SaveAttachment")) != 0 {
		t.Fatal("Escape did not cancel")
	}
	// First save works and shows the path.
	h.askSave()
	h.pressKeys("y")
	sv := be.named("SaveAttachment")
	if len(sv) != 1 || sv[0].overwrite || sv[0].index != 1 || sv[0].dest != "" || sv[0].validity != demoValidity {
		t.Fatalf("save %+v", sv)
	}
	want := filepath.Join(be.DownloadTo, "notes.txt")
	if a.status != "saved to "+want {
		t.Fatalf("status %q", a.status)
	}
	// Saving again hits ErrExists: a second bar, nothing overwritten yet.
	h.askSave()
	h.pressKeys("y")
	if a.pending == nil || !strings.Contains(a.pending.title, "already exists") || len(be.named("SaveAttachment")) != 2 {
		t.Fatalf("pending %+v calls %d", a.pending, len(be.named("SaveAttachment")))
	}
	h.pressKeys("Escape")
	if len(be.named("SaveAttachment")) != 2 {
		t.Fatal("cancel saved")
	}
	h.askSave()
	h.pressKeys("y")
	h.pressKeys("y")
	sv = be.named("SaveAttachment")
	if len(sv) != 4 || !sv[3].overwrite || sv[2].overwrite {
		t.Fatalf("calls %+v", sv)
	}
	if a.status != "saved to "+want {
		t.Fatalf("status %q", a.status)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatal(err)
	}
}

func TestAttachmentTypedFolderAndSymlinkError(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	openWithAttachments(h)
	elsewhere := t.TempDir()
	h.askSave()
	a.pending.input.SetText(elsewhere)
	h.pressKeys("y")
	sv := be.named("SaveAttachment")
	if len(sv) != 1 || sv[0].dest != elsewhere || sv[0].index != 0 {
		t.Fatalf("save %+v", sv)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "quarterly report.pdf")); err != nil {
		t.Fatal(err)
	}
	// A symbolic link is a final error: no second bar.
	be.errs["SaveAttachment"] = []error{mail.ErrSymlink}
	h.askSave()
	h.pressKeys("y")
	if a.pending != nil || !a.statusErr || !strings.Contains(a.status, "symbolic link") {
		t.Fatalf("pending %v status %q", a.pending, a.status)
	}
}

func TestReaderDrawsAttachmentsAndBars(t *testing.T) {
	h, _ := newRecHarness(t)
	openWithAttachments(h)
	h.frame()
	h.askSave()
	h.frame()
	h.a.cancelPending()
	h.keys("A")
	h.keys("e")
	h.frame()
	h.keys("Escape")
	h.keys("m")
	h.frame()
}

// ---- settings ----

func TestMarkReadOnOpenDefaultOffAndOnlyBySetting(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	if a.settings.MarkReadOnOpen {
		t.Fatal("default must be off")
	}
	i := a.firstRow()
	for ; i < len(a.items); i++ {
		if !a.items[i].Divider && a.mails[a.items[i].Index].Unread {
			break
		}
	}
	idx := a.items[i].Index
	a.list.SetCursor(i)
	a.openItem(i)
	h.idle()
	if !a.mails[idx].Unread || len(be.named("SetSeen")) != 0 {
		t.Fatal("opening marked the message read")
	}
	// Turn the setting on through the backend, as the settings screen does.
	be.SaveSettings(core.Settings{MarkReadOnOpen: true})
	a.loadSettings()
	h.eventually(func() bool { return a.settings.MarkReadOnOpen })
	a.openItem(i)
	h.idle()
	if a.mails[idx].Unread {
		t.Fatal("with the setting on the row stays unread")
	}
	if len(be.named("SetSeen")) != 0 {
		t.Fatal("the UI itself must never call SetSeen on open (the backend does it)")
	}
	if st, _ := be.Demo.Inbox("ada@example.org"); st[idx].Unread {
		t.Fatal("backend did not mark it read")
	}
}

func TestSettingsToggleKeepsOtherSettings(t *testing.T) {
	h, be := newRecHarness(t)
	a := h.a
	be.SaveSettings(core.Settings{Theme: "x", DownloadDir: "/data/dl"})
	a.loadSettings()
	h.eventually(func() bool { return a.settings.DownloadDir == "/data/dl" })
	a.view = viewSettings
	h.frame()
	h.frame()
	h.eventually(func() bool { return a.set.prefsSaved && a.set.dlDir.Text() == "/data/dl" })
	a.set.markRead.Checked = true
	h.frame()
	h.eventually(func() bool { st, _ := be.LoadSettings(); return st.MarkReadOnOpen })
	st, _ := be.LoadSettings()
	if st.Theme != "x" || st.DownloadDir != "/data/dl" || !st.MarkReadOnOpen {
		t.Fatalf("settings %+v", st)
	}
	// Picking a theme must not wipe the new settings either.
	a.set.pickTheme("default")
	h.eventually(func() bool { st, _ := be.LoadSettings(); return st.Theme == "default" })
	st, _ = be.LoadSettings()
	if st.Theme != "default" || st.DownloadDir != "/data/dl" || !st.MarkReadOnOpen {
		t.Fatalf("after theme: %+v", st)
	}
	// The download folder: relative paths are refused, absolute ones saved.
	a.set.dlDir.SetText("relative/dir")
	a.set.saveDownloadDir()
	if !a.statusErr {
		t.Fatal("relative path accepted")
	}
	a.set.dlDir.SetText("/data/other")
	a.set.saveDownloadDir()
	h.eventually(func() bool { st, _ := be.LoadSettings(); return st.DownloadDir == "/data/other" })
}

// ---- key table ----

func init() {
	flip := func(get func(m mail.Summary) bool) func(h *composeHarness) func() bool {
		return func(h *composeHarness) func() bool {
			uid := h.cursorSummary().UID
			find := func() bool {
				for _, m := range h.a.mails {
					if m.UID == uid {
						return get(m)
					}
				}
				return false
			}
			before := find()
			return func() bool { return h.eventually(func() bool { return find() != before }) }
		}
	}
	gone := func(h *composeHarness) func() bool {
		n := len(h.a.mails)
		return func() bool { return h.eventually(func() bool { return len(h.a.mails) == n-1 }) }
	}
	keyEffects[ActToggleRead] = flip(func(m mail.Summary) bool { return m.Unread })
	keyEffects[ActStar] = flip(func(m mail.Summary) bool { return m.Flagged })
	keyEffects[ActArchive] = gone
	keyEffects[ActDelete] = gone
	keyEffects[ActMove] = func(h *composeHarness) func() bool { return func() bool { return h.a.move != nil } }
	keyEffects[ActSelectMode] = func(h *composeHarness) func() bool { return func() bool { return h.a.selecting } }
	keyEffects[ActTickRow] = func(h *composeHarness) func() bool { return func() bool { return len(h.a.marks) == 1 } }
	keyEffects[ActTickAll] = func(h *composeHarness) func() bool {
		return func() bool { return len(h.a.marks) == len(h.a.mails) && len(h.a.mails) > 0 }
	}
	keyEffects[ActConfirm] = func(h *composeHarness) func() bool {
		h.a.ask(&pendingBar{title: "go?", yes: func(a *App) { a.say("said yes", false) }})
		h.frame()
		return func() bool { return h.a.status == "said yes" && h.a.pending == nil }
	}
	keyEffects[ActNextAtt] = func(h *composeHarness) func() bool {
		openWithAttachments(h)
		return func() bool { return h.a.reader.att == 1 }
	}
	keyEffects[ActPrevAtt] = func(h *composeHarness) func() bool {
		openWithAttachments(h)
		return func() bool { return h.a.reader.att == 1 } // 0 wraps to the last
	}
	keyEffects[ActSaveAtt] = func(h *composeHarness) func() bool {
		openWithAttachments(h)
		return func() bool { return h.eventually(func() bool { return h.a.pending != nil }) }
	}
	keyEffects[ActNextFolder] = func(h *composeHarness) func() bool {
		return func() bool { return h.eventually(func() bool { return h.a.folder == "Drafts" }) }
	}
	keyEffects[ActPrevFolder] = func(h *composeHarness) func() bool {
		return func() bool { return h.eventually(func() bool { return h.a.folder == "Projects" }) }
	}
	keyEffects[ActInbox] = func(h *composeHarness) func() bool {
		h.a.setFolder("Sent")
		h.idle()
		return func() bool {
			return h.eventually(func() bool { return h.a.folder == inboxName && h.a.listFolder() == inboxName && !h.a.loading })
		}
	}
}
