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
	m, err := bob.SendChat(ctx, "alice", "new address")
	if err != nil {
		t.Fatal(err)
	}
	delivered(t, bob, m)
	deadline := time.Now().Add(patience)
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
	m, err = alice.SendChat(ctx, short, "found you")
	if err != nil {
		t.Fatal(err)
	}
	delivered(t, alice, m)
}

// patience is how long a step may take on a loaded CI machine. A step that works returns as soon as it is done; only
// a broken one waits this long.
const patience = time.Minute

// delivered waits until m, sent by n, is delivered. Sending returns "pending" when delivery takes longer than its own
// timeout (a slow machine), and the outbox goes on trying: that is working as designed (waiting is normal), so the
// test waits for the outcome instead of betting on the first try.
func delivered(t *testing.T, n *node.Node, m node.Message) {
	t.Helper()
	for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		got, err := n.Store().GetMessage(context.Background(), m.Contact, m.ID)
		if err == nil && got.State == store.StateDelivered {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("not delivered after %v: %v %v", patience, got.State, err)
		}
	}
}
