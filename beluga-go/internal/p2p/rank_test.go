package p2p

import (
	"testing"

	ma "github.com/multiformats/go-multiaddr"
)

func TestRankAddrs(t *testing.T) {
	t.Parallel()
	in := []string{
		"/ip4/127.0.0.1/tcp/7401", "/ip6/::1/tcp/7401", "/ip6/fe80::1/udp/7401/quic-v1",
		"/ip4/172.17.0.1/tcp/7401", "/ip4/192.168.1.20/udp/7401/quic-v1", "/ip4/192.168.1.20/tcp/7401",
		"/ip4/203.0.113.5/tcp/7401", "/ip6/2001:db8::5/tcp/7401",
		"/ip4/100.64.0.5/tcp/7401", "/ip4/192.168.122.1/tcp/7401", "/ip4/10.88.0.1/tcp/7401",
	}
	var addrs []ma.Multiaddr
	for _, s := range in {
		addrs = append(addrs, ma.StringCast(s))
	}
	got := RankAddrs(addrs)
	want := []string{
		"/ip4/203.0.113.5/tcp/7401", "/ip6/2001:db8::5/tcp/7401", "/ip4/192.168.1.20/tcp/7401", "/ip4/100.64.0.5/tcp/7401",
		"/ip4/172.17.0.1/tcp/7401", "/ip4/192.168.122.1/tcp/7401", "/ip4/10.88.0.1/tcp/7401",
		"/ip4/192.168.1.20/udp/7401/quic-v1",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Errorf("%d: %s, want %s", i, got[i], want[i])
		}
	}
	// Loopback only: kept, since nothing better exists.
	if got := RankAddrs([]ma.Multiaddr{ma.StringCast("/ip4/127.0.0.1/tcp/1")}); len(got) != 1 {
		t.Fatalf("loopback-only: %v", got)
	}
}
