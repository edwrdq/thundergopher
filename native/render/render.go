// Package render picks what draws the UI: the GPU, or the CPU when
// THUNDERGOPHER_RENDERER=cpu. See docs/cpu-renderer.md.
package render

import (
	"os"

	"gioui.org/app"
	"gioui.org/gpu/headless"
)

// CPU reports whether the user asked for the CPU renderer. Any value other
// than "cpu" means the GPU.
func CPU() bool { return os.Getenv("THUNDERGOPHER_RENDERER") == "cpu" }

// Option applies the choice to a new window.
func Option() app.Option { return app.CPURenderer(CPU()) }

// Headless is a window for rendering to an image. On the CPU it never touches
// EGL.
func Headless(w, h int) (*headless.Window, error) {
	if CPU() {
		return headless.NewSoftWindow(w, h), nil
	}
	return headless.NewWindow(w, h)
}
