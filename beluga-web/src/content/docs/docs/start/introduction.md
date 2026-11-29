---
title: Introduction
description: What Beluga is, who builds it, and how far along it is.
sidebar: { order: 1 }
---

Beluga is a peer-to-peer messenger for chat and file exchange. It has no central messaging server, account provider,
or telemetry service. Your device connects to your contacts' devices directly.

It is a **university research project**, built for an undergraduate thesis on *Decentralized Architecture for
Privacy-Preserving Communication and File Exchange*. The thesis studies how far you can get without dedicated
infrastructure, and what that costs.

## Two implementations, one protocol

| | Go node | Python prototype |
|-|---------|------------------|
| Transport | go-libp2p (TCP and QUIC) | raw `asyncio` sockets |
| Encryption | libp2p Noise (TLS 1.3 on QUIC) | Noise XX / IK, checked against the public test vectors |
| Role | production node | readable reference |

Both follow the same [application protocol](../../reference/app-protocol/) and pass the same golden test vectors.
They do not talk to each other on the wire, because their transports differ. Their local control API is the same,
so either command-line client works with either node.

## Status

| Phase | What | Status |
|-------|------|--------|
| P0 | Protocol, identity, invites, vectors | done |
| P1 | Chat and file exchange over direct connections, local API, CLI | done |
| P2 | Discovery: mDNS and a DHT with blinded rendezvous (Go; Python: LAN beacon) | done |
| P3 | NAT traversal: contact relays (both), hole punching (Go) | done |
| P4 | Bluetooth nearby mode (built; radio test pending); metadata hardening | in progress |

Nodes behind a home router can be reached through a contact who relays: every node relays for its own contacts by default.

## Before you rely on it

Beluga does not provide anonymity, your data is encrypted at rest only with a key in your system keyring (new installs) or a passphrase, and a message to an
offline friend waits on your device rather than with anyone else. Read the [threat model](../../reference/threat-model/) and the [privacy page](../../reference/privacy/) first.
