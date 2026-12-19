// Command thundergopher-native is the native (Gio) thundergopher UI.
//
//	thundergopher-native                       real accounts (config + keyring)
//	thundergopher-native -demo                 fake accounts and mail, nothing real is touched
//	thundergopher-native -demo -png out.png [-size 1280x800] [-theme name] [-screen inbox]
//
// -screen is one of the screens.Scenes, or "all" to write one PNG per scene
// (out-<scene>.png). -png needs -demo: a headless render never reads the real
// config or keyring.
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gioui.org/app"
	"gioui.org/gpu/headless"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/screens"
	"github.com/edwrdq/thundergopher/native/theme"
)

func main() {
	demo := flag.Bool("demo", false, "use fake accounts and mail")
	pngPath := flag.String("png", "", "render to this PNG and exit (needs -demo)")
	sizeStr := flag.String("size", "1280x800", "window size, WxH")
	themeFlag := flag.String("theme", "", "theme name (default: the saved one, else gruvbox-dark)")
	screen := flag.String("screen", "inbox", "scene for -png: "+strings.Join(screens.Scenes, "|")+"|all")
	scale := flag.Float64("scale", 1, "pixels per dp for -png")
	flag.Parse()

	var w, h int
	if _, err := fmt.Sscanf(*sizeStr, "%dx%d", &w, &h); err != nil || w <= 0 || h <= 0 {
		log.Fatalf("bad -size %q", *sizeStr)
	}
	if *pngPath != "" && !*demo {
		log.Fatal("-png needs -demo: headless renders never touch the real config or keyring")
	}

	// be is where mail comes from; snd is what the compose confirm step sends
	// through. In demo mode the sender is a recorder that never sends.
	var be screens.Backend
	var snd core.Sender
	if *demo {
		d := screens.NewDemo(time.Now())
		be, snd = d, d
	} else {
		svc := core.New()
		be, snd = svc, svc
	}

	name := *themeFlag
	if name == "" {
		if st, err := be.LoadSettings(); err == nil {
			name = st.Theme
		}
	}
	if name == "" {
		name = theme.DefaultName
	}

	if *pngPath != "" {
		scenes := []string{*screen}
		if *screen == "all" {
			scenes = screens.Scenes
		}
		for _, sc := range scenes {
			path := *pngPath
			if *screen == "all" {
				path = strings.TrimSuffix(path, ".png") + "-" + sc + ".png"
			}
			// A fresh app per scene, so no state leaks between renders.
			d := screens.NewDemo(time.Now())
			a := newApp(d, d, name)
			a.be0().Latency = 0
			a.be0().SendDelay = 0
			if err := a.app.Prepare(sc); err != nil {
				log.Fatal(err)
			}
			if err := renderPNG(a.app, path, w, h, float32(*scale)); err != nil {
				log.Fatal(err)
			}
		}
		return
	}

	a := newApp(be, snd, name)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	win := new(app.Window)
	win.Option(app.Title("thundergopher"), app.Size(unit.Dp(w), unit.Dp(h)))
	a.app.SetInvalidate(win.Invalidate)
	a.app.Env.Fallback.SetInvalidate(win.Invalidate)
	a.app.SetClose(func() { win.Perform(system.ActionClose) })
	// Pages written for "open in browser": clear what a dead instance left,
	// and remove ours on the way out.
	pages := screens.NewPageStore()
	pages.Sweep()
	a.app.SetPageOpener(pages, screens.XDGPageOpener{})
	closeOnSignal(pages)
	startWatcher(ctx, a.app, name)
	startMemDrive(win, a.app)
	a.app.Start()
	go func() {
		err := run(win, a.app)
		pages.Close()
		if err != nil {
			log.Println(err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

// closeOnSignal removes the temporary pages when the process is told to stop.
// SIGKILL and a crash cannot be caught; the next start sweeps those up.
func closeOnSignal(pages *screens.PageStore) {
	sigs := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // leave nohup alone
		sigs = append(sigs, syscall.SIGHUP)
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, sigs...)
	go func() {
		s := <-ch
		pages.Close()
		code := 1
		if n, ok := s.(syscall.Signal); ok {
			code = 128 + int(n)
		}
		os.Exit(code)
	}()
}

// built bundles an App with its demo backend (for the zero-latency render).
type built struct {
	app *screens.App
	be  screens.Backend
}

func (b built) be0() *screens.Demo { return b.be.(*screens.Demo) }

func newApp(be screens.Backend, snd core.Sender, themeName string) built {
	a := screens.New(be)
	a.SetSender(snd)
	a.Env.Fallback = fonts.NewFallback()
	t, err := theme.LoadOrDefault(themeName)
	a.SetTheme(t, err)
	a.SetThemeName(themeName)
	return built{app: a, be: be}
}

// startWatcher keeps the theme live: edits to the theme file (or its bases)
// are picked up within 500 ms. A broken theme keeps the last good one and the
// error shows in the status line.
func startWatcher(ctx context.Context, a *screens.App, name string) {
	w := theme.NewWatcher(name, a.SetTheme)
	a.SetWatcher(w)
	t, err := w.Start(ctx)
	a.SetTheme(t, err)
}

func run(win *app.Window, a *screens.App) error {
	var ops op.Ops
	for {
		switch e := win.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case *app.ClosingEvent:
			// The window manager asked to close. With an unsent draft (or a
			// send in flight) keep the window open; compose asks first.
			if !a.CloseRequested() {
				e.Abort()
			}
		case app.FrameEvent:
			memFrame(e)
			gtx := app.NewContext(&ops, e)
			a.Layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

func renderPNG(a *screens.App, path string, w, h int, scale float32) error {
	win, err := headless.NewWindow(w, h)
	if err != nil {
		return fmt.Errorf("headless window: %w", err)
	}
	defer win.Release()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Now:         time.Now(),
		Constraints: layout.Exact(image.Pt(w, h)),
	}
	gtx.Metric.PxPerDp, gtx.Metric.PxPerSp = scale, scale
	a.Layout(gtx)
	// Fallback fonts load in the background: draw again until none are new.
	for a.Env.Fallback.Wait() {
		ops.Reset()
		a.Layout(gtx)
	}
	if err := win.Frame(&ops); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
