package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	zalando "github.com/zalando/go-keyring"

	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/keyring"
	"github.com/marinohq/beluga/beluga-go/internal/keyring/system"
)

func TestResolveKey(t *testing.T) {
	zalando.MockInit() // in-memory keyring: no D-Bus, no Keychain
	kr, dir := system.Keyring{}, t.TempDir()
	if _, err := resolveKey(kr, dir, nil, true, false); err == nil {
		t.Fatal("--remember-passphrase without a passphrase accepted")
	}
	if k, err := resolveKey(kr, dir, []byte("long sentence"), true, false); err != nil || string(k.Passphrase) != "long sentence" {
		t.Fatalf("remember: %v", err)
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := id.SaveEncrypted(filepath.Join(dir, "identity.cbor"), []byte("long sentence"), identity.DefaultKDF); err != nil {
		t.Fatal(err)
	}
	if k, err := resolveKey(kr, dir, nil, false, false); err != nil || string(k.Passphrase) != "long sentence" || k.Source != keyring.FromKeyring {
		t.Fatalf("not read back from the keyring: %v %v", k.Source, err)
	}
	if k, err := resolveKey(kr, t.TempDir(), nil, false, false); err != nil || string(k.Passphrase) == "long sentence" || k.Source != keyring.FromKeyring {
		t.Fatalf("another data directory: %v %v", k.Source, err)
	}
	if err := keyring.Forget(kr, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := kr.Get(dir); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("passphrase still in the keyring: %v", err)
	}
}

// A headless machine: no keyring at all. A new node starts; a protected one says why it can't.
func TestResolveKeyWithoutKeyring(t *testing.T) {
	zalando.MockInitWithError(errors.New("no D-Bus"))
	dir := t.TempDir()
	if k, err := resolveKey(system.Keyring{}, dir, nil, false, false); err != nil || k.Source != keyring.None {
		t.Fatalf("%v %v", k.Source, err)
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := id.SaveEncrypted(filepath.Join(dir, "identity.cbor"), []byte("x"), identity.DefaultKDF); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveKey(system.Keyring{}, dir, nil, false, false); exitCode(err) != client.ExitKey {
		t.Fatalf("%v", err)
	}
	if c := exitCode(fmt.Errorf("load: %w", identity.ErrPassphrase)); c != client.ExitKey {
		t.Fatalf("wrong passphrase: exit code %d", c)
	}
	if c := exitCode(errors.New("port in use")); c != 1 {
		t.Fatalf("exit code %d", c)
	}
}
