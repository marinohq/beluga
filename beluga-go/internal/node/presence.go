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

// View is the API view of a contact: store.Contact.Public plus "online" and "unread".
func (n *Node) View(c store.Contact) map[string]any {
	v := c.Public()
	v["online"] = n.online(c.Pub)
	v["unread"] = n.unread(c.Pub)
	return v
}

func (n *Node) online(pub []byte) bool {
	pid, err := p2p.PeerIDFromPub(pub)
	if err != nil {
		return false
	}
	return n.host.Network().Connectedness(pid) == network.Connected
}

// presence turns libp2p connection notifications into contact.presence events, one per change.
type presence struct {
	n    *Node
	mu   sync.Mutex
	last map[peer.ID]bool // guarded by mu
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
	p.record(pid, c.Short(), func() bool { return p.n.host.Network().Connectedness(pid) == network.Connected })
}

// record asks for the state and announces a change under one lock: updates run beside each other, and an older answer
// must not be recorded, or announced, after a newer one.
func (p *presence) record(pid peer.ID, short string, connected func() bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := connected()
	prev, known := p.last[pid] // a contact is usually added over an open connection: the first sighting counts
	p.last[pid] = now
	if !known || prev != now {
		p.n.events.emit("contact.presence", Event{"contact": short, "online": now})
	}
	if !now { // the next connection gets the profile again: the contact may have lost it (a new install)
		p.n.mu.Lock()
		delete(p.n.toldProfile, pid)
		p.n.mu.Unlock()
	}
}

func (p *presence) Connected(_ network.Network, c network.Conn)    { go p.update(c.RemotePeer()) }
func (p *presence) Disconnected(_ network.Network, c network.Conn) { go p.update(c.RemotePeer()) }
func (p *presence) Listen(network.Network, ma.Multiaddr)           {}
func (p *presence) ListenClose(network.Network, ma.Multiaddr)      {}
