package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/emersion/go-imap/v2"
	keyring "github.com/zalando/go-keyring"
)

func setup(t *testing.T) *Service {
	t.Helper()
	keyring.MockInit()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	return New()
}

func goodAcct(email string) config.Account {
	return config.Account{Email: email, IMAPHost: "imap.example.com", IMAPPort: 993}
}

func TestPlainBody(t *testing.T) {
	tests := []struct {
		name     string
		in       mail.Message
		want     string
		fromHTML bool
	}{
		{"text wins", mail.Message{Text: "hello", HTML: "<p>x</p>"}, "hello", false},
		{"blank text falls back", mail.Message{Text: " \n", HTML: "<p>x</p>"}, "x", true},
		{"empty", mail.Message{}, "", true},
		{"paragraphs", mail.Message{HTML: "<p>a</p><p>b</p>"}, "a\n\nb", true},
		{"br", mail.Message{HTML: "a<br>b<br/>c"}, "a\nb\nc", true},
		{"div tr", mail.Message{HTML: "<div>a</div><table><tr><td>b</td></tr></table>"}, "a\nb", true},
		{"list", mail.Message{HTML: "<ul><li>one</li><li>two</li></ul>"}, "- one\n- two", true},
		{"heading", mail.Message{HTML: "<h1>T</h1>body"}, "T\nbody", true},
		{"drop style script head", mail.Message{HTML: "<head><title>t</title></head><style>p{}</style><script>x()</script>hi"}, "hi", true},
		{"entities", mail.Message{HTML: "<p>a &amp; b &lt;c&gt; &quot;d&quot;&nbsp;e</p>"}, `a & b <c> "d" e`, true},
		{"space collapse", mail.Message{HTML: "<p>a    \t b</p>"}, "a b", true},
		{"newline collapse", mail.Message{HTML: "a<br><br><br><br><br>b"}, "a\n\nb", true},
		{"link text kept", mail.Message{HTML: `<a href="http://x.example">click</a>`}, "click", true},
		{"comment", mail.Message{HTML: "a<!-- hidden -->b"}, "ab", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, fh := PlainBody(&tc.in)
			if got != tc.want || fh != tc.fromHTML {
				t.Errorf("got (%q,%v) want (%q,%v)", got, fh, tc.want, tc.fromHTML)
			}
		})
	}
	if got, fh := PlainBody(nil); got != "" || fh {
		t.Error("nil message")
	}
}

func TestSettings(t *testing.T) {
	s := setup(t)
	st, err := s.LoadSettings()
	if err != nil || st != (Settings{}) {
		t.Fatalf("missing: %v %v", st, err)
	}
	if err := s.SaveSettings(Settings{Theme: "gruvbox-dark"}); err != nil {
		t.Fatal(err)
	}
	st, err = s.LoadSettings()
	if err != nil || st.Theme != "gruvbox-dark" {
		t.Fatalf("round trip: %v %v", st, err)
	}
	p, _ := settingsPath()
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("perm: %v %v", fi, err)
	}
	if _, err := os.Stat(p + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Error("tmp left behind")
	}
	os.WriteFile(p, []byte(`{"theme":"x","future":1}`), 0o600)
	if st, err = s.LoadSettings(); err != nil || st.Theme != "x" {
		t.Errorf("unknown field: %v %v", st, err)
	}
}

func TestSaveAccountValidation(t *testing.T) {
	s := setup(t)
	tests := []struct {
		name string
		a    config.Account
		pw   string
		want string
	}{
		{"no email", config.Account{IMAPHost: "h", IMAPPort: 993}, "pw", "email is required"},
		{"no host", config.Account{Email: "a@b.c", IMAPPort: 993}, "pw", "IMAP host"},
		{"bad port", config.Account{Email: "a@b.c", IMAPHost: "h", IMAPPort: 0}, "pw", "invalid IMAP port"},
		{"bad smtp port", config.Account{Email: "a@b.c", IMAPHost: "h", IMAPPort: 993, SMTPHost: "s"}, "pw", "invalid SMTP port"},
		{"new needs password", goodAcct("a@b.c"), "", "password is required"},
	}
	for _, tc := range tests {
		err := s.SaveAccount(tc.a, tc.pw)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v want %q", tc.name, err, tc.want)
		}
	}
	if accts, _ := s.Accounts(); len(accts) != 0 {
		t.Errorf("nothing should be saved: %v", accts)
	}
}

func TestAccountsNonNilAndKeepPassword(t *testing.T) {
	s := setup(t)
	accts, err := s.Accounts()
	if err != nil || accts == nil {
		t.Fatalf("got %v %v", accts, err)
	}
	if err := s.SaveAccount(goodAcct(" A@B.C "), "pw"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HasPassword("a@b.c"); !ok {
		t.Fatal("password missing")
	}
	// empty password keeps the existing one
	a := goodAcct("a@b.c")
	a.IMAPHost = "other.example.com"
	if err := s.SaveAccount(a, ""); err != nil {
		t.Fatal(err)
	}
	accts, _ = s.Accounts()
	if len(accts) != 1 || accts[0].IMAPHost != "other.example.com" || accts[0].Email != "a@b.c" {
		t.Errorf("got %+v", accts)
	}
	if AcctIndex(accts, "A@b.c") != 0 || AcctIndex(accts, "x@y.z") != -1 {
		t.Error("AcctIndex")
	}
}

func TestDeleteAccount(t *testing.T) {
	s := setup(t)
	if err := s.SaveAccount(goodAcct("a@b.c"), "pw"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccount("A@B.c"); err != nil {
		t.Fatal(err)
	}
	if accts, _ := s.Accounts(); len(accts) != 0 {
		t.Errorf("config entry remains: %v", accts)
	}
	if ok, _ := s.HasPassword("a@b.c"); ok {
		t.Error("keyring entry remains")
	}
	if err := s.DeleteAccount("a@b.c"); !errors.Is(err, config.ErrAccountNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestCacheInvalidatedBySave(t *testing.T) {
	s := setup(t)
	if err := s.SaveAccount(goodAcct("a@b.c"), "pw"); err != nil {
		t.Fatal(err)
	}
	a, err := s.resolve("a@b.c")
	if err != nil || a.Host != "imap.example.com:993" {
		t.Fatalf("%v %v", a.Host, err)
	}
	b := goodAcct("a@b.c")
	b.IMAPHost = "new.example.com"
	if err := s.SaveAccount(b, ""); err != nil {
		t.Fatal(err)
	}
	if a, _ = s.resolve("a@b.c"); a.Host != "new.example.com:993" {
		t.Errorf("stale cache: %s", a.Host)
	}
	if all, err := s.resolveAll(); err != nil || len(all) != 1 || all[0].Host != "new.example.com:993" {
		t.Errorf("resolveAll: %v %v", all, err)
	}
	// invalidated even on a failing path
	s.resolve("a@b.c")
	_ = s.SaveAccount(config.Account{}, "")
	if len(s.byEmail) != 0 || s.haveAll {
		t.Error("not invalidated after failed save")
	}
	// delete invalidates; errors are not cached
	s.resolve("a@b.c")
	if err := s.DeleteAccount("a@b.c"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.resolve("a@b.c"); !errors.Is(err, config.ErrAccountNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestNoSendPath(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	// Needles are built so this test file never contains them verbatim.
	needles := []string{"mail." + "Send", "Check" + "SMTP"}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		if f == "send.go" {
			// The one allowed file: it defines Sender and calls mail.SendCc.
			// sendguard_test.go checks everything else in the repo.
			continue
		}
		data, _ := os.ReadFile(f)
		for _, n := range needles {
			if strings.Contains(string(data), n) {
				t.Errorf("%s references %s", f, n)
			}
		}
	}
}

// Service.OpenIn leaves the HTML unmade; the plain body must be the one the
// sanitized HTML of mail.Open gives.
func TestPlainBodyOfUnsanitizedMessage(t *testing.T) {
	s := setup(t)
	u := memIMAP(t, s)
	for i, body := range []string{
		`<head><title>t</title></head><style>p{}</style><p onclick="x()">caf&eacute; <b>one</b></p><script>marker()</script><ul><li>two</li></ul>`,
		`<script>marker()</script>`,
		`<p>unclosed <a href="javascript:x()">link<p>&lt;script&gt;text&lt;/script&gt;`,
	} {
		raw := "From: S <s@example.test>\r\nTo: " + chkUser + "\r\nSubject: s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + body
		if _, err := u.Append("INBOX", lit{strings.NewReader(raw)}, &imap.AppendOptions{}); err != nil {
			t.Fatal(err)
		}
		uid := uint32(i + 1)
		got, err := s.OpenIn(chkUser, "INBOX", uid)
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.resolve(chkUser)
		if err != nil {
			t.Fatal(err)
		}
		want, err := mail.OpenIn(a, "INBOX", uid)
		if err != nil {
			t.Fatal(err)
		}
		if got.HTML != "" || got.RawHTML != body {
			t.Errorf("HTML %q, RawHTML %q", got.HTML, got.RawHTML)
		}
		gt, gh := PlainBody(got)
		wt, wh := PlainBody(want)
		if gt != wt || gh != wh || !gh || strings.Contains(gt, "marker") {
			t.Errorf("plain body %q, want %q", gt, wt)
		}
	}
}
