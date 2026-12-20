package ui

import (
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

// fade animates a 0..1 value towards a target over a duration, driven by
// gtx.Now. It is how border-hover-transition is applied to colours.
type fade struct {
	v      float32
	last   time.Time
	inited bool
}

// step moves towards target (0 or 1) and returns the new value. It requests
// another frame while the value is still moving. A zero duration, or the first
// call, jumps straight to the target.
func (f *fade) step(gtx layout.Context, target bool, dur time.Duration) float32 {
	t := float32(0)
	if target {
		t = 1
	}
	if !f.inited || dur <= 0 || gtx.Now.IsZero() {
		f.inited, f.v, f.last = true, t, gtx.Now
		return f.v
	}
	dt := gtx.Now.Sub(f.last)
	f.last = gtx.Now
	if f.v != t {
		d := float32(dt) / float32(dur)
		if f.v < t {
			f.v += d
			if f.v > t {
				f.v = t
			}
		} else {
			f.v -= d
			if f.v < t {
				f.v = t
			}
		}
		if f.v != t {
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	return f.v
}
