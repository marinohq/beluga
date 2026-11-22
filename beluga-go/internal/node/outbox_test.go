package node

import (
	"context"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// Bob is away: Alice's messages wait as pending. When Bob comes back and writes to her, they go out at once, in
// order, and each one is announced as delivered (chat.state). Bob records each once.
func TestPendingDeliveredWhenContactShowsUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice := newNode(t)
	bobDir := t.TempDir()
	bob, err := New(Config{DataDir: bobDir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	befriend(t, bob, alice) // alice names bob "alice"… so look bob up by ID
	bobID := identity.Short(bob.id.NodeID())
	_ = bob.Close()

	for _, text := range []string{"first", "second"} {
		m, err := alice.SendChat(ctx, bobID, text)
		if err != nil || m.State != store.StatePending {
			t.Fatalf("%s: %v %v", text, m.State, err)
		}
	}
	if pending, _ := alice.store.Pending(context.Background(), bob.id.PublicKey()); len(pending) != 2 {
		t.Fatalf("pending: %d", len(pending))
	}

	bob, err = New(Config{DataDir: bobDir, Listen: loopback}) // a new port: only his HINTS can tell her
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bob.Close() })
	states, cancel := alice.Subscribe()
	defer cancel()
	if m, err := bob.SendChat(ctx, identity.Short(alice.id.NodeID()), "I'm back"); err != nil || m.State != store.StateDelivered {
		t.Fatalf("bob's message: %v %v", m.State, err)
	}
	for range 2 {
		waitEvent(t, states, "chat.state")
	}
	hist, err := bob.History(identity.Short(alice.id.NodeID()))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range hist {
		if !m.Outgoing {
			got = append(got, m.Text)
		}
	}
	if len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("bob received %v", got)
	}
	if pending, _ := alice.store.Pending(context.Background(), bob.id.PublicKey()); len(pending) != 0 {
		t.Fatalf("still pending: %d", len(pending))
	}
}

// History is stored: it survives a restart, with each message's state.
func TestHistorySurvivesRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	b := newNode(t)
	befriend(t, a, b)
	if m, err := b.SendChat(context.Background(), "alice", "remember me"); err != nil || m.State != store.StateDelivered {
		t.Fatalf("%v %v", m.State, err)
	}
	time.Sleep(50 * time.Millisecond)
	_ = a.Close()
	a, err = New(Config{DataDir: dir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	hist, err := a.History(identity.Short(b.id.NodeID()))
	if err != nil || len(hist) != 1 || hist[0].Text != "remember me" || hist[0].State != store.StateReceived {
		t.Fatalf("history after restart: %+v %v", hist, err)
	}
}
