package ui

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
)

// PickerOption is one entry of a Picker.
type PickerOption struct{ Value, Label string }

// Picker is the themed stand-in for <select> (.input.picker-button plus
// .dropdown). Closed it is a bordered button showing the value and a "▾" in
// Text4. Open, a list with a BorderHover border opens below it; the item under
// the keyboard/pointer has the Active background and the current value is
// prefixed "› " in LabelColor.
//
// Keyboard (when focused): Enter/Space/Up/Down open; Up/Down/Home/End move;
// Enter/Space pick; Escape closes. Mouse: click the button to toggle, click an
// item to pick, click anywhere else to close.
//
// Overlay: the open list is recorded and run with op.Defer, so it is drawn at
// the end of the frame on top of everything laid out after the picker, and
// outside the clip of any scrolling parent. The Picker itself reports only the
// height of the closed button.
type Picker struct {
	Options []PickerOption
	// Value is the Value of the picked option.
	Value string

	open     bool
	hi       int
	scrollTo bool
	hovered  int

	btn      gesture.Click
	backdrop gesture.Click
	items    []gesture.Click
	list     layout.List
	hover    fade

	changed bool
}

// SetOpen opens or closes the list from code (galleries, screenshots).
func (p *Picker) SetOpen(open bool) {
	if open && !p.open {
		p.show()
	}
	p.open = open
}

// Open reports whether the list is showing.
func (p *Picker) Open() bool { return p.open }

// Highlight is the index of the highlighted item while open.
func (p *Picker) Highlight() int { return p.hi }

// Changed returns the newly picked value once after the user picked one.
func (p *Picker) Changed() (string, bool) {
	if !p.changed {
		return "", false
	}
	p.changed = false
	return p.Value, true
}

// Focused reports keyboard focus.
func (p *Picker) Focused(gtx layout.Context) bool { return gtx.Focused(p) }

// Focus asks for keyboard focus.
func (p *Picker) Focus(gtx layout.Context) { gtx.Execute(key.FocusCmd{Tag: p}) }

func (p *Picker) index() int {
	for i, o := range p.Options {
		if o.Value == p.Value {
			return i
		}
	}
	return 0
}

func (p *Picker) show() {
	p.hi = p.index()
	p.open = true
	p.scrollTo = true
	p.hovered = -1
}

func (p *Picker) pick(i int) {
	if i >= 0 && i < len(p.Options) && p.Options[i].Value != p.Value {
		p.Value = p.Options[i].Value
		p.changed = true
	}
	p.open = false
}

// HandleKey applies one key press to the state machine and reports whether
// the key was used. It is what Layout calls for key events; it is exported so
// the behaviour can be tested without a window.
func (p *Picker) HandleKey(name key.Name) bool {
	n := len(p.Options)
	if !p.open {
		switch name {
		case key.NameReturn, key.NameEnter, key.NameSpace, key.NameDownArrow, key.NameUpArrow:
			if n > 0 {
				p.show()
			}
			return true
		}
		return false
	}
	switch name {
	case key.NameDownArrow:
		p.hi = min(n-1, p.hi+1)
	case key.NameUpArrow:
		p.hi = max(0, p.hi-1)
	case key.NameHome:
		p.hi = 0
	case key.NameEnd:
		p.hi = max(0, n-1)
	case key.NameReturn, key.NameEnter, key.NameSpace:
		p.pick(p.hi)
	case key.NameEscape:
		p.open = false
	default:
		return false
	}
	p.scrollTo = true
	return true
}

var pickerKeys = []key.Name{
	key.NameReturn, key.NameEnter, key.NameSpace, key.NameDownArrow, key.NameUpArrow,
	key.NameHome, key.NameEnd,
}

// Layout draws the button across gtx.Constraints.Max.X and, when open, the list.
func (p *Picker) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	th := env.Th
	if len(p.items) < len(p.Options) {
		p.items = append(p.items, make([]gesture.Click, len(p.Options)-len(p.items))...)
	}

	// Input from the previous frame.
	toggled := false
	for {
		e, ok := p.btn.Update(gtx.Source)
		if !ok {
			break
		}
		if e.Kind == gesture.KindPress {
			p.Focus(gtx)
		}
		if e.Kind == gesture.KindClick {
			toggled = true
		}
	}
	outside := false
	for {
		e, ok := p.backdrop.Update(gtx.Source)
		if !ok {
			break
		}
		if e.Kind == gesture.KindClick {
			outside = true
		}
	}
	if toggled || outside {
		if p.open {
			p.open = false
		} else if toggled {
			p.show()
		}
	}
	for i := range p.items[:len(p.Options)] {
		for {
			e, ok := p.items[i].Update(gtx.Source)
			if !ok {
				break
			}
			if e.Kind == gesture.KindPress {
				p.pick(i)
			}
		}
	}
	for {
		ev, ok := gtx.Event(p.keyFilters()...)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			p.HandleKey(ke.Name)
		}
	}

	// Button.
	line := gtx.Dp(1)
	px, py := gtx.Dp(6), gtx.Dp(4)
	W := gtx.Constraints.Max.X
	label := p.Value
	for _, o := range p.Options {
		if o.Value == p.Value {
			label = o.Label
		}
	}
	arrow := "▾"
	if p.open {
		arrow = "▴"
	}
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(max(0, W-2*(px+line)), gtx.Constraints.Max.Y)}
	gap := gtx.Dp(8)
	rec := op.Record(gtx.Ops)
	cd := layout.Flex{Alignment: layout.Baseline}.Layout(g,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return env.Body(gtx, label, th.Text3)
		}),
		layout.Rigid(layout.Spacer{Width: pxDp(gtx, gap)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return env.Body(gtx, arrow, th.Text4)
		}),
	)
	call := rec.Stop()
	size := image.Pt(W, cd.Size.Y+2*(py+line))

	hot := p.btn.Hovered() || p.open || gtx.Focused(p)
	k := p.hover.step(gtx, hot, th.BorderHoverTransition)
	StrokeRect(gtx, image.Rectangle{Max: size}, line, lerpColor(th.Border, th.BorderHover, k))
	off := op.Offset(image.Pt(px+line, py+line)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()

	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	p.btn.Add(gtx.Ops)
	// Focus target for the keyboard; gestures use their own tags.
	keyArea(gtx, p)
	area.Pop()

	if p.open {
		p.layoutDropdown(gtx, env, size)
	}
	return layout.Dimensions{Size: size, Baseline: cd.Baseline + py + line}
}

func (p *Picker) keyFilters() []keyFilter {
	fs := []keyFilter{key.FocusFilter{Target: p}}
	for _, n := range pickerKeys {
		fs = append(fs, key.Filter{Focus: p, Name: n})
	}
	if p.open {
		fs = append(fs, key.Filter{Focus: p, Name: key.NameEscape})
	}
	return fs
}

func (p *Picker) layoutDropdown(gtx layout.Context, env *Env, btn image.Point) {
	th := env.Th
	bw := gtx.Dp(th.BorderThickness)
	itemPx, itemPy := gtx.Dp(8), gtx.Dp(4)
	listPad := gtx.Dp(2)
	maxH := gtx.Dp(th.EmDp(14))
	top := btn.Y + gtx.Dp(2) // top: calc(100% + 2px)

	// Pointer hover moves the highlight (onMouseEnter), but only when the
	// pointer moves to another item, so the keyboard is not fought.
	hov := -1
	for i := range p.Options {
		if p.items[i].Hovered() {
			hov = i
		}
	}
	if hov != p.hovered {
		p.hovered = hov
		if hov >= 0 {
			p.hi = hov
		}
	}

	rec := op.Record(gtx.Ops)
	dgtx := gtx
	dgtx.Constraints = layout.Constraints{Min: image.Pt(btn.X-2*bw, 0), Max: image.Pt(btn.X-2*bw, 1<<20)}
	// Layout the items in a macro to learn the height.
	inner := op.Record(gtx.Ops)
	ig := dgtx
	ig.Constraints.Max.Y = max(1, maxH-2*(bw+listPad))
	p.list.Axis = layout.Vertical
	if p.scrollTo {
		p.list.ScrollTo(p.hi)
		p.scrollTo = false
	}
	ld := p.list.Layout(ig, len(p.Options), func(gtx layout.Context, i int) layout.Dimensions {
		return p.layoutItem(gtx, env, i, itemPx, itemPy)
	})
	icall := inner.Stop()
	h := ld.Size.Y + 2*(bw+listPad)
	size := image.Pt(btn.X, h)

	// Click anywhere outside closes; it passes through to what is below.
	pass := pointer.PassOp{}.Push(gtx.Ops)
	huge := clip.Rect(image.Rect(-1<<14, -1<<14, 1<<14, 1<<14)).Push(gtx.Ops)
	p.backdrop.Add(gtx.Ops)
	huge.Pop()
	pass.Pop()

	off := op.Offset(image.Pt(0, top)).Push(gtx.Ops)
	FillRect(gtx, image.Rectangle{Max: size}, th.Bg4)
	StrokeRect(gtx, image.Rectangle{Max: size}, bw, th.BorderHover)
	o2 := op.Offset(image.Pt(bw, bw+listPad)).Push(gtx.Ops)
	cl := clip.Rect(image.Rectangle{Max: ld.Size}).Push(gtx.Ops)
	icall.Add(gtx.Ops)
	cl.Pop()
	o2.Pop()
	off.Pop()
	op.Defer(gtx.Ops, rec.Stop())
}

func (p *Picker) layoutItem(gtx layout.Context, env *Env, i, px, py int) layout.Dimensions {
	th := env.Th
	o := p.Options[i]
	W := gtx.Constraints.Max.X
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(max(0, W-2*px), gtx.Constraints.Max.Y)}
	rec := op.Record(gtx.Ops)
	var d layout.Dimensions
	if o.Value == p.Value {
		d = layout.Flex{}.Layout(g,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return env.Body(gtx, "› ", th.LabelColor)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return env.Body(gtx, o.Label, th.Text3)
			}),
		)
	} else {
		d = env.Body(g, o.Label, th.Text3)
	}
	call := rec.Stop()
	size := image.Pt(W, d.Size.Y+2*py)
	if i == p.hi {
		FillRect(gtx, image.Rectangle{Max: size}, th.Active)
	}
	off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	p.items[i].Add(gtx.Ops)
	area.Pop()
	return layout.Dimensions{Size: size}
}
