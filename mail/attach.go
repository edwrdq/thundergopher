package mail

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"mime/quotedprintable"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// Attachment describes one attachment part of a message. It is built from the
// IMAP body structure alone, so listing attachments costs no extra bytes.
type Attachment struct {
	// Index is the position in Message.Attachments; pass it to SaveAttachment.
	Index int
	// Filename is safe to show and to use as a file name: no path parts, no
	// control characters, never empty.
	Filename    string
	ContentType string
	// Size is the approximate decoded size in bytes, from the body structure
	// (the transfer-encoded size, scaled for base64). It is not exact.
	Size int64
	// Inline is true for parts the sender marked inline (such as pictures in
	// the body) that still carry a file name.
	Inline bool

	path []int
	enc  string
}

var (
	// ErrExists means the target file exists and overwrite was not allowed.
	ErrExists = errors.New("a file with that name already exists")
	// ErrSymlink means the target is a symbolic link; it is never written.
	ErrSymlink = errors.New("destination is a symbolic link")
	// ErrNoAttachment means the message has no attachment with that index.
	ErrNoAttachment = errors.New("no such attachment")
	// ErrTooLarge means the attachment is bigger than maxAttachmentBytes.
	ErrTooLarge = errors.New("attachment is too large")
)

const (
	// maxAttachmentBytes caps the decoded size written for one attachment.
	maxAttachmentBytes = 512 << 20
	// maxFilenameBytes caps a sanitized file name.
	maxFilenameBytes = 200
)

// attachTimeout is the overall deadline of SaveAttachment; a download may
// legitimately take much longer than a 30 second inbox call.
var attachTimeout = 15 * time.Minute

// listAttachments walks the body structure and returns every leaf that is an
// attachment: disposition attachment, or any non-body part with a file name.
// html and plain are the parts chosen as the message text; they are not
// attachments unless explicitly marked so.
func listAttachments(bs imap.BodyStructure, html, plain *textPart) []Attachment {
	var out []Attachment
	var walk func(bs imap.BodyStructure, path []int)
	walk = func(bs imap.BodyStructure, path []int) {
		switch p := bs.(type) {
		case *imap.BodyStructureMultiPart:
			for i, ch := range p.Children {
				walk(ch, append(slices.Clone(path), i+1))
			}
		case *imap.BodyStructureSinglePart:
			disp := p.Disposition()
			explicit := disp != nil && strings.EqualFold(disp.Value, "attachment")
			isBody := (html != nil && slices.Equal(html.path, path)) ||
				(plain != nil && slices.Equal(plain.path, path))
			name := decodeFilename(p.Filename())
			if !explicit && (name == "" || isBody) {
				return
			}
			size := int64(p.Size)
			enc := strings.ToLower(p.Encoding)
			if enc == "base64" {
				size = size / 4 * 3
			}
			out = append(out, Attachment{
				Index:       len(out),
				Filename:    SanitizeFilename(name),
				ContentType: p.MediaType(),
				Size:        size,
				Inline:      disp != nil && strings.EqualFold(disp.Value, "inline"),
				path:        path,
				enc:         enc,
			})
		}
	}
	switch p := bs.(type) {
	case *imap.BodyStructureMultiPart:
		walk(p, nil)
	case *imap.BodyStructureSinglePart:
		walk(p, []int{1})
	}
	return out
}

func decodeFilename(s string) string {
	if strings.Contains(s, "=?") {
		if d, err := new(mime.WordDecoder).DecodeHeader(s); err == nil {
			return d
		}
	}
	return s
}

var reservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// SanitizeFilename turns a sender-supplied file name into one that is safe to
// show and to create in a download folder. It is pure and idempotent:
//   - only the part after the last / or \ is kept (no directories, no ..);
//   - NUL, control, invisible format (bidi overrides, zero width) characters
//     are dropped, and  < > : " | ? * become _ ;
//   - leading dots and spaces and trailing dots and spaces are removed, so
//     there are no hidden files and "." / ".." can never result;
//   - Windows device names (CON, NUL, COM1, ...) get a _ prefix;
//   - the result is at most 200 bytes of valid UTF-8, keeping the extension;
//   - an empty result becomes "attachment".
func SanitizeFilename(name string) string {
	name = strings.ToValidUTF8(name, "_")
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == 0 || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) ||
			unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r):
			continue
		case strings.ContainsRune(`<>:"|?*`, r):
			b.WriteRune('_')
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.TrimLeft(b.String(), ". ")
	name = strings.TrimRight(name, ". ")
	name = capName(name, maxFilenameBytes)
	stem := name
	if i := strings.IndexByte(name, '.'); i >= 0 {
		stem = name[:i]
	}
	if reservedNames[strings.ToUpper(strings.TrimRight(stem, " "))] {
		name = "_" + name
	}
	if name == "" {
		return "attachment"
	}
	return name
}

// capName shortens name to at most max bytes on a rune boundary, keeping a
// short extension.
func capName(name string, max int) string {
	if len(name) <= max {
		return name
	}
	ext := filepath.Ext(name)
	if len(ext) > 20 || len(ext) >= max {
		ext = ""
	}
	stem := name[:len(name)-len(ext)]
	stem = stem[:max-len(ext)]
	for !utf8.ValidString(stem) {
		stem = stem[:len(stem)-1]
	}
	return strings.TrimRight(stem, ". ") + ext
}

// destPath validates dir and returns the full target path for name.
func destPath(dir, name string) (string, error) {
	if dir == "" || !filepath.IsAbs(dir) {
		return "", errors.New("destination folder must be an absolute path")
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("destination folder: %w", err)
	}
	if !fi.IsDir() {
		return "", errors.New("destination is not a folder")
	}
	return filepath.Join(filepath.Clean(dir), SanitizeFilename(name)), nil
}

// checkTarget refuses a symlink always, and an existing file unless
// overwrite is set (and then only a regular file may be replaced).
func checkTarget(final string, overwrite bool) error {
	fi, err := os.Lstat(final)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	if !overwrite {
		return ErrExists
	}
	if !fi.Mode().IsRegular() {
		return errors.New("destination exists and is not a regular file")
	}
	return nil
}

// WriteFileSafe streams r into dir under the sanitized form of name and
// returns the final path (also on ErrExists, so the caller can show it).
//
// It never opens or runs the file, creates it with mode 0600, and writes to a
// temporary file in dir first, so a failed or cut-off download leaves nothing
// behind. Without overwrite an existing file (ErrExists) is never touched and
// the final step cannot clobber one even in a race (hard link, or O_EXCL). A
// symbolic link at the target is always refused (ErrSymlink). At most
// maxAttachmentBytes are written (ErrTooLarge).
func WriteFileSafe(dir, name string, r io.Reader, overwrite bool) (string, error) {
	final, err := destPath(dir, name)
	if err != nil {
		return "", err
	}
	if err := checkTarget(final, overwrite); err != nil {
		return final, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(final), ".thundergopher-*.part")
	if err != nil {
		return final, err
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return final, err
	}
	n, err := io.Copy(tmp, io.LimitReader(r, maxAttachmentBytes+1))
	if err != nil {
		return final, fmt.Errorf("writing attachment: %w", err)
	}
	if n > maxAttachmentBytes {
		return final, ErrTooLarge
	}
	if err := tmp.Close(); err != nil {
		return final, err
	}
	done = true
	defer os.Remove(tmpName)

	// Re-check right before publishing: the folder may have changed.
	if err := checkTarget(final, overwrite); err != nil {
		return final, err
	}
	if overwrite {
		// rename replaces a symlink itself, it never follows it.
		return final, os.Rename(tmpName, final)
	}
	err = os.Link(tmpName, final)
	if err == nil {
		return final, nil
	}
	if errors.Is(err, fs.ErrExist) {
		return final, ErrExists
	}
	// No hard links here (some file systems): create exclusively and copy.
	return final, copyExclusive(tmpName, final)
}

func copyExclusive(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return ErrExists
	}
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

// SaveAttachment downloads attachment number index of message uid in folder
// into destDir and returns the path written. The attachment is streamed from
// the server through the transfer decoder straight to a temporary file; it is
// never held in memory. The file is never opened or executed. validity must
// be the UIDVALIDITY the caller saw (Message.UIDValidity); a mismatch returns
// ErrUIDValidity and nothing is fetched. See WriteFileSafe for the rules on
// existing files and symlinks (overwrite=true only after the person agreed).
func SaveAttachment(a Account, folder string, uid, validity uint32, index int, destDir string, overwrite bool) (string, error) {
	c, err := dialTimeout(a, attachTimeout)
	if err != nil {
		return "", fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	defer c.Close()
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		return "", fmt.Errorf("login: %w", err)
	}
	defer func() { c.Logout().Wait() }()

	box, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return "", fmt.Errorf("select: %w", err)
	}
	if validity == 0 || box.UIDValidity != validity {
		return "", ErrUIDValidity
	}

	uidSet := imap.UIDSetNum(imap.UID(uid))
	msgs, err := c.Fetch(uidSet, &imap.FetchOptions{
		UID:           true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
	}).Collect()
	if err != nil {
		return "", fmt.Errorf("fetch: %w", err)
	}
	if len(msgs) == 0 {
		return "", fmt.Errorf("message %d not found", uid)
	}
	h, p := findTextParts(msgs[0].BodyStructure)
	atts := listAttachments(msgs[0].BodyStructure, h, p)
	if index < 0 || index >= len(atts) {
		return "", ErrNoAttachment
	}
	att := atts[index]

	// Fail early on an existing file, before any download.
	final, err := destPath(destDir, att.Filename)
	if err != nil {
		return "", err
	}
	if err := checkTarget(final, overwrite); err != nil {
		return final, err
	}

	sec := &imap.FetchItemBodySection{Specifier: imap.PartSpecifierNone, Part: att.path, Peek: true}
	fc := c.Fetch(uidSet, &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{sec}})
	defer fc.Close()
	md := fc.Next()
	if md == nil {
		return "", errors.New("attachment not found")
	}
	for {
		item := md.Next()
		if item == nil {
			return "", errors.New("attachment not found")
		}
		bs, ok := item.(imapclient.FetchItemDataBodySection)
		if !ok {
			continue
		}
		r, err := transferDecoder(att.enc, bs.Literal)
		if err != nil {
			return "", err
		}
		return WriteFileSafe(destDir, att.Filename, r, overwrite)
	}
}

func transferDecoder(enc string, r io.Reader) (io.Reader, error) {
	switch enc {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, r), nil
	case "quoted-printable":
		return quotedprintable.NewReader(r), nil
	case "", "7bit", "8bit", "binary":
		return r, nil
	}
	return nil, fmt.Errorf("unsupported transfer encoding %q", enc)
}
