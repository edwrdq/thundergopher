package mail

import (
	"testing"

	"github.com/emersion/go-imap/v2"
)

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

// Marks one message \Seen through a separate connection, then checks that
// Inbox reports Unread correctly and that Open (BODY.PEEK) leaves an unread
// message unread.
func TestInboxUnreadAndOpenKeepsUnread(t *testing.T) {
	s := startServer(t, 3, 1)

	c, err := dial(s.acct)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login(s.acct.User, s.acct.Pass).Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		t.Fatal(err)
	}
	var seq imap.SeqSet
	seq.AddNum(1)
	store := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagSeen}, Silent: true}
	if err := c.Store(seq, store, nil).Close(); err != nil {
		t.Fatal(err)
	}
	c.Logout().Wait()
	c.Close()

	unread := func() map[uint32]bool {
		sums, err := Inbox(s.acct, 50, 14)
		if err != nil {
			t.Fatal(err)
		}
		m := map[uint32]bool{}
		for _, x := range sums {
			m[x.UID] = x.Unread
		}
		return m
	}

	before := unread()
	if len(before) != 3 {
		t.Fatalf("got %d summaries, want 3", len(before))
	}
	if before[1] {
		t.Errorf("UID 1 was marked \\Seen but Unread = true")
	}
	if !before[2] || !before[3] {
		t.Errorf("UIDs 2 and 3 should be unread: %v", before)
	}

	if _, err := Open(s.acct, 2); err != nil {
		t.Fatal(err)
	}
	if after := unread(); !after[2] {
		t.Errorf("Open marked UID 2 as read; it must use BODY.PEEK")
	}
}

func TestInboxReturnsNewestNSortedDescending(t *testing.T) {
	const total, n = 60, 7
	s := startServer(t, total, 1)
	sums, err := Inbox(s.acct, n, 14)
	if err != nil {
		t.Fatal(err)
	}
	if len(sums) != n {
		t.Fatalf("got %d summaries, want %d", len(sums), n)
	}
	// The fixture appends in arrival order, so UID total is the newest.
	for i, m := range sums {
		if want := uint32(total - i); m.UID != want {
			t.Errorf("sums[%d].UID = %d, want %d", i, m.UID, want)
		}
		if i > 0 && m.Date.After(sums[i-1].Date) {
			t.Errorf("sums[%d] is newer than sums[%d]", i, i-1)
		}
	}

	found, err := Search(s.acct, "Newsletter", n)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != n || found[0].UID != total {
		t.Fatalf("Search: got %d results, first UID %v", len(found), found)
	}
}
