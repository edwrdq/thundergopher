package core

import (
	"errors"
	"net"
	"strings"
	"time"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/providers"
)

// Sent copies. Some SMTP servers file the message in Sent themselves
// (providers.Preset.SavesSentCopy) and some do not. EnsureSentCopy makes sure
// there is exactly one copy. It only uses IMAP: it never touches SMTP and
// cannot send anything.

// sentCopyWait is how long EnsureSentCopy waits, for providers that may or
// may not save a copy, before it looks in Sent. Tests shorten it.
var sentCopyWait = 5 * time.Second

// SentCopier is the part of Service the post-send step needs.
type SentCopier interface {
	EnsureSentCopy(email string, raw []byte, messageID string)
}

var _ SentCopier = (*Service)(nil)

// lookupPreset is providers.ByID; tests replace it to try a preset that does
// not save a copy.
var lookupPreset = providers.ByID

func loopbackHost(h string) bool {
	h = strings.Trim(h, "[]")
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return h == "127.0.0.1" || h == "::1" || strings.EqualFold(h, "localhost")
}

// sentCopyPolicy says whether the account's SMTP server files a sent copy:
// by the provider preset the account was made from; with no known preset, a
// loopback SMTP host is taken for Proton Bridge, anything else is unknown.
func sentCopyPolicy(a config.Account) providers.Tri {
	if p, ok := lookupPreset(a.ProviderID); ok {
		return p.SavesSentCopy
	}
	if a.SMTPHost != "" && loopbackHost(a.SMTPHost) {
		if p, ok := lookupPreset(providers.ProtonBridge); ok {
			return p.SavesSentCopy
		}
	}
	return providers.Unknown
}

// EnsureSentCopy puts raw (the message as it was sent, with its Message-ID
// messageID) into the account's Sent folder unless the server already did:
//
//   - the provider saves a copy itself (Yes): nothing happens, no connection
//     is made;
//   - it does not (No): the copy is appended;
//   - unknown: wait sentCopyWait, then append only if no message with that
//     Message-ID is in Sent, so there is never a duplicate.
//
// It blocks (waiting and on the network): the caller runs it on a goroutine.
// Failures are dropped; a missing sent copy is never worth failing a send
// that already succeeded.
func (s *Service) EnsureSentCopy(email string, raw []byte, messageID string) {
	_ = s.ensureSentCopy(email, raw, messageID)
}

func (s *Service) ensureSentCopy(email string, raw []byte, messageID string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ca, err := cfg.Find(email)
	if err != nil {
		return err
	}
	pol := sentCopyPolicy(*ca)
	if pol == providers.Yes {
		return nil
	}
	a, err := s.resolve(email)
	if err != nil {
		return err
	}
	if pol == providers.No {
		return mail.AppendSent(a, raw)
	}
	if messageID == "" {
		return errors.New("no Message-ID to look for; not adding a copy that could be a duplicate")
	}
	time.Sleep(sentCopyWait)
	f, err := mail.DiscoverFolders(a)
	if err != nil {
		return err
	}
	if f.Sent == "" {
		return mail.ErrNoFolder
	}
	if mail.HasMessageID(a, f.Sent, messageID) {
		return nil
	}
	return mail.AppendSent(a, raw)
}
