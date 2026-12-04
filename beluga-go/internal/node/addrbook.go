package node

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/chat"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// runAddressBook keeps contacts' stored addresses current (research V1). Whenever libp2p identifies a contact on an
// authenticated connection, the public addresses it says it listens on replace the stored public hints, and this node
// sends it HINTS, which have the local ones too (identify tells everyone, so it leaves those out; p2p.announced). So
// a contact whose IP or port changed stays reachable after either node restarts. Only contacts are recorded, and the
// addresses come from the contact itself over its own authenticated connection, never from a third party.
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
				n.identified(ctx, ev.Peer, ev.ListenAddrs)
			}
		}
	}
}

// identified handles a peer whose identify message named addrs.
func (n *Node) identified(ctx context.Context, pid peer.ID, addrs []ma.Multiaddr) {
	pub, err := p2p.PubFromPeerID(pid)
	if err != nil {
		return
	}
	c, ok := n.store.Get(pub)
	if !ok {
		return
	}
	go n.tellHints(ctx, pid)
	go n.tellProfile(ctx, pid)
	if len(addrs) == 0 { // nothing public: its HINTS say where it is
		n.showedUp(pub)
		return
	}
	complete := slices.ContainsFunc(addrs, func(a ma.Multiaddr) bool { return !p2p.Announced(a) })
	if !complete { // public addresses only: keep the others, they come with HINTS
		if known, err := p2p.AddrsFor(pid, c.Hints); err == nil {
			addrs = append(slices.Clone(addrs), slices.DeleteFunc(known, p2p.Announced)...)
		}
	}
	n.rememberAddrs(ctx, pid, addrs)
}

// hintsEvery bounds how often the same hints go to one contact that keeps connecting.
const hintsEvery = time.Minute

// tellHints sends this node's current addresses to a contact that is connected: HINTS alone on a chat stream (spec
// §5.2), unless it just got the same ones.
func (n *Node) tellHints(ctx context.Context, pid peer.ID) {
	hints := n.Hints()
	if len(hints) == 0 {
		return
	}
	now, text := time.Now(), strings.Join(hints, "\n")
	n.mu.Lock()
	last, ok := n.toldHints[pid]
	if ok && last.text == text && now.Sub(last.at) < hintsEvery {
		n.mu.Unlock()
		return
	}
	n.toldHints[pid] = toldHints{text, now}
	n.mu.Unlock()
	ctx, cancel := context.WithTimeout(network.WithNoDial(ctx, "hints"), streamTimeout)
	defer cancel()
	s, err := n.host.NewStream(ctx, pid, p2p.ProtoChat)
	if err != nil {
		return // gone again, or not a contact of ours any more on its side
	}
	defer func() { _ = s.Close() }()
	_ = s.SetDeadline(now.Add(streamTimeout))
	if err := chat.SendHints(s, hints); err != nil {
		slog.Debug("hints not sent", "peer", pid.ShortString())
	}
}

// toldHints is what tellHints last sent to a peer.
type toldHints struct {
	text string
	at   time.Time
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
