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
64 KiB, then multiples of 64 KiB) so lengths reveal less. Chat messages are acknowledged. One that can't go waits on your
device and is sent when the contact shows up; a message that arrives twice is recorded once. Files are pulled by the
receiver in 60 KiB chunks, checked with BLAKE3, and wait in the same way. The exact format is in the
[application protocol](../../reference/app-protocol/).

## Finding a contact again

Addresses change. Your node finds a contact in this order:

1. **The last known addresses,** which contacts tell each other whenever they are connected.
2. **The local network:** nodes send small signals that only their contacts can recognise.
3. **The DHT** (Go): a private lookup network seeded from contacts. Your addresses are stored under a key that changes every
   day and that only that contact can work out, encrypted for them.
4. **Bluetooth,** if both turned nearby mode on.

Behind a router, the nodes map a port or punch holes. If nothing works, they go through a contact who relays.

## On your device

A node keeps your identity, contacts and messages in one folder. A new Go install encrypts them with a random key in your
system's password store (Android: the Keystore). Files are stored as they are. The apps talk to the node through a local
socket that only your user can open; the [local API](../../reference/local-api/) is the same for both implementations.

## More than one device

One identity runs on one device at a time today. The design for moving to another device, and later for using several, is
in [ADR 0014](https://github.com/marinohq/beluga/tree/main/docs/adr). It isn't built yet.

## What "server-less" means

The project runs no servers and ships no default bootstrap peers or relays. That has consequences:

- A first connection needs an invite with an address the other side can reach.
- The DHT is seeded only from peers you already know. A brand-new node with no reachable contact cannot
  join it. A deployment that adds well-known bootstrap peers has turned them into infrastructure.
- When a direct connection is impossible, a relay helps. Relays are your own contacts' nodes, unless you allow others. They
  cannot read content, but they see both IP addresses, the timing and the volume. Your node does the same for your
  contacts.
- Nobody holds a message for someone who is offline. It waits with its sender, so both have to be online at the same time
  at some point.

The [threat model](../../reference/threat-model/) lists every adversary and what Beluga does and does not protect against.
