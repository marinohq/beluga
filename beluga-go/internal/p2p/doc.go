// Package p2p builds and owns the go-libp2p host: Noise security, QUIC/TCP
// transports, yamux, UPnP/NAT-PMP port mapping, DCUtR hole punching, and Circuit
// Relay v2 (client always; reservations only with contacts, made by the node; relay
// service only when the user opts in, contacts-only by default). See ADR 0004 and
// ADR 0005.
//
// Application protocols are mounted as libp2p stream handlers:
//
//	/beluga/contact/0.2.0
//	/beluga/chat/0.2.0
//	/beluga/filex/0.2.0, /beluga/filex/0.3.0
//
// Payloads on those streams follow spec/app-protocol.md, shared with beluga-py.
package p2p
