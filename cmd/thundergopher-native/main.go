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
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/gpu/headless"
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

	var be screens.Backend
	if *demo {
		be = screens.NewDemo(time.Now())
	} else {
		be = core.New()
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
			a := newApp(screens.NewDemo(time.Now()), name)
			a.be0().Latency = 0
			if err := a.app.Prepare(sc); err != nil {
				log.Fatal(err)
			}
			if err := renderPNG(a.app, path, w, h, float32(*scale)); err != nil {
				log.Fatal(err)
			}
		}
		return
	}

	a := newApp(be, name)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	win := new(app.Window)
	win.Option(app.Title("thundergopher"), app.Size(unit.Dp(w), unit.Dp(h)))
	a.app.SetInvalidate(win.Invalidate)
	startWatcher(ctx, a.app, name)
	a.app.Start()
	go func() {
		if err := run(win, a.app); err != nil {
			log.Println(err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

// built bundles an App with its demo backend (for the zero-latency render).
type built struct {
	app *screens.App
	be  screens.Backend
}

func (b built) be0() *screens.Demo { return b.be.(*screens.Demo) }

func newApp(be screens.Backend, themeName string) built {
	a := screens.New(be)
	a.Env.Shaper = fonts.NewShaper()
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
		case app.FrameEvent:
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
