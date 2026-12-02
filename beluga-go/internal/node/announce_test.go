package node

import (
	"context"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

func waitHints(t *testing.T, n *Node, pub []byte, has string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, _ := n.store.Get(pub)
		if slices.ContainsFunc(c.Hints, func(h string) bool { return strings.Contains(h, has) }) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no hint with %s in %v", has, c.Hints)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A contact that moved on the LAN tells its contacts by connecting, without a chat message: identify no longer
// carries local addresses, so the node sends HINTS itself. After a restart the other side still finds it.
func TestContactReachableAfterMoveOnLAN(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bob := newNode(t)
	aliceDir := t.TempDir()
	alice, err := New(Config{DataDir: aliceDir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	befriend(t, alice, bob)
	pub := alice.id.PublicKey()
	_ = alice.Close()
	alice, err = New(Config{DataDir: aliceDir, Listen: loopback}) // a new port
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = alice.Close() })
	// Alice connects to bob (DHT seeding, a relay reservation, a beacon): no chat stream of her own.
	c, _ := alice.store.Get(bob.id.PublicKey())
	ai, err := peer.AddrInfoFromString(c.Hints[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := alice.host.Connect(ctx, *ai); err != nil {
		t.Fatal(err)
	}
	waitHints(t, bob, pub, "/tcp/"+strconv.FormatUint(alice.tcpPort(), 10)+"/")

	bobDir := bob.cfg.DataDir
	_ = bob.Close()
	bob, err = New(Config{DataDir: bobDir, Listen: loopback})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bob.Close() })
	if m, err := bob.SendChat(ctx, "alice", "found you"); err != nil || m.State != store.StateDelivered {
		t.Fatalf("%v %v", m.State, err)
	}
}

// Identify names public addresses only: they must not push a contact's local addresses out of its stored hints.
func TestIdentifyKeepsLocalHints(t *testing.T) {
	t.Parallel()
	b := newNode(t)
	other, err := identity.Generate() // not running: nothing else may touch its hints
	if err != nil {
		t.Fatal(err)
	}
	pub := other.PublicKey()
	pid, err := p2p.PeerIDFromPub(pub)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.store.Put(context.Background(), storeContact(pub, nil)); err != nil {
		t.Fatal(err)
	}
	self := "/p2p/" + pid.String()
	local := []string{"/ip4/192.168.1.20/tcp/7401" + self, "/ip4/100.64.0.5/tcp/7401" + self, "bt:AA:BB:CC:DD:EE:FF/7"}
	if _, err := b.store.SetHints(context.Background(), pub, append([]string{"/ip4/8.8.4.4/tcp/1" + self}, local...)); err != nil {
		t.Fatal(err)
	}
	b.identified(context.Background(), pid, []ma.Multiaddr{ma.StringCast("/ip4/8.8.8.8/tcp/7401")})
	c, _ := b.store.Get(pub)
	if want := append([]string{"/ip4/8.8.8.8/tcp/7401" + self}, local...); !slices.Equal(c.Hints, want) {
		t.Fatalf("hints %v", c.Hints)
	}
	b.identified(context.Background(), pid, nil)
	if c2, _ := b.store.Get(pub); !slices.Equal(c2.Hints, c.Hints) {
		t.Fatalf("an empty identify changed %v", c2.Hints)
	}
	// A node from before this change still lists everything: its list is complete.
	b.identified(context.Background(), pid, []ma.Multiaddr{ma.StringCast("/ip4/192.168.1.21/tcp/7401")})
	if c, _ := b.store.Get(pub); c.Hints[0] != "/ip4/192.168.1.21/tcp/7401"+self || slices.Contains(c.Hints, local[0]) {
		t.Fatalf("hints %v", c.Hints)
	}
}

// A contact that keeps connecting gets the same HINTS once a minute, and new ones at once.
func TestHintsAreNotRepeated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice, bob := newNode(t), newNode(t)
	befriend(t, alice, bob)
	streams, _ := onChat(alice, func(string) {})
	if err := bob.host.Connect(ctx, peer.AddrInfo{ID: alice.PeerID()}); err != nil {
		t.Fatal(err)
	}
	pid := alice.PeerID()
	bob.mu.Lock()
	delete(bob.toldHints, pid)
	bob.mu.Unlock()
	time.Sleep(100 * time.Millisecond) // streams from connecting are over
	before := streams()
	told := func() int { time.Sleep(100 * time.Millisecond); return streams() - before }
	for range 3 {
		bob.tellHints(ctx, pid)
	}
	if n := told(); n != 1 {
		t.Fatalf("the same hints went %d times", n)
	}
	bob.mu.Lock()
	h := bob.toldHints[pid]
	bob.toldHints[pid] = toldHints{h.text, h.at.Add(-hintsEvery - time.Second)}
	bob.mu.Unlock()
	bob.tellHints(ctx, pid)
	if n := told(); n != 2 {
		t.Fatalf("after a minute: %d", n)
	}
	bob.mu.Lock()
	bob.toldHints[pid] = toldHints{"other addresses", time.Now()}
	bob.mu.Unlock()
	bob.tellHints(ctx, pid)
	if n := told(); n != 3 {
		t.Fatalf("changed hints: %d", n)
	}
}

// A contact heard on the LAN is dialled at the address in its beacon, though its stored hints are stale and identify
// names no local address: the filter on identify doesn't reach LAN discovery (the blinded beacons, spec §7).
func TestBeaconReachesAContactThatMoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alice, bob := newNode(t), newNode(t)
	befriend(t, alice, bob)
	disconnect(t, bob, alice)
	pub, pid := alice.id.PublicKey(), alice.PeerID()
	if _, err := bob.store.SetHints(ctx, pub, []string{"/ip4/127.0.0.1/tcp/1/p2p/" + pid.String()}); err != nil {
		t.Fatal(err)
	}
	bob.host.Peerstore().ClearAddrs(pid)
	if m, err := bob.SendChat(ctx, "alice", "are you there?"); err != nil || m.State != store.StatePending {
		t.Fatalf("reached without a beacon: %v %v", m.State, err)
	}
	alice.mu.Lock()
	clear(alice.toldHints) // she told him a moment ago; he has "moved away" from that only in this test
	alice.mu.Unlock()
	events, stop := bob.Subscribe()
	defer stop()
	bob.onBeacon(pub, net.IPv4(127, 0, 0, 1), int(alice.tcpPort())) //nolint:gosec // a port
	for {
		ev := waitEvent(t, events, "chat.state")
		if ev["message"].(map[string]any)["state"] == store.StateDelivered {
			break
		}
	}
	waitHints(t, bob, pub, "/tcp/"+strconv.FormatUint(alice.tcpPort(), 10)+"/") // and its stored addresses are right again
}
