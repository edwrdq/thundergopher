package fonts

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/font"
	"gioui.org/op/clip"
	"gioui.org/text"
	tfont "github.com/go-text/typesetting/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/math/fixed"

	"gioui.org/font/opentype"
)

// goMono is a font with Cyrillic and Greek, which DM Mono lacks.
func goMono(t testing.TB) *tfont.Font {
	t.Helper()
	faces, err := opentype.ParseCollection(gomono.TTF)
	if err != nil {
		t.Fatal(err)
	}
	return faces[0].Face.Face().Font
}

type recorder struct {
	mu    sync.Mutex
	calls []request
	font  *tfont.Font
}

func (r *recorder) resolve(c rune, emoji bool) (*tfont.Font, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, request{c, emoji})
	if _, ok := r.font.NominalGlyph(c); !ok {
		return nil, "", false
	}
	return r.font, "Go Mono", true
}

func (r *recorder) asked() []request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]request(nil), r.calls...)
}

// glyphs shapes s and returns the number of glyphs and how many are .notdef.
func glyphs(sh *text.Shaper, s string, w font.Weight) (n, missing int) {
	sh.LayoutString(text.Parameters{
		Font:     font.Font{Typeface: Family, Weight: w},
		PxPerEm:  fixed.I(14),
		MaxWidth: 10000,
	}, s)
	for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
		n++
		if g.ID&0xffffffff == 0 { // low bits are the glyph id
			missing++
		}
	}
	return n, missing
}

func TestCoveredAndInvisibleRunesAskForNothing(t *testing.T) {
	rec := &recorder{font: goMono(t)}
	f := NewFallbackWith(rec.resolve)
	first := f.ShaperFor("plain ASCII\r\n\t")
	for _, s := range []string{
		"caf\u00e9 \u20ac5 \u2039\u203a \u00b7 \u2014 \u2026 \u2022 \u00d7",
		"a\u200db\ufe0fc\u034f\u200c\u200b\u2060\ufeff\u00a0\u3000\U000e0067",
		"\u00a9\ufe0f", // DM Mono has ©; the selector must not force a font
	} {
		if sh := f.ShaperFor(s); sh != first {
			t.Errorf("%+q changed the shaper", s)
		}
	}
	f.Wait()
	if got := rec.asked(); len(got) != 0 {
		t.Errorf("resolver asked for %v", got)
	}
}

func TestRequestsAreClassifiedAndAskedOnce(t *testing.T) {
	rec := &recorder{font: goMono(t)}
	f := NewFallbackWith(rec.resolve)
	// Family emoji with ZWJ, skin tone, a text symbol with VS16, a BMP
	// emoji, a flag, then everything again.
	s := "\U0001F468\u200D\U0001F469 \U0001F44D\U0001F3FD \u2764\ufe0f \u2615 \U0001F1EB\U0001F1F7 \u2713"
	f.ShaperFor(s)
	f.Wait()
	f.ShaperFor(s)
	f.Wait()
	want := []request{
		{0x1F468, true}, {0x1F469, true}, {0x1F44D, true}, {0x1F3FD, true},
		{0x2764, true}, {0x2615, true}, {0x1F1EB, true}, {0x1F1F7, true}, {0x2713, false},
	}
	if got := rec.asked(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %v, want %v", got, want)
	}
}

func TestShaperForDoesNotWaitForTheResolver(t *testing.T) {
	release := make(chan struct{})
	mono := goMono(t)
	f := NewFallbackWith(func(rune, bool) (*tfont.Font, string, bool) {
		<-release
		return mono, "Go Mono", true
	})
	invalidated := make(chan struct{}, 8)
	f.SetInvalidate(func() { invalidated <- struct{}{} })

	before := f.ShaperFor("abc")
	done := make(chan *text.Shaper)
	go func() {
		f.ShaperFor("Привет")
		done <- f.ShaperFor("Привет Καλημέρα") // queued while busy
	}()
	select {
	case sh := <-done:
		if sh != before {
			t.Error("shaper changed before the font was loaded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ShaperFor blocked on the resolver")
	}
	close(release)
	select {
	case <-invalidated:
	case <-time.After(5 * time.Second):
		t.Fatal("no invalidate after the load")
	}
	f.Wait()
	after := f.ShaperFor("Привет")
	if after == before {
		t.Fatal("shaper pointer did not change")
	}
	if got := f.Loaded(); !reflect.DeepEqual(got, []string{"Go Mono"}) {
		t.Errorf("loaded %v", got)
	}
	if f.ShaperFor("Привет") != after {
		t.Error("shaper pointer changed again without a new font")
	}
}

func TestLoadedFontDrawsAtEveryWeight(t *testing.T) {
	rec := &recorder{font: goMono(t)}
	f := NewFallbackWith(rec.resolve)
	s := "Привет"
	before := f.ShaperFor(s)
	if _, missing := glyphs(before, s, font.Light); missing == 0 {
		t.Fatal("DM Mono draws Cyrillic; the test proves nothing")
	}
	f.Wait()
	sh := f.ShaperFor(s)
	for _, w := range []font.Weight{font.Light, font.Normal, font.Medium, font.Bold} {
		if n, missing := glyphs(sh, s, w); n != 6 || missing != 0 {
			t.Errorf("weight %d: %d glyphs, %d missing", w, n, missing)
		}
	}
}

func TestEmojiRequestIsNotServedByATextFont(t *testing.T) {
	mono := goMono(t)
	loaded := []loadedFont{{font: mono, family: "Go Mono"}}
	if !has(loaded, request{'П', false}) {
		t.Error("loaded font not reused")
	}
	if has(loaded, request{'П', true}) {
		t.Error("a text font served an emoji request")
	}
}

// Old and new shapers are used by the frame goroutine while the worker builds
// the next one; run with -race.
func TestConcurrentLoadAndShape(t *testing.T) {
	mono := goMono(t)
	other := goMono(t)
	f := NewFallbackWith(func(r rune, _ bool) (*tfont.Font, string, bool) {
		if r >= 0x2500 {
			return mono, "box", true
		}
		return other, "greek", true
	})
	f.SetInvalidate(func() { f.Loaded() })
	for i := range 200 {
		s := "abc " + string(rune(0x391+i%20)) + string(rune(0x2500+i))
		glyphs(f.ShaperFor(s), s, font.Light)
	}
	f.Wait()
	glyphs(f.ShaperFor("α─"), "α─", font.Light)
	if n := len(f.Loaded()); n != 2 {
		t.Errorf("loaded %d fonts, want 2", n)
	}
}

func TestNoSystemLookupUntilNeeded(t *testing.T) {
	scans := SystemScans()
	f := NewFallback()
	f.ShaperFor("hello, caf\u00e9 \u20ac \u203a")
	f.Wait()
	if SystemScans() != scans || len(f.Loaded()) != 0 {
		t.Errorf("scans %d -> %d, loaded %v", scans, SystemScans(), f.Loaded())
	}
}

// TestSystemCJK uses the machine's real fonts and is skipped without them.
func TestSystemCJK(t *testing.T) {
	f := NewFallback()
	s := "日本語のテキスト, 中文, 한국어"
	f.ShaperFor(s)
	f.Wait()
	sh := f.ShaperFor(s)
	if len(f.Loaded()) == 0 {
		t.Skip("no system font for CJK")
	}
	if SystemScans() == 0 {
		t.Error("scan not counted")
	}
	n, missing := glyphs(sh, s, font.Light)
	t.Logf("loaded %v; %d glyphs, %d missing", f.Loaded(), n, missing)
	if missing != 0 {
		t.Errorf("%d of %d glyphs are boxes", missing, n)
	}
}

// TestSystemEmoji is skipped without a colour emoji font.
func TestSystemEmoji(t *testing.T) {
	f := NewFallback()
	s := "\U0001F600 \U0001F468\u200D\U0001F469\u200D\U0001F467 \U0001F44D\U0001F3FD \u2764\ufe0f"
	f.ShaperFor(s)
	f.Wait()
	sh := f.ShaperFor(s)
	if len(f.Loaded()) == 0 {
		t.Skip("no system emoji font")
	}
	n, missing := glyphs(sh, s, font.Light)
	t.Logf("loaded %v; %d glyphs, %d missing", f.Loaded(), n, missing)
	if missing != 0 || len(f.Loaded()) != 1 {
		t.Errorf("loaded %v, %d of %d glyphs missing", f.Loaded(), missing, n)
	}
}

func BenchmarkShaperForASCII100K(b *testing.B) {
	f := NewFallbackNoSystem()
	s := string(make([]byte, 100<<10))
	rec := &recorder{font: goMono(b)}
	f.resolve = rec.resolve
	for b.Loop() {
		f.ShaperFor(s)
	}
}

// Text on screen is shaped once; text that is gone does not stay for ever.
func TestEndFrame(t *testing.T) {
	f := NewFallbackNoSystem()
	shape := func(s string) clip.PathSpec {
		sh := f.ShaperFor(s)
		sh.LayoutString(text.Parameters{PxPerEm: fixed.I(16), MaxWidth: 1 << 20}, s)
		var gs []text.Glyph
		for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
			gs = append(gs, g)
		}
		return sh.Shape(gs)
	}
	line := func(i int) string { return fmt.Sprint(i, strings.Repeat(" the quick brown fox", 5)) }
	// More than the cache holds, but all of it is in every frame.
	var screen [100]clip.PathSpec
	for i := range screen {
		screen[i] = shape(line(i))
	}
	f.EndFrame()
	for i := range screen {
		if shape(line(i)) != screen[i] {
			t.Fatalf("line %d is on screen and was shaped again", i)
		}
	}
	f.EndFrame()
	// The next frame shows something else, and the one after the first again.
	shape("something else")
	f.EndFrame()
	kept := 0
	for i := range screen {
		if shape(line(i)) == screen[i] {
			kept++
		}
	}
	if kept == 0 || kept > 50 {
		t.Errorf("%d of %d lines were kept, want a few", kept, len(screen))
	}
}
