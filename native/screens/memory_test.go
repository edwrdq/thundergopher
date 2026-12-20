package screens

import (
	"image"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
	"weak"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/fonts"
)

// memBackend serves the demo mailbox with one body for every message. Each
// Open returns a new copy, so a message that is kept costs its own memory
// while the shaper's caches see the same text every time.
type memBackend struct {
	*Demo
	body string
}

func (b memBackend) Open(string, uint32) (*mail.Message, error) {
	return &mail.Message{Subject: "synthetic", From: "Sender", FromAddr: "s@example.test", Date: testNow, Text: strings.Clone(b.body)}, nil
}

// memApp is a started app over memBackend and a function that draws a frame.
func memApp(t *testing.T, body string) (*App, func()) {
	t.Helper()
	a := newTestApp(t, memBackend{demoNoLatency(), body})
	a.Env.Shaper = fonts.NewShaperNoSystem()
	a.Start()
	if err := a.settle(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	var ops op.Ops
	return a, func() {
		ops.Reset()
		a.Layout(layout.Context{Ops: &ops, Now: testNow, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1280, 800))})
	}
}

// openRow opens the n-th mail (wrapping around) and draws it, scrolled to
// its start and its middle.
func openRow(t *testing.T, a *App, frame func(), n int) {
	t.Helper()
	var rows []int
	for i, it := range a.items {
		if !it.Divider {
			rows = append(rows, i)
		}
	}
	a.openItem(rows[n%len(rows)])
	if err := a.settle(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	if a.msg == nil {
		t.Fatal("message did not open")
	}
	frame()
	a.reader.list.Position = layout.Position{BeforeEnd: true, First: len(a.reader.vis) / 2}
	frame()
}

func liveHeap() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func memBody(lines int) string {
	var b strings.Builder
	for i := range lines {
		b.WriteString("line " + itoa(i) + " of a long synthetic message, see https://example.test/" + itoa(i) + "\n")
		if i%9 == 0 {
			b.WriteString("> " + strings.Repeat("quoted words here ", 40) + "\n")
		}
	}
	return b.String()
}

// TestOpenManyMessagesKeepsHeapBounded opens many messages of about 200 KB
// each. Keeping them (a cache, a per-message widget, a forgotten reference)
// costs several hundred KB per message, far over the bound.
func TestOpenManyMessagesKeepsHeapBounded(t *testing.T) {
	a, frame := memApp(t, memBody(1500))
	for n := range 3 { // fill the caches
		openRow(t, a, frame, n)
	}
	before := liveHeap()
	for n := 3; n < 23; n++ {
		openRow(t, a, frame, n)
	}
	grew := liveHeap() - before
	t.Logf("live heap grew %d KB over 20 opens", grew>>10)
	if grew > 3<<20 {
		t.Fatalf("live heap grew %d KB over 20 opens, want under 3072 KB", grew>>10)
	}
}

// TestLeaveReleasesBody checks that nothing, the shaper's caches included,
// keeps an opened message once it is closed.
func TestLeaveReleasesBody(t *testing.T) {
	for name, body := range map[string]string{
		"lines": memBody(200),
		// One line long enough to be its own chunk, between two quotes.
		"long line": "> a\n" + strings.Repeat("one very long line ", 200) + "\n> b\n" + memBody(20),
	} {
		t.Run(name, func(t *testing.T) {
			a, frame := memApp(t, body)
			openRow(t, a, frame, 0)
			a.reader.list.Position = layout.Position{}
			frame()
			view := weak.Make(a.msg)
			text := weak.Make(unsafe.StringData(a.msg.Body))
			a.closeMessage()
			frame()
			liveHeap()
			if view.Value() != nil {
				t.Error("the message view is still referenced after closing")
			}
			if text.Value() != nil {
				t.Error("the body is still referenced after closing")
			}
			runtime.KeepAlive(a)
		})
	}
}

// TestTrimAfterOpenAndClose checks that freed memory is handed back once per
// pause, on another goroutine, after opening and after closing a message.
func TestTrimAfterOpenAndClose(t *testing.T) {
	a, frame := memApp(t, memBody(20))
	var calls atomic.Int32
	done := make(chan struct{}, 8)
	a.freeMemory = func() { calls.Add(1); done <- struct{}{} }
	a.trimDelay = 300 * time.Millisecond
	wait := func(what string) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("no trim after " + what)
		}
	}
	a.closeMessage() // nothing open: nothing to trim
	if a.trimTimer != nil {
		t.Fatal("trim scheduled with no message open")
	}
	for n := range 3 { // quick opens are one trim
		openRow(t, a, frame, n)
	}
	wait("opening")
	a.closeMessage()
	wait("closing")
	if n := calls.Load(); n != 2 {
		t.Fatalf("%d trims, want 2", n)
	}
}

func TestChunksBreakOnLongLines(t *testing.T) {
	long := strings.Repeat("x", 3*chunkBytes)
	body := strings.Repeat(strings.Repeat("y", 100)+"\n", 30) + long + "\nshort\n\nend"
	_, chunks := buildBody(body)
	var texts []string
	for _, c := range chunks {
		if len(c.text) > chunkBytes && strings.Trim(c.text, "\n") != long {
			t.Errorf("chunk of %d bytes, want at most %d", len(c.text), chunkBytes)
		}
		texts = append(texts, c.text)
	}
	if got := strings.Join(texts, "\n"); got != body {
		t.Error("chunks do not add up to the body")
	}
}
