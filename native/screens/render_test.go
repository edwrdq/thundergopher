package screens

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"gioui.org/gpu"
	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/theme"
)

// Tests of the CPU renderer (third_party/gio/gpu/soft.go) with the real
// screens.

// preparedScene is a demo app showing the named scene.
func preparedScene(t testing.TB, name string) *App {
	t.Helper()
	// A fixed time of day, so that dates have the same width in every run.
	d := NewDemo(time.Date(2026, 5, 12, 15, 0, 0, 0, time.Local))
	d.Latency, d.SendDelay = 0, 0
	a := New(d)
	a.SetSender(d)
	a.Env.Fallback = fonts.NewFallback()
	a.SetTheme(theme.Default(), nil)
	if err := a.Prepare(name); err != nil {
		t.Fatal(err)
	}
	return a
}

// layoutScene lays a out until no more fallback fonts or pictures arrive.
func layoutScene(a *App, ops *op.Ops, size image.Point, scale float32) {
	gtx := layout.Context{
		Ops: ops, Now: time.Now(), Constraints: layout.Exact(size),
		Metric: unit.Metric{PxPerDp: scale, PxPerSp: scale},
	}
	for {
		ops.Reset()
		a.Layout(gtx)
		if !a.Env.Fallback.Wait() && !a.WaitPictures() {
			return
		}
	}
}

// diffImages returns the mean and the largest difference of a channel, and how
// many pixels differ by more than 40.
func diffImages(a, b *image.RGBA) (mean float64, largest, far int) {
	sum := 0
	for i := 0; i < len(a.Pix); i += 4 {
		m := 0
		for j := range 4 {
			d := int(a.Pix[i+j]) - int(b.Pix[i+j])
			m = max(m, d, -d)
		}
		sum += m
		largest = max(largest, m)
		if m > 40 {
			far++
		}
	}
	return float64(sum) / float64(len(a.Pix)/4), largest, far
}

func TestCPURendererMatchesGPU(t *testing.T) {
	for _, tc := range []struct {
		size  image.Point
		scale float32
	}{{image.Pt(1280, 800), 1}, {image.Pt(1100, 900), 1.5}} {
		gwin, err := headless.NewWindow(tc.size.X, tc.size.Y)
		if err != nil {
			t.Logf("no GPU, rendering on the CPU only: %v", err)
		} else {
			defer gwin.Release()
		}
		cwin := headless.NewSoftWindow(tc.size.X, tc.size.Y)
		for _, name := range Scenes {
			a := preparedScene(t, name)
			var ops op.Ops
			layoutScene(a, &ops, tc.size, tc.scale)
			cpu := image.NewRGBA(image.Rectangle{Max: tc.size})
			if err := cwin.Frame(&ops); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if err := cwin.Screenshot(cpu); err != nil {
				t.Fatal(err)
			}
			colors := map[[4]byte]bool{}
			for i := 0; i < len(cpu.Pix); i += 4 {
				colors[[4]byte(cpu.Pix[i:i+4])] = true
			}
			if len(colors) < 20 {
				t.Errorf("%s: only %d colors, the scene is missing", name, len(colors))
			}
			if gwin == nil {
				continue
			}
			ref := image.NewRGBA(image.Rectangle{Max: tc.size})
			if err := gwin.Frame(&ops); err != nil {
				t.Fatal(err)
			}
			if err := gwin.Screenshot(ref); err != nil {
				t.Fatal(err)
			}
			// Antialiased edges differ a little: Gio's shader approximates
			// coverage and the CPU computes it.
			if mean, largest, far := diffImages(ref, cpu); mean > 1 || far > 20 || largest > 96 {
				t.Errorf("%s at %v: mean difference %.2f, largest %d, %d pixels above 40", name, tc.size, mean, largest, far)
			}
		}
	}
}

// Using the app must leave the same pixels as drawing every frame in full,
// with two buffers that are each a different number of frames old.
func TestCPURendererPartialRedraw(t *testing.T) {
	a := preparedScene(t, "inbox")
	var s gpu.Soft
	var bufs [2]*image.RGBA
	var held [2]gpu.SoftTarget
	var ops op.Ops
	size, frame, partial := image.Pt(1280, 800), 0, 0
	step := func(what string) {
		t.Helper()
		layoutScene(a, &ops, size, 1)
		bg := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
		if err := s.Load(&ops, size, bg); err != nil {
			t.Fatal(err)
		}
		// 0, 1, 1, 0, 0, 1, ...
		i := (frame + 1) / 2 % 2
		frame++
		if bufs[i] == nil || bufs[i].Rect.Max != size {
			bufs[i] = image.NewRGBA(image.Rectangle{Max: size})
		}
		damage := s.Damage(&held[i])
		area := 0
		for _, r := range damage {
			area += r.Dx() * r.Dy()
		}
		if area < size.X*size.Y {
			partial++
		}
		s.Draw(bufs[i], damage)
		want := image.NewRGBA(image.Rectangle{Max: size})
		if err := new(gpu.Soft).Render(&ops, want, bg); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want.Pix, bufs[i].Pix) {
			mean, largest, _ := diffImages(want, bufs[i])
			t.Fatalf("%s: differs from a full redraw, mean %.3f, largest %d", what, mean, largest)
		}
	}
	settle := func() {
		t.Helper()
		if err := a.settle(5 * time.Second); err != nil {
			t.Fatal(err)
		}
	}
	step("start")
	step("again")
	for i := range 4 {
		a.list.SetCursor(2 + i)
		step("cursor")
	}
	for i := range 3 {
		a.openItem(2 + i)
		step("opening")
		settle()
		step("open")
		for f := range 4 {
			a.reader.list.Position.Offset += 13 * f
			step("scroll")
		}
	}
	size = image.Pt(901, 677)
	step("smaller")
	step("smaller again")
	size = image.Pt(1920, 1080)
	step("larger")
	a.closeMessage()
	step("closed")
	if partial < 10 {
		t.Errorf("only %d of %d frames were partial", partial, frame)
	}
}

// Rendering on the CPU must not load a GPU driver. The test binary has other
// tests that do, so look at a process of its own.
func TestCPURendererLoadsNoDriver(t *testing.T) {
	const env = "THUNDERGOPHER_TEST_MAPS"
	if os.Getenv(env) == "" {
		if _, err := os.Stat("/proc/self/maps"); err != nil {
			t.Skip("no /proc/self/maps")
		}
		out, err := selfTest(t, env)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	a := preparedScene(t, "message")
	var ops op.Ops
	layoutScene(a, &ops, image.Pt(800, 600), 1)
	if err := headless.NewSoftWindow(800, 600).Frame(&ops); err != nil {
		t.Fatal(err)
	}
	maps, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.Lines(string(maps)) {
		l = strings.ToLower(l)
		for _, lib := range []string{"mesa", "gallium", "llvm", "nvidia", "libgles", "/dri/"} {
			if strings.Contains(l, lib) {
				t.Errorf("driver library mapped: %s", l)
			}
		}
	}
}

func benchFrame(b *testing.B, size image.Point, partial bool) {
	a := preparedScene(b, "message")
	var ops [2]op.Ops
	layoutScene(a, &ops[0], size, 1)
	a.list.SetCursor(6)
	layoutScene(a, &ops[1], size, 1)
	var s gpu.Soft
	var held gpu.SoftTarget
	img := image.NewRGBA(image.Rectangle{Max: size})
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if !partial {
			held = gpu.SoftTarget{}
		}
		if err := s.Load(&ops[i%2], size, color.NRGBA{A: 255}); err != nil {
			b.Fatal(err)
		}
		s.Draw(img, s.Damage(&held))
	}
}

func BenchmarkCPUFullFrame(b *testing.B)    { benchFrame(b, image.Pt(1280, 800), false) }
func BenchmarkCPUFullFrameHD(b *testing.B)  { benchFrame(b, image.Pt(1920, 1080), false) }
func BenchmarkCPUCursorMove(b *testing.B)   { benchFrame(b, image.Pt(1280, 800), true) }
func BenchmarkCPUCursorMoveHD(b *testing.B) { benchFrame(b, image.Pt(1920, 1080), true) }

// selfTest runs the calling test alone in a new process, with env set.
func selfTest(t *testing.T, env string) ([]byte, error) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), env+"=1")
	return cmd.CombinedOutput()
}
