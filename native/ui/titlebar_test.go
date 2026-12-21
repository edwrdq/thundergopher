package ui

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/op"
)

type tbHarness struct {
	r    input.Router
	tb   TitleBar
	env  *Env
	w, h int
}

func (t *tbHarness) frame(maximized bool) (image.Point, system.Action) {
	gtx := testGtx(t.w, 400)
	gtx.Ops = new(op.Ops)
	gtx.Source = t.r.Source()
	d, act := t.tb.Layout(gtx, t.env, "thundergopher", maximized)
	t.r.Frame(gtx.Ops)
	return d.Size, act
}

func (t *tbHarness) click(x, y int) {
	for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
		ev := pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(y))}
		if k == pointer.Press {
			ev.Buttons = pointer.ButtonPrimary
		}
		t.r.Queue(ev)
	}
}

func TestTitleBarButtons(t *testing.T) {
	h := &tbHarness{env: testEnv(), w: 800}
	size, act := h.frame(false)
	if size.X != 800 || size.Y != int(TitleBarHeight) {
		t.Fatalf("size %v", size)
	}
	if act != 0 {
		t.Fatalf("action without a click: %v", act)
	}
	y := size.Y / 2
	btn := int(titleBtnWidth)
	cases := []struct {
		name      string
		x         int
		maximized bool
		want      system.Action
	}{
		{"minimize", 800 - 3*btn + btn/2, false, system.ActionMinimize},
		{"maximize", 800 - 2*btn + btn/2, false, system.ActionMaximize},
		{"restore", 800 - 2*btn + btn/2, true, system.ActionUnmaximize},
		{"close", 800 - btn/2, false, system.ActionClose},
	}
	for _, c := range cases {
		h.frame(c.maximized)
		h.click(c.x, y)
		_, got := h.frame(c.maximized)
		if got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
		if _, again := h.frame(c.maximized); again != 0 {
			t.Errorf("%s: click reported twice (%v)", c.name, again)
		}
	}
	// A click in the drag area (title) does nothing but move.
	h.frame(false)
	h.click(100, y)
	if _, got := h.frame(false); got != 0 {
		t.Errorf("title click: %v", got)
	}
}
