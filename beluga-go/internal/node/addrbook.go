package node

import (
	"context"
	"log/slog"

	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// runAddressBook keeps contacts' stored addresses current (research V1). Whenever libp2p identifies a contact on an
// authenticated connection, the addresses it says it listens on replace the stored libp2p hints, so a contact whose
// IP or port changed stays reachable after either node restarts. Only contacts are recorded, and the addresses come
// from the contact itself over its own authenticated connection, never from a third party.
func (n *Node) runAddressBook(ctx context.Context) {
	sub, err := n.host.EventBus().Subscribe(new(event.EvtPeerIdentificationCompleted))
	if err != nil {
		slog.Debug("identify events unavailable", "err", err)
		return
	}
	defer func() { _ = sub.Close() }()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-sub.Out():
			if !ok {
				return
			}
			if ev, ok := e.(event.EvtPeerIdentificationCompleted); ok {
				n.rememberAddrs(ctx, ev.Peer, ev.ListenAddrs)
			}
		}
	}
}

// rememberAddrs stores addrs as pid's hints if pid is a contact.
func (n *Node) rememberAddrs(ctx context.Context, pid peer.ID, addrs []ma.Multiaddr) {
	pub, err := p2p.PubFromPeerID(pid)
	if err != nil || !n.store.IsContact(pub) {
		return
	}
	n.showedUp(pub) // connected right now: pending messages can go
	hints := hintsFor(pid, addrs)
	changed, err := n.store.UpdateHints(ctx, pub, hints)
	if err != nil {
		slog.Warn("could not save a contact's new addresses", "err", err)
		return
	}
	if changed {
		slog.Debug("contact addresses updated", "peer", pid.ShortString(), "count", len(hints)) // never the addresses
	}
}

// hintsFor renders addrs as "/…/p2p/<pid>" invite hints within the wire limits.
func hintsFor(pid peer.ID, addrs []ma.Multiaddr) []string {
	self, err := ma.NewComponent("p2p", pid.String())
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if _, err := a.ValueForProtocol(ma.P_P2P); err == nil && !isCircuit(a) {
			continue // already names a peer; only circuit addresses carry the relay's ID
		}
		s := a.Encapsulate(self).String()
		if len(s) <= wire.MaxHintLen && len(out) < wire.MaxHints {
			out = append(out, s)
		}
	}
	return out
}

func isCircuit(a ma.Multiaddr) bool {
	_, err := a.ValueForProtocol(ma.P_CIRCUIT)
	return err == nil
}
