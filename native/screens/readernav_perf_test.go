package screens

import (
	"os"
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/io/key"
)

// TestReaderKeyTimes logs what one key press costs on a body that is a single
// 200 KB line (one chunk, the worst case): the event and the frame that handles
// and draws it, median of several. GPU work is not included. It asserts
// nothing about time; run it with
// THUNDERGOPHER_KEYTIMES=1, -v and no -race to read the numbers.
func TestReaderKeyTimes(t *testing.T) {
	if os.Getenv("THUNDERGOPHER_KEYTIMES") == "" {
		t.Skip("timing only; set THUNDERGOPHER_KEYTIMES=1")
	}
	const samples = 9
	for _, c := range []struct{ name, body string }{
		{"no spaces", unspacedText(200_000)},
		{"with spaces", spacedText(200_000)},
	} {
		b := newBody(t, 600, 400, c.body)
		n := utf8.RuneCountInString(c.body) / 2
		b.at(0, n)
		// The middle of the line is in the middle of the window.
		_, g := shapeAt(b, 0)
		lines := g.lines()
		off := lines[lineOf(lines, n, false)].top - b.h/2
		place := func() {
			s := &b.a.reader.sel
			s.anchor, s.head, s.upper, s.hasGoal = bodyPos{0, n}, bodyPos{0, n}, false, false
			b.a.reader.list.Position.First, b.a.reader.list.Position.Offset = 0, off
			b.a.reader.list.Position.BeforeEnd = true
			b.frame()
		}
		for _, k := range []struct {
			what string
			name key.Name
			mods key.Modifiers
		}{
			{"frame only", "", 0},
			{"Down", key.NameDownArrow, 0},
			{"PageDown", key.NamePageDown, 0},
			{"Right", key.NameRightArrow, 0},
			{"Shift+Right", key.NameRightArrow, key.ModShift},
			{"Shift+Down", key.NameDownArrow, key.ModShift},
			{"End", key.NameEnd, 0},
		} {
			var d []time.Duration
			moved := false
			for range samples {
				place()
				head, y := b.a.reader.sel.head, b.a.reader.list.Position.Offset
				start := time.Now()
				if k.name != "" {
					b.r.Queue(key.Event{Name: k.name, Modifiers: k.mods, State: key.Press})
				}
				b.frame()
				d = append(d, time.Since(start))
				moved = b.a.reader.sel.head != head || b.a.reader.list.Position.Offset != y
			}
			slices.Sort(d)
			t.Logf("%-12s %-12s median %8.2f ms (min %.2f, max %.2f) moved=%v", c.name, k.what,
				ms(d[samples/2]), ms(d[0]), ms(d[samples-1]), moved)
		}
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
