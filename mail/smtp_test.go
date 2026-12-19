package mail

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	bad := []struct {
		name, from string
		to         []string
		subject    string
	}{
		{"no recipients", "a@b.com", nil, "hi"},
		{"bad recipient", "a@b.com", []string{"nope"}, "hi"},
		{"lf in subject", "a@b.com", []string{"c@d.com"}, "hi\nBcc: x@y.com"},
		{"crlf in recipient", "a@b.com", []string{"c@d.com\r\nBcc: x@y.com"}, "hi"},
		{"cr in from", "a@b.com\r", []string{"c@d.com"}, "hi"},
		{"bad from", "", []string{"c@d.com"}, "hi"},
	}
	for _, c := range bad {
		if _, _, err := validate(c.from, c.to, c.subject); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
	if _, _, err := validate("a@b.com", []string{"C <c@d.com>"}, "hi"); err != nil {
		t.Errorf("valid input rejected: %v", err)
	}
}

func TestBuild(t *testing.T) {
	from, to, err := validate("me@example.com", []string{"you@example.org"}, "x")
	if err != nil {
		t.Fatal(err)
	}
	b, err := build(from, to, "Café ☕", "héllo\n")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"Date:", "Message-Id: <", "@example.com>", "From:", "To:", "Subject: =?utf-8?", "text/plain; charset=utf-8"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
}

func TestSendRequiresSMTPHost(t *testing.T) {
	if err := Send(Account{From: "a@b.com"}, []string{"c@d.com"}, "s", "b"); err == nil {
		t.Error("expected error for empty SMTPHost")
	}
}

func TestValidateCc(t *testing.T) {
	bad := []struct {
		name string
		cc   []string
	}{
		{"bad cc", []string{"nope"}},
		{"crlf in cc", []string{"x@y.com\r\nBcc: z@y.com"}},
		{"lf in cc", []string{"x@y.com\nBcc: z@y.com"}},
	}
	for _, c := range bad {
		if _, _, _, err := validateCc("a@b.com", []string{"c@d.com"}, c.cc, "hi"); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
	// Cc alone is not enough: To is required.
	if _, _, _, err := validateCc("a@b.com", nil, []string{"x@y.com"}, "hi"); err == nil {
		t.Error("cc without to accepted")
	}
	_, to, cc, err := validateCc("a@b.com", []string{"c@d.com"}, []string{"X <x@y.com>", "z@y.com"}, "hi")
	if err != nil || len(to) != 1 || len(cc) != 2 || cc[0].Address != "x@y.com" {
		t.Errorf("valid cc: %v %v %v", to, cc, err)
	}
}

func TestBuildCcHeader(t *testing.T) {
	from, to, cc, err := validateCc("me@example.com", []string{"you@example.org"}, []string{"C <cc@example.net>", "dd@example.net"}, "x")
	if err != nil {
		t.Fatal(err)
	}
	b, err := buildCc(from, to, cc, "s", "body\n")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "Cc: ") || !strings.Contains(s, "cc@example.net") || !strings.Contains(s, "dd@example.net") {
		t.Errorf("missing Cc header:\n%s", s)
	}
	if strings.Contains(strings.ToLower(s), "bcc") {
		t.Errorf("unexpected Bcc:\n%s", s)
	}
	// No cc: no Cc header at all (also through the old build).
	b, err = build(from, to, "s", "body\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Cc:") {
		t.Errorf("Cc header without cc recipients:\n%s", b)
	}
}

func TestSendCcRequiresSMTPHost(t *testing.T) {
	if err := SendCc(Account{From: "a@b.com"}, []string{"c@d.com"}, []string{"e@f.com"}, "s", "b"); err == nil {
		t.Error("expected error for empty SMTPHost")
	}
}
