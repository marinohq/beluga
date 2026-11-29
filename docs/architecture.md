# Beluga — Architecture Sketch (v0.2, draft)

> Thesis: *Decentralized Architecture for Privacy-Preserving Communication and File Exchange*.
> Source of truth: the **Nov 2026 `.odt` draft** (Ch.1–2, incl. §2.3.6 libp2p, §2.3.7 bootstrapping, §2.3.8 crypto).
> This sketch is the seed of **Chapter 3: System Design**. Mascot placeholder: **Balu**.

## 1. Design drivers (traced to the thesis)

| # | Driver | Source | Architectural response |
|---|--------|--------|------------------------|
| D1 | **No dedicated or trusted infrastructure.** Bootstrap, signaling and relaying are done by ordinary, interchangeable peers | §1.3 Aim | Every role is a peer role. Relays are opt-in volunteer peers (Circuit Relay v2). No servers |
| D2 | Low-level socket control in the prototype | §1.4, §2.3.1 | `beluga-py` builds on raw asyncio TCP/UDP sockets |
| D3 | Go concurrency + go-libp2p for throughput and NAT traversal | §1.4, §2.3.4, §2.3.6 | `beluga-go` builds on go-libp2p |
| D4 | Bootstrap: out-of-band invites first, then the LAN, then DHT | §2.3.7 | `discovery/{invite,lan,dht}` in both implementations |
| D5 | Noise + X25519 + ChaCha20-Poly1305 | §2.3.8 | Go: libp2p Noise. Py: own Noise XX/IK on `cryptography` |
| D6 | Layered NAT traversal: UPnP/NAT-PMP → hole punch → relay | §2.3.2, Table 2.1 | Go: AutoNAT, port mapping, DCUtR, relay v2. Py: STUN + UDP hole punch (LAN/lab scope) |
| D7 | Metadata is as sensitive as payload | §2.2.3, §2.2.4 | Padded app frames, blinded DHT rendezvous, relays only see ciphertext |
| D8 | Offline storage via trusted peers | Table 2.1 | Mailbox on contacts you choose (planned) |
| D9 | Go data-race risk | §2.3.4 [7] | Ownership-by-goroutine, `-race` mandatory |
| D10 | Reproducible multi-node evaluation | §1.5, §2.3.5 | Containerized testbed, network namespaces, simulated NAT |
| D11 | Messaging with no network at all | user request, Briar §2.4.4 | Bluetooth RFCOMM nearby channel, Python + Go interoperable (ADR 0006) |

## 2. Two implementations, one application protocol

```
                ┌──────────── shared: spec/app-protocol.md ────────────┐
                │ identity (Ed25519) · invite format · CBOR envelope   │
                │ chat messages · filex manifest/chunks · padding      │
                └──────────────────────────────────────────────────────┘
        beluga-py (prototype)                     beluga-go (production)
┌────────────────────────────────┐   ┌─────────────────────────────────────────┐
│ chat · filex · store · api     │   │ chat · filex · store · api              │
├────────────────────────────────┤   ├─────────────────────────────────────────┤
│ session: own Noise XX/IK,      │   │ p2p: go-libp2p host                     │
│   framing (spec/py-transport)  │   │   Noise · QUIC/TCP · yamux              │
│ transport: raw asyncio TCP/UDP │   │   AutoNAT · UPnP/NAT-PMP · DCUtR        │
│ nat: STUN · UDP hole punch     │   │   Circuit Relay v2 (client; opt-in svc) │
│ discovery: invite · lan · dht  │   │ discovery: invite · lan · kad-dht       │
└────────────────────────────────┘   └─────────────────────────────────────────┘
```

- **What is shared:** everything above the transport, meaning the identity key format, invites, and the CBOR messages for
  chat and file exchange. Each implementation runs the same golden vectors from `spec/vectors/`.
- **What is not shared:** the transport stack. A Python node cannot dial a Go node, and that is accepted (ADR 0004).
- **What Chapter 4 compares:**
  - Same app logic over (a) hand-built sockets in Python (GIL vs free-threaded 3.14t) and (b) go-libp2p in Go.
  - Metrics: connection scaling, latency, throughput, memory, NAT traversal success.

## 3. Component responsibilities

| Package | Go | Python |
|---------|----|--------|
| `identity` | Ed25519 key = libp2p PeerID | Ed25519 identity, X25519 derived for Noise. Same on-disk format |
| `discovery/invite` | `beluga://invite/…` (pubkey + addr hints + one-time secret), QR | same format |
| `discovery/lan` | blinded beacon on `239.255.66.85:7402` (spec §7), transport 1, on by default | the same beacon format, transport 0 |
| `discovery/dht` | go-libp2p-kad-dht, private (`/beluga` prefix), seeded from contacts, opt-in `--dht`; stores only blinded rendezvous records (`discovery/rdv`, spec §6), no lookups by peer ID | own Kademlia (smaller scope), planned |
| `p2p` / `transport`+`session`+`nat` | libp2p host (Noise on TCP, TLS 1.3 on QUIC). Protocols `/beluga/contact/0.2.0`, `/beluga/chat/0.2.0`, `/beluga/filex/0.2.0` | raw TCP/UDP, Noise XX/IK, framing, STUN, hole punch |
| `wire` | CBOR app envelope + padding buckets | same |
| `chat` | 1:1 text, IDs, acks, ordering | same |
| `filex` | receiver-pulled 60 KiB chunks (8 in flight), whole-file BLAKE3, one stream per file. Resume and parallel streams later | same |
| `mailbox` *(planned)* | encrypted store-and-forward on trusted contacts | — |
| `store` | SQLite (`beluga.db`, pure Go): contacts, invites, profile, message history and pending messages, every row sealed with ChaCha20-Poly1305 under a key derived from the identity (ADR 0013) | contacts + invites in 0600 JSON, history in memory |
| `node` / `api` | lifecycle supervisor; local unix-socket JSON-RPC API ([`spec/local-api.md`](../spec/local-api.md)) | same |
| `nearby` (Bluetooth) | RFCOMM via `x/sys/unix` + `flynn/noise`, py-transport profile | RFCOMM via stdlib `socket`, same profile |
| `bench/tailcat` | tailcat baseline, `-tags tailcat`, eval only | — |

**Relays (D1).** Every Go node is a relay *client*. A node becomes a relay *service* only if the user opts in
(volunteer). Relays forward Noise-encrypted streams and cannot read payloads. Rate limits and reservation limits
come from Circuit Relay v2. Scope is `contacts` by default and `any` only by explicit opt-in (ADR 0005).

## 4. Key flows

**First contact.** A creates an invite (QR/link, out-of-band) and B scans it. B dials A using the invite's hints in this
order: LAN, direct, DCUtR hole punch, then relay. B verifies that A's key matches the invite, and the peers store the contact. Each side can derive the pair secret
from its own key and the contact's (static X25519, spec §6), so nothing extra is stored.

**Reconnect.** The pair secret and the day yield a blinded DHT key, whose encrypted record holds current addresses. The peers dial and upgrade
from relay to direct when possible.

**File send.** FILE_OFFER (name, size, BLAKE3) → FILE_ACCEPT → the receiver pulls chunks with up to 8 requests in flight → verify BLAKE3 over the whole file → FILE_DONE (spec §5.3).

## 5. Concurrency model

| | Go | Python |
|-|----|--------|
| Model | CSP. libp2p stream handlers run as goroutines | `asyncio` single loop |
| Shared state | owned by one goroutine or guarded by a narrow `sync.Mutex` | owned by the loop |
| Cancellation | `context.Context`, `errgroup` | `TaskGroup`, `asyncio.timeout` |
| Safety net | `go test -race` | `mypy --strict`, `pytest-asyncio` |

## 6. Threat model (summary)

Full version, with per-row status: [`threat-model.md`](threat-model.md).


- **In scope:** a passive network observer, malicious DHT peers, a malicious volunteer relay, and a stolen device at rest.
- **Protects:** payload confidentiality and integrity, the social graph from the DHT (blinded keys), and message sizes (buckets).
- **Stated limits:**
  - A relay sees both peers' IPs and traffic timing. Mitigation is to restrict relaying to contacts.
  - A global passive adversary is out of scope (that needs a mixnet).
  - Compromised endpoints are out of scope.

## 7. Evaluation (Ch.4)

`testbed/` runs Go and Python nodes in containers (network namespaces), with NAT routers for traversal experiments.
- **Baselines:** Python with the GIL, Python 3.14t free-threaded, and Go+libp2p.
- **NAT traversal:** DCUtR vs. relay-only. tailcat is a non-deployable reference.
- **Harness:** `testbed/bench.sh` (lan and nat2 scenarios, raw JSON lines, `summary.csv`, SVG charts); timings come from
  `beluga bench` on open API connections. Bluetooth runs on two laptops with `testbed/bluetooth/`. See
  [`../testbed/README.md`](../testbed/README.md).

## 8. Roadmap

| Phase | Deliverable | Impl |
|-------|-------------|------|
| P0 ✓ | `spec/app-protocol.md`, identity, invite, vectors | py + go |
| P1 ✓ | Python: raw-socket chat + filex over Noise XX/IK. Go: libp2p host + chat + filex over streams. Local API + CLI in both | py + go |
| P2 | Discovery: LAN beacons + DHT with blinded rendezvous | go (py: LAN + small DHT) |
| P3 | NAT: Go UPnP/DCUtR/relay v2, reservations with contacts only (done, `testbed/p3.sh`). Py: contact relay, address reflection by contacts (done, ADR 0010) | go, py |
| P4 | Metadata hardening + relay policy (contacts-only) | go |
| P4b | Bluetooth RFCOMM nearby channel (week 7) | py → go |
| P5 | Trusted-peer mailbox (offline), now future work | go |
| Eval | Benchmarks + tailcat baseline | both |

## 9. Open decisions

- Mascot name (Balu vs Balu).
- Wire encoding: CBOR (current pick) vs Protobuf.
- 9P namespace export: stretch goal.
