# ADR 0018: Reach anyone, on any network, without setup

- Status: accepted · 2026-12-04 · amends ADR 0011 rule 7 and the "no default third-party relays" guardrail

**Context.** A first contact between two people on different networks fails today unless one of them has a public
address. An invite from a laptop behind a home router lists only its LAN and VPN addresses; a phone on mobile data
reaches neither. Relays are contacts only (ADR 0005), and on a first contact there are no contacts yet. Asking people
to forward a port, enable UPnP on their router or join a VPN breaks the product rules
([`docs/standards/product.md`](../standards/product.md)): nothing to configure.

Comparable systems all lean on reachable third parties: Tox ships a list of volunteer bootstrap nodes and TCP relays,
Jami defaults to its operator's bootstrap and TURN servers, Briar gives every user a Tor onion service. Two devices that
both refuse incoming connections cannot meet without one. Briar's choice is the only one that needs no project-run
server and no trust in the third party.

**Decision.** The node tries every route by itself, fastest first, and the user never sees which one won:

1. **Same network:** LAN beacons, as now.
2. **Direct:** IPv4 and **IPv6** addresses in invites and HINTS. Nodes listen on both. Most mobile carriers give
   phones a public IPv6 address, and stateful IPv6 firewalls punch far more reliably than IPv4 NAT.
3. **Router port mapping** (UPnP / NAT-PMP), as now, on by default.
4. **Hole punching,** signalled over whichever link already works (a contact's relay or the onion link below).
5. **Contact relays,** as now (ADR 0005).
6. **Tor onion service, the route that always works.** Every node runs an onion service while it has a live invite
   or no direct route, and puts its `/onion3/` address in invites and HINTS. A first contact can always be made, behind
   any router or carrier. Once connected, the peers swap addresses over the onion link and try a direct connection and
   a hole punch; data moves to the direct path whenever one works and stays on Tor only when nothing else does.
   Adding a contact doesn't need both people online at the same moment: an invite whose inviter doesn't answer is kept
   (sealed) and tried again in the background until it expires, as Briar does. Each try first lets tor reach the
   inviter's onion service under a time of its own (a first connection to one often takes 10 to 60 s, more than
   libp2p gives a single address), then dials. A running onion service keeps itself reachable: tor builds new
   connections when the device's network changes and sends a keepalive every minute (carrier NATs drop idle ones), and
   the node reaches its own onion address every few minutes; after two failures it publishes the address again, after
   a third it starts tor over.

Tor is used as an **untrusted transport**, not as infrastructure Beluga relies on for confidentiality: everything on
it is already end-to-end encrypted and authenticated with Noise. Its relays are volunteers that see neither side's
identity, so no third party learns who talks to whom. This is why it fits the spirit of rule 7 ("never a server that
the project or a third party runs"): no single operator, nothing to trust, nothing the project runs.

**Privacy gains.** An invite that holds the onion address doesn't need any IP address. Strangers who get an invite no
longer learn the inviter's LAN or VPN addresses.

**Costs and how they are kept small.**
- **Size:** bundling Tor adds several MB per platform. Measured before merging; a smaller embedding (arti) is
  preferred if it holds up.
- **Speed:** Tor is slow for large files. It is only the setup path and the last resort; the direct upgrade is
  attempted on every connection.
- **Battery and data:** the onion service runs only while an invite is live, while the node keeps trying someone
  else's invite, or while the node has no direct route. While it runs, the self-check costs one connection through Tor every five
  minutes and the keepalive a few bytes a minute.
- **Censorship:** Tor is blocked in some countries. Bridges are later work; the other routes still apply there.
- **Hole punching:** libp2p's DCUtR only starts on relayed connections. The onion link must count as one (a
  transport for `/onion3/` marked limited) or the node starts the punch itself.

**Consequences.**
- `docs/development.md` guardrail and the security standard name Tor as the one allowed outside network.
- Threat model: Tor relays and the onion directory join the in-scope adversaries (they see timing, never content or
  identity).
- Order of work: IPv6, then the onion route in Go and the apps; the Python node follows.
