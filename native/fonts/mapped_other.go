//go:build !linux

package fonts

import (
	"errors"

	tfont "github.com/go-text/typesetting/font"
)

// loadMapped is only implemented on Linux; elsewhere fontscan's heap copy is used.
func loadMapped(string, int) (*tfont.Font, error) { return nil, errors.New("fonts: no mapping") }
