// Package audit writes the MCP server's call log: one JSON line per tool call,
// holding no message content, addresses or arguments.
package audit

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Entry is one logged call. Account is a configured label, or "-".
type Entry struct {
	Time       time.Time `json:"time"`
	Tool       string    `json:"tool"`
	Account    string    `json:"account"`
	Count      int       `json:"count"`
	OK         bool      `json:"ok"`
	DurationMS int64     `json:"duration_ms"`
}

// Log appends to one file. It reopens the file on every use, so a file that
// was removed or swapped is noticed.
type Log struct{ path string }

// DefaultPath is the log's location inside the user config directory.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "thundergopher", "mcp-audit.log"), nil
}

// Open creates the log if needed and checks that it can be appended to.
func Open(path string) (*Log, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	l := &Log{path: path}
	if err := l.Check(); err != nil {
		return nil, err
	}
	return l, nil
}

var errUnsafe = errors.New("audit log is not a regular file")

// open returns the log opened for appending with mode 0600. It refuses
// symlinks and anything that is not a regular file.
func (l *Log) open() (*os.File, error) {
	flags := os.O_WRONLY | os.O_APPEND
	before, err := os.Lstat(l.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// O_EXCL never follows a link that appeared in the meantime.
		f, err := os.OpenFile(l.path, flags|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			return l.open()
		}
		return f, err
	case err != nil:
		return nil, err
	case !before.Mode().IsRegular():
		return nil, errUnsafe
	}
	f, err := os.OpenFile(l.path, flags, 0o600)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		f.Close()
		return nil, errUnsafe
	}
	if after.Mode().Perm() != 0o600 {
		if err := f.Chmod(0o600); err != nil {
			f.Close()
			return nil, err
		}
	}
	return f, nil
}

// Check reports whether the log can currently be opened.
func (l *Log) Check() error {
	f, err := l.open()
	if err != nil {
		return err
	}
	return f.Close()
}

// Write appends one entry.
func (l *Log) Write(e Entry) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := l.open()
	if err != nil {
		return err
	}
	_, werr := f.Write(append(line, '\n'))
	return errors.Join(werr, f.Close())
}
