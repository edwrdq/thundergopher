package mail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/quotedprintable"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message"
	"github.com/emersion/go-message/charset"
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
	// RawHTML is the decoded text/html part before any sanitizing, for a
	// renderer that applies its own policy (the native app's browser page).
	// It is hostile input. It is never serialized, so the Wails frontend
	// cannot receive it.
	RawHTML string `json:"-"`
	// lazyHTML leaves HTML empty; see OpenUnsanitized.
	lazyHTML bool

	// UIDValidity is the UIDVALIDITY of the folder the message was read from;
	// pass it to the action functions (SetSeen, Move, SaveAttachment, ...).
	UIDValidity uint32
	// Attachments lists the attachment parts, taken from the body structure
	// only: no attachment bytes were fetched to build it.
	Attachments []Attachment

	// Threading and recipient headers, read side only (they are what a reply
	// or forward needs). Addresses are "Name <addr>", or the bare address
	// when the name is empty or would break a comma separated list.
	MessageID  string
	InReplyTo  string
	References []string
	To, Cc     []string
	ReplyTo    []string
}

// SanitizedHTML returns HTML, or the same thing made from RawHTML when the
// message came from OpenUnsanitized. It is made anew on every call.
func (m *Message) SanitizedHTML() string {
	if m.HTML != "" || m.RawHTML == "" {
		return m.HTML
	}
	return htmlPolicy.Sanitize(m.RawHTML)
}

// setHTML stores a decoded text/html part.
func (m *Message) setHTML(raw string) {
	m.HTML, m.RawHTML = "", raw
	if !m.lazyHTML {
		m.HTML = htmlPolicy.Sanitize(raw)
	}
}

// envAddrs formats envelope addresses for Message.To and friends.
func envAddrs(in []imap.Address) []string {
	var out []string
	for _, a := range in {
		addr := a.Addr()
		if addr == "" || strings.ContainsAny(addr, "\r\n") {
			continue
		}
		name := strings.TrimSpace(a.Name)
		if name == "" || strings.ContainsAny(name, ",;\"<>\r\n") {
			out = append(out, addr)
			continue
		}
		out = append(out, name+" <"+addr+">")
	}
	return out
}

// bracketID returns id as "<id>": the envelope parser drops the brackets.
func bracketID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" || strings.HasPrefix(id, "<") {
		return id
	}
	return "<" + id + ">"
}

// parseReferences reads the ids out of a "References: <a> <b>" header block
// (folded lines included).
func parseReferences(hdr []byte) []string {
	s := string(hdr)
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[i+1:]
	}
	return strings.Fields(s)
}

// Open reads one message of INBOX. It never sets \Seen.
func Open(a Account, uid uint32) (*Message, error) {
	return OpenIn(a, "INBOX", uid)
}

// OpenIn reads one message of the given folder. It never sets \Seen (every
// fetch is a PEEK); marking it read is a separate, explicit SetSeen.
func OpenIn(a Account, folder string, uid uint32) (*Message, error) {
	return openIn(a, folder, uid, false)
}

// OpenUnsanitized is OpenIn for a caller that seldom needs the sanitized HTML,
// which takes longer to make than anything else here: HTML stays empty and
// SanitizedHTML makes it on demand. Everything else is as OpenIn returns it.
func OpenUnsanitized(a Account, folder string, uid uint32) (*Message, error) {
	return openIn(a, folder, uid, true)
}

func openIn(a Account, folder string, uid uint32, lazyHTML bool) (*Message, error) {
	c, err := dialTimeout(a, callTimeout)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	defer c.Close()
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	defer func() { c.Logout().Wait() }()

	box, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return nil, fmt.Errorf("select: %w", err)
	}

	// Step 1: envelope and structure only, no body bytes.
	uidSet := imap.UIDSetNum(imap.UID(uid))
	refSec := &imap.FetchItemBodySection{
		Specifier: imap.PartSpecifierHeader, HeaderFields: []string{"References"}, Peek: true,
	}
	msgs, err := c.Fetch(uidSet, &imap.FetchOptions{
		Envelope:      true,
		UID:           true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
		BodySection:   []*imap.FetchItemBodySection{refSec},
	}).Collect()
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	if len(msgs) == 0 {
		return nil, fmt.Errorf("message %d not found", uid)
	}
	m := msgs[0]

	out := &Message{UIDValidity: box.UIDValidity, lazyHTML: lazyHTML}
	h0, p0 := findTextParts(m.BodyStructure)
	out.Attachments = listAttachments(m.BodyStructure, h0, p0)
	if m.Envelope != nil {
		out.Subject, out.Date = m.Envelope.Subject, m.Envelope.Date
		if len(m.Envelope.From) > 0 {
			f := m.Envelope.From[0]
			out.From, out.FromAddr = f.Name, f.Addr()
		}
		out.MessageID = bracketID(m.Envelope.MessageID)
		if len(m.Envelope.InReplyTo) > 0 {
			out.InReplyTo = bracketID(m.Envelope.InReplyTo[0])
		}
		out.To, out.Cc, out.ReplyTo = envAddrs(m.Envelope.To), envAddrs(m.Envelope.Cc), envAddrs(m.Envelope.ReplyTo)
		out.References = parseReferences(m.FindBodySection(refSec))
	}

	// Step 2: fetch only the text parts. A structure with no usable text
	// part, or any fetch/decode problem, falls back to a capped fetch of the
	// whole message.
	if h, p := findTextParts(m.BodyStructure); h != nil || p != nil {
		if err := fetchTextParts(c, uidSet, h, p, out); err == nil {
			return out, nil
		}
		out.HTML, out.RawHTML, out.Text = "", "", ""
	}
	if err := fetchCapped(c, uidSet, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Inline cid: images: they never rendered and still do not. Only text/html and
// text/plain parts are read, image parts of a multipart/related are never
// extracted or rewritten to data: URIs, and bluemonday strips the src of an
// <img> whose scheme is not http/https (cid: included), leaving <img alt=..>.
// Open keeps exactly that behavior (see TestOpenCidImagesAreDropped).

// maxFallbackBytes caps the whole-message fallback fetch.
const maxFallbackBytes = 1 << 20

// fetchCapped fetches BODY.PEEK[]<0.maxFallbackBytes> and parses it with
// parseBody. A capped fetch can cut the message off, and parseBody then fails
// on the part that was cut, though it keeps the parts it finished before
// that. Decision: when the reply reached the cap and at least one text part
// was parsed, return that partial result; otherwise return parseBody's error.
func fetchCapped(c *imapclient.Client, uidSet imap.UIDSet, out *Message) error {
	section := &imap.FetchItemBodySection{
		Peek:    true,
		Partial: &imap.SectionPartial{Offset: 0, Size: maxFallbackBytes},
	}
	msgs, err := c.Fetch(uidSet, &imap.FetchOptions{
		UID:         true,
		BodySection: []*imap.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		return fmt.Errorf("fetch: %w", err)
	}
	if len(msgs) == 0 {
		return errors.New("message not found")
	}
	raw := msgs[0].FindBodySection(section)
	if err := parseBody(raw, out); err != nil {
		if len(raw) >= maxFallbackBytes && (out.Text != "" || out.SanitizedHTML() != "") {
			return nil
		}
		return err
	}
	return nil
}

// textPart is a text/html or text/plain leaf of the body structure.
type textPart struct {
	path     []int
	encoding string // Content-Transfer-Encoding
	charset  string
}

// findTextParts walks the body structure and returns the first text/html and
// the first text/plain leaf that is not an attachment, descending into every
// multipart (mixed, alternative, related, ...) but not into message/rfc822.
func findTextParts(bs imap.BodyStructure) (htmlPart, plainPart *textPart) {
	var walk func(bs imap.BodyStructure, path []int)
	walk = func(bs imap.BodyStructure, path []int) {
		switch p := bs.(type) {
		case *imap.BodyStructureMultiPart:
			for i, ch := range p.Children {
				walk(ch, append(slices.Clone(path), i+1))
			}
		case *imap.BodyStructureSinglePart:
			if d := p.Disposition(); d != nil && strings.EqualFold(d.Value, "attachment") {
				return
			}
			tp := &textPart{path: path, encoding: strings.ToLower(p.Encoding), charset: p.Params["charset"]}
			switch p.MediaType() {
			case "text/html":
				if htmlPart == nil {
					htmlPart = tp
				}
			case "text/plain":
				if plainPart == nil {
					plainPart = tp
				}
			}
		}
	}
	switch p := bs.(type) {
	case *imap.BodyStructureMultiPart:
		walk(p, nil)
	case *imap.BodyStructureSinglePart:
		// A non-multipart message is addressed as part 1.
		walk(p, []int{1})
	}
	return htmlPart, plainPart
}

// fetchTextParts fetches BODY.PEEK[part] for the chosen parts in one FETCH
// and decodes them into out.
func fetchTextParts(c *imapclient.Client, uidSet imap.UIDSet, htmlPart, plainPart *textPart, out *Message) error {
	var parts []*textPart
	var secs []*imap.FetchItemBodySection
	secOf := map[*textPart]*imap.FetchItemBodySection{}
	for _, tp := range []*textPart{htmlPart, plainPart} {
		if tp == nil {
			continue
		}
		sec := &imap.FetchItemBodySection{Specifier: imap.PartSpecifierNone, Part: tp.path, Peek: true}
		parts = append(parts, tp)
		secs = append(secs, sec)
		secOf[tp] = sec
	}
	msgs, err := c.Fetch(uidSet, &imap.FetchOptions{UID: true, BodySection: secs}).Collect()
	if err != nil {
		return fmt.Errorf("fetch: %w", err)
	}
	if len(msgs) == 0 {
		return errors.New("message not found")
	}
	for _, tp := range parts {
		text, err := decodePart(msgs[0].FindBodySection(secOf[tp]), tp)
		if err != nil {
			return err
		}
		if tp == htmlPart {
			out.setHTML(text)
		} else {
			out.Text = text
		}
	}
	return nil
}

// decodePart undoes the transfer encoding and converts the charset to UTF-8.
func decodePart(raw []byte, tp *textPart) (string, error) {
	var r io.Reader = bytes.NewReader(raw)
	switch tp.encoding {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		r = quotedprintable.NewReader(r)
	case "", "7bit", "8bit", "binary":
	default:
		return "", fmt.Errorf("unsupported transfer encoding %q", tp.encoding)
	}
	switch strings.ToLower(tp.charset) {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
	default:
		// Unknown or unsupported charsets never fail the message; see
		// fallbackText.
		raw, err := io.ReadAll(r)
		if err != nil {
			return "", fmt.Errorf("decoding part: %w", err)
		}
		cr, err := charset.Reader(tp.charset, bytes.NewReader(raw))
		if err != nil {
			return fallbackText(raw), nil
		}
		r = cr
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return "", fmt.Errorf("decoding part: %w", err)
	}
	return string(b), nil
}

// fallbackText turns bytes of an unknown charset into text: valid UTF-8 is
// kept as is, anything else is read as windows-1252.
func fallbackText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	cr, err := charset.Reader("windows-1252", bytes.NewReader(b))
	if err != nil {
		return strings.ToValidUTF8(string(b), "\uFFFD")
	}
	out, err := io.ReadAll(cr)
	if err != nil {
		return strings.ToValidUTF8(string(b), "\uFFFD")
	}
	return string(out)
}

// parseBody fills out.HTML, out.RawHTML and out.Text from a raw RFC 5322 message.
func parseBody(raw []byte, out *Message) error {
	mr, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil && !message.IsUnknownCharset(err) {
		return fmt.Errorf("parse: %w", err)
	}
	// A single-part message reports its unknown charset here, not from NextPart.
	topUnknown := err != nil
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		unknownCS := topUnknown || (err != nil && message.IsUnknownCharset(err))
		if err != nil && !message.IsUnknownCharset(err) {
			return fmt.Errorf("part: %w", err)
		}
		if h, ok := p.Header.(*gomail.InlineHeader); ok {
			ct, _, _ := h.ContentType()
			b, err := io.ReadAll(p.Body)
			if err != nil {
				return fmt.Errorf("reading part: %w", err)
			}
			text := string(b)
			if unknownCS {
				// The body is transfer-decoded but still in its own charset.
				text = fallbackText(b)
			}
			switch ct {
			case "text/html":
				out.setHTML(text)
			case "text/plain":
				out.Text = text
			}
		}
	}
	return nil
}
