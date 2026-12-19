package ui

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

var testContacts = []Contact{
	{"Grace Hopper", "grace@work.example.org"},
	{"Alan Turing", "alan@lists.example.org"},
	{"", "bob@example.org"},
	{"Margaret Hamilton", "margaret@example.org"},
	{"Barbara Liskov", "barbara@example.org"},
	{"Ada Lovelace", "ada@example.org"},
	{"Graham Bell", "bell@example.org"},
	{"Gray Wolf", "gw@example.org"},
	{"Greta Garbo", "greta@example.org"},
	{"Gus", "gus@example.org"},
}

func addrs(cs []Contact) string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Addr)
	}
	return strings.Join(out, " ")
}

func TestBareAddr(t *testing.T) {
	for in, want := range map[string]string{
		"Name <a@b>": "a@b", "  a@b ": "a@b", "<a@b>": "a@b", "A, B <c@d>": "c@d", "": "", "weird <": "weird <",
	} {
		if got := BareAddr(in); got != want {
			t.Errorf("BareAddr(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSuggestMatchingOrderLimitExclusion(t *testing.T) {
	// Nothing typed after the separator: no suggestions.
	if got := Suggest("", testContacts); got != nil {
		t.Fatal("empty input suggests")
	}
	if got := Suggest("bob@example.org, ", testContacts); got != nil {
		t.Fatal("empty part after a comma suggests")
	}
	// Matches address or name, case-insensitive.
	if got := addrs(Suggest("TURING", testContacts)); got != "alan@lists.example.org" {
		t.Fatalf("name match: %q", got)
	}
	// Prefix matches (address or any word of the name) come first, then the
	// others in their original order.
	// "gra" is a prefix of Grace's address and of the words Graham and Gray.
	got := Suggest("gra", testContacts)
	if addrs(got) != "grace@work.example.org bell@example.org gw@example.org" {
		t.Fatalf("prefix first: %q", addrs(got))
	}
	// Contains-only matches keep the contact order ("ar" starts no word here).
	got = Suggest("ar", testContacts)
	if addrs(got) != "margaret@example.org barbara@example.org greta@example.org" {
		t.Fatalf("contains order: %q", addrs(got))
	}
	// A prefix hit placed later in the list still sorts ahead of contains hits.
	got = Suggest("ra", []Contact{{"Barbara", "b@x.org"}, {"Rae", "r@x.org"}})
	if addrs(got) != "r@x.org b@x.org" {
		t.Fatalf("prefix hit not first: %q", addrs(got))
	}
	// Max 6.
	many := make([]Contact, 20)
	for i := range many {
		many[i] = Contact{Addr: "user" + string(rune('a'+i)) + "@x.org"}
	}
	if got := Suggest("user", many); len(got) != MaxSuggestions {
		t.Fatalf("%d suggestions, want %d", len(got), MaxSuggestions)
	}
	// Already-entered addresses (before the last separator, also "Name <a>"
	// and ";") are excluded, case-insensitively.
	got = Suggest("GRACE@work.example.org; Alan <alan@lists.example.org>, g", testContacts)
	if strings.Contains(addrs(got), "grace@") || strings.Contains(addrs(got), "alan@") {
		t.Fatalf("entered address suggested again: %q", addrs(got))
	}
	if len(got) == 0 {
		t.Fatal("no suggestions for g")
	}
	// Only the part after the LAST separator matters.
	if got := addrs(Suggest("zzz, bob", testContacts)); got != "bob@example.org" {
		t.Fatalf("last part: %q", got)
	}
	// Hidden when the only hit is exactly what was typed.
	if got := Suggest("bob@example.org", testContacts); got != nil {
		t.Fatalf("only hit equals the typed text: %v", got)
	}
	// ... but not when there are other hits.
	if got := Suggest("grace@work.example.org", append(testContacts, Contact{"", "grace@work.example.org.au"})); len(got) != 2 {
		t.Fatalf("two hits must show: %v", got)
	}
}

func TestAccept(t *testing.T) {
	c := Contact{"Grace", "grace@x.org"}
	for in, want := range map[string]string{
		"gr":              "grace@x.org, ",
		"a@b.c, gr":       "a@b.c, grace@x.org, ",
		"a@b.c;gr":        "a@b.c; grace@x.org, ",
		"a@b.c,   gr":     "a@b.c, grace@x.org, ",
		"a@b.c, d@e.f, g": "a@b.c, d@e.f, grace@x.org, ",
	} {
		if got := Accept(in, c); got != want {
			t.Errorf("Accept(%q) = %q, want %q", in, got, want)
		}
	}
}

// ---- the widget, through a router ----

type riHarness struct {
	t   *testing.T
	r   input.Router
	ops op.Ops
	env *Env
	ri  *RecipientInput
	now time.Time
}

func newRI(t *testing.T) *riHarness {
	h := &riHarness{t: t, env: testEnv(), ri: new(RecipientInput), now: time.Unix(1000, 0)}
	h.ri.Contacts = func() []Contact { return testContacts }
	h.frame()
	h.ri.Focus(h.gtx())
	h.settle()
	return h
}

func (h *riHarness) gtx() layout.Context {
	return layout.Context{Ops: &h.ops, Now: h.now, Source: h.r.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(400, 400)}}
}

func (h *riHarness) frame() {
	h.ops.Reset()
	h.now = h.now.Add(16 * time.Millisecond)
	h.ri.Layout(h.gtx(), h.env)
	h.r.Frame(&h.ops)
}

func (h *riHarness) settle() { h.frame(); h.frame() }

func (h *riHarness) typeText(s string) {
	sel := h.r.EditorState().Selection.Range
	start := min(sel.Start, sel.End)
	h.r.Queue(key.EditEvent{Range: sel, Text: s}, key.SelectionEvent{Start: start + len([]rune(s)), End: start + len([]rune(s))})
	h.settle()
}

func (h *riHarness) press(name key.Name) {
	h.r.Queue(key.Event{Name: name, State: key.Press}, key.Event{Name: name, State: key.Release})
	h.settle()
}

func TestRecipientInputKeys(t *testing.T) {
	h := newRI(t)
	h.typeText("gr")
	if !h.ri.ListShown() || addrs(h.ri.Matches()) != "grace@work.example.org bell@example.org gw@example.org greta@example.org" {
		t.Fatalf("shown=%v matches=%q", h.ri.ListShown(), addrs(h.ri.Matches()))
	}
	// Arrows move and clamp.
	h.press(key.NameDownArrow)
	h.press(key.NameDownArrow)
	if h.ri.Highlight() != 2 {
		t.Fatalf("highlight %d", h.ri.Highlight())
	}
	for i := 0; i < 10; i++ {
		h.press(key.NameDownArrow)
	}
	if h.ri.Highlight() != 3 {
		t.Fatalf("highlight not clamped: %d", h.ri.Highlight())
	}
	h.press(key.NameUpArrow)
	if h.ri.Highlight() != 2 {
		t.Fatalf("up: %d", h.ri.Highlight())
	}
	// The arrows did not move the caret in the text.
	if h.ri.Text() != "gr" {
		t.Fatalf("text %q", h.ri.Text())
	}
	// Escape closes only the list; the field keeps focus and text.
	h.press(key.NameEscape)
	if h.ri.ListShown() || h.ri.Text() != "gr" || !h.ri.Focused(h.gtx()) {
		t.Fatalf("escape: shown=%v text=%q focused=%v", h.ri.ListShown(), h.ri.Text(), h.ri.Focused(h.gtx()))
	}
	// Typing opens it again.
	h.typeText("a")
	if !h.ri.ListShown() || h.ri.Text() != "gra" {
		t.Fatal("typing did not reopen the list")
	}
	// Tab accepts the highlighted one and leaves "addr, " with the caret at the end.
	h.press(key.NameTab)
	if h.ri.Text() != "grace@work.example.org, " {
		t.Fatalf("tab accept: %q", h.ri.Text())
	}
	if s, _ := h.ri.ed.Selection(); s != len([]rune(h.ri.Text())) {
		t.Fatalf("caret %d not at the end", s)
	}
	if h.ri.ListShown() {
		t.Fatal("list still shown after accept")
	}
	// Second recipient, accepted with Enter, which does not submit.
	h.typeText("al")
	h.press(key.NameReturn)
	if h.ri.Text() != "grace@work.example.org, alan@lists.example.org, " {
		t.Fatalf("enter accept: %q", h.ri.Text())
	}
	if h.ri.Submitted() {
		t.Fatal("Enter that accepted a suggestion also submitted")
	}
	// The accepted ones are not suggested again.
	h.typeText("g")
	if strings.Contains(addrs(h.ri.Matches()), "grace@") {
		t.Fatalf("entered address suggested: %q", addrs(h.ri.Matches()))
	}
}

func TestRecipientInputEnterAndTabAreNormalWithoutList(t *testing.T) {
	h := newRI(t)
	h.typeText("nobody@x.org")
	if h.ri.ListShown() {
		t.Fatal("list shown without matches")
	}
	h.press(key.NameReturn)
	if !h.ri.Submitted() {
		t.Fatal("Enter should submit when no list is shown")
	}
	// Tab is left to focus navigation.
	h.r.WakeupTime()
	h.r.Queue(input.SystemEvent{Event: key.Event{Name: key.NameTab, State: key.Press}})
	if _, handled := h.r.WakeupTime(); handled {
		t.Fatal("Tab was claimed with no list showing")
	}
}

func TestRecipientInputListHidesOnBlur(t *testing.T) {
	h := newRI(t)
	h.typeText("gr")
	if !h.ri.ListShown() {
		t.Fatal("not shown")
	}
	h.r.Source().Execute(key.FocusCmd{Tag: nil})
	h.settle()
	h.settle()
	if h.ri.ListShown() {
		t.Fatal("list still shown after blur")
	}
}

func TestCtrlBackspaceInInput(t *testing.T) {
	h := newRI(t)
	h.typeText("alpha beta")
	h.r.Queue(key.Event{Name: key.NameDeleteBackward, Modifiers: key.ModShortcutAlt, State: key.Press})
	h.settle()
	if h.ri.Text() != "alpha " {
		t.Fatalf("ctrl+backspace in Input: %q", h.ri.Text())
	}
}
