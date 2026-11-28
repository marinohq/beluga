package node

import (
	"context"
	"testing"

	"github.com/marinohq/beluga/beluga-go/internal/nearby"
)

// Nearby mode turns on and off at runtime, shows up in the invite hints, and the choice survives a restart.
func TestNearbyToggleRemembered(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	cfg := Config{DataDir: dir, Listen: loopback, NewNearby: func() nearby.Transport { return &nearby.TCP{Addr: "127.0.0.1:0"} }}
	n, err := New(cfg)
	must(t, err)
	if v := n.Nearby(); v["on"] != false || v["available"] != true {
		t.Fatalf("fresh node: %v", v)
	}
	before := len(n.Hints())
	must(t, n.SetNearby(ctx, true))
	if v := n.Nearby(); v["on"] != true {
		t.Fatalf("after set on: %v", v)
	}
	if len(n.Hints()) != before+1 {
		t.Fatal("nearby hint missing from invites")
	}
	must(t, n.SetNearby(ctx, true)) // idempotent
	must(t, n.Close())

	n, err = New(cfg)
	must(t, err)
	if v := n.Nearby(); v["on"] != true {
		t.Fatalf("after restart: %v", v)
	}
	must(t, n.SetNearby(ctx, false))
	if v := n.Nearby(); v["on"] != false || len(n.Hints()) != before {
		t.Fatalf("after set off: %v", v)
	}
	must(t, n.Close())
}

// Without a nearby transport (no Bluetooth on this system) the switch refuses, with a message for the user.
func TestNearbyUnavailable(t *testing.T) {
	t.Parallel()
	n := newNode(t)
	if v := n.Nearby(); v["available"] != false {
		t.Fatalf("%v", v)
	}
	if err := n.SetNearby(context.Background(), true); err == nil {
		t.Fatal("nearby turned on without a transport")
	}
	must(t, n.SetNearby(context.Background(), false))
}

// A rename is local, must be unique among contacts, and keeps the contact findable by its new name.
func TestRenameContact(t *testing.T) {
	t.Parallel()
	a, b, c := newNode(t), newNode(t), newNode(t)
	befriend(t, a, b)
	befriend(t, a, c)
	ctx := context.Background()
	got, err := a.Rename(ctx, identityShort(b), "  Grandma ")
	must(t, err)
	if got.Name != "Grandma" {
		t.Fatalf("name %q", got.Name)
	}
	if _, err := a.find("Grandma"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Rename(ctx, identityShort(c), "Grandma"); err == nil {
		t.Fatal("two contacts share a name")
	}
	if _, err := a.Rename(ctx, identityShort(c), ""); err == nil {
		t.Fatal("empty name accepted")
	}
	if _, err := a.Rename(ctx, identityShort(b), "Grandma"); err != nil {
		t.Fatal("renaming to its own name failed:", err)
	}
}
