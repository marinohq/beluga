package p2p

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

// fakeID is a v3 onion address shape: base32 of 35 bytes, lowercase.
func fakeID(t *testing.T) string {
	t.Helper()
	b := make([]byte, 35)
	_, _ = rand.Read(b)
	b[34] = 3
	return strings.ToLower(base32.StdEncoding.EncodeToString(b))
}

// fakeTor maps onion IDs to local listeners, in place of tor's SOCKS port and onion services.
type fakeTor struct {
	mu    sync.Mutex
	addrs map[string]string
	dials int
	delay time.Duration // how long setting up a connection takes (descriptor, introduction, rendezvous)
}

func (f *fakeTor) route(t *testing.T) *OnionRoute {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	id := fakeID(t)
	f.mu.Lock()
	f.addrs[id] = l.Addr().String()
	f.mu.Unlock()
	return &OnionRoute{ID: id, Listener: l, Dial: func(ctx context.Context, to string, port int) (net.Conn, error) {
		f.mu.Lock()
		addr, dials, delay := f.addrs[to], f.dials+1, f.delay
		f.dials = dials
		f.mu.Unlock()
		if port != OnionPort || addr == "" {
			return nil, net.ErrClosed
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}}
}

func onionHost(t *testing.T, tor *fakeTor) (*Onion, *OnionRoute, host.Host) {
	t.Helper()
	return onionHostWith(t, tor, Config{})
}

// onionHostWith is onionHost with cfg's relay settings.
func onionHostWith(t *testing.T, tor *fakeTor, cfg Config) (*Onion, *OnionRoute, host.Host) {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	o := NewOnion()
	cfg.Listen, cfg.Onion, cfg.NoHolePunch = []string{"/ip4/127.0.0.1/tcp/0"}, o, true
	h, err := NewHost(id, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	r := tor.route(t)
	o.SetRoute(r)
	addr, err := OnionAddr(r.ID, OnionPort)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Network().Listen(addr); err != nil {
		t.Fatal(err)
	}
	return o, r, h
}

// Two nodes that know only each other's onion address connect through it, authenticated as on any transport, and
// the onion address goes in the hints.
func TestOnionConnects(t *testing.T) {
	t.Parallel()
	tor := &fakeTor{addrs: map[string]string{}}
	_, _, a := onionHost(t, tor)
	_, rb, b := onionHost(t, tor)
	addr, _ := OnionAddr(rb.ID, OnionPort)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.Connect(ctx, peer.AddrInfo{ID: b.ID(), Addrs: []ma.Multiaddr{addr}}); err != nil {
		t.Fatal(err)
	}
	conns := a.Network().ConnsToPeer(b.ID())
	if len(conns) == 0 || conns[0].Stat().Limited {
		t.Fatalf("conns %v", conns)
	}
	if _, err := conns[0].RemoteMultiaddr().ValueForProtocol(ma.P_ONION3); err != nil {
		t.Fatalf("remote %s", conns[0].RemoteMultiaddr())
	}
	hints := Hints(b, 4, 256)
	if !slices.ContainsFunc(hints, func(h string) bool { return strings.HasPrefix(h, "/onion3/"+rb.ID+":7401/p2p/") }) {
		t.Fatalf("no onion hint in %v", hints)
	}
	// A contact's hints with an onion address keep it.
	got, err := AddrsFor(b.ID(), hints)
	if err != nil || !slices.ContainsFunc(got, func(a ma.Multiaddr) bool { return a.Equal(addr) }) {
		t.Fatalf("AddrsFor %v %v", got, err)
	}
}

// An onion service slower to reach than a dial may take is reached through Warm, which has the caller's time; the
// dial after it takes the kept stream instead of asking tor again. A kept stream nobody dials is closed.
func TestOnionWarm(t *testing.T) {
	t.Parallel()
	tor := &fakeTor{addrs: map[string]string{}}
	oa, _, a := onionHost(t, tor)
	_, rb, b := onionHost(t, tor)
	addr, _ := OnionAddr(rb.ID, OnionPort)
	tor.mu.Lock()
	tor.delay = 600 * time.Millisecond
	tor.mu.Unlock()
	connect := func(within time.Duration) error {
		ctx, cancel := context.WithTimeout(context.Background(), within)
		defer cancel()
		ClearDialBackoff(a, b.ID())
		return a.Connect(ctx, peer.AddrInfo{ID: b.ID(), Addrs: []ma.Multiaddr{addr}})
	}
	if err := connect(300 * time.Millisecond); err == nil {
		t.Fatal("connected faster than tor can")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := oa.Warm(ctx, addr); err != nil {
		t.Fatal(err)
	}
	tor.mu.Lock()
	before := tor.dials
	tor.mu.Unlock()
	// The swarm holds an onion address back for onionDelay (onionLast), even when it is the only one, so the dial
	// starts only then: the context has to outlast that plus the Noise and yamux upgrade on a busy machine. A longer
	// context proves nothing away: that tor isn't asked again shows the kept stream was used (a new one would count a
	// dial). The kept stream outlives the wait (WarmFor > onionDelay).
	if WarmFor <= onionDelay {
		t.Fatalf("a kept stream (%v) would be gone before the swarm dials an onion address (%v)", WarmFor, onionDelay)
	}
	if err := connect(onionDelay + 30*time.Second); err != nil {
		t.Fatalf("connect after Warm: %v", err)
	}
	tor.mu.Lock()
	after := tor.dials
	tor.mu.Unlock()
	if after != before {
		t.Fatalf("the dial asked tor again (%d → %d)", before, after)
	}
	// Stopping tor drops what Warm kept.
	if err := oa.Warm(ctx, addr); err != nil {
		t.Fatal(err)
	}
	oa.SetRoute(nil)
	oa.mu.Lock()
	left := len(oa.warm)
	oa.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d kept streams after tor stopped", left)
	}
	if err := oa.Warm(ctx, addr); !errors.Is(err, ErrNoOnion) {
		t.Fatalf("Warm without tor: %v", err)
	}
}

// Onion addresses are dialed last, after the others had time to answer.
func TestOnionDialedLast(t *testing.T) {
	t.Parallel()
	onion, _ := OnionAddr(fakeID(t), OnionPort)
	direct := ma.StringCast("/ip4/192.168.1.20/tcp/7401")
	relay := ma.StringCast("/ip4/8.8.8.8/tcp/7401/p2p/12D3KooWAbViyNUyK4vgrD5e6aL5wEavnZbQE3gcxjwrjcp5NHoh/p2p-circuit")
	ranked := onionLast([]ma.Multiaddr{onion, direct, relay})
	var od, most time.Duration
	for _, r := range ranked {
		if r.Addr.Equal(onion) {
			od = r.Delay
		} else {
			most = max(most, r.Delay)
		}
	}
	if len(ranked) != 3 || od < most+onionDelay {
		t.Fatalf("onion delay %v, others up to %v", od, most)
	}
}

// A node that relays for its contacts (the default) also runs libp2p's NAT service, whose dial-back hosts are built
// from the same transports under throwaway keys. The onion address must still answer as the node itself: a peer that
// reached it saw one of those keys and refused it ("peer id mismatch"), so nobody could come in through Tor.
func TestOnionAnswersAsTheNodeWithNATService(t *testing.T) {
	t.Parallel()
	tor := &fakeTor{addrs: map[string]string{}}
	cfg := Config{RelayService: RelayContacts, IsContact: func(peer.ID) bool { return false }}
	_, _, a := onionHostWith(t, tor, cfg)
	_, rb, b := onionHostWith(t, tor, cfg)
	addr, _ := OnionAddr(rb.ID, OnionPort)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.Connect(ctx, peer.AddrInfo{ID: b.ID(), Addrs: []ma.Multiaddr{addr}}); err != nil {
		t.Fatal(err)
	}
}

// Without a route (no tor), the transport neither dials nor listens.
func TestOnionWithoutTor(t *testing.T) {
	t.Parallel()
	o := NewOnion().constructor(nil, nil)
	addr, _ := OnionAddr(fakeID(t), OnionPort)
	if o.CanDial(addr) {
		t.Fatal("dials without tor")
	}
	if _, err := o.Listen(addr); err == nil {
		t.Fatal("listens without tor")
	}
}

// Tor stops and starts again (a phone that needed it, then didn't, then does): the same onion address listens again.
func TestOnionListensAgain(t *testing.T) {
	t.Parallel()
	tor := &fakeTor{addrs: map[string]string{}}
	_, _, a := onionHost(t, tor)
	ob, rb, b := onionHost(t, tor)
	addr, _ := OnionAddr(rb.ID, OnionPort)
	_ = rb.Listener.Close() // tor stopped
	ob.SetRoute(nil)
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tor.mu.Lock()
	tor.addrs[rb.ID] = l.Addr().String()
	tor.mu.Unlock()
	ob.SetRoute(&OnionRoute{ID: rb.ID, Listener: l, Dial: rb.Dial})
	deadline := time.Now().Add(time.Minute) // a ceiling, not a delay: the loop ends as soon as it listens
	for {
		err := b.Network().Listen(addr)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("listen again: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.Connect(ctx, peer.AddrInfo{ID: b.ID(), Addrs: []ma.Multiaddr{addr}}); err != nil {
		t.Fatal(err)
	}
}
