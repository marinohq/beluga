# ADR 0002: tailcat as a benchmark baseline only

- Status: accepted · 2026-11-14 · revised the same day after ADR 0004

**Context.** tailcat (BSD-3) provides WireGuard tunnels with DERP relay and NAT traversal. DERP relays are dedicated
infrastructure, which the Aim (§1.3) rules out. It also pulls in the large `tailscale.com` module and has no Python port.

**Decision.** tailcat lives in `beluga-go/internal/bench/tailcat` behind the build tag `tailcat`. It serves only as a
Chapter 4 reference for NAT traversal and throughput. It is never part of a node.

**Consequences.** Default binaries carry no tailscale.com code. Benchmarks should use a self-hosted DERP relay.

**Implemented (2026-11-20).** `beluga-go/internal/bench/tailcat` is its own Go module (`tcbench`, still behind
`-tags tailcat`): tailscale.com needs Go 1.27.1, and keeping it out of the node's `go.mod` leaves the node on Go 1.26 with
no Tailscale code in its module graph at all. The testbed runs its own `derper` with a self-signed IP certificate
(`testbed/tailcat/`); tailcat addresses embed that region, so Tailscale's DERP map and relays are never contacted.
