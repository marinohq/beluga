package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

// fakeWatch counts what watchOnion asked of tor; reach answers from fails (true: unreachable) in turn, then ok.
type fakeWatch struct {
	mu                    sync.Mutex
	fails                 []bool
	reaches, renets, pubs int
}

func (f *fakeWatch) watch(done, moved chan struct{}) onionWatch {
	return onionWatch{
		done: done, moved: moved, every: 20 * time.Millisecond, soon: 5 * time.Millisecond,
		reach: func(context.Context) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.reaches++
			if len(f.fails) > 0 {
				fail := f.fails[0]
				f.fails = f.fails[1:]
				if fail {
					return errors.New("unreachable")
				}
			}
			return nil
		},
		renet:   func(context.Context) error { f.mu.Lock(); f.renets++; f.mu.Unlock(); return nil },
		publish: func(context.Context) error { f.mu.Lock(); f.pubs++; f.mu.Unlock(); return nil },
	}
}

func (f *fakeWatch) counts() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reaches, f.renets, f.pubs
}

// An onion service nobody can reach is published again after two failed checks, and tor starts over after a third.
func TestWatchOnionGivesUp(t *testing.T) {
	t.Parallel()
	f := &fakeWatch{fails: []bool{true, true, true}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := (&Node{}).watchOnion(ctx, f.watch(make(chan struct{}), make(chan struct{}))); !errors.Is(err, errOnionStale) {
		t.Fatalf("err %v", err)
	}
	if r, _, p := f.counts(); r != 3 || p != 1 {
		t.Fatalf("reaches %d, published again %d times", r, p)
	}
}

// Published again, the service answers: the node keeps it, and a later failure starts the count from zero.
func TestWatchOnionRecovers(t *testing.T) {
	t.Parallel()
	f := &fakeWatch{fails: []bool{true, true, false, true, false}}
	done := make(chan struct{})
	ended := make(chan error, 1)
	go func() { ended <- (&Node{}).watchOnion(context.Background(), f.watch(done, make(chan struct{}))) }()
	for r, _, _ := f.counts(); r < 7; r, _, _ = f.counts() {
		time.Sleep(5 * time.Millisecond)
	}
	close(done) // tor ended
	if err := <-ended; err != nil {
		t.Fatalf("err %v", err)
	}
	if _, _, p := f.counts(); p != 1 {
		t.Fatalf("published again %d times", p)
	}
}

// After a network change, tor rebuilds its connections at once and the service is checked soon after.
func TestWatchOnionNetworkMoved(t *testing.T) {
	t.Parallel()
	f := &fakeWatch{}
	w := f.watch(make(chan struct{}), make(chan struct{}, 1))
	w.every = time.Hour
	moved := make(chan struct{}, 1)
	w.moved = moved
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- (&Node{}).watchOnion(ctx, w) }()
	moved <- struct{}{}
	deadline := time.Now().Add(5 * time.Second)
	for r, n, _ := f.counts(); r < 1 || n < 1; r, n, _ = f.counts() {
		if time.Now().After(deadline) {
			t.Fatalf("reaches %d, renetworks %d", r, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-ended; err != nil {
		t.Fatalf("err %v", err)
	}
}
