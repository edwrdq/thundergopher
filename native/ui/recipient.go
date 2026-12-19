package ui

import (
	"image"
	"strings"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
)

// Contact is one autofill suggestion. Name may be empty.
type Contact struct{ Name, Addr string }

// MaxSuggestions is the most suggestions shown (RecipientInput.tsx: MAX).
const MaxSuggestions = 6

// BareAddr turns "Name <a@b>" into "a@b"; anything else is returned trimmed.
func BareAddr(s string) string {
	if i := strings.IndexByte(s, '<'); i >= 0 {
		if j := strings.IndexByte(s[i+1:], '>'); j > 0 {
			return strings.TrimSpace(s[i+1 : i+1+j])
		}
	}
	return strings.TrimSpace(s)
}

// splitRecipients cuts value after its last "," or ";": head keeps the
// separator, part is what is being typed.
func splitRecipients(value string) (head, part string) {
	cut := max(strings.LastIndexByte(value, ','), strings.LastIndexByte(value, ';')) + 1
	return value[:cut], value[cut:]
}

// Suggest returns the autofill matches for the part of value after the last
// "," or ";" (RecipientInput.tsx): contacts whose address or name contains the
// typed text (case-insensitive), not already entered before it, prefix matches
// first, at most MaxSuggestions, and none when the only hit is exactly what
// was typed. It never touches the network or storage.
func Suggest(value string, contacts []Contact) []Contact {
	head, rawPart := splitRecipients(value)
	part := strings.ToLower(strings.TrimSpace(rawPart))
	if part == "" {
		return nil
	}
	taken := map[string]bool{}
	for _, s := range strings.FieldsFunc(head, func(r rune) bool { return r == ',' || r == ';' }) {
		if a := strings.ToLower(BareAddr(s)); a != "" {
			taken[a] = true
		}
	}
	var hits []Contact
	for _, c := range contacts {
		a := strings.ToLower(c.Addr)
		if taken[a] {
			continue
		}
		if strings.Contains(a, part) || strings.Contains(strings.ToLower(c.Name), part) {
			hits = append(hits, c)
		}
	}
	starts := func(c Contact) bool {
		if strings.HasPrefix(strings.ToLower(c.Addr), part) {
			return true
		}
		for _, w := range strings.Fields(strings.ToLower(c.Name)) {
			if strings.HasPrefix(w, part) {
				return true
			}
		}
		return false
	}
	// Stable partition: prefix matches first, original order inside each group.
	var first, rest []Contact
	for _, c := range hits {
		if starts(c) {
			first = append(first, c)
		} else {
			rest = append(rest, c)
		}
	}
	hits = append(first, rest...)
	if len(hits) == 1 && strings.ToLower(hits[0].Addr) == part {
		return nil
	}
	return hits[:min(len(hits), MaxSuggestions)]
}

// Accept returns value with the part being typed replaced by "addr, ".
func Accept(value string, c Contact) string {
	head, _ := splitRecipients(value)
	if head != "" {
		head += " "
	}
	return head + c.Addr + ", "
}

// RecipientInput is a comma/semicolon separated Input that suggests contacts
// for the part after the last separator (RecipientInput.tsx). Arrow keys move,
// Tab or Enter accept, Escape closes only the list. The list is drawn like
// Picker's open list, on top of everything (op.Defer).
//
// Keep it in a struct field; do not copy it after first use.
type RecipientInput struct {
	Input
	// Contacts supplies the candidates. It is called only while the field
	// has text after the last separator.
	Contacts func() []Contact
	// ShowList shows the list without keyboard focus (galleries, screenshots).
	ShowList bool

	open     bool
	hi       int
	last     string
	wasFocus bool
	matches  []Contact
	shown    bool
	items    [8]gesture.Click
	hovered  int
}

// ListShown reports whether the suggestion list was showing at the last Layout.
func (r *RecipientInput) ListShown() bool { return r.shown }

// Matches returns the suggestions at the last Layout.
func (r *RecipientInput) Matches() []Contact { return r.matches }

// Highlight is the index of the highlighted suggestion.
func (r *RecipientInput) Highlight() int { return r.hi }

// SetTextEnd replaces the content and puts the caret at its end.
func (r *RecipientInput) SetTextEnd(s string) {
	r.ed.SetText(s)
	r.ed.SetCaret(r.ed.Len(), r.ed.Len())
	r.last = s
}

func (r *RecipientInput) accept(gtx layout.Context, c Contact) {
	r.SetTextEnd(Accept(r.ed.Text(), c))
	r.hi = 0
	r.changed = true
	r.Focus(gtx)
}

func (r *RecipientInput) cur() int { return min(r.hi, len(r.matches)-1) }

// Layout draws the field and, when there are suggestions, the list below it.
func (r *RecipientInput) Layout(gtx layout.Context, env *Env) layout.Dimensions {
	focused := gtx.Focused(&r.ed)
	if r.wasFocus && !focused {
		r.open = false // onBlur
	}
	r.wasFocus = focused

	// Keys first, so the editor does not see the ones the list takes. The
	// filters are only asked for while the list shows, so Tab keeps moving
	// focus and Enter keeps its normal meaning otherwise.
	if focused && r.shown {
		fs := []keyFilter{
			key.Filter{Focus: &r.ed, Name: key.NameDownArrow},
			key.Filter{Focus: &r.ed, Name: key.NameUpArrow},
			key.Filter{Focus: &r.ed, Name: key.NameTab},
			key.Filter{Focus: &r.ed, Name: key.NameReturn},
			key.Filter{Focus: &r.ed, Name: key.NameEnter},
			key.Filter{Focus: &r.ed, Name: key.NameEscape},
		}
		for {
			ev, ok := gtx.Event(fs...)
			if !ok {
				break
			}
			ke, ok := ev.(key.Event)
			if !ok || ke.State != key.Press || len(r.matches) == 0 {
				continue
			}
			switch ke.Name {
			case key.NameDownArrow:
				r.hi = min(len(r.matches)-1, r.cur()+1)
			case key.NameUpArrow:
				r.hi = max(0, r.cur()-1)
			case key.NameTab, key.NameReturn, key.NameEnter:
				r.accept(gtx, r.matches[r.cur()])
			case key.NameEscape:
				r.open = false
			}
		}
	}
	// Pointer: mousedown on a suggestion accepts it.
	for i := range r.matches[:min(len(r.matches), len(r.items))] {
		for {
			e, ok := r.items[i].Update(gtx.Source)
			if !ok {
				break
			}
			if e.Kind == gesture.KindPress {
				r.accept(gtx, r.matches[i])
			}
		}
	}

	d := r.Input.Layout(gtx, env)

	// onChange: typing opens the list again and resets the highlight.
	if text := r.ed.Text(); text != r.last {
		r.last = text
		r.open = true
		r.hi = 0
	}
	r.matches, r.shown = nil, false
	if (r.open && focused || r.ShowList) && r.Contacts != nil {
		if _, part := splitRecipients(r.last); strings.TrimSpace(part) != "" {
			r.matches = Suggest(r.last, r.Contacts())
			r.shown = len(r.matches) > 0
		}
	}
	if r.shown {
		r.layoutList(gtx, env, d.Size)
	}
	return d
}

func (r *RecipientInput) layoutList(gtx layout.Context, env *Env, field image.Point) {
	th := env.Th
	bw := gtx.Dp(th.BorderThickness)
	itemPx, itemPy := gtx.Dp(8), gtx.Dp(4)
	listPad := gtx.Dp(2)
	top := field.Y + gtx.Dp(2) // top: calc(100% + 2px)

	hov := -1
	for i := range r.matches[:min(len(r.matches), len(r.items))] {
		if r.items[i].Hovered() {
			hov = i
		}
	}
	if hov != r.hovered {
		r.hovered = hov
		if hov >= 0 {
			r.hi = hov
		}
	}

	rec := op.Record(gtx.Ops)
	w := field.X - 2*bw
	y := bw + listPad
	var itemCalls []op.CallOp
	var itemOffs []int
	for i, c := range r.matches[:min(len(r.matches), len(r.items))] {
		ig := gtx
		ig.Constraints = layout.Constraints{Max: image.Pt(w, 1<<20)}
		ir := op.Record(gtx.Ops)
		d := r.layoutItem(ig, env, i, c, w, itemPx, itemPy)
		itemCalls = append(itemCalls, ir.Stop())
		itemOffs = append(itemOffs, y)
		y += d.Size.Y
	}
	h := y + listPad + bw
	size := image.Pt(field.X, h)

	off := op.Offset(image.Pt(0, top)).Push(gtx.Ops)
	FillRect(gtx, image.Rectangle{Max: size}, th.Bg4)
	StrokeRect(gtx, image.Rectangle{Max: size}, bw, th.BorderHover)
	for i, c := range itemCalls {
		o := op.Offset(image.Pt(bw, itemOffs[i])).Push(gtx.Ops)
		c.Add(gtx.Ops)
		o.Pop()
	}
	off.Pop()
	op.Defer(gtx.Ops, rec.Stop())
}

func (r *RecipientInput) layoutItem(gtx layout.Context, env *Env, i int, c Contact, w, px, py int) layout.Dimensions {
	th := env.Th
	g := gtx
	g.Constraints = layout.Constraints{Max: image.Pt(max(0, w-2*px), gtx.Constraints.Max.Y)}
	rec := op.Record(gtx.Ops)
	var d layout.Dimensions
	if c.Name != "" && c.Name != c.Addr {
		d = layout.Flex{Alignment: layout.Baseline}.Layout(g,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = gtx.Constraints.Max.X * 6 / 10
				return env.Body(gtx, c.Name, th.Text3)
			}),
			layout.Rigid(layout.Spacer{Width: pxDp(gtx, env.Ch(gtx, th.FontSize, BodyWeight))}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return env.Small(gtx, c.Addr, th.Text4)
			}),
		)
	} else {
		d = env.Body(g, c.Addr, th.Text3)
	}
	call := rec.Stop()
	size := image.Pt(w, d.Size.Y+2*py)
	if i == r.cur() {
		FillRect(gtx, image.Rectangle{Max: size}, th.Active)
	}
	off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	r.items[i].Add(gtx.Ops)
	area.Pop()
	return layout.Dimensions{Size: size}
}
