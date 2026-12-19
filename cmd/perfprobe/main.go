// perfprobe measures wall-clock timings of the read-only IMAP operations
// (Inbox, Open, Search) against the first configured account. It never sends
// mail and prints only operation names, timings and error counts: no
// credentials, addresses, UIDs or message content.
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

// measure runs fn n times and prints min/median/max. It reports whether at
// least one call succeeded.
func measure(name string, n int, fn func() error) bool {
	var samples []time.Duration
	errs := 0
	for i := 0; i < n; i++ {
		start := time.Now()
		err := fn()
		d := time.Since(start)
		if err != nil {
			errs++
			continue
		}
		samples = append(samples, d)
	}
	if len(samples) > 0 {
		slices.Sort(samples)
		var med time.Duration
		if m := len(samples); m%2 == 1 {
			med = samples[m/2]
		} else {
			med = (samples[m/2-1] + samples[m/2]) / 2
		}
		r := func(d time.Duration) time.Duration { return d.Round(time.Millisecond) }
		fmt.Printf("%-7s n=%d min=%v median=%v max=%v", name, len(samples), r(samples[0]), r(med), r(samples[len(samples)-1]))
	} else {
		fmt.Printf("%-7s n=0", name)
	}
	if errs > 0 {
		fmt.Printf(" errors=%d", errs)
	}
	fmt.Println()
	return len(samples) > 0
}

func run(n int) int {
	c, err := config.Load()
	if err != nil || len(c.Accounts) == 0 {
		fmt.Println("failed: no usable config")
		return 1
	}
	ca := c.Accounts[0]
	pw, err := config.Password(ca.Email)
	if err != nil {
		fmt.Println("failed: password lookup")
		return 1
	}
	a := mail.Account{
		Host:     net.JoinHostPort(ca.IMAPHost, strconv.Itoa(ca.IMAPPort)),
		User:     ca.Email,
		Pass:     pw,
		From:     ca.Email,
		StartTLS: ca.IMAPStartTLS,
	}

	// Find the newest UID once, outside of timing.
	var uid uint32
	haveUID := false
	for _, days := range []int{14, 3650} {
		s, err := mail.Inbox(a, 50, days)
		if err == nil && len(s) > 0 {
			uid, haveUID = s[0].UID, true
			break
		}
	}

	ok := true
	ok = measure("inbox", n, func() error {
		_, err := mail.Inbox(a, 50, 14)
		return err
	}) && ok
	if haveUID {
		ok = measure("open", n, func() error {
			_, err := mail.Open(a, uid)
			return err
		}) && ok
	} else {
		fmt.Println("open: skipped (no messages)")
	}
	ok = measure("search", n, func() error {
		_, err := mail.Search(a, "a", 50)
		return err
	}) && ok
	if !ok {
		return 1
	}
	return 0
}

func main() {
	n := flag.Int("n", 10, "number of runs per operation")
	flag.Parse()
	if *n < 1 {
		*n = 1
	}
	os.Exit(run(*n))
}
