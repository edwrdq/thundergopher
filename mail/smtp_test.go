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
