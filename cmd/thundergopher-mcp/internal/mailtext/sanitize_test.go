package mailtext

import (
	"fmt"
	"testing"
)

// hostileRunes hide or reorder text.
var hostileRunes = []struct{ lo, hi rune }{
	{0x202A, 0x202E}, {0x2066, 0x2069}, {0x200E, 0x200F}, {0x061C, 0x061C}, // bidi
	{0x200B, 0x200D}, {0x2060, 0x2060}, {0xFEFF, 0xFEFF}, // zero width
	{0xE0000, 0xE007F},                                                       // tags
	{0x00AD, 0x00AD},                                                         // soft hyphen
	{0xFE00, 0xFE0F}, {0x180B, 0x180D}, {0x180F, 0x180F}, {0xE0100, 0xE01EF}, // variation selectors
	{0x034F, 0x034F}, {0x115F, 0x1160}, {0x3164, 0x3164}, {0xFFA0, 0xFFA0}, // ignorables
}

func TestStripsInvisibleRunes(t *testing.T) {
	for _, rg := range hostileRunes {
		for r := rg.lo; r <= rg.hi; r++ {
			in := "ab" + string(r) + "cd"
			if got, _ := Body(in, 100); got != "abcd" {
				t.Errorf("Body keeps %U: %q", r, got)
			}
			if got := Line(in, 100); got != "abcd" {
				t.Errorf("Line keeps %U: %q", r, got)
			}
		}
	}
}

func TestStripsEntityEncodedRunes(t *testing.T) {
	for _, rg := range hostileRunes {
		for r := rg.lo; r <= rg.hi; r++ {
			for _, ref := range []string{fmt.Sprintf("&#%d;", r), fmt.Sprintf("&#x%X;", r)} {
				if got, _ := Body(FromHTML("<p>ab"+ref+"cd</p>"), 100); got != "abcd" {
					t.Errorf("%s: %q", ref, got)
				}
			}
		}
	}
	for _, ref := range []string{"&shy;", "&zwj;", "&zwnj;", "&lrm;", "&rlm;", "&ZeroWidthSpace;", "&NoBreak;"} {
		if got, _ := Body(FromHTML("ab"+ref+"cd"), 100); got != "abcd" {
			t.Errorf("%s: %q", ref, got)
		}
	}
}

func TestKeepsOrdinaryText(t *testing.T) {
	const text = "Café naïve Zo\u0308e, façade — 漢字かなカナ 한글 Ελληνικά עברית العربية 🙂 1 < 2"
	if got, _ := Body(text+"\n\tnext", 200); got != text+"\n\tnext" {
		t.Errorf("Body changed text: %q", got)
	}
	if got := Line(text, 200); got != text {
		t.Errorf("Line changed text: %q", got)
	}
}
