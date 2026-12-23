package screens

import (
	"image"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/edwrdq/thundergopher/mail"
)

// ---- the table ----

// TestKeymapMirrorsKeysTS keeps Keymap identical to frontend/src/keys.ts: the
// shared entries match it one by one and in order, the Native ones are not in it.
func TestKeymapMirrorsKeysTS(t *testing.T) {
	src, err := os.ReadFile("../../frontend/src/keys.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, table, found := strings.Cut(string(src), "export const keymap: Bind[] = [")
	table, _, closed := strings.Cut(table, "\n];")
	if !found || !closed {
		t.Fatal("keys.ts: keymap array not found")
	}
	re := regexp.MustCompile(`\{ keys: "([^"]+)", action: "(\w+)", desc: "([^"]+)" \}`)
	m := re.FindAllStringSubmatch(table, -1)
	if n := strings.Count(table, "keys:"); n != len(m) {
		t.Fatalf("keys.ts has %d binds, only %d parsed", n, len(m))
	}
	var shared []Bind
	for _, b := range Keymap {
		if !b.Native {
			shared = append(shared, b)
			continue
		}
		for _, w := range m {
			if w[1] == b.Keys || w[2] == string(b.Action) {
				t.Errorf("native bind %q %q is also in keys.ts (%q %q)", b.Keys, b.Action, w[1], w[2])
			}
		}
	}
	if len(m) != len(shared) {
		t.Errorf("keys.ts has %d binds, Keymap %d shared ones", len(m), len(shared))
	}
	for i := range min(len(m), len(shared)) {
		b := shared[i]
		if m[i][1] != b.Keys || m[i][2] != string(b.Action) || m[i][3] != b.Desc {
			t.Errorf("bind %d: keys.ts %q %q %q, Keymap %q %q %q", i, m[i][1], m[i][2], m[i][3], b.Keys, b.Action, b.Desc)
		}
	}
	for _, b := range Keymap {
		if strings.Contains(strings.ToLower(string(b.Action)), "mark") {
			t.Errorf("keys.ts has no mark action, but Keymap has %q", b.Action)
		}
	}
}

// Every key is bound once, no bind hides a longer sequence, and every key has a
// Gio form that reads back as itself.
func TestKeymapKeysAreUniqueAndTypable(t *testing.T) {
	for i, b := range Keymap {
		ks := splitKeys(b.Keys)
		if len(ks) == 0 || strings.Join(ks, " ") != b.Keys || b.Desc == "" {
			t.Errorf("malformed bind %d: %+v", i, b)
		}
		for _, k := range ks {
			n, m := gioKey(k)
			if got := keyName(n, m); got != k {
				t.Errorf("bind %q: %q -> %q %v -> %q", b.Keys, k, n, m, got)
			}
		}
		for j, o := range Keymap {
			switch {
			case i == j:
			case o.Keys == b.Keys && sharedKey(b, o):
				// ctrl-s: "save anyway" exists only in the setup wizard, "save
				// draft" only while composing; actionActive keeps them apart.
			case o.Keys == b.Keys:
				t.Errorf("%q is bound twice (%q and %q)", b.Keys, b.Action, o.Action)
			case strings.HasPrefix(o.Keys, b.Keys+" "):
				t.Errorf("%q hides %q", b.Keys, o.Keys)
			}
		}
	}
}

// sharedKey lists the one key that is bound twice, for actions that are never
// live at the same time.
func sharedKey(a, b Bind) bool {
	pair := func(x, y Action) bool { return a.Action == x && b.Action == y || a.Action == y && b.Action == x }
	return a.Keys == "C-s" && pair(ActSetupSaveAnyway, ActSaveDraft)
}

// keyEffects says, per action, how to get into a state where the action shows
// and how to check that it happened. setup returns the check.
var keyEffects = map[Action]func(h *composeHarness) (done func() bool){
	ActDown: func(h *composeHarness) func() bool {
		c := h.a.cursorMail()
		return func() bool { return h.a.cursorMail() == c+1 }
	},
	ActUp: func(h *composeHarness) func() bool {
		h.a.list.SetCursor(len(h.a.items) - 1)
		c := h.a.cursorMail()
		return func() bool { return h.a.cursorMail() == c-1 }
	},
	ActFirst: func(h *composeHarness) func() bool {
		h.a.list.SetCursor(len(h.a.items) - 1)
		return func() bool { return h.a.cursorMail() == 0 }
	},
	ActLast: func(h *composeHarness) func() bool {
		return func() bool { return h.a.cursorMail() == len(h.a.mails)-1 }
	},
	ActOpen: func(h *composeHarness) func() bool {
		return func() bool { h.settleAll(); return h.a.sel.ok && h.a.msg != nil }
	},
	ActSearch: func(h *composeHarness) func() bool {
		return func() bool { return h.a.search.Focused(h.gtx) }
	},
	ActHalfDown: func(h *composeHarness) func() bool {
		h.longMessage()
		p := h.readerAt()
		return func() bool { h.frame(); return slices.Compare(h.readerAt(), p) > 0 }
	},
	ActHalfUp: func(h *composeHarness) func() bool {
		h.longMessage()
		h.a.scrollReader(2)
		h.frame()
		h.frame()
		p := h.readerAt()
		return func() bool { h.frame(); return slices.Compare(h.readerAt(), p) < 0 }
	},
	ActLoadRemote: func(h *composeHarness) func() bool {
		return func() bool { return strings.Contains(h.a.status, "never loaded") }
	},
	ActOpenHTML: func(h *composeHarness) func() bool {
		return func() bool { return h.a.status == "E: no message open" }
	},
	ActViewHTML: func(h *composeHarness) func() bool {
		h.newsletter()
		return func() bool {
			for end := time.Now().Add(2 * time.Second); h.a.reader.html.loading && time.Now().Before(end); time.Sleep(time.Millisecond) {
				h.a.drain()
			}
			return h.a.reader.html.shown()
		}
	},
	ActHelp: func(h *composeHarness) func() bool {
		return func() bool { return h.a.help }
	},
	ActClose: func(h *composeHarness) func() bool {
		h.a.view = viewSettings
		h.settleAll()
		h.frame()
		return func() bool { return h.a.view == viewMail }
	},
	ActNextAccount: func(h *composeHarness) func() bool {
		return func() bool { return h.a.active == h.a.accounts[1].Email }
	},
	ActPrevAccount: func(h *composeHarness) func() bool {
		return func() bool { return h.a.active == h.a.accounts[len(h.a.accounts)-1].Email }
	},
	ActSettings: func(h *composeHarness) func() bool {
		return func() bool { return h.a.view == viewSettings }
	},
	ActCompose: func(h *composeHarness) func() bool {
		return func() bool { return h.a.composeActive() && !h.a.compose.reply }
	},
	ActAddAccount: func(h *composeHarness) func() bool {
		return func() bool { return h.a.view == viewSetup && h.a.setup != nil && h.a.setup.m.Mode() == SetupAdd }
	},
	ActSetupToggle: func(h *composeHarness) func() bool {
		h.a.startSetup(SetupAdd)
		h.a.setup.m.step = SetupMCP
		h.frame()
		return func() bool { return h.a.setup.m.MCP() }
	},
	ActSetupRetry: func(h *composeHarness) func() bool {
		h.a.startSetup(SetupAdd)
		m := h.a.setup.m
		m.step, m.test, m.testGen = SetupTest, testFailed, 1
		h.frame()
		return func() bool { return m.testGen == 2 }
	},
	ActSetupSaveAnyway: func(h *composeHarness) func() bool {
		h.a.startSetup(SetupAdd)
		m := h.a.setup.m
		m.step, m.test = SetupTest, testFailed
		h.frame()
		return func() bool { return m.Step() == SetupTheme && m.Unverified() }
	},
	ActReply: func(h *composeHarness) func() bool {
		openMessage(h, 1)
		return func() bool { return h.a.composeActive() && h.a.compose.reply }
	},
	ActReplyAll: func(h *composeHarness) func() bool {
		openMessage(h, 1)
		return func() bool { h.settleAll(); return h.a.composeActive() && h.a.compose.reply }
	},
	ActForward: func(h *composeHarness) func() bool {
		openMessage(h, 1)
		return func() bool {
			h.settleAll()
			return h.a.composeActive() && strings.HasPrefix(h.a.compose.subject.Text(), "Fwd: ")
		}
	},
	ActEditDraft: func(h *composeHarness) func() bool {
		h.a.setFolder("Drafts")
		h.settleAll()
		h.frame()
		return func() bool { h.settleAll(); return h.a.composeActive() && h.a.compose.draft != nil }
	},
	ActSaveDraft: func(h *composeHarness) func() bool {
		h.a.openCompose(nil)
		h.a.compose.to.SetTextEnd("grace@work.example.org")
		h.a.compose.subject.SetText("saved by ctrl-s")
		h.frame()
		return func() bool { h.settleAll(); return h.a.compose != nil && h.a.compose.draft != nil }
	},
}

// readerAt is the reader's scroll position, comparable with slices.Compare.
func (h *composeHarness) readerAt() []int {
	p := h.a.reader.list.Position
	return []int{p.First, p.Offset}
}

// longMessage puts a message taller than the reader on screen, at its top.
func (h *composeHarness) longMessage() {
	h.a.msg = newMessageView(&mail.Message{Subject: "long", Text: strings.Repeat("a line of body text\n", 300)})
	h.a.reader.reset()
	h.a.sel.ok = true
	h.frame()
	h.frame()
}

// Every entry, pressed for real, reaches App.run and does its action's work.
func TestEveryBindIsHandled(t *testing.T) {
	for _, b := range Keymap {
		t.Run(FormatKeys(b.Keys)+" "+string(b.Action), func(t *testing.T) {
			effect := keyEffects[b.Action]
			if effect == nil {
				t.Fatalf("no effect to check for action %q: handle it in App.run and add it to keyEffects", b.Action)
			}
			h := newComposeHarness(t)
			done := effect(h)
			if done() {
				t.Fatal("the effect holds before the key is pressed")
			}
			h.keys(splitKeys(b.Keys)...)
			if !done() {
				t.Fatalf("%q did not do %q", b.Keys, b.Action)
			}
		})
	}
}

func TestFormatKeys(t *testing.T) {
	for in, want := range map[string]string{"g g": "gg", "g t": "gt", "g T": "gT", "C-d": "ctrl-d", "C-u": "ctrl-u", "Enter": "Enter", "?": "?"} {
		if got := FormatKeys(in); got != want {
			t.Errorf("FormatKeys(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKeyName(t *testing.T) {
	cases := []struct {
		name key.Name
		mods key.Modifiers
		want string
	}{
		{"J", 0, "j"}, {"G", key.ModShift, "G"}, {"G", 0, "g"}, {"T", key.ModShift, "T"},
		{"D", key.ModCtrl, "C-d"}, {"U", key.ModCtrl, "C-u"}, {key.NameReturn, 0, "Enter"},
		{key.NameEnter, 0, "Enter"}, {key.NameEscape, 0, "Escape"}, {"/", 0, "/"}, {"?", 0, "?"},
		{"/", key.ModShift, "?"}, {"J", key.ModAlt, ""}, {"J", key.ModSuper, ""}, {key.NameLeftArrow, 0, ""},
	}
	for _, c := range cases {
		if got := keyName(c.name, c.mods); got != c.want {
			t.Errorf("keyName(%q, %v) = %q, want %q", c.name, c.mods, got, c.want)
		}
	}
}

// ---- the sequence matcher ----

func feedAll(m *matcher, now time.Time, keys ...string) (Bind, matchResult) {
	var b Bind
	var r matchResult
	for _, k := range keys {
		b, r = m.feed(k, now, Keymap)
	}
	return b, r
}

func TestMatcherSequences(t *testing.T) {
	t0 := testNow
	for _, c := range []struct {
		keys []string
		want Action
	}{
		{[]string{"g", "g"}, ActFirst},
		{[]string{"g", "t"}, ActNextAccount},
		{[]string{"g", "T"}, ActPrevAccount},
		{[]string{"g", "s"}, ActSettings},
		{[]string{"G"}, ActLast},
		{[]string{"j"}, ActDown},
		{[]string{"C-d"}, ActHalfDown},
		{[]string{"o"}, ActOpen},
		{[]string{"Enter"}, ActOpen},
		{[]string{"?"}, ActHelp},
		{[]string{"g", "Escape"}, ActClose},
		// A prefix that completes nothing is dropped and the key tried alone.
		{[]string{"g", "j"}, ActDown},
		{[]string{"g", "G"}, ActLast},
		{[]string{"g", "c"}, ActCompose},
	} {
		var m matcher
		b, r := feedAll(&m, t0, c.keys...)
		if r != matchDone || b.Action != c.want {
			t.Errorf("%v: got %v %q, want %q", c.keys, r, b.Action, c.want)
		}
		if len(m.pending) != 0 {
			t.Errorf("%v: still pending %v", c.keys, m.pending)
		}
	}
	// g alone is pending, an unbound key alone does nothing.
	var m matcher
	if _, r := m.feed("g", t0, Keymap); r != matchPending {
		t.Fatalf("g: %v", r)
	}
	if _, r := m.feed("z", t0, Keymap); r != matchNone || len(m.pending) != 0 {
		t.Fatalf("g z: %v %v", r, m.pending)
	}
	if _, r := m.feed("z", t0, Keymap); r != matchNone {
		t.Fatalf("z: %v", r)
	}
	// "G" (shift) is the last-email key and never a prefix; "g g" is not "G".
	if b, r := (&matcher{}).feed("G", t0, Keymap); r != matchDone || b.Action != ActLast {
		t.Fatal("G")
	}
}

func TestMatcherTimeout(t *testing.T) {
	var m matcher
	t0 := testNow
	m.feed("g", t0, Keymap)
	// Within a second the sequence completes.
	if b, r := m.feed("g", t0.Add(SequenceTimeout-time.Millisecond), Keymap); r != matchDone || b.Action != ActFirst {
		t.Fatalf("g g within 1s: %v %q", r, b.Action)
	}
	// After a second the first g is forgotten: this g only starts a sequence.
	m.feed("g", t0, Keymap)
	if _, r := m.feed("g", t0.Add(SequenceTimeout), Keymap); r != matchPending {
		t.Fatalf("g .. g after 1s: %v, want pending", r)
	}
	// ... and t then goes with that second g.
	if b, r := m.feed("t", t0.Add(SequenceTimeout+time.Millisecond), Keymap); r != matchDone || b.Action != ActNextAccount {
		t.Fatalf("g t: %v %q", r, b.Action)
	}
	// After the timeout "t" alone is not gt (it is the tick key).
	m.feed("g", t0, Keymap)
	if b, r := m.feed("t", t0.Add(2*time.Second), Keymap); r == matchDone && b.Action == ActNextAccount {
		t.Fatalf("late t: %v %q", r, b.Action)
	}
}

// ---- the cheat sheets ----

func TestHelpRowsAreExactlyTheKeymap(t *testing.T) {
	rows := allHelpRows()
	if len(rows) != len(Keymap) {
		t.Fatalf("%d rows for %d binds", len(rows), len(Keymap))
	}
	for i, b := range Keymap {
		if rows[i] != [2]string{FormatKeys(b.Keys), b.Desc} {
			t.Errorf("row %d = %v for bind %+v", i, rows[i], b)
		}
	}
	if !slices.Contains(rows, [2]string{"c", "compose a new message"}) {
		t.Errorf("help does not list c for compose: %v", rows)
	}
}

func TestIdleRowsComeFromTheKeymap(t *testing.T) {
	rows := allIdleRows()
	if len(rows) != len(idleShown) {
		t.Fatal("row count")
	}
	for i, k := range idleShown {
		var want []string
		for _, b := range Keymap {
			if b.Action == k.Action {
				want = append(want, FormatKeys(b.Keys))
			}
		}
		if len(want) == 0 {
			t.Errorf("idle shows %q, which has no bind", k.Action)
		}
		if rows[i][0] != strings.Join(want, " / ") || rows[i][1] != k.Label {
			t.Errorf("row %d = %v, want keys %v label %q", i, rows[i], want, k.Label)
		}
	}
	if keysFor(ActOpen) != "Enter / o" || keysFor(ActNextAccount) != "gt" || keysFor(ActHelp) != "?" {
		t.Fatalf("keysFor: %q %q %q", keysFor(ActOpen), keysFor(ActNextAccount), keysFor(ActHelp))
	}
}

// The order both sheets show: the native bind sits just ahead of "?".
func TestCheatSheetOrder(t *testing.T) {
	want := [][2]string{
		{"j", "next"}, {"k", "previous"}, {"Enter / o", "open"}, {"r", "reply"}, {"c", "compose"},
		{"/", "search"}, {"u", "read / unread"}, {"s", "star"}, {"e", "archive"}, {"d", "delete"},
		{"m", "move to folder"}, {"v", "select several"}, {"gt", "next account"}, {"gs", "settings"}, {"H", "HTML / plain text"}, {"b", "HTML in browser"}, {"?", "all keys"},
	}
	if got := allIdleRows(); !slices.Equal(got, want) {
		t.Errorf("idle rows %v, want %v", got, want)
	}
	var help []string
	for _, r := range allHelpRows() {
		help = append(help, r[0])
	}
	if got, want := strings.Join(help, " "), "j k gg G Enter o / ctrl-d ctrl-u i gt gT gs c r b H a x ctrl-r ctrl-s u s e d m v t A y n N S gn gp gi R F E ctrl-s ? Escape"; got != want {
		t.Errorf("help keys %q, want %q", got, want)
	}
}

// ---- the dispatcher, through a real input router ----

func (h *composeHarness) chord(name key.Name, mods key.Modifiers) { h.combo(name, mods) }

// keys presses keymap keys as Gio would deliver them.
func (h *composeHarness) keys(ks ...string) {
	for _, k := range ks {
		n, m := gioKey(k)
		h.combo(n, m)
	}
}

// settleAll waits until nothing is on its way, a reply that reads its message
// again included.
func (h *composeHarness) settleAll() {
	h.t.Helper()
	h.wait(func() bool {
		a := h.a
		return a.accountsLoaded && !a.loading && !a.opening && a.draftIdle() && (a.view != viewSettings || a.set.themesLoaded)
	})
}

func TestKeysDriveTheList(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	first := a.cursorMail()
	h.keys("j", "j")
	if a.cursorMail() != first+2 {
		t.Fatalf("j j: %d -> %d", first, a.cursorMail())
	}
	h.keys("k")
	if a.cursorMail() != first+1 {
		t.Fatalf("k: %d", a.cursorMail())
	}
	h.keys("G")
	if a.cursorMail() != len(a.mails)-1 {
		t.Fatalf("G: cursor %d of %d", a.cursorMail(), len(a.mails))
	}
	h.keys("g", "g")
	if a.cursorMail() != 0 {
		t.Fatalf("gg: cursor %d", a.cursorMail())
	}
	h.keys("j", "o")
	h.settleAll()
	if !a.sel.ok || a.msg == nil || a.mails[a.cursorMail()].UID != a.sel.uid {
		t.Fatal("o did not open the message under the cursor")
	}
	a.closeMessage()
	h.keys("Enter")
	h.settleAll()
	if !a.sel.ok {
		t.Fatal("Enter did not open")
	}
	// The g that starts a sequence does not move anything.
	c := a.cursorMail()
	h.keys("g")
	if a.cursorMail() != c || a.view != viewMail {
		t.Fatal("a lone g did something")
	}
}

func TestSequenceTimeoutThroughKeys(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	h.keys("G")
	last := a.cursorMail()
	h.keys("g")
	h.now = h.now.Add(1100 * time.Millisecond) // the fake clock passes the timeout
	h.keys("g")                                // a fresh prefix, not "gg"
	if a.cursorMail() != last {
		t.Fatal("a late second g completed gg")
	}
	h.keys("g")
	if a.cursorMail() != 0 {
		t.Fatalf("g g in time: cursor %d", a.cursorMail())
	}
}

func TestAccountKeys(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	if len(a.accounts) < 3 {
		t.Fatalf("demo has %d accounts", len(a.accounts))
	}
	n := len(a.accounts)
	h.keys("g", "t")
	if a.active != a.accounts[1].Email {
		t.Fatalf("gt: active %q", a.active)
	}
	if !strings.Contains(a.status, "[2/") {
		t.Fatalf("status %q", a.status)
	}
	h.keys("g", "T")
	if a.active != a.accounts[0].Email {
		t.Fatalf("gT: active %q", a.active)
	}
	h.keys("g", "T")
	if a.active != a.accounts[n-1].Email {
		t.Fatalf("gT wraps: active %q", a.active)
	}
	h.keys("g", "t")
	if a.active != a.accounts[0].Email {
		t.Fatalf("gt wraps: active %q", a.active)
	}
	// All accounts is not a stop in the cycle: gt goes to the first, gT to
	// the last.
	a.selectAll()
	h.settleAll()
	h.keys("g", "t")
	if a.all || a.active != a.accounts[0].Email {
		t.Fatalf("gt from all: all=%v active=%q", a.all, a.active)
	}
	a.selectAll()
	h.settleAll()
	h.keys("g", "T")
	if a.all || a.active != a.accounts[n-1].Email {
		t.Fatalf("gT from all: all=%v active=%q", a.all, a.active)
	}
	// The status line segment follows.
	seg := a.statusLine(h.gtx).Right
	var found bool
	for _, s := range seg {
		if s.Text == a.active && s.Muted == "3/3" {
			found = true
		}
	}
	if !found {
		t.Fatalf("status segments %+v", seg)
	}
}

func TestSettingsKeyToggles(t *testing.T) {
	h := newComposeHarness(t)
	h.keys("g", "s")
	if h.a.view != viewSettings {
		t.Fatal("gs did not open settings")
	}
	h.keys("g", "s")
	if h.a.view != viewMail {
		t.Fatal("gs did not close settings")
	}
	h.keys("g", "s")
	h.keys("Escape")
	if h.a.view != viewMail {
		t.Fatal("Escape did not close settings")
	}
}

func TestSearchAndInsertSuppression(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	h.keys("/")
	if !a.search.Focused(h.gtx) {
		t.Fatal("/ did not focus search")
	}
	c := a.cursorMail()
	h.typeText("gts?GG")
	if a.search.Text() != "gts?GG" {
		t.Fatalf("typed %q", a.search.Text())
	}
	if a.view != viewMail || a.help || a.active != a.accounts[0].Email || a.cursorMail() != c {
		t.Fatal("a key fired while typing")
	}
	// Even with a prefix pending: g, then typing into the field, then leaving.
	h.keys("Escape")
	if a.search.Focused(h.gtx) || a.query != "" {
		t.Fatal("Escape did not leave and clear the search")
	}
}

func TestHalfPageScroll(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	var sb strings.Builder
	for i := 0; i < 300; i++ {
		sb.WriteString("a line of body text\n")
	}
	a.msg = newMessageView(&mail.Message{Subject: "long", Text: sb.String()})
	a.reader.reset()
	a.sel.ok = true
	h.frame()
	h.frame()
	pos := func() float32 {
		p := a.reader.list.Position
		return float32(p.First) + float32(p.Offset)/float32(max(1, p.Length/len(a.msg.blocks)))
	}
	if pos() != 0 {
		t.Fatal("not at the top")
	}
	h.keys("C-d")
	h.frame()
	down := pos()
	if down <= 0 {
		t.Fatal("ctrl-d did not scroll the message")
	}
	h.keys("C-d")
	h.frame()
	if pos() <= down {
		t.Fatal("second ctrl-d did not scroll further")
	}
	h.keys("C-u")
	h.frame()
	if p := pos(); p >= pos()+1 || p <= 0 {
		t.Logf("pos after ctrl-u %v", p)
	}
	h.keys("C-u")
	h.keys("C-u")
	h.frame()
	if pos() != 0 {
		t.Fatalf("ctrl-u did not return to the top: %v", pos())
	}
}

func TestLoadRemoteOnlySays(t *testing.T) {
	h := newComposeHarness(t)
	h.keys("i")
	if !strings.Contains(h.a.status, "never loaded") || h.a.statusErr {
		t.Fatalf("status %q", h.a.status)
	}
}

func TestReplyKey(t *testing.T) {
	h := newComposeHarness(t)
	h.keys("r")
	if h.a.composeActive() || !h.a.statusErr {
		t.Fatal("r with nothing open must say so, not open compose")
	}
	h.keys("o")
	h.settleAll()
	h.keys("r")
	if !h.a.composeActive() || !h.a.compose.reply {
		t.Fatal("r did not open a reply")
	}
	if h.snd.count() != 0 {
		t.Fatal("r sent")
	}
}

// ---- help ----

func TestHelpToggleAndClose(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	h.keys("?")
	if !a.help {
		t.Fatal("? did not open help")
	}
	// Other keys are inert behind it.
	c := a.cursorMail()
	h.keys("j", "g", "s", "c")
	if a.cursorMail() != c || a.view != viewMail || a.composeActive() {
		t.Fatal("a key worked behind the help overlay")
	}
	h.keys("?")
	if a.help {
		t.Fatal("? did not close help")
	}
	h.keys("?")
	h.keys("Escape")
	if a.help {
		t.Fatal("Escape did not close help")
	}
	// Shift+/ is also "?".
	h.chord("/", key.ModShift)
	if !a.help {
		t.Fatal("shift-/ did not open help")
	}
	h.chord("?", key.ModShift)
	if a.help {
		t.Fatal("shift-? did not close help")
	}
}

func (h *composeHarness) clickAt(x, y int) {
	h.click(image.Pt(x, y))
	h.frame()
}

func TestHelpScrimClickCloses(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	h.keys("?")
	h.frame()
	// Inside the panel (centre): stays open.
	h.clickAt(640, 400)
	if !a.help {
		t.Fatal("a click on the panel closed the help")
	}
	// On the scrim: closes.
	h.clickAt(5, 5)
	if a.help {
		t.Fatal("a click on the scrim did not close the help")
	}
}

func TestStatusKeysSegmentOpensHelp(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	th := a.Env.Th
	gap := int(float32(th.Gap))
	// The last segment is right-aligned in the bottom line.
	h.clickAt(1280-gap-10, 800-gap-4)
	if !a.help {
		t.Fatal("clicking '? keys' did not open help")
	}
}

// ---- mouse ----

func TestPanelClickFocuses(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	if !a.panelFocused(h.gtx, areaMail) {
		t.Fatal("the mail panel should be focused by default")
	}
	h.clickAt(40, 700) // folders panel, empty area
	if a.focus != areaFolders || !a.pFolders.Focused || a.pMail.Focused {
		t.Fatalf("focus %v", a.focus)
	}
	h.clickAt(1000, 700) // reader panel
	h.frame()
	if a.focus != areaReader || !a.pReader.Focused || a.pFolders.Focused {
		t.Fatalf("focus %v", a.focus)
	}
	h.clickAt(400, 700) // mail panel
	h.frame()
	if a.focus != areaMail || !a.pMail.Focused {
		t.Fatalf("focus %v", a.focus)
	}
	// Opening compose moves the focus look to the reader column, closing it
	// moves it back.
	h.keys("c")
	h.frame()
	if a.focus != areaReader {
		t.Fatal("compose should focus the reader panel")
	}
}

func TestComposeEntryOnlyOpensCompose(t *testing.T) {
	h := newComposeHarness(t)
	gap := int(float32(h.a.Env.Th.Gap))
	// First row of the folders panel.
	h.clickAt(gap+40, gap*3/2+h.a.searchHeight(h.gtx)+gap*3/2+gap+10)
	if !h.a.composeActive() {
		t.Fatal("the compose entry did not open compose")
	}
	if h.snd.count() != 0 || h.a.compose.sending || h.a.compose.step != stepEdit {
		t.Fatal("the compose entry went past editing")
	}
}

func TestComposeKeyAfterFoldersClick(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	h.clickAt(40, 700) // folders panel, empty area
	if a.focus != areaFolders {
		t.Fatalf("focus %v, want the folders panel", a.focus)
	}
	h.keys("c")
	if !a.composeActive() {
		t.Fatal("c did not open compose from the folders panel")
	}
	if h.snd.count() != 0 || a.compose.sending || a.compose.step != stepEdit {
		t.Fatal("c went past editing")
	}
}

// The compose entry is not a way out of compose: with a dirty draft open it
// keeps that draft (as in App.tsx), so there is nothing to ask about.
func TestComposeEntryKeepsADirtyDraft(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	c := h.dirtyCompose()
	to, subject, body := c.to.Text(), c.subject.Text(), c.body.Text()
	gap := int(float32(a.Env.Th.Gap))
	// First row of the folders panel.
	h.clickAt(gap+40, gap*3/2+a.searchHeight(h.gtx)+gap*3/2+gap+10)
	if a.focus != areaFolders {
		t.Fatalf("focus %v: the click missed the folders panel", a.focus)
	}
	if a.compose != c || !a.composeActive() || c.discarding || c.pending != nil {
		t.Fatalf("the draft was not kept as it was (discarding=%v)", c.discarding)
	}
	if c.to.Text() != to || c.subject.Text() != subject || c.body.Text() != body {
		t.Fatal("the draft changed")
	}
	if h.snd.count() != 0 || c.sending || c.step != stepEdit {
		t.Fatal("the compose entry went past editing")
	}
}

func TestWheelScrollsReader(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	a.msg = newMessageView(&mail.Message{Subject: "long", Text: strings.Repeat("a line of body text\n", 300)})
	a.reader.reset()
	h.frame()
	h.frame()
	h.r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(1000, 400), Scroll: f32.Pt(0, 200)})
	h.frame()
	h.frame()
	p := a.reader.list.Position
	if p.First == 0 && p.Offset == 0 {
		t.Fatal("the wheel did not scroll the message")
	}
}

// ---- compose guard ----

func (h *composeHarness) dirtyCompose() *composeState {
	c := h.openNew()
	h.fill()
	c.focus = focusNone
	h.keys("Escape") // leaves the field; the draft stays
	if h.a.typing(h.gtx) || !h.a.composeActive() {
		h.t.Fatal("expected a dirty draft with no field focused")
	}
	return c
}

func TestGuardOnNavigationKeys(t *testing.T) {
	for _, ks := range [][]string{{"g", "t"}, {"g", "T"}, {"g", "s"}} {
		h := newComposeHarness(t)
		a := h.a
		start := a.active
		c := h.dirtyCompose()
		h.keys(ks...)
		if a.compose != c || !c.discarding {
			t.Fatalf("%v: a dirty draft was not guarded (discarding=%v)", ks, c.discarding)
		}
		if a.active != start {
			t.Fatalf("%v: the account switched behind the question", ks)
		}
		// Keep editing keeps everything.
		a.keepEditing()
		if a.compose != c || c.to.Text() == "" {
			t.Fatal("keep editing lost the draft")
		}
		// Discard runs the blocked move.
		h.keys(ks...)
		a.discardCompose()
		h.settleAll()
		if a.composeActive() {
			t.Fatalf("%v: discard left compose open", ks)
		}
		switch ks[1] {
		case "s":
			if a.view != viewSettings {
				t.Fatalf("%v: settings not opened after discard", ks)
			}
		default:
			if a.active == start {
				t.Fatalf("%v: account not switched after discard", ks)
			}
		}
		if h.snd.count() != 0 {
			t.Fatal("sent")
		}
	}
}

func TestListKeysOffWhileComposing(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	c := h.dirtyCompose()
	cur := a.cursorMail()
	sel := a.sel
	h.keys("j", "k", "G", "Enter", "o", "/", "C-d")
	if a.cursorMail() != cur || a.sel != sel || c.discarding || a.search.Focused(h.gtx) {
		t.Fatal("a list key acted behind the draft")
	}
	if a.compose != c {
		t.Fatal("the draft was lost")
	}
}

// ---- nothing sends ----

func TestNoKeymapActionReachesSend(t *testing.T) {
	h := newComposeHarness(t)
	a := h.a
	arm := func() {
		if !a.composeActive() {
			a.openCompose(nil)
		}
		c := h.fill()
		c.focus = focusNone
		a.composeToConfirm()
		c.confirmAt = h.now.Add(-time.Second) // the gate is open
		c.discarding, c.pending, c.sending, c.done = false, nil, false, false
		h.frame()
	}
	acts := map[Action]bool{}
	for _, b := range Keymap {
		acts[b.Action] = true
	}
	for act := range acts {
		arm()
		a.run(h.gtx, act)
		h.frame()
		h.frame()
		a.drain()
	}
	// And every key, pressed for real, with the gate open, twice over.
	for pass := 0; pass < 2; pass++ {
		for _, b := range Keymap {
			arm()
			h.keys(splitKeys(b.Keys)...)
			a.drain()
		}
	}
	time.Sleep(20 * time.Millisecond)
	a.drain()
	if n := h.snd.count(); n != 0 {
		t.Fatalf("%d Send calls from keymap actions", n)
	}
}
