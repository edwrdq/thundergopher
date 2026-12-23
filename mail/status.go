package mail

import (
	"fmt"
	"slices"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// maxStatusNames bounds how many folders one FolderStatus call asks about.
const maxStatusNames = 500

// FolderCount is the result of IMAP STATUS for one folder.
type FolderCount struct {
	Name        string
	Unread      uint32 // STATUS UNSEEN
	Total       uint32 // STATUS MESSAGES
	UIDValidity uint32
	// Err is set when the server refused STATUS for this folder; the other
	// folders are still filled in.
	Err error
}

// FolderStatus asks for UNSEEN, MESSAGES and UIDVALIDITY of each folder with
// IMAP STATUS on one connection. It selects nothing and fetches no messages.
// The result is in the order of names (at most 500 are used).
func FolderStatus(a Account, names []string) ([]FolderCount, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if len(names) > maxStatusNames {
		names = names[:maxStatusNames]
	}
	c, err := dialTimeout(a, callTimeout)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	defer c.Close()
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	defer func() { c.Logout().Wait() }()

	opts := &imap.StatusOptions{NumMessages: true, NumUnseen: true, UIDValidity: true}
	cmds := make([]*imapclient.StatusCommand, len(names))
	for i, n := range names { // pipelined: all commands out, then all replies
		cmds[i] = c.Status(n, opts)
	}
	out := make([]FolderCount, len(names))
	for i, cmd := range cmds {
		out[i].Name = names[i]
		d, err := cmd.Wait()
		if err != nil {
			out[i].Err = err
			continue
		}
		if d.NumMessages != nil {
			out[i].Total = *d.NumMessages
		}
		if d.NumUnseen != nil {
			out[i].Unread = *d.NumUnseen
		}
		out[i].UIDValidity = d.UIDValidity
	}
	return out, nil
}

// Folder roles of FolderInfo.Role.
const (
	RoleInbox   = "inbox"
	RoleDrafts  = "drafts"
	RoleSent    = "sent"
	RoleTrash   = "trash"
	RoleArchive = "archive"
	RoleJunk    = "junk"
	RoleAll     = "all"
)

// FolderInfo is one selectable folder for a folder picker.
type FolderInfo struct {
	Name string
	// Role is one of the Role constants, or "" for an ordinary folder.
	Role string
	// Junk is set for every folder the server marks as junk. Only the first
	// of them has the role. See IsJunk.
	Junk bool
}

// IsJunk reports whether the folder is for spam.
//
// A folder also counts by its name, or by that of a folder it is in: servers
// without SPECIAL-USE say nothing else, and people make their own. A name that
// only sounds like one counts too, as nothing is lost by being careful there.
func (f FolderInfo) IsJunk() bool {
	if f.Junk || f.Role == RoleJunk {
		return true
	}
	name := strings.ToLower(f.Name)
	return slices.ContainsFunc(junkWords, func(w string) bool { return strings.Contains(name, w) })
}

var junkWords = []string{"spam", "junk", "bulk", "indésirable", "no deseado", "unerwünscht", "indesiderata",
	"ongewenst", "lixo eletr", "não solicitado", "skräppost", "roskaposti", "søppelpost", "uønsket", "wiadomości-śmieci",
	"нежелательн", "спам", "垃圾", "迷惑メール", "스팸"}

// ListFolders returns every selectable folder (LIST "*"): INBOX first, then
// the special ones (drafts, sent, archive, all, junk, trash), then the rest
// by name. Roles come from the same discovery as DiscoverFolders
// (SPECIAL-USE first, then well-known names). It also refreshes that cache.
func ListFolders(a Account) ([]FolderInfo, error) {
	c, err := dialTimeout(a, callTimeout)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	defer c.Close()
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	defer func() { c.Logout().Wait() }()

	var opts *imap.ListOptions
	caps := c.Caps()
	if caps.Has(imap.CapSpecialUse) && caps.Has(imap.CapListExtended) {
		opts = &imap.ListOptions{ReturnSpecialUse: true}
	}
	boxes, err := c.List("", "*", opts).Collect()
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	entries := make([]ListEntry, 0, len(boxes))
	for _, b := range boxes {
		e := ListEntry{Name: b.Mailbox}
		for _, at := range b.Attrs {
			e.Attrs = append(e.Attrs, string(at))
		}
		entries = append(entries, e)
	}
	return buildFolderInfos(entries, a), nil
}

func buildFolderInfos(entries []ListEntry, a Account) []FolderInfo {
	f := ClassifyFolders(entries)
	if f != (Folders{}) {
		cachePut(folderKey(a), f)
	}
	roles := map[string]string{
		f.Drafts: RoleDrafts, f.Sent: RoleSent, f.Archive: RoleArchive,
		f.All: RoleAll, f.Junk: RoleJunk, f.Trash: RoleTrash,
	}
	delete(roles, "")
	rank := map[string]int{"": 7, RoleInbox: 0, RoleDrafts: 1, RoleSent: 2,
		RoleArchive: 3, RoleAll: 4, RoleJunk: 5, RoleTrash: 6}
	var out []FolderInfo
	for _, e := range entries {
		if e.Name == "" || hasAttr(e, `\Noselect`) || hasAttr(e, `\NonExistent`) {
			continue
		}
		fi := FolderInfo{Name: e.Name, Role: roles[e.Name], Junk: hasAttr(e, `\Junk`) || hasAttr(e, `\Spam`)}
		if strings.EqualFold(e.Name, "INBOX") {
			fi.Role = RoleInbox
		}
		out = append(out, fi)
	}
	slices.SortStableFunc(out, func(x, y FolderInfo) int {
		if rx, ry := rank[x.Role], rank[y.Role]; rx != ry {
			return rx - ry
		}
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return out
}

func hasAttr(e ListEntry, attr string) bool {
	return slices.ContainsFunc(e.Attrs, func(x string) bool { return strings.EqualFold(x, attr) })
}
