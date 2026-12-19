package mail

import (
	"bytes"
	"fmt"
	"io"
	"time"

	"github.com/emersion/go-imap/v2"
	_ "github.com/emersion/go-message/charset"
	gomail "github.com/emersion/go-message/mail"
	"github.com/microcosm-cc/bluemonday"
)

var htmlPolicy = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowStyling()
	p.AllowDataURIImages()
	p.AllowUnsafe(true)
	p.AllowElements("style")
	return p
}()

type Message struct {
	From     string
	FromAddr string
	Subject  string
	Date     time.Time
	HTML     string
	Text     string
}

func Open(a Account, uid uint32) (*Message, error) {
	c, err := dialTimeout(a, callTimeout)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	defer c.Close()
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	defer func() { c.Logout().Wait() }()

	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		return nil, fmt.Errorf("select: %w", err)
	}

	section := &imap.FetchItemBodySection{Peek: true}
	msgs, err := c.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{
		Envelope:    true,
		BodySection: []*imap.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	if len(msgs) == 0 {
		return nil, fmt.Errorf("message %d not found", uid)
	}
	m := msgs[0]

	out := &Message{}
	if m.Envelope != nil {
		out.Subject, out.Date = m.Envelope.Subject, m.Envelope.Date
		if len(m.Envelope.From) > 0 {
			f := m.Envelope.From[0]
			out.From, out.FromAddr = f.Name, f.Addr()
		}
	}

	if err := parseBody(m.FindBodySection(section), out); err != nil {
		return nil, err
	}
	return out, nil
}

// parseBody fills out.HTML and out.Text from a raw RFC 5322 message.
func parseBody(raw []byte, out *Message) error {
	mr, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("part: %w", err)
		}
		if h, ok := p.Header.(*gomail.InlineHeader); ok {
			ct, _, _ := h.ContentType()
			b, err := io.ReadAll(p.Body)
			if err != nil {
				return fmt.Errorf("reading part: %w", err)
			}
			switch ct {
			case "text/html":
				out.HTML = htmlPolicy.Sanitize(string(b))
			case "text/plain":
				out.Text = string(b)
			}
		}
	}
	return nil
}
