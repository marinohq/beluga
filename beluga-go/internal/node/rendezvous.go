package node

import (
	"context"
	"crypto/ed25519"
	"log/slog"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	"github.com/multiformats/go-multiaddr"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/rdv"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
)

// republishEvery is how often a node refreshes its rendezvous records (spec/app-protocol.md §6).
const republishEvery = 30 * time.Minute

// runDHT seeds the DHT from contacts, then publishes this node's records every 30 minutes and when the day changes.
func (n *Node) runDHT(ctx context.Context) {
	n.seedDHT(ctx)
	n.publishRecords(ctx)
	epoch := rdv.EpochOf(time.Now().Unix())
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if e := rdv.EpochOf(now.Unix()); e != epoch || now.Sub(last) >= republishEvery {
				epoch, last = e, now
				n.publishRecords(ctx)
			}
		}
	}
}

// publishRecords puts one sealed record per contact: this node's current addresses, readable only by that contact.
func (n *Node) publishRecords(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, time.Minute)
	defer cancel()
	now := time.Now().Unix()
	hints := n.Hints()
	if len(hints) == 0 {
		return
	}
	ok := 0
	for _, c := range n.store.Contacts() {
		keys, err := n.recordKeys(c.Pub, rdv.EpochOf(now), n.id.PublicKey())
		if err != nil {
			continue
		}
		value, err := sealFitting(keys, uint64(now), hints) //nolint:gosec // Unix time is positive
		if err != nil {
			continue
		}
		if err := n.dht.Put(ctx, keys.DHTKey(), value); err == nil {
			ok++
		}
	}
	slog.Debug("rendezvous records published", "ok", ok)
}

// sealFitting drops trailing hints until the record fits the largest bucket.
func sealFitting(keys rdv.Keys, published uint64, hints []string) ([]byte, error) {
	if len(hints) > rdv.MaxHints {
		hints = hints[:rdv.MaxHints]
	}
	for {
		v, err := rdv.Seal(keys, published, hints, nil)
		if err == nil || len(hints) == 1 {
			return v, err
		}
		hints = hints[:len(hints)-1]
	}
}

// recordKeys derives the keys for publisher's records in a pair with the contact whose key is contactPub.
func (n *Node) recordKeys(contactPub []byte, epoch uint64, publisher []byte) (rdv.Keys, error) {
	secret, err := rdv.PairSecret(n.id.PrivateKey(), ed25519.PublicKey(contactPub))
	if err != nil {
		return rdv.Keys{}, err
	}
	return rdv.RecordKeys(secret, epoch, publisher)
}

// lookupContact fetches the contact's record for today, then yesterday, and returns the addresses in it.
func (n *Node) lookupContact(ctx context.Context, pub []byte, pid peer.ID) []multiaddr.Multiaddr {
	now := time.Now().Unix()
	epoch := rdv.EpochOf(now)
	for _, e := range []uint64{epoch, epoch - 1} {
		keys, err := n.recordKeys(pub, e, pub)
		if err != nil {
			return nil
		}
		value, err := n.dht.Get(ctx, keys.DHTKey())
		if err != nil {
			continue
		}
		rec, err := rdv.Open(keys, value, now)
		if err != nil {
			slog.Debug("rendezvous record rejected", "peer", pid.ShortString(), "err", err)
			continue
		}
		if addrs, err := p2p.AddrsFor(pid, rec.Hints); err == nil && len(addrs) > 0 {
			return addrs
		}
	}
	return nil
}

// addFound remembers addresses found through the DHT for a short while only.
func (n *Node) addFound(ctx context.Context, pid peer.ID, addrs []multiaddr.Multiaddr) {
	n.host.Peerstore().AddAddrs(pid, addrs, peerstore.TempAddrTTL)
	n.rememberAddrs(ctx, pid, addrs) // a decrypted record comes from the contact itself (spec §6)
}
