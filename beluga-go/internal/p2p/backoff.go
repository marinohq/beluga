package p2p

import (
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/net/swarm"
)

// ClearDialBackoff forgets libp2p's dial backoff for pid. A dial the node makes on purpose (redeeming an invite,
// sending a message) must not fail at once because a background dial to the same peer failed moments earlier: the
// DHT learns non-contacts' addresses from contacts and dials them, their connection gate refuses, and the swarm then
// backs off that peer for seconds. The node paces its own retries (the outbox), so it doesn't need libp2p's.
func ClearDialBackoff(h host.Host, pid peer.ID) {
	if s, ok := h.Network().(*swarm.Swarm); ok {
		s.Backoff().Clear(pid)
	}
}
