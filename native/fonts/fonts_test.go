package fonts

import "testing"

func TestCollection(t *testing.T) {
	c := Collection()
	if len(c) != 3 {
		t.Fatalf("want 3 faces, got %d", len(c))
	}
	seen := map[int]bool{}
	for _, f := range c {
		if f.Font.Typeface != Family {
			t.Errorf("typeface %q, want %q", f.Font.Typeface, Family)
		}
		seen[int(f.Font.Weight)+400] = true // Gio weights are CSS weight - 400
	}
	for _, w := range []int{300, 400, 500} {
		if !seen[w] {
			t.Errorf("missing weight %d (have %v)", w, seen)
		}
	}
	if NewShaperNoSystem() == nil {
		t.Fatal("nil shaper")
	}
}
