package screens

import (
	"sync"
	"testing"
	"time"
)

func TestFindLinks(t *testing.T) {
	cases := []struct {
		in   string
		want []string // URLs
		text []string // visible text
	}{
		{"see https://example.org/a.", []string{"https://example.org/a"}, []string{"https://example.org/a"}},
		{"(see https://x.y/z).", []string{"https://x.y/z"}, []string{"https://x.y/z"}},
		{"(https://en.example.org/wiki/Foo_(bar))", []string{"https://en.example.org/wiki/Foo_(bar)"}, nil},
		{"<https://example.org/x>, and http://example.net!", []string{"https://example.org/x", "http://example.net"}, nil},
		{"mail mailto:bob@example.org, ok", []string{"mailto:bob@example.org"}, nil},
		{"visit www.example.com/docs; now", []string{"https://www.example.com/docs"}, []string{"www.example.com/docs"}},
		{"HTTPS://EXAMPLE.ORG/A", []string{"HTTPS://EXAMPLE.ORG/A"}, nil},
		{"a?b=1&c=2: https://example.org/q?a=1&b=2?", []string{"https://example.org/q?a=1&b=2"}, nil},
		{"\"https://example.org/quoted\"", []string{"https://example.org/quoted"}, nil},
		{"no links: http:// and mailto: and www.com and www.", nil, nil},
		{"xhttps://example.org no, foo.www.example.org no", nil, nil},
		{"ftp://example.org/file javascript:alert(1) file:///etc/passwd data:text/html,x", nil, nil},
		{"tab\thttps://example.org/a\tb", []string{"https://example.org/a"}, nil},
	}
	for _, c := range cases {
		got := findLinks(c.in)
		if len(got) != len(c.want) {
			t.Errorf("%q: got %d links %v, want %v", c.in, len(got), got, c.want)
			continue
		}
		for i, m := range got {
			if m.URL != c.want[i] {
				t.Errorf("%q: url %q, want %q", c.in, m.URL, c.want[i])
			}
			if c.in[m.Start:m.End] != m.Text {
				t.Errorf("%q: visible text %q does not match span", c.in, m.Text)
			}
			if c.text != nil && m.Text != c.text[i] {
				t.Errorf("%q: text %q, want %q", c.in, m.Text, c.text[i])
			}
		}
	}
	// Too long: left as plain text.
	long := "https://example.org/" + string(make([]byte, 0)) + repeat("a", maxLinkLen)
	if got := findLinks(long); len(got) != 0 {
		t.Error("an over-long address must not be clickable")
	}
}

func repeat(s string, n int) string {
	b := make([]byte, 0, n*len(s))
	for i := 0; i < n; i++ {
		b = append(b, s...)
	}
	return string(b)
}

func TestValidateOpenURL(t *testing.T) {
	ok := []string{
		"http://example.org", "https://example.org/a?b=c#d", "HTTPS://example.org",
		"mailto:bob@example.org", "mailto:bob@example.org?subject=hi%20there",
	}
	for _, u := range ok {
		if got, err := validateOpenURL(u); err != nil || got != u {
			t.Errorf("%q rejected: %v", u, err)
		}
	}
	bad := []string{
		"", "javascript:alert(1)", "JavaScript:alert(1)", "file:///etc/passwd", "data:text/html,x",
		"ftp://example.org", "vbscript:x", "//example.org", "example.org", "-oProxy=x",
		"https://", "http:///x", "mailto:", "mailto:nobody", "https://exa mple.org", "https://example.org/a b",
		"https://example.org/\n", "https://example.org/\x00", "https://example.org/\x1b[0m",
		"https://example.org/\u202e", "https://exаmple.org", " https://example.org", "https://example.org ",
		"https://" + repeat("a", maxLinkLen),
	}
	for _, u := range bad {
		if _, err := validateOpenURL(u); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
}

// fakeOpener records what it is asked to open. It never launches anything.
type fakeOpener struct {
	mu   sync.Mutex
	urls []string
	err  error
	ch   chan struct{}
}

func newFakeOpener() *fakeOpener { return &fakeOpener{ch: make(chan struct{}, 8)} }

func (f *fakeOpener) Open(u string) error {
	f.mu.Lock()
	f.urls = append(f.urls, u)
	f.mu.Unlock()
	f.ch <- struct{}{}
	return f.err
}

func (f *fakeOpener) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.urls...)
}

func TestLinkConfirmFlow(t *testing.T) {
	a := newTestApp(t, demoNoLatency())
	fo := newFakeOpener()
	a.reader.opener = fo
	const u = "https://example.org/a/b?c=d&e=f"

	// Click: only the confirm box, nothing opened.
	a.askLink(u)
	if a.reader.confirmURL != u || len(fo.calls()) != 0 {
		t.Fatal("a click must only ask for confirmation")
	}
	// Cancel: nothing opened, box gone.
	if !a.cancelLink() || a.reader.confirmURL != "" || a.cancelLink() {
		t.Fatal("cancel must close the box")
	}
	a.openPendingLink() // nothing pending
	if len(fo.calls()) != 0 {
		t.Fatal("opened without a pending link")
	}
	// Confirm: the opener gets the exact address, once.
	a.askLink(u)
	a.openPendingLink()
	select {
	case <-fo.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("opener not called")
	}
	a.drain()
	if got := fo.calls(); len(got) != 1 || got[0] != u {
		t.Fatalf("opener calls %v", got)
	}
	if a.reader.confirmURL != "" || a.status == "" || a.statusErr {
		t.Fatalf("status after open: %q err=%v", a.status, a.statusErr)
	}
	// A failing opener shows an error status, without the address.
	fo.err = errBadLink
	a.askLink(u)
	a.openPendingLink()
	<-fo.ch
	a.drain()
	if !a.statusErr || containsStr(a.status, "example.org") {
		t.Fatalf("error status %q", a.status)
	}
	// Refused schemes never reach the opener.
	for _, bad := range []string{"javascript:alert(1)", "file:///etc/passwd", "data:text/html,x", "https://x.org/a b"} {
		a.askLink(bad)
		a.openPendingLink()
		if !a.statusErr {
			t.Errorf("%q: no error status", bad)
		}
	}
	time.Sleep(20 * time.Millisecond)
	if got := fo.calls(); len(got) != 2 {
		t.Fatalf("a refused address reached the opener: %v", got)
	}
	// Opening another message drops a pending confirm.
	a.askLink(u)
	a.reader.reset()
	if a.reader.confirmURL != "" || a.reader.opener != fo {
		t.Fatal("reset must clear the box and keep the opener")
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
