package p2p

import (
	"net"
	"slices"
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

// A device that can't list its own interfaces (Android 11+) gets one address per IP it reports, for each listener on
// all interfaces of that family; loopback, link-local and MAC-derived addresses don't go in.
func TestExpandListen(t *testing.T) {
	listen := []ma.Multiaddr{
		ma.StringCast("/ip4/0.0.0.0/tcp/7401"), ma.StringCast("/ip4/0.0.0.0/udp/7401/quic-v1"),
		ma.StringCast("/ip6/::/tcp/7401"), ma.StringCast("/ip4/127.0.0.1/tcp/9999"),
	}
	ips := []net.IP{
		net.ParseIP("192.168.1.20"), net.ParseIP("2a02:8070:1:2:3c4d:5e6f:7a8b:9c0d"), net.ParseIP("127.0.0.1"),
		net.ParseIP("fe80::1"), net.ParseIP("2a02:8070:1:2:0211:22ff:fe33:4455"), nil,
	}
	var got []string
	for _, a := range expandListen(listen, ips) {
		got = append(got, a.String())
	}
	want := []string{
		"/ip4/192.168.1.20/tcp/7401", "/ip4/192.168.1.20/udp/7401/quic-v1",
		"/ip6/2a02:8070:1:2:3c4d:5e6f:7a8b:9c0d/tcp/7401",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	many := make([]net.IP, 40)
	for i := range many {
		many[i] = net.IPv4(10, 0, 0, byte(i+1))
	}
	if n := len(expandListen(listen[:1], many)); n != MaxLocalIPs {
		t.Fatalf("%d addresses from 40 IPs, want %d", n, MaxLocalIPs)
	}
}
