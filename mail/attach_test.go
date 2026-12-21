package mail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeFilename(t *testing.T) {
	long := strings.Repeat("a", 500)
	longUni := strings.Repeat("é", 300) + ".pdf"
	tests := []struct{ in, want string }{
		{"report.pdf", "report.pdf"},
		{"../../etc/passwd", "passwd"},
		{"/etc/passwd", "passwd"},
		{`C:\Windows\system32\evil.exe`, "evil.exe"},
		{"..\\..\\boot.ini", "boot.ini"},
		{"a/b/", "attachment"},
		{"dir/", "attachment"},
		{"nul\x00byte.txt", "nulbyte.txt"},
		{"evil.txt\x00.png", "evil.txt.png"},
		{"tab\tnew\nline.txt", "tabnewline.txt"},
		{"résumé 履歴書.pdf", "résumé 履歴書.pdf"},
		{"gpj.\u202Etxt", "gpj.txt"}, // bidi override removed
		{"zero\u200Bwidth.txt", "zerowidth.txt"},
		{"", "attachment"},
		{".", "attachment"},
		{"..", "attachment"},
		{"...", "attachment"},
		{" . ", "attachment"},
		{".bashrc", "bashrc"},
		{"..hidden", "hidden"},
		{"trailing. . ", "trailing"},
		{"CON", "_CON"},
		{"con.txt", "_con.txt"},
		{"NUL", "_NUL"},
		{"COM1.log", "_COM1.log"},
		{"console.txt", "console.txt"},
		{`a<b>c:d"e|f?g*h.txt`, "a_b_c_d_e_f_g_h.txt"},
		{"bad\xffutf8.txt", "bad_utf8.txt"},
		{"-rf", "-rf"},
		{long, long[:200]},
		{"~", "~"},
	}
	for _, tc := range tests {
		got := SanitizeFilename(tc.in)
		if got != tc.want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if again := SanitizeFilename(got); again != got {
			t.Errorf("not idempotent: %q -> %q", got, again)
		}
	}
	got := SanitizeFilename(longUni)
	if len(got) > maxFilenameBytes || !utf8.ValidString(got) || !strings.HasSuffix(got, ".pdf") {
		t.Errorf("long unicode: %d bytes valid=%v %q", len(got), utf8.ValidString(got), got[len(got)-8:])
	}
	longExt := SanitizeFilename("name." + strings.Repeat("x", 300))
	if len(longExt) > maxFilenameBytes || longExt == "" {
		t.Errorf("long extension: %d", len(longExt))
	}
	// Property: never a path, never hidden, never empty, for hostile inputs.
	for _, in := range []string{"a/../b", "/", "\\", "../", "./.", "x\x00/../y", "\u202e/\u202e", "\x01\x02", "...//.."} {
		g := SanitizeFilename(in)
		if g == "" || strings.ContainsAny(g, `/\`) || strings.HasPrefix(g, ".") || g == "." || g == ".." {
			t.Errorf("unsafe result for %q: %q", in, g)
		}
	}
}

func TestWriteFileSafeBasics(t *testing.T) {
	dir := t.TempDir()
	p, err := WriteFileSafe(dir, "../../escape.txt", strings.NewReader("data"), false)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != dir || filepath.Base(p) != "escape.txt" {
		t.Fatalf("path = %q", p)
	}
	if b, _ := os.ReadFile(p); string(b) != "data" {
		t.Fatalf("content %q", b)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(p)
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", fi.Mode().Perm())
		}
	}
	// Nothing outside dir, no temp left behind.
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Errorf("dir has %d entries", len(ents))
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "escape.txt")); err == nil {
		t.Error("file escaped the folder")
	}
}

func TestWriteFileSafeRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "a.txt")
	os.WriteFile(target, []byte("original"), 0o644)
	p, err := WriteFileSafe(dir, "a.txt", strings.NewReader("new"), false)
	if !errors.Is(err, ErrExists) || p != target {
		t.Fatalf("got %q %v", p, err)
	}
	if b, _ := os.ReadFile(target); string(b) != "original" {
		t.Fatal("existing file was modified")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatal("temp file left behind")
	}
	if _, err := WriteFileSafe(dir, "a.txt", strings.NewReader("new"), true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Fatalf("overwrite=true did not replace: %q", b)
	}
}

func TestWriteFileSafeRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("precious"), 0o600)
	if err := os.Symlink(victim, filepath.Join(dir, "link.txt")); err != nil {
		t.Skip("no symlinks:", err)
	}
	os.Symlink(filepath.Join(dir, "nonexistent-target"), filepath.Join(dir, "dangling.txt"))
	for _, name := range []string{"link.txt", "dangling.txt"} {
		for _, ow := range []bool{false, true} {
			_, err := WriteFileSafe(dir, name, strings.NewReader("evil"), ow)
			if !errors.Is(err, ErrSymlink) {
				t.Errorf("%s overwrite=%v: got %v, want ErrSymlink", name, ow, err)
			}
		}
	}
	if b, _ := os.ReadFile(victim); string(b) != "precious" {
		t.Fatal("symlink target was written")
	}
	if _, err := os.Lstat(filepath.Join(dir, "nonexistent-target")); err == nil {
		t.Fatal("dangling symlink was followed")
	}
}

func TestWriteFileSafeBadDestination(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "file")
	os.WriteFile(f, nil, 0o600)
	for _, dir := range []string{"", "relative/dir", filepath.Join(d, "missing"), f} {
		if _, err := WriteFileSafe(dir, "x", strings.NewReader("x"), false); err == nil {
			t.Errorf("dir %q: want error", dir)
		}
	}
	// A non-regular target (a directory) is never replaced.
	os.Mkdir(filepath.Join(d, "sub"), 0o755)
	if _, err := WriteFileSafe(d, "sub", strings.NewReader("x"), true); err == nil {
		t.Error("replaced a directory")
	}
}

func TestWriteFileSafeFailedCopyLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	_, err := WriteFileSafe(dir, "x.bin", errReader{}, false)
	if err == nil {
		t.Fatal("want error")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("left %d entries", len(ents))
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

// attachMsg builds a multipart/mixed message with text and attachments.
func attachMsg(name string, payload []byte) string {
	enc := base64.StdEncoding.EncodeToString(payload)
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return "From: S <s@example.test>\r\nTo: " + fakeUser + "\r\nSubject: att\r\nDate: Mon, 02 Jan 2006 15:04:05 +0000\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=B\r\n\r\n" +
		"--B\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nsee attached\r\n" +
		"--B\r\nContent-Type: application/pdf; name=\"" + name + "\"\r\nContent-Disposition: attachment; filename=\"" + name + "\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b.String() +
		"--B\r\nContent-Type: text/plain; name=\"notes.txt\"\r\nContent-Disposition: attachment; filename=\"notes.txt\"\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nline=3Done\r\n" +
		"--B--\r\n"
}

func TestOpenListsAttachmentsAndSaveWorks(t *testing.T) {
	s := startActIMAP(t, capsFull)
	payload := make([]byte, 100_000)
	for i := range payload {
		payload[i] = byte(i * 7)
	}
	s.put(t, "INBOX", attachMsg("../../etc/passwd", payload))
	m, err := Open(s.acct, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.Text, "see attached") {
		t.Fatalf("text %q", m.Text)
	}
	if len(m.Attachments) != 2 {
		t.Fatalf("attachments = %+v", m.Attachments)
	}
	a0, a1 := m.Attachments[0], m.Attachments[1]
	if a0.Index != 0 || a0.Filename != "passwd" || a0.ContentType != "application/pdf" || a0.Size < 90_000 || a0.Size > 110_000 {
		t.Errorf("a0 = %+v", a0)
	}
	if a1.Index != 1 || a1.Filename != "notes.txt" || a1.ContentType != "text/plain" {
		t.Errorf("a1 = %+v", a1)
	}

	dest := t.TempDir()
	p, err := SaveAttachment(s.acct, "INBOX", 1, m.UIDValidity, 0, dest, false)
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(dest, "passwd") {
		t.Fatalf("saved to %q", p)
	}
	if b, _ := os.ReadFile(p); !bytes.Equal(b, payload) {
		t.Fatalf("content differs (%d bytes)", len(b))
	}
	p2, err := SaveAttachment(s.acct, "INBOX", 1, m.UIDValidity, 1, dest, false)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p2); string(b) != "line=one\r\n" && string(b) != "line=one" {
		t.Fatalf("qp content %q", b)
	}
	// Existing file: refused, untouched; with overwrite it is replaced.
	if _, err := SaveAttachment(s.acct, "INBOX", 1, m.UIDValidity, 0, dest, false); !errors.Is(err, ErrExists) {
		t.Fatalf("second save: %v", err)
	}
	os.WriteFile(p, []byte("x"), 0o600)
	if _, err := SaveAttachment(s.acct, "INBOX", 1, m.UIDValidity, 0, dest, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); !bytes.Equal(b, payload) {
		t.Fatal("overwrite did not restore content")
	}
	// Bad index, bad validity.
	for _, i := range []int{-1, 2, 99} {
		if _, err := SaveAttachment(s.acct, "INBOX", 1, m.UIDValidity, i, dest, false); !errors.Is(err, ErrNoAttachment) {
			t.Errorf("index %d: %v", i, err)
		}
	}
	// Opening and saving never set \Seen.
	if hasFlag(s.state(t, "INBOX")[1], "\\Seen") {
		t.Fatal("\\Seen set")
	}
	// A symlink at the destination is refused.
	dest2 := t.TempDir()
	victim := filepath.Join(t.TempDir(), "v")
	os.WriteFile(victim, []byte("keep"), 0o600)
	if err := os.Symlink(victim, filepath.Join(dest2, "passwd")); err == nil {
		if _, err := SaveAttachment(s.acct, "INBOX", 1, m.UIDValidity, 0, dest2, true); !errors.Is(err, ErrSymlink) {
			t.Fatalf("symlink: %v", err)
		}
		if b, _ := os.ReadFile(victim); string(b) != "keep" {
			t.Fatal("symlink target written")
		}
	}
}

// Listing attachments must not fetch their bytes: Open on a message with a
// 5 MB attachment stays small on the wire (the structure carries the sizes).
func TestOpenAttachmentListCostsNoBodyBytes(t *testing.T) {
	srv := startServerRaw(t, mixedWithAttachment(5<<20))
	before := srv.bytes.Load()
	m, err := Open(srv.acct, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].Filename != "big.bin" || m.Attachments[0].Size < 5<<20-100 {
		t.Fatalf("%+v", m.Attachments)
	}
	if used := srv.bytes.Load() - before; used > 200<<10 {
		t.Errorf("Open used %d wire bytes", used)
	}
}
