package server

import (
	"bytes"
	"io"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	gomail "github.com/emersion/go-message/mail"
)

const (
	maxRecipients   = 20
	maxToBytes      = 8 << 10
	maxSubjectRunes = 500
	maxDraftBytes   = 64 << 10
	// draftPrefix makes the agent's drafts easy to spot in the drafts mailbox.
	draftPrefix = "[AI draft]"
)

// hidden reports runes that have no place in a header value or an account
// name: controls (including CR, LF and NUL), line separators, and characters
// that are invisible or reorder text.
func hidden(r rune) bool {
	return unicode.IsControl(r) ||
		unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point) ||
		(r >= 0xE0000 && r <= 0xE0FFF) // tags and supplementary variation selectors
}

// unsafeHeader reports text that could add headers, or look like something
// else to the person reviewing the draft. "=?" starts an encoded word, which
// the reader's client would decode into text that was never checked.
func unsafeHeader(s string) bool {
	return strings.ContainsFunc(s, hidden) || strings.Contains(s, "=?")
}

// asciiLower folds A-Z only. Unicode folding would let other characters, such
// as the Kelvin sign, pass for ASCII letters.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// allowedRecipients reports whether every recipient is the account's own
// address or on the allowlist. Entries must be bare addresses and match
// exactly, apart from ASCII case and surrounding space; others grant nothing.
func allowedRecipients(to []*mail.Address, own string, allowlist []string) bool {
	allowed := map[string]bool{}
	for _, entry := range append([]string{own}, allowlist...) {
		entry = strings.TrimSpace(entry)
		if a, err := mail.ParseAddress(entry); err == nil && a.Address == entry {
			allowed[asciiLower(entry)] = true
		}
	}
	for _, a := range to {
		if !allowed[asciiLower(a.Address)] {
			return false
		}
	}
	return true
}

// parseRecipients validates the draft arguments. It runs before any
// credential or network access.
func parseRecipients(to, subject, body string) ([]*mail.Address, bool) {
	// Line breaks in a header value would let it add headers of its own. "to"
	// may hold encoded words; what they decode to is checked below.
	if strings.ContainsFunc(to, hidden) || unsafeHeader(subject) {
		return nil, false
	}
	if len(to) > maxToBytes || utf8.RuneCountInString(subject) > maxSubjectRunes || len(body) > maxDraftBytes {
		return nil, false
	}
	list, err := mail.ParseAddressList(to)
	if err != nil || len(list) == 0 || len(list) > maxRecipients {
		return nil, false
	}
	for _, a := range list {
		if unsafeHeader(a.Address) || unsafeHeader(a.Name) {
			return nil, false
		}
	}
	return list, true
}

// buildDraft renders a plain-text message.
func buildDraft(from string, to []*mail.Address, subject, body string) ([]byte, error) {
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return nil, err
	}
	var h gomail.Header
	h.SetDate(time.Now())
	// The account's domain, so the draft does not carry this machine's name.
	domain := sender.Address[strings.LastIndexByte(sender.Address, '@')+1:]
	if err := h.GenerateMessageIDWithHostname(domain); err != nil {
		return nil, err
	}
	h.SetAddressList("From", []*gomail.Address{{Address: sender.Address}})
	h.SetAddressList("To", to)
	if !strings.HasPrefix(subject, draftPrefix) {
		subject = draftPrefix + " " + subject
	}
	h.SetSubject(subject)
	h.Set("X-Thundergopher-Draft", "1")
	h.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	h.Set("Content-Transfer-Encoding", "quoted-printable")

	var buf bytes.Buffer
	w, err := gomail.CreateSingleInlineWriter(&buf, h)
	if err != nil {
		return nil, err
	}
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")
	if _, err := io.WriteString(w, body); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
