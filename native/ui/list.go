package ui

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
)

// ItemState is what List tells an item func about its row.
type ItemState struct {
	Index int
	// Cursor is the keyboard position of the list.
	Cursor bool
	// Hovered is true while the pointer is over the row.
	Hovered bool
}

// ListEventKind is the kind of a ListEvent.
type ListEventKind uint8

const (
	// ListMoved: the cursor moved (keyboard or click).
	ListMoved ListEventKind = iota
	// ListActivated: Enter pressed on the cursor row, or a row was clicked.
	ListActivated
)

// ListEvent is something the user did to the list.
type ListEvent struct {
	Kind  ListEventKind
	Index int
}

// List is a scrollable list with a keyboard cursor. When focused, j/k and
// Down/Up move the cursor (skipping rows for which Selectable is false, such
// as date dividers), Home/End go to the first/last selectable row, PageUp/
// PageDown move 10 selectable rows, Enter activates. Clicking a row moves the
// cursor, activates it and focuses the list; the mouse wheel scrolls. The
// cursor row is scrolled into view.
//
// A thin scrollbar indicator (3px, Border colour) is drawn at the right edge
// when the content overflows. It is an indicator only; it cannot be dragged.
//
// Keep a List in a struct field; do not copy it after first use.
type List struct {
	// Cursor is the keyboard position; -1 for none. Set it to move the cursor
	// from code (it is then scrolled into view).
	Cursor int
	// Selectable says whether row i can hold the cursor; nil means all rows.
	Selectable func(i int) bool
	// Gutter extends the list's area by this much on both sides, drawing rows
	// into the panel padding (set it to Theme.PanelPad inside a Panel). Row
	// bars (the unread marker) and the scrollbar live in that gutter, and the
	// scroll clip does not cut them off. Rows still lay out at the width the
	// caller gave.
	Gutter unit.Dp

	list     layout.List
	clicks   []gesture.Click
	events   []ListEvent
	lastSeen int
	scroll   bool
	count    int
	inited   bool
}

// Focus asks for keyboard focus.
func (l *List) Focus(gtx layout.Context) { gtx.Execute(key.FocusCmd{Tag: l}) }

// Focused reports keyboard focus.
func (l *List) Focused(gtx layout.Context) bool { return gtx.Focused(l) }

// Poll returns the next pending event, if any. Call it in a loop after Layout.
func (l *List) Poll() (ListEvent, bool) {
	if len(l.events) == 0 {
		return ListEvent{}, false
	}
	e := l.events[0]
	l.events = l.events[1:]
	return e, true
}

// SetCursor moves the cursor from code and scrolls it into view.
func (l *List) SetCursor(i int) {
	l.Cursor = i
	l.scroll = true
}

func (l *List) selectable(i int) bool { return l.Selectable == nil || l.Selectable(i) }

// NextSelectable returns the index reached from cur by moving steps rows in
// direction dir (+1 or -1), skipping rows for which ok is false. cur may be -1
// (nothing selected yet). It stays at the last selectable row it passed when
// it runs out of rows, and returns cur when there is no selectable row in that
// direction. ok may be nil (all selectable).
func NextSelectable(cur, dir, steps, n int, ok func(int) bool) int {
	if n <= 0 {
		return -1
	}
	if dir == 0 {
		return cur
	}
	pos := cur
	for s := 0; s < steps; s++ {
		next := pos
		for {
			next += dir
			if next < 0 || next >= n {
				next = -1
				break
			}
			if ok == nil || ok(next) {
				break
			}
		}
		if next == -1 {
			break
		}
		pos = next
	}
	return pos
}

// Move moves the cursor by steps rows (negative = up) among the n rows.
func (l *List) Move(steps, n int) {
	dir := 1
	if steps < 0 {
		dir, steps = -1, -steps
	}
	l.moveTo(NextSelectable(l.Cursor, dir, steps, n, l.Selectable))
}

func (l *List) moveTo(i int) {
	if i == l.Cursor || i < 0 {
		return
	}
	l.Cursor = i
	l.scroll = true
	l.events = append(l.events, ListEvent{Kind: ListMoved, Index: i})
}

var listKeys = []key.Name{
	"J", "K", key.NameDownArrow, key.NameUpArrow, key.NameHome, key.NameEnd,
	key.NamePageUp, key.NamePageDown, key.NameReturn, key.NameEnter,
}

// HandleKey applies one key press among n rows and reports whether it was
// used. Exported so the behaviour can be tested without a window.
func (l *List) HandleKey(name key.Name, n int) bool {
	switch name {
	case "J", key.NameDownArrow:
		l.Move(1, n)
	case "K", key.NameUpArrow:
		l.Move(-1, n)
	case key.NamePageDown:
		l.Move(10, n)
	case key.NamePageUp:
		l.Move(-10, n)
	case key.NameHome:
		l.moveTo(NextSelectable(-1, 1, 1, n, l.Selectable))
	case key.NameEnd:
		l.moveTo(NextSelectable(n, -1, 1, n, l.Selectable))
	case key.NameReturn, key.NameEnter:
		if l.Cursor >= 0 && l.Cursor < n {
			l.events = append(l.events, ListEvent{Kind: ListActivated, Index: l.Cursor})
		}
	default:
		return false
	}
	return true
}

// Layout draws n rows. item lays out row i (it gets the constraints of the
// list width) and returns its size. The list fills gtx.Constraints.Max.
func (l *List) Layout(gtx layout.Context, env *Env, n int, item func(gtx layout.Context, st ItemState) layout.Dimensions) layout.Dimensions {
	th := env.Th
	if !l.inited {
		l.inited = true
		l.list.Axis = layout.Vertical
		if l.Cursor == 0 && !l.selectable(0) {
			l.Cursor = NextSelectable(-1, 1, 1, n, l.Selectable)
		}
	}
	if len(l.clicks) < n {
		l.clicks = append(l.clicks, make([]gesture.Click, n-len(l.clicks))...)
	}
	l.count = n

	// Keyboard.
	filters := []keyFilter{key.FocusFilter{Target: l}}
	for _, k := range listKeys {
		filters = append(filters, key.Filter{Focus: l, Name: k})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			l.HandleKey(ke.Name, n)
		}
	}
	if l.Cursor >= n {
		l.Cursor = n - 1
	}
	if l.scroll {
		l.scrollIntoView(gtx)
	}

	g := gtx.Dp(l.Gutter)
	W, H := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	full := image.Pt(W+2*g, H)

	defer opOffsetX(gtx, -g)()
	defer clip.Rect(image.Rectangle{Max: full}).Push(gtx.Ops).Pop()
	keyArea(gtx, l)

	lg := gtx
	lg.Constraints = layout.Constraints{Min: full, Max: full}
	dims := l.list.Layout(lg, n, func(gtx layout.Context, i int) layout.Dimensions {
		cg := gtx
		cg.Constraints = layout.Constraints{Max: image.Pt(W, 1<<20)}
		sel := l.selectable(i)
		// Process clicks from the last frame.
		if sel {
			for {
				e, ok := l.clicks[i].Update(gtx.Source)
				if !ok {
					break
				}
				if e.Kind == gesture.KindClick {
					l.Focus(gtx)
					l.moveTo(i)
					l.events = append(l.events, ListEvent{Kind: ListActivated, Index: i})
				}
			}
		}
		st := ItemState{Index: i, Cursor: i == l.Cursor, Hovered: sel && l.clicks[i].Hovered()}
		defer opOffsetX(gtx, g)()
		d := item(cg, st)
		if sel {
			defer clip.Rect(image.Rectangle{Max: d.Size}).Push(gtx.Ops).Pop()
			l.clicks[i].Add(gtx.Ops)
		}
		return layout.Dimensions{Size: image.Pt(W+2*g, d.Size.Y)}
	})
	l.drawScrollbar(gtx, env, full, g)
	_ = th
	return layout.Dimensions{Size: image.Pt(W, dims.Size.Y)}
}

func (l *List) scrollIntoView(gtx layout.Context) {
	p := l.list.Position
	c := l.Cursor
	if c < 0 {
		l.scroll = false
		return
	}
	lastFull := p.First + p.Count - 1
	if p.OffsetLast < 0 {
		lastFull--
	}
	switch {
	case c < p.First || (c == p.First && p.Offset > 0):
		t := c
		// Show a divider directly above the cursor row too.
		for t > 0 && !l.selectable(t-1) {
			t--
		}
		l.list.ScrollTo(t)
		l.scroll = false
	case c > lastFull && p.Count > 0:
		// Step down one row at a time until the cursor is fully visible;
		// row heights differ, so one step is not always enough.
		l.list.ScrollTo(p.First + max(1, c-lastFull))
		gtx.Execute(invalidate())
	default:
		l.scroll = false
	}
}

func (l *List) drawScrollbar(gtx layout.Context, env *Env, full image.Point, gutter int) {
	p := l.list.Position
	if l.count == 0 || p.Length <= full.Y || p.Length == 0 {
		return
	}
	item := float32(p.Length) / float32(l.count)
	start := (float32(p.First)*item + float32(p.Offset)) / float32(p.Length)
	size := float32(full.Y) / float32(p.Length)
	hh := max(gtx.Dp(12), int(size*float32(full.Y)))
	y := int(start * float32(full.Y))
	y = max(0, min(y, full.Y-hh))
	w := gtx.Dp(3)
	x := full.X - gutter/2 - w/2
	if gutter == 0 {
		x = full.X - w
	}
	FillRect(gtx, image.Rect(x, y, x+w, y+hh), env.Th.Border)
}
