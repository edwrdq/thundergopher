package mail

// Drafts: building, storing, replacing and reading back a draft in the
// account's Drafts folder over IMAP.
//
// Nothing in this file (or any mail/draft*.go) sends mail: a draft is only
// ever stored with IMAP APPEND. The SMTP path lives in smtp.go and is not
// reachable from here.
//
// A stored draft is a copy of what is being written, so unlike the envelope
// of a sent message it DOES carry a Bcc header when the draft has Bcc
// recipients. That header is only ever read back by this client to refill the
// compose form; the send path keeps Bcc in the SMTP envelope only.

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	netmail "net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message"
	"github.com/emersion/go-message/charset"
	gomail "github.com/emersion/go-message/mail"
)

// DraftMessage is a draft as the compose form holds it. Addresses are bare or
// "Name <addr>" strings.
type DraftMessage struct {
	From       string
	To, Cc     []string
	Bcc        []string
	Subject    string
	Body       string
	InReplyTo  string
	References []string

	// Lossy is set by ReadDraft only: the stored draft had parts besides one
	// plain text body (an attachment, an HTML version) that this client does
	// not keep when it saves the draft again.
	Lossy bool
}

var (
	// ErrDraftHeader: an address, the subject or a threading header holds a
	// character that could break out of its header line.
	ErrDraftHeader = errors.New("draft header contains forbidden characters")
	// ErrDraftInvalid: the draft cannot be written as a message (no From, an
	// address that does not parse, a NUL in the body).
	ErrDraftInvalid = errors.New("draft is not valid")
	// ErrNotDrafts: a folder other than the account's Drafts folder was named.
	ErrNotDrafts = errors.New("not the Drafts folder of this account")
	// ErrOldDraftKept: the new version of a draft was stored but the previous
	// one could not be removed and is still there.
	ErrOldDraftKept = errors.New("the new draft was saved, the old copy is still in the Drafts folder")
	// ErrDraftTooLarge: the stored draft is bigger than this client edits.
	ErrDraftTooLarge = errors.New("the stored draft is too large to edit here")
)

// maxDraftBytes caps the fetch of a stored draft.
const maxDraftBytes = 2 << 20

// draftNow and newMessageID are variables so tests are deterministic.
var (
	draftNow     = time.Now
	newMessageID = randomMessageID
)

func randomMessageID(from string) string {
	var b [16]byte
	rand.Read(b[:])
	dom := "thundergopher.invalid"
	if i := strings.LastIndexByte(from, '@'); i >= 0 {
		var sb strings.Builder
		for _, r := range strings.ToLower(from[i+1:]) {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
				sb.WriteRune(r)
			}
		}
		if s := strings.Trim(sb.String(), ".-"); s != "" {
			dom = s
		}
	}
	return "<" + hex.EncodeToString(b[:]) + "@" + dom + ">"
}

// badHeaderRune reports characters that must never be inside a header value:
// every control character (tab excepted), DEL, the C1 controls (U+0085 NEL
// among them), the Unicode line and paragraph separators, and U+FEFF.
func badHeaderRune(r rune) bool {
	switch {
	case r == '\t':
		return false
	case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
		return true
	case r == 0x2028, r == 0x2029, r == 0xfeff:
		return true
	}
	return false
}

func hasBadRune(s string) bool { return strings.IndexFunc(s, badHeaderRune) >= 0 }

var headerWordDecoder = &mime.WordDecoder{CharsetReader: func(cs string, r io.Reader) (io.Reader, error) {
	return charset.Reader(cs, r)
}}

// checkHeaderText rejects s if it, or any RFC 2047 encoded-word inside it,
// decodes to something with a forbidden character.
func checkHeaderText(s string) error {
	if !utf8.ValidString(s) || hasBadRune(s) {
		return ErrDraftHeader
	}
	if strings.Contains(s, "=?") {
		// Decoding fails for an unknown charset; such a word is plain text to
		// us and is encoded as a whole when written, never passed through.
		if dec, err := headerWordDecoder.DecodeHeader(s); err == nil && hasBadRune(dec) {
			return ErrDraftHeader
		}
	}
	return nil
}

// formatAddrs checks and formats a list of addresses for a header.
func formatAddrs(list []string) ([]string, error) {
	var out []string
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if err := checkHeaderText(s); err != nil {
			return nil, err
		}
		a, err := netmail.ParseAddress(s)
		if err != nil {
			return nil, fmt.Errorf("%w: address", ErrDraftInvalid)
		}
		if err := checkHeaderText(a.Name); err != nil {
			return nil, err
		}
		if err := checkHeaderText(a.Address); err != nil {
			return nil, err
		}
		str := a.String()
		if a.Name == "" {
			str = strings.TrimSuffix(strings.TrimPrefix(str, "<"), ">")
		}
		out = append(out, str)
	}
	return out, nil
}

// foldList joins items with ", " and folds the line before 78 columns.
func foldList(name string, items []string) string {
	line := name + ":"
	var sb strings.Builder
	for i, it := range items {
		sep := " "
		if i < len(items)-1 {
			it += ","
		}
		if len(line)+len(sep)+len(it) > 78 && line != name+":" {
			sb.WriteString(line + "\r\n")
			line, sep = "", " "
		}
		line += sep + it
	}
	sb.WriteString(line + "\r\n")
	return sb.String()
}

// encodeText encodes s as an RFC 2047 value when it is not plain ASCII or
// contains "=?" (so that a literal encoded-word is never decoded by the
// reader of the message).
func encodeText(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii && !strings.Contains(s, "=?") {
		return s
	}
	// RFC 2047 B-encoded words of at most 45 bytes, cut at rune boundaries and
	// folded onto continuation lines.
	var words []string
	for len(s) > 0 {
		n := min(len(s), 45)
		for n < len(s) && n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		words = append(words, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(s[:n]))+"?=")
		s = s[n:]
	}
	return strings.Join(words, "\r\n ")
}

func checkMsgIDs(ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if err := checkHeaderText(id); err != nil || strings.ContainsAny(id, " \t") {
			return nil, ErrDraftHeader
		}
		out = append(out, id)
	}
	return out, nil
}

// BuildDraft writes d as an RFC 5322 message (UTF-8, quoted-printable text/
// plain, with Date and a fresh Message-ID) and returns it with its
// Message-ID. The Bcc header is included when d has Bcc recipients (see the
// file comment). Every address, the subject and the threading headers are
// checked first: CR, LF, NUL, the other control characters, U+2028, U+2029,
// U+0085, and RFC 2047 encoded-words that decode to any of them are refused
// with ErrDraftHeader, before a byte is produced.
func BuildDraft(d DraftMessage) (raw []byte, messageID string, err error) {
	if strings.TrimSpace(d.From) == "" {
		return nil, "", fmt.Errorf("%w: no From", ErrDraftInvalid)
	}
	from, err := formatAddrs([]string{d.From})
	if err != nil {
		return nil, "", err
	}
	if len(from) != 1 {
		return nil, "", fmt.Errorf("%w: From", ErrDraftInvalid)
	}
	to, err := formatAddrs(d.To)
	if err != nil {
		return nil, "", err
	}
	cc, err := formatAddrs(d.Cc)
	if err != nil {
		return nil, "", err
	}
	bcc, err := formatAddrs(d.Bcc)
	if err != nil {
		return nil, "", err
	}
	if err := checkHeaderText(d.Subject); err != nil {
		return nil, "", err
	}
	irt, err := checkMsgIDs([]string{d.InReplyTo})
	if err != nil {
		return nil, "", err
	}
	refs, err := checkMsgIDs(d.References)
	if err != nil {
		return nil, "", err
	}
	if strings.ContainsRune(d.Body, 0) || !utf8.ValidString(d.Body) {
		return nil, "", fmt.Errorf("%w: body", ErrDraftInvalid)
	}

	messageID = newMessageID(from[0])
	var b bytes.Buffer
	b.WriteString("Date: " + draftNow().Format(time.RFC1123Z) + "\r\n")
	b.WriteString(foldList("From", from))
	if len(to) > 0 {
		b.WriteString(foldList("To", to))
	}
	if len(cc) > 0 {
		b.WriteString(foldList("Cc", cc))
	}
	if len(bcc) > 0 {
		b.WriteString(foldList("Bcc", bcc))
	}
	b.WriteString("Subject: " + encodeText(d.Subject) + "\r\n")
	b.WriteString("Message-ID: " + messageID + "\r\n")
	if len(irt) > 0 {
		b.WriteString("In-Reply-To: " + irt[0] + "\r\n")
	}
	if len(refs) > 0 {
		b.WriteString(foldRefs(refs))
	}
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	body := strings.ReplaceAll(strings.ReplaceAll(d.Body, "\r\n", "\n"), "\r", "\n")
	body = strings.ReplaceAll(body, "\n", "\r\n")
	w := quotedprintable.NewWriter(&b)
	w.Write([]byte(body))
	w.Close()
	return b.Bytes(), messageID, nil
}

// foldRefs writes a References header, folded between ids.
func foldRefs(ids []string) string {
	line := "References:"
	var sb strings.Builder
	for _, id := range ids {
		if len(line)+1+len(id) > 78 && line != "References:" {
			sb.WriteString(line + "\r\n")
			line = ""
		}
		line += " " + id
	}
	sb.WriteString(line + "\r\n")
	return sb.String()
}

// draftsFolder resolves the Drafts folder of a and checks the caller's idea
// of it.
func draftsFolder(a Account, folder string) (string, error) {
	f, err := DiscoverFolders(a)
	if err != nil {
		return "", err
	}
	if f.Drafts == "" {
		return "", fmt.Errorf("%w (no Drafts folder)", ErrNoFolder)
	}
	if folder != "" && folder != f.Drafts {
		return "", ErrNotDrafts
	}
	return f.Drafts, nil
}

// login dials, logs in and returns the client; the caller closes it.
func loginClient(a Account) (*imapclient.Client, func(), error) {
	c, err := dialTimeout(a, callTimeout)
	if err != nil {
		return nil, nil, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		c.Close()
		return nil, nil, fmt.Errorf("login: %w", err)
	}
	return c, func() { c.Logout().Wait(); c.Close() }, nil
}

// appendRaw stores raw in folder with flags and returns its UID and the
// folder's UIDVALIDITY: from APPENDUID when the server sent it, else by
// searching the folder for the message's Message-ID.
func appendRaw(c *imapclient.Client, folder string, raw []byte, messageID string, flags ...imap.Flag) (uid, validity uint32, err error) {
	cmd := c.Append(folder, int64(len(raw)), &imap.AppendOptions{Flags: flags})
	if _, err := cmd.Write(raw); err != nil {
		cmd.Close()
		return 0, 0, fmt.Errorf("append: %w", err)
	}
	if err := cmd.Close(); err != nil {
		return 0, 0, fmt.Errorf("append: %w", err)
	}
	data, err := cmd.Wait()
	if err != nil {
		return 0, 0, fmt.Errorf("append: %w", err)
	}
	if data != nil && data.UID != 0 && data.UIDValidity != 0 {
		return uint32(data.UID), data.UIDValidity, nil
	}
	return findByMessageID(c, folder, messageID)
}

// findByMessageID selects folder read-only and returns the newest UID whose
// Message-ID header contains id.
func findByMessageID(c *imapclient.Client, folder, id string) (uint32, uint32, error) {
	box, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return 0, 0, fmt.Errorf("select: %w", err)
	}
	crit := &imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{{Key: "Message-ID", Value: id}}}
	found, err := c.UIDSearch(crit, nil).Wait()
	if err != nil {
		return 0, 0, fmt.Errorf("search: %w", err)
	}
	uids := found.AllUIDs()
	if len(uids) == 0 {
		return 0, 0, errors.New("the saved message was not found in the folder")
	}
	return uint32(slices.Max(uids)), box.UIDValidity, nil
}

// AppendDraft stores d in the account's Drafts folder with the \Draft and
// \Seen flags and returns its UID and the folder's UIDVALIDITY. folder is
// either "" or the account's discovered Drafts folder (ErrNotDrafts
// otherwise); an account with no Drafts folder gets ErrNoFolder. Nothing is
// sent.
func AppendDraft(a Account, folder string, d DraftMessage) (uid, validity uint32, err error) {
	raw, id, err := BuildDraft(d)
	if err != nil {
		return 0, 0, err
	}
	box, err := draftsFolder(a, folder)
	if err != nil {
		return 0, 0, err
	}
	c, closeFn, err := loginClient(a)
	if err != nil {
		return 0, 0, err
	}
	defer closeFn()
	return appendRaw(c, box, raw, id, imap.FlagDraft, imap.FlagSeen)
}

// ReplaceDraft stores d as the new version of the draft oldUID, which was
// stored with UIDVALIDITY oldValidity. The new version is appended FIRST, so
// a failure at any point never loses the text. Then exactly oldUID is removed
// (STORE \Deleted, then UID EXPUNGE of that UID alone, so other messages
// flagged \Deleted survive). It is removed only if:
//   - the folder's UIDVALIDITY is still oldValidity (if it changed, the old UID
//     means nothing now: the new draft is stored and nothing is deleted);
//   - the server has UIDPLUS (without it the only expunge available would
//     remove other messages too, so the old copy is left and the error wraps
//     ErrNoSafeExpunge);
//   - that message is still there and still carries \Draft.
//
// uid and validity name the new draft and are set even when err is not nil
// and wraps ErrOldDraftKept. A zero oldUID or oldValidity just appends.
func ReplaceDraft(a Account, folder string, oldUID, oldValidity uint32, d DraftMessage) (uid, validity uint32, err error) {
	raw, id, err := BuildDraft(d)
	if err != nil {
		return 0, 0, err
	}
	box, err := draftsFolder(a, folder)
	if err != nil {
		return 0, 0, err
	}
	c, closeFn, err := loginClient(a)
	if err != nil {
		return 0, 0, err
	}
	defer closeFn()
	uid, validity, err = appendRaw(c, box, raw, id, imap.FlagDraft, imap.FlagSeen)
	if err != nil {
		return 0, 0, err
	}
	if oldUID == 0 || oldValidity == 0 {
		return uid, validity, nil
	}
	if oldValidity == validity && oldUID == uid {
		return uid, validity, nil // never delete what was just stored
	}
	if err := deleteOldDraft(c, box, oldUID, oldValidity); err != nil {
		return uid, validity, fmt.Errorf("%w: %w", ErrOldDraftKept, err)
	}
	return uid, validity, nil
}

// DeleteDraft removes the stored draft uid (UIDVALIDITY validity) from the
// account's Drafts folder, with the same rules as the removal inside
// ReplaceDraft: only that UID is expunged, never when the UIDVALIDITY
// differs (nothing happens), never without UIDPLUS (ErrNoSafeExpunge), and
// only a message that still carries \Draft. For tidying up after the message
// was sent from a draft; it sends nothing.
func DeleteDraft(a Account, folder string, uid, validity uint32) error {
	if uid == 0 || validity == 0 {
		return nil
	}
	box, err := draftsFolder(a, folder)
	if err != nil {
		return err
	}
	c, closeFn, err := loginClient(a)
	if err != nil {
		return err
	}
	defer closeFn()
	return deleteOldDraft(c, box, uid, validity)
}

func deleteOldDraft(c *imapclient.Client, box string, uid, validity uint32) error {
	sel, err := c.Select(box, nil).Wait()
	if err != nil {
		return fmt.Errorf("select: %w", err)
	}
	if sel.UIDValidity != validity {
		return nil // another generation of the folder: the old UID is gone
	}
	caps := c.Caps()
	if !caps.Has(imap.CapUIDPlus) && !caps.Has(imap.CapIMAP4rev2) {
		return ErrNoSafeExpunge
	}
	set := imap.UIDSetNum(imap.UID(uid))
	msgs, err := c.Fetch(set, &imap.FetchOptions{UID: true, Flags: true}).Collect()
	if err != nil {
		return fmt.Errorf("fetch: %w", err)
	}
	if len(msgs) == 0 || msgs[0].UID != imap.UID(uid) {
		return nil // already gone
	}
	if !slices.Contains(msgs[0].Flags, imap.FlagDraft) {
		return errors.New("the old message is no longer a draft; left alone")
	}
	st := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}
	if err := c.Store(set, st, nil).Close(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := c.UIDExpunge(set).Close(); err != nil {
		return fmt.Errorf("expunge: %w", err)
	}
	return nil
}

// ReadDraft reads the draft uid of folder (UIDVALIDITY validity, as returned
// when it was stored; a zero or different one gives ErrUIDValidity) back into
// a DraftMessage: To, Cc, Bcc, Subject, In-Reply-To, References and the plain
// text body. It never changes flags.
func ReadDraft(a Account, folder string, uid, validity uint32) (DraftMessage, error) {
	c, closeFn, err := loginClient(a)
	if err != nil {
		return DraftMessage{}, err
	}
	defer closeFn()
	box, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return DraftMessage{}, fmt.Errorf("select: %w", err)
	}
	if validity == 0 || box.UIDValidity != validity {
		return DraftMessage{}, ErrUIDValidity
	}
	sec := &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Offset: 0, Size: maxDraftBytes}}
	msgs, err := c.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{
		UID: true, BodySection: []*imap.FetchItemBodySection{sec},
	}).Collect()
	if err != nil {
		return DraftMessage{}, fmt.Errorf("fetch: %w", err)
	}
	if len(msgs) == 0 {
		return DraftMessage{}, fmt.Errorf("message %d not found", uid)
	}
	raw := msgs[0].FindBodySection(sec)
	if len(raw) >= maxDraftBytes {
		return DraftMessage{}, ErrDraftTooLarge
	}
	return parseDraft(raw)
}

func addrStrings(h gomail.Header, key string) []string {
	list, _ := h.AddressList(key)
	var out []string
	for _, a := range list {
		if a.Name == "" {
			out = append(out, a.Address)
			continue
		}
		// Plain "Name <addr>": a name with list separators or quotes in it is
		// kept quoted by net/mail.
		out = append(out, a.String())
	}
	return out
}

// parseDraft is the reverse of BuildDraft, tolerant of drafts that other
// clients wrote.
func parseDraft(raw []byte) (DraftMessage, error) {
	mr, err := gomail.CreateReader(bytes.NewReader(raw))
	topUnknown := err != nil
	if err != nil && !message.IsUnknownCharset(err) {
		return DraftMessage{}, fmt.Errorf("parse: %w", err)
	}
	var d DraftMessage
	h := mr.Header
	if from := addrStrings(h, "From"); len(from) > 0 {
		d.From = from[0]
	}
	d.To, d.Cc, d.Bcc = addrStrings(h, "To"), addrStrings(h, "Cc"), addrStrings(h, "Bcc")
	d.Subject, _ = h.Subject()
	d.InReplyTo = strings.TrimSpace(h.Get("In-Reply-To"))
	d.References = strings.Fields(h.Get("References"))
	gotBody := false
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		unknownCS := topUnknown || (err != nil && message.IsUnknownCharset(err))
		if err != nil && !message.IsUnknownCharset(err) {
			return DraftMessage{}, fmt.Errorf("part: %w", err)
		}
		ih, ok := p.Header.(*gomail.InlineHeader)
		if !ok {
			d.Lossy = true
			continue
		}
		ct, _, _ := ih.ContentType()
		if ct != "text/plain" || gotBody {
			d.Lossy = true
			continue
		}
		b, err := io.ReadAll(p.Body)
		if err != nil {
			return DraftMessage{}, fmt.Errorf("reading part: %w", err)
		}
		text := string(b)
		if unknownCS {
			text = fallbackText(b)
		}
		d.Body, gotBody = strings.ReplaceAll(text, "\r\n", "\n"), true
	}
	return d, nil
}
