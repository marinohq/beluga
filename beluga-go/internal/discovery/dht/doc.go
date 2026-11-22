// Package dht runs a private Kademlia DHT (go-libp2p-kad-dht) for blinded rendezvous between Beluga nodes.
//
// Opt-in (belugad --dht). It uses its own protocol prefix (/beluga), so it never joins the public IPFS DHT, and it has
// no bootstrap peers: it is seeded only from contacts this node can already reach (docs/threat-model.md §2). It is
// used for one thing: finding a contact's current addresses when the stored ones no longer work.
//
// It stores only rendezvous records (internal/discovery/rdv, spec/app-protocol.md §6): each node publishes its
// addresses for each contact under a key derived from the pair's shared secret and the day, encrypted for that
// contact. DHT peers see random keys and fixed-size ciphertext, so they learn neither whose record it is nor who
// looks it up. They still see the querier's IP address, and a malicious peer can drop or replace records.
package dht
