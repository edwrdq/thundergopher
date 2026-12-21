package screens

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/theme"
)

var testNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.Local)

func newTestApp(t *testing.T, be Backend) *App {
	t.Helper()
	a := New(be)
	a.Now = func() time.Time { return testNow }
	a.Env.Shaper = fonts.NewShaper()
	a.SetTheme(theme.Default(), nil)
	return a
}

func demoNoLatency() *Demo {
	d := NewDemo(testNow)
	d.Latency = 0
	return d
}

// ---- dates ----

func TestBucket(t *testing.T) {
	at := func(days int, h int) time.Time {
		return time.Date(2026, 12, 19-days, h, 0, 0, 0, time.Local)
	}
	cases := []struct {
		d    time.Time
		want Bucket
	}{
		{at(0, 0), BucketToday},
		{at(0, 23), BucketToday},
		{at(-1, 9), BucketToday}, // future counts as today
		{at(1, 23), BucketYesterday},
		{at(2, 0), BucketWeek},
		{at(6, 12), BucketWeek},
		{at(7, 12), BucketOlder},
		{at(40, 12), BucketOlder},
	}
	for _, c := range cases {
		if got := BucketOf(c.d, testNow); got != c.want {
			t.Errorf("BucketOf(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestWithDividersGroupsAndKeepsIndexes(t *testing.T) {
	d := NewDemo(testNow)
	mails, _ := d.Inbox("ada@example.org")
	items := WithDividers(mails, testNow)
	var labels []Bucket
	rows := 0
	for _, it := range items {
		if it.Divider {
			labels = append(labels, it.Label)
			continue
		}
		if it.Index != rows {
			t.Fatalf("row %d has Index %d: dividers must not shift indexes", rows, it.Index)
		}
		rows++
	}
	if rows != len(mails) {
		t.Fatalf("rows = %d, want %d", rows, len(mails))
	}
	want := []Bucket{BucketToday, BucketYesterday, BucketWeek, BucketOlder}
	if len(labels) != len(want) {
		t.Fatalf("dividers = %v, want %v", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Fatalf("dividers = %v, want %v", labels, want)
		}
	}
	if !items[0].Divider {
		t.Fatal("the list must start with a divider")
	}
}

func TestShortDate(t *testing.T) {
	if got := ShortDate(time.Date(2026, 12, 19, 9, 41, 0, 0, time.Local), testNow); got != "9:41 AM" {
		t.Errorf("today: %q", got)
	}
	if got := ShortDate(time.Date(2026, 12, 18, 9, 41, 0, 0, time.Local), testNow); got != "Dec 18" {
		t.Errorf("older: %q", got)
	}
}

// ---- cursor ----

func TestCursorSkipsDividers(t *testing.T) {
	a := newTestApp(t, demoNoLatency())
	a.Start()
	if err := a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !a.items[0].Divider {
		t.Fatal("expected a divider first")
	}
	if a.list.Cursor != 1 {
		t.Fatalf("cursor starts at %d, want the first row (1)", a.list.Cursor)
	}
	for step := 0; step < len(a.items)+3; step++ {
		a.list.HandleKey("J", len(a.items))
		if a.items[a.list.Cursor].Divider {
			t.Fatalf("cursor landed on a divider at %d", a.list.Cursor)
		}
	}
	if a.cursorMail() != len(a.mails)-1 {
		t.Fatalf("cursor stops at mail %d, want the last (%d)", a.cursorMail(), len(a.mails)-1)
	}
	for step := 0; step < len(a.items)+3; step++ {
		a.list.HandleKey("K", len(a.items))
		if a.items[a.list.Cursor].Divider {
			t.Fatalf("cursor landed on a divider at %d going up", a.list.Cursor)
		}
	}
	if a.cursorMail() != 0 {
		t.Fatalf("cursor stops at mail %d going up, want 0", a.cursorMail())
	}
}

// ---- stale results ----

// gated is a Backend whose Inbox/Search/Open block until the test releases them.
type gated struct {
	*Demo
	mu      sync.Mutex
	waiters map[string]chan struct{}
	started chan string
}

func newGated() *gated {
	return &gated{Demo: demoNoLatency(), waiters: map[string]chan struct{}{}, started: make(chan string, 16)}
}

func (g *gated) gate(name string) {
	g.mu.Lock()
	ch := g.waiters[name]
	if ch == nil {
		ch = make(chan struct{})
		g.waiters[name] = ch
	}
	g.mu.Unlock()
	g.started <- name
	<-ch
}

func (g *gated) release(name string) {
	g.mu.Lock()
	ch := g.waiters[name]
	if ch == nil {
		ch = make(chan struct{})
		g.waiters[name] = ch
	}
	g.mu.Unlock()
	close(ch)
}

func (g *gated) Inbox(email string) ([]mail.Summary, error) {
	g.gate("inbox:" + email)
	return g.Demo.Inbox(email)
}

func (g *gated) Search(email, q string) ([]mail.Summary, error) {
	g.gate("search:" + q)
	return g.Demo.Search(email, q)
}

func (g *gated) OpenIn(email, folder string, uid uint32) (*mail.Message, error) {
	g.gate("open:" + email + ":" + string(rune('0'+uid%10)))
	return g.Demo.OpenIn(email, folder, uid)
}

func (g *gated) InboxAll() ([]mail.Summary, error) { return g.Demo.InboxAll() }

// waitStarted waits for the backend call name to begin, draining the app's
// queue meanwhile (an accounts result must be applied before the inbox call).
func waitStarted(t *testing.T, g *gated, name string, a ...*App) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		for _, x := range a {
			x.drain()
		}
		select {
		case got := <-g.started:
			if got != name {
				t.Fatalf("started %q, want %q", got, name)
			}
			return
		case <-deadline:
			t.Fatalf("%q never started", name)
		case <-time.After(time.Millisecond):
		}
	}
}

func TestStaleListResultIsDropped(t *testing.T) {
	g := newGated()
	a := newTestApp(t, g)
	a.Start()
	// Accounts load, then the first inbox request blocks.
	waitStarted(t, g, "inbox:ada@example.org", a)
	// Switch account while it is in flight, then drain: second request.
	a.drain()
	a.switchAccount("grace@work.example.org")
	waitStarted(t, g, "inbox:grace@work.example.org")
	// The newer request answers first.
	g.release("inbox:grace@work.example.org")
	deadline := time.Now().Add(2 * time.Second)
	for a.loading && time.Now().Before(deadline) {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	if a.loading {
		t.Fatal("newer request never landed")
	}
	want := len(a.mails)
	first := a.mails[0].Subject
	// Now the stale answer arrives: it must change nothing.
	g.release("inbox:ada@example.org")
	time.Sleep(50 * time.Millisecond)
	a.drain()
	if len(a.mails) != want || a.mails[0].Subject != first || a.loading {
		t.Fatalf("stale inbox replaced the newer one: %d mails, first %q", len(a.mails), a.mails[0].Subject)
	}
	if a.active != "grace@work.example.org" {
		t.Fatalf("active = %q", a.active)
	}
}

func TestStaleSearchResultIsDropped(t *testing.T) {
	d := demoNoLatency()
	g := &gated{Demo: d, waiters: map[string]chan struct{}{}, started: make(chan string, 16)}
	a := newTestApp(t, &openGate{gated: g})
	a.Start()
	if err := a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	// Type "foo", then "grace" before foo answers.
	a.search.SetText("foo")
	a.submitSearch()
	waitStarted(t, g, "search:foo")
	a.search.SetText("grace")
	a.submitSearch()
	waitStarted(t, g, "search:grace")
	g.release("search:grace")
	deadline := time.Now().Add(2 * time.Second)
	for a.loading && time.Now().Before(deadline) {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	n := len(a.mails)
	if n == 0 {
		t.Fatal("search for grace found nothing")
	}
	g.release("search:foo")
	time.Sleep(50 * time.Millisecond)
	a.drain()
	if len(a.mails) != n || a.query != "grace" {
		t.Fatalf("stale search landed: %d mails (want %d), query %q", len(a.mails), n, a.query)
	}
}

// openGate lets the first Inbox (initial load) through and gates only searches.
type openGate struct{ *gated }

func (o *openGate) Inbox(email string) ([]mail.Summary, error) { return o.gated.Demo.Inbox(email) }

func TestStaleOpenResultIsDropped(t *testing.T) {
	d := demoNoLatency()
	g := &gated{Demo: d, waiters: map[string]chan struct{}{}, started: make(chan string, 16)}
	a := newTestApp(t, &openGate{gated: g})
	a.Start()
	if err := a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	// Open mail 1 (uid 1001), then mail 2 (uid 1002) before the first answers.
	rowOf := func(mailIdx int) int {
		for i, it := range a.items {
			if !it.Divider && it.Index == mailIdx {
				return i
			}
		}
		t.Fatal("no row")
		return -1
	}
	a.openItem(rowOf(1))
	waitStarted(t, g, "open:ada@example.org:1")
	a.openItem(rowOf(2))
	waitStarted(t, g, "open:ada@example.org:2")
	g.release("open:ada@example.org:2")
	deadline := time.Now().Add(2 * time.Second)
	for a.msg == nil && time.Now().Before(deadline) {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	if a.msg == nil {
		t.Fatal("second message never landed")
	}
	title := a.msg.Title()
	g.release("open:ada@example.org:1")
	time.Sleep(50 * time.Millisecond)
	a.drain()
	if a.msg.Title() != title || a.opening {
		t.Fatalf("stale message replaced the newer one: %q", a.msg.Title())
	}
	// Closing drops an in-flight open too.
	a.closeMessage()
	if a.sel.ok || a.msg != nil {
		t.Fatal("closeMessage left state behind")
	}
}

// ---- plain view marker ----

func TestPlainViewMarker(t *testing.T) {
	plain := newMessageView(&mail.Message{Subject: "s", Text: "hello\nworld"})
	if plain.Marker() != "" || plain.FromHTML {
		t.Fatalf("plain-text mail must not show the marker: %q", plain.Marker())
	}
	html := newMessageView(&mail.Message{Subject: "s", HTML: "<p>hello <b>there</b></p>"})
	if html.Marker() != PlainViewMarker || !html.FromHTML {
		t.Fatalf("HTML-only mail must show the marker, got %q", html.Marker())
	}
	if !strings.Contains(html.Body, "hello") || strings.Contains(html.Body, "<") {
		t.Fatalf("HTML body not converted: %q", html.Body)
	}
	both := newMessageView(&mail.Message{Text: "text part", HTML: "<p>html part</p>"})
	if both.Marker() != "" || both.Body != "text part" {
		t.Fatalf("text part must win: %q %q", both.Marker(), both.Body)
	}
	if (&messageView{}).Title() != "(no subject)" {
		t.Fatal("empty subject title")
	}
}

func TestBodyBlocks(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 100; i++ {
		b.WriteString("line\r\n")
	}
	mv := newMessageView(&mail.Message{Text: b.String()})
	if len(mv.blocks) < 4 {
		t.Fatalf("body not split into blocks: %d", len(mv.blocks))
	}
	if strings.Contains(mv.Body, "\r") {
		t.Fatal("carriage returns left in body")
	}
}

// ---- demo backend ----

func TestDemoSanity(t *testing.T) {
	d := demoNoLatency()
	accts, _ := d.Accounts()
	if len(accts) < 2 || len(accts) > 3 {
		t.Fatalf("%d accounts", len(accts))
	}
	for _, a := range accts {
		if !strings.HasSuffix(a.Email, "example.org") {
			t.Errorf("non example.org address %q", a.Email)
		}
	}
	all, _ := d.InboxAll()
	if len(all) < 35 || len(all) > 45 {
		t.Fatalf("%d fake summaries, want about 40", len(all))
	}
	unread, htmlOnly := 0, 0
	for i, m := range all {
		if m.Unread {
			unread++
		}
		if i > 0 && m.Date.After(all[i-1].Date) {
			t.Fatal("InboxAll not newest first")
		}
		if m.Account == "" {
			t.Fatal("InboxAll must set Account")
		}
		msg, err := d.Open(m.Account, m.UID)
		if err != nil {
			t.Fatal(err)
		}
		if msg.Text == "" && msg.HTML != "" {
			htmlOnly++
		}
	}
	if unread == 0 || htmlOnly == 0 {
		t.Fatalf("need unread (%d) and HTML-only (%d) mail", unread, htmlOnly)
	}
	buckets := map[Bucket]bool{}
	for _, m := range all {
		buckets[BucketOf(m.Date, testNow)] = true
	}
	if len(buckets) != 4 {
		t.Fatalf("demo dates cover %d buckets, want 4", len(buckets))
	}
	if _, err := d.Open("ada@example.org", 99999); err == nil {
		t.Fatal("unknown uid must fail")
	}
	// Save, edit (blank password keeps), delete.
	n := config.Account{Name: "x", Email: "New@Example.org", IMAPHost: "h", IMAPPort: 1}
	if err := d.SaveAccount(n, ""); err == nil {
		t.Fatal("new account without password must fail")
	}
	if err := d.SaveAccount(n, "pw"); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveAccount(n, ""); err != nil {
		t.Fatalf("edit with blank password: %v", err)
	}
	if got, _ := d.Accounts(); len(got) != len(accts)+1 {
		t.Fatal("account not added")
	}
	if err := d.DeleteAccount("new@example.org"); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteAccount("new@example.org"); err == nil {
		t.Fatal("second delete must fail")
	}
	if err := d.SaveSettings(core.Settings{Theme: "x"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := d.LoadSettings(); s.Theme != "x" {
		t.Fatal("settings not kept")
	}
}

// ---- app flows ----

func TestSearchFlow(t *testing.T) {
	a := newTestApp(t, demoNoLatency())
	a.Start()
	if err := a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	inbox := len(a.mails)
	a.search.SetText("grace")
	a.submitSearch()
	if err := a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	if a.query != "grace" || len(a.mails) == 0 || len(a.mails) >= inbox {
		t.Fatalf("search: query %q, %d mails of %d", a.query, len(a.mails), inbox)
	}
	if got := a.mailLabel(); !strings.HasPrefix(got, "results: grace — ") {
		t.Fatalf("label %q", got)
	}
	a.search.SetText("zzzz-nothing")
	a.submitSearch()
	a.settle(2 * time.Second)
	if len(a.mails) != 0 || a.mailLabel() != "results: zzzz-nothing — 0" {
		t.Fatalf("no-match state: %d mails, label %q", len(a.mails), a.mailLabel())
	}
	a.clearSearch()
	a.settle(2 * time.Second)
	if a.query != "" || len(a.mails) != inbox || a.search.Text() != "" {
		t.Fatalf("clear: query %q, %d mails, text %q", a.query, len(a.mails), a.search.Text())
	}
	// All-accounts mode cannot search.
	a.selectAll()
	a.settle(2 * time.Second)
	a.search.SetText("x")
	a.submitSearch()
	if a.query != "" || !a.statusErr || !strings.Contains(a.status, "one account") {
		t.Fatalf("all-accounts search: query %q status %q", a.query, a.status)
	}
	if !strings.HasPrefix(a.mailLabel(), "all accounts — ") {
		t.Fatalf("label %q", a.mailLabel())
	}
}

func TestSaveAndDeleteFlow(t *testing.T) {
	a := newTestApp(t, demoNoLatency())
	a.Start()
	a.settle(2 * time.Second)
	s := &a.set
	s.email.SetText("kim@example.org")
	s.name.SetText("kim")
	s.submit()
	for i := 0; i < 200 && s.saving; i++ {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	if s.formErr == "" {
		t.Fatal("a new account without a password must show an error")
	}
	s.pw.SetText("pw")
	s.submit()
	for i := 0; i < 200 && s.saving; i++ {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	a.settle(2 * time.Second)
	if len(a.accounts) != 4 || s.formErr != "" || s.pw.Text() != "" {
		t.Fatalf("after save: %d accounts, err %q, pw %q", len(a.accounts), s.formErr, s.pw.Text())
	}
	s.doDelete("kim@example.org")
	for i := 0; i < 200 && s.deleting; i++ {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	a.settle(2 * time.Second)
	if len(a.accounts) != 3 {
		t.Fatalf("after delete: %d accounts", len(a.accounts))
	}
	// Deleting the active account moves off it.
	s.doDelete(a.active)
	for i := 0; i < 200 && s.deleting; i++ {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	a.settle(2 * time.Second)
	if len(a.accounts) != 2 || core2idx(a) < 0 {
		t.Fatalf("active %q not in %v", a.active, a.accounts)
	}
}

func core2idx(a *App) int { return a.activeIndex() }

type failing struct {
	*Demo
}

func (f failing) Inbox(string) ([]mail.Summary, error) {
	return nil, errors.New("dial tcp: connection refused")
}

func TestListErrorCopy(t *testing.T) {
	a := newTestApp(t, failing{demoNoLatency()})
	a.Start()
	a.settle(2 * time.Second)
	if a.listErr == "" || !strings.Contains(mailErrorText(a.listErr), "Proton Bridge") {
		t.Fatalf("listErr %q", a.listErr)
	}
	if mailErrorText("boom") != "couldn't load mail" {
		t.Fatal("generic error text")
	}
}

// ---- keys, through a real input router ----

type harness struct {
	t   *testing.T
	a   *App
	r   input.Router
	ops op.Ops
	gtx layout.Context
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, a: newTestApp(t, demoNoLatency())}
	h.a.Start()
	if err := h.a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	h.frame()
	h.frame()
	return h
}

func (h *harness) frame() {
	h.ops.Reset()
	h.gtx = layout.Context{
		Ops:         &h.ops,
		Now:         time.Now(),
		Source:      h.r.Source(),
		Constraints: layout.Exact(image.Pt(1280, 800)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	h.a.Layout(h.gtx)
	h.r.Frame(&h.ops)
}

func (h *harness) press(name key.Name) {
	h.r.Queue(key.Event{Name: name, State: key.Press}, key.Event{Name: name, State: key.Release})
	h.frame()
	h.frame()
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		name := key.Name(strings.ToUpper(string(r)))
		h.r.Queue(key.Event{Name: name, State: key.Press}, key.EditEvent{Range: key.Range{Start: len([]rune(h.a.search.Text())), End: len([]rune(h.a.search.Text()))}, Text: string(r)})
		h.frame()
		h.frame()
	}
}

func TestGlobalKeysWithNothingFocused(t *testing.T) {
	h := newHarness(t)
	a := h.a
	if a.list.Focused(h.gtx) || a.search.Focused(h.gtx) {
		t.Fatal("expected nothing focused")
	}
	c0 := a.cursorMail()
	h.press("J")
	if a.cursorMail() != c0+1 {
		t.Fatalf("j: cursor %d -> %d", c0, a.cursorMail())
	}
	h.press("J")
	h.press("K")
	if a.cursorMail() != c0+1 {
		t.Fatalf("j j k: cursor %d, want %d", a.cursorMail(), c0+1)
	}
	h.press(key.NameReturn)
	if err := a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !a.sel.ok || a.msg == nil {
		t.Fatal("enter did not open the message under the cursor")
	}
	if a.mails[a.cursorMail()].UID != a.sel.uid {
		t.Fatal("opened a different message than the cursor row")
	}
}

func TestSlashFocusesSearchAndInsertModeBlocksKeys(t *testing.T) {
	h := newHarness(t)
	a := h.a
	c0 := a.cursorMail()
	h.press("/")
	if !a.search.Focused(h.gtx) {
		t.Fatal("/ did not focus the search input")
	}
	if !a.typing(h.gtx) || a.statusLine(h.gtx).Mode != "INSERT" {
		t.Fatal("expected INSERT mode while the input is focused")
	}
	h.typeText("jjk")
	if a.search.Text() != "jjk" {
		t.Fatalf("search text %q", a.search.Text())
	}
	if a.cursorMail() != c0 {
		t.Fatalf("j/k fired while typing: cursor %d -> %d", c0, a.cursorMail())
	}
	// Enter in the search input submits the search; it must not open a message.
	h.press(key.NameReturn)
	a.settle(2 * time.Second)
	if a.sel.ok {
		t.Fatal("Enter in the search input opened a message")
	}
	if a.query != "jjk" {
		t.Fatalf("Enter did not submit the search: query %q", a.query)
	}
	// Escape leaves the input and clears the search.
	h.press(key.NameEscape)
	a.settle(2 * time.Second)
	h.frame()
	if a.search.Focused(h.gtx) || a.typing(h.gtx) {
		t.Fatal("Escape did not leave the input")
	}
	if a.query != "" || a.search.Text() != "" {
		t.Fatalf("Escape did not clear the search: %q %q", a.query, a.search.Text())
	}
	if a.statusLine(h.gtx).Mode != "NORMAL" {
		t.Fatal("expected NORMAL mode")
	}
	// And the global keys work again straight away.
	c1 := a.cursorMail()
	h.press("J")
	if a.cursorMail() != c1+1 {
		t.Fatal("j does not work after leaving the input")
	}
}

func TestEscapeClosesSettingsAndOtherKeysDoNothing(t *testing.T) {
	h := newHarness(t)
	a := h.a
	a.view = viewSettings
	h.frame()
	h.press(key.NameEscape)
	if a.view != viewMail {
		t.Fatal("Escape did not close settings")
	}
	// Keys outside the allowed set are ignored.
	c0 := a.cursorMail()
	for _, k := range []key.Name{"Q", "X", "Z", "1"} {
		h.press(k)
	}
	if a.cursorMail() != c0 || a.view != viewMail || a.sel.ok || a.search.Focused(h.gtx) {
		t.Fatal("an unbound key did something")
	}
}

func TestEnterInSettingsFormDoesNotOpenMessages(t *testing.T) {
	h := newHarness(t)
	a := h.a
	a.view = viewSettings
	h.frame()
	a.set.email.Focus(h.gtx)
	h.frame()
	if !a.typing(h.gtx) {
		t.Fatal("form input not focused")
	}
	h.press(key.NameReturn)
	if a.sel.ok {
		t.Fatal("Enter in a form input opened a message")
	}
}

// ---- no send path ----

// sendCallRe matches a send call; it is allowed only in compose_confirm.go.
var sendCallRe = regexp.MustCompile(`\.Send\(|SendCc\(`)

func TestNoSendPath(t *testing.T) {
	// Direct use of the mail package's send or the SMTP client is banned in
	// every native source, compose_confirm.go included: sending goes through
	// the core.Sender interface only.
	banned := []string{
		"mail." + "Send",
		"Check" + "SMTP",
		"smtp" + ".SendMail",
		"net/" + "smtp",
	}
	for _, dir := range []string{".", "../ui", "../../cmd/thundergopher-native"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no sources in %s: %v", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range banned {
				if strings.Contains(string(src), b) {
					t.Errorf("%s references %q", f, b)
				}
			}
			// A send call of any kind lives only in compose_confirm.go.
			if filepath.Base(f) != "compose_confirm.go" && sendCallRe.Match(src) {
				t.Errorf("%s contains a send call; only compose_confirm.go may", f)
			}
		}
	}
}
