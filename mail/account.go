package mail

import (
	"crypto/tls"
	"net"
)

// Account holds everything needed to talk to one mailbox over IMAP and SMTP.
// Hosts are "host:port" strings.
type Account struct {
	Host     string // IMAP
	User     string
	Pass     string
	StartTLS bool // IMAP: STARTTLS (true) or implicit TLS (false)

	SMTPHost     string // empty means sending is not configured
	SMTPStartTLS bool   // SMTP: STARTTLS (true) or implicit TLS (false)
	From         string // address used in the From header
}

// isLoopback reports whether hostport points at this machine.
func isLoopback(hostport string) bool {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return false
	}
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// tlsConfig is the single place TLS verification is decided.
//
// Proton Bridge runs on loopback with a self-signed certificate, so
// certificate verification is skipped ONLY for loopback addresses: traffic
// to them never leaves the machine, so there is no network attacker to
// impersonate. Every remote host gets full verification against its name.
func tlsConfig(hostport string) *tls.Config {
	if isLoopback(hostport) {
		return &tls.Config{InsecureSkipVerify: true}
	}
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	return &tls.Config{ServerName: h}
}
