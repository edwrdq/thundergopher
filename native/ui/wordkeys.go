package ui

import (
	"unicode"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
)

// ctrlWordDelete makes ctrl+Backspace and ctrl+Delete delete a word.
//
// widget.Editor (Gio v0.10.3) has the word delete, but on Linux and Windows,
// where key.ModShortcut and key.ModShortcutAlt are both Ctrl, its Ctrl branch
// returns before it reaches the delete cases, so ctrl+Backspace does nothing.
// (On macOS ModShortcutAlt is Alt and the editor handles it.) This asks for
// those two keys first and does the same word rule as the editor: the run of
// spaces or of non-spaces next to the caret. It reports whether text changed.
// Call it before ed.Update / ed.Layout in the same frame.
func ctrlWordDelete(gtx layout.Context, ed *widget.Editor) bool {
	if key.ModShortcut != key.ModShortcutAlt || !gtx.Focused(ed) {
		return false
	}
	changed := false
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: ed, Name: key.NameDeleteBackward, Required: key.ModShortcutAlt, Optional: key.ModShift},
			key.Filter{Focus: ed, Name: key.NameDeleteForward, Required: key.ModShortcutAlt, Optional: key.ModShift},
		)
		if !ok {
			return changed
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press || ed.ReadOnly {
			continue
		}
		dir := -1
		if ke.Name == key.NameDeleteForward {
			dir = 1
		}
		if deleteWord(ed, dir) {
			changed = true
		}
	}
}

// deleteWord deletes the selection, or else the word before (dir < 0) or after
// (dir > 0) the caret.
func deleteWord(ed *widget.Editor, dir int) bool {
	if ed.SelectionLen() > 0 {
		return ed.Delete(1) != 0
	}
	text := []rune(ed.Text())
	caret, _ := ed.Selection()
	at := func(i int) (rune, bool) { // the rune the walk looks at when it stands on i
		if dir < 0 {
			i--
		}
		if i < 0 || i >= len(text) {
			return 0, false
		}
		return text[i], true
	}
	r, ok := at(caret)
	if !ok {
		return false
	}
	space := unicode.IsSpace(r)
	end := caret
	for {
		r, ok := at(end)
		if !ok || unicode.IsSpace(r) != space {
			break
		}
		end += dir
	}
	if end == caret {
		return false
	}
	ed.SetCaret(caret, end)
	return ed.Delete(1) != 0
}
