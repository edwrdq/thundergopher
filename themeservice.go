package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ThemeService struct{}

func (t *ThemeService) ThemesDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "thundergopher", "themes")
	if err := os.MkdirAll(dir, 0o7555); err != nil {
		return "", err
	}
	return dir, nil
}

func (t *ThemeService) ListThemes() ([]string, error) {
	dir, err := t.ThemesDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".css") {
			names = append(names, strings.TrimSuffix(e.Name(), ".css"))
		}
	}
	return names, nil
}

func (t *ThemeService) LoadTheme(name string) (string, error) {
	if name == "" || name != filepath.Base(name) || strings.Contains(name, "..") {
		return "", fmt.Errorf("Invalid theme name %q", name)
	}
	dir, err := t.ThemesDir()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(dir, name+".css"))
	if err != nil {
		return "", fmt.Errorf("loading theme %q: %w", name, err)
	}
	return string(data), nil
}
