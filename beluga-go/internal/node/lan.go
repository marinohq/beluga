package node

import (
	"crypto/ed25519"
	"encoding/hex"
	"net"
	"strconv"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/lan"
	"github.com/marinohq/beluga/beluga-go/internal/discovery/rdv"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
)

// pairSecret caches the pair secret with a contact (spec §6); it is only ever derived from the two identities.
func (n *Node) pairSecret(pub []byte) ([]byte, error) {
	k := hex.EncodeToString(pub)
	n.mu.Lock()
	s, ok := n.pairSecrets[k]
	n.mu.Unlock()
	if ok {
		return s, nil
	}
	s, err := rdv.PairSecret(n.id.PrivateKey(), ed25519.PublicKey(pub))
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	n.pairSecrets[k] = s
	n.mu.Unlock()
	return s, nil
}

// ownLANKeys are the keys for this node's beacon tags, one per contact (spec §7).
func (n *Node) ownLANKeys() [][]byte {
	var out [][]byte
	for _, c := range n.store.Contacts() {
		if s, err := n.pairSecret(c.Pub); err == nil {
			if k, err := lan.Key(s, n.id.PublicKey()); err == nil {
				out = append(out, k)
			}
		}
	}
	return out
}

// contactLANKeys are each contact's keys for its own beacon tags, by public key.
func (n *Node) contactLANKeys() map[string][]byte {
	out := map[string][]byte{}
	for _, c := range n.store.Contacts() {
		if s, err := n.pairSecret(c.Pub); err == nil {
			if k, err := lan.Key(s, c.Pub); err == nil {
				out[string(c.Pub)] = k
			}
		}
	}
	return out
}

// onBeacon turns a contact's beacon into a dialable libp2p address.
func (n *Node) onBeacon(pub []byte, ip net.IP, port int) {
	pid, err := p2p.PeerIDFromPub(pub)
	if err != nil || ip.To4() == nil {
		return
	}
	addr, err := ma.NewMultiaddr("/ip4/" + ip.String() + "/tcp/" + strconv.Itoa(port))
	if err != nil {
		return
	}
	n.lanPeer(peer.AddrInfo{ID: pid, Addrs: []ma.Multiaddr{addr}})
}

// tcpPort is the TCP port this node listens on, for its beacons (7401 by default).
func (n *Node) tcpPort() uint64 {
	for _, a := range n.host.Network().ListenAddresses() {
		if v, err := a.ValueForProtocol(ma.P_TCP); err == nil {
			if p, err := strconv.ParseUint(v, 10, 16); err == nil && p > 0 {
				return p
			}
		}
	}
	return 7401
}
