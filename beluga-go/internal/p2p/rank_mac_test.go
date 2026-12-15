package p2p

import (
	"testing"

	ma "github.com/multiformats/go-multiaddr"
)

// A Mac on a network with IPv6 has a stable-privacy address and a new temporary address every day, and macOS keeps
// the older temporary ones for about a week. Each is a separate global IPv6 address, and global IPv6 ranks above a
// private IPv4 address, so they used to fill a short invite (4 addresses in the desktop app, 3 in the TUI's QR code)
// and push the LAN address out. A friend whose router drops incoming IPv6, as most home routers do, then had no
// address that worked. A short invite now carries one address of each kind first.
func TestRankAddrsKeepsLANAddressInShortInvite(t *testing.T) {
	t.Parallel()
	in := []string{
		"/ip6/2a02:8070:1:2:1c3a:9f2b:4d5e:6a7b/tcp/7401", // stable privacy
		"/ip6/2a02:8070:1:2:8d1e:22c4:913b:5f60/tcp/7401", // temporary, today
		"/ip6/2a02:8070:1:2:61f4:7b0a:c2d9:e813/tcp/7401", // temporary, deprecated
		"/ip6/2a02:8070:1:2:b3c7:0e95:4a1f:2d86/tcp/7401", // temporary, deprecated
		"/ip6/2a02:8070:1:2:5e08:d6a2:f17c:9b34/tcp/7401", // temporary, deprecated
		"/ip4/192.168.1.23/tcp/7401",
		"/ip4/192.168.1.23/udp/7401/quic-v1",
		"/ip6/2a02:8070:1:2:1c3a:9f2b:4d5e:6a7b/udp/7401/quic-v1",
	}
	var addrs []ma.Multiaddr
	for _, s := range in {
		addrs = append(addrs, ma.StringCast(s))
	}
	got := RankAddrs(addrs)
	for _, n := range []int{3, 4} { // the TUI's QR code, the desktop app's invite
		found := false
		for _, a := range got[:n] {
			if a.String() == "/ip4/192.168.1.23/tcp/7401" {
				found = true
			}
		}
		if !found {
			t.Errorf("first %d hints have no LAN address: %v", n, got[:n])
		}
	}
	if got[0].String() != "/ip6/2a02:8070:1:2:1c3a:9f2b:4d5e:6a7b/tcp/7401" {
		t.Errorf("first hint %s, want the global IPv6 address", got[0])
	}
}
