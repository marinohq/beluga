package node

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/network"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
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
	var c store.Contact
	for { // a new onion service needs a few seconds to reach the directories
		if c, err = b.AddContact(ctx, only, "alice"); err == nil || ctx.Err() != nil {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		t.Fatal(err)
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
