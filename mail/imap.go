package mail

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

type Summary struct {
	UID      uint32
	Account  string
	From     string // display name, or the address when there is no name
	FromAddr string // sender's address, e.g. for replies and To autofill
	Subject  string
	Date     time.Time
	Unread   bool // no \Seen flag; never changed by this app
}

func dial(a Account) (*imapclient.Client, error) {
	opts := &imapclient.Options{}
	opts.TLSConfig = tlsConfig(a.Host)
	if a.StartTLS {
		return imapclient.DialStartTLS(a.Host, opts)
	}
	return imapclient.DialTLS(a.Host, opts)
}

func Inbox(a Account, n uint32, days int) ([]Summary, error) {
	c, err := dial(a)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	defer c.Close()

	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	defer func() {
		c.Logout().Wait()
	}()

	box, err := c.Select("INBOX", nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("select inbox: %w", err)
	}
	if box.NumMessages == 0 {
		return nil, nil
	}

	criteria := &imap.SearchCriteria{
		Since: time.Now().AddDate(0, 0, -days),
	}
	found, err := c.Search(criteria, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return summaries(c, found.AllSeqNums(), n)
}

func summaries(c *imapclient.Client, nums []uint32, n uint32) ([]Summary, error) {
	if len(nums) == 0 {
		return nil, nil
	}

	// SEARCH returns ascending sequence numbers and higher means newer, so
	// only the last n can be among the newest n. Fetch envelopes for those.
	if n > 0 && len(nums) > int(n) {
		nums = nums[len(nums)-int(n):]
	}

	var seq imap.SeqSet
	seq.AddNum(nums...)
	msgs, err := c.Fetch(seq, &imap.FetchOptions{Envelope: true, UID: true, Flags: true}).Collect()
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}

	var out []Summary
	for _, m := range msgs {
		if m.Envelope == nil {
			continue
		}
		s := Summary{
			UID:     uint32(m.UID),
			Subject: m.Envelope.Subject,
			Date:    m.Envelope.Date,
			// slices.Contains reports whether the flag list has \Seen.
			Unread: !slices.Contains(m.Flags, imap.FlagSeen),
		}
		if len(m.Envelope.From) > 0 {
			f := m.Envelope.From[0]
			s.FromAddr = f.Addr()
			s.From = f.Name
			if s.From == "" {
				s.From = s.FromAddr
			}
		}
		out = append(out, s)
	}

	slices.SortFunc(out, func(a, b Summary) int {
		return b.Date.Compare(a.Date)
	})
	if len(out) > int(n) {
		out = out[:n]
	}
	return out, nil

}

func Search(a Account, query string, n uint32) ([]Summary, error) {
	c, err := dial(a)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	defer c.Close()

	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	defer func() {
		c.Logout().Wait()
	}()

	box, err := c.Select("INBOX", nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("select inbox: %w", err)
	}
	if box.NumMessages == 0 {
		return nil, nil
	}

	criteria := &imap.SearchCriteria{Text: []string{query}}
	found, err := c.Search(criteria, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return summaries(c, found.AllSeqNums(), n)
}

type inboxResult struct {
	summaries []Summary
	err       error
}

func InboxAll(accts []Account, n uint32, days int) ([]Summary, error) {
	results := make(chan inboxResult, len(accts))
	for _, a := range accts {
		go func() {
			s, err := Inbox(a, n, days)
			if err != nil {
				err = fmt.Errorf("%s: %w", a.User, err)
			} else {
				for i := range s {
					s[i].Account = a.User
				}
			}
			results <- inboxResult{s, err}
		}()
	}

	var out []Summary
	var errs []error
	for range accts {
		r := <-results
		if r.err != nil {
			errs = append(errs, r.err)
			continue
		}
		out = append(out, r.summaries...)
	}

	slices.SortFunc(out, func(a, b Summary) int {
		return b.Date.Compare(a.Date)
	})
	if len(out) > int(n) {
		out = out[:n]
	}
	return out, errors.Join(errs...)
}
