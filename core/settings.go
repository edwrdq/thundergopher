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
