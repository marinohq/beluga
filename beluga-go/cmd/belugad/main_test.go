package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/config"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/keyring"
	"github.com/marinohq/beluga/beluga-go/internal/node"
)

// memKeyring is a keyring in memory: no D-Bus, no Keychain.
type memKeyring map[string]string

func (k memKeyring) Get(a string) (string, error) {
	if v, ok := k[a]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}

func (k memKeyring) Set(a, v string) error           { k[a] = v; return nil }
func (k memKeyring) Delete(a string) error           { delete(k, a); return nil }
func (k memKeyring) Durable() (keyring.Store, error) { return k, nil }
func (k memKeyring) Close() error                    { return nil }

// noKeyring is a headless machine's.
type noKeyring struct{}

var errNoBus = errors.New("no D-Bus")

func (noKeyring) Get(string) (string, error)      { return "", errNoBus }
func (noKeyring) Set(string, string) error        { return errNoBus }
func (noKeyring) Delete(string) error             { return errNoBus }
func (noKeyring) Durable() (keyring.Store, error) { return nil, errNoBus }

func TestResolveKey(t *testing.T) {
	kr, dir := memKeyring{}, t.TempDir()
	if _, err := resolveKey(context.Background(), kr, dir, nil, true, false); err == nil {
		t.Fatal("--remember-passphrase without a passphrase accepted")
	}
	if k, err := resolveKey(context.Background(), kr, dir, []byte("long sentence"), true, false); err != nil || string(k.Passphrase) != "long sentence" {
		t.Fatalf("remember: %v", err)
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := id.SaveEncrypted(filepath.Join(dir, "identity.cbor"), []byte("long sentence"), identity.DefaultKDF); err != nil {
		t.Fatal(err)
	}
	if k, err := resolveKey(context.Background(), kr, dir, nil, false, false); err != nil || string(k.Passphrase) != "long sentence" || k.Source != keyring.FromKeyring {
		t.Fatalf("not read back from the keyring: %v %v", k.Source, err)
	}
	if k, err := resolveKey(context.Background(), kr, t.TempDir(), nil, false, false); err != nil || string(k.Passphrase) == "long sentence" || k.Source != keyring.FromKeyring {
		t.Fatalf("another data directory: %v %v", k.Source, err)
	}
	if err := keyring.Forget(context.Background(), kr, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := kr.Get(dir); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("passphrase still in the keyring: %v", err)
	}
}

// A headless machine: no keyring at all. A new node starts; a protected one says why it can't.
func TestResolveKeyWithoutKeyring(t *testing.T) {
	dir := t.TempDir()
	if k, err := resolveKey(context.Background(), noKeyring{}, dir, nil, false, false); err != nil || k.Source != keyring.None {
		t.Fatalf("%v %v", k.Source, err)
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := id.SaveEncrypted(filepath.Join(dir, "identity.cbor"), []byte("x"), identity.DefaultKDF); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveKey(context.Background(), noKeyring{}, dir, nil, false, false); exitCode(err) != client.ExitKey {
		t.Fatalf("%v", err)
	}
	if c := exitCode(fmt.Errorf("load: %w", identity.ErrPassphrase)); c != client.ExitKey {
		t.Fatalf("wrong passphrase: exit code %d", c)
	}
	if c := exitCode(errors.New("port in use")); c != 1 {
		t.Fatalf("exit code %d", c)
	}
}

// QA M5: a second belugad on the same folder ends at once and leaves the first one's socket alone.
func TestSecondNodeLeavesTheSocket(t *testing.T) {
	t.Setenv("BELUGA_KEYRING", "off")
	dir, err := os.MkdirTemp("", "bgd") // short: the socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	args := []string{"--data", dir, "--listen", "/ip4/127.0.0.1/tcp/0", "--lan=false", "--dht=false", "--upnp=false"}
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { first <- run(ctx, args) }()
	sock := config.SocketPath(dir)
	for deadline := time.Now().Add(20 * time.Second); !client.Alive(sock); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the first node did not start")
		}
	}
	if err := run(context.Background(), args); !errors.Is(err, node.ErrInUse) {
		t.Fatalf("second node: %v", err)
	}
	if !client.Alive(sock) {
		t.Fatal("the second node took the first one's socket away")
	}
	cancel()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sock); err == nil {
		t.Fatal("socket left behind")
	}
}
