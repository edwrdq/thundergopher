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
	// ActViewHTML switches the reader between plain text and HTML (native only).
	ActViewHTML Action = "viewHTML"
	// The setup wizard's keys are native only. Enter, Escape, j and k also
	// drive the wizard (open, close, down, up); these are the extra ones.
	ActAddAccount      Action = "addAccount"
	ActSetupToggle     Action = "setupToggle"
	ActSetupRetry      Action = "setupRetry"
	ActSetupSaveAnyway Action = "setupSaveAnyway"
	// Mail actions and folders (native only). None of them sends mail.
	ActToggleRead Action = "toggleRead"
	ActStar       Action = "star"
	ActArchive    Action = "archive"
	ActDelete     Action = "delete"
	ActMove       Action = "move"
	ActSelectMode Action = "selectMode"
	ActTickRow    Action = "tickRow"
	ActTickAll    Action = "tickAll"
	ActConfirm    Action = "confirm"
	ActNextAtt    Action = "nextAttachment"
	ActPrevAtt    Action = "prevAttachment"
	ActSaveAtt    Action = "saveAttachment"
	ActNextFolder Action = "nextFolder"
	ActPrevFolder Action = "prevFolder"
	ActInbox      Action = "goInbox"
	// Reply-all, forward and drafts (native only). They only fill or store a
	// draft; none of them sends mail.
	ActReplyAll  Action = "replyAll"
	ActForward   Action = "forward"
	ActEditDraft Action = "editDraft"
	ActSaveDraft Action = "saveDraft"
)

// Bind is one key (or key sequence) bound to an action.
type Bind struct {
	// Keys is one key, or a sequence of keys separated by spaces ("g g").
	// Ctrl is written "C-x". Named keys are "Enter" and "Escape".
	Keys   string
	Action Action
	Desc   string
	// Native marks a bind the web app has no use for, so keys.ts lacks it.
	Native bool
}

// Keymap is the one key -> action table. Without the Native entries it mirrors
// keys.ts's keymap entry by entry (same order, same text). The key dispatcher
// reads it through binds(), the help overlay through allHelpRows() and the idle
// cheat sheet through allIdleRows(), so they cannot drift apart. No action is
// named "mark...": keys.ts has none, and a test keeps it so.
var Keymap = []Bind{
	{Keys: "j", Action: ActDown, Desc: "next email"},
	{Keys: "k", Action: ActUp, Desc: "previous email"},
	{Keys: "g g", Action: ActFirst, Desc: "first email"},
	{Keys: "G", Action: ActLast, Desc: "last email"},
	{Keys: "Enter", Action: ActOpen, Desc: "open email"},
	{Keys: "o", Action: ActOpen, Desc: "open email"},
	{Keys: "/", Action: ActSearch, Desc: "search"},
	{Keys: "C-d", Action: ActHalfDown, Desc: "scroll message down (plain text only)"},
	{Keys: "C-u", Action: ActHalfUp, Desc: "scroll message up (plain text only)"},
	{Keys: "i", Action: ActLoadRemote, Desc: "load remote content in this email"},
	{Keys: "g t", Action: ActNextAccount, Desc: "next account (g then t)"},
	{Keys: "g T", Action: ActPrevAccount, Desc: "previous account (g then shift-t)"},
	{Keys: "g s", Action: ActSettings, Desc: "toggle settings (accounts)"},
	{Keys: "c", Action: ActCompose, Desc: "compose a new message"},
	{Keys: "r", Action: ActReply, Desc: "reply to the open email (only fills compose; nothing is sent)"},
	{Keys: "b", Action: ActOpenHTML, Desc: "open this email's HTML in the browser", Native: true},
	{Keys: "H", Action: ActViewHTML, Desc: "switch the open email between plain text and HTML (pictures from the internet only if you turned them on)", Native: true},
	{Keys: "a", Action: ActAddAccount, Desc: "add an account (opens the setup wizard)", Native: true},
	{Keys: "x", Action: ActSetupToggle, Desc: "setup wizard: turn the highlighted option on or off", Native: true},
	{Keys: "C-r", Action: ActSetupRetry, Desc: "setup wizard: test the connection again, or retry saving", Native: true},
	{Keys: "C-s", Action: ActSetupSaveAnyway, Desc: "setup wizard: after a failed test, continue without a working connection (the account may not work)", Native: true},
	{Keys: "u", Action: ActToggleRead, Desc: "mark the email (or the ticked ones) read or unread", Native: true},
	{Keys: "s", Action: ActStar, Desc: "star or unstar the email (or the ticked ones)", Native: true},
	{Keys: "e", Action: ActArchive, Desc: "archive the email (or the ticked ones)", Native: true},
	{Keys: "d", Action: ActDelete, Desc: "delete: move to Trash; inside Trash it deletes for good, after asking", Native: true},
	{Keys: "m", Action: ActMove, Desc: "move the email (or the ticked ones) to a folder", Native: true},
	{Keys: "v", Action: ActSelectMode, Desc: "multi-select mode on or off (actions on ticked emails always ask first)", Native: true},
	{Keys: "t", Action: ActTickRow, Desc: "select mode: tick or untick the email under the cursor", Native: true},
	{Keys: "A", Action: ActTickAll, Desc: "select mode: tick every email in the list, or none", Native: true},
	{Keys: "y", Action: ActConfirm, Desc: "answer yes to the question above the status line (esc says no)", Native: true},
	{Keys: "n", Action: ActNextAtt, Desc: "reader: next attachment", Native: true},
	{Keys: "N", Action: ActPrevAtt, Desc: "reader: previous attachment", Native: true},
	{Keys: "S", Action: ActSaveAtt, Desc: "reader: save the chosen attachment (asks first, never opens it)", Native: true},
	{Keys: "g n", Action: ActNextFolder, Desc: "next folder (g then n)", Native: true},
	{Keys: "g p", Action: ActPrevFolder, Desc: "previous folder (g then p)", Native: true},
	{Keys: "g i", Action: ActInbox, Desc: "go to the inbox (g then i)", Native: true},
	{Keys: "R", Action: ActReplyAll, Desc: "reply to all: the sender and everyone else on the email (only fills compose; nothing is sent)", Native: true},
	{Keys: "F", Action: ActForward, Desc: "forward the open email (only fills compose; nothing is sent)", Native: true},
	{Keys: "E", Action: ActEditDraft, Desc: "in a Drafts folder: edit the draft under the cursor (or the open one) in compose", Native: true},
	{Keys: "C-s", Action: ActSaveDraft, Desc: "compose: save the draft now (it is also saved a few seconds after you stop typing; nothing is sent)", Native: true},
	{Keys: "?", Action: ActHelp, Desc: "toggle this help"},
	{Keys: "Escape", Action: ActClose, Desc: "leave a field; close help, settings or compose (asks before discarding a draft)"},
}

// NativeKeymap is the Native entries of Keymap.
var NativeKeymap = slices.DeleteFunc(slices.Clone(Keymap), func(b Bind) bool { return !b.Native })

// binds is every bind the native app has.
func binds() []Bind { return Keymap }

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

// idleShown are the keys worth seeing at a glance; the rest is behind `?`.
// Their key text comes from Keymap.
var idleShown = []idleKey{
	{ActDown, "next"},
	{ActUp, "previous"},
	{ActOpen, "open"},
	{ActReply, "reply"},
	{ActCompose, "compose"},
	{ActSearch, "search"},
	{ActToggleRead, "read / unread"},
	{ActStar, "star"},
	{ActArchive, "archive"},
	{ActDelete, "delete"},
	{ActMove, "move to folder"},
	{ActSelectMode, "select several"},
	{ActNextAccount, "next account"},
	{ActSettings, "settings"},
	{ActViewHTML, "HTML / plain text"},
	{ActOpenHTML, "HTML in browser"},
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

// allHelpRows are the rows of the help overlay: formatted keys and description,
// one per Keymap entry, in order.
func allHelpRows() [][2]string {
	rows := make([][2]string, len(Keymap))
	for i, b := range Keymap {
		rows[i] = [2]string{FormatKeys(b.Keys), b.Desc}
	}
	return rows
}

// allIdleRows are the rows of the idle cheat sheet: the keys bound to each
// shown action (from Keymap) and its label.
func allIdleRows() [][2]string {
	rows := make([][2]string, len(idleShown))
	for i, k := range idleShown {
		rows[i] = [2]string{keysFor(k.Action), k.Label}
	}
	return rows
}
