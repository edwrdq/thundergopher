package mail

import "testing"

// Uses the in-process IMAP server from perf_bench_test.go (same package), so
// no real mail server or network is involved.
func TestInboxFillsFromAndFromAddr(t *testing.T) {
	s := startServer(t, 3, 1)
	sums, err := Inbox(s.acct, 50, 14)
	if err != nil {
		t.Fatal(err)
	}
	if len(sums) != 3 {
		t.Fatalf("got %d summaries, want 3", len(sums))
	}
	for _, m := range sums {
		if m.FromAddr != "sender@example.test" {
			t.Errorf("UID %d: FromAddr = %q, want sender@example.test", m.UID, m.FromAddr)
		}
		if m.From == "" || m.From == m.FromAddr {
			t.Errorf("UID %d: From = %q, want the display name", m.UID, m.From)
		}
	}
}
