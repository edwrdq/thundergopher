package mail

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestDecodePartCharsetFallback(t *testing.T) {
	qp := func(s string) string { return s }
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	tests := []struct {
		name, charset, enc, in, want string
	}{
		{"unknown utf8 bytes", "x-unknown", "", "caf\u00e9 \u20ac", "caf\u00e9 \u20ac"},
		{"typo utf8 label utf-8 bytes", "utf-88", "", "na\u00efve", "na\u00efve"},
		{"utf-7 label utf8 bytes", "unicode-1-1-utf-7", "", "ok \u00e9", "ok \u00e9"},
		{"unknown cp1252 e9", "x-unknown", "", "caf\xe9", "caf\u00e9"},
		{"unknown cp1252 quotes", "bogus", "", "\x93hi\x94", "\u201chi\u201d"},
		{"unknown cp1252 euro", "bogus", "8bit", "\x80 9", "\u20ac 9"},
		{"unknown qp utf8", "x-unknown", "quoted-printable", qp("caf=C3=A9"), "caf\u00e9"},
		{"unknown qp cp1252", "x-unknown", "quoted-printable", qp("caf=E9 =80"), "caf\u00e9 \u20ac"},
		{"unknown base64 utf8", "x-unknown", "base64", b64("caf\u00e9"), "caf\u00e9"},
		{"unknown base64 cp1252", "x-unknown", "base64", b64("\x93q\x94"), "\u201cq\u201d"},
		{"known utf-8", "utf-8", "", "caf\u00e9", "caf\u00e9"},
		{"known empty", "", "", "plain", "plain"},
		{"known us-ascii", "us-ascii", "", "plain", "plain"},
		{"known latin1", "iso-8859-1", "", "caf\xe9", "caf\u00e9"},
		{"known cp1252", "windows-1252", "", "\x80", "\u20ac"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodePart([]byte(tc.in), &textPart{encoding: tc.enc, charset: tc.charset})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseBodyUnknownCharset(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"cp1252", "caf\xe9 \x80", "caf\u00e9 \u20ac"},
		{"utf8", "caf\u00e9", "caf\u00e9"},
	}
	for _, tc := range cases {
		t.Run("multipart "+tc.name, func(t *testing.T) {
			raw := rawMsg([]string{"Content-Type: multipart/alternative; boundary=B"},
				"--B\nContent-Type: text/plain; charset=x-unknown\nContent-Transfer-Encoding: 8bit\n\n"+tc.body+"\n--B--\n")
			var m Message
			if err := parseBody(raw, &m); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(m.Text, tc.want) {
				t.Errorf("Text = %q, want prefix %q", m.Text, tc.want)
			}
		})
		t.Run("single "+tc.name, func(t *testing.T) {
			raw := rawMsg([]string{"Content-Type: text/plain; charset=x-unknown"}, tc.body+"\n")
			var m Message
			if err := parseBody(raw, &m); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(m.Text, tc.want) {
				t.Errorf("Text = %q, want prefix %q", m.Text, tc.want)
			}
		})
	}
}

func TestOpenUnknownCharset(t *testing.T) {
	// Single part: the partial path decodes it.
	m := openOne(t, rawMsg([]string{"Content-Type: text/plain; charset=x-no-such-charset"}, "caf\xe9 \x93q\x94\n"))
	if !strings.Contains(m.Text, "caf\u00e9 \u201cq\u201d") {
		t.Errorf("single Text = %q", m.Text)
	}
	// Multipart with an unknown-charset html part and an unknown encoded-word
	// charset in the subject.
	raw := rawMsg([]string{"Content-Type: multipart/alternative; boundary=B"},
		"--B\nContent-Type: text/plain; charset=utf8x\n\nna\u00efve\n"+
			"--B\nContent-Type: text/html; charset=unicode-1-1-utf-7\n\n<p>caf\xe9</p>\n--B--\n")
	raw = []byte(strings.Replace(string(raw), "Subject: test", "Subject: =?x-bogus?Q?hi?=", 1))
	m = openOne(t, raw)
	if !strings.Contains(m.Text, "na\u00efve") || !strings.Contains(m.HTML, "caf\u00e9") {
		t.Errorf("multipart Text=%q HTML=%q", m.Text, m.HTML)
	}
}
