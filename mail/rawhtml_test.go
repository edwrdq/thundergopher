package mail

import (
	"encoding/json"
	"strings"
	"testing"
)

// RawHTML is unsanitized, so it must stay out of everything that is serialized
// (the Wails bindings send Message as JSON).
func TestRawHTMLIsKeptButNeverSerialized(t *testing.T) {
	const part = `<p style="color:red">x</p><script>marker()</script>`
	var m Message
	if err := parseBody([]byte("MIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n"+part), &m); err != nil {
		t.Fatal(err)
	}
	if m.RawHTML != part {
		t.Fatalf("RawHTML = %q", m.RawHTML)
	}
	if strings.Contains(m.HTML, "marker") {
		t.Fatalf("HTML is not sanitized: %q", m.HTML)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "marker") || strings.Contains(string(b), "RawHTML") {
		t.Fatalf("RawHTML serialized: %s", b)
	}
}
