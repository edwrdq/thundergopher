package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

const (
	smtpDialTimeout       = 15 * time.Second
	smtpCommandTimeout    = 30 * time.Second
	smtpSubmissionTimeout = 2 * time.Minute
)

// smtpConnect dials, secures (STARTTLS or implicit TLS) and authenticates.
// The caller must Close the returned client.
func smtpConnect(a Account) (*smtp.Client, error) {
	if a.SMTPHost == "" {
		return nil, errors.New("smtp is not configured for this account")
	}
	cfg := tlsConfig(a.SMTPHost)
	// dialTCP is the same seam IMAP uses; it only opens the TCP connection and
	// never changes any TLS check.
	raw, err := dialTCP(a.SMTPHost, smtpDialTimeout)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", a.SMTPHost, err)
	}
	// Hard overall deadline for the whole connection. go-smtp resets the
	// deadline per command, so clamp every later SetDeadline to it.
	hard := time.Now().Add(callTimeout)
	raw.SetDeadline(hard)
	var conn net.Conn = &hardDeadlineConn{Conn: raw, hard: hard}

	var c *smtp.Client
	if a.SMTPStartTLS {
		c, err = smtp.NewClientStartTLS(conn, cfg)
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("starttls with %s: %w", a.SMTPHost, err)
		}
	} else {
		tc := tls.Client(conn, cfg)
		if err := tc.Handshake(); err != nil {
			conn.Close()
			return nil, fmt.Errorf("connecting to %s: %w", a.SMTPHost, err)
		}
		c = smtp.NewClient(tc)
	}
	c.CommandTimeout = smtpCommandTimeout
	c.SubmissionTimeout = smtpSubmissionTimeout

	if err := c.Auth(sasl.NewPlainClient("", a.User, a.Pass)); err != nil {
		c.Close()
		return nil, fmt.Errorf("smtp login: %w", err)
	}
	return c, nil
}

// CheckSMTP connects, authenticates and quits without sending anything.
func CheckSMTP(a Account) error {
	c, err := smtpConnect(a)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Quit(); err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}
	return nil
}

// Send delivers one plain-text message from a.From to the given recipients.
func Send(a Account, to []string, subject, body string) error {
	return SendCc(a, to, nil, subject, body)
}

// SendCc is Send with Cc recipients.
func SendCc(a Account, to, cc []string, subject, body string) error {
	_, err := SendMsg(a, Outgoing{To: to, Cc: cc, Subject: subject, Body: body})
	return err
}

// Outgoing is one message to deliver. To, Cc and Bcc hold bare or
// "Name <addr>" addresses.
//
// Bcc recipients get an RCPT TO in the SMTP envelope and nothing else: the
// message sent over the wire has no Bcc header, so no recipient can see them.
type Outgoing struct {
	To, Cc, Bcc []string
	Subject     string
	Body        string
	// InReplyTo and References thread a reply or forward. Message-IDs, with or
	// without the angle brackets.
	InReplyTo  string
	References []string
}

// SentCopy is what was delivered, for the caller to file in a Sent folder.
type SentCopy struct {
	MessageID string
	// Raw is the delivered message plus, when there were Bcc recipients, a Bcc
	// header. It is for the sender's own Sent folder only; it was never put on
	// the wire.
	Raw []byte
}

// SendMsg delivers o from a.From. See Outgoing for the Bcc rule.
func SendMsg(a Account, o Outgoing) (SentCopy, error) {
	if a.SMTPHost == "" {
		return SentCopy{}, errors.New("smtp is not configured for this account")
	}
	p, err := validateOutgoing(a.From, o)
	if err != nil {
		return SentCopy{}, err
	}
	id, err := messageID(p.from)
	if err != nil {
		return SentCopy{}, fmt.Errorf("message id: %w", err)
	}
	date := time.Now()
	wire, err := render(p, id, date, false)
	if err != nil {
		return SentCopy{}, err
	}
	copyRaw := wire
	if len(p.bcc) > 0 {
		if copyRaw, err = render(p, id, date, true); err != nil {
			return SentCopy{}, err
		}
	}

	c, err := smtpConnect(a)
	if err != nil {
		return SentCopy{}, err
	}
	defer c.Close()

	if err := c.SendMail(p.from.Address, p.envelope(), bytes.NewReader(wire)); err != nil {
		return SentCopy{}, fmt.Errorf("sending: %w", err)
	}
	// The server already accepted the message; QUIT is best effort.
	_ = c.Quit()
	return SentCopy{MessageID: id, Raw: copyRaw}, nil
}

func hasCRLF(s string) bool { return strings.ContainsAny(s, "\r\n") }

// unsafeHeaderText reports whether s could break out of a header: a line
// break or other control character, a Unicode line separator, or an RFC 2047
// encoded-word that decodes to one.
func unsafeHeaderText(s string) bool {
	bad := func(t string) bool {
		for _, r := range t {
			if r < 0x20 && r != '\t' || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 {
				return true
			}
		}
		return false
	}
	if bad(s) {
		return true
	}
	if strings.Contains(s, "=?") {
		if dec, err := new(mime.WordDecoder).DecodeHeader(s); err == nil && bad(dec) {
			return true
		}
	}
	return false
}

type parsedOut struct {
	from          *netmail.Address
	to, cc, bcc   []*netmail.Address
	subject, body string
	inReplyTo     string
	references    []string
}

// envelope is every RCPT TO address once: To, Cc and Bcc.
func (p *parsedOut) envelope() []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range [][]*netmail.Address{p.to, p.cc, p.bcc} {
		for _, r := range l {
			k := strings.ToLower(r.Address)
			if !seen[k] {
				seen[k] = true
				out = append(out, r.Address)
			}
		}
	}
	return out
}

func cleanMsgID(s string) (string, error) {
	s = strings.Trim(strings.TrimSpace(s), "<>")
	if s == "" {
		return "", nil
	}
	if strings.ContainsAny(s, " \t<>()[]\\,;:\"") || unsafeHeaderText(s) {
		return "", errors.New("invalid message id in reply headers")
	}
	for _, r := range s {
		if r > 0x7e {
			return "", errors.New("invalid message id in reply headers")
		}
	}
	return s, nil
}

// validateOutgoing rejects header injection in every field and malformed
// addresses. At least one To recipient is required.
func validateOutgoing(from string, o Outgoing) (*parsedOut, error) {
	if unsafeHeaderText(o.Subject) {
		return nil, errors.New("subject must not contain line breaks")
	}
	if unsafeHeaderText(from) {
		return nil, errors.New("from address must not contain line breaks")
	}
	f, err := netmail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("invalid from address: %w", err)
	}
	if unsafeHeaderText(f.Name) {
		return nil, errors.New("from address must not contain line breaks")
	}
	if len(o.To) == 0 {
		return nil, errors.New("at least one recipient is required")
	}
	p := &parsedOut{from: f, subject: o.Subject, body: o.Body}
	if p.to, err = parseRecipients(o.To, "recipient"); err != nil {
		return nil, err
	}
	if p.cc, err = parseRecipients(o.Cc, "cc recipient"); err != nil {
		return nil, err
	}
	if p.bcc, err = parseRecipients(o.Bcc, "bcc recipient"); err != nil {
		return nil, err
	}
	if p.inReplyTo, err = cleanMsgID(o.InReplyTo); err != nil {
		return nil, err
	}
	for _, r := range o.References {
		id, err := cleanMsgID(r)
		if err != nil {
			return nil, err
		}
		if id != "" {
			p.references = append(p.references, id)
		}
	}
	return p, nil
}

// validate rejects header injection (CR/LF) and malformed addresses.
func validate(from string, to []string, subject string) (*netmail.Address, []*netmail.Address, error) {
	f, rcpts, _, err := validateCc(from, to, nil, subject)
	return f, rcpts, err
}

// validateCc is validate for To and Cc. At least one To recipient is required.
func validateCc(from string, to, cc []string, subject string) (*netmail.Address, []*netmail.Address, []*netmail.Address, error) {
	p, err := validateOutgoing(from, Outgoing{To: to, Cc: cc, Subject: subject})
	if err != nil {
		return nil, nil, nil, err
	}
	return p.from, p.to, p.cc, nil
}

func parseRecipients(list []string, what string) ([]*netmail.Address, error) {
	var out []*netmail.Address
	for _, t := range list {
		if unsafeHeaderText(t) {
			return nil, fmt.Errorf("%s address must not contain line breaks", what)
		}
		r, err := netmail.ParseAddress(t)
		if err != nil {
			return nil, fmt.Errorf("invalid %s: %w", what, err)
		}
		if unsafeHeaderText(r.Name) || unsafeHeaderText(r.Address) {
			return nil, fmt.Errorf("%s address must not contain line breaks", what)
		}
		out = append(out, r)
	}
	return out, nil
}

func messageID(from *netmail.Address) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	domain := "localhost"
	if i := strings.LastIndex(from.Address, "@"); i >= 0 {
		domain = from.Address[i+1:]
	}
	return hex.EncodeToString(b[:]) + "@" + domain, nil
}

// build renders the RFC 5322 message. Non-ASCII headers are RFC 2047 encoded
// by go-message.
func build(from *netmail.Address, to []*netmail.Address, subject, body string) ([]byte, error) {
	return buildCc(from, to, nil, subject, body)
}

// buildCc is build with a Cc header, written only when cc is not empty.
func buildCc(from *netmail.Address, to, cc []*netmail.Address, subject, body string) ([]byte, error) {
	id, err := messageID(from)
	if err != nil {
		return nil, fmt.Errorf("message id: %w", err)
	}
	return render(&parsedOut{from: from, to: to, cc: cc, subject: subject, body: body}, id, time.Now(), false)
}

func toList(l []*netmail.Address) []*mail.Address {
	out := make([]*mail.Address, len(l))
	for i, t := range l {
		out[i] = (*mail.Address)(t)
	}
	return out
}

// render writes the message. A Bcc header is written only when withBcc is
// set, which is only for the copy filed in the sender's own Sent folder; the
// bytes sent over SMTP are always rendered with withBcc false.
func render(p *parsedOut, id string, date time.Time, withBcc bool) ([]byte, error) {
	var h mail.Header
	h.SetDate(date)
	h.SetMessageID(id)
	h.SetAddressList("From", []*mail.Address{(*mail.Address)(p.from)})
	h.SetAddressList("To", toList(p.to))
	if len(p.cc) > 0 {
		h.SetAddressList("Cc", toList(p.cc))
	}
	if withBcc && len(p.bcc) > 0 {
		h.SetAddressList("Bcc", toList(p.bcc))
	}
	h.SetSubject(p.subject)
	if p.inReplyTo != "" {
		h.Set("In-Reply-To", "<"+p.inReplyTo+">")
	}
	if len(p.references) > 0 {
		refs := make([]string, len(p.references))
		for i, r := range p.references {
			refs[i] = "<" + r + ">"
		}
		h.Set("References", strings.Join(refs, " "))
	}
	h.Set("Content-Type", "text/plain; charset=utf-8")

	var buf bytes.Buffer
	w, err := mail.CreateSingleInlineWriter(&buf, h)
	if err != nil {
		return nil, fmt.Errorf("building message: %w", err)
	}
	if _, err := w.Write([]byte(p.body)); err != nil {
		return nil, fmt.Errorf("building message: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("building message: %w", err)
	}
	return buf.Bytes(), nil
}
