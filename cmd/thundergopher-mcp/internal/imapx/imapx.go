// Package imapx is the MCP server's own small IMAP client: it lists, searches
// and reads INBOX without changing it, and appends drafts.
package imapx

import (
	"context"
	"crypto/tls"
	"errors"
	"mime"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
)

// MaxBodyBytes caps the bytes fetched of a message body.
const MaxBodyBytes = 1 << 20

var (
	ErrNotFound = errors.New("message not found")
	ErrNoDrafts = errors.New("no drafts mailbox")
	// ErrAppend means the upload had started, so the draft may exist.
	ErrAppend = errors.New("append failed")
)

// Account is what is needed to reach one mailbox.
type Account struct {
	Addr     string // host:port
	User     string
	Pass     string
	StartTLS bool // STARTTLS (true) or implicit TLS (false); never cleartext
}

// Summary is one line of a message list. The strings are raw mail data.
type Summary struct {
	UID      uint32
	FromName string
	FromAddr string
	Subject  string
	Date     time.Time
	Unread   bool
}

// Part is one text part of a message, still encoded.
type Part struct {
	Found    bool // the message has this part
	Body     []byte
	Encoding string
	Charset  string
	Cut      bool // the part is larger than MaxBodyBytes
}

// Message is one message with its text/plain and text/html parts.
type Message struct {
	Summary
	Plain, HTML Part
}

// Client is a logged-in connection bound to a context.
type Client struct {
	c    *imapclient.Client
	stop func() bool
}

func tlsConfig(addr string) *tls.Config {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	// Local bridges use self-signed certificates, and loopback traffic never
	// leaves the machine. Every other host is fully verified.
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return &tls.Config{InsecureSkipVerify: true}
	}
	return &tls.Config{ServerName: host}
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

// Dial connects and logs in. ctx must have a deadline: it bounds the whole
// life of the connection, which is also closed as soon as ctx ends.
func Dial(ctx context.Context, a Account) (*Client, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil, errors.New("context without deadline")
	}
	var d net.Dialer
	raw, err := d.DialContext(ctx, "tcp", a.Addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	fail := func(err error) (*Client, error) {
		stop()
		raw.Close()
		return nil, err
	}
	raw.SetDeadline(deadline)
	// imapclient resets deadlines itself, so clamp them.
	conn := &hardDeadlineConn{Conn: raw, hard: deadline}

	cfg := tlsConfig(a.Addr)
	opts := &imapclient.Options{
		TLSConfig:   cfg,
		WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader},
	}
	var c *imapclient.Client
	if a.StartTLS {
		c, err = imapclient.NewStartTLS(conn, opts)
		if err != nil {
			return fail(err)
		}
	} else {
		tc := tls.Client(conn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			return fail(err)
		}
		c = imapclient.New(tc, opts)
	}
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		c.Close()
		return fail(err)
	}
	return &Client{c: c, stop: stop}, nil
}

// Close logs out and closes the connection.
func (c *Client) Close() {
	c.c.Logout().Wait()
	c.c.Close()
	c.stop()
}

// examine opens INBOX read-only.
func (c *Client) examine() (*imap.SelectData, error) {
	return c.c.Select("INBOX", &imap.SelectOptions{ReadOnly: true}).Wait()
}

// List returns the newest n messages of INBOX.
func (c *Client) List(n int) ([]Summary, error) {
	box, err := c.examine()
	if err != nil {
		return nil, err
	}
	if box.NumMessages == 0 {
		return nil, nil
	}
	var seq imap.SeqSet
	first := uint32(1)
	if box.NumMessages > uint32(n) {
		first = box.NumMessages - uint32(n) + 1
	}
	seq.AddRange(first, box.NumMessages)
	return c.summaries(seq, n)
}

// Search returns the newest n messages of INBOX matching query.
func (c *Client) Search(query string, n int) ([]Summary, error) {
	box, err := c.examine()
	if err != nil {
		return nil, err
	}
	if box.NumMessages == 0 {
		return nil, nil
	}
	found, err := c.c.UIDSearch(&imap.SearchCriteria{Text: []string{query}}, nil).Wait()
	if err != nil {
		return nil, err
	}
	uids := found.AllUIDs()
	if len(uids) == 0 {
		return nil, nil
	}
	slices.Sort(uids)
	if len(uids) > n {
		uids = uids[len(uids)-n:]
	}
	return c.summaries(imap.UIDSetNum(uids...), n)
}

func (c *Client) summaries(set imap.NumSet, n int) ([]Summary, error) {
	msgs, err := c.c.Fetch(set, &imap.FetchOptions{Envelope: true, UID: true, Flags: true}).Collect()
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, summary(m))
	}
	slices.SortStableFunc(out, func(a, b Summary) int { return b.Date.Compare(a.Date) })
	if len(out) > n {
		out = out[:n]
	}
	return out, nil
}

func summary(m *imapclient.FetchMessageBuffer) Summary {
	s := Summary{UID: uint32(m.UID), Unread: !slices.Contains(m.Flags, imap.FlagSeen)}
	if e := m.Envelope; e != nil {
		s.Subject, s.Date = e.Subject, e.Date
		if len(e.From) > 0 {
			s.FromName, s.FromAddr = e.From[0].Name, e.From[0].Addr()
		}
	}
	return s
}

type textPart struct {
	path              []int
	encoding, charset string
	size              uint32
}

// findText returns the first text/plain and the first text/html leaf that are
// not attachments; either may be nil. It does not enter message/rfc822.
func findText(bs imap.BodyStructure) (plain, rich *textPart) {
	var walk func(bs imap.BodyStructure, path []int)
	walk = func(bs imap.BodyStructure, path []int) {
		switch p := bs.(type) {
		case *imap.BodyStructureMultiPart:
			for i, child := range p.Children {
				walk(child, append(slices.Clone(path), i+1))
			}
		case *imap.BodyStructureSinglePart:
			if d := p.Disposition(); d != nil && strings.EqualFold(d.Value, "attachment") {
				return
			}
			if len(path) == 0 {
				path = []int{1} // a non-multipart message is part 1
			}
			tp := &textPart{path: path, encoding: p.Encoding, charset: p.Params["charset"], size: p.Size}
			switch strings.ToLower(p.MediaType()) {
			case "text/plain":
				if plain == nil {
					plain = tp
				}
			case "text/html":
				if rich == nil {
					rich = tp
				}
			}
		}
	}
	walk(bs, nil)
	return plain, rich
}

// Read returns one INBOX message without marking it read.
func (c *Client) Read(uid uint32) (*Message, error) {
	if uid == 0 { // 0 would mean "the last message" in a UID set
		return nil, ErrNotFound
	}
	if _, err := c.examine(); err != nil {
		return nil, err
	}
	set := imap.UIDSetNum(imap.UID(uid))
	msgs, err := c.c.Fetch(set, &imap.FetchOptions{
		Envelope:      true,
		UID:           true,
		Flags:         true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
	}).Collect()
	if err != nil {
		return nil, err
	}
	if len(msgs) == 0 || uint32(msgs[0].UID) != uid {
		return nil, ErrNotFound
	}
	out := &Message{Summary: summary(msgs[0])}
	plain, rich := findText(msgs[0].BodyStructure)
	type wanted struct {
		from    *textPart
		to      *Part
		section *imap.FetchItemBodySection
	}
	var want []wanted
	var sections []*imap.FetchItemBodySection
	for _, w := range []wanted{{from: plain, to: &out.Plain}, {from: rich, to: &out.HTML}} {
		if w.from == nil {
			continue
		}
		w.section = &imap.FetchItemBodySection{
			Part:    w.from.path,
			Peek:    true,
			Partial: &imap.SectionPartial{Size: MaxBodyBytes},
		}
		want = append(want, w)
		sections = append(sections, w.section)
	}
	if len(want) == 0 {
		return out, nil
	}
	bodies, err := c.c.Fetch(set, &imap.FetchOptions{UID: true, BodySection: sections}).Collect()
	if err != nil {
		return nil, err
	}
	if len(bodies) == 0 {
		return nil, ErrNotFound
	}
	for _, w := range want {
		raw := bodies[0].FindBodySection(w.section)
		*w.to = Part{
			Found:    true,
			Body:     raw[:min(len(raw), MaxBodyBytes)],
			Encoding: w.from.encoding,
			Charset:  w.from.charset,
			Cut:      w.from.size > MaxBodyBytes || len(raw) > MaxBodyBytes,
		}
	}
	return out, nil
}

// gmailDrafts are the names accepted when no mailbox carries \Drafts. They
// are unambiguous. After them the only other fallback is a mailbox named
// exactly "Drafts" (any case), see plainDrafts. Nothing else is ever guessed:
// a wrong guess would put an agent's draft in a folder the user did not mean.
var gmailDrafts = []string{"[Gmail]/Drafts", "[Google Mail]/Drafts"}

// plainDrafts is the one generic name accepted as a last resort.
const plainDrafts = "Drafts"

// pickDrafts chooses the drafts mailbox from a LIST result: the mailbox marked
// \Drafts (RFC 6154) first, else a Gmail-style name, else a mailbox named
// exactly "Drafts" (case-insensitive, the whole name: "Old Drafts" and
// "Drafts/Old" do not count). Unselectable mailboxes are never chosen.
func pickDrafts(boxes []*imap.ListData) (string, bool) {
	usable := func(b *imap.ListData) bool {
		return !slices.Contains(b.Attrs, imap.MailboxAttrNoSelect) &&
			!slices.Contains(b.Attrs, imap.MailboxAttrNonExistent)
	}
	for _, b := range boxes {
		if slices.Contains(b.Attrs, imap.MailboxAttrDrafts) && usable(b) {
			return b.Mailbox, true
		}
	}
	for _, want := range gmailDrafts {
		for _, b := range boxes {
			if strings.EqualFold(b.Mailbox, want) && usable(b) {
				return b.Mailbox, true
			}
		}
	}
	for _, b := range boxes {
		if strings.EqualFold(b.Mailbox, plainDrafts) && usable(b) {
			return b.Mailbox, true
		}
	}
	return "", false
}

// draftsMailbox finds the drafts mailbox by SPECIAL-USE attribute, with a
// fallback to Gmail-style names.
func (c *Client) draftsMailbox() (string, error) {
	var opts *imap.ListOptions
	caps := c.c.Caps()
	if caps.Has(imap.CapSpecialUse) && caps.Has(imap.CapListExtended) {
		opts = &imap.ListOptions{ReturnSpecialUse: true}
	}
	boxes, err := c.c.List("", "*", opts).Collect()
	if err != nil {
		return "", err
	}
	if name, ok := pickDrafts(boxes); ok {
		return name, nil
	}
	return "", ErrNoDrafts
}

// AppendDraft stores msg in the drafts mailbox with the \Draft flag.
func (c *Client) AppendDraft(msg []byte) error {
	box, err := c.draftsMailbox()
	if err != nil {
		return err
	}
	cmd := c.c.Append(box, int64(len(msg)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagDraft}})
	_, werr := cmd.Write(msg)
	cerr := cmd.Close()
	_, err = cmd.Wait()
	if errors.Join(werr, cerr, err) != nil {
		return ErrAppend
	}
	return nil
}
