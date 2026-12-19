package ui

import (
	"image"
	"image/color"
	"reflect"
	"testing"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/theme"
)

func testEnv() *Env {
	return &Env{Th: theme.Default(), Shaper: fonts.NewShaperNoSystem()}
}

func testGtx(w, h int) layout.Context {
	return layout.Context{
		Ops:         new(op.Ops),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(w, h)},
	}
}

func TestMixColors(t *testing.T) {
	a := color.NRGBA{R: 200, G: 100, B: 0, A: 255}
	b := color.NRGBA{R: 0, G: 100, B: 200, A: 255}
	if got := MixColors(a, b, 1); got != a {
		t.Errorf("t=1: %v", got)
	}
	if got := MixColors(a, b, 0); got != b {
		t.Errorf("t=0: %v", got)
	}
	if got, want := MixColors(a, b, 0.5), (color.NRGBA{R: 100, G: 100, B: 100, A: 255}); got != want {
		t.Errorf("t=.5: %v want %v", got, want)
	}
	// 65/35 like color-mix(in srgb, a 65%, b).
	if got, want := MixColors(a, b, 0.65), (color.NRGBA{R: 130, G: 100, B: 70, A: 255}); got != want {
		t.Errorf("t=.65: %v want %v", got, want)
	}
}

func TestSubjectColorFromTheme(t *testing.T) {
	th := theme.Default()
	got := SubjectColor(th)
	want := MixColors(th.Text3, th.Text4, 0.65)
	if got != want {
		t.Fatalf("got %v want %v", got, want)
	}
	// Strictly between the two text colours on every channel.
	lo := func(x, y uint8) (uint8, uint8) {
		if x < y {
			return x, y
		}
		return y, x
	}
	for _, c := range [][3]uint8{{th.Text3.R, th.Text4.R, got.R}, {th.Text3.G, th.Text4.G, got.G}, {th.Text3.B, th.Text4.B, got.B}} {
		a, b := lo(c[0], c[1])
		if c[2] < a || c[2] > b {
			t.Errorf("channel %d outside [%d,%d]", c[2], a, b)
		}
	}
}

func TestNextSelectableSkipsDividers(t *testing.T) {
	// 0 div, 1 mail, 2 mail, 3 div, 4 mail, 5 div
	div := map[int]bool{0: true, 3: true, 5: true}
	ok := func(i int) bool { return !div[i] }
	cases := []struct{ cur, dir, steps, want int }{
		{-1, 1, 1, 1},
		{1, 1, 1, 2},
		{2, 1, 1, 4}, // skips the divider at 3
		{4, 1, 1, 4}, // trailing divider: stay
		{4, -1, 1, 2},
		{1, -1, 1, 1}, // leading divider: stay
		{1, 1, 10, 4}, // page stops at the last selectable
		{4, -1, 10, 1},
	}
	for _, c := range cases {
		if got := NextSelectable(c.cur, c.dir, c.steps, 6, ok); got != c.want {
			t.Errorf("cur=%d dir=%d steps=%d: got %d want %d", c.cur, c.dir, c.steps, got, c.want)
		}
	}
	if got := NextSelectable(-1, 1, 1, 0, ok); got != -1 {
		t.Errorf("empty list: %d", got)
	}
}

func TestListKeys(t *testing.T) {
	div := map[int]bool{0: true, 3: true}
	l := &List{Cursor: -1, Selectable: func(i int) bool { return !div[i] }}
	n := 6
	for _, k := range []key.Name{"J", "J", "J", "J"} {
		l.HandleKey(k, n)
	}
	if l.Cursor != 5 { // 1, 2, over the divider to 4, then 5
		t.Fatalf("cursor %d", l.Cursor)
	}
	l.HandleKey("K", n)
	l.HandleKey(key.NameUpArrow, n)
	if l.Cursor != 2 {
		t.Fatalf("after k,up: %d", l.Cursor)
	}
	l.HandleKey(key.NameHome, n)
	if l.Cursor != 1 {
		t.Fatalf("home: %d", l.Cursor)
	}
	l.HandleKey(key.NameEnd, n)
	if l.Cursor != 5 {
		t.Fatalf("end: %d", l.Cursor)
	}
	var kinds []ListEventKind
	for {
		e, ok := l.Poll()
		if !ok {
			break
		}
		kinds = append(kinds, e.Kind)
	}
	l.HandleKey(key.NameReturn, n)
	e, ok := l.Poll()
	if !ok || e.Kind != ListActivated || e.Index != 5 {
		t.Fatalf("enter: %+v %v", e, ok)
	}
	if len(kinds) == 0 || kinds[0] != ListMoved {
		t.Fatalf("kinds %v", kinds)
	}
	if l.HandleKey("X", n) {
		t.Fatal("unknown key consumed")
	}
}

func TestPickerKeys(t *testing.T) {
	p := &Picker{Options: []PickerOption{{"a", "A"}, {"b", "B"}, {"c", "C"}}, Value: "b"}
	if p.HandleKey(key.NameEscape) {
		t.Fatal("escape must not be consumed when closed")
	}
	if !p.HandleKey(key.NameDownArrow) || !p.Open() || p.Highlight() != 1 {
		t.Fatalf("open: open=%v hi=%d", p.Open(), p.Highlight())
	}
	p.HandleKey(key.NameDownArrow)
	p.HandleKey(key.NameDownArrow) // clamps
	if p.Highlight() != 2 {
		t.Fatalf("hi %d", p.Highlight())
	}
	p.HandleKey(key.NameHome)
	if p.Highlight() != 0 {
		t.Fatalf("home %d", p.Highlight())
	}
	p.HandleKey(key.NameEscape)
	if p.Open() || p.Value != "b" {
		t.Fatalf("escape: open=%v value=%s", p.Open(), p.Value)
	}
	if _, ok := p.Changed(); ok {
		t.Fatal("escape must not change the value")
	}
	p.HandleKey(key.NameSpace) // open
	p.HandleKey(key.NameEnd)
	p.HandleKey(key.NameReturn)
	v, ok := p.Changed()
	if !ok || v != "c" || p.Open() {
		t.Fatalf("pick: %q %v open=%v", v, ok, p.Open())
	}
	if _, ok := p.Changed(); ok {
		t.Fatal("Changed must report once")
	}
}

func TestFitWidths(t *testing.T) {
	if got := FitWidths([]int{10, 20}, 100); !reflect.DeepEqual(got, []int{10, 20}) {
		t.Errorf("fits: %v", got)
	}
	got := FitWidths([]int{10, 100, 100}, 110)
	if !reflect.DeepEqual(got, []int{10, 50, 50}) {
		t.Errorf("water fill: %v", got)
	}
	sum := 0
	for _, w := range FitWidths([]int{40, 90, 70}, 120) {
		sum += w
	}
	if sum > 120 {
		t.Errorf("sum %d > 120", sum)
	}
}

func TestEllipsisFitsWidth(t *testing.T) {
	env := testEnv()
	gtx := testGtx(1000, 100)
	full := env.Measure(gtx, "a rather long subject line that will not fit", env.Th.FsSM, BodyWeight)
	gtx.Constraints.Max.X = full.X / 2
	d := env.Text(gtx, "a rather long subject line that will not fit", env.Th.FsSM, BodyWeight, env.Th.Text3)
	if d.Size.X > full.X/2 {
		t.Errorf("width %d exceeds %d", d.Size.X, full.X/2)
	}
	if d.Size.Y != full.Y {
		t.Errorf("ellipsized text wrapped: height %d vs %d", d.Size.Y, full.Y)
	}
}

// Every widget lays out inside its constraints without a GPU.
func TestLayoutSmoke(t *testing.T) {
	env := testEnv()
	gtx := testGtx(600, 400)
	var p Panel
	p.Label = "inbox — 3 · 1 new"
	d := p.Layout(gtx, env, func(gtx layout.Context) layout.Dimensions {
		return Row{From: "Ada Lovelace", Subject: "Notes", Date: "09:41", Unread: true, Swatch: true, Acct: 2}.Layout(gtx, env)
	})
	if d.Size.X != 600 || d.Size.Y <= 0 {
		t.Errorf("panel %v", d.Size)
	}
	if got := (Row{From: "a", Subject: "b", Date: "c"}).Layout(gtx, env).Size.X; got != 600 {
		t.Errorf("row width %d", got)
	}
	if h := (DateDivider{Text: "Yesterday"}).Layout(gtx, env).Size; h.X != 600 || h.Y <= 0 {
		t.Errorf("divider %v", h)
	}
	s := StatusLine{Mode: "NORMAL", Message: "ready", Right: []Segment{{Text: "x", Swatch: true}, {Text: "y"}}}
	if sz := s.Layout(gtx, env).Size; sz.X != 600 {
		t.Errorf("status %v", sz)
	}
	var in Input
	in.Placeholder = "p"
	if sz := in.Layout(gtx, env).Size; sz.X != 600 || sz.Y <= 0 {
		t.Errorf("input %v", sz)
	}
	pk := Picker{Options: []PickerOption{{"a", "A"}, {"b", "B"}}, Value: "a"}
	pk.SetOpen(true)
	pk.Layout(gtx, env)
	var b Button
	b.Label = "ok"
	b.Layout(gtx, env)
	Keycap{"k"}.Layout(gtx, env)
	KeyHint{Keys: []string{"j", "k"}, Desc: "move"}.Layout(gtx, env)
	SectionHead(gtx, env, "Accounts")
	Badge(gtx, env, "3")
	var l List
	l.Selectable = func(i int) bool { return i != 0 }
	l.Layout(gtx, env, 50, func(gtx layout.Context, st ItemState) layout.Dimensions {
		return Row{From: "x", Subject: "y", Date: "z", Cursor: st.Cursor}.Layout(gtx, env)
	})
	if l.Cursor != 1 {
		t.Errorf("initial cursor %d, want first selectable", l.Cursor)
	}
}
