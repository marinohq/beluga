---
title: How it works
description: Identity, invites, encryption, and what "server-less" means in practice.
sidebar: { order: 1 }
---

## Identity

Your identity is an Ed25519 key pair generated on your device. Its SHA-256 hash is your **NodeID**, shown as a 16-character
short ID. There is no registry of identities anywhere.

## First contact

![Two Balus touching noses: a direct connection](../../../../assets/belu-p2p.svg)

1. Alice creates an invite: her public key, her addresses, a one-time secret, and an expiry time.
2. Bob's node dials one of the addresses and runs an authenticated handshake. If the peer does not hold Alice's key,
   Bob's node stops.
3. Bob sends the secret over the encrypted connection. Alice's node accepts it once and stores Bob as a contact.

## Messages

Every message is a small CBOR envelope, padded to one of a few fixed sizes (256 bytes, 1 KiB, 4 KiB, 16 KiB,
64 KiB, then multiples of 64 KiB) so lengths reveal less. Chat messages are acknowledged. Files are pulled by the
receiver in 60 KiB chunks and checked with BLAKE3. The exact format is in the
[application protocol](../../reference/app-protocol/).

## What "server-less" means

The project runs no servers and ships no default bootstrap peers or relays. That has consequences:

- A first connection needs an invite with an address the other side can reach.
- The DHT (planned) is seeded only from peers you already know. A brand-new node with no reachable contact cannot
  join it. A deployment that adds well-known bootstrap peers has turned them into infrastructure.
- When a direct connection is impossible, a relay helps (planned). Relays are volunteer peers, by default only your
  own contacts. They cannot read content, but they see both IP addresses, the timing and the volume.

The [threat model](../../reference/threat-model/) lists every adversary and what Beluga does and does not protect against.
