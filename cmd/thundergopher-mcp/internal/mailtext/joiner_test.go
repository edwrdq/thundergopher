package mailtext

import "testing"

func TestKeepsJoinersScriptsNeed(t *testing.T) {
	for name, in := range map[string]string{
		"Persian":                 "\u0645\u06cc\u200c\u062e\u0648\u0627\u0646\u0645",
		"Persian after a harakat": "\u0628\u0650\u200c\u0647",
		"Devanagari ZWJ":          "\u0915\u094d\u200d\u0937",
		"Devanagari ZWNJ":         "\u0915\u094d\u200c\u0937",
		"Bengali ra ZWJ virama":   "\u09b0\u200d\u09cd\u09af",
		"Sinhala":                 "\u0dc1\u0dca\u200d\u0dbb\u0dd3",
		"Malayalam at word end":   "\u0d28\u0d4d\u200d \u0d05",
		"Arabic ZWJ before stop":  "\u0647\u200d.",
		"Arabic ZWJ after mark":   "\u0647\u064e\u200d.",
	} {
		if got, _ := Body(in, 100); got != in {
			t.Errorf("Body, %s: %+q, want %+q", name, got, in)
		}
		if got := Line(in, 100); got != in {
			t.Errorf("Line, %s: %+q, want %+q", name, got, in)
		}
	}
}

func TestStripsOtherJoiners(t *testing.T) {
	const beh, heh = "\u0628", "\u0647"
	for _, c := range []struct{ in, want string }{
		{"ab\u200ccd\u200def", "abcdef"},
		{"\u0430\u200c\u0431\u200d\u0432", "\u0430\u0431\u0432"},
		{"a \u200c \u200d b", "a   b"},
		{"\u200cab\u200d", "ab"},
		{"\u200c" + beh, beh},
		{beh + "\u200c", beh},
		{beh + "\u200c " + heh, beh + " " + heh},
		{beh + "\u200ca", beh + "a"},
		{beh + "\u200c\u200c\u200c" + heh, beh + "\u200c" + heh},
		{beh + "\u200d\u200d\u200c.", beh + "\u200d."},
		{"\u0915\u094d\u200d\u200d", "\u0915\u094d\u200d"},
		{"ab\u200b\u200dcd\u200b\u200c", "abcd"},
		{beh + "\u200b\u200c\u200b" + heh, beh + "\u200c" + heh},
		{"a\u0301\u200d\u0301\u200d", "a\u0301\u0301"},
		{"\U0001F469\u200d\U0001F4BB", "\U0001F469\U0001F4BB"},
	} {
		if got, _ := Body(c.in, 100); got != c.want {
			t.Errorf("Body(%+q) = %+q, want %+q", c.in, got, c.want)
		}
		if got := Line(c.in, 100); got != c.want {
			t.Errorf("Line(%+q) = %+q, want %+q", c.in, got, c.want)
		}
	}
}

func TestKeepsEntityEncodedJoinerInPersian(t *testing.T) {
	got, _ := Body(FromHTML("<p>\u0645\u06cc&zwnj;\u062e\u0648\u0627\u0646\u0645</p>"), 100)
	if want := "\u0645\u06cc\u200c\u062e\u0648\u0627\u0646\u0645"; got != want {
		t.Errorf("got %+q, want %+q", got, want)
	}
}
