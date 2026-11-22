package dht

import (
	"context"
	"fmt"

	kad "github.com/libp2p/go-libp2p-kad-dht"
	record "github.com/libp2p/go-libp2p-record"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/rdv"
)

// ProtocolPrefix keeps Beluga's DHT separate from the public IPFS one: /beluga/kad/1.0.0.
const ProtocolPrefix = "/beluga"

// DHT is the node's peer-routing table.
type DHT struct{ kad *kad.IpfsDHT }

// New starts a DHT on h in server mode (small networks need every node to answer), with no bootstrap peers.
// It stores only blinded rendezvous records (spec/app-protocol.md §6): no public keys, IPNS or provider records.
func New(h host.Host) (*DHT, error) {
	d, err := kad.New(h,
		kad.ProtocolPrefix(ProtocolPrefix),
		kad.Mode(kad.ModeServer),
		kad.Validator(record.NamespacedValidator{rdv.Namespace: rdv.Validator{}}),
		kad.DisableProviders(),
		kad.BootstrapPeers(), // none: seeded from contacts only
	)
	if err != nil {
		return nil, fmt.Errorf("dht: %w", err)
	}
	return &DHT{kad: d}, nil
}

// Seed connects to contacts that are reachable, so they enter the routing table.
func (d *DHT) Seed(ctx context.Context, h host.Host, contacts []peer.ID) {
	for _, id := range contacts {
		if len(h.Peerstore().Addrs(id)) == 0 {
			continue
		}
		_ = h.Connect(ctx, peer.AddrInfo{ID: id}) // unreachable contacts are simply skipped
	}
	_ = d.kad.Bootstrap(ctx)
}

// Put stores a sealed rendezvous record under its blinded key (rdv.Keys.DHTKey).
func (d *DHT) Put(ctx context.Context, key string, value []byte) error {
	return d.kad.PutValue(ctx, key, value)
}

// Get fetches the record stored under a blinded key. There is deliberately no peer lookup by ID:
// asking the DHT for a contact's peer ID would show DHT peers whom this node is looking for.
func (d *DHT) Get(ctx context.Context, key string) ([]byte, error) {
	return d.kad.GetValue(ctx, key)
}

// Size is the number of peers in the routing table.
func (d *DHT) Size() int { return d.kad.RoutingTable().Size() }

// Close stops the DHT.
func (d *DHT) Close() error { return d.kad.Close() }
