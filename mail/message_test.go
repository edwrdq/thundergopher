package mail

import (
	"runtime"
	"testing"
	"time"
)

// Open must close its connection on every error path. A wrong password makes
// Open return early; before the fix each call leaked a socket and goroutines.
func TestOpenWrongPasswordDoesNotLeak(t *testing.T) {
	s := startServer(t, 1, 1)
	bad := s.acct
	bad.Pass = "wrong-password-for-test"

	runtime.GC()
	base := runtime.NumGoroutine()
	for i := 0; i < 30; i++ {
		if _, err := Open(bad, 1); err == nil {
			t.Fatal("expected login error")
		}
	}
	var now int
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		now = runtime.NumGoroutine()
		if now <= base+3 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("goroutines did not return to baseline: base %d, now %d", base, now)
}

func TestParseBodyTruncatedPartErrors(t *testing.T) {
	raw := []byte("From: a@example.test\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/alternative; boundary=B\r\n\r\n" +
		"--B\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		"!!!not*valid*base64!!!\r\n--B--\r\n")
	var out Message
	if err := parseBody(raw, &out); err == nil {
		t.Fatalf("expected error for malformed part, got Text=%q", out.Text)
	}
}

func TestParseBodyOK(t *testing.T) {
	raw := multipartMessage("X", "s", time.Now(), "<p>hi</p>")
	var out Message
	if err := parseBody(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Text == "" || out.HTML == "" {
		t.Fatalf("got %+v", out)
	}
}
