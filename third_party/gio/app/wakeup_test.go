// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"image"
	"sync"
	"testing"
	"time"

	"gioui.org/gpu"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"
	"gioui.org/unit"
)

// loopDriver is a driver without a window system. Its loop is the one of the
// Wayland driver: it waits when there are no events left, a wake-up is noted in a
// channel, and a window that begins to animate gets its frame at once.
type loopDriver struct {
	driver // panics for what the tests do not need

	c         *callbacks
	wakeups   chan struct{}
	waiting   bool
	animating bool
	hidden    bool
}

// idleEvent is returned where a real driver waits. The next call of Event goes
// on from there.
type idleEvent struct{}

func (idleEvent) ImplementsEvent() {}

func (d *loopDriver) Event() event.Event {
	for {
		if !d.waiting {
			if e, ok := d.c.nextEvent(); ok {
				return e
			}
		}
		select {
		case <-d.wakeups:
			d.waiting = false
			d.c.Invalidate()
			continue
		default:
		}
		if !d.animating || d.hidden {
			d.waiting = true
			return idleEvent{}
		}
		d.draw()
	}
}

func (d *loopDriver) draw() {
	if d.hidden {
		return
	}
	d.c.ProcessEvent(frameEvent{FrameEvent: FrameEvent{
		Now: time.Now(), Size: image.Pt(64, 64), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}})
}

func (d *loopDriver) SetAnimating(anim bool) {
	d.animating = anim
	if anim {
		d.draw()
	}
}

func (d *loopDriver) Invalidate() {
	select {
	case d.wakeups <- struct{}{}:
	default:
	}
}

func (d *loopDriver) Frame(frame *op.Ops)                 { d.c.ProcessFrame(frame, nil) }
func (d *loopDriver) ShowTextInput(bool)                  {}
func (d *loopDriver) SetInputHint(key.InputHint)          {}
func (d *loopDriver) SetCursor(pointer.Cursor)            {}
func (d *loopDriver) EditorStateChanged(_, _ editorState) {}

func (d *loopDriver) softPresent(r *gpu.Soft, size image.Point, sync bool) error { return nil }

// newLoopWindow is a waiting window. Without cpu there is no GPU either, but
// frames take the path of the GPU renderer.
func newLoopWindow(t *testing.T, cpu bool) (*Window, *loopDriver) {
	w := new(Window)
	if cpu {
		w.soft = new(gpu.Soft)
	} else {
		w.nocontext = true
	}
	c := &callbacks{w}
	d := &loopDriver{c: c, wakeups: make(chan struct{}, 1)}
	c.SetDriver(d)
	if e, ok := w.Event().(idleEvent); !ok {
		t.Fatalf("new window: %T", e)
	}
	return w, d
}

// frames handles events until the window waits, with at most max frames, and
// returns how many there were. during is called in the middle of each.
func frames(t *testing.T, w *Window, max int, during func(n int)) int {
	t.Helper()
	for n := 0; ; {
		switch e := w.Event().(type) {
		case idleEvent:
			return n
		case FrameEvent:
			if n++; n > max {
				t.Fatalf("more than %d frames: the window does not come to rest", max)
			}
			if during != nil {
				during(n)
			}
			e.Frame(new(op.Ops))
		}
	}
}

// background runs f in another goroutine and waits for it.
func background(f func()) {
	done := make(chan struct{})
	go func() { f(); close(done) }()
	<-done
}

func forBothRenderers(t *testing.T, f func(t *testing.T, w *Window, d *loopDriver)) {
	for _, cpu := range []bool{false, true} {
		t.Run(map[bool]string{false: "gpu", true: "cpu"}[cpu], func(t *testing.T) {
			w, d := newLoopWindow(t, cpu)
			f(t, w, d)
		})
	}
}

// A result that comes while a frame is handled may have come too late for that
// frame, so it needs another one, also when an Invalidate caused the frame.
func TestInvalidateDuringFrame(t *testing.T) {
	forBothRenderers(t, func(t *testing.T, w *Window, _ *loopDriver) {
		result, shown := 0, 0
		background(w.Invalidate)
		n := frames(t, w, 10, func(n int) {
			shown = result
			if n == 1 {
				background(func() { result = 1; w.Invalidate() })
			}
		})
		if n != 2 || shown != 1 {
			t.Errorf("%d frames, the last shows result %d; want 2 and 1", n, shown)
		}
	})
}

// Every frame but the last gets a result too late.
func TestInvalidateDuringEveryFrame(t *testing.T) {
	forBothRenderers(t, func(t *testing.T, w *Window, _ *loopDriver) {
		background(w.Invalidate)
		if n := frames(t, w, 10, func(n int) {
			if n < 5 {
				background(w.Invalidate)
			}
		}); n != 5 {
			t.Errorf("%d frames, want 5", n)
		}
	})
}

// Many calls during one frame make one more frame, and then there is rest.
func TestInvalidateCoalesces(t *testing.T) {
	forBothRenderers(t, func(t *testing.T, w *Window, _ *loopDriver) {
		for range 100 {
			background(w.Invalidate)
		}
		if n := frames(t, w, 10, nil); n != 1 {
			t.Errorf("%d frames for calls before a frame, want 1", n)
		}
		background(w.Invalidate)
		if n := frames(t, w, 10, func(n int) {
			for range 100 {
				if n == 1 {
					background(w.Invalidate)
				}
			}
		}); n != 2 {
			t.Errorf("%d frames for calls during a frame, want 2", n)
		}
		if n := frames(t, w, 0, nil); n != 0 {
			t.Errorf("%d frames without a reason", n)
		}
	})
}

// A hidden window gets no frames but still wakes up, every time.
func TestInvalidateHidden(t *testing.T) {
	forBothRenderers(t, func(t *testing.T, w *Window, d *loopDriver) {
		d.hidden = true
		background(w.Invalidate)
		wakeups := 0
		for done := false; !done; {
			switch w.Event().(type) {
			case idleEvent:
				done = true
			case wakeupEvent:
				if wakeups++; wakeups == 1 {
					background(w.Invalidate)
				}
			}
		}
		if wakeups != 2 {
			t.Errorf("%d wake-ups, want 2", wakeups)
		}
		d.hidden, d.waiting = false, false
		if n := frames(t, w, 10, nil); n != 1 {
			t.Errorf("%d frames when shown again, want 1", n)
		}
	})
}

// Results from many goroutines at any time: the last one is always shown.
func TestInvalidateConcurrent(t *testing.T) {
	forBothRenderers(t, func(t *testing.T, w *Window, _ *loopDriver) {
		var mu sync.Mutex
		var sent sync.WaitGroup
		results, shown := 0, 0
		for range 8 {
			sent.Add(1)
			go func() {
				defer sent.Done()
				for range 500 {
					mu.Lock()
					results++
					mu.Unlock()
					w.Invalidate()
				}
			}()
		}
		all := make(chan struct{})
		go func() { sent.Wait(); close(all) }()
		look := func(int) {
			mu.Lock()
			shown = results
			mu.Unlock()
		}
		for running := true; running; {
			select {
			case <-all:
				running = false
			default:
			}
			frames(t, w, 1<<30, look)
		}
		if shown != 4000 {
			t.Errorf("shows %d of 4000 results", shown)
		}
	})
}
