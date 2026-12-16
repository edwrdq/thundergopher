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
