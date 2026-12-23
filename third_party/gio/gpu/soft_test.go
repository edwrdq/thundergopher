// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"math/rand"
	"testing"

	"gioui.org/f32"
	"gioui.org/internal/ops"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

var white = color.NRGBA{R: 255, G: 255, B: 255, A: 255}

func full(t testing.TB, o *op.Ops, size image.Point) *image.RGBA {
	t.Helper()
	img := image.NewRGBA(image.Rectangle{Max: size})
	if err := new(Soft).Render(o, img, white); err != nil {
		t.Fatal(err)
	}
	return img
}

// randomScene draws a mix of everything the renderer supports.
func randomScene(o *op.Ops, r *rand.Rand, imgs []paint.ImageOp) {
	col := func() color.NRGBA {
		a := uint8(255)
		if r.Intn(3) == 0 {
			a = uint8(r.Intn(256))
		}
		return color.NRGBA{R: uint8(r.Intn(256)), G: uint8(r.Intn(256)), B: uint8(r.Intn(256)), A: a}
	}
	rect := func() image.Rectangle {
		p := image.Pt(r.Intn(400)-50, r.Intn(300)-50)
		return image.Rectangle{Min: p, Max: p.Add(image.Pt(1+r.Intn(300), 1+r.Intn(200)))}
	}
	var item func(depth int)
	item = func(depth int) {
		switch r.Intn(4) {
		case 0:
			defer op.Offset(image.Pt(r.Intn(40)-20, r.Intn(40)-20)).Push(o).Pop()
		case 1:
			a := f32.AffineId().Rotate(f32.Pt(100, 100), r.Float32()).Offset(f32.Pt(r.Float32()*9, r.Float32()*9))
			defer op.Affine(a).Push(o).Pop()
		}
		if r.Intn(5) == 0 {
			defer paint.PushOpacity(o, r.Float32()).Pop()
		}
		switch r.Intn(4) {
		case 0:
			defer clip.Rect(rect()).Push(o).Pop()
		case 1:
			defer clip.UniformRRect(rect(), r.Intn(30)).Push(o).Pop()
		case 2:
			defer clip.Ellipse(rect()).Push(o).Pop()
		case 3:
			defer clip.Stroke{Path: clip.UniformRRect(rect(), r.Intn(30)).Path(o), Width: r.Float32() * 8}.Op().Push(o).Pop()
		}
		switch r.Intn(6) {
		case 0:
			paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: col(), Stop2: f32.Pt(200*r.Float32(), 200), Color2: col()}.Add(o)
			paint.PaintOp{}.Add(o)
		case 1:
			defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(r.Float32()*3, r.Float32()*3))).Push(o).Pop()
			imgs[r.Intn(len(imgs))].Add(o)
			paint.PaintOp{}.Add(o)
		default:
			paint.Fill(o, col())
		}
		for range r.Intn(3) {
			if depth < 3 {
				item(depth + 1)
			}
		}
	}
	paint.Fill(o, color.NRGBA{R: 40, G: 44, B: 52, A: 255})
	for range 12 {
		item(0)
	}
}

func testImages() []paint.ImageOp {
	var l []paint.ImageOp
	for _, n := range []int{1, 7, 64, 300} {
		m := image.NewRGBA(image.Rect(0, 0, n, n/2+1))
		for i := range m.Pix {
			m.Pix[i] = uint8(i * 37)
		}
		for i := 3; i < len(m.Pix); i += 4 {
			m.Pix[i] = 255
		}
		l = append(l, paint.NewImageOp(m))
	}
	return l
}

// A partial redraw into buffers of any age must give the pixels of a full one.
func TestSoftPartialEqualsFull(t *testing.T) {
	imgs := testImages()
	r := rand.New(rand.NewSource(1))
	s := new(Soft)
	var bufs [2]*image.RGBA
	var held [2]SoftTarget
	size := image.Pt(300, 200)
	seed := int64(0)
	o := new(op.Ops)
	for frame := range 100 {
		if r.Intn(20) == 0 {
			size = image.Pt(1+r.Intn(700), 1+r.Intn(300)) // resize
		}
		if r.Intn(3) == 0 {
			seed = int64(r.Intn(1000))
		}
		o.Reset()
		randomScene(o, rand.New(rand.NewSource(seed)), imgs)
		// Something small that always moves.
		paint.FillShape(o, color.NRGBA{R: 255, A: 255}, clip.Ellipse(image.Rect(frame%97, 20, frame%97+20, 45)).Op(o))
		if err := s.Load(o, size, white); err != nil {
			t.Fatal(err)
		}
		i := r.Intn(2)
		if bufs[i] == nil || bufs[i].Rect.Max != size {
			bufs[i] = image.NewRGBA(image.Rectangle{Max: size})
		}
		s.Draw(bufs[i], s.Damage(&held[i]))
		if want := full(t, o, size); !bytes.Equal(bufs[i].Pix, want.Pix) {
			t.Fatalf("frame %d of %v differs from a full redraw", frame, size)
		}
	}
	if s.maskBytes > softMaskBudget {
		t.Errorf("%d bytes of masks kept", s.maskBytes)
	}
}

func TestSoftDamage(t *testing.T) {
	s := new(Soft)
	size := image.Pt(640, 480)
	buf := image.NewRGBA(image.Rectangle{Max: size})
	var held SoftTarget
	draw := func(x int) []image.Rectangle {
		o := new(op.Ops)
		paint.Fill(o, color.NRGBA{G: 9, A: 255})
		paint.FillShape(o, color.NRGBA{R: 255, A: 255}, clip.Rect(image.Rect(x, 100, x+10, 110)).Op())
		if err := s.Load(o, size, white); err != nil {
			t.Fatal(err)
		}
		d := s.Damage(&held)
		s.Draw(buf, d)
		return d
	}
	if d := draw(10); len(d) != 1 || d[0] != buf.Rect {
		t.Errorf("first frame: damage %v", d)
	}
	if d := draw(10); len(d) != 0 {
		t.Errorf("same frame: damage %v", d)
	}
	d := draw(300)
	area := 0
	for _, r := range d {
		area += r.Dx() * r.Dy()
	}
	if len(d) != 2 || area > 4*softTileW*softTileH {
		t.Errorf("moved square: damage %v", d)
	}
}

// The mask cache must not grow with what was shown before.
func TestSoftCacheBounded(t *testing.T) {
	s := new(Soft)
	size := image.Pt(1000, 1000)
	img := image.NewRGBA(image.Rectangle{Max: size})
	var held SoftTarget
	for i := range 20 {
		o := new(op.Ops)
		for j := range 100 {
			st := clip.Ellipse(image.Rect(0, 0, 200, 200+i*100+j)).Push(o)
			paint.Fill(o, color.NRGBA{A: uint8(j + 1)})
			st.Pop()
		}
		if err := s.Load(o, size, white); err != nil {
			t.Fatal(err)
		}
		s.Draw(img, s.Damage(&held))
		if s.maskBytes > softMaskBudget || len(s.paths) > 101 {
			t.Fatalf("frame %d: %d bytes of masks, %d paths", i, s.maskBytes, len(s.paths))
		}
	}
	if err := s.Load(new(op.Ops), size, white); err != nil || s.maskBytes != 0 || len(s.paths) != 0 {
		t.Errorf("after an empty frame: %d bytes, %d paths, %v", s.maskBytes, len(s.paths), err)
	}
}

// Overlapping items in a group must not show through each other.
func TestSoftOpacityGroup(t *testing.T) {
	o := new(op.Ops)
	g := paint.PushOpacity(o, .5)
	paint.FillShape(o, color.NRGBA{R: 255, A: 255}, clip.Rect(image.Rect(0, 0, 20, 20)).Op())
	paint.FillShape(o, color.NRGBA{B: 255, A: 255}, clip.Rect(image.Rect(10, 0, 30, 20)).Op())
	g.Pop()
	img := full(t, o, image.Pt(40, 20))
	both, blue := img.RGBAAt(15, 10), img.RGBAAt(25, 10)
	if both != blue {
		t.Errorf("overlap is %v, expected %v", both, blue)
	}
	// Half of white and blue, in linear light.
	if want := (color.RGBA{188, 188, 255, 255}); blue != want {
		t.Errorf("got %v, expected %v", blue, want)
	}
}

func TestSoftGradient(t *testing.T) {
	o := new(op.Ops)
	paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: color.NRGBA{A: 255}, Stop2: f32.Pt(100, 0), Color2: white}.Add(o)
	paint.PaintOp{}.Add(o)
	img := full(t, o, image.Pt(100, 4))
	for _, x := range []int{0, 25, 50, 99} {
		c := (float64(x) + .5) / 100
		want := 1.055*math.Pow(c, 1/2.4) - .055
		if got := img.RGBAAt(x, 2); math.Abs(float64(got.R)-want*255) > 1.5 || got.R != got.B || got.A != 255 {
			t.Errorf("x=%d: got %v, expected %.1f", x, got, want*255)
		}
	}
}

// Scaling down must average, not pick single pixels.
func TestSoftImageScaleDown(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := range 256 {
		for x := range 256 {
			if (x+y)%2 == 0 {
				m.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			} else {
				m.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			}
		}
	}
	o := new(op.Ops)
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(.1, .1))).Push(o).Pop()
	paint.NewImageOp(m).Add(o)
	paint.PaintOp{}.Add(o)
	img := full(t, o, image.Pt(25, 25))
	for y := 1; y < 24; y++ {
		for x := 1; x < 24; x++ {
			if c := img.RGBAAt(x, y); c.R < 186 || c.R > 190 {
				t.Fatalf("%d,%d is %v, expected the linear average 188", x, y, c)
			}
		}
	}
}

func TestSoftTables(t *testing.T) {
	for i := range 256 {
		if got := softSRGB[softLin[i]>>2]; int(got) != i {
			t.Errorf("%d converts to %d and back", i, got)
		}
	}
}

func TestSoftEmpty(t *testing.T) {
	s := new(Soft)
	for _, size := range []image.Point{{}, {1, 0}, {0, 5}, {1, 1}, {65, 33}} {
		img := image.NewRGBA(image.Rectangle{Max: size})
		for _, o := range []*op.Ops{nil, new(op.Ops)} {
			if err := s.Render(o, img, white); err != nil {
				t.Error(err)
			}
			for i, v := range img.Pix {
				if v != 255 {
					t.Fatalf("%v: byte %d is %d", size, i, v)
				}
			}
		}
	}
}

// Ops that no client can make through the public API.
func TestSoftMalformed(t *testing.T) {
	raw := func(l ...[]byte) *op.Ops {
		o := new(op.Ops)
		for _, b := range l {
			copy(ops.Write(&o.Internal, len(b)), b)
		}
		return o
	}
	b := func(t ops.OpType, args ...byte) []byte {
		d := make([]byte, max(t.Size(), 1))
		d[0] = byte(t)
		copy(d[1:], args)
		return d
	}
	ff := bytes.Repeat([]byte{0xff}, 40)
	color := b(ops.TypeColor, 1, 2, 3, 255)
	for name, o := range map[string]*op.Ops{
		"unknown":       raw(color, []byte{3}),
		"zeros":         raw(color, make([]byte, 50)),
		"truncated":     raw(color, []byte{byte(ops.TypeTransform), 1}),
		"pop transform": raw(color, b(ops.TypePopTransform)),
		"pop clip":      raw(color, b(ops.TypePopClip)),
		"pop opacity":   raw(color, b(ops.TypePopOpacity)),
		"load":          raw(color, b(ops.TypeLoad, 9)),
		"save":          raw(color, b(ops.TypeSave, ff[:4]...)),
		"path only":     raw(color, b(ops.TypePath)),
		"path no aux":   raw(color, b(ops.TypePath), color),
		"aux":           raw(color, b(ops.TypeAux)),
		"image":         raw(color, b(ops.TypeImage)),
		"call":          raw(color, b(ops.TypeCall)),
		"macro":         raw(color, b(ops.TypeMacro, ff[:8]...)),
	} {
		img := image.NewRGBA(image.Rect(0, 0, 70, 40))
		if err := new(Soft).Render(o, img, white); err == nil {
			t.Errorf("%s: no error", name)
		}
		if img.RGBAAt(5, 5).A != 255 {
			t.Errorf("%s: nothing drawn", name)
		}
	}
	// No error, but numbers that mean nothing.
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, v := range []float32{nan, inf, -inf, 1e30, -1e30, 1e-30} {
		o := new(op.Ops)
		for i := range 6 {
			e := [6]float32{1, 0, 0, 0, 1, 0}
			e[i] = v
			tr := op.Affine(f32.NewAffine2D(e[0], e[1], e[2], e[3], e[4], e[5])).Push(o)
			cl := clip.UniformRRect(image.Rect(0, 0, 50, 30), 8).Push(o)
			paint.LinearGradientOp{Stop1: f32.Pt(v, 0), Stop2: f32.Pt(1, v)}.Add(o)
			paint.PaintOp{}.Add(o)
			testImages()[1].Add(o)
			paint.PaintOp{}.Add(o)
			cl.Pop()
			tr.Pop()
		}
		var p clip.Path
		p.Begin(o)
		p.MoveTo(f32.Pt(v, 1))
		p.LineTo(f32.Pt(9, v))
		p.QuadTo(f32.Pt(v, v), f32.Pt(30, 30))
		p.CubeTo(f32.Pt(1, 1), f32.Pt(v, 2), f32.Pt(3, v))
		p.Close()
		spec := p.End()
		paint.FillShape(o, white, clip.Outline{Path: spec}.Op())
		if !math.IsNaN(float64(v)) && v < 1e29 && v > -1e29 {
			paint.FillShape(o, white, clip.Stroke{Path: spec, Width: 2}.Op())
		}
		defer paint.PushOpacity(o, v).Pop()
		paint.Fill(o, white)
		img := image.NewRGBA(image.Rect(0, 0, 70, 40))
		if err := new(Soft).Render(o, img, white); err != nil {
			t.Errorf("%v: %v", v, err)
		}
	}
	// An open group is closed at the end of the frame.
	o := new(op.Ops)
	paint.PushOpacity(o, .5)
	paint.Fill(o, white)
	full(t, o, image.Pt(9, 9))
}

func FuzzSoft(f *testing.F) {
	f.Add([]byte{byte(ops.TypeColor), 1, 2, 3, 4, byte(ops.TypePaint)})
	f.Fuzz(func(t *testing.T, data []byte) {
		o := new(op.Ops)
		copy(ops.Write(&o.Internal, len(data)), data)
		new(Soft).Render(o, image.NewRGBA(image.Rect(0, 0, 80, 40)), white)
	})
}

// Remembered results must be the ones that would be computed.
func TestSoftBlend(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var kept softBlend
	for range 3000 {
		c := softColor{c: [3]uint32{uint32(r.Intn(65536)), uint32(r.Intn(65536)), uint32(r.Intn(65536))}, a: uint32(1 + r.Intn(255))}
		if r.Intn(2) == 0 {
			c.a = 255
		}
		row, m := make([]byte, 4*50), make([]byte, 50)
		a, b := r.Uint32(), r.Uint32()
		for i := range m {
			m[i] = uint8(r.Intn(4) * 85)
			if r.Intn(2) == 0 {
				m[i] = uint8(r.Intn(256))
			}
			bg := a
			if r.Intn(8) == 0 {
				bg = b
			}
			binary.LittleEndian.PutUint32(row[i*4:], bg|0xff000000)
		}
		want := bytes.Clone(row)
		for i := range m { // one pixel at a time, with nothing to remember
			new(softBlend).color(want[i*4:i*4+4], m[i:i+1], &c, c.srgb())
		}
		for range 2 {
			got := bytes.Clone(row)
			kept.color(got, m, &c, c.srgb())
			if !bytes.Equal(got, want) {
				t.Fatalf("color %v differs", c)
			}
		}
	}
}

// An image at its own size is copied. The pixels must be those of the general
// code, which the filter for nearest pixels still takes.
func TestSoftImageUnscaled(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, translucent := range []bool{false, true} {
		m := image.NewRGBA(image.Rect(0, 0, 200, 130))
		for i := 0; i < len(m.Pix); i += 4 {
			a := 255
			if translucent {
				a = r.Intn(4) * 85
			}
			for c := range 3 {
				m.Pix[i+c] = uint8(r.Intn(a + 1))
			}
			m.Pix[i+3] = uint8(a)
		}
		linear, nearest := paint.NewImageOp(m), paint.NewImageOp(m)
		nearest.Filter = paint.FilterNearest
		for _, bgr := range []bool{false, true} {
			for _, at := range []image.Point{{}, {X: 31, Y: 17}, {X: -40, Y: -25}, {X: 150, Y: 90}} {
				draw := func(img paint.ImageOp, how string) *image.RGBA {
					o := new(op.Ops)
					defer op.Offset(at).Push(o).Pop()
					switch how {
					case "rounded":
						defer clip.UniformRRect(image.Rect(0, 0, 200, 130), 20).Push(o).Pop()
					case "part":
						defer clip.Rect(image.Rect(13, 9, 111, 77)).Push(o).Pop()
					case "opacity":
						defer paint.PushOpacity(o, .5).Pop()
					}
					img.Add(o)
					paint.PaintOp{}.Add(o)
					dst := image.NewRGBA(image.Rect(0, 0, 256, 160))
					s := &Soft{BGR: bgr}
					if err := s.Render(o, dst, white); err != nil {
						t.Fatal(err)
					}
					it := &s.items[len(s.items)/2]
					if _, ok := unscaled(it, uvOf(it), uvX(it), uvY(it)); !ok {
						t.Fatal("not seen as unscaled")
					}
					return dst
				}
				for _, how := range []string{"plain", "rounded", "part", "opacity"} {
					if !bytes.Equal(draw(linear, how).Pix, draw(nearest, how).Pix) {
						t.Errorf("translucent %v, bgr %v, at %v, %s: differs from the general code", translucent, bgr, at, how)
					}
				}
			}
		}
	}
	// Half a pixel off or a little larger needs filtering.
	for _, a := range []f32.Affine2D{
		f32.AffineId().Offset(f32.Pt(.5, 0)),
		f32.AffineId().Scale(f32.Point{}, f32.Pt(1.01, 1)),
		f32.AffineId().Rotate(f32.Point{}, .01),
	} {
		o := new(op.Ops)
		st := op.Affine(a).Push(o)
		testImages()[3].Add(o)
		paint.PaintOp{}.Add(o)
		st.Pop()
		s := new(Soft)
		if err := s.Render(o, image.NewRGBA(image.Rect(0, 0, 80, 80)), white); err != nil {
			t.Fatal(err)
		}
		it := &s.items[0]
		if _, ok := unscaled(it, uvOf(it), uvX(it), uvY(it)); ok {
			t.Errorf("%v is seen as unscaled", a)
		}
	}
}

func uvOf(it *softItem) f32.Point { org, _, _ := uvStep(it); return org }
func uvX(it *softItem) f32.Point  { _, dx, _ := uvStep(it); return dx }
func uvY(it *softItem) f32.Point  { _, _, dy := uvStep(it); return dy }

// Enlarging must give what the general code gives.
func TestSoftImageEnlarged(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var kept Soft
	for n := range 300 {
		m := image.NewRGBA(image.Rect(0, 0, 1+r.Intn(40), 1+r.Intn(40)))
		for i := 0; i < len(m.Pix); i += 4 {
			a := 255
			if n%2 == 0 {
				a = r.Intn(256)
			}
			for c := range 3 {
				m.Pix[i+c] = uint8(r.Intn(a + 1))
			}
			m.Pix[i+3] = uint8(a)
		}
		o := new(op.Ops)
		st := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(1+3*r.Float32(), 1+3*r.Float32())).
			Offset(f32.Pt(r.Float32()*30-9, r.Float32()*30-9))).Push(o)
		paint.NewImageOp(m).Add(o)
		paint.PaintOp{}.Add(o)
		st.Pop()
		if err := kept.Load(o, image.Pt(130, 130), white); err != nil {
			t.Fatal(err)
		}
		if len(kept.items) == 0 {
			continue
		}
		it := &kept.items[0]
		org, dx, dy := uvStep(it)
		w := it.box.Dx()
		row := make([]byte, 4*w)
		span := kept.enlargeSpan(it, it.box, org, dx, dy)
		for y := it.box.Min.Y; y < it.box.Max.Y; y++ {
			clear(row)
			span(row, nil, y)
			for x := range w {
				c := bilinear(m, org.Add(dy.Mul(float32(y-it.box.Min.Y))).Add(dx.Mul(float32(x))))
				var want [4]byte
				if c[3] != 0 {
					over(want[:], uint32(c[0]+.5), uint32(c[1]+.5), uint32(c[2]+.5), uint32(c[3]+.5), 65025)
				}
				for i, v := range want {
					if d := int(v) - int(row[x*4+i]); d < -1 || d > 1 {
						t.Fatalf("image %d, pixel %d,%d: %v, want %v", n, x, y, row[x*4:x*4+4], want)
					}
				}
			}
		}
	}
}

// The hash of a path comes from the operations. When it is wrong the drawing is
// too, but nothing else.
func TestSoftWrongPathHash(t *testing.T) {
	path := func(r image.Rectangle) *op.Ops {
		o := new(op.Ops)
		paint.FillShape(o, color.NRGBA{A: 255}, clip.Ellipse(r).Op(o))
		return o
	}
	s := new(Soft)
	img := image.NewRGBA(image.Rect(0, 0, 900, 900))
	for _, r := range []image.Rectangle{image.Rect(0, 0, 20, 20), image.Rect(-4000, -4000, 90000, 90000)} {
		if err := s.Load(path(r), img.Rect.Size(), white); err != nil {
			t.Fatal(err)
		}
		c := s.clips[len(s.clips)-1]
		c.path = &softPath{rect: image.Rect(3, 3, 9, 9), small: true}
		s.masks = s.masks[:0]
		s.maskFor(&c, image.Rect(3, 3, 9, 9), false)
	}
}
