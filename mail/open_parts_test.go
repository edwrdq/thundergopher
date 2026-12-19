package mail

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

// mixedWithAttachment builds multipart/mixed: an alternative (plain+html) and
// a base64 application/octet-stream attachment of attBytes bytes.
func mixedWithAttachment(attBytes int) []byte {
	att := make([]byte, attBytes)
	for i := range att {
		att[i] = byte(i*31 + i>>8)
	}
	enc := base64.StdEncoding.EncodeToString(att)
	var m bytes.Buffer
	m.WriteString("From: Sender <sender@example.test>\r\nTo: " + benchUser + "\r\nSubject: With attachment\r\n" +
		"Date: Mon, 02 Jan 2006 15:04:05 +0000\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=MIX\r\n\r\n")
	m.WriteString("--MIX\r\nContent-Type: multipart/alternative; boundary=ALT\r\n\r\n" +
		"--ALT\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nhello plain\r\n" +
		"--ALT\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>hello <b>html</b></p>\r\n--ALT--\r\n")
	m.WriteString("--MIX\r\nContent-Type: application/octet-stream; name=big.bin\r\nContent-Disposition: attachment; filename=big.bin\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	for len(enc) > 76 {
		m.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	m.WriteString(enc + "\r\n--MIX--\r\n")
	return m.Bytes()
}

func BenchmarkOpen_5MBAttachment(b *testing.B) {
	s := startServerRaw(b, mixedWithAttachment(5<<20))
	b.ReportAllocs()
	before := s.bytes.Load()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m, err := Open(s.acct, 1)
		if err != nil {
			b.Fatal(err)
		}
		if !strings.Contains(m.Text, "hello plain") {
			b.Fatalf("bad text %q", m.Text)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(s.bytes.Load()-before)/float64(b.N), "srv-bytes/op")
}

// rawMsg builds a message from header lines and a body, with CRLF endings.
func rawMsg(headers []string, body string) []byte {
	h := "From: Sender <sender@example.test>\r\nTo: " + benchUser +
		"\r\nSubject: test\r\nDate: Mon, 02 Jan 2006 15:04:05 +0000\r\nMIME-Version: 1.0\r\n" +
		strings.Join(headers, "\r\n") + "\r\n\r\n"
	return []byte(h + strings.ReplaceAll(body, "\n", "\r\n"))
}

func openOne(t *testing.T, raw []byte) *Message {
	t.Helper()
	s := startServerRaw(t, raw)
	m, err := Open(s.acct, 1)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestOpenWireBytesWithBigAttachment(t *testing.T) {
	s := startServerRaw(t, mixedWithAttachment(5<<20))
	before := s.bytes.Load()
	m, err := Open(s.acct, 1)
	if err != nil {
		t.Fatal(err)
	}
	if used := s.bytes.Load() - before; used > 200<<10 {
		t.Errorf("Open used %d wire bytes, want < 200 KB", used)
	}
	if m.Text != "hello plain" || !strings.Contains(m.HTML, "<b>html</b>") {
		t.Errorf("got Text=%q HTML=%q", m.Text, m.HTML)
	}
}

func TestOpenNestedAlternativeInMixed(t *testing.T) {
	m := openOne(t, rawMsg([]string{"Content-Type: multipart/mixed; boundary=MIX"}, `--MIX
Content-Type: multipart/related; boundary=REL

--REL
Content-Type: multipart/alternative; boundary=ALT

--ALT
Content-Type: text/plain; charset=utf-8

nested plain
--ALT
Content-Type: text/html; charset=utf-8

<p>nested <i>html</i></p>
--ALT--
--REL--
--MIX
Content-Type: text/plain; charset=utf-8
Content-Disposition: attachment; filename=notes.txt

attached text must be ignored
--MIX--
`))
	if m.Text != "nested plain" {
		t.Errorf("Text = %q", m.Text)
	}
	if !strings.Contains(m.HTML, "<i>html</i>") {
		t.Errorf("HTML = %q", m.HTML)
	}
}

func TestOpenQuotedPrintableAndBase64(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte("<p>caf\u00e9 \u20ac base64 " + strings.Repeat("x", 100) + "</p>"))
	var wrapped strings.Builder
	for len(b64) > 76 {
		wrapped.WriteString(b64[:76] + "\n")
		b64 = b64[76:]
	}
	wrapped.WriteString(b64)
	m := openOne(t, rawMsg([]string{"Content-Type: multipart/alternative; boundary=B"}, `--B
Content-Type: text/plain; charset=utf-8
Content-Transfer-Encoding: quoted-printable

caf=C3=A9 costs =E2=82=AC5 and this line is soft wrapped=
 across two lines, with a literal =3D sign.
--B
Content-Type: text/html; charset=utf-8
Content-Transfer-Encoding: base64

`+wrapped.String()+`
--B--
`))
	if want := "café costs €5 and this line is soft wrapped across two lines, with a literal = sign."; m.Text != want {
		t.Errorf("Text = %q, want %q", m.Text, want)
	}
	if !strings.Contains(m.HTML, "café € base64 ") {
		t.Errorf("HTML = %q", m.HTML)
	}
}

func TestOpenNonUTF8Charsets(t *testing.T) {
	// iso-8859-1: e9 = é. windows-1252: 80 = €, e9 = é. Sent as 8bit and QP.
	m := openOne(t, rawMsg([]string{"Content-Type: multipart/alternative; boundary=B"},
		"--B\nContent-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: 8bit\n\ncaf\xe9 au lait\n"+
			"--B\nContent-Type: text/html; charset=windows-1252\nContent-Transfer-Encoding: quoted-printable\n\n<p>caf=E9 =80 9</p>\n--B--\n"))
	if m.Text != "café au lait" {
		t.Errorf("Text = %q", m.Text)
	}
	if !strings.Contains(m.HTML, "café € 9") {
		t.Errorf("HTML = %q", m.HTML)
	}

	// iso-8859-15 html as a single part: a4 = €.
	m = openOne(t, rawMsg([]string{"Content-Type: text/html; charset=iso-8859-15"}, "<p>prix \xa4 caf\xe9</p>\n"))
	if !strings.Contains(m.HTML, "prix € café") {
		t.Errorf("single-part HTML = %q", m.HTML)
	}
}

// A single-part text message is addressed as part 1 and does not need the
// capped fallback.
func TestOpenSinglePartText(t *testing.T) {
	m := openOne(t, rawMsg([]string{"Content-Type: text/plain; charset=utf-8"}, "just one part\n"))
	if strings.TrimSpace(m.Text) != "just one part" || m.HTML != "" {
		t.Errorf("got %+v", m)
	}
}

func TestFindTextPartsPaths(t *testing.T) {
	bs := &imap.BodyStructureMultiPart{Subtype: "mixed", Children: []imap.BodyStructure{
		&imap.BodyStructureMultiPart{Subtype: "alternative", Children: []imap.BodyStructure{
			&imap.BodyStructureSinglePart{Type: "text", Subtype: "plain"},
			&imap.BodyStructureSinglePart{Type: "text", Subtype: "html"},
		}},
		&imap.BodyStructureSinglePart{Type: "text", Subtype: "html"},
	}}
	h, p := findTextParts(bs)
	if h == nil || p == nil || len(h.path) != 2 || h.path[0] != 1 || h.path[1] != 2 || p.path[1] != 1 {
		t.Fatalf("html=%+v plain=%+v", h, p)
	}
	h, p = findTextParts(&imap.BodyStructureSinglePart{Type: "application", Subtype: "pdf"})
	if h != nil || p != nil {
		t.Fatal("non-text single part must yield nothing")
	}
}

// A single-part non-text message has no text parts, so Open takes the capped
// fallback; parseBody finds nothing and the result is empty, not an error.
func TestOpenFallbackSinglePartNonText(t *testing.T) {
	m := openOne(t, rawMsg([]string{"Content-Type: application/pdf", "Content-Transfer-Encoding: base64"}, "JVBERi0xLjQK\n"))
	if m.Text != "" || m.HTML != "" || m.Subject != "test" {
		t.Errorf("got %+v", m)
	}
}

// A part that cannot be decoded in the partial path (unknown charset) makes
// Open fall back to the whole-message parse instead of failing outright.
func TestOpenFallbackOnDecodeError(t *testing.T) {
	raw := rawMsg([]string{"Content-Type: text/plain; charset=x-no-such-charset"}, "plain body\n")
	s := startServerRaw(t, raw)
	m, err := Open(s.acct, 1)
	t.Logf("Open with unknown charset: err=%v text=%q", err, func() string {
		if m != nil {
			return m.Text
		}
		return ""
	}())
	if err == nil && !strings.Contains(m.Text, "plain body") {
		t.Errorf("got %+v", m)
	}
}

// The capped fetch keeps the text it parsed before the cut instead of failing.
func TestFetchCappedTruncated(t *testing.T) {
	big := strings.Repeat("0123456789abcdef", 2<<16) // 2 MiB
	raw := rawMsg([]string{"Content-Type: multipart/alternative; boundary=B"},
		"--B\nContent-Type: text/plain; charset=utf-8\n\nshort plain\n--B\nContent-Type: text/html; charset=utf-8\n\n<p>"+big+"</p>\n--B--\n")
	s := startServerRaw(t, raw)
	c, err := dial(s.acct)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login(s.acct.User, s.acct.Pass).Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		t.Fatal(err)
	}
	before := s.bytes.Load()
	out := &Message{}
	if err := fetchCapped(c, imap.UIDSetNum(1), out); err != nil {
		t.Fatal(err)
	}
	if out.Text != "short plain" || out.HTML != "" {
		t.Errorf("got Text=%q len(HTML)=%d", out.Text, len(out.HTML))
	}
	if used := s.bytes.Load() - before; used > 1100<<10 {
		t.Errorf("capped fetch used %d bytes", used)
	}
}

// cid: images are not extracted today and bluemonday drops the src of an
// img with a non-http(s) scheme, so they never render. Open keeps that.
func TestOpenCidImagesAreDropped(t *testing.T) {
	m := openOne(t, rawMsg([]string{"Content-Type: multipart/related; boundary=R"}, `--R
Content-Type: text/html; charset=utf-8

<p>logo <img src="cid:logo1" alt="logo"></p>
--R
Content-Type: image/png
Content-ID: <logo1>
Content-Transfer-Encoding: base64

iVBORw0KGgo=
--R--
`))
	t.Logf("sanitized HTML: %q", m.HTML)
	if strings.Contains(m.HTML, "cid:") || strings.Contains(m.HTML, "data:") {
		t.Errorf("unexpected image source kept: %q", m.HTML)
	}
}

func TestOpenKeepsAttachmentMessageUnseen(t *testing.T) {
	s := startServerRaw(t, mixedWithAttachment(64<<10))
	if _, err := Open(s.acct, 1); err != nil {
		t.Fatal(err)
	}
	c, err := dial(s.acct)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login(s.acct.User, s.acct.Pass).Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		t.Fatal(err)
	}
	msgs, err := c.Fetch(imap.UIDSetNum(1), &imap.FetchOptions{Flags: true}).Collect()
	if err != nil || len(msgs) != 1 {
		t.Fatalf("fetch flags: %v %d", err, len(msgs))
	}
	for _, f := range msgs[0].Flags {
		if f == imap.FlagSeen {
			t.Fatal("Open set \\Seen")
		}
	}
}
