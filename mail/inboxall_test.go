package mail

import (
	"net"
	"strings"
	"testing"
	"time"
)

// closedAddr returns a loopback address nothing listens on.
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

func badAcct(t *testing.T, user string) Account {
	return Account{Host: closedAddr(t), User: user, Pass: "x"}
}

func TestInboxAllPartialResultsOnUnreachableAccount(t *testing.T) {
	good := startServer(t, 5, 1).acct
	bad := badAcct(t, "bad@example.test")

	out, err := InboxAll([]Account{bad, good}, 50, 14)
	if len(out) != 5 {
		t.Fatalf("got %d summaries, want 5", len(out))
	}
	for _, s := range out {
		if s.Account != good.User {
			t.Errorf("Account = %q, want %q", s.Account, good.User)
		}
	}
	if err == nil || !strings.Contains(err.Error(), "bad@example.test") {
		t.Fatalf("error should mention the bad account, got %v", err)
	}
	if strings.Contains(err.Error(), good.User) {
		t.Errorf("error should not mention the good account: %v", err)
	}
}

func TestInboxAllHungAccountTimesOut(t *testing.T) {
	old := accountTimeout
	accountTimeout = 300 * time.Millisecond
	t.Cleanup(func() { accountTimeout = old })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var held []net.Conn
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			held = append(held, c) // accept, never write
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		<-done
		for _, c := range held {
			c.Close()
		}
	})

	good := startServer(t, 4, 1).acct
	hung := Account{Host: ln.Addr().String(), User: "hung@example.test", Pass: "x"}

	start := time.Now()
	out, err := InboxAll([]Account{hung, good}, 50, 14)
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("InboxAll took %v", el)
	}
	if len(out) != 4 {
		t.Fatalf("got %d summaries, want 4", len(out))
	}
	if err == nil || !strings.Contains(err.Error(), "hung@example.test") {
		t.Fatalf("error should mention the hung account, got %v", err)
	}
}

func TestInboxAllErrorOrderIsDeterministic(t *testing.T) {
	accts := []Account{
		badAcct(t, "a1@example.test"),
		badAcct(t, "a2@example.test"),
		badAcct(t, "a3@example.test"),
	}
	for i := 0; i < 20; i++ {
		_, err := InboxAll(accts, 50, 14)
		if err == nil {
			t.Fatal("expected error")
		}
		msg := err.Error()
		i1, i2, i3 := strings.Index(msg, "a1@"), strings.Index(msg, "a2@"), strings.Index(msg, "a3@")
		if i1 < 0 || !(i1 < i2 && i2 < i3) {
			t.Fatalf("errors not in account order: %q", msg)
		}
	}
}
