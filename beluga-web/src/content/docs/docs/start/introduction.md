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

## The apps

Everything you see is a client of a node, which holds your keys and talks to your contacts.

| | For | Runs on |
|-|-----|---------|
| [Desktop app](../../guides/desktop-app/) | most people | Linux, macOS, Windows |
| [Android app](../../guides/android-app/) | your phone; the node is inside | Android 8 and later |
| [Terminal app](../../guides/terminal-app/) | a full-screen app in a terminal | Linux, macOS, Windows, Termux |
| [Command line](../../guides/running-a-node/) | scripts, servers | the same, and the Python prototype |

## Status

| What | Status |
|------|--------|
| Protocol, identity, invites, test vectors | done |
| Chat and files, also for friends who are offline; search, unread counts, deleting here | done |
| Finding contacts: blinded LAN beacons (both), a DHT with blinded rendezvous (Go) | done |
| Getting past routers: contact relays and hole punching (both), port mapping (Go) | done |
| Encrypted on disk by default, safety numbers, recovery files (Go) | done |
| Desktop, Android and terminal apps | done; first packaged release in preparation |
| Bluetooth nearby mode | built; test on real radios pending |
| Replies, reactions, edits; files that resume | next |
| Several devices, a mailbox on your own device, calls, groups | later |

Nodes behind a home router can be reached through a contact who relays: every node relays for its own contacts by default.

## Before you rely on it

Beluga does not provide anonymity, your data is encrypted at rest only with a key in your
system keyring (new installs) or a passphrase, and a message to an offline friend waits on your device rather than with
anyone else. Read the [threat model](../../reference/threat-model/) and the [privacy page](../../reference/privacy/) first.
