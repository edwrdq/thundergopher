package ui

import (
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/widget"
)

// widget.Editor keeps a private undo history with one entry per edit event, so
// undo there goes back a character at a time, a prefill can be undone away and
// ctrl+Y does nothing. TextArea and Input keep their own history instead and
// take the shortcuts before the editor sees them.
//
// The history is built by comparing the text before and after each change, so
// every way of editing (typing, IME, paste, cut, word delete) is covered.

const (
	// historyPause ends a step: typing after a pause this long starts a new one.
	historyPause = time.Second
	// historyMaxSteps and historyMaxBytes bound the history; the oldest steps
	// are dropped first. The newest step is always kept, whatever its size (it
	// is at most twice the content).
	historyMaxSteps = 200
	historyMaxBytes = 1 << 20
)

type stepKind uint8

const (
	stepType   stepKind = iota // text inserted (more typing may join it)
	stepDelete                 // Backspace or Delete (more of them may join it)
	stepWhole                  // paste, cut, word delete ...: always on its own
)

// historyStep replaces removed by inserted at rune offset start.
type historyStep struct {
	start             int
	removed, inserted string
	selStart, selEnd  int // selection before the change
	at                time.Time
	kind              stepKind
	sealed            bool // nothing may join this step
}

func (s *historyStep) size() int { return len(s.removed) + len(s.inserted) }

type history struct {
	steps []historyStep
	next  int // steps[:next] can be undone, steps[next:] redone
	bytes int

	started bool
	last    string // the content as of the last observe
	// the selection as of the last observe, that is before the next change
	selStart, selEnd int
}

// reset forgets everything. The next observe takes the content as the state
// that cannot be undone past (so a prefill stays).
func (h *history) reset() { *h = history{} }

// observe records the change from the last seen content to text, if any. With
// whole set the change is a step of its own.
func (h *history) observe(text string, selStart, selEnd int, now time.Time, whole bool) {
	if !h.started {
		h.started, h.last = true, text
		h.selStart, h.selEnd = selStart, selEnd
		return
	}
	if text != h.last {
		h.record(diffStep(h.last, text, max(selStart, selEnd)), now, whole)
		h.last = text
	}
	h.selStart, h.selEnd = selStart, selEnd
}

// diffStep finds the one replaced range between old and new. caret (in runes
// of new) says where it ended, which settles cases like typing "a" into "aaa".
func diffStep(old, new string, caret int) historyStep {
	maxSuffix := len(new) - byteOffset(new, caret)
	s := 0
	for s < min(maxSuffix, len(old)) && old[len(old)-1-s] == new[len(new)-1-s] {
		s++
	}
	for s > 0 && !utf8.RuneStart(new[len(new)-s]) {
		s--
	}
	p := 0
	for p < min(len(old), len(new))-s && old[p] == new[p] {
		p++
	}
	for p > 0 && p < len(new) && !utf8.RuneStart(new[p]) {
		p--
	}
	for p > 0 && p < len(old) && !utf8.RuneStart(old[p]) {
		p--
	}
	// Clone: a substring would keep the whole content alive.
	return historyStep{
		start:    utf8.RuneCountInString(new[:p]),
		removed:  strings.Clone(old[p : len(old)-s]),
		inserted: strings.Clone(new[p : len(new)-s]),
	}
}

// byteOffset is the byte offset of rune n of s, len(s) past the end.
func byteOffset(s string, n int) int {
	for i := range s {
		if n <= 0 {
			return i
		}
		n--
	}
	return len(s)
}

func (h *history) record(c historyStep, now time.Time, whole bool) {
	// A new change ends the redo branch.
	for i := h.next; i < len(h.steps); i++ {
		h.bytes -= h.steps[i].size()
		h.steps[i] = historyStep{}
	}
	h.steps = h.steps[:h.next]

	selected := h.selStart != h.selEnd
	c.at = now
	c.selStart, c.selEnd = h.selStart, h.selEnd
	nr := utf8.RuneCountInString(c.removed)
	lo, hi := min(c.selStart, c.selEnd), max(c.selStart, c.selEnd)
	if lo < c.start || hi > c.start+nr {
		// The caret moved in the same frame: put it after the removed text.
		c.selStart, c.selEnd = c.start+nr, c.start+nr
		selected = false
	}
	switch {
	case whole, selected && c.inserted == "":
		c.kind, c.sealed = stepWhole, true
	case c.inserted == "":
		c.kind = stepDelete
	default:
		c.kind = stepType
	}

	if h.next > 0 && !whole && h.join(&h.steps[h.next-1], c, selected) {
		h.trim()
		return
	}
	h.steps = append(h.steps, c)
	h.next++
	h.bytes += c.size()
	h.trim()
}

// join merges c into prev when they belong to the same undo step.
func (h *history) join(prev *historyStep, c historyStep, selected bool) bool {
	if prev.sealed {
		return false
	}
	nr, pi := utf8.RuneCountInString(c.removed), utf8.RuneCountInString(prev.inserted)
	before := prev.size()
	defer func() { h.bytes += prev.size() - before }()

	// Replacing part of what this step just inserted, with nothing selected, is
	// an input method rewriting its preedit: it stays in the step, however
	// long the user takes to pick a candidate.
	if c.removed != "" && c.inserted != "" && !selected && prev.kind == stepType &&
		c.start >= prev.start && c.start+nr <= prev.start+pi {
		off := c.start - prev.start
		a, b := byteOffset(prev.inserted, off), byteOffset(prev.inserted, off+nr)
		prev.inserted = prev.inserted[:a] + c.inserted + prev.inserted[b:]
		prev.at = c.at
		return true
	}
	if c.at.Sub(prev.at) >= historyPause {
		return false
	}
	switch {
	case c.kind == stepType && prev.kind == stepType && c.removed == "" && c.start == prev.start+pi:
		// A step is a word and the space after it; lines are separate.
		last, _ := utf8.DecodeLastRuneInString(prev.inserted)
		first, _ := utf8.DecodeRuneInString(c.inserted)
		if first == '\n' || last == '\n' || unicode.IsSpace(last) && !unicode.IsSpace(first) {
			return false
		}
		prev.inserted += c.inserted
	case c.kind == stepDelete && prev.kind == stepDelete && c.start+nr == prev.start: // Backspace
		next, _ := utf8.DecodeRuneInString(prev.removed)
		r, _ := utf8.DecodeLastRuneInString(c.removed)
		if unicode.IsSpace(r) && !unicode.IsSpace(next) {
			return false
		}
		prev.removed = c.removed + prev.removed
		prev.start = c.start
	case c.kind == stepDelete && prev.kind == stepDelete && c.start == prev.start: // Delete
		last, _ := utf8.DecodeLastRuneInString(prev.removed)
		r, _ := utf8.DecodeRuneInString(c.removed)
		if !unicode.IsSpace(r) && unicode.IsSpace(last) {
			return false
		}
		prev.removed += c.removed
	default:
		return false
	}
	prev.at = c.at
	return true
}

func (h *history) trim() {
	drop := 0
	for len(h.steps)-drop > 1 && (len(h.steps)-drop > historyMaxSteps || h.bytes > historyMaxBytes) {
		h.bytes -= h.steps[drop].size()
		drop++
	}
	if drop == 0 {
		return
	}
	n := copy(h.steps, h.steps[drop:])
	clear(h.steps[n:])
	h.steps = h.steps[:n]
	h.next -= drop
}

// undo takes back one step in ed and reports whether there was one.
func (h *history) undo(ed *widget.Editor) bool {
	if h.next == 0 {
		return false
	}
	h.next--
	s := &h.steps[h.next]
	h.replace(ed, s.start, s.inserted, s.removed)
	ed.SetCaret(s.selStart, s.selEnd)
	h.after(ed)
	return true
}

// redo repeats one undone step in ed and reports whether there was one.
func (h *history) redo(ed *widget.Editor) bool {
	if h.next == len(h.steps) {
		return false
	}
	s := &h.steps[h.next]
	h.next++
	h.replace(ed, s.start, s.removed, s.inserted)
	end := s.start + utf8.RuneCountInString(s.inserted)
	ed.SetCaret(end, end)
	h.after(ed)
	return true
}

func (h *history) replace(ed *widget.Editor, start int, old, new string) {
	a := byteOffset(h.last, start)
	want := h.last[:a] + new + h.last[a+len(old):]
	ed.SetCaret(start, start+utf8.RuneCountInString(old))
	ed.Insert(new)
	// SetCaret snaps to grapheme clusters, a step need not end on one.
	if ed.Text() != want {
		ed.SetText(want)
	}
}

func (h *history) after(ed *widget.Editor) {
	h.last = ed.Text()
	h.selStart, h.selEnd = ed.Selection()
	for i := range h.steps {
		h.steps[i].sealed = true // typing after undo or redo is a new step
	}
}

// editKeys takes the input widget.Editor must not handle itself: undo (ctrl+Z),
// redo (ctrl+shift+Z, ctrl+Y), paste (so it is one undo step) and ctrl word
// delete. With h nil (passwords) nothing is recorded, and undo does nothing.
// It reports whether the text changed. Call it before ed.Update in a frame.
func editKeys(gtx layout.Context, ed *widget.Editor, h *history) bool {
	filters := []event.Filter{
		key.Filter{Focus: ed, Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Focus: ed, Name: "Y", Required: key.ModShortcut},
		transfer.TargetFilter{Target: ed, Type: "application/text"},
	}
	// Where both modifiers are Ctrl (Linux, Windows) the editor never reaches
	// its word delete; see deleteWord.
	if key.ModShortcut == key.ModShortcutAlt {
		filters = append(filters,
			key.Filter{Focus: ed, Name: key.NameDeleteBackward, Required: key.ModShortcutAlt, Optional: key.ModShift},
			key.Filter{Focus: ed, Name: key.NameDeleteForward, Required: key.ModShortcutAlt, Optional: key.ModShift},
		)
	}
	changed := false
	// record notes a change made here as a step of its own.
	record := func() {
		changed = true
		if h != nil {
			start, end := ed.Selection()
			h.observe(ed.Text(), start, end, gtx.Now, true)
		}
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return changed
		}
		switch ev := ev.(type) {
		case transfer.DataEvent:
			r := ev.Open()
			content, err := io.ReadAll(r)
			r.Close()
			if err != nil || ed.ReadOnly {
				continue
			}
			if h != nil { // the selection being replaced
				h.selStart, h.selEnd = ed.Selection()
			}
			if ed.Insert(string(content)) != 0 {
				record()
			}
		case key.Event:
			if ev.State != key.Press || ed.ReadOnly || !gtx.Focused(ed) {
				continue
			}
			switch ev.Name {
			case "Z", "Y":
				if h == nil {
					continue
				}
				if ev.Name == "Y" || ev.Modifiers.Contain(key.ModShift) {
					changed = h.redo(ed) || changed
				} else {
					changed = h.undo(ed) || changed
				}
			case key.NameDeleteBackward, key.NameDeleteForward:
				dir := -1
				if ev.Name == key.NameDeleteForward {
					dir = 1
				}
				if h != nil {
					h.selStart, h.selEnd = ed.Selection()
				}
				if deleteWord(ed, dir) {
					record()
				}
			}
		}
	}
}
