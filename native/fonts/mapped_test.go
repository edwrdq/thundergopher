//go:build linux

package fonts

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	tfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"
	"golang.org/x/image/font/gofont/gomono"
)

func liveHeap() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// allowAnyFile lets the test map files it owns.
func allowAnyFile(t testing.TB) {
	old := mayMap
	mayMap = func(os.FileInfo) bool { return true }
	t.Cleanup(func() { mayMap = old })
}

// parse loads face 0 of path with rebase applied, keeping the reads visible.
func parse(t *testing.T, path string) (*tfont.Font, []tableRead, *os.File) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	rec := &readRecorder{File: file}
	lds, err := ot.NewLoaders(rec)
	if err != nil {
		t.Fatal(err)
	}
	ft, err := tfont.NewFont(lds[0])
	if err != nil {
		t.Fatal(err)
	}
	return ft, rec.reads, file
}

func sameGlyphs(t *testing.T, want, got *tfont.Font, runes []rune) {
	t.Helper()
	a, b := tfont.NewFace(want), tfont.NewFace(got)
	for _, r := range runes {
		g, ok := a.NominalGlyph(r)
		if !ok {
			continue
		}
		if !reflect.DeepEqual(a.GlyphData(g), b.GlyphData(g)) {
			t.Errorf("%U: glyph data differs from the heap copy", r)
		}
	}
}

func TestMappedTrueTypeGlyphsAreUnchanged(t *testing.T) {
	allowAnyFile(t)
	path := filepath.Join(t.TempDir(), "gomono.ttf")
	if err := os.WriteFile(path, gomono.TTF, 0o600); err != nil {
		t.Fatal(err)
	}
	heap, reads, file := parse(t, path)
	data, err := mapFile(file, path)
	if err != nil {
		t.Fatal(err)
	}
	moved, _, _ := parse(t, path)
	if n := rebase(moved, reads, data, file); n != 0 {
		t.Errorf("moved %d bytes of a font the reads do not belong to", n)
	}
	moved, reads, file = parse(t, path)
	if n := rebase(moved, reads, data, file); n == 0 {
		t.Error("nothing was re-pointed at the mapping")
	}
	sameGlyphs(t, heap, moved, []rune("AgW@й λ"))
}

func TestChangedBufferIsNotRebased(t *testing.T) {
	allowAnyFile(t)
	path := filepath.Join(t.TempDir(), "gomono.ttf")
	if err := os.WriteFile(path, gomono.TTF, 0o600); err != nil {
		t.Fatal(err)
	}
	ft, reads, file := parse(t, path)
	data, err := mapFile(file, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reads {
		r.buf[len(r.buf)-1] ^= 0xFF
	}
	if n := rebase(ft, reads, data, file); n != 0 {
		t.Errorf("moved %d bytes of buffers that differ from the file", n)
	}
}

// This is the only test of CFF outlines (CJK) and CBDT bitmaps (colour emoji):
// gomono has neither, so without such fonts installed their saving is not
// checked, only the field list in upgrade_test.go.
//
// The system CJK and emoji fonts must draw the same glyphs from the mapping as
// from the heap, and keep much less on the heap. Skipped without the fonts, or
// if they are not root's (then they are deliberately not mapped).
func TestSystemFontTablesAreMapped(t *testing.T) {
	for _, c := range []struct {
		emoji  bool
		runes  string
		atMost int64 // live heap, MB
	}{
		{false, "\u65e5\u672c\u8a9e\u4e2d\u6587\u3042\ud55c", 8},
		{true, "\U0001F600\U0001F389\U0001F44D\u2764\U0001F1EB", 2},
	} {
		r := []rune(c.runes)[0]
		heap, _ := systemResolver(true)
		heapFont, family, ok := heap(r, c.emoji)
		if !ok {
			t.Logf("no system font for %U", r)
			continue
		}
		path := fontFile(t, r, c.emoji).File
		if info, err := os.Stat(path); err != nil || !rootOwned(info) {
			t.Logf("%s: %s may be changed in place, not mapped", family, path)
			continue
		}
		resolve, _ := systemResolver(false)
		before := liveHeap()
		mapped, _, ok := resolve(r, c.emoji)
		if !ok {
			t.Fatalf("%U resolved from the heap but not mapped", r)
		}
		// The resolver keeps what it loaded, so this is what the font costs.
		used := liveHeap() - before
		mappings.Lock()
		_, isMapped := mappings.m[path]
		mappings.Unlock()
		if !isMapped {
			t.Errorf("%s: %s was not mapped", family, path)
		}
		t.Logf("%s: %s mapped, %d KB live", family, path, used>>10)
		if used > c.atMost<<20 {
			t.Errorf("%s keeps %d MB on the heap, want at most %d", family, used>>20, c.atMost)
		}
		sameGlyphs(t, heapFont, mapped, []rune(c.runes))
		if again, _, _ := resolve(r, c.emoji); again != mapped {
			t.Errorf("%s was loaded twice", family)
		}
		runtime.KeepAlive(resolve)
	}
}

// fontFile returns where the system resolver finds its font for r.
func fontFile(t *testing.T, r rune, emoji bool) fontscan.Location {
	t.Helper()
	fm := fontscan.NewFontMap(quietLogger{})
	dir, _ := os.UserCacheDir()
	if err := fm.UseSystemFonts(dir); err != nil {
		t.Skip(err)
	}
	families := []string{"monospace", "sans-serif"}
	if emoji {
		families = append([]string{"emoji"}, families...)
	}
	fm.SetScript(language.LookupScript(r))
	for _, family := range families {
		fm.SetQuery(fontscan.Query{Families: []string{family}})
		if face := fm.ResolveFace(r); face != nil {
			if _, ok := face.Font.NominalGlyph(r); ok {
				return fm.FontLocation(face.Font)
			}
		}
	}
	t.Skipf("no system font for %U", r)
	return fontscan.Location{}
}

func TestDefaultOptionsFreeAfterLoading(t *testing.T) {
	f := NewFallback()
	f.ShaperFor("\u65e5")
	f.Wait()
	n, took := f.Freed()
	if len(f.Loaded()) == 0 {
		t.Skip("no system font for CJK")
	}
	if n != 1 || took <= 0 {
		t.Errorf("freed %d times in %v, want once", n, took)
	}
	// Nothing new to load: nothing to free.
	f.ShaperFor("\u65e5 \u4e2d")
	f.Wait()
	if again, _ := f.Freed(); again != n {
		t.Errorf("freed %d times after a load that added nothing", again)
	}
}
