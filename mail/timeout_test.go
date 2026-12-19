package mail

import (
	"testing"
	"time"
)

// Each exported call must give up at the hard overall deadline when the
// server accepts TCP and then never says a word.
func TestCallsHonorHardDeadline(t *testing.T) {
	old := callTimeout
	callTimeout = 300 * time.Millisecond
	t.Cleanup(func() { callTimeout = old })

	addr := silentServer(t)
	for _, startTLS := range []bool{false, true} {
		a := Account{
			Host: addr, User: "u@example.test", Pass: "x", StartTLS: startTLS,
			SMTPHost: addr, SMTPStartTLS: startTLS, From: "u@example.test",
		}
		calls := map[string]func() error{
			"Inbox":     func() error { _, err := Inbox(a, 10, 7); return err },
			"Search":    func() error { _, err := Search(a, "x", 10); return err },
			"Open":      func() error { _, err := Open(a, 1); return err },
			"Send":      func() error { return Send(a, []string{"to@example.test"}, "s", "b") },
			"CheckSMTP": func() error { return CheckSMTP(a) },
		}
		for name, call := range calls {
			start := time.Now()
			err := call()
			el := time.Since(start)
			if err == nil {
				t.Errorf("%s (starttls=%v): expected error", name, startTLS)
			}
			if el > 2*time.Second {
				t.Errorf("%s (starttls=%v): took %v", name, startTLS, el)
			}
		}
	}
}
