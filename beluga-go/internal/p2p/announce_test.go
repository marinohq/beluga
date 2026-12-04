package p2p

import (
	"context"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"

	"github.com/marinohq/beluga/beluga-go/internal/identity"
)

func TestAnnounced(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{
		"/ip4/203.0.113.5/tcp/7401":                        false, // documentation range: not a public address
		"/ip4/8.8.8.8/tcp/7401":                            true,
		"/ip4/8.8.8.8/udp/7401/quic-v1":                    true,
		"/ip6/2607:f8b0:4005:805::200e/tcp/1":              true,
		"/ip6/2607:f8b0:4005:805:21a:2bff:fe3c:4d5e/tcp/1": false, // interface ID from a MAC address
		"/ip6/2607:f8b0:4005:805::200e/udp/7401/quic-v1":   true,
		"/ip4/127.0.0.1/tcp/7401":                          false,
		"/ip4/192.168.1.20/tcp/7401":                       false,
		"/ip4/10.0.0.7/udp/7401/quic-v1":                   false,
		"/ip4/172.17.0.1/tcp/7401":                         false, // Docker
		"/ip4/192.168.122.1/tcp/7401":                      false, // libvirt
		"/ip4/100.64.0.5/tcp/7401":                         false, // Tailscale, carrier NAT
		"/ip4/169.254.3.4/tcp/7401":                        false,
		"/ip6/fe80::1/tcp/7401":                            false,
		"/ip6/fd7a:115c:a1e0::1/tcp/7401":                  false, // ULA, Tailscale
		"/ip6/::1/tcp/7401":                                false,
		"/dns4/laptop.local/tcp/7401":                      false,
		"/ip6/::ffff:192.168.1.20/tcp/7401":                false, // IPv4 in IPv6
		"/ip6/64:ff9b::c0a8:114/tcp/7401":                  false, // NAT64 form of 192.168.1.20
		"/ip4/8.8.8.8/tcp/1/p2p-circuit":                   true,
		"/ip4/192.168.1.9/tcp/7401/p2p-circuit":            false, // the relay's LAN address
	} {
		got := len(announced([]ma.Multiaddr{ma.StringCast(s)})) == 1
		if got != want {
			t.Errorf("%s announced: %v", s, got)
		}
	}
}

func tcpPort(h host.Host) string {
	for _, a := range h.Network().ListenAddresses() {
		if p, err := a.ValueForProtocol(ma.P_TCP); err == nil {
			return p
		}
	}
	return ""
}

// What a stranger learns from identify has no build and no address of the local network, while the node's own
// invites still carry them.
func TestStrangerLearnsNoLocalAddresses(t *testing.T) {
	t.Parallel()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	// All interfaces: the machine's own addresses are what must not get out.
	h, err := NewHost(id, Config{Listen: []string{"/ip4/0.0.0.0/tcp/0", "/ip4/0.0.0.0/udp/0/quic-v1"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close() }()
	stranger, err := libp2p.New(libp2p.NoListenAddrs)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stranger.Close() }()
	sub, err := stranger.EventBus().Subscribe(new(event.EvtPeerIdentificationCompleted))
	if err != nil {
		t.Fatal(err)
	}
	port := tcpPort(h)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := stranger.Connect(ctx, peer.AddrInfo{ID: h.ID(), Addrs: []ma.Multiaddr{ma.StringCast("/ip4/127.0.0.1/tcp/" + port)}}); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-sub.Out():
		ev := e.(event.EvtPeerIdentificationCompleted)
		if ev.AgentVersion != "beluga" {
			t.Errorf("agent version %q", ev.AgentVersion)
		}
		for _, a := range ev.ListenAddrs {
			if !manet.IsPublicAddr(a) {
				t.Errorf("stranger learned %s", a)
			}
		}
	case <-ctx.Done():
		t.Fatal("no identify result")
	}

	// Invites and HINTS: everything the interfaces have, as before.
	ifaces, err := h.Network().InterfaceListenAddresses()
	if err != nil {
		t.Fatal(err)
	}
	hints := strings.Join(Hints(h, 100, 1000), "\n")
	for _, a := range RankAddrs(ifaces) {
		if a.String() == "/p2p-circuit" {
			continue // the relay listener's own name, not an address
		}
		if !strings.Contains(hints, a.String()+"/p2p/") {
			t.Errorf("hints lack %s", a)
		}
	}
	if !slices.ContainsFunc(AllAddrs(h), manet.IsPrivateAddr) && slices.ContainsFunc(ifaces, manet.IsPrivateAddr) {
		t.Error("AllAddrs lost the local network")
	}
}

// An invite or a contact's HINTS can't make this node look a name up (that would show the user to a DNS server of
// the contact's choice). Private addresses stay: that is how contacts on one network reach each other.
func TestAddrsForTakesIPAddressesOnly(t *testing.T) {
	t.Parallel()
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := PeerIDFromPub(id.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	self := "/p2p/" + pid.String()
	relay := "/p2p/12D3KooWAbViyNUyK4vgrD5e6aL5wEavnZbQE3gcxjwrjcp5NHoh/p2p-circuit"
	keep := []string{
		"/ip4/192.168.1.20/tcp/7401", "/ip6/fd00::1/udp/7401/quic-v1", "/ip4/127.0.0.1/tcp/1", "/ip4/8.8.8.8/tcp/7401" + relay,
	}
	drop := []string{
		"/dns4/localhost/tcp/34999", "/dns/evil.example/tcp/1", "/dns6/evil.example/tcp/1", "/dnsaddr/evil.example",
		"/dns4/evil.example/tcp/1" + relay,
	}
	var hints []string
	for i := range drop {
		hints = append(hints, drop[i]+self)
		if i < len(keep) {
			hints = append(hints, keep[i]+self)
		}
	}
	got, err := AddrsFor(pid, hints)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, a := range got {
		s = append(s, a.String())
	}
	if !slices.Equal(s, keep) {
		t.Fatalf("kept %v", s)
	}
}

// Names that libp2p itself learns (identify, the DHT) are not looked up either.
func TestHostLooksUpNoNames(t *testing.T) {
	t.Parallel()
	ids := make([]host.Host, 2)
	for i := range ids {
		id, err := identity.Generate()
		if err != nil {
			t.Fatal(err)
		}
		h, err := NewHost(id, Config{Listen: []string{"/ip4/127.0.0.1/tcp/0"}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = h.Close() }()
		ids[i] = h
	}
	port := tcpPort(ids[1])
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	byName := peer.AddrInfo{ID: ids[1].ID(), Addrs: []ma.Multiaddr{ma.StringCast("/dns4/localhost/tcp/" + port)}}
	if err := ids[0].Connect(ctx, byName); err == nil {
		t.Fatal("localhost was looked up and dialled")
	}
}

// The node's own list, without libp2p's: the two overlap, and neither is to be relied on alone.
func TestPublicIP(t *testing.T) {
	t.Parallel()
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "2607:f8b0:4005:805::200e": true, "100.64.0.1": false, "100.127.255.254": false, "100.128.0.1": true,
		"10.1.2.3": false, "172.17.0.1": false, "192.168.122.1": false, "169.254.1.1": false, "127.0.0.1": false, "0.0.0.0": false,
		"fd7a:115c:a1e0::1": false, "fe80::1": false, "::1": false, "64:ff9b::a00:1": false, "64:ff9b::808:808": true,
		"2001:db8:1::21a:2bff:fe3c:4d5e": false, "2a01:4f8::21a:2bff:fe3c:4d5e": false, "::ffff:8.8.8.8": true,
	} {
		if got := publicIP(net.ParseIP(ip)); got != want {
			t.Errorf("%s public: %v", ip, got)
		}
	}
}

// Two nodes reach each other over IPv6, on TCP and on QUIC, from the hints alone (ADR 0018).
func TestDialOverIPv6(t *testing.T) {
	t.Parallel()
	listen := []string{"/ip6/::1/tcp/0", "/ip6/::1/udp/0/quic-v1"}
	newHost := func() host.Host {
		id, err := identity.Generate()
		if err != nil {
			t.Fatal(err)
		}
		h, err := NewHost(id, Config{Listen: listen})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close() })
		return h
	}
	a, b := newHost(), newHost()
	addrs, err := AddrsFor(b.ID(), Hints(b, 16, 1000))
	if err != nil {
		t.Fatal(err)
	}
	for _, transport := range []int{ma.P_TCP, ma.P_QUIC_V1} {
		var via []ma.Multiaddr
		for _, x := range addrs {
			if _, err := x.ValueForProtocol(transport); err == nil && strings.HasPrefix(x.String(), "/ip6/") {
				via = append(via, x)
			}
		}
		if len(via) == 0 {
			t.Fatalf("no IPv6 hint for protocol %d in %v", transport, addrs)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := a.Connect(ctx, peer.AddrInfo{ID: b.ID(), Addrs: via})
		cancel()
		if err != nil {
			t.Fatalf("protocol %d: %v", transport, err)
		}
		_ = a.Network().ClosePeer(b.ID())
	}
}
