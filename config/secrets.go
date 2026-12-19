package config

import (
	"errors"
	"fmt"

	keyring "github.com/zalando/go-keyring"
)

const keyringService = "thundergopher"

func SetPassword(email, password string) error {
	if err := keyring.Set(keyringService, email, password); err != nil {
		return fmt.Errorf("save password to keyring: %w", err)
	}
	return nil
}

func Password(email string) (string, error) {
	password, err := keyring.Get(keyringService, email)
	if err != nil {
		return "", fmt.Errorf("read password from keyring: %w", err)
	}
	return password, nil
}

func HasPassword(email string) (bool, error) {
	_, err := Password(email)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, keyring.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// DeletePassword removes the stored password. A missing entry counts as success.
// Other helpers here take the email as given (callers normalize), but we
// normalize defensively so a differently-cased email still hits the stored key.
func DeletePassword(email string) error {
	err := keyring.Delete(keyringService, Normalize(email))
	// errors.Is sees through %w wrapping, so it matches the sentinel reliably.
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("delete password from keyring: %w", err)
	}
	return nil
}
