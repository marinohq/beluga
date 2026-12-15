<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/brand/logo-dark.svg">
    <img src="assets/brand/logo.svg" alt="Beluga" width="520">
  </picture>
</h1>

<p align="center">
  <strong>Private chat and files, straight from your device to your friends'.</strong><br>
  No accounts, no phone numbers, no servers.
</p>

<p align="center">
  <a href="https://marinohq.github.io/beluga/">Website</a> ·
  <a href="https://marinohq.github.io/beluga/docs/">Docs</a> ·
  <a href="#installation">Install</a> ·
  <a href="PRIVACY.md">Privacy</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

<p align="center">
  <a href="https://github.com/marinohq/beluga/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/marinohq/beluga/ci.yml?branch=main&style=flat-square" alt="CI Status"></a>
  <a href="beluga-go/"><img src="https://img.shields.io/badge/go-1.26-00ADD8.svg?style=flat-square&logo=go&logoColor=white" alt="Go 1.26"></a>
  <a href="beluga-py/"><img src="https://img.shields.io/badge/python-3.14+-3776AB.svg?style=flat-square&logo=python&logoColor=white" alt="Python 3.14+"></a>
  <a href="docs/adr/0004-go-libp2p-python-raw-sockets.md"><img src="https://img.shields.io/badge/transport-libp2p-469EA2.svg?style=flat-square" alt="libp2p"></a>
  <a href="docs/adr/0003-noise-handshake.md"><img src="https://img.shields.io/badge/crypto-Noise-3982F5.svg?style=flat-square" alt="Noise"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-1F2A3C.svg?style=flat-square" alt="License: MIT"></a>
</p>
<p align="center">
  <img src="https://img.shields.io/badge/servers-none-7ED3FC.svg?style=flat-square" alt="No servers">
  <img src="https://img.shields.io/badge/telemetry-none-7ED3FC.svg?style=flat-square" alt="No telemetry">
  <img src="https://img.shields.io/badge/status-research%20prototype-70B4DD.svg?style=flat-square" alt="Status: research prototype">
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="beluga-web/src/assets/desktop-dark.png">
    <img src="beluga-web/src/assets/desktop-light.png" alt="The desktop app: contacts with a Balu each on the left, a conversation with Bob on the right" width="820">
  </picture>
</p>

| Without the key, messages stay locked | Themes, wallpapers, your own colours |
|:---:|:---:|
| <img src="beluga-web/src/assets/desktop-locked.png" alt="The locked screen: Balu under water guards a lock" width="400"> | <img src="beluga-web/src/assets/desktop-themes.png" alt="The same conversation in four themes: Blueprint, Woodcut, Lagoon and Dusk" width="400"> |

<details>
<summary>Table of contents</summary>

- [Features](#features)
- [Installation](#installation)
  - [Prerequisites](#prerequisites)
  - [Go Node](#go-node)
  - [Python Prototype](#python-prototype)
  - [Multi-Node Testbed](#multi-node-testbed)
- [Usage](#usage)
- [How it works (high-level)](#how-it-works-high-level)
- [Roadmap](#roadmap)
- [Changelog](#changelog)
- [Documentation](#documentation)
  - [Architecture Decision Records](#architecture-decision-records)
- [Repository Layout](#repository-layout)
- [Meet Balu](#meet-balu)
- [Privacy](#privacy)
- [Disclaimer](#disclaimer)
- [Contributing](#contributing)
- [Maintainer](#maintainer)
- [Credits](#credits)
- [License](#license)

</details>

Beluga is a peer-to-peer messenger for chat and file exchange. It has no central messaging server, account provider,
or telemetry service: your device talks to your contacts' devices directly.

It is a **university research project**, built as the implementation part of an undergraduate thesis on
*Decentralized Architecture for Privacy-Preserving Communication and File Exchange*. The project runs no servers and
ships no default bootstrap peers or relays. Help with connecting (relaying, hole-punch coordination) comes from
volunteer peers, by default only your own contacts. Metadata (who talks to whom, when, and how much) is treated as
being as sensitive as message content.

"Server-less" has limits, and they are stated rather than hidden. A first connection needs an out-of-band invite that
carries reachable addresses, and the DHT is seeded only from peers you already know, so a new node with no reachable
contact cannot join it. Any deployment that adds well-known bootstrap peers turns them into infrastructure.
[`docs/threat-model.md`](docs/threat-model.md#2-what-server-less-means-here) has the details.

One shared application protocol has two implementations ([ADR 0001](docs/adr/0001-one-protocol-two-implementations.md)):
a Go node on [go-libp2p](https://github.com/libp2p/go-libp2p) and a Python reference prototype on raw `asyncio` sockets.
Both pass the same golden test vectors. They share the messages, not the transport, so Go nodes talk to Go nodes and
Python nodes to Python nodes ([ADR 0004](docs/adr/0004-go-libp2p-python-raw-sockets.md)).

---

## Features

- **Self-generated identity:** An Ed25519 key pair made on your device. No phone number, no email, no username list.
- **Out-of-band invites:** Add contacts by sharing an invite link or QR code directly.
- **End-to-end encryption:** Noise handshake with X25519 and ChaCha20-Poly1305. No custom crypto.
- **Metadata hardening:** Padded message sizes and blinded DHT rendezvous. Relays see only ciphertext (plus IPs and timing).
- **Layered NAT traversal:** UPnP / NAT-PMP first, then hole punching, then opt-in volunteer relays that serve contacts only ([ADR 0005](docs/adr/0005-relay-policy-contacts-only.md)).
- **Local and offline discovery:** blinded LAN beacons that only your contacts recognise, plus a Bluetooth RFCOMM nearby channel for when there is no network at all ([ADR 0006](docs/adr/0006-bluetooth-rfcomm-nearby-channel.md)).
- **File exchange:** Chunked, BLAKE3-verified files as part of the conversation; both chat and files wait for an offline contact.
- **Encrypted at rest:** New Go installs lock messages and contacts with a key in the system keyring; recovery files bring them back.
- **Apps:** A desktop app (Linux, macOS, Windows), an Android app, a terminal app and a CLI, all on one local API.
- **Two implementations of one protocol:** Go for the production node, Python for a readable reference.

What is done and what is next is in the [Roadmap](#roadmap).

---

## Installation

### Platforms

| | Linux | macOS | Windows | Android |
|---|---|---|---|---|
| Go node, CLI, terminal app | yes | yes | yes (Windows 10 1803+) | arm64, in a terminal such as Termux |
| Desktop app | yes (GTK 4, WebKitGTK 6.0) | yes | yes (WebView2) | no |
| Android app | no | no | no | yes (Android 8+), built from source ([`beluga-android/`](beluga-android/README.md)) |
| Python prototype | yes | yes | no (asyncio Unix sockets) | no |

Release builds (Go binaries, the desktop app bundle, container images) are on the
[releases page](https://github.com/marinohq/beluga/releases). macOS and Windows builds are not signed yet, so the
system asks before the first start.

### Prerequisites

- [Go](https://go.dev/dl/) 1.26.12+ and `make`
- [uv](https://docs.astral.sh/uv/), which installs Python 3.14 for you
- Optional: [Podman](https://podman.io/) or Docker for the multi-node testbed

```bash
git clone https://github.com/marinohq/beluga.git
cd beluga
```

### Go Node

```bash
cd beluga-go
make build    # builds belugad (daemon) and beluga (CLI) into ./bin
make test     # unit tests with the race detector
make lint     # golangci-lint
```

### Python Prototype

```bash
cd beluga-py
uv sync
uv run pytest
uv run beluga version
```

Always go through `uv run`. Don't call bare `python`, `pip` or `pytest`.

### Multi-Node Testbed

From the repository root:

```bash
podman compose -f testbed/compose.yaml up --build    # or: docker compose ...
```

## Usage

Each implementation runs a **node** that holds your keys and talks to peers, and a `beluga` **CLI** that controls the
node over a local socket ([`spec/local-api.md`](spec/local-api.md)). Both CLIs speak the same API, so either one
works with either node.

Start a node (it creates an identity on first run):

```bash
./beluga-go/bin/belugad                  # Go: TCP and QUIC on port 7401
uv run --project beluga-py beluga run    # Python: TCP on port 7400
```

Then, from another terminal (Go CLI shown; the Python CLI takes the same commands):

```bash
beluga invite                     # prints a one-time beluga://invite/... link; share it out-of-band
beluga add 'beluga://invite/...' --name alice    # on your friend's machine: redeem it
beluga contacts                   # list contacts
beluga send alice "hello"         # waits for the delivery ack
beluga file alice ./photo.jpg     # BLAKE3-verified transfer into the peer's downloads folder
beluga events                     # follow incoming messages and transfers
beluga call receipts.get          # any local API method (spec/local-api.md), with an optional JSON object
```

Use `--data DIR` to run more than one node on a machine, and `--json` for machine-readable output.
Go and Python nodes share the message format and test vectors but not the transport (libp2p vs. raw sockets,
[ADR 0004](docs/adr/0004-go-libp2p-python-raw-sockets.md)), so a Go node chats with Go nodes and a Python node with
Python nodes.

<br>

## How it works (high-level)

```
               +------------- shared: spec/app-protocol.md -------------+
               | identity (Ed25519) . invite format . CBOR envelope     |
               | chat messages . filex manifest/chunks . padding        |
               +--------------------------------------------------------+
       beluga-py (prototype)                       beluga-go (production)
   +------------------------------+         +------------------------------+
   | chat . filex                 |         | chat . filex (libp2p streams)|
   | Noise XX/IK on raw sockets   |         | libp2p Noise . LAN . DHT     |
   | STUN + UDP hole punch (lab)  |         | AutoNAT . DCUtR . relay v2   |
   +------------------------------+         +------------------------------+
```

Peers find each other in this order: **invite, then the LAN, then DHT**. When a direct connection fails, traffic falls
back to a relay run by a volunteer peer. The relay cannot read the content, but it does see both IP addresses, the
timing and the volume. The full design is in
[`docs/architecture.md`](docs/architecture.md).

## Roadmap

| State | What |
|-------|------|
| Done | App protocol and vectors, chat and files, local API and CLI · blinded LAN beacons, DHT rendezvous · NAT traversal (AutoNAT, UPnP, hole punching, contact relays; Python with its own) · Bluetooth nearby channel · encrypted store, verification, recovery files · terminal, desktop and Android apps · docs site · benchmarks against a baseline ([ADR 0002](docs/adr/0002-tailcat-benchmark-baseline.md)) |
| Now | **Reach anyone without setup** ([ADR 0018](docs/adr/0018-reach-anyone-without-setup.md)): IPv6, then a Tor onion route so a first contact works across any router or mobile carrier, upgraded to a direct connection whenever one works · **one-file desktop app**: a single program (no separate node to start), an installer that adds the firewall rule, signed builds |
| Next | Profile pictures (a Belu portrait or your own picture, re-encoded without its metadata) · videos in chat, played inline like pictures (no autoplay, location tags removed) · replies, reactions, edits (protocol 0.3) · resumable files |
| Later | Voice and video messages, calls, small groups, several devices, a mailbox on a device of one's own, Tor bridges for countries that block Tor |

For the detailed phase breakdown check [architecture section 8](docs/architecture.md#8-roadmap).

## Changelog

All notable changes are tracked in [CHANGELOG](CHANGELOG.md).

## Documentation

| Topic | Document |
|-------|----------|
| Development guide | [`docs/development.md`](docs/development.md) |
| Architecture overview | [`docs/architecture.md`](docs/architecture.md) |
| Application protocol (shared) | [`spec/app-protocol.md`](spec/app-protocol.md) |
| Python transport and Noise framing | [`spec/py-transport.md`](spec/py-transport.md) |
| Golden test vectors | [`spec/vectors/`](spec/vectors/) |
| Threat model | [`docs/threat-model.md`](docs/threat-model.md) |
| Local control API (shared) | [`spec/local-api.md`](spec/local-api.md) |
| Security standard | [`docs/standards/security.md`](docs/standards/security.md) |
| Product rules (ease of use, privacy, security) | [`docs/standards/product.md`](docs/standards/product.md) |
| Go and Python coding standards | [`docs/standards/go.md`](docs/standards/go.md), [`docs/standards/python.md`](docs/standards/python.md) |
| Brand kit | [`assets/brand/palette.md`](assets/brand/palette.md) |
| Privacy, in plain words | [`PRIVACY.md`](PRIVACY.md) |

A user-facing documentation site (install, CLI usage, invites, concepts, and the spec, privacy page and threat model
rendered from this repository) lives in [`beluga-web/`](beluga-web/): `cd beluga-web && pnpm install && pnpm dev`.

### Architecture Decision Records

| ADR | Decision |
|-----|----------|
| [0001](docs/adr/0001-one-protocol-two-implementations.md) | One protocol, two implementations |
| [0002](docs/adr/0002-tailcat-benchmark-baseline.md) | Benchmark baseline (evaluation only) |
| [0003](docs/adr/0003-noise-handshake.md) | Noise handshake |
| [0004](docs/adr/0004-go-libp2p-python-raw-sockets.md) | go-libp2p for Go, raw sockets for Python |
| [0005](docs/adr/0005-relay-policy-contacts-only.md) | Relay policy: contacts only |
| [0006](docs/adr/0006-bluetooth-rfcomm-nearby-channel.md) | Bluetooth RFCOMM nearby channel |
| [0007](docs/adr/0007-local-api-first-gui-later.md) | Local API first, desktop GUI later |
| [0008](docs/adr/0008-9p-model-for-shared-folders.md) | Shared folders modelled on 9P |
| [0009](docs/adr/0009-rendezvous-pair-secret-from-static-dh.md) | Rendezvous pair secret from the two identities |
| [0010](docs/adr/0010-python-nat-contact-relay.md) | Python gets past NATs with a contact relay |
| [0011](docs/adr/0011-design-rules.md) | Beluga design rules |
| [0012](docs/adr/0012-protocol-evolution.md) | Protocol evolution through versioned protocol IDs |
| [0013](docs/adr/0013-encrypted-store-keyed-from-identity.md) | An encrypted SQLite store, keyed from the identity |
| [0014](docs/adr/0014-account-and-device-keys.md) | One account on several devices: move first, then linked devices (not built) |
| [0017](docs/adr/0017-encrypted-by-default.md) | New installs are encrypted by default, with the key in the system keyring |
| [0019](docs/adr/0019-conversation-log.md) | The conversation log: replies, reactions, edits, deletes, opt-in read receipts and stickers in chat 0.3.0 |
| [0020](docs/adr/0020-files-0.3.md) | Files 0.3.0: interrupted transfers resume, and an offer says what a file is (voice messages); one hash per file |

## Repository Layout

```
beluga/
├── spec/          # wire protocol + golden test vectors (source of truth)
├── beluga-go/     # Go node, CLI, terminal app, desktop app (desktop/), Android core (mobile/)
├── beluga-android/ # Android app (Jetpack Compose)
├── beluga-py/     # Python prototype: src/beluga/<layer>/, tests/
├── beluga-web/    # landing page + documentation site (Astro + Starlight)
├── docs/          # architecture, development guide, threat model, ADRs, coding standards
├── assets/        # brand kit: palette, themes, emotes, icons, portraits, wallpapers, Belu Hand font
└── testbed/       # containerized multi-node evaluation
```

## Meet Balu

Balu is the Beluga mascot. Each emote maps to an app state:

| <img src="assets/emotes/belu-signal.png" width="90" alt="Balu signal"> | <img src="assets/emotes/belu-searching.png" width="90" alt="Balu searching"> | <img src="assets/emotes/belu-singing.png" width="90" alt="Balu singing"> | <img src="assets/emotes/belu-thinking.png" width="90" alt="Balu thinking"> | <img src="assets/emotes/belu-sleeping.png" width="60" alt="Balu sleeping"> | <img src="assets/emotes/belu-sad.png" width="60" alt="Balu sad"> |
|:---:|:---:|:---:|:---:|:---:|:---:|
| connecting | discovering peers | new message | typing | offline | transfer failed |

Palette, icons, wordmark and the hand-lettered **Belu Hand** font are described in
[`assets/brand/palette.md`](assets/brand/palette.md).

## Privacy

Beluga has no central messaging server, account provider, or telemetry service. Communication is designed to happen
directly between peers, with encrypted relay fallback when direct connections aren't possible. Network participants
may still observe certain connection metadata, such as IP addresses, timing, and traffic volume.
[`PRIVACY.md`](PRIVACY.md) documents these limitations and explains what each participant can see.
[`docs/threat-model.md`](docs/threat-model.md) lists each adversary, what Beluga protects against, what is not
guaranteed, and which protections are in place today versus planned.

## Disclaimer

Beluga is a research prototype. It has not been independently audited, and parts of the protocol are still drafts.
It does not provide anonymity, and your data is encrypted at rest only with a key in your system keyring (new installs)
or a passphrase. Do not rely on it where your safety depends on the confidentiality of your messages.

## Contributing

Beluga is open: ideas, forks and projects built on it are welcome. Features and big changes start with an issue;
the pull request follows once the direction is agreed. [`CONTRIBUTING.md`](CONTRIBUTING.md) has the details (repo
hygiene, review, AI tools, art), and [`SECURITY.md`](SECURITY.md) says how to report a vulnerability privately.

Ground rules:

- **No dedicated infrastructure:** no servers and no default third-party relays.
- **No custom crypto and no telemetry.**
- **Never log** keys, plaintext, invites or peer IP addresses.
- **Protocol changes are atomic:** update `spec/`, regenerate the vectors (`cd beluga-py && uv run scripts/gen_vectors.py`),
  and change both implementations in the same change.

Where things are and how to check a change: [`docs/development.md`](docs/development.md). Coding standards are in
[`docs/standards/`](docs/standards/).

## Maintainer

Beluga is made by **Abdelaziz Hazem** ([@Abdelaziz-hazem](https://github.com/Abdelaziz-hazem), also
[@Piratebird](https://github.com/Piratebird)), under the [Marino](https://github.com/marinohq) organisation.

## Credits

Beluga builds on these open-source projects and specifications:

- **[libp2p](https://libp2p.io)** - the peer-to-peer networking stack behind the Go node: transports, NAT traversal, DHT and relays.
- **[The Noise Protocol Framework](https://noiseprotocol.org)** - the handshake patterns used to encrypt every session.
- **[pyca/cryptography](https://github.com/pyca/cryptography)** - the cryptographic primitives under the Python implementation.
- **[cacophony](https://github.com/haskell-cryptography/cacophony)** - the public Noise test vectors the Python handshake is checked against.
- **[BLAKE3](https://github.com/BLAKE3-team/BLAKE3)** ([blake3-py](https://github.com/oconnor663/blake3-py), [lukechampine.com/blake3](https://github.com/lukechampine/blake3)) - whole-file verification in file exchange.
- **[fxamacker/cbor](https://github.com/fxamacker/cbor)** and **[cbor2](https://github.com/agronholm/cbor2)** - deterministic CBOR encoding in Go and Python.
- **[uv](https://github.com/astral-sh/uv)** and **[Ruff](https://github.com/astral-sh/ruff)** - Python tooling.

## License

Distributed under the [MIT License](LICENSE). Copyright (c) 2026 Marino and the Beluga authors.

The release builds carry the Tor Project's `tor` program for the onion route, unchanged, under its own licences (BSD
for tor and libevent, Apache 2.0 for OpenSSL); the texts come with it, in `tor/licenses/`.
