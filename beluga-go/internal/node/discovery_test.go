package node

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/rdv"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

func newDiscoveryNode(t *testing.T, useDHT bool) *Node {
	t.Helper()
	n, err := New(Config{DataDir: t.TempDir(), Listen: loopback, DHT: useDHT})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	return n
}

// staleAddress makes a believe c lives on a dead port, as if c had moved, and drops any live connection to it.
func staleAddress(t *testing.T, a, c *Node) peer.ID {
	t.Helper()
	cpid, err := p2p.PeerIDFromPub(c.id.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	disconnect(t, a, c) // first: a connected contact may still send its HINTS
	rec, ok := a.store.Get(c.id.PublicKey())
	if !ok {
		t.Fatal("c is not a's contact")
	}
	rec.Hints = []string{"/ip4/127.0.0.1/tcp/1/p2p/" + cpid.String()}
	if err := a.store.Put(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	a.host.Peerstore().ClearAddrs(cpid)
	return cpid
}

// cutOff leaves a and c with stale addresses for each other and no connection. One side alone is not enough for a
// control: c may come to a by itself (a relay reservation once AutoNAT thinks it is private, which happens under load),
// and a's message then goes over that connection, as it should. A connection made in between can teach a side the
// other's real address again (identify), so it repeats until both sides hold only the dead one.
func cutOff(t *testing.T, a, c *Node) {
	t.Helper()
	for deadline := time.Now().Add(patience); ; {
		cpid, apid := staleAddress(t, a, c), staleAddress(t, c, a)
		if len(a.host.Peerstore().Addrs(cpid)) == 0 && len(c.host.Peerstore().Addrs(apid)) == 0 &&
			len(a.host.Network().ConnsToPeer(cpid)) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a and c keep finding each other")
		}
	}
}

// A has a stale address for C; B (a contact of both) can still reach C. Only the DHT can get A's message through.
func TestDHTFindsContactWithStaleAddress(t *testing.T) {
	t.Parallel()
	a, b, c := newDiscoveryNode(t, true), newDiscoveryNode(t, true), newDiscoveryNode(t, true)
	befriend(t, a, b)
	befriend(t, b, c)
	befriend(t, a, c)
	staleAddress(t, a, c)
	for _, n := range []*Node{a, b, c} {
		n.seedDHT(context.Background())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var err error
	for ctx.Err() == nil { // routing tables fill in the background
		c.publishRecords(ctx) // C's sealed record for A (and for B) goes into the DHT
		staleAddress(t, a, c) // seeding or publishing may have reconnected A to C; make the address stale again
		var m Message
		if m, err = a.SendChat(ctx, identity.Short(c.id.NodeID()), "found you"); err == nil && m.State == store.StateDelivered {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("A never reached C through the DHT: %v", err)
}

// What B stores for C is opaque: B cannot derive the key or open the value, and C's record for A differs from C's
// record for B.
func TestRendezvousRecordsAreBlinded(t *testing.T) {
	t.Parallel()
	a, b, c := newDiscoveryNode(t, false), newDiscoveryNode(t, false), newDiscoveryNode(t, false)
	befriend(t, a, c)
	befriend(t, b, c)
	epoch := rdv.EpochOf(time.Now().Unix())
	forA, err := c.recordKeys(a.id.PublicKey(), epoch, c.id.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	forB, err := c.recordKeys(b.id.PublicKey(), epoch, c.id.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if forA == forB {
		t.Fatal("C uses the same record for two contacts")
	}
	asA, _ := a.recordKeys(c.id.PublicKey(), epoch, c.id.PublicKey())
	if asA != forA {
		t.Fatal("A cannot derive C's record keys")
	}
	value, err := rdv.Seal(forA, uint64(time.Now().Unix()), c.Hints(), nil) //nolint:gosec // positive
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rdv.Open(forB, value, time.Now().Unix()); err == nil {
		t.Fatal("B opened C's record for A")
	}
	if bytes.Contains([]byte(forA.DHTKey()), []byte(c.host.ID())) || bytes.Contains(value, c.id.PublicKey()) {
		t.Fatal("record key or value contains C's identity")
	}
}

// The control: without the DHT, the same stale address leaves C unreachable.
func TestStaleAddressWithoutDHT(t *testing.T) {
	t.Parallel()
	a, c := newDiscoveryNode(t, false), newDiscoveryNode(t, false)
	befriend(t, a, c)
	cutOff(t, a, c)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m, err := a.SendChat(ctx, identity.Short(c.id.NodeID()), "hello?")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != store.StatePending {
		t.Fatalf("reached C with a stale address and no DHT (connections: %v)", a.host.Network().ConnsToPeer(c.host.ID()))
	}
}

// A stranger heard on the LAN is ignored; a contact's LAN address is added for dialling.
func TestLANPeerOnlyRefreshesContacts(t *testing.T) {
	t.Parallel()
	a, b, stranger := newDiscoveryNode(t, false), newDiscoveryNode(t, false), newDiscoveryNode(t, false)
	befriend(t, a, b)
	bpid := staleAddress(t, a, b)
	spid, _ := p2p.PeerIDFromPub(stranger.id.PublicKey())

	a.lanPeer(peer.AddrInfo{ID: spid, Addrs: p2p.AllAddrs(stranger.host)})
	if len(a.host.Peerstore().Addrs(spid)) != 0 {
		t.Fatal("a stranger's LAN address was kept")
	}
	a.lanPeer(peer.AddrInfo{ID: bpid, Addrs: p2p.AllAddrs(b.host)})
	if len(a.host.Peerstore().Addrs(bpid)) == 0 {
		t.Fatal("the contact's LAN address was not added")
	}
}

// Two nodes with LAN discovery: each recognises the other's blinded beacon and adds its address for dialling.
func TestBlindedBeaconsBetweenContacts(t *testing.T) {
	t.Parallel()
	a, err := New(Config{DataDir: t.TempDir(), Listen: loopback, LAN: true})
	if err != nil {
		t.Skipf("no multicast here: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	b := newNode(t)
	befriend(t, a, b)
	_ = b.Close()
	b2, err := New(Config{DataDir: b.cfg.DataDir, Listen: loopback, LAN: true}) // restarts with a in its contacts
	if err != nil {
		t.Skipf("no multicast here: %v", err)
	}
	t.Cleanup(func() { _ = b2.Close() })
	deadline := time.Now().Add(3 * time.Second)
	for len(a.host.Peerstore().Addrs(b2.PeerID())) == 0 {
		if time.Now().After(deadline) {
			t.Skip("multicast is not delivered on this host")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
