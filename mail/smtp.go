package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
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
	d := &net.Dialer{Timeout: smtpDialTimeout}

	raw, err := d.Dial("tcp", a.SMTPHost)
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
	if a.SMTPHost == "" {
		return errors.New("smtp is not configured for this account")
	}
	from, rcpts, err := validate(a.From, to, subject)
	if err != nil {
		return err
	}
	msg, err := build(from, rcpts, subject, body)
	if err != nil {
		return err
	}

	c, err := smtpConnect(a)
	if err != nil {
		return err
	}
	defer c.Close()

	addrs := make([]string, len(rcpts))
	for i, r := range rcpts {
		addrs[i] = r.Address
	}
	if err := c.SendMail(from.Address, addrs, bytes.NewReader(msg)); err != nil {
		return fmt.Errorf("sending: %w", err)
	}
	// The server already accepted the message; QUIT is best effort.
	_ = c.Quit()
	return nil
}

func hasCRLF(s string) bool { return strings.ContainsAny(s, "\r\n") }

// validate rejects header injection (CR/LF) and malformed addresses.
func validate(from string, to []string, subject string) (*netmail.Address, []*netmail.Address, error) {
	if hasCRLF(subject) {
		return nil, nil, errors.New("subject must not contain line breaks")
	}
	if hasCRLF(from) {
		return nil, nil, errors.New("from address must not contain line breaks")
	}
	f, err := netmail.ParseAddress(from)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid from address: %w", err)
	}
	if len(to) == 0 {
		return nil, nil, errors.New("at least one recipient is required")
	}
	rcpts := make([]*netmail.Address, 0, len(to))
	for _, t := range to {
		if hasCRLF(t) {
			return nil, nil, errors.New("recipient address must not contain line breaks")
		}
		r, err := netmail.ParseAddress(t)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid recipient %q: %w", t, err)
		}
		rcpts = append(rcpts, r)
	}
	return f, rcpts, nil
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
	id, err := messageID(from)
	if err != nil {
		return nil, fmt.Errorf("message id: %w", err)
	}

	var h mail.Header
	h.SetDate(time.Now())
	h.SetMessageID(id)
	h.SetAddressList("From", []*mail.Address{(*mail.Address)(from)})
	rcpts := make([]*mail.Address, len(to))
	for i, t := range to {
		rcpts[i] = (*mail.Address)(t)
	}
	h.SetAddressList("To", rcpts)
	h.SetSubject(subject)

	h.Set("Content-Type", "text/plain; charset=utf-8")

	var buf bytes.Buffer
	w, err := mail.CreateSingleInlineWriter(&buf, h)
	if err != nil {
		return nil, fmt.Errorf("building message: %w", err)
	}
	if _, err := w.Write([]byte(body)); err != nil {
		return nil, fmt.Errorf("building message: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("building message: %w", err)
	}
	return buf.Bytes(), nil
}
