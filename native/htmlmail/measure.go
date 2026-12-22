package htmlmail

import (
	"unicode"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"
)

// measureEm is the font size text is measured at. Widths are proportional.
const measureEm = 200

// measure gives text widths. Almost all mail text is made of characters whose
// width does not depend on their neighbours, and those are shaped once each.
type measure struct {
	sh        *text.Shaper
	face      font.Typeface
	asc, desc float32 // of a font size of 1
	ascii     [2][128]float32
	other     map[runeKey]float32
}

type runeKey struct {
	r    rune
	bold bool
}

func newMeasure(sh *text.Shaper, face font.Typeface) *measure {
	m := &measure{sh: sh, face: face, other: map[runeKey]float32{}}
	for i, bold := range []bool{false, true} {
		for c := ' '; c < 127; c++ {
			m.ascii[i][c] = m.shape(string(c), bold)
		}
	}
	sh.LayoutString(text.Parameters{Font: fontOf(face, false), PxPerEm: fixed.I(measureEm), MaxWidth: 1 << 20}, "x")
	if g, ok := sh.NextGlyph(); ok {
		m.asc, m.desc = float32(g.Ascent)/64/measureEm, float32(g.Descent)/64/measureEm
	}
	return m
}

func fontOf(face font.Typeface, bold bool) font.Font {
	f := font.Font{Typeface: face}
	if bold {
		f.Weight = font.Bold
	}
	return f
}

// shape returns the width of s in font sizes.
func (m *measure) shape(s string, bold bool) float32 {
	m.sh.LayoutString(text.Parameters{Font: fontOf(m.face, bold), PxPerEm: fixed.I(measureEm), MaxWidth: 1 << 24, DisableSpaceTrim: true}, s)
	var w fixed.Int26_6
	for g, ok := m.sh.NextGlyph(); ok; g, ok = m.sh.NextGlyph() {
		w += g.Advance
	}
	return float32(w) / 64 / measureEm
}

// single reports characters that can be measured one by one: letters of the
// European scripts, common punctuation, and CJK.
func single(r rune) bool {
	return r >= 0xA0 && r < 0x300 || r >= 0x370 && r < 0x530 || r >= 0x2010 && r < 0x2028 || r >= 0x2030 && r < 0x2060 ||
		r >= 0x20A0 && r < 0x20C1 || breaksAround(r)
}

func (m *measure) rune(r rune, bold bool) float32 {
	if r < 128 {
		i := 0
		if bold {
			i = 1
		}
		return m.ascii[i][r]
	}
	k := runeKey{r, bold}
	w, ok := m.other[k]
	if !ok {
		w = m.shape(string(r), bold)
		m.other[k] = w
	}
	return w
}

func (m *measure) width(s string, size float32, bold bool) float32 {
	var w float32
	for _, r := range s {
		if r >= 128 && !single(r) {
			return m.shape(s, bold) * size
		}
		w += m.rune(r, bold)
	}
	return w * size
}

// fit returns how many bytes of s fit in avail, or 0 when that is not worth a
// cut.
func (m *measure) fit(s string, size float32, bold bool, avail float32) int {
	if avail < 3*size {
		return 0
	}
	var w float32
	for i, r := range s {
		w += m.rune(r, bold) * size
		if w > avail && !unicode.In(r, unicode.Mn, unicode.Cf) {
			if i == 0 {
				return utf8.RuneLen(r)
			}
			return i
		}
	}
	return len(s)
}
