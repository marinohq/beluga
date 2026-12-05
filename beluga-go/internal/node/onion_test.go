package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/network"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
)

// A tor program that doesn't start leaves a node that works without the onion route, and closes at once.
func TestOnionWithBrokenTor(t *testing.T) {
	t.Parallel()
	n, err := New(Config{DataDir: t.TempDir(), Listen: loopback, Tor: filepath.Join(t.TempDir(), "no-tor")})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	for _, h := range n.Hints() {
		if strings.Contains(h, "/onion3/") {
			t.Fatalf("onion hint without tor: %s", h)
		}
	}
	done := make(chan error, 1)
	go func() { done <- n.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Close hangs")
	}
}

// With a real tor (BELUGA_TOR names it), a contact redeems an invite whose only address is the onion one, and the
// two chat over Tor. Off by default: it needs the Tor network.
func TestOnionRouteLive(t *testing.T) {
	bin := os.Getenv("BELUGA_TOR")
	if bin == "" {
		t.Skip("set BELUGA_TOR to a tor program to run this against the Tor network")
	}
	a, err := New(Config{DataDir: t.TempDir(), Listen: loopback, Tor: bin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	b, err := New(Config{DataDir: t.TempDir(), Listen: loopback, Tor: bin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	for !slices.ContainsFunc(a.Hints(), func(h string) bool { return strings.HasPrefix(h, "/onion3/") }) {
		if ctx.Err() != nil {
			t.Fatal("no onion address")
		}
		time.Sleep(200 * time.Millisecond)
	}
	for !b.onion.Up() {
		time.Sleep(200 * time.Millisecond)
	}
	uri, err := a.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invite.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	inv.Hints = slices.DeleteFunc(inv.Hints, func(h string) bool { return !strings.HasPrefix(h, "/onion3/") })
	only, err := inv.URI()
	if err != nil {
		t.Fatal(err)
	}
	// One contact.add: if the new onion service isn't in the directories yet, the node keeps trying by itself.
	events, unsubscribe := b.Subscribe()
	defer unsubscribe()
	began := time.Now()
	c, err := b.AddContact(ctx, only, "alice")
	switch {
	case errors.Is(err, ErrWaiting):
		for c.Pub == nil {
			select {
			case ev := <-events:
				if ev["type"] == "contact.added" {
					c, _ = b.store.Get(inv.Pub)
				}
			case <-ctx.Done():
				t.Fatal("never added")
			}
		}
		t.Logf("added in the background after %v", time.Since(began).Round(time.Second))
	case err != nil:
		t.Fatal(err)
	default:
		t.Logf("added at once, in %v", time.Since(began).Round(time.Second))
	}
	pid, _ := p2p.PeerIDFromPub(c.Pub)
	if m, err := b.SendChat(ctx, "alice", "over tor"); err != nil || m.State != "delivered" {
		t.Fatalf("%+v %v", m, err)
	}
	// Once the two have swapped HINTS, they move to the direct (here loopback) address and close the tor connection.
	for b.onionOnly(pid) || slices.ContainsFunc(b.host.Network().ConnsToPeer(pid), func(c network.Conn) bool {
		return p2p.IsOnion(c.RemoteMultiaddr())
	}) {
		if ctx.Err() != nil {
			t.Fatal("still on tor")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// With OnionWhenNeeded, tor is wanted while an invite is live or nothing else reaches the node, and not once a
// relay does.
func TestNeedOnion(t *testing.T) {
	t.Parallel()
	always := newNode(t)
	if !always.needOnion() {
		t.Fatal("tor not wanted on a node that keeps it running")
	}
	n, err := New(Config{DataDir: t.TempDir(), Listen: loopback, OnionWhenNeeded: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	if !n.needOnion() {
		t.Fatal("tor not wanted with nothing else reaching the node")
	}
	n.mu.Lock()
	n.relays.held[n.host.ID()] = reservation{circuit: []string{"/ip4/203.0.113.1/tcp/7401/p2p/" + n.host.ID().String() + "/p2p-circuit"}}
	n.mu.Unlock()
	if n.needOnion() {
		t.Fatal("tor wanted with a relay")
	}
	if _, err := n.CreateInvite(time.Hour); err != nil { // no tor here: doesn't wait for one
		t.Fatal(err)
	}
	if !n.needOnion() {
		t.Fatal("tor not wanted with a live invite")
	}
}

// With a real tor (BELUGA_TOR), a node that runs tor only when needed has it asleep while a relay reaches it, and an
// invite wakes it: the invite holds the onion address. Off by default: it needs the Tor network.
func TestOnionInviteWakesTorLive(t *testing.T) {
	bin := os.Getenv("BELUGA_TOR")
	if bin == "" {
		t.Skip("set BELUGA_TOR to a tor program to run this against the Tor network")
	}
	n, err := New(Config{DataDir: t.TempDir(), Listen: loopback, Tor: bin, OnionWhenNeeded: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	n.mu.Lock()
	n.relays.held[n.host.ID()] = reservation{circuit: []string{"/ip4/203.0.113.1/tcp/7401/p2p/" + n.host.ID().String() + "/p2p-circuit"}}
	n.mu.Unlock()
	time.Sleep(2 * time.Second) // runOnion's first look happens at start, before the relay: let a started tor come up
	if n.onion.Up() {
		t.Log("tor started before the relay was known; it stays up for onionIdle")
	}
	uri, err := n.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invite.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(inv.Hints, func(h string) bool { return strings.HasPrefix(h, "/onion3/") }) {
		t.Fatalf("no onion address in %v", inv.Hints)
	}
}
