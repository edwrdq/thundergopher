//go:build memdrive

package main

import (
	"bytes"
	"image"
	"io"
	"log"
	"runtime"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/screens"
)

// runDrive runs drive until it gives up and returns its output and exit code.
// The stand-in for os.Exit ends the driver goroutine, as nothing may follow.
func runDrive(t *testing.T, a *screens.App, frame, load time.Duration) (string, int) {
	t.Helper()
	oldFrame, oldLoad, oldExit, oldLog := frameTimeout, loadTimeout, exit, log.Writer()
	code := -1
	frameTimeout, loadTimeout = frame, load
	exit = func(c int) { code = c; runtime.Goexit() }
	log.SetOutput(io.Discard)

	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		drive(nil, a, &out)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		// The driver still uses the variables, so they are not restored.
		t.Fatal("drive did not give up")
	}
	frameTimeout, loadTimeout, exit = oldFrame, oldLoad, oldExit
	log.SetOutput(oldLog)
	return out.String(), code
}

func TestDriveReportsNoFrame(t *testing.T) {
	// Nothing lays this app out, like a window that gets no frames.
	got, code := runDrive(t, screens.New(nil), 20*time.Millisecond, time.Minute)
	if want := "failed no frame for 60 s; keep the window visible\n"; got != want || code != 1 {
		t.Fatalf("output %q, exit %d; want %q, exit 1", got, code, want)
	}
}

func TestDriveReportsListNotLoaded(t *testing.T) {
	// Frames arrive, but the app is never started, so no list loads.
	a := screens.New(nil)
	a.Env.Shaper = fonts.NewShaperNoSystem()
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		var ops op.Ops
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
			ops.Reset()
			a.Layout(layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(640, 480))})
		}
	}()
	defer func() { close(stop); <-stopped }()

	got, code := runDrive(t, a, 5*time.Second, 50*time.Millisecond)
	if want := "failed list did not load\n"; got != want || code != 1 {
		t.Fatalf("output %q, exit %d; want %q, exit 1", got, code, want)
	}
}
