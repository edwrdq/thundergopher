package ui

import (
	"unicode"

	"gioui.org/widget"
)

// deleteWord deletes the selection, or else the word before (dir < 0) or after
// (dir > 0) the caret: the run of spaces or of non-spaces next to it, the rule
// widget.Editor uses.
//
// editKeys calls it because widget.Editor (Gio v0.10.3) has the word delete,
// but on Linux and Windows, where key.ModShortcut and key.ModShortcutAlt are
// both Ctrl, its Ctrl branch returns before it reaches the delete cases.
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
