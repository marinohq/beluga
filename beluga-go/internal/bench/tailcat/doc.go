//go:build tailcat

// Command tcbench is the Chapter 4 baseline built on github.com/tailscale/tailcat (WireGuard data plane, DERP
// bootstrap and fallback relay, magicsock NAT traversal). It is its own Go module, so the node's go.mod never
// references tailscale.com, and it builds only with `-tags tailcat` (ADR 0002). It is never part of a node.
//
//	tcbench serve  --derp-host derp --derp-ip 10.89.20.43      prints the tailcat address, then serves port 9
//	tcbench client --addr ADDR [--count N] [--size BYTES]      prints JSON lines like `beluga bench`
//
// DERP is the testbed's own derper (self-signed TLS, InsecureForTests). Tailscale's public relays are never used.
package main
