package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Settings are native-UI settings, stored apart from config.json so the Wails
// app is unaffected.
type Settings struct {
	Theme string `json:"theme"`
	// MarkReadOnOpen makes Open set \Seen after a message was read. Default
	// false: opening a message leaves it unread.
	MarkReadOnOpen bool `json:"mark_read_on_open,omitempty"`
	// DownloadDir is where attachments are saved. Empty means the default
	// (see DefaultDownloadDir). It must be an absolute path.
	DownloadDir string `json:"download_dir,omitempty"`
	// HTMLView opens messages that have HTML in the HTML view. Default false:
	// plain text, and the H key switches.
	HTMLView bool `json:"html_view,omitempty"`
	// RemotePictures lets the HTML view fetch the pictures of a message from
	// the internet. Default false: it tells the sender that the message was
	// opened, when, and from which IP address.
	RemotePictures bool `json:"remote_pictures,omitempty"`
}

func settingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "thundergopher", "native.json"), nil
}

// LoadSettings returns the zero value when the file does not exist.
// Unknown JSON fields are ignored.
func (s *Service) LoadSettings() (Settings, error) {
	var st Settings
	path, err := settingsPath()
	if err != nil {
		return st, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("read settings: %w", err)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return Settings{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return st, nil
}

// SaveSettings writes atomically (tmp + rename) with mode 0600.
func (s *Service) SaveSettings(st Settings) error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
