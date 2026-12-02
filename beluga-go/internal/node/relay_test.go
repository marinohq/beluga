package node

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	ma "github.com/multiformats/go-multiaddr"
)

func newRelayNode(t *testing.T, cfg Config) *Node {
	t.Helper()
	cfg.DataDir, cfg.Listen = t.TempDir(), loopback
	n, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	return n
}

// circuitHint waits for c to hold a reservation on r and returns c's address through r.
func circuitHint(t *testing.T, c, r *Node) string {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		for _, h := range c.Hints() {
			if strings.Contains(h, "/p2p/"+r.host.ID().String()+"/p2p-circuit/") {
				return h
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("c never got a relay reservation from its contact")
	return ""
}

// onlyThrough makes a know c solely by hint, and drops any direct connection between them.
func onlyThrough(t *testing.T, a, c *Node, hint string) {
	t.Helper()
	disconnect(t, a, c) // first: a connected contact may still send its HINTS
	rec, ok := a.store.Get(c.id.PublicKey())
	if !ok {
		t.Fatal("c is not a's contact")
	}
	rec.Hints = []string{hint}
	if err := a.store.Put(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	cpid, _ := p2p.PeerIDFromPub(c.id.PublicKey())
	a.host.Peerstore().ClearAddrs(cpid)
}

// C sits "behind a NAT" and reserves a slot on R, a contacts-only relay. A knows C only by that relayed
// address and still gets a message and a file through.
func TestContactRelayCarriesChatAndFile(t *testing.T) {
	t.Parallel()
	r := newRelayNode(t, Config{RelayService: p2p.RelayContacts})
	a := newRelayNode(t, Config{})
	c := newRelayNode(t, Config{BehindNAT: true})
	befriend(t, r, a)
	befriend(t, r, c)
	befriend(t, c, a)
	hint := circuitHint(t, c, r)
	onlyThrough(t, a, c, hint)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if m, err := a.SendChat(ctx, identity.Short(c.id.NodeID()), "via R"); err != nil || m.State != store.StateDelivered {
		t.Fatalf("chat through the relay: %v", err)
	}
	path := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(path, make([]byte, 512<<10), 0o600); err != nil { // above the default 128 KiB relay limit
		t.Fatal(err)
	}
	if _, err := a.SendFile(ctx, identity.Short(c.id.NodeID()), path); err != nil {
		t.Fatalf("file through the relay: %v", err)
	}
}

// R relays only for its contacts: S knows C and C's relayed address, but is not R's contact.
func TestRelayRefusesNonContacts(t *testing.T) {
	t.Parallel()
	r := newRelayNode(t, Config{RelayService: p2p.RelayContacts})
	c := newRelayNode(t, Config{BehindNAT: true})
	s := newRelayNode(t, Config{})
	befriend(t, r, c)
	befriend(t, c, s)
	hint := circuitHint(t, c, r)
	// C, behind its NAT, asks each new contact for a relay slot, and asking dials it directly. S has none to give, but
	// a connection opened after onlyThrough would carry the message directly, past the relay this is about.
	asked(t, c, s)
	onlyThrough(t, s, c, hint)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m, err := s.SendChat(ctx, identity.Short(c.id.NodeID()), "let me through")
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	conns := s.host.Network().ConnsToPeer(c.host.ID())
	for _, cn := range conns {
		if _, err := cn.RemoteMultiaddr().ValueForProtocol(ma.P_CIRCUIT); err == nil {
			t.Fatal("a contacts-only relay carried a stranger's circuit")
		}
	}
	if m.State != store.StatePending {
		t.Fatalf("delivered (%s) over %v: S and C were not kept apart", m.State, conns)
	}
}

// asked waits until c has asked its contact s for a relay slot and been turned down.
func asked(t *testing.T, c, s *Node) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		c.mu.Lock()
		_, done := c.relays.retryAt[s.host.ID()]
		c.mu.Unlock()
		if done {
			return
		}
	}
	t.Fatal("c never asked s for a relay slot")
}
