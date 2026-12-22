// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"errors"
	"image"
	"image/color"
	"log"

	"gioui.org/gpu"
	"gioui.org/op"
)

// softDriver is implemented by drivers that can show pixels drawn by the CPU.
type softDriver interface {
	// softPresent draws the frame loaded in r and shows it. sync is set when
	// the window system may have lost what was shown before. An error means
	// that this window can not be drawn by the CPU.
	softPresent(r *gpu.Soft, size image.Point, sync bool) error
}

// softFrame draws frame with the CPU renderer.
func (w *Window) softFrame(frame *op.Ops, size image.Point, sync bool) error {
	d, ok := w.driver.(softDriver)
	if !ok {
		return errors.New("not supported on this platform")
	}
	if err := w.soft.Load(frame, size, color.NRGBA{A: 0xff, R: 0xff, G: 0xff, B: 0xff}); err != nil {
		// What was decoded is still worth showing.
		log.Print(err)
	}
	return d.softPresent(w.soft, size, sync)
}
