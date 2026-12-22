// Command native-blank is the smallest possible Gio window. It exists only
// to measure the baseline cost of Gio (binary size, linked libs, idle memory).
package main

import (
	"image/color"
	"log"
	"os"

	"gioui.org/app"
	"gioui.org/op"
	"gioui.org/op/paint"

	"github.com/edwrdq/thundergopher/native/render"
)

func main() {
	go func() {
		w := new(app.Window)
		w.Option(app.Title("thundergopher blank"), render.Option())
		if err := run(w); err != nil {
			log.Println(err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

func run(w *app.Window) error {
	var ops op.Ops
	bg := color.NRGBA{R: 0x1e, G: 0x1e, B: 0x2e, A: 0xff}
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			paint.Fill(gtx.Ops, bg)
			e.Frame(gtx.Ops)
		}
	}
}
