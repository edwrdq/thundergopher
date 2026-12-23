// SPDX-License-Identifier: Unlicense OR MIT

package text

import (
	"strconv"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"

	"gioui.org/font/opentype"
	"gioui.org/op/clip"
)

func TestLayoutLRU(t *testing.T) {
	c := new(layoutCache)
	put := func(i int) {
		c.Put(layoutKey{str: strconv.Itoa(i)}, document{}, 0)
	}
	get := func(i int) bool {
		_, ok := c.Get(layoutKey{str: strconv.Itoa(i)})
		return ok
	}
	testLRU(t, put, get)
}

func TestPathLRU(t *testing.T) {
	c := new(pathCache)
	shaped := []Glyph{{ID: 1}}
	put := func(i int) {
		c.Put(uint64(i), shaped, clip.PathSpec{}, 0)
	}
	get := func(i int) bool {
		_, ok := c.Get(uint64(i), shaped)
		return ok
	}
	testLRU(t, put, get)
}

func TestLRUTrim(t *testing.T) {
	var c lru[int, string]
	c.trim(0) // empty
	has := func(want ...int) {
		t.Helper()
		if len(c.m) != len(want) {
			t.Errorf("%d entries, want %v", len(c.m), want)
		}
		bytes := 0
		for _, k := range want {
			e, ok := c.m[k]
			if !ok {
				t.Errorf("%d was evicted", k)
				continue
			}
			bytes += e.size
		}
		if c.bytes != bytes {
			t.Errorf("counts %d bytes, holds %d", c.bytes, bytes)
		}
	}
	for i := range 4 {
		c.Put(i, "", 10)
	}
	c.trim(20) // all were used in this frame
	has(0, 1, 2, 3)
	c.Get(0)
	c.trim(20) // the two that were used last
	has(0, 3)
	c.Put(3, "", 50) // replaced
	has(0, 3)
	c.trim(20)
	has(3)
	c.trim(20)
	has()
}

// Text that is drawn in every frame is shaped once, however small the budget,
// and text that is gone does not stay.
func TestShaperTrim(t *testing.T) {
	ltrFace, _ := opentype.Parse(goregular.TTF)
	s := NewShaper(NoSystemFonts(), WithCollection([]FontFace{{Face: ltrFace}}))
	s.Trim(0) // before the first use
	frame := func(str string) clip.PathSpec {
		s.LayoutString(Parameters{PxPerEm: fixed.I(14), MaxWidth: 1 << 20}, str)
		var gs []Glyph
		for g, ok := s.NextGlyph(); ok; g, ok = s.NextGlyph() {
			gs = append(gs, g)
		}
		p := s.Shape(gs)
		s.Bitmaps(gs)
		s.Trim(0)
		return p
	}
	first := frame("the quick brown fox")
	if again := frame("the quick brown fox"); again != first {
		t.Error("text on screen was shaped again")
	}
	for i := range 50 {
		frame("line " + strconv.Itoa(i))
	}
	for name, n := range map[string]int{
		"paths": len(s.pathCache.cache.m), "bitmaps": len(s.bitmapShapeCache.cache.m), "layouts": len(s.layoutCache.m),
	} {
		if n != 1 {
			t.Errorf("%d %s are kept, want the one on screen", n, name)
		}
	}
}

func testLRU(t *testing.T, put func(i int), get func(i int) bool) {
	for i := range maxSize {
		put(i)
	}
	for i := range maxSize {
		if !get(i) {
			t.Fatalf("key %d was evicted", i)
		}
	}
	put(maxSize)
	for i := 1; i < maxSize+1; i++ {
		if !get(i) {
			t.Fatalf("key %d was evicted", i)
		}
	}
	if i := 0; get(i) {
		t.Fatalf("key %d was not evicted", i)
	}
}
