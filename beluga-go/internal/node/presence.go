package node

import (
	"sync"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/store"
)

// Presence is what this node knows about its own link to a contact: online while a libp2p connection to it is
// open, direct or relayed. Nothing is announced to anyone (spec/local-api.md, contact.presence).

// The routes of an open connection to a contact (spec/local-api.md, Contact.route).
const (
	routeDirect = "direct" // nobody in between; each side sees the other's address
	routeRelay  = "relay"  // through another Beluga node, which passes on what it can't read
	routeTor    = "tor"    // through Tor: neither side learns the other's address from it
)

// View is the API view of a contact: store.Contact.Public plus "online", "route" and "unread".
func (n *Node) View(c store.Contact) map[string]any {
	v := c.Public()
	route := n.route(c.Pub)
	v["online"] = route != ""
	if route != "" {
		v["route"] = route
	}
	v["unread"] = n.unread(c.Pub)
	return v
}

// route is how this node reaches a contact now, "" while it doesn't.
func (n *Node) route(pub []byte) string {
	pid, err := p2p.PeerIDFromPub(pub)
	if err != nil {
		return ""
	}
	return routeTo(n.host.Network(), pid)
}

// routeTo names the most direct of the open connections to pid, the one libp2p uses for new streams; "" when offline.
func routeTo(net network.Network, pid peer.ID) string {
	if net.Connectedness(pid) != network.Connected {
		return ""
	}
	addrs := make([]ma.Multiaddr, 0, 2)
	for _, c := range net.ConnsToPeer(pid) {
		addrs = append(addrs, c.RemoteMultiaddr())
	}
	return routeOf(addrs)
}

// routeOf names the most direct route among the remote addresses of open connections, "" for none.
func routeOf(addrs []ma.Multiaddr) string {
	route := ""
	for _, a := range addrs {
		switch {
		case has(a, ma.P_CIRCUIT): // before Tor: a relay may itself be reached through Tor
			route = routeRelay
		case has(a, ma.P_ONION3):
			if route == "" {
				route = routeTor
			}
		default:
			return routeDirect
		}
	}
	return route
}

func has(a ma.Multiaddr, protocol int) bool {
	_, err := a.ValueForProtocol(protocol)
	return err == nil
}

// presence turns libp2p connection notifications into contact.presence events, one per change, and into
// contact.route when a contact stays online over another route.
type presence struct {
	n    *Node
	mu   sync.Mutex
	last map[peer.ID]string // the route last announced, "" for offline; guarded by mu
}

func (p *presence) update(pid peer.ID) {
	pub, err := p2p.PubFromPeerID(pid)
	if err != nil {
		return
	}
	c, ok := p.n.store.Get(pub)
	if !ok {
		return
	}
	p.record(pid, c.Short(), func() string { return routeTo(p.n.host.Network(), pid) })
}

// record asks for the state and announces a change under one lock: updates run beside each other, and an older answer
// must not be recorded, or announced, after a newer one.
func (p *presence) record(pid peer.ID, short string, route func() string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := route()
	prev, known := p.last[pid] // a contact is usually added over an open connection: the first sighting counts
	p.last[pid] = now
	switch {
	case !known || (prev == "") != (now == ""):
		ev := Event{"contact": short, "online": now != ""}
		if now != "" {
			ev["route"] = now
		}
		p.n.events.emit("contact.presence", ev)
	case prev != now:
		p.n.events.emit("contact.route", Event{"contact": short, "route": now})
	}
	if now == "" { // the next connection gets the profile again: the contact may have lost it (a new install)
		p.n.mu.Lock()
		delete(p.n.toldProfile, pid)
		p.n.mu.Unlock()
	}
}

func (p *presence) Connected(_ network.Network, c network.Conn)    { go p.update(c.RemotePeer()) }
func (p *presence) Disconnected(_ network.Network, c network.Conn) { go p.update(c.RemotePeer()) }
func (p *presence) Listen(network.Network, ma.Multiaddr)           {}
func (p *presence) ListenClose(network.Network, ma.Multiaddr)      {}
