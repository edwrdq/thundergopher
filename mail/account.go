package mail

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"strings"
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

// isLoopback reports whether hostport points at this machine. Only the exact
// names 127.0.0.1, ::1 and localhost count; nothing else is trusted as local.
func isLoopback(hostport string) bool {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = strings.Trim(hostport, "[]")
	}
	return h == "127.0.0.1" || h == "::1" || strings.EqualFold(h, "localhost")
}

// extraRoots adds trusted roots to every verification. It exists only so
// tests can prove that a properly signed certificate for a non-loopback name
// is accepted; nothing outside tests sets it.
var extraRoots *x509.CertPool

// tlsConfig is the single place TLS verification is decided.
//
// Proton Bridge runs on loopback with a self-signed certificate, so
// certificate verification is relaxed ONLY for loopback addresses: traffic to
// them never leaves the machine, so there is no network attacker to
// impersonate. Every other host is fully verified against its name, with TLS
// 1.2 as the minimum. There is deliberately no setting that turns
// verification off for a remote host.
func tlsConfig(hostport string) *tls.Config {
	if isLoopback(hostport) {
		return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}
	}
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	return &tls.Config{ServerName: h, MinVersion: tls.VersionTLS12, RootCAs: extraRoots}
}
