package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/edwrdq/thundergopher/mail"
)

// DefaultDownloadDir picks the folder attachments go to when the person set
// none: $XDG_DOWNLOAD_DIR (an absolute path, "$HOME" allowed as prefix), else
// <home>/Downloads. It is pure: getenv and home are passed in, and nothing is
// created or read. It returns "" when neither gives an absolute path.
func DefaultDownloadDir(getenv func(string) string, home string) string {
	if v := strings.TrimSpace(getenv("XDG_DOWNLOAD_DIR")); v != "" {
		if rest, ok := strings.CutPrefix(v, "$HOME"); ok && home != "" {
			v = home + rest
		}
		if filepath.IsAbs(v) {
			return filepath.Clean(v)
		}
	}
	if home != "" && filepath.IsAbs(home) {
		return filepath.Join(home, "Downloads")
	}
	return ""
}

// DownloadDir is the folder SaveAttachment uses by default: the DownloadDir
// setting if set, else DefaultDownloadDir. The folder is not created here.
func (s *Service) DownloadDir() (string, error) {
	st, err := s.LoadSettings()
	if err != nil {
		return "", err
	}
	if st.DownloadDir != "" {
		if !filepath.IsAbs(st.DownloadDir) {
			return "", errors.New("download folder setting must be an absolute path")
		}
		return filepath.Clean(st.DownloadDir), nil
	}
	home, _ := os.UserHomeDir()
	d := DefaultDownloadDir(os.Getenv, home)
	if d == "" {
		return "", errors.New("no download folder: set one in settings")
	}
	return d, nil
}

// SaveAttachment saves attachment number index (mail.Attachment.Index) of a
// message to destDir, or to DownloadDir() when destDir is empty (that folder
// is created if missing). It returns the path written. The file is created
// 0600, never opened or run. An existing file is not replaced
// (mail.ErrExists) unless overwrite is true, which the UI passes only after
// the person confirmed; a symlink target is always refused. validity is the
// UIDValidity of the opened message.
func (s *Service) SaveAttachment(email, folder string, validity, uid uint32, index int, destDir string, overwrite bool) (string, error) {
	a, err := s.resolve(email)
	if err != nil {
		return "", err
	}
	if destDir == "" {
		if destDir, err = s.DownloadDir(); err != nil {
			return "", err
		}
		if err := os.MkdirAll(destDir, 0o755); err != nil {
			return "", err
		}
	}
	return mail.SaveAttachment(a, folder, uid, validity, index, destDir, overwrite)
}
