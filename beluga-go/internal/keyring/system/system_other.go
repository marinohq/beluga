//go:build !linux

package system

import (
	"errors"
	"fmt"
	"runtime"

	zalando "github.com/zalando/go-keyring"

	"github.com/marinohq/beluga/beluga-go/internal/keyring"
)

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

// Durable implements keyring.Keyring: the Keychain and the Credential Manager keep entries across logouts. On other
// systems (BSD) nothing is known about who serves the Secret Service, so nothing is kept there by itself.
func (k Keyring) Durable() (keyring.Store, error) {
	switch runtime.GOOS {
	case "darwin", "windows":
		return store{k}, nil
	}
	return nil, fmt.Errorf("%w: unknown on %s", keyring.ErrUnavailable, runtime.GOOS)
}

type store struct{ Keyring }

func (store) Close() error { return nil }
