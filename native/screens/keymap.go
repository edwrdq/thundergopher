package screens

import (
	"slices"
	"strings"
	"time"

	"gioui.org/io/key"
)

// Action is what a bound key does. The names are frontend/src/keys.ts's.
type Action string

const (
	ActDown        Action = "down"
	ActUp          Action = "up"
	ActFirst       Action = "first"
	ActLast        Action = "last"
	ActOpen        Action = "open"
	ActSearch      Action = "search"
	ActHalfDown    Action = "halfDown"
	ActHalfUp      Action = "halfUp"
	ActLoadRemote  Action = "loadRemote"
	ActHelp        Action = "help"
	ActClose       Action = "close"
	ActNextAccount Action = "nextAccount"
	ActPrevAccount Action = "prevAccount"
	ActSettings    Action = "settings"
	ActCompose     Action = "compose"
	ActReply       Action = "reply"
	// ActOpenHTML is native only: the web app draws HTML itself.
	ActOpenHTML Action = "openHTML"
)

// Bind is one key (or key sequence) bound to an action.
type Bind struct {
	// Keys is one key, or a sequence of keys separated by spaces ("g g").
	// Ctrl is written "C-x". Named keys are "Enter" and "Escape".
	Keys   string
	Action Action
	Desc   string
}

// Keymap is the key -> action table shared with the web app. It mirrors keys.ts's keymap entry by
// entry (same order, same text); binds only the native app has are in
// NativeKeymap. The key dispatcher reads binds(), the help overlay
// allHelpRows() and the idle cheat sheet allIdleRows(), which cover both, so
// they cannot drift apart. There is no mark or unmark bind: keys.ts has none.
var Keymap = []Bind{
	{"j", ActDown, "next email"},
	{"k", ActUp, "previous email"},
	{"g g", ActFirst, "first email"},
	{"G", ActLast, "last email"},
	{"Enter", ActOpen, "open email"},
	{"o", ActOpen, "open email"},
	{"/", ActSearch, "search"},
	{"C-d", ActHalfDown, "scroll message down (plain text only)"},
	{"C-u", ActHalfUp, "scroll message up (plain text only)"},
	{"i", ActLoadRemote, "load remote content in this email"},
	{"g t", ActNextAccount, "next account (g then t)"},
	{"g T", ActPrevAccount, "previous account (g then shift-t)"},
	{"g s", ActSettings, "toggle settings (accounts)"},
	{"c", ActCompose, "compose a new message"},
	{"r", ActReply, "reply to the open email (only fills compose; nothing is sent)"},
	{"?", ActHelp, "toggle this help"},
	{"Escape", ActClose, "leave a field; close help, settings or compose (asks before discarding a draft)"},
}

// NativeKeymap holds the binds the web app has no use for.
var NativeKeymap = []Bind{
	{"b", ActOpenHTML, "open this email's HTML in the browser"},
}

// binds is every bind: the shared ones and the native ones.
func binds() []Bind { return slices.Concat(Keymap, NativeKeymap) }

// SequenceTimeout is how long a pending key prefix ("g") waits for the next
// key (keys.ts: 1000 ms).
const SequenceTimeout = time.Second

// FormatKeys is keys.ts formatKeys: "g g" -> "gg", "C-d" -> "ctrl-d".
func FormatKeys(keys string) string {
	parts := strings.Split(keys, " ")
	for i, k := range parts {
		if strings.HasPrefix(k, "C-") {
			parts[i] = "ctrl-" + k[2:]
		}
	}
	return strings.Join(parts, "")
}

// keysFor is every bind for an action, formatted and joined with " / ".
func keysFor(act Action) string {
	var out []string
	for _, b := range binds() {
		if b.Action == act {
			out = append(out, FormatKeys(b.Keys))
		}
	}
	return strings.Join(out, " / ")
}

// idleKey is one line of the idle cheat sheet (Idle.tsx `shown`).
type idleKey struct {
	Action Action
	Label  string
}

// nativeIdleShown are the native binds on the cheat sheet.
var nativeIdleShown = []idleKey{
	{ActOpenHTML, "HTML in browser"},
}

// allHelpRows are helpRows with the native binds ahead of "?" and Escape.
func allHelpRows() [][2]string {
	rows := helpRows()
	at := slices.IndexFunc(Keymap, func(b Bind) bool { return b.Action == ActHelp })
	native := make([][2]string, len(NativeKeymap))
	for i, b := range NativeKeymap {
		native[i] = [2]string{FormatKeys(b.Keys), b.Desc}
	}
	return slices.Insert(rows, at, native...)
}

// allIdleRows are idleRows with the native ones ahead of the last, "all keys".
func allIdleRows() [][2]string {
	rows := idleRows()
	native := make([][2]string, len(nativeIdleShown))
	for i, k := range nativeIdleShown {
		native[i] = [2]string{keysFor(k.Action), k.Label}
	}
	return slices.Insert(rows, len(rows)-1, native...)
}

// idleShown are the keys worth seeing at a glance; the rest is behind `?`.
// Their key text comes from Keymap.
var idleShown = []idleKey{
	{ActDown, "next"},
	{ActUp, "previous"},
	{ActOpen, "open"},
	{ActReply, "reply"},
	{ActCompose, "compose"},
	{ActSearch, "search"},
	{ActNextAccount, "next account"},
	{ActSettings, "settings"},
	{ActHelp, "all keys"},
}

// matcher is useKeybinds' sequence matcher. A key that begins a longer bind
// becomes pending; the next key must complete it within SequenceTimeout. When
// the pending prefix plus the new key matches nothing, the pending keys are
// dropped and the new key is tried on its own.
type matcher struct {
	pending []string
	at      time.Time
}

type matchResult uint8

const (
	matchNone matchResult = iota
	matchPending
	matchDone
)

// feed offers one key (as keyName gives it) at time now, against binds.
func (m *matcher) feed(k string, now time.Time, binds []Bind) (Bind, matchResult) {
	if len(m.pending) > 0 && now.Sub(m.at) >= SequenceTimeout {
		m.pending = nil
	}
	seqs := [][]string{{k}}
	if len(m.pending) > 0 {
		seqs = [][]string{append(append([]string{}, m.pending...), k), {k}}
	}
	for _, seq := range seqs {
		s := strings.Join(seq, " ")
		for _, b := range binds {
			if b.Keys == s {
				m.pending = nil
				return b, matchDone
			}
		}
		for _, b := range binds {
			if strings.HasPrefix(b.Keys, s+" ") {
				m.pending, m.at = seq, now
				return Bind{}, matchPending
			}
		}
	}
	m.pending = nil
	return Bind{}, matchNone
}

func (m *matcher) reset() { m.pending = nil }

// keyName turns a Gio key event into the name keymap uses, or "" for a key
// that cannot be bound (Alt or Super held, bare modifiers, ...). Letters are
// lower case, upper case with Shift ("G"), "C-d" with Ctrl.
func keyName(name key.Name, mods key.Modifiers) string {
	if mods.Contain(key.ModAlt) || mods.Contain(key.ModSuper) {
		return ""
	}
	shift, ctrl := mods.Contain(key.ModShift), mods.Contain(key.ModCtrl)
	switch name {
	case key.NameReturn, key.NameEnter:
		return "Enter"
	case key.NameEscape:
		return "Escape"
	}
	r := []rune(string(name))
	if len(r) != 1 || r[0] > 127 {
		return ""
	}
	s := string(name)
	switch {
	case s == "/" && shift:
		return "?" // some platforms report Shift+/ instead of "?"
	case ctrl:
		return "C-" + strings.ToLower(s)
	case s != strings.ToUpper(s) || s != strings.ToLower(s): // a letter
		if shift {
			return strings.ToUpper(s)
		}
		return strings.ToLower(s)
	}
	return s
}

// gioKey is the Gio key name and modifiers that produce the keymap key k.
func gioKey(k string) (key.Name, key.Modifiers) {
	switch {
	case k == "Enter":
		return key.NameReturn, 0
	case k == "Escape":
		return key.NameEscape, 0
	case strings.HasPrefix(k, "C-"):
		return key.Name(strings.ToUpper(k[2:])), key.ModCtrl
	case k == strings.ToUpper(k) && k != strings.ToLower(k):
		return key.Name(k), key.ModShift
	}
	return key.Name(strings.ToUpper(k)), 0
}

// helpRows are the rows of the help overlay: formatted keys and description,
// one per Keymap entry, in order.
func helpRows() [][2]string {
	rows := make([][2]string, len(Keymap))
	for i, b := range Keymap {
		rows[i] = [2]string{FormatKeys(b.Keys), b.Desc}
	}
	return rows
}

// idleRows are the rows of the idle cheat sheet: the keys bound to each shown
// action (from Keymap) and its label.
func idleRows() [][2]string {
	rows := make([][2]string, len(idleShown))
	for i, k := range idleShown {
		rows[i] = [2]string{keysFor(k.Action), k.Label}
	}
	return rows
}
