package mail

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"golang.org/x/sync/errgroup"
)

type Summary struct {
	UID      uint32
	Account  string
	From     string // display name, or the address when there is no name
	FromAddr string // sender's address, e.g. for replies and To autofill
	Subject  string
	Date     time.Time
	Unread   bool // no \Seen flag; never changed by this app
	Flagged  bool // has the \Flagged flag (starred)

	// UIDValidity is the UIDVALIDITY of the folder the list came from. Pass
	// it back to the action functions (SetSeen, Move, ...) so they refuse to
	// act when the folder was renumbered. Zero means unknown.
	UIDValidity uint32
}

// connectTimeout bounds TCP connect for every dial. accountTimeout bounds the
// whole per-account work done by InboxAll (connect, TLS, login, fetch). They
// are variables so tests can shorten them.
var (
	connectTimeout = 20 * time.Second
	accountTimeout = 20 * time.Second
)

// defaultCallTimeout is the hard overall deadline of Inbox, Search, Open,
// Send and CheckSMTP: connect, TLS, login, commands and transfer together.
// callTimeout starts at that value; tests may shorten it.
const defaultCallTimeout = 30 * time.Second

var callTimeout = defaultCallTimeout

// dial connects with no overall deadline; only benchmarks and tests that
// drive a client by hand use it. Every exported call uses dialTimeout.
func dial(a Account) (*imapclient.Client, error) {
	return dialTimeout(a, 0)
}

// dialTCP opens the TCP connection of every IMAP dial. Tests replace it to
// map a made-up host name to a local server; it never changes TLS checks.
var dialTCP = func(addr string, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout}
	return d.Dial("tcp", addr)
}

// errTLSSetup marks a failure to secure the connection (implicit TLS
// handshake, or STARTTLS refused, unavailable or failed). The connection is
// closed before any credential is sent.
var errTLSSetup = errors.New("tls setup failed")

// dialTimeout connects with a TCP connect timeout. If total > 0 it also sets
// a deadline on the connection, so every later read and write fails once
// total has elapsed, even when the server accepts TCP and then goes silent.
//
// The connection is always encrypted: implicit TLS, or STARTTLS which is
// required (a server that does not offer it is an error, never a fallback to
// plaintext). Login is only ever sent after this returns, so PLAIN/LOGIN
// credentials never cross an unencrypted connection.
func dialTimeout(a Account, total time.Duration) (*imapclient.Client, error) {
	conn, err := dialTCP(a.Host, connectTimeout)
	if err != nil {
		return nil, err
	}
	if total > 0 {
		hard := time.Now().Add(total)
		conn.SetDeadline(hard)
		// imapclient resets read/write deadlines itself, so clamp them.
		conn = &hardDeadlineConn{Conn: conn, hard: hard}
	}
	opts := &imapclient.Options{TLSConfig: tlsConfig(a.Host)}
	if a.StartTLS {
		c, err := imapclient.NewStartTLS(conn, opts)
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("%w: %w", errTLSSetup, err)
		}
		return c, nil
	}
	tc := tls.Client(conn, opts.TLSConfig)
	if err := tc.Handshake(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("%w: %w", errTLSSetup, err)
	}
	return imapclient.New(tc, opts), nil
}

// hardDeadlineConn never lets a deadline be later than hard (or cleared).
type hardDeadlineConn struct {
	net.Conn
	hard time.Time
}

func (c *hardDeadlineConn) clamp(t time.Time) time.Time {
	if t.IsZero() || t.After(c.hard) {
		return c.hard
	}
	return t
}

func (c *hardDeadlineConn) SetDeadline(t time.Time) error {
	return c.Conn.SetDeadline(c.clamp(t))
}

func (c *hardDeadlineConn) SetReadDeadline(t time.Time) error {
	return c.Conn.SetReadDeadline(c.clamp(t))
}

func (c *hardDeadlineConn) SetWriteDeadline(t time.Time) error {
	return c.Conn.SetWriteDeadline(c.clamp(t))
}

func Inbox(a Account, n uint32, days int) ([]Summary, error) {
	return inbox(a, n, days, callTimeout)
}

func inbox(a Account, n uint32, days int, total time.Duration) ([]Summary, error) {
	return listIn(a, "INBOX", n, days, total)
}

// ListFolder returns the newest n messages of one folder (days > 0 limits it
// to that many days back, days <= 0 means no date limit). It never changes
// anything on the server.
func ListFolder(a Account, folder string, n uint32, days int) ([]Summary, error) {
	return listIn(a, folder, n, days, callTimeout)
}

func listIn(a Account, folder string, n uint32, days int, total time.Duration) ([]Summary, error) {
	c, err := dialTimeout(a, total)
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

	box, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return nil, fmt.Errorf("select: %w", err)
	}
	if box.NumMessages == 0 {
		return nil, nil
	}

	criteria := &imap.SearchCriteria{}
	if days > 0 {
		criteria.Since = time.Now().AddDate(0, 0, -days)
	}
	found, err := c.Search(criteria, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	out, err := summaries(c, found.AllSeqNums(), n)
	for i := range out {
		out[i].UIDValidity = box.UIDValidity
	}
	return out, err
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
			Unread:  !slices.Contains(m.Flags, imap.FlagSeen),
			Flagged: slices.Contains(m.Flags, imap.FlagFlagged),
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
	c, err := dialTimeout(a, callTimeout)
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
	out, err := summaries(c, found.AllSeqNums(), n)
	for i := range out {
		out[i].UIDValidity = box.UIDValidity
	}
	return out, err
}

// InboxAll fetches every account concurrently (at most 4 at a time), each
// bounded by accountTimeout. A failing or hung account does not hide the
// others: results of the good accounts are returned together with the errors
// of the bad ones, joined in account order.
func InboxAll(accts []Account, n uint32, days int) ([]Summary, error) {
	sums := make([][]Summary, len(accts))
	errs := make([]error, len(accts))

	var g errgroup.Group
	g.SetLimit(4)
	for i, a := range accts {
		g.Go(func() error {
			s, err := inbox(a, n, days, accountTimeout)
			if err != nil {
				errs[i] = fmt.Errorf("%s: %w", a.User, err)
				return nil
			}
			for j := range s {
				s[j].Account = a.User
			}
			sums[i] = s
			return nil
		})
	}
	g.Wait()

	var out []Summary
	for _, s := range sums {
		out = append(out, s...)
	}
	slices.SortStableFunc(out, func(a, b Summary) int {
		return b.Date.Compare(a.Date)
	})
	if len(out) > int(n) {
		out = out[:n]
	}
	return out, errors.Join(errs...)
}
