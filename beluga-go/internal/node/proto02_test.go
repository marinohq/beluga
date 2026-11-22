package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// Display names travel in the contact handshake (spec §5.1) and become the default names on both sides.
func TestNamesExchanged(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	if _, err := a.SetName("Alice 🐋"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetName("Bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetName("bad\u202ename"); !errors.Is(err, ErrUser) {
		t.Fatalf("bidi override accepted: %v", err)
	}
	uri, err := a.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddContact(context.Background(), uri, ""); err != nil {
		t.Fatal(err)
	}
	if c, _ := b.store.Get(a.id.PublicKey()); c.Name != "Alice 🐋" {
		t.Fatalf("invitee named the inviter %q", c.Name)
	}
	if c, _ := a.store.Get(b.id.PublicKey()); c.Name != "Bob" {
		t.Fatalf("inviter named the invitee %q", c.Name)
	}
}

// A suggested name that another contact already has gets a number, so names stay usable as references.
func TestSuggestedNameMadeUnique(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	if _, err := b.SetName("Sam"); err != nil {
		t.Fatal(err)
	}
	other, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.Put(context.Background(), store.Contact{Pub: other.PublicKey(), Name: "Sam"}); err != nil {
		t.Fatal(err)
	}
	befriend(t, a, b)
	if c, _ := a.store.Get(b.id.PublicKey()); c.Name != "Sam 2" {
		t.Fatalf("got %q, want %q", c.Name, "Sam 2")
	}
}

// HINTS on a chat stream replaces the receiver's stored hints for the sender (spec §5.2).
func TestHintsUpdateStoredAddresses(t *testing.T) {
	t.Parallel()
	a, b := newNode(t), newNode(t)
	befriend(t, a, b)
	stale := []string{"/ip4/127.0.0.1/tcp/1/p2p/" + b.PeerID().String()}
	if err := a.store.Put(context.Background(), store.Contact{Pub: b.id.PublicKey(), Hints: stale}); err != nil {
		t.Fatal(err)
	}
	if m, err := b.SendChat(context.Background(), "alice", "I moved"); err != nil || m.State != store.StateDelivered {
		t.Fatal(err)
	}
	c, _ := a.store.Get(b.id.PublicKey())
	if slices.Equal(c.Hints, stale) || !slices.Equal(c.Hints, b.Hints()) {
		t.Fatalf("stored hints %v, want %v", c.Hints, b.Hints())
	}
}

func bigFile(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(src, make([]byte, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	return src
}

// Above AutoAccept the receiver asks its user (file.offer) and the sender waits for the answer.
func TestLargeFileWaitsForAccept(t *testing.T) {
	t.Parallel()
	for _, accept := range []bool{true, false} {
		a, err := New(Config{DataDir: t.TempDir(), Listen: loopback, AutoAccept: 10})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = a.Close() })
		b := newNode(t)
		befriend(t, a, b)
		events, cancel := a.Subscribe()
		done := make(chan error, 1)
		go func() {
			_, err := b.SendFile(context.Background(), "alice", bigFile(t))
			done <- err
		}()
		ev := waitEvent(t, events, "file.offer")
		cancel()
		if ev["size"] != uint64(64) || ev["name"] != "big.bin" {
			t.Fatalf("offer event %v", ev)
		}
		if _, err := a.AcceptFile(ev["transfer"].(string), accept); err != nil {
			t.Fatal(err)
		}
		if err := <-done; (err == nil) != accept {
			t.Fatalf("accept=%v: send returned %v", accept, err)
		}
		if _, err := a.AcceptFile(ev["transfer"].(string), true); !errors.Is(err, ErrUser) {
			t.Fatalf("second answer accepted: %v", err)
		}
	}
}
