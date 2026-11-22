package node

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

const (
	maxRelays      = 2
	relayCheck     = 30 * time.Second
	renewBefore    = 5 * time.Minute
	reserveTimeout = 15 * time.Second
	// relayRetry spaces out attempts at contacts that refused or were unreachable.
	relayRetry = 5 * time.Minute
)

// isContact reports whether pid belongs to a contact (the relay ACL, ADR 0005).
func isContact(st *store.Store, pid peer.ID) bool {
	pub, err := p2p.PubFromPeerID(pid)
	return err == nil && st.IsContact(pub)
}

// reservation is one relay slot held with a contact, and the addresses through it.
type reservation struct {
	expires time.Time
	circuit []string // "<relay addr>/p2p/<relay>/p2p-circuit/p2p/<self>"
}

// relays keeps up to two reservations with contacts that run a relay, while this node is unreachable.
type relays struct {
	held    map[peer.ID]reservation // guarded by Node.mu
	retryAt map[peer.ID]time.Time   // guarded by Node.mu
	private bool                    // guarded by Node.mu
}

// runRelays watches reachability and new contacts, and keeps reservations fresh until ctx ends.
func (n *Node) runRelays(ctx context.Context) {
	sub, err := n.host.EventBus().Subscribe(new(event.EvtLocalReachabilityChanged))
	if err != nil {
		slog.Debug("reachability events unavailable", "err", err)
		return
	}
	defer func() { _ = sub.Close() }()
	evs, unsub := n.events.subscribe() // a new contact may be a relay: try it at once
	defer unsub()
	if n.cfg.BehindNAT {
		n.setPrivate(true)
	}
	tick := time.NewTicker(relayCheck)
	defer tick.Stop()
	for {
		n.keepReservations(ctx)
		if !n.waitRelayTrigger(ctx, sub.Out(), evs, tick.C) {
			return
		}
	}
}

// waitRelayTrigger blocks until reachability changes, a contact is added, or the timer fires. It returns
// false when the node is closing.
func (n *Node) waitRelayTrigger(ctx context.Context, reach <-chan any, evs <-chan Event, tick <-chan time.Time) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case e := <-reach:
			if ev, ok := e.(event.EvtLocalReachabilityChanged); ok && !n.cfg.BehindNAT {
				n.setPrivate(ev.Reachability == network.ReachabilityPrivate)
			}
			return true
		case ev, ok := <-evs:
			if !ok {
				return false
			}
			if ev["type"] == "contact.added" {
				return true
			}
		case <-tick:
			return true
		}
	}
}

func (n *Node) setPrivate(p bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.relays.private = p
	if !p {
		clear(n.relays.held) // reachable directly: stop advertising relayed addresses
	}
}

// keepReservations renews expiring slots and tries more contacts until two relays hold one.
func (n *Node) keepReservations(ctx context.Context) {
	now := time.Now()
	n.mu.Lock()
	if !n.relays.private {
		n.mu.Unlock()
		return
	}
	for id, r := range n.relays.held {
		if now.After(r.expires.Add(-renewBefore)) {
			delete(n.relays.held, id)
		}
	}
	need := maxRelays - len(n.relays.held)
	skip := map[peer.ID]bool{}
	for id := range n.relays.held {
		skip[id] = true
	}
	for id, t := range n.relays.retryAt {
		if now.Before(t) {
			skip[id] = true
		}
	}
	n.mu.Unlock()

	for _, c := range n.store.Contacts() {
		if need <= 0 || ctx.Err() != nil {
			return
		}
		pid, err := p2p.PeerIDFromPub(c.Pub)
		if err != nil || skip[pid] {
			continue
		}
		addrs, err := p2p.AddrsFor(pid, c.Hints)
		if err != nil {
			continue
		}
		if r, ok := n.reserve(ctx, peer.AddrInfo{ID: pid, Addrs: onlyDirect(addrs)}); ok {
			n.mu.Lock()
			n.relays.held[pid] = r
			n.mu.Unlock()
			need--
			slog.Debug("relay reservation", "relay", pid.ShortString(), "expires", r.expires)
		} else {
			n.mu.Lock()
			n.relays.retryAt[pid] = now.Add(relayRetry)
			n.mu.Unlock()
		}
	}
}

// onlyDirect drops relayed addresses: a relay must be reached directly.
func onlyDirect(addrs []ma.Multiaddr) []ma.Multiaddr {
	return slices.DeleteFunc(slices.Clone(addrs), func(a ma.Multiaddr) bool {
		_, err := a.ValueForProtocol(ma.P_CIRCUIT)
		return err == nil
	})
}

// reserve asks one contact for a slot. Contacts without a relay service, or that refuse, return false.
func (n *Node) reserve(parent context.Context, ai peer.AddrInfo) (reservation, bool) {
	ctx, cancel := context.WithTimeout(parent, reserveTimeout)
	defer cancel()
	if len(ai.Addrs) > 0 {
		n.host.Peerstore().AddAddrs(ai.ID, ai.Addrs, peerstore.TempAddrTTL)
	}
	if err := n.host.Connect(ctx, peer.AddrInfo{ID: ai.ID}); err != nil {
		return reservation{}, false
	}
	rsvp, err := client.Reserve(ctx, n.host, peer.AddrInfo{ID: ai.ID})
	if err != nil {
		return reservation{}, false
	}
	// The relay vouches only for its public addresses. The address this node used to reach it works too,
	// and is often the only one on a LAN or behind the relay owner's own router.
	via := slices.Clone(rsvp.Addrs)
	for _, c := range n.host.Network().ConnsToPeer(ai.ID) {
		if a, err := ma.NewComponent("p2p", ai.ID.String()); err == nil {
			via = append(via, c.RemoteMultiaddr().Encapsulate(a))
		}
	}
	self, err := ma.NewComponent("p2p", n.host.ID().String())
	if err != nil {
		return reservation{}, false
	}
	circuit := ma.StringCast("/p2p-circuit")
	var out []string
	for _, a := range ma.Unique(via) {
		if _, err := a.ValueForProtocol(ma.P_CIRCUIT); err == nil {
			continue
		}
		out = append(out, a.Encapsulate(circuit).Encapsulate(self).String())
	}
	return reservation{expires: rsvp.Expiration, circuit: out}, len(out) > 0
}

// relayHints are the addresses through this node's current reservations.
func (n *Node) relayHints() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	for _, r := range n.relays.held {
		out = append(out, r.circuit...)
	}
	slices.Sort(out)
	return out
}
