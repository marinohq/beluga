//go:build integration

// Package integration runs whole nodes through scenarios that span restarts (make integration).
package integration

import (
	"context"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

var loopback = []string{"/ip4/127.0.0.1/tcp/0"} // port 0: every start gets a new port

func start(t *testing.T, dir string) *node.Node {
	t.Helper()
	n, err := node.New(node.Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Both nodes restart on new ports, and neither runs the DHT or LAN discovery. Alice must still reach Bob, because
// her node saved Bob's new addresses when he last connected (research V1).
func TestContactReachableAfterAddressChange(t *testing.T) {
	ctx := context.Background()
	aliceDir, bobDir := t.TempDir(), t.TempDir()
	alice, bob := start(t, aliceDir), start(t, bobDir)
	uri, err := alice.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.AddContact(ctx, uri, "alice"); err != nil {
		t.Fatal(err)
	}
	bobKey := bob.Identity().PublicKey()
	stale, _ := alice.Store().Get(bobKey)

	// Bob moves to a new port and says hello; Alice's address stays the same.
	_ = bob.Close()
	bob = start(t, bobDir)
	defer func() { _ = bob.Close() }()
	if m, err := bob.SendChat(ctx, "alice", "new address"); err != nil || m.State != store.StateDelivered {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, _ := alice.Store().Get(bobKey)
		if len(c.Hints) > 0 && c.Hints[0] != stale.Hints[0] {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("alice never stored bob's new address")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Alice restarts (empty peerstore): only the saved address can find Bob.
	_ = alice.Close()
	alice = start(t, aliceDir)
	defer func() { _ = alice.Close() }()
	short := bob.Info()["short"].(string)
	if m, err := alice.SendChat(ctx, short, "found you"); err != nil || m.State != store.StateDelivered {
		t.Fatalf("alice could not reach bob after both moved: %v %v", m.State, err)
	}
}
