package ui

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
)

// Hit is a mouse hit area: it reports presses and clicks and whether the
// pointer is over it. Results are sticky until read, so a widget that is laid
// out twice in a frame (a measuring pass) cannot lose an event.
//
// Keep a Hit in a struct field; do not copy it after first use.
type Hit struct {
	click   gesture.Click
	pressed bool
	clicked bool
}

// Add registers the area (a rectangle from the origin to size) at the current
// offset. With pass the pointer events also reach what is below (a panel
// noticing a click on a row). With cursor the pointer shows as a hand.
func (h *Hit) Add(gtx layout.Context, size image.Point, pass, cursor bool) {
	for {
		e, ok := h.click.Update(gtx.Source)
		if !ok {
			break
		}
		switch e.Kind {
		case gesture.KindPress:
			h.pressed = true
		case gesture.KindClick:
			h.clicked = true
		}
	}
	if pass {
		defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	}
	defer clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops).Pop()
	if cursor {
		pointer.CursorPointer.Add(gtx.Ops)
	}
	h.click.Add(gtx.Ops)
}

// Hovered reports whether the pointer is over the area.
func (h *Hit) Hovered() bool { return h.click.Hovered() }

// Pressed reports (once) a button press since the last call.
func (h *Hit) Pressed() bool { p := h.pressed; h.pressed = false; return p }

// Clicked reports (once) a click since the last call.
func (h *Hit) Clicked() bool { c := h.clicked; h.clicked = false; return c }
