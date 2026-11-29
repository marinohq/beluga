// Package system is the operating system's keyring (Secret Service, macOS Keychain, Windows Credential Manager). It is
// apart from package keyring so that the Android core, which uses the Android Keystore, doesn't link it.
package system

import (
	"errors"

	zalando "github.com/zalando/go-keyring"

	"github.com/marinohq/beluga/beluga-go/internal/keyring"
)

// service names Beluga's entries; the account is the data directory, so several nodes on one machine keep separate
// keys.
const service = "beluga"

// Keyring implements keyring.Keyring.
type Keyring struct{}

// Get implements keyring.Keyring.
func (Keyring) Get(account string) (string, error) {
	v, err := zalando.Get(service, account)
	if errors.Is(err, zalando.ErrNotFound) {
		return "", keyring.ErrNotFound
	}
	return v, err
}

// Set implements keyring.Keyring.
func (Keyring) Set(account, secret string) error { return zalando.Set(service, account, secret) }

// Delete implements keyring.Keyring.
func (Keyring) Delete(account string) error {
	if err := zalando.Delete(service, account); err != nil && !errors.Is(err, zalando.ErrNotFound) {
		return err
	}
	return nil
}
