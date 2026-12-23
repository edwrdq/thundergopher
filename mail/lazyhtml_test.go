package mail

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// OpenUnsanitized differs from Open in one thing only: HTML is made on demand,
// and is then the same. Open itself, which the Wails app uses, returns what the
// policy makes of the part, as ever.
func TestOpenUnsanitizedIsOpenOnDemand(t *testing.T) {
	const htmlPart = `<style>.a{color:red}</style><p onclick="x()" style="color:red">caf=C3=A9 <b>bold</b><script>marker()</script><img src="cid:1"><img src="https://x.test/p.png"><a href="javascript:x">l</a></p>`
	alt := func(plain, html, enc string) []byte {
		return rawMsg([]string{"Content-Type: multipart/alternative; boundary=B"},
			"--B\nContent-Type: text/plain; charset=utf-8\n\n"+plain+"\n--B\nContent-Type: text/html; charset=utf-8\nContent-Transfer-Encoding: "+enc+"\n\n"+html+"\n--B--\n")
	}
	big := strings.Repeat("0123456789abcdef\n", 1<<17) // 2 MiB: over the cap of the fallback
	cases := map[string][]byte{
		"plain only":     rawMsg([]string{"Content-Type: text/plain; charset=utf-8"}, "just text\n"),
		"html only":      rawMsg([]string{"Content-Type: text/html; charset=utf-8", "Content-Transfer-Encoding: quoted-printable"}, strings.ReplaceAll(htmlPart, `="`, `=3D"`)),
		"both":           alt("plain", strings.ReplaceAll(htmlPart, `="`, `=3D"`), "quoted-printable"),
		"empty plain":    alt("", htmlPart, "8bit"),
		"nothing left":   alt("", "<script>marker()</script>", "7bit"),
		"attachment":     mixedWithAttachment(1000),
		"latin1":         rawMsg([]string{"Content-Type: text/html; charset=iso-8859-1", "Content-Transfer-Encoding: 8bit"}, "<p>caf\xe9</p>"),
		"unknown coding": alt("plain", htmlPart, "x-unknown"),
		"two html parts": rawMsg([]string{"Content-Type: multipart/mixed; boundary=B"}, "--B\nContent-Type: text/html\n\n<p>one</p>\n--B\nContent-Type: text/html\n\n<p>two</p>\n--B--\n"),
		// Bad base64: the whole message is fetched instead, up to the cap, and
		// what was read before the bad part is kept.
		"cut after html": rawMsg([]string{"Content-Type: multipart/mixed; boundary=B"},
			"--B\nContent-Type: text/html; charset=utf-8\n\n<p>kept</p>\n--B\nContent-Type: text/plain\nContent-Transfer-Encoding: base64\n\n!!!!"+big+"\n--B--\n"),
		"cut after empty html": rawMsg([]string{"Content-Type: multipart/mixed; boundary=B"},
			"--B\nContent-Type: text/html; charset=utf-8\n\n<script>marker()</script>\n--B\nContent-Type: text/plain\nContent-Transfer-Encoding: base64\n\n!!!!"+big+"\n--B--\n"),
	}
	withHTML := 0
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			s := startServerRaw(t, raw)
			now, nowErr := Open(s.acct, 1)
			later, laterErr := OpenUnsanitized(s.acct, "INBOX", 1)
			if (nowErr == nil) != (laterErr == nil) || nowErr != nil && nowErr.Error() != laterErr.Error() {
				t.Fatalf("errors %v and %v", nowErr, laterErr)
			}
			if fails := name == "unknown coding" || name == "cut after empty html"; fails != (nowErr != nil) {
				t.Fatalf("Open: %v", nowErr)
			}
			if nowErr != nil {
				return
			}
			if want := htmlPolicy.Sanitize(now.RawHTML); now.HTML != want {
				t.Errorf("Open: HTML %q, the policy makes %q", now.HTML, want)
			}
			if now.HTML != "" {
				withHTML++
			}
			if later.HTML != "" {
				t.Errorf("OpenUnsanitized made HTML: %q", later.HTML)
			}
			if got := later.SanitizedHTML(); got != now.HTML || now.SanitizedHTML() != now.HTML {
				t.Errorf("SanitizedHTML %q, want %q", got, now.HTML)
			}
			if later.HTML != "" {
				t.Error("SanitizedHTML changed the message")
			}
			// Nothing else differs, in Go and in the JSON the frontend gets.
			later.HTML, later.lazyHTML = now.HTML, false
			if !reflect.DeepEqual(now, later) {
				t.Errorf("got %+v\nwant %+v", later, now)
			}
			a, _ := json.Marshal(now)
			b, _ := json.Marshal(later)
			if string(a) != string(b) || strings.Contains(strings.ToLower(string(a)), "lazy") {
				t.Errorf("JSON %s\nand %s", a, b)
			}
		})
	}
	if withHTML < 7 {
		t.Errorf("only %d cases have HTML", withHTML)
	}
}
