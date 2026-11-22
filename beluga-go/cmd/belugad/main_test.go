package main

import (
	"testing"

	"github.com/zalando/go-keyring"
)

func TestKeyringPassphrase(t *testing.T) {
	keyring.MockInit() // in-memory keyring: no D-Bus, no Keychain
	dir := t.TempDir()
	if got, err := keyringPassphrase(dir, nil, false, false); err != nil || got != nil {
		t.Fatalf("empty keyring: %q %v", got, err)
	}
	if _, err := keyringPassphrase(dir, nil, true, false); err == nil {
		t.Fatal("--remember-passphrase without a passphrase accepted")
	}
	if got, err := keyringPassphrase(dir, []byte("long sentence"), true, false); err != nil || string(got) != "long sentence" {
		t.Fatalf("remember: %q %v", got, err)
	}
	if got, _ := keyringPassphrase(dir, nil, false, false); string(got) != "long sentence" {
		t.Fatalf("not read back from the keyring: %q", got)
	}
	if got, _ := keyringPassphrase(t.TempDir(), nil, false, false); got != nil {
		t.Fatal("another data directory got this node's passphrase")
	}
	if _, err := keyringPassphrase(dir, nil, false, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := keyringPassphrase(dir, nil, false, false); got != nil {
		t.Fatal("passphrase still in the keyring after --forget-passphrase")
	}
}
