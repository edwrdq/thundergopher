package fonts

import (
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	giofont "gioui.org/font"
	"gioui.org/text"
	tfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"
)

// Resolver finds a font with a glyph for r. emoji asks for a colour emoji font
// first. A Fallback calls it from one background goroutine at a time, never
// from ShaperFor, so it may block on disk.
//
// It returns the immutable *Font, not a *Face: a Face holds unsynchronised
// caches, so every shaper gets its own (see newShaper).
type Resolver func(r rune, emoji bool) (ft *tfont.Font, family string, ok bool)

// Free says when the loader returns the memory that parsing fonts left behind
// to the operating system (debug.FreeOSMemory, on the loader goroutine).
type Free int

const (
	FreeNever Free = iota
	FreeFirst      // after the first load that added a font
	FreeEach       // after every load that added a font (at most maxFallbackFaces times)
)

// Options are the memory trade-offs of a system Fallback. DefaultOptions is
// what NewFallback uses; the others exist to be measured against it.
type Options struct {
	// HeapTables keeps go-text's heap copies of the large font tables instead
	// of pointing them at the mapped font file (see mapped.go).
	HeapTables bool
	Free       Free
}

// DefaultOptions is the configuration of the app.
var DefaultOptions = Options{Free: FreeFirst}

// maxFallbackFaces bounds how many system fonts a session can load, so that one
// message full of rare scripts cannot load every installed font.
const maxFallbackFaces = 24

// fallbackWeights are the weights each fallback face is registered under. Gio's
// shaper has no system fonts here, so the face is picked by go-text among the
// manually added ones, and those are pruned to the best weight match before
// rune coverage is looked at (go-text fontscan/fontmap.go buildCandidates). A
// face registered only as Regular would be dropped for Light or Medium text.
var fallbackWeights = []giofont.Weight{
	giofont.Thin, giofont.ExtraLight, giofont.Light, giofont.Normal,
	giofont.Medium, giofont.SemiBold, giofont.Bold, giofont.ExtraBold, giofont.Black,
}

// faceRef adapts a go-text face to Gio's font.Face.
type faceRef struct{ f *tfont.Face }

func (r faceRef) Face() *tfont.Face { return r.f }

type loadedFont struct {
	font   *tfont.Font
	family string
	emoji  bool
}

type request struct {
	r     rune
	emoji bool
}

// Fallback hands out a text shaper that has DM Mono and whatever system fonts
// the text seen so far has needed. It starts with DM Mono only: the system font
// index is not read until ShaperFor meets a rune DM Mono lacks.
//
// Loading happens on a background goroutine. ShaperFor returns at once with the
// current shaper; when a new one is ready the invalidate function is called and
// the next ShaperFor returns it. Widgets reshape on a changed shaper pointer.
//
// ShaperFor must be called from one goroutine (the frame loop), like the
// shaper it returns. The other methods are safe from any goroutine.
type Fallback struct {
	base     []giofont.FontFace
	baseFont *tfont.Font
	resolve  Resolver // nil: no system lookup

	// release, if set, drops what resolve keeps between calls. The worker calls
	// it when no runes are left.
	release func()
	free    Free

	// Frame goroutine only.
	sha  *text.Shaper
	seen map[request]bool

	mu         sync.Mutex
	idle       sync.Cond // signalled when the worker stops
	queue      []request
	running    bool
	next       *text.Shaper // built by the worker, not yet handed out
	loaded     []loadedFont
	invalidate func()
	frees      int
	freeTime   time.Duration
}

// NewFallback returns a lazy fallback manager over the system fonts.
func NewFallback() *Fallback {
	f := NewFallbackWith(nil)
	f.Configure(DefaultOptions)
	return f
}

// Configure gives f the system resolver with the given options. Call it only
// before the first ShaperFor.
func (f *Fallback) Configure(o Options) {
	f.resolve, f.release = systemResolver(o.HeapTables)
	f.free = o.Free
}

// Freed reports how often the loader returned memory to the system and how long
// that took in total.
func (f *Fallback) Freed() (int, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frees, f.freeTime
}

// NewFallbackNoSystem never looks anything up. Use it for deterministic output.
func NewFallbackNoSystem() *Fallback { return NewFallbackWith(nil) }

// NewFallbackWith uses resolve to find fonts.
func NewFallbackWith(resolve Resolver) *Fallback {
	f := &Fallback{base: Collection(), resolve: resolve, seen: map[request]bool{}}
	f.idle.L = &f.mu
	f.baseFont = f.base[0].Face.Face().Font
	f.sha = f.newShaper(nil)
	return f
}

// SetInvalidate sets the function called, from the background goroutine, when
// a new shaper is ready. Use window.Invalidate.
func (f *Fallback) SetInvalidate(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invalidate = fn
}

// Loaded returns the family names of the fallback fonts loaded so far.
func (f *Fallback) Loaded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.loaded))
	for i, lf := range f.loaded {
		out[i] = lf.family
	}
	return out
}

// Wait blocks until no load is in progress and reports whether a new shaper is
// waiting to be picked up by ShaperFor. It is for headless renders and tests;
// never call it from a live frame loop.
func (f *Fallback) Wait() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for f.running {
		f.idle.Wait()
	}
	return f.next != nil
}

// ShaperFor returns the shaper to draw s with, and asks for any font s still
// needs. It never touches the disk and never waits for a load.
func (f *Fallback) ShaperFor(s string) *text.Shaper {
	var want []request
	if f.resolve != nil {
		for i, r := range s {
			if r < 0xA0 || invisible(r) {
				continue
			}
			if _, ok := f.baseFont.NominalGlyph(r); ok {
				continue
			}
			rest := s[min(i+utf8.RuneLen(r), len(s)):]
			q := request{r: r, emoji: emojiPresentation(r) || strings.HasPrefix(rest, "\uFE0F")}
			if !f.seen[q] {
				f.seen[q] = true
				want = append(want, q)
			}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.next != nil {
		f.sha, f.next = f.next, nil
	}
	if len(want) > 0 {
		f.queue = append(f.queue, want...)
		if !f.running {
			f.running = true
			go f.work()
		}
	}
	return f.sha
}

// shaperCache is how much each cache of the shaper may hold beyond the text on
// screen, in bytes.
const shaperCache = 1 << 20

// EndFrame drops cached text that is no longer on screen. Call it from the
// frame loop when a frame is laid out.
func (f *Fallback) EndFrame() { f.sha.Trim(shaperCache) }

// invisible reports runes that draw nothing of their own, so no font is loaded
// for them: spaces, format controls (ZWJ, ZWNJ, bidi marks, tags), variation
// selectors and the other default ignorables mail likes to pad text with.
func invisible(r rune) bool {
	return unicode.IsSpace(r) ||
		unicode.In(r, unicode.Cc, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// emojiTable is the code points shown as emoji without a variation selector:
// the BMP ones with Emoji_Presentation, and the emoji planes as a whole.
var emojiTable = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x231A, 0x231B, 1}, {0x23E9, 0x23EC, 1}, {0x23F0, 0x23F3, 3}, {0x25FD, 0x25FE, 1},
		{0x2614, 0x2615, 1}, {0x2648, 0x2653, 1}, {0x267F, 0x2693, 0x14}, {0x26A1, 0x26A1, 1},
		{0x26AA, 0x26AB, 1}, {0x26BD, 0x26BE, 1}, {0x26C4, 0x26C5, 1}, {0x26CE, 0x26D4, 6},
		{0x26EA, 0x26EA, 1}, {0x26F2, 0x26F3, 1}, {0x26F5, 0x26FA, 5}, {0x26FD, 0x26FD, 1},
		{0x2705, 0x2705, 1}, {0x270A, 0x270B, 1}, {0x2728, 0x2728, 1}, {0x274C, 0x274E, 2},
		{0x2753, 0x2755, 1}, {0x2757, 0x2757, 1}, {0x2795, 0x2797, 1}, {0x27B0, 0x27BF, 0xF},
		{0x2B1B, 0x2B1C, 1}, {0x2B50, 0x2B55, 5},
	},
	R32: []unicode.Range32{{0x1F000, 0x1FAFF, 1}},
}

func emojiPresentation(r rune) bool { return unicode.Is(emojiTable, r) }

// work resolves queued runes until none are left, then exits. Only one runs at
// a time.
func (f *Fallback) work() {
	f.mu.Lock()
	defer f.mu.Unlock()
	// loaded is written only here, so this goroutine may read it unlocked.
	added := false
	for {
		if len(f.queue) == 0 {
			if f.release != nil {
				f.release()
			}
			// The queue has drained. Parsing left garbage behind; return it
			// now rather than when the runtime gets round to it.
			if !added || f.free == FreeNever || (f.free == FreeFirst && f.frees > 0) {
				break
			}
			added = false
			f.mu.Unlock()
			start := time.Now()
			debug.FreeOSMemory()
			took := time.Since(start)
			f.mu.Lock()
			f.frees++
			f.freeTime += took
			continue // more may have been queued meanwhile
		}
		batch := f.queue
		f.queue = nil
		f.mu.Unlock()

		loaded := f.loaded
		for _, q := range batch {
			if len(loaded) >= maxFallbackFaces {
				break
			}
			if has(loaded, q) {
				continue
			}
			ft, family, ok := f.resolve(q.r, q.emoji)
			if !ok || ft == nil {
				continue
			}
			known := false
			for _, lf := range loaded {
				known = known || lf.font == ft
			}
			if !known {
				loaded = append(loaded[:len(loaded):len(loaded)], loadedFont{ft, family, q.emoji})
			}
		}
		var sha *text.Shaper
		if len(loaded) > len(f.loaded) {
			sha = f.newShaper(loaded)
		}

		f.mu.Lock()
		if sha == nil {
			continue
		}
		f.loaded, f.next = loaded, sha
		added = true
		if fn := f.invalidate; fn != nil {
			f.mu.Unlock()
			fn()
			f.mu.Lock()
		}
	}
	f.running = false
	f.idle.Broadcast()
}

// has reports whether a loaded font already serves q. An emoji request is only
// served by an emoji font: a CJK or symbol font that happens to have the rune
// must not stop the colour one from loading.
func has(loaded []loadedFont, q request) bool {
	for _, lf := range loaded {
		if q.emoji && !lf.emoji {
			continue
		}
		if _, ok := lf.font.NominalGlyph(q.r); ok {
			return true
		}
	}
	return false
}

// newShaper builds a shaper over DM Mono and the given fonts, emoji fonts ahead
// of the rest (the first added face with the rune wins). Every call makes new
// faces, so shapers never share mutable go-text state.
func (f *Fallback) newShaper(loaded []loadedFont) *text.Shaper {
	col := append([]giofont.FontFace(nil), f.base...)
	for _, emoji := range []bool{true, false} {
		for i, lf := range loaded {
			if lf.emoji != emoji {
				continue
			}
			face := faceRef{tfont.NewFace(lf.font)}
			// A unique family name, so no family substitution matches it.
			fam := giofont.Typeface(fmt.Sprintf("%s #%d", lf.family, i))
			for _, w := range fallbackWeights {
				col = append(col, giofont.FontFace{Face: face, Font: giofont.Font{Typeface: fam, Weight: w}})
			}
		}
	}
	return text.NewShaper(text.NoSystemFonts(), text.WithCollection(col))
}

// systemScans counts reads of the system font index, for tests.
var systemScans atomic.Int32

// SystemScans reports how often a system resolver has opened the font index.
func SystemScans() int { return int(systemScans.Load()) }

// quietLogger drops fontscan's warnings about optional fontconfig files and
// broken font links.
type quietLogger struct{}

func (quietLogger) Printf(string, ...any) {}

// systemResolver reads the system font index on first use (fontscan caches it
// on disk) and resolves fonts from it. Like any Resolver it is not safe for
// concurrent use. The index is a few MB: call release when no more runes are
// expected soon.
//
// Unless heapTables is set, a found font is loaded again by loadMapped and the
// FontMap, which holds fontscan's heap copy of it, is dropped.
func systemResolver(heapTables bool) (_ Resolver, release func()) {
	var fm *fontscan.FontMap
	var failed bool
	type found struct {
		font *tfont.Font
		name string
	}
	mapped := map[fontscan.Location]found{}
	return func(r rune, emoji bool) (*tfont.Font, string, bool) {
		if fm == nil && !failed {
			systemScans.Add(1)
			fm = fontscan.NewFontMap(quietLogger{})
			dir, _ := os.UserCacheDir() // "" makes fontscan choose
			failed = fm.UseSystemFonts(dir) != nil
		}
		if failed {
			return nil, "", false
		}
		families := []string{"monospace", "sans-serif"}
		if emoji {
			families = append([]string{"emoji"}, families...)
		}
		fm.SetScript(language.LookupScript(r))
		for _, family := range families {
			fm.SetQuery(fontscan.Query{Families: []string{family}})
			face := fm.ResolveFace(r)
			if face == nil {
				continue
			}
			// ResolveFace returns some face even when none has the rune.
			// Font.NominalGlyph, not Face's: the Face caches are not ours.
			if _, ok := face.Font.NominalGlyph(r); !ok {
				continue
			}
			loc := fm.FontLocation(face.Font)
			name, _ := fm.FontMetadata(face.Font)
			if name == "" {
				name = loc.File
			}
			if heapTables {
				return face.Font, name, true
			}
			// The same *Font for the same face, so that it is loaded once.
			have, ok := mapped[loc]
			if !ok {
				ft, err := loadMapped(loc.File, int(loc.Index))
				if err != nil {
					return face.Font, name, true
				}
				have = found{ft, name}
				mapped[loc] = have
			}
			fm = nil
			return have.font, have.name, true
		}
		return nil, "", false
	}, func() { fm = nil }
}
