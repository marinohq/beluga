# ADR 0004: Go on go-libp2p, Python on raw sockets

- Status: accepted · 2026-11-14

**Context.** The Nov 2026 thesis draft adopts go-libp2p (§2.3.6: AutoNAT, UPnP/NAT-PMP, DCUtR, Circuit Relay v2)
and "peer-assisted P2P" with no dedicated infrastructure (§1.3). §1.4 still requires low-level Python socket work.

**Decision.**
- `beluga-go` builds on go-libp2p. Every node is a relay client. Relay service is opt-in (volunteer peers).
- `beluga-py` keeps raw asyncio sockets with its own Noise, STUN and hole punching. It is the low-level prototype.
- Only the application protocol is shared (ADR 0001).

**Consequences.**
- Python and Go do not interoperate on the wire, except on the Bluetooth nearby channel (ADR 0006), where Go speaks
  the Python transport profile. Comparisons are at the app and behaviour level.
- py-libp2p was rejected because its NAT traversal is immature and it would remove the raw-socket objective.
- go-libp2p's dependency weight is accepted. Pin versions and track its releases.
