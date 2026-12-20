package ui

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/io/transfer"
)

func (h *taHarness) undo()  { h.press("Z", sc) }
func (h *taHarness) redo()  { h.press("Z", sc|key.ModShift) }
func (h *taHarness) redoY() { h.press("Y", sc) }

// typeEach types s one character per event, as a keyboard does.
func (h *taHarness) typeEach(s string) {
	for _, r := range s {
		h.typeText(string(r))
	}
}

func (h *taHarness) pause() { h.now = h.now.Add(historyPause) }

func (h *taHarness) paste(s string) {
	h.press("V", sc)
	h.r.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser { return io.NopCloser(strings.NewReader(s)) }})
	h.settle()
}

func (h *taHarness) want(step, text string) {
	h.t.Helper()
	if got := h.ta.Text(); got != text {
		h.t.Fatalf("%s: text %q, want %q", step, got, text)
	}
}

func (h *taHarness) wantSel(step string, a, b int) {
	h.t.Helper()
	if x, y := h.ta.Selection(); x != a || y != b {
		h.t.Fatalf("%s: selection %d,%d, want %d,%d", step, x, y, a, b)
	}
}

func TestUndoByWordAndRedo(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeEach("hello brave world")
	h.ta.Changed()
	h.undo()
	h.want("undo 1", "hello brave ")
	h.wantSel("undo 1", 12, 12)
	if !h.ta.Changed() {
		t.Fatal("undo must report a change")
	}
	h.undo()
	h.want("undo 2", "hello ")
	h.undo()
	h.want("undo 3", "")
	h.undo()
	h.want("undo past the start", "")
	h.redo()
	h.want("redo", "hello ")
	h.redoY()
	h.want("ctrl+y", "hello brave ")
	h.wantSel("ctrl+y", 12, 12)
	// A new edit ends the redo branch.
	h.typeEach("x")
	h.redo()
	h.want("redo after edit", "hello brave x")
	h.undo()
	h.want("typing after redo is its own step", "hello brave ")
}

func TestUndoByPauseAndNewline(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeEach("abc")
	h.pause()
	h.typeEach("def")
	h.press(key.NameReturn, 0)
	h.typeEach("ghi")
	h.undo()
	h.want("after newline", "abcdef\n")
	h.undo()
	h.want("newline", "abcdef")
	h.undo()
	h.want("pause", "abc")
	h.undo()
	h.want("all", "")
}

func TestUndoMovedCaretStartsAStep(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeEach("aaa")
	h.press(key.NameHome, 0)
	h.typeEach("a") // same letter: the caret says where it went
	h.undo()
	h.want("undo", "aaa")
	h.wantSel("undo", 0, 0)
}

func TestUndoBackspaceAndDeleteRuns(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeEach("one two")
	h.pause()
	for range 5 {
		h.press(key.NameDeleteBackward, 0)
	}
	h.want("deleted", "on")
	h.undo()
	h.want("first backspace step", "one ")
	h.wantSel("first backspace step", 4, 4)
	h.undo()
	h.want("second backspace step", "one two")
	h.wantSel("second backspace step", 7, 7)
	h.press(key.NameHome, sc)
	for range 4 {
		h.press(key.NameDeleteForward, 0)
	}
	h.want("forward", "two")
	h.undo()
	h.want("undo forward", "one two")
	h.wantSel("undo forward", 0, 0)
}

func TestUndoSelectionPasteCutAndWordDelete(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeEach("alpha beta")
	// Replace a selection by typing: one step, the selection comes back.
	h.ta.SetCaret(10, 6)
	h.settle()
	h.typeEach("gamma")
	h.want("replaced", "alpha gamma")
	h.undo()
	h.want("undo replace", "alpha beta")
	h.wantSel("undo replace", 10, 6)
	h.redo()
	h.want("redo replace", "alpha gamma")

	// Paste is its own step, even right after typing and before more.
	h.press(key.NameEnd, sc)
	h.typeEach("!")
	h.paste(" one two")
	h.typeEach("?")
	h.want("pasted", "alpha gamma! one two?")
	h.undo()
	h.want("undo typing after paste", "alpha gamma! one two")
	h.undo()
	h.want("undo paste", "alpha gamma!")

	// Paste over a selection.
	h.ta.SetCaret(0, 5)
	h.settle()
	h.paste("ALPHA ZERO")
	h.want("paste over", "ALPHA ZERO gamma!")
	h.undo()
	h.want("undo paste over", "alpha gamma!")
	h.wantSel("undo paste over", 0, 5)

	// Cut.
	h.ta.SetCaret(0, 6)
	h.settle()
	h.press("X", sc)
	h.want("cut", "gamma!")
	h.undo()
	h.want("undo cut", "alpha gamma!")
	h.wantSel("undo cut", 0, 6)

	// Word delete.
	h.press(key.NameEnd, sc)
	h.press(key.NameDeleteBackward, key.ModShortcutAlt)
	h.want("word delete", "alpha ")
	h.press(key.NameDeleteBackward, key.ModShortcutAlt)
	h.want("space delete", "alpha")
	h.undo()
	h.undo()
	h.want("undo word deletes", "alpha gamma!")
	h.wantSel("undo word deletes", 12, 12)
}

// An input method replaces its preedit over and over, then commits.
func TestUndoIMEComposition(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeEach("x ")
	compose := func(start, end int, s string) {
		n := start + utf8.RuneCountInString(s)
		h.r.Queue(
			key.CompositionEvent{Start: start, End: n},
			key.EditEvent{Range: key.Range{Start: start, End: end}, Text: s},
			key.SelectionEvent{Start: n, End: n},
		)
		h.settle()
	}
	compose(2, 2, "n")
	compose(2, 3, "に")
	compose(2, 3, "にほn")
	compose(2, 5, "にほん")
	h.pause() // choosing a candidate takes a while
	compose(2, 5, "日本")
	h.r.Queue(key.CompositionEvent{Start: -1, End: -1})
	h.settle()
	h.want("committed", "x 日本")
	h.undo()
	h.want("undo composition", "x ")
	h.redo()
	h.want("redo composition", "x 日本")
}

func TestUndoMultibyteAndClusters(t *testing.T) {
	h := newTA(t, 400, 200)
	h.typeText("café 日本 ")
	h.pause()
	h.typeText("e")
	h.pause()
	h.typeText("\u0301") // joins the e into one grapheme cluster
	h.undo()
	h.want("undo combining mark", "café 日本 e")
	h.redo()
	h.want("redo combining mark", "café 日本 e\u0301")
}

func TestUndoCannotRemovePrefill(t *testing.T) {
	h := newTA(t, 400, 200)
	h.ta.SetText("> quoted reply")
	h.settle()
	h.undo()
	h.want("undo prefill", "> quoted reply")
	h.typeEach("hi")
	h.undo()
	h.undo()
	h.undo()
	h.want("undo to prefill", "> quoted reply")
	h.ta.SetText("fresh")
	h.settle()
	h.undo()
	h.redo()
	h.want("history starts over", "fresh")
}

func TestHistoryIsBounded(t *testing.T) {
	var h history
	now := time.Unix(0, 0)
	text := ""
	h.observe(text, 0, 0, now, false)
	for i := range historyMaxSteps * 3 {
		text += fmt.Sprintf("w%d ", i)
		now = now.Add(historyPause)
		h.observe(text, len(text), len(text), now, false)
	}
	if len(h.steps) != historyMaxSteps || h.next != historyMaxSteps {
		t.Fatalf("%d steps, next %d", len(h.steps), h.next)
	}
	big := strings.Repeat("x", historyMaxBytes/2+1)
	for range 4 {
		h.observe(big, len(big), len(big), now, true)
		h.observe("", 0, 0, now, true)
	}
	total := 0
	for _, s := range h.steps {
		total += s.size()
	}
	if total != h.bytes || total > historyMaxBytes {
		t.Fatalf("%d bytes held, counted %d", total, h.bytes)
	}
}

// The Input shares the history; a password keeps none, and ctrl+Z must not
// reach the editor's own.
func TestInputUndoAndPassword(t *testing.T) {
	for _, password := range []bool{false, true} {
		h := newTA(t, 400, 200)
		in := &Input{Password: password}
		frame := func() {
			h.ops.Reset()
			h.now = h.now.Add(16 * time.Millisecond)
			in.Layout(h.gtx(), h.env)
			h.r.Frame(&h.ops)
		}
		frame()
		in.Focus(h.gtx())
		frame()
		frame()
		queue := func(e ...any) {
			for _, ev := range e {
				switch ev := ev.(type) {
				case key.Event:
					h.r.Queue(ev)
				case key.EditEvent:
					h.r.Queue(ev)
				case key.SelectionEvent:
					h.r.Queue(ev)
				}
			}
			frame()
			frame()
		}
		for i, r := range "ab cd" {
			queue(key.EditEvent{Range: key.Range{Start: i, End: i}, Text: string(r)}, key.SelectionEvent{Start: i + 1, End: i + 1})
		}
		queue(key.Event{Name: "Z", Modifiers: sc, State: key.Press})
		want := "ab "
		if password {
			want = "ab cd"
			if len(in.hist.steps) != 0 || in.hist.last != "" {
				t.Fatalf("password history kept: %d steps, %q", len(in.hist.steps), in.hist.last)
			}
		}
		if in.Text() != want {
			t.Fatalf("password=%v: %q, want %q", password, in.Text(), want)
		}
		in.SetText("")
		frame()
		queue(key.Event{Name: "Z", Modifiers: sc, State: key.Press})
		if in.Text() != "" {
			t.Fatalf("password=%v: undo after SetText gave %q", password, in.Text())
		}
	}
}
