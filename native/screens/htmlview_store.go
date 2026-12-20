package screens

// Where the "open in browser" pages live and how they are removed again.
// Pages hold message content, so they are only written to a folder that is
// private to this user; the shared temp directory is never written to.

import (
	"errors"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

var (
	errPageDir    = errors.New("temporary folder is not private")
	errNoPageDir  = errors.New("no private folder for temporary pages")
	errPageClosed = errors.New("app is closing")
)

// The files a PageStore writes are p<pid>-<start time>-<random>.html, the
// start time being that of the writing process, so that a reused pid does not
// keep a page alive. Earlier builds wrote p<pid>-<random>.html. Neither name
// carries anything from the message.
var (
	pageFileRe    = regexp.MustCompile(`^p([0-9]+)-([0-9]+)-[0-9]+\.html$`)
	oldPageFileRe = regexp.MustCompile(`^p([0-9]+)-[0-9]+\.html$`)
)

// pageRoots are the directories page folders are looked for in. Empty means
// "not available".
type pageRoots struct {
	xdgRuntime string // $XDG_RUNTIME_DIR
	runUser    string // /run/user/<uid>
	userCache  string // os.UserCacheDir()
	// temps are shared temp directories. Earlier builds wrote there; now they
	// are only swept.
	temps []string
}

func defaultPageRoots() pageRoots {
	r := pageRoots{
		xdgRuntime: os.Getenv("XDG_RUNTIME_DIR"),
		runUser:    "/run/user/" + strconv.Itoa(os.Getuid()),
		temps:      []string{os.TempDir(), "/tmp"},
	}
	if c, err := os.UserCacheDir(); err == nil {
		r.userCache = c
	}
	return r
}

// PageStore writes the pages into a private folder and removes them again.
// Its methods are safe from any goroutine.
type PageStore struct {
	mu     sync.Mutex
	roots  pageRoots
	uid    int
	pid    int
	start  string // this process's start time, "0" if unknown
	closed bool
}

// NewPageStore makes the store for this process. Nothing is created until the
// first write.
func NewPageStore() *PageStore { return newPageStore(defaultPageRoots()) }

func newPageStore(r pageRoots) *PageStore {
	abs := func(p string) string {
		if !filepath.IsAbs(p) {
			return ""
		}
		return filepath.Clean(p)
	}
	r.xdgRuntime, r.runUser, r.userCache = abs(r.xdgRuntime), abs(r.runUser), abs(r.userCache)
	s := &PageStore{roots: r, uid: os.Getuid(), pid: os.Getpid(), start: "0"}
	if p, ok := procStat(s.pid); ok {
		s.start = p.start
	}
	return s
}

// runtimeSub is the folder name inside a runtime or temp directory. The uid
// keeps users apart in a shared /tmp.
func (s *PageStore) runtimeSub() string { return "thundergopher-html-" + strconv.Itoa(s.uid) }

// ownedBy says whether fi belongs to user uid. Unknown ownership is "no".
func ownedBy(fi fs.FileInfo, uid int) bool {
	v := reflect.ValueOf(fi.Sys())
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return false
	}
	f := v.Elem().FieldByName("Uid")
	return f.IsValid() && f.CanUint() && f.Uint() == uint64(uid)
}

// checkPrivate refuses anything but a real directory (not a symlink) that is
// ours and mode 0700. Nothing is ever repaired.
func (s *PageStore) checkPrivate(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode().Perm() != 0o700 || !ownedBy(fi, s.uid) {
		return errPageDir
	}
	return nil
}

// ours reports a directory of ours that nobody else can write to.
func (s *PageStore) ours(fi fs.FileInfo) bool {
	return fi.IsDir() && fi.Mode().Perm()&0o022 == 0 && ownedBy(fi, s.uid)
}

// mkdirPrivate makes dir with mode 0700 if it does not exist.
func mkdirPrivate(dir string) error {
	switch err := os.Mkdir(dir, 0o700); {
	case err == nil:
		// Only for a folder made just now: undo a strict umask.
		return os.Chmod(dir, 0o700)
	case !errors.Is(err, fs.ErrExist):
		return err
	}
	return nil
}

// cacheDirs returns <cache>/thundergopher and <cache>/thundergopher/html.
func (s *PageStore) cacheDirs() (app, html string) {
	app = filepath.Join(s.roots.userCache, "thundergopher")
	return app, filepath.Join(app, "html")
}

// writeDir picks and checks the folder to write into: a runtime directory
// (0700, ours), else the user cache. A planted or wrong-mode page folder is an
// error, not a reason to look further.
func (s *PageStore) writeDir() (string, error) {
	for _, base := range []string{s.roots.xdgRuntime, s.roots.runUser} {
		if base == "" || s.checkPrivate(base) != nil {
			continue
		}
		dir := filepath.Join(base, s.runtimeSub())
		if err := mkdirPrivate(dir); err != nil {
			return "", err
		}
		return dir, s.checkPrivate(dir)
	}
	cache := s.roots.userCache
	if cache == "" || os.MkdirAll(cache, 0o700) != nil {
		return "", errNoPageDir
	}
	// The cache directory itself may be a symlink the user set up.
	if fi, err := os.Stat(cache); err != nil || !s.ours(fi) {
		return "", errNoPageDir
	}
	// <cache>/thundergopher is shared with other parts of the app, so it may
	// be 0755; the html folder inside it is what must be 0700.
	app, dir := s.cacheDirs()
	if err := mkdirPrivate(app); err != nil {
		return "", err
	}
	if fi, err := os.Lstat(app); err != nil || !s.ours(fi) {
		return "", errPageDir
	}
	if err := mkdirPrivate(dir); err != nil {
		return "", err
	}
	return dir, s.checkPrivate(dir)
}

// write stores one page in a new 0600 file and returns its path.
func (s *PageStore) write(page string) (path string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errPageClosed
	}
	dir, err := s.writeDir()
	if err != nil {
		return "", err
	}
	// CreateTemp opens with O_EXCL, so it never follows a planted link.
	f, err := os.CreateTemp(dir, "p"+strconv.Itoa(s.pid)+"-"+s.start+"-*.html")
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(f.Name())
			path = ""
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		return "", err
	}
	if _, err := f.WriteString(page); err != nil {
		return "", err
	}
	return f.Name(), nil
}

// pageDirs lists every folder that may hold pages and passes the checks.
func (s *PageStore) pageDirs() []string {
	var dirs []string
	add := func(dir string) {
		if !slices.Contains(dirs, dir) && s.checkPrivate(dir) == nil {
			dirs = append(dirs, dir)
		}
	}
	for _, base := range append([]string{s.roots.xdgRuntime, s.roots.runUser}, s.roots.temps...) {
		if filepath.IsAbs(base) {
			add(filepath.Join(base, s.runtimeSub()))
		}
	}
	if s.roots.userCache != "" {
		app, dir := s.cacheDirs()
		if fi, err := os.Lstat(app); err == nil && s.ours(fi) {
			add(dir)
		}
	}
	return dirs
}

// remove deletes the files in every page folder that drop selects.
func (s *PageStore) remove(drop func(name string) bool) {
	for _, dir := range s.pageDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if drop(e.Name()) {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}

// pagePid returns the pid in a page file name of either form; start is empty
// for the old form.
func pagePid(name string) (pid int, start string, ok bool) {
	m := pageFileRe.FindStringSubmatch(name)
	if m != nil {
		start = m[2]
	} else if m = oldPageFileRe.FindStringSubmatch(name); m == nil {
		return 0, "", false
	}
	pid, err := strconv.Atoi(m[1])
	return pid, start, err == nil
}

type procInfo struct{ comm, start string }

// procStat reads a live process from /proc/<pid>/stat (Linux). A missing
// process and a zombie are both "not there".
func procStat(pid int) (procInfo, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procInfo{}, false
	}
	return parseProcStat(string(b))
}

// parseProcStat parses "pid (comm) state ... starttime ...". comm may itself
// hold spaces and parentheses, so fields are counted after the last ')'.
// starttime is field 22.
func parseProcStat(s string) (procInfo, bool) {
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return procInfo{}, false
	}
	f := strings.Fields(s[end+1:]) // f[0] is field 3
	if len(f) < 20 || f[0] == "Z" || f[0] == "X" {
		return procInfo{}, false
	}
	return procInfo{comm: s[open+1 : end], start: f[19]}, true
}

// stale says whether the process that wrote a page is gone.
func stale(pid int, start string) bool {
	p, ok := procStat(pid)
	switch {
	case !ok:
		return true
	case start != "":
		return p.start != start
	}
	// Old names have no start time: keep the page only if the pid still
	// belongs to this app (comm is cut to 15 bytes).
	return !strings.HasPrefix(p.comm, "thundergopher")
}

// Sweep is the startup cleanup: it deletes pages left by instances that are
// gone (a crash, a kill, a reboot), in every folder a build may have used. A
// second running instance keeps its files.
func (s *PageStore) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove(func(name string) bool {
		pid, start, ok := pagePid(name)
		// Called before the first write, so our own pid means a leftover.
		return ok && (pid == s.pid || stale(pid, start))
	})
}

// Close is the exit cleanup: it deletes this instance's pages and refuses any
// later write, including one already on its way.
func (s *PageStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.remove(func(name string) bool {
		pid, _, ok := pagePid(name)
		return ok && pid == s.pid
	})
}

// CloseOnSignal makes SIGINT, SIGTERM and SIGHUP remove this instance's pages
// and then exit with status 128+signal. SIGKILL and a crash cannot be caught;
// the next start sweeps those up.
func (s *PageStore) CloseOnSignal() {
	sigs := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // leave nohup alone
		sigs = append(sigs, syscall.SIGHUP)
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, sigs...)
	go func() {
		sig := <-ch
		s.Close()
		code := 1
		if n, ok := sig.(syscall.Signal); ok {
			code = 128 + int(n)
		}
		os.Exit(code)
	}()
}
