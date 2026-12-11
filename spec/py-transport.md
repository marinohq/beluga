# Python Transport Profile — draft v0 (beluga-py only)

The raw-socket stack used by the prototype (ADR 0004). Go uses go-libp2p instead.

## Addresses
- TCP hints are `host:port`, `[v6]:port` for IPv6, and always an IP address (names are never looked up).
- Listening on the wildcard (`0.0.0.0:<port>`, the default) means every IPv4 and every IPv6 address on that port. The
  node announces its main IPv4 address and, when it has one, the global IPv6 address it uses to reach the internet
  (with temporary addresses, the temporary one). Never one built from the MAC address (EUI-64), a unique-local one or
  a link-local one.

## Handshake
- First contact: `Noise_XX_25519_ChaChaPoly_BLAKE2s`. Known contact: `Noise_IK_25519_ChaChaPoly_BLAKE2s`.
  Implemented in `beluga-py/src/beluga/crypto/noise.py` and checked against the public cacophony vectors.
- Static key: X25519 derived from the Ed25519 identity (secret: first 32 bytes of `SHA-512(seed)`, clamped;
  public: `u = (1 + y) / (1 − y) mod p`, the libsodium `ed25519_*_to_curve25519` mapping).
- Every connection starts with one clear **hello** frame, then the handshake frames:

```
hello    = "BLG0" ‖ pattern:u8 (1 = XX, 2 = IK) ‖ proto_len:u8 ‖ proto (ASCII)
prologue = "beluga-py/0" ‖ hello
```

  `proto` is one of the app protocol IDs (`/beluga/contact/0.2.0`, `/beluga/chat/0.2.0`, `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0`, `/beluga/profile/0.1.0`).
  The hello is bound into the handshake through the prologue, so changing it in transit breaks the handshake.
- **Identity payload:** the handshake message that carries a side's static key also carries CBOR `{0: ed25519_pub}`
  (XX: responder in message 2, initiator in message 3; IK: initiator in message 1). The receiver maps the Ed25519 key
  to X25519 and requires it to equal the Noise static key (constant-time compare). Only the seed holder knows the
  matching X25519 secret, so a finished handshake authenticates the Ed25519 identity.
- **Authorization:** the responder accepts any peer on `/beluga/contact/0.2.0` (app-protocol §5.1) and only contacts
  on chat and filex. For IK it decides before writing message 2. The dialer of a first contact checks that the peer's
  key equals the invite's `pub`.
- Handshake deadline: 10 s.

## Stream framing (TCP)
```
frame = len:u16be ‖ noise_ciphertext[len]      ; 16 ≤ len ≤ 65535
```
After the handshake, the frames' plaintexts form one byte stream that carries app-protocol messages
(`len:u32be ‖ padded`, `app-protocol.md` §3). A message larger than one frame spans several frames.
Multiplexing: one TCP connection per stream (contact, chat or filex) in the prototype.

## Bluetooth RFCOMM (both implementations, ADR 0006)
- Invite hint: `bt:<MAC>/<channel>`, MAC as `AA:BB:CC:DD:EE:FF` (uppercase), channel 1–30 (default 7).
- Same handshake and stream framing as TCP above. Go implements this profile for Bluetooth only
  (`beluga-go/internal/nearby`, flynn/noise); `spec/vectors/py-transport.json` pins a whole XX and IK session, byte
  for byte, for both.
- Listener active only while nearby mode is on (`--nearby`). Never set the adapter discoverable. The node reads its
  adapter address with the `HCIGETDEVINFO` ioctl, which needs no root.
- A dialer tries Bluetooth hints after direct TCP hints and before relayed ones. Go tries them when libp2p cannot
  reach the contact.
- Evaluation only: `belugad --nearby-tcp ADDR` runs this profile over TCP, so containers without radios can test it
  (`testbed/nearby.sh`). Over TCP it is exactly Python's transport, so that Go node and Python nodes interoperate.

## Contact relay (P3, ADR 0005, ADR 0010)

A node behind a NAT is reached through a contact that relays. The relay splices two Noise streams, so the two end
peers run their own Noise handshake through it and the relay forwards only their ciphertext.

- Protocol `/beluga/relay/0.1.0`, Noise IK like any known-contact stream. A node accepts it only when it runs the relay
  service (`beluga run --relay contacts`) and the peer is a contact; otherwise the handshake is refused.
  A refused or failed handshake ends with a reset (`SO_LINGER` 0), as does an attach that fails on the dialer's side: the
  attach comes from the dialer's listen port, and a TIME_WAIT left on that pair of ports would block a later hole punch
  between the same two nodes (macOS refuses the pair for about half a minute).
- Messages use the app-protocol envelope and framing (§3) with Python-only types:

| t | name | body | direction |
|---|------|------|-----------|
| 100 | RELAY_ATTACH | `{}` | node behind NAT → relay, first message of a long-lived stream |
| 101 | RELAY_OK | `{0: observed text}` | relay → either side; `observed` is the `host:port` the relay sees, empty on CONNECT |
| 102 | RELAY_INCOMING | `{0: token bytes(16)}` | relay → attached node, over the attach stream |
| 103 | RELAY_CONNECT | `{0: target bytes(32)}` | dialer → relay, first message |
| 104 | RELAY_ACCEPT | `{0: token bytes(16)}` | attached node → relay, first message of a new stream |
| 105 | RELAY_ERROR | `{0: code uint}` | relay → dialer: 1 not allowed, 2 target not attached, 3 target did not answer |

1. **Attach.** The node sends RELAY_ATTACH; the relay answers RELAY_OK with the address it observes (address
   reflection by a contact, instead of a STUN server). The node keeps the stream open with PING every 25 s and adds
   the hint `relay:<relay public key, 64 hex>@<host:port it dialled>` to its invites. A relay keeps one attach stream
   per contact; a newer one replaces the older.
2. **Connect.** A dialer that finds a `relay:` hint opens a stream to that address, expecting the relay's key, and
   sends RELAY_CONNECT with the target's key. The relay requires both to be its contacts and the target attached.
3. The relay sends RELAY_INCOMING with a random token on the attach stream. The target opens a new relay stream,
   sends RELAY_ACCEPT with the token, and gets RELAY_OK. The dialer gets RELAY_OK too, or RELAY_ERROR after 10 s.
4. From then on the relay copies bytes between the two streams. The dialer runs the normal initiator side (hello,
   Noise IK, the app protocol) and the target the normal responder side, as if over TCP.

The relay sees both peers' IP addresses, timing and volume, never contents.

## Hole punching (ADR 0010)

A file stream that could only reach its contact through a relay moves to a direct TCP connection when the two NATs
allow it: a TCP simultaneous open, timed over the relay (the idea of libp2p's DCUtR). Chat stays on the relay: the
prototype opens one connection per stream, so a punch pays off only for long streams.

- Nodes listen with `SO_REUSEPORT` and dial the attach stream **from their listen port**, so `observed` in RELAY_OK is
  that port's public mapping. That address is what a contact punches to.
- Protocol `/beluga/punch/0.1.0`, Noise IK, contacts only, opened through the relay (`relay:` hint). Python-only
  types:

| t | name | body | direction |
|---|------|------|-----------|
| 106 | PUNCH_CONNECT | `{0: addrs [text]}`, 1–8 `host:port` | dialer → peer, then peer → dialer |
| 107 | PUNCH_SYNC | `{}` | dialer → peer |

1. The dialer sends PUNCH_CONNECT with its public addresses and times the reply, the peer's PUNCH_CONNECT: its
   global IPv6 hints first (IPv6 has no NAT, so the address is what the contact sees, and stateful IPv6 firewalls
   let a crossing SYN through), then the IPv4 addresses its relays observe (its own TCP hints if it has none). Each
   side dials an IPv6 address from its IPv6 listener's port (an IPv6-only socket) and an IPv4 one from its IPv4
   listener's. That is one round trip, `rtt`.
2. The dialer starts to accept a connection from the peer's addresses, sends PUNCH_SYNC and waits `rtt / 2`; the peer
   starts on receiving it. Both now connect to each of the other's addresses **from their listen port**, retrying for
   up to 5 s. When the SYNs cross, each NAT already has the mapping that lets the other's SYN in.
3. Whichever connection forms first wins, including one that a listener accepted from the partner's address. The
   dialer is always the Noise initiator on it, for the stream's own protocol; the peer is the responder.
4. If nothing connects, the stream stays on the relay. The punch stream is closed either way.

The relay learns that a punch was tried, never its result. The two peers learn each other's public IP, as on any
direct connection.

## Datagrams (UDP)
Not used by the prototype. UDP hole punching and a Kademlia DHT for Python are future work (ADR 0010).

## LAN beacon

The blinded LAN beacon is shared by both nodes now: [app-protocol.md §7](app-protocol.md#7-lan-beacon). Python sends
`transport` 0 with its TCP listen port.
