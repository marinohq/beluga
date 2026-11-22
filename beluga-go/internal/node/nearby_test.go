package node

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/nearby"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

func newNearbyNode(t *testing.T) *Node {
	t.Helper()
	n, err := New(Config{DataDir: t.TempDir(), Listen: loopback, Nearby: &nearby.TCP{Addr: "127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	return n
}

// Chat and a file over the nearby profile only: a knows c by c's nearby hint, with no libp2p address at all.
func TestNearbyChatAndFile(t *testing.T) {
	t.Parallel()
	a, c := newNearbyNode(t), newNearbyNode(t)
	befriend(t, c, a)
	rec, _ := a.store.Get(c.id.PublicKey())
	rec.Hints = []string{c.cfg.Nearby.Hint()}
	must(t, a.store.Put(context.Background(), rec))
	onlyThrough(t, a, c, c.cfg.Nearby.Hint())

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if m, err := a.SendChat(ctx, identity.Short(c.id.NodeID()), "over the nearby channel"); err != nil || m.State != store.StateDelivered {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "photo.bin")
	must(t, os.WriteFile(path, make([]byte, 300_000), 0o600))
	if _, err := a.SendFile(ctx, identity.Short(c.id.NodeID()), path); err != nil {
		t.Fatal(err)
	}
}

// A stranger who knows the nearby address cannot chat: the responder refuses non-contacts during the handshake.
func TestNearbyRefusesStrangers(t *testing.T) {
	t.Parallel()
	c, s := newNearbyNode(t), newNearbyNode(t)
	raw, err := s.cfg.Nearby.Dial(context.Background(), c.cfg.Nearby.Hint())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := nearby.Initiate(raw, s.id, "/beluga/chat/0.2.0", c.id.PublicKey(), nil); err == nil {
		t.Fatal("a stranger finished a chat handshake")
	}
}

func TestHintRoundTrip(t *testing.T) {
	mac, ch, err := nearby.ParseHint("bt:AA:BB:CC:DD:EE:0F/7")
	if err != nil || ch != 7 || mac != [6]byte{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0x0F} {
		t.Fatalf("%v %v %v", mac, ch, err)
	}
	if nearby.FormatHint(mac, ch) != "bt:AA:BB:CC:DD:EE:0F/7" {
		t.Fatal("format differs")
	}
	for _, bad := range []string{"bt:aa:bb:cc:dd:ee:ff/7", "bt:AA:BB:CC:DD:EE:FF/0", "bt:AA:BB:CC:DD:EE:FF/31"} {
		if _, _, err := nearby.ParseHint(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

// A dead libp2p address must not delay the nearby channel: the race gives libp2p a one-second head start, not its
// whole timeout. 192.0.2.1 (TEST-NET-1) never answers, like a home address seen from another network.
func TestNearbyRaceBeatsDeadAddress(t *testing.T) {
	t.Parallel()
	a, c := newNearbyNode(t), newNearbyNode(t)
	befriend(t, c, a)
	cpid := c.host.ID().String()
	onlyThrough(t, a, c, "/ip4/192.0.2.1/tcp/7401/p2p/"+cpid)
	rec, _ := a.store.Get(c.id.PublicKey())
	rec.Hints = append(rec.Hints, c.cfg.Nearby.Hint())
	must(t, a.store.Put(context.Background(), rec))

	start := time.Now()
	if m, err := a.SendChat(context.Background(), identity.Short(c.id.NodeID()), "race"); err != nil || m.State != store.StateDelivered {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %v: the nearby channel waited for libp2p", d)
	}
}
