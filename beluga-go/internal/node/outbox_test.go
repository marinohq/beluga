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

// holdFlush takes the per-contact flush lock, as a long-running flush would, until the returned func is called.
func holdFlush(n *Node, pub []byte) (release func()) {
	lock := n.contactLock(pub)
	_ = lock.lock(context.Background())
	return lock.unlock
}

// B2: a send while a flush to the same contact is stuck answers "pending" when the caller's context ends, instead of
// waiting for the flush to finish. The message isn't lost: the contact stays on the outbox's schedule.
func TestSendChatDuringStalledFlushHonoursContext(t *testing.T) {
	t.Parallel()
	alice := newNode(t)
	bob := newNode(t)
	befriend(t, bob, alice)
	bobID := identity.Short(bob.id.NodeID())
	pub := bob.id.PublicKey()
	_ = bob.Close()
	alice.wait(pub) // bob has pending messages, so a send goes through flush
	release := holdFlush(alice, pub)
	released := false
	defer func() {
		if !released {
			release()
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	type result struct {
		m   Message
		err error
	}
	done := make(chan result, 1)
	start := time.Now()
	go func() {
		m, err := alice.SendChat(ctx, bobID, "are you there?")
		done <- result{m, err}
	}()
	select {
	case r := <-done:
		if r.err != nil || r.m.State != store.StatePending {
			t.Fatalf("send: %v %v", r.m.State, r.err)
		}
		if el := time.Since(start); el > 2*time.Second {
			t.Fatalf("send took %v", el)
		}
	case <-time.After(3 * time.Second):
		release()
		released = true
		<-done
		t.Fatal("SendChat waited for the stalled flush instead of its context")
	}
	if !alice.isWaiting(pub) {
		t.Fatal("contact dropped from the outbox schedule")
	}
	if p, _ := alice.store.Pending(context.Background(), pub); len(p) != 1 {
		t.Fatalf("pending: %d", len(p))
	}
}
