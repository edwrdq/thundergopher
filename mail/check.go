package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-smtp"
)

// Sentinel causes of a failed CheckAccount. Use errors.Is.
var (
	// ErrAuth: the server rejected the user name or password.
	ErrAuth = errors.New("authentication failed")
	// ErrUnreachable: no connection could be made (DNS, refused, no route).
	ErrUnreachable = errors.New("server unreachable")
	// ErrTLS: the connection could not be secured, or the certificate was not
	// accepted. Nothing is sent over an unsecured connection.
	ErrTLS = errors.New("secure connection failed")
	// ErrTimeout: the server did not answer in time.
	ErrTimeout = errors.New("timed out")
	// ErrServer: the server answered in a way this client did not expect.
	ErrServer = errors.New("unexpected server response")
	// ErrIncomplete: the account lacks a host, user or password.
	ErrIncomplete = errors.New("account settings incomplete")
)

// CheckError is the error CheckAccount returns. It names the stage ("imap" or
// "smtp") and one sentinel cause, and keeps nothing else: the underlying
// error may carry host names, addresses or server text, and is dropped.
type CheckError struct {
	Stage string
	Cause error
}

func (e *CheckError) Error() string { return e.Stage + ": " + e.Cause.Error() }
func (e *CheckError) Unwrap() error { return e.Cause }

// CheckAccount tests the IMAP login and, when SMTPHost is set, the SMTP AUTH
// of a. It connects, authenticates and quits. It never sends a message: it
// does not call Send, SendCc or any message builder, and issues no MAIL FROM.
// The returned error is a *CheckError whose cause is one of the sentinels
// above; it never contains the password.
func CheckAccount(a Account) error {
	if a.Host == "" || a.User == "" || a.Pass == "" {
		return &CheckError{Stage: "imap", Cause: ErrIncomplete}
	}
	if err := checkIMAP(a); err != nil {
		return &CheckError{Stage: "imap", Cause: classify(err)}
	}
	if a.SMTPHost == "" {
		return nil
	}
	if err := CheckSMTP(a); err != nil {
		return &CheckError{Stage: "smtp", Cause: classify(err)}
	}
	return nil
}

func checkIMAP(a Account) error {
	c, err := dialTimeout(a, callTimeout)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		var ie *imap.Error
		if errors.As(err, &ie) {
			return fmt.Errorf("%w", ErrAuth)
		}
		return err
	}
	c.Logout().Wait()
	return nil
}

// classify maps a connection error to one sentinel. Order matters: a timeout
// during the handshake is a timeout, not a TLS failure.
func classify(err error) error {
	var ne net.Error
	var (
		unknownAuth x509.UnknownAuthorityError
		hostname    x509.HostnameError
		invalid     x509.CertificateInvalidError
		verify      *tls.CertificateVerificationError
		alert       tls.AlertError
		record      tls.RecordHeaderError
		smtpErr     *smtp.SMTPError
		dnsErr      *net.DNSError
		opErr       *net.OpError
	)
	switch {
	case errors.Is(err, ErrAuth):
		return ErrAuth
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &ne) && ne.Timeout():
		return ErrTimeout
	case errors.Is(err, errTLSSetup),
		errors.As(err, &unknownAuth), errors.As(err, &hostname), errors.As(err, &invalid),
		errors.As(err, &verify), errors.As(err, &alert), errors.As(err, &record),
		strings.HasPrefix(err.Error(), "starttls with "):
		return ErrTLS
	case errors.As(err, &smtpErr):
		// Only SMTP AUTH is attempted after the connection is up.
		return ErrAuth
	case strings.HasPrefix(err.Error(), "smtp login:"):
		return ErrAuth
	case errors.As(err, &dnsErr), errors.As(err, &opErr),
		strings.HasPrefix(err.Error(), "connecting to "):
		return ErrUnreachable
	}
	return ErrServer
}

// ExplainError turns an error from CheckAccount into one plain sentence for
// the person using the app. It names no host, address or password.
func ExplainError(err error) string {
	if err == nil {
		return ""
	}
	which := "The mail server"
	var ce *CheckError
	if errors.As(err, &ce) {
		switch ce.Stage {
		case "imap":
			which = "The incoming (IMAP) server"
		case "smtp":
			which = "The outgoing (SMTP) server"
		}
	}
	switch {
	case errors.Is(err, ErrIncomplete):
		return "Fill in the server, user name and password first."
	case errors.Is(err, ErrAuth):
		return which + " did not accept the user name or password. Check both; some providers need an app password."
	case errors.Is(err, ErrTLS):
		return which + " could not be reached securely. The certificate was not accepted, or the server does not support the chosen encryption. Check the port and the encryption setting."
	case errors.Is(err, ErrTimeout):
		return which + " did not answer in time. Check the server name and your connection, then try again."
	case errors.Is(err, ErrUnreachable):
		return which + " could not be reached. Check the server name and port, and your connection."
	}
	return which + " gave an unexpected answer. Check the server settings."
}
