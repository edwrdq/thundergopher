package mail

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/emersion/go-imap/v2"
)

// Folders names the special mailboxes of one account. An empty field means
// the account has no such mailbox (or it could not be recognised).
type Folders struct {
	Drafts  string
	Sent    string
	Trash   string
	Archive string
	Junk    string
	All     string
}

// ListEntry is one mailbox from an IMAP LIST reply. Attrs are the raw
// attribute names, such as `\Drafts` or `\HasNoChildren`, in any case.
type ListEntry struct {
	Name  string
	Attrs []string
}

// byName are the fallback names, lower case, tried only when no mailbox
// carries the SPECIAL-USE attribute (RFC 6154) for that role. Only the
// whole mailbox name matches (after dropping a leading "INBOX." or "INBOX/"),
// never the last part of a deeper path such as "Work/Drafts".
var byName = map[string][]string{
	`\drafts`: {"drafts", "draft", "[gmail]/drafts", "[google mail]/drafts"},
	`\sent`: {"sent", "sent items", "sent mail", "sent messages",
		"[gmail]/sent mail", "[google mail]/sent mail"},
	`\trash`: {"trash", "deleted items", "deleted messages", "bin",
		"[gmail]/trash", "[google mail]/trash", "[gmail]/bin", "[google mail]/bin"},
	`\archive`: {"archive", "archives"},
	`\junk`: {"junk", "spam", "junk e-mail", "junk email", "bulk mail",
		"[gmail]/spam", "[google mail]/spam"},
	`\all`: {"[gmail]/all mail", "[google mail]/all mail", "all mail"},
}

// ClassifyFolders picks the special mailboxes from a LIST result: by
// SPECIAL-USE attribute first, then by well-known names. Unselectable
// mailboxes are never chosen. It is pure.
func ClassifyFolders(list []ListEntry) Folders {
	var f Folders
	slot := map[string]*string{
		`\drafts`: &f.Drafts, `\sent`: &f.Sent, `\trash`: &f.Trash,
		`\archive`: &f.Archive, `\junk`: &f.Junk, `\all`: &f.All,
	}
	usable := func(e ListEntry) bool {
		for _, a := range e.Attrs {
			if strings.EqualFold(a, `\Noselect`) || strings.EqualFold(a, `\NonExistent`) {
				return false
			}
		}
		return e.Name != ""
	}
	for _, e := range list {
		if !usable(e) {
			continue
		}
		for _, a := range e.Attrs {
			a = strings.ToLower(a)
			if a == `\spam` {
				a = `\junk`
			}
			if p, ok := slot[a]; ok && *p == "" {
				*p = e.Name
			}
		}
	}
	for role, p := range slot {
		if *p != "" {
			continue
		}
	next:
		for _, want := range byName[role] {
			for _, e := range list {
				if usable(e) && strings.EqualFold(trimInbox(e.Name), want) {
					*p = e.Name
					break next
				}
			}
		}
	}
	return f
}

func trimInbox(name string) string {
	if len(name) > 6 && strings.EqualFold(name[:5], "INBOX") && (name[5] == '.' || name[5] == '/') {
		return name[6:]
	}
	return name
}

// maxFolderCache bounds the folder cache: a person has a handful of
// accounts, so the oldest entry is dropped beyond this.
const maxFolderCache = 8

var folderCache struct {
	mu    sync.Mutex
	order []string // oldest first
	m     map[string]Folders
}

// folderKey identifies an account by server and user, never by password.
func folderKey(a Account) string { return a.Host + "\x00" + a.User }

// DiscoverFolders finds the special mailboxes of a with IMAP LIST. The result
// is cached per account (server and user) until InvalidateFolders. It only
// reads the mailbox list; nothing is created, moved or changed.
func DiscoverFolders(a Account) (Folders, error) {
	key := folderKey(a)
	folderCache.mu.Lock()
	f, ok := folderCache.m[key]
	folderCache.mu.Unlock()
	if ok {
		return f, nil
	}

	c, err := dialTimeout(a, callTimeout)
	if err != nil {
		return Folders{}, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	defer c.Close()
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		return Folders{}, fmt.Errorf("login: %w", err)
	}
	defer func() { c.Logout().Wait() }()

	var opts *imap.ListOptions
	caps := c.Caps()
	if caps.Has(imap.CapSpecialUse) && caps.Has(imap.CapListExtended) {
		opts = &imap.ListOptions{ReturnSpecialUse: true}
	}
	boxes, err := c.List("", "*", opts).Collect()
	if err != nil {
		return Folders{}, fmt.Errorf("list: %w", err)
	}
	entries := make([]ListEntry, 0, len(boxes))
	for _, b := range boxes {
		e := ListEntry{Name: b.Mailbox}
		for _, at := range b.Attrs {
			e.Attrs = append(e.Attrs, string(at))
		}
		entries = append(entries, e)
	}
	f = ClassifyFolders(entries)

	if f != (Folders{}) {
		cachePut(key, f)
	}
	return f, nil
}

func cachePut(key string, f Folders) {
	folderCache.mu.Lock()
	defer folderCache.mu.Unlock()
	if folderCache.m == nil {
		folderCache.m = make(map[string]Folders)
	}
	if _, have := folderCache.m[key]; !have {
		folderCache.order = append(folderCache.order, key)
		if len(folderCache.order) > maxFolderCache {
			delete(folderCache.m, folderCache.order[0])
			folderCache.order = folderCache.order[1:]
		}
	}
	folderCache.m[key] = f
}

// InvalidateFolders forgets the cached folders of one account.
func InvalidateFolders(a Account) {
	key := folderKey(a)
	folderCache.mu.Lock()
	defer folderCache.mu.Unlock()
	delete(folderCache.m, key)
	folderCache.order = slices.DeleteFunc(folderCache.order, func(k string) bool { return k == key })
}

// InvalidateAllFolders forgets every cached folder set.
func InvalidateAllFolders() {
	folderCache.mu.Lock()
	defer folderCache.mu.Unlock()
	folderCache.m, folderCache.order = nil, nil
}
