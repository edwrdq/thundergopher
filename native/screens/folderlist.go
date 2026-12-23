package screens

import (
	"slices"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

// inboxName is the IMAP name of the inbox, the folder shown by default.
const inboxName = "INBOX"

// maxStatusFolders is how many folders get an unread count. The folders
// panel scrolls, but STATUS is only asked for the first ones (the special
// folders come first), so one visit never fires hundreds of requests.
const maxStatusFolders = 40

// folderLabel is the text shown for a folder: its role name, or its own name.
func folderLabel(f mail.FolderInfo) string {
	switch f.Role {
	case mail.RoleInbox:
		return "inbox"
	case mail.RoleDrafts:
		return "drafts"
	case mail.RoleSent:
		return "sent"
	case mail.RoleArchive:
		return "archive"
	case mail.RoleAll:
		return "all mail"
	case mail.RoleJunk:
		return "junk"
	case mail.RoleTrash:
		return "trash"
	}
	return f.Name
}

// listFolder is the folder the list on screen belongs to. The combined inbox
// and search results are always INBOX.
func (a *App) listFolder() string {
	if a.all || a.query != "" || a.folder == "" {
		return inboxName
	}
	return a.folder
}

// folderInfo finds a discovered folder by name.
func (a *App) folderInfo(name string) (mail.FolderInfo, bool) {
	for _, f := range a.folders {
		if f.Name == name {
			return f, true
		}
	}
	return mail.FolderInfo{}, false
}

// inTrash says whether the list on screen is the account's Trash folder.
func (a *App) inTrash() bool {
	if a.all || a.query != "" {
		return false
	}
	f, ok := a.folderInfo(a.listFolder())
	return ok && f.Role == mail.RoleTrash
}

// folderTitle is the short name of what the list shows ("inbox", "trash",
// "Projects", "all accounts", "results").
func (a *App) folderTitle() string {
	switch {
	case a.all:
		return "all accounts"
	case a.query != "":
		return "results"
	}
	if f, ok := a.folderInfo(a.listFolder()); ok {
		return folderLabel(f)
	}
	if a.listFolder() == inboxName {
		return "inbox"
	}
	return a.listFolder()
}

// dropFolders forgets the folder list and the counts (account changed, or
// the combined inbox is shown). Late answers are dropped by their generation.
func (a *App) dropFolders() {
	a.foldersGen++
	a.countsGen++
	a.folders, a.counts, a.foldersOf = nil, nil, ""
	a.foldersLoading, a.countsLoading = false, false
}

// ensureFolders loads the active account's folders when they are not the
// ones held. Called whenever the account on screen may have changed.
func (a *App) ensureFolders() {
	if a.all || a.active == "" {
		a.dropFolders()
		return
	}
	if a.foldersOf != config.Normalize(a.active) {
		a.loadFolders()
	}
}

// loadFolders asks the backend for the folder list of the active account on a
// goroutine, then for the counts. Only the newest request may land.
func (a *App) loadFolders() {
	a.dropFolders()
	if a.all || a.active == "" {
		return
	}
	a.foldersLoading = true
	gen, email := a.foldersGen, a.active
	go func() {
		fs, err := a.be.ListFolders(email)
		a.post(func() { a.applyFolders(gen, email, fs, err) })
	}()
}

func (a *App) applyFolders(gen int, email string, fs []mail.FolderInfo, err error) {
	if gen != a.foldersGen || a.all || !sameAccount(email, a.active) {
		return
	}
	a.foldersLoading = false
	if err != nil {
		// The panel falls back to its one inbox entry; no message needed.
		return
	}
	a.folders = fs
	a.foldersOf = config.Normalize(email)
	if v := &a.reader.html; v.remote != nil {
		v.stale = true // its pictures may have waited for the list
	}
	a.refreshCounts()
}

func sameAccount(x, y string) bool { return config.Normalize(x) == config.Normalize(y) }

// refreshCounts asks for the unread counts of the visible folders (the
// selected account only) on a goroutine. Counts are never cached across
// accounts: dropFolders clears them.
func (a *App) refreshCounts() {
	if a.all || a.active == "" || len(a.folders) == 0 {
		return
	}
	names := make([]string, 0, min(len(a.folders), maxStatusFolders))
	for _, f := range a.folders[:min(len(a.folders), maxStatusFolders)] {
		names = append(names, f.Name)
	}
	a.countsGen++
	a.countsLoading = true
	gen, email := a.countsGen, a.active
	go func() {
		res, err := a.be.FolderStatus(email, names)
		a.post(func() { a.applyCounts(gen, email, res, err) })
	}()
}

func (a *App) applyCounts(gen int, email string, res []mail.FolderCount, err error) {
	if gen != a.countsGen || a.all || !sameAccount(email, a.active) {
		return // stale: another account, another request, or the combined view
	}
	a.countsLoading = false
	if err != nil {
		return // keep what is shown
	}
	m := make(map[string]mail.FolderCount, len(res))
	for _, c := range res {
		if c.Err == nil {
			m[c.Name] = c
		}
	}
	a.counts = m
}

// setFolder shows another folder of the active account.
func (a *App) setFolder(name string) {
	if !a.guard(func() { a.setFolder(name) }) {
		return
	}
	a.view = viewMail
	if a.active == "" {
		return
	}
	if !a.all && a.query == "" && name == a.folder {
		return
	}
	a.all, a.folder = false, name
	a.setQuery("")
	a.closeMessage()
	a.reloadList()
	a.refreshCounts()
}

// cycleFolder is "g n" / "g p".
func (a *App) cycleFolder(dir int) {
	n := len(a.folders)
	if a.all || a.active == "" || n == 0 {
		a.say("E: no folders to switch between (pick one account first)", true)
		return
	}
	i := slices.IndexFunc(a.folders, func(f mail.FolderInfo) bool { return f.Name == a.listFolder() })
	if i < 0 {
		i = 0
	} else {
		i = (i + dir + n) % n
	}
	a.setFolder(a.folders[i].Name)
}
