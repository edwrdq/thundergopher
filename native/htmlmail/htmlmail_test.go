package htmlmail

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"flag"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/op"
	"gioui.org/text"

	"github.com/edwrdq/thundergopher/native/fonts"
	xdraw "golang.org/x/image/draw"
)

var update = flag.Bool("update", false, "rewrite testdata/*.want.txt")

const face = "DM Mono"

func shaper() *text.Shaper { return fonts.NewShaperNoSystem() }

func lay(t testing.TB, src string, w float32) *Doc {
	t.Helper()
	p, err := NewPage(src)
	if err != nil {
		t.Fatal(err)
	}
	d, err := p.Layout(shaper(), face, w)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// find returns the run that holds s.
func (d *Doc) find(t testing.TB, s string) run {
	t.Helper()
	for _, r := range d.runs {
		if strings.Contains(d.text[r.off:r.off+r.n], s) {
			return r
		}
	}
	t.Fatalf("no text %q in\n%s", s, d.dump())
	return run{}
}

// TestGolden compares the display list of testdata/*.html, which is sanitizer
// output, with *.want.txt. Look at the picture before updating:
// docs/html-view.md says how.
func TestGolden(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.html")
	if len(files) == 0 {
		t.Fatal("no testdata")
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		got := lay(t, string(src), 640).dump()
		want := strings.TrimSuffix(f, ".html") + ".want.txt"
		if *update {
			if err := os.WriteFile(want, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		w, _ := os.ReadFile(want)
		if got != string(w) {
			g, e := strings.Split(got, "\n"), strings.Split(string(w), "\n")
			for i := range g {
				if i >= len(e) || g[i] != e[i] {
					t.Errorf("%s line %d:\n got %s\nwant %s", f, i+1, g[i], strings.Join(e[min(i, len(e)-1):min(i+1, len(e))], ""))
					break
				}
			}
		}
	}
}

func TestBorderParts(t *testing.T) {
	red := color.NRGBA{R: 255, A: 255}
	for _, s := range []string{
		"border:2px solid red",
		"border-width:2px;border-style:solid;border-color:red",
		"border-color:red;border-style:solid;border-width:2px",
		"border-top:2px solid red;border-right-width:2px;border-right-style:solid;border-right-color:red;border-bottom:solid red 2px;border-left:red 2px solid",
	} {
		d := lay(t, `<div style="`+s+`">x</div>`, 300)
		if len(d.rects) != 1 || d.rects[0].ring != 2 || d.rects[0].c != red {
			t.Errorf("%s: %s", s, d.dump())
		}
	}
	// A width or colour alone draws nothing.
	for _, s := range []string{"border-width:2px", "border-color:red", "border:2px red", "border:none", "border:1px solid red;border-style:none"} {
		if d := lay(t, `<div style="`+s+`">x</div>`, 300); len(d.rects) != 0 {
			t.Errorf("%s: %s", s, d.dump())
		}
	}
}

// A button whose padding is made of borders: the text stands inside them.
func TestBorderButton(t *testing.T) {
	d := lay(t, `<a href="https://example.test/" style="display:inline-block;background-color:#2f7d4f;border-top:10px solid #2f7d4f;border-bottom:10px solid #2f7d4f;border-left:20px solid #2f7d4f;border-right:20px solid #2f7d4f">Go</a>`, 300)
	r := d.find(t, "Go")
	if r.x != pageGap+20 {
		t.Errorf("text at %v, want %v", r.x, pageGap+20)
	}
	if u := d.LinkAt(pageGap+2, pageGap+2); u != "https://example.test/" {
		t.Errorf("the border is not part of the link: %q", u)
	}
}

func TestRowspan(t *testing.T) {
	d := lay(t, `<table cellspacing="0" cellpadding="0"><tr><td rowspan="2" bgcolor="red" style="height:100px">a</td><td bgcolor="blue">b</td></tr><tr><td bgcolor="lime">c</td></tr></table>`, 300)
	var red, blue, lime rect
	for _, r := range d.rects {
		switch r.c {
		case color.NRGBA{R: 255, A: 255}:
			red = r
		case color.NRGBA{B: 255, A: 255}:
			blue = r
		case color.NRGBA{G: 255, A: 255}:
			lime = r
		}
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < .01 }
	if !near(red.h, 100) || !near(blue.h+lime.h, 100) || !near(blue.y+blue.h, lime.y) || !near(red.y, blue.y) {
		t.Errorf("rows do not add up:\n%s", d.dump())
	}
}

func TestImages(t *testing.T) {
	d := lay(t, `<img width="200" height="80" alt="A long description that does not fit into the small box it is given and so on and on and on"><p>after</p>`, 400)
	box := d.rects[0]
	if box.w != 200 || box.h != 80 {
		t.Errorf("placeholder is %vx%v", box.w, box.h)
	}
	for _, r := range d.runs {
		if s := d.text[r.off : r.off+r.n]; s != "after" && r.base > box.y+box.h {
			t.Errorf("%q runs out of the box", s)
		}
	}
	d.find(t, "A long")
	if d := lay(t, `<img alt="just text">`, 400); len(d.runs) != 1 {
		t.Errorf("no alternative text: %s", d.dump())
	}
	if d := lay(t, `a<img width="1" height="1" alt="pixel">b`, 400); len(d.rects) != 0 || strings.Contains(d.text, "pixel") {
		t.Errorf("a tracking pixel shows: %s", d.dump())
	}
}

func pic(w, h int) string {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestDataImages(t *testing.T) {
	p, err := NewPage(`<p>x</p><img src="` + pic(400, 200) + `" width="100"><img src="` + pic(9000, 2) + `" alt="too wide"><img src="data:image/png;base64,AAAA" alt="broken">`)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.images) != 3 || p.images[0].w != 400 || p.images[1].w != 0 || p.images[2].w != 0 {
		t.Fatalf("images: %+v", p.images)
	}
	if strings.Contains(p.src, "base64") {
		t.Error("the picture is parsed with the page")
	}
	d, err := p.Layout(shaper(), face, 600)
	if err != nil {
		t.Fatal(err)
	}
	d.find(t, "too wide")
	d.find(t, "broken")
	var r rect
	for _, r = range d.rects {
		if r.img == 1 {
			break
		}
	}
	if r.w != 100 || r.h != 50 {
		t.Errorf("shown at %vx%v, want 100x50", r.w, r.h)
	}

	woken := make(chan bool, 8)
	im := NewImages(p, func() { woken <- true })
	var ops op.Ops
	d.Paint(&ops, shaper(), im, image.Pt(600, 400), 0, 1)
	<-woken
	if got := im.Bytes(); got != 100*50*4 {
		t.Errorf("decoded %d bytes, want it at display size", got)
	}
	im.Close()
	if im.Bytes() != 0 {
		t.Error("pictures kept after Close")
	}
}

func TestImageBudget(t *testing.T) {
	var b strings.Builder
	for range 12 {
		b.WriteString(`<img src="` + pic(1200, 1200) + `" style="display:block">`)
	}
	p, err := NewPage(b.String())
	if err != nil {
		t.Fatal(err)
	}
	d, err := p.Layout(shaper(), face, 1300)
	if err != nil {
		t.Fatal(err)
	}
	im := NewImages(p, func() {})
	var ops op.Ops
	for top := 0; top < int(d.Height); top += 300 {
		ops.Reset()
		d.Paint(&ops, shaper(), im, image.Pt(1300, 900), top, 1)
		im.Wait()
		if n := im.Bytes(); n > imageBudget {
			t.Fatalf("%d bytes of pictures, over the budget", n)
		}
	}
}

// Nothing is lost however deep tables are nested, up to what the parser takes,
// and what it refuses is an error, not a crash.
func TestDeepNesting(t *testing.T) {
	for _, n := range []int{20, 100, 120} {
		// Four levels each: the parser takes 512.
		d := lay(t, strings.Repeat("<table><tr><td>", n)+"innermost"+strings.Repeat("</td></tr></table>", n), 640)
		d.find(t, "innermost")
	}
	d := lay(t, strings.Repeat("<div>", 500)+"innermost", 640)
	d.find(t, "innermost")
	p, err := NewPage(strings.Repeat("<table><tr><td>", 5000) + "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Layout(shaper(), face, 640); err != ErrNested {
		t.Errorf("5000 levels: %v, want ErrNested", err)
	}
}

// The work grows with the nesting depth, not with a power of it.
func TestNestingIsLinear(t *testing.T) {
	page := func(depth, copies int) *Page {
		one := strings.Repeat(`<table width="100%" align="center"><tr><td align="center" style="padding:1px;border:1px solid red" bgcolor="blue">`, depth) +
			"text" + strings.Repeat("</td></tr></table>", depth)
		p, err := NewPage(strings.Repeat(one, copies))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	sh := shaper()
	best := func(p *Page) time.Duration {
		b := time.Hour
		for range 5 {
			t0 := time.Now()
			if _, err := p.Layout(sh, face, 640); err != nil {
				t.Fatal(err)
			}
			b = min(b, time.Since(t0))
		}
		return b
	}
	// The same number of tables, flat and deep.
	flat, deep := best(page(6, 200)), best(page(120, 10))
	t.Logf("flat %v, deep %v", flat, deep)
	if deep > 6*flat+5*time.Millisecond {
		t.Errorf("deep nesting costs %v, the same tables side by side %v", deep, flat)
	}
}

func bigMail(n int) string {
	src, err := os.ReadFile("testdata/newsletter.html")
	if err != nil {
		panic(err)
	}
	var b strings.Builder
	for b.Len() < n {
		b.Write(src)
	}
	return b.String()
}

func TestBigMessage(t *testing.T) {
	t0 := time.Now()
	d := lay(t, bigMail(200<<10), 640)
	t.Logf("200 KB in %v: %d rects, %d runs, height %.0f", time.Since(t0), len(d.rects), len(d.runs), d.Height)
	if len(d.runs) < 1000 {
		t.Errorf("only %d runs", len(d.runs))
	}
	if _, err := NewPage(strings.Repeat("x", maxSource+1)); err != ErrTooBig {
		t.Errorf("over the limit: %v", err)
	}
}

// A page that is too wide is made smaller, down to a limit.
func TestZoom(t *testing.T) {
	if d := lay(t, `<table width="800"><tr><td>x</td></tr></table>`, 600); d.Zoom > .75 || d.Zoom < .7 {
		t.Errorf("zoom %v", d.Zoom)
	}
	if d := lay(t, `<table width="9000"><tr><td>x</td></tr></table>`, 600); d.Zoom != minZoom {
		t.Errorf("zoom %v", d.Zoom)
	}
	// A long address is broken instead.
	d := lay(t, `<p>https://example.test/`+strings.Repeat("abcdef0123", 60)+`</p>`, 600)
	if d.Zoom != 1 || len(d.runs) < 5 {
		t.Errorf("zoom %v, %d lines", d.Zoom, len(d.runs))
	}
	for _, r := range d.runs {
		if r.x+r.w > 600 {
			t.Errorf("a line ends at %v", r.x+r.w)
		}
	}
}

func liveHeap() int {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int(m.HeapAlloc)
}

// TestHeap bounds what an open page keeps, and what is left when it is closed.
func TestHeap(t *testing.T) {
	sh := shaper()
	var ops op.Ops
	warm := lay(t, "<p>Hello <b>bold</b></p>", 640)
	warm.Paint(&ops, sh, nil, image.Pt(640, 800), 0, 1)
	ops.Reset()
	for _, c := range []struct {
		kb, open, closed int // limits in KB
	}{{40, 1500, 1000}, {200, 2500, 1400}} {
		src := bigMail(c.kb << 10)
		before := liveHeap()
		p, err := NewPage(src)
		if err != nil {
			t.Fatal(err)
		}
		d, err := p.Layout(sh, face, 640)
		if err != nil {
			t.Fatal(err)
		}
		laid := liveHeap() - before
		d.Paint(&ops, sh, nil, image.Pt(640, 800), 0, 1)
		open := liveHeap() - before
		runtime.KeepAlive(d)
		runtime.KeepAlive(p)
		p, d = nil, nil
		ops = op.Ops{}
		closed := liveHeap() - before
		t.Logf("%d KB: laid out +%d KB, painted +%d KB, closed +%d KB (glyphs the shared shaper keeps)", c.kb, laid>>10, open>>10, closed>>10)
		if open>>10 > c.open || closed>>10 > c.closed {
			t.Errorf("%d KB: open %d KB (limit %d), closed %d KB (limit %d)", c.kb, open>>10, c.open, closed>>10, c.closed)
		}
		runtime.KeepAlive(sh)
		runtime.KeepAlive(src)
	}
}

func FuzzLayout(f *testing.F) {
	files, _ := filepath.Glob("testdata/*.html")
	for _, name := range files {
		b, _ := os.ReadFile(name)
		f.Add(string(b), 640)
	}
	f.Add(`<table><tr><td rowspan="99" colspan="99">a<td>b<tr><td>`, 1)
	f.Add(`<ul><li><table style="display:inline"><td style="display:block">x</ul>`, 300)
	f.Add(`<span style="padding:9px"><div style="display:table-cell">`+pic(3, 3), 300)
	sh := shaper()
	var ops op.Ops
	f.Fuzz(func(t *testing.T, src string, width int) {
		// A page that takes too long is a failure: the fuzzer only waits.
		slow := time.AfterFunc(5*time.Second, func() { panic("layout does not end") })
		defer slow.Stop()
		p, err := NewPage(src)
		if err != nil {
			return
		}
		w := float32(width%4000) + .5
		d, err := p.Layout(sh, face, w)
		if err != nil {
			return
		}
		bad := func(v float32) bool { return v != v || v > 1e12 || v < -1e12 }
		for _, r := range d.rects {
			if bad(r.x) || bad(r.y) || bad(r.w) || bad(r.h) {
				t.Fatalf("rect %+v", r)
			}
		}
		for _, r := range d.runs {
			if bad(r.x) || bad(r.base) || int(r.off+r.n) > len(d.text) {
				t.Fatalf("run %+v", r)
			}
		}
		if bad(d.Height) || d.Height < 0 {
			t.Fatalf("height %v", d.Height)
		}
		ops.Reset()
		d.Paint(&ops, sh, nil, image.Pt(300, 300), 0, 1)
		d.LinkAt(10, 10)
	})
}

func benchLayout(b *testing.B, kb int) {
	p, err := NewPage(bigMail(kb << 10))
	if err != nil {
		b.Fatal(err)
	}
	sh := shaper()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := p.Layout(sh, face, 640); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLayout(b *testing.B)      { benchLayout(b, 1) }
func BenchmarkLayout200KB(b *testing.B) { benchLayout(b, 200) }

func BenchmarkPaint(b *testing.B) {
	sh := shaper()
	d := lay(b, bigMail(200<<10), 640)
	var ops op.Ops
	b.ReportAllocs()
	for b.Loop() {
		ops.Reset()
		d.Paint(&ops, sh, nil, image.Pt(640, 800), 400, 1)
	}
}

// Pictures that are elsewhere: only what the page shows is listed, and a
// picture that came is shown.
func TestRemotePictures(t *testing.T) {
	remote := map[string]string{}
	img := func(name, attrs string) string {
		uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(name))
		remote[uri] = "https://a.example/" + name
		return `<img src="` + uri + `" ` + attrs + `>`
	}
	page, err := NewPageRemote(`<p>text</p>`+
		img("plain", ``)+
		img("sized", `width="200" height="100" alt="sized"`)+
		img("again", `width="40" height="40"`)+img("again", `width="50" height="50"`)+
		img("tracker", `width="1" height="1"`)+
		img("flat", `width="600" height="1"`)+
		img("css", `style="width:1px;height:1px"`)+
		img("none", `style="display:none"`)+
		`<div style="display:none">`+img("hidden", `width="90" height="90"`)+`</div>`, remote)
	if err != nil {
		t.Fatal(err)
	}
	sh := shaper()
	lay := func() *Doc {
		d, err := page.Layout(sh, face, 600)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := "https://a.example/"
	d := lay()
	if got, want := d.Remote(), []string{a + "plain", a + "sized", a + "again"}; !slices.Equal(got, want) {
		t.Fatalf("asks for %q, want %q", got, want)
	}
	pictures := func(d *Doc) (n int) {
		for _, r := range d.rects {
			if r.img != 0 {
				n++
			}
		}
		return n
	}
	if n := pictures(d); n != 0 {
		t.Fatalf("%d pictures before any came", n)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 80, 60))); err != nil {
		t.Fatal(err)
	}
	pic, ok := NewPicture(b.Bytes())
	if !ok {
		t.Fatal("picture refused")
	}
	page.SetPicture(a+"again", pic)
	page.SetPicture(a+"unknown", pic)
	d = lay()
	if got, want := d.Remote(), []string{a + "plain", a + "sized"}; !slices.Equal(got, want) {
		t.Errorf("then asks for %q, want %q", got, want)
	}
	if n := pictures(d); n != 2 {
		t.Errorf("%d pictures, want both uses of one", n)
	}
	for _, bad := range [][]byte{nil, {}, []byte("<svg/>"), b.Bytes()[:20]} {
		if _, ok := NewPicture(bad); ok {
			t.Errorf("%q is accepted", bad)
		}
	}
}

// pngOf encodes m; interlaced only claims to be, which a decoder believes until
// the data does not fit.
func pngOf(m image.Image, interlaced bool) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	p := b.Bytes()
	if interlaced {
		p[28] = 1
		binary.BigEndian.PutUint32(p[29:], crc32.ChecksumIEEE(p[12:29]))
	}
	return p
}

func jpegOf(w, h int, progressive bool) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420), nil)
	p := b.Bytes()
	if progressive {
		p[bytes.Index(p, []byte{0xff, 0xc0})+1] = 0xc2
		// The first scan of a progressive one: the DC coefficients.
		p[bytes.Index(p, []byte{0xff, 0xda})+12] = 0
	}
	return p
}

// A few bytes can claim to be a picture that takes hundreds of megabytes to
// decode. That is found out before it is decoded, for pictures in the message
// and for those that were fetched.
func TestDecodeMemory(t *testing.T) {
	const big = 40 << 20 // the limit, and the picture as it is shown
	side := image.Rect(0, 0, 3800, 2200)
	deep := pngOf(image.NewNRGBA64(side), false)
	for _, c := range []struct {
		name string
		raw  []byte
		most uint64
	}{
		{"deep", deep, 1 << 20},
		{"deep interlaced", pngOf(image.NewNRGBA64(side), true), 1 << 20},
		{"interlaced", pngOf(image.NewNRGBA(side), true), 1 << 20},
		{"broken deep", deep[:200], 1 << 20},
		{"broken", pngOf(image.NewNRGBA(side), false)[:200], 1 << 20},
		{"broken small", pngOf(image.NewNRGBA(image.Rect(0, 0, 1900, 1900)), false)[:200], 1 << 20},
		{"8 bit", pngOf(image.NewNRGBA(side), false), big},
		{"progressive jpeg", jpegOf(3800, 2200, true), 1 << 20},
		{"broken jpeg", jpegOf(3800, 2200, false)[:700], 1 << 20},
		{"jpeg", jpegOf(3800, 2200, false), big},
	} {
		for _, embedded := range []bool{true, false} {
			d := imageData{raw: c.raw}
			if embedded {
				d = imageData{b64: base64.StdEncoding.EncodeToString(c.raw)}
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			// Decoding a large one is slow under -race: once is enough.
			if d = d.checked(); d.w > 0 && (embedded || c.most != big) {
				d.decode(d.bounded(image.Pt(600, 400)))
			}
			runtime.ReadMemStats(&after)
			if n := after.TotalAlloc - before.TotalAlloc; n > c.most {
				t.Errorf("%s, embedded %v: %d bytes took %d KB, want at most %d", c.name, embedded, len(c.raw), n>>10, c.most>>10)
			}
		}
	}
}

// Pictures as they come in mail are still shown.
func TestDecodeUsual(t *testing.T) {
	r := func(w, h int) image.Rectangle { return image.Rect(0, 0, w, h) }
	webp := func(s string) []byte { b, _ := base64.StdEncoding.DecodeString(s); return b }
	var g bytes.Buffer
	_ = gif.Encode(&g, image.NewGray(r(1200, 800)), nil)
	for name, raw := range map[string][]byte{
		"png":        pngOf(image.NewNRGBA(r(2048, 2048)), false),
		"opaque png": pngOf(image.NewRGBA(r(3600, 2300)), false),
		"deep png":   pngOf(image.NewNRGBA64(r(2000, 2000)), false),
		"palette":    pngOf(image.NewPaletted(r(3000, 2000), color.Palette{color.Black, color.White}), false),
		"tiny":       pngOf(image.NewGray(r(1, 1)), false),
		"jpeg":       jpegOf(3600, 2300, false),
		"small jpeg": jpegOf(16, 16, false),
		"gif":        g.Bytes(),
		"webp":       webp("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA"),
		"webp exact": webp("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="),
	} {
		d := imageData{raw: raw}.checked()
		if d.w == 0 || d.w*d.h < 1<<20 && d.decode(image.Pt(1, 1)) == nil {
			t.Errorf("%s: %d bytes, refused %v", name, len(raw), d.w == 0)
		}
	}
	if d := (imageData{raw: jpegOf(1920, 1080, true)}).checked(); d.w == 0 {
		t.Error("a progressive jpeg of usual size is refused")
	}
}

// Taking less memory must not change how a picture looks.
func TestScaledLikeBiLinear(t *testing.T) {
	src := image.NewNRGBA(image.Rect(3, 5, 260, 190))
	for i := range src.Pix {
		src.Pix[i] = uint8(i*i*7 + i>>3)
	}
	ycc := image.NewYCbCr(image.Rect(0, 0, 300, 201), image.YCbCrSubsampleRatio420)
	for i := range ycc.Y {
		ycc.Y[i] = uint8(i * 13 >> 2)
	}
	for i := range ycc.Cb {
		ycc.Cb[i], ycc.Cr[i] = uint8(i*5), uint8(i*3)
	}
	for _, m := range []image.Image{src, ycc} {
		b := m.Bounds()
		for _, size := range []image.Point{b.Size(), {100, 60}, {b.Dx(), 40}, {31, b.Dy()}, {1, 1}, {b.Dx() - 1, b.Dy() - 1}, {400, 300}} {
			want := image.NewRGBA(image.Rectangle{Max: size})
			xdraw.BiLinear.Scale(want, want.Rect, m, b, xdraw.Src, nil)
			got := scaled(m, size)
			for i := range want.Pix {
				if d := int(want.Pix[i]) - int(got.Pix[i]); d < -1 || d > 1 {
					t.Fatalf("%T to %v: byte %d is %d, want %d", m, size, i, got.Pix[i], want.Pix[i])
				}
			}
		}
	}
}

func BenchmarkScaled(b *testing.B) {
	m := image.NewYCbCr(image.Rect(0, 0, 2000, 1500), image.YCbCrSubsampleRatio420)
	b.Run("here", func(b *testing.B) {
		for b.Loop() {
			scaled(m, image.Pt(600, 450))
		}
	})
	b.Run("library", func(b *testing.B) {
		for b.Loop() {
			dst := image.NewRGBA(image.Rect(0, 0, 600, 450))
			xdraw.BiLinear.Scale(dst, dst.Rect, m, m.Rect, xdraw.Src, nil)
		}
	})
}

// Whatever a picture says of itself, taking it in and decoding it stays within
// the limit and does not end the program.
func FuzzPicture(f *testing.F) {
	f.Add(pngOf(image.NewNRGBA(image.Rect(0, 0, 40, 30)), false))
	f.Add(pngOf(image.NewNRGBA64(image.Rect(0, 0, 40, 30)), true))
	f.Add(jpegOf(40, 30, false))
	f.Add(jpegOf(40, 30, true))
	f.Add([]byte("GIF89a\x10\x00\x10\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x10\x00\x10\x00\x00\x02\x02\x04\x01\x00;"))
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	f.Add(webp)
	f.Fuzz(func(t *testing.T, raw []byte) {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if d := (imageData{raw: raw}).checked(); d.w > 0 {
			d.decode(d.bounded(image.Pt(100, 100)))
		}
		runtime.ReadMemStats(&after)
		if n := after.TotalAlloc - before.TotalAlloc; n > maxDecode+(4<<20) {
			t.Errorf("%d bytes took %d MB", len(raw), n>>20)
		}
	})
}
