# Beluga Application Protocol — v0 (shared)

Status: **P0 frozen for identity, envelope, framing and invites.** Protocols are at **0.2.0** (2026-11-20): display
names in the contact protocol, HINTS on chat streams, and a receiver that may ask its user before accepting a file.
0.1.0 never shipped, so 0.2.0 replaces it without a transition period (ADR 0012). File exchange is also at **0.3.0**
(2026-12-11, §5.7): resumable transfers and an offer that says what a file is (ADR 0020).
Implemented by beluga-go (over libp2p streams) and beluga-py (over `py-transport`). Golden vectors: `vectors/`.

All CBOR is **deterministic** (RFC 8949 §4.2.1: definite lengths, shortest integer forms, sorted map keys).
Every map in this protocol uses small unsigned integer keys (0–23), so all conforming encoders produce identical bytes.
Decoders **must reject** non-deterministic encodings (decode, re-encode, compare).

## 1. Identity

| Item | Definition |
|------|------------|
| Secret | Ed25519 seed, 32 bytes (RFC 8032) |
| Public key | Ed25519 public key, 32 bytes. In Go it is also the libp2p PeerID key |
| NodeID | `SHA-256(public_key)`, 32 bytes. `short` form = lowercase hex of the first 8 bytes |
| File | `identity.cbor`, file mode `0600`. Version 1: CBOR `{0: 1, 1: seed}` (seed in the clear). Version 2: encrypted (§1.1) |

### 1.1 Identity file version 2 (encrypted at rest)

CBOR `{0: 2, 1: kdf, 2: nonce, 3: ciphertext}`, with `kdf` = `{0: salt, 1: memory_kib, 2: passes, 3: lanes}`.

| Field | Rule |
|-------|------|
| `salt` | 16 random bytes, new each time the file is written |
| `memory_kib`, `passes`, `lanes` | Argon2id cost (RFC 9106). Default `65536, 3, 4` (RFC 9106 §4, second recommended option). Readers reject `lanes` or `passes` outside 1–16 and `memory_kib` outside `8·lanes` to `1048576`, before deriving anything |
| `nonce` | 12 random bytes |
| `ciphertext` | 48 bytes: ChaCha20-Poly1305 (RFC 8439) of the 32-byte seed |

- Key: `Argon2id(password = passphrase as UTF-8, salt, passes, memory_kib, lanes, tag length 32)`.
- AEAD associated data: the deterministic CBOR of `{0: 2, 1: kdf, 2: nonce}`, so changing any cost parameter, the
  salt or the nonce makes decryption fail.
- A missing or wrong passphrase and an altered file all fail the same way (the tag does not verify). Implementations
  report them as one error and never say which.
- The passphrase comes from `--passphrase-file` (first line) or `BELUGA_PASSPHRASE`. With one, a node writes new
  identities as version 2 and rewrites an existing version 1 file as version 2. Without one, version 1 still loads.
- Golden vectors: `vectors/identity.json` → `encrypted` (valid files and files that must be rejected).

The Go node also seals its local store (contacts, invites, the profile and message history) with a key derived from
this seed (ADR 0013), so the store is as protected as this file. The store is local state, not wire format. The
Python prototype keeps contacts and invites in `0600` JSON files.

### 1.2 Safety number (verifying a contact)

Two contacts compare a **safety number** in person or over a call to check that each holds the other's real public
key. It is computed locally from the two public keys and never sent, so it adds nothing to the wire.

| Step | Definition |
|------|------------|
| Half | for one public key `pk`: `d = SHA-512("beluga safety v1" ‖ pk)`, then 5200 times `d = SHA-512(d ‖ pk)`. Bytes `d[0:30]` as six 5-byte big-endian integers, each `mod 100000`, written as 5 decimal digits with leading zeros: 30 digits |
| Number | the two halves (yours and the contact's) sorted as strings, smaller first: 60 digits |
| Display | twelve groups of five digits separated by spaces (`12345 67890 …`) |

- Both sides get the same number. Someone who redeemed an intercepted invite (§4), or who sits between two people
  with invites of their own, holds a different key, so at least one half differs on each side.
- Each half depends on one key only, so an attacker has to find a key whose half equals a given one (about 2^100
  tries, each 5201 hashes), not merely two keys of their own whose numbers collide.
- Clients offer the comparison right after an invite is redeemed. A contact the user confirmed is stored as
  verified (local state, `contact.verify` in `local-api.md`); a contact's key never changes, so neither does its
  number.
- Golden vectors: `vectors/safety.json`.

## 2. Envelope

CBOR map:

| key | name | type | rule |
|-----|------|------|------|
| 0 | v | uint | protocol version, currently `0` |
| 1 | t | uint | message type (§5) |
| 2 | id | bytes | exactly 16 bytes, random per message |
| 3 | body | map | type-specific, integer keys |

The map must contain exactly these four keys.

## 3. Framing and padding

```
message = len:u32be ‖ padded
padded  = pad_len:u16be ‖ envelope_cbor ‖ zero[pad_len]
```

- `len(padded)` is the smallest bucket ≥ `2 + len(envelope_cbor)` from **256, 1024, 4096, 16384, 65536**.
  Above 65536 it rounds up to the next multiple of 65536.
- Padding bytes are zero. Decoders reject non-zero padding, `pad_len > len(padded) − 2`, and any `len(padded)` that is
  not the canonical bucket for its content (so the sender cannot pick sizes).
- `len ≤ 1 MiB` (`1048576`). Larger messages are rejected before allocating.

## 4. Invite

```
beluga://invite/<base32>
https://marinohq.github.io/beluga/invite/#<base32>
```

- `base32` = RFC 4648 alphabet, **lowercase, no padding**, of CBOR `{0: 1, 1: pub, 2: hints, 3: secret, 4: exp}`.

| key | name | type |
|-----|------|------|
| 0 | version | uint, `1` |
| 1 | pub | bytes(32), inviter's Ed25519 public key |
| 2 | hints | array of text: libp2p multiaddrs (Go), `host:port` (Python), `bt:<MAC>/<channel>` (Bluetooth); may be empty. Hosts are IP addresses: a hint with a name (`/dns…`, `name:port`) is skipped, never looked up |
| 3 | secret | bytes(16), one-time secret, proves the invite on first contact |
| 4 | exp | uint, expiry as Unix seconds |

The second form is the **web link**, for someone who doesn't have Beluga yet: a page that explains how to install it and
hands the same invite to the app. The invite sits in the fragment, which a browser never sends to the server. The two
forms carry the same `base32`; decoders accept exactly these two prefixes, and nodes store and show the first unless
the user asks for the second.

Decoders accept upper- or lowercase base32, reject an unknown version, wrong lengths and trailing data.
Expiry is checked against the caller's clock.

## 5. Message types

| t | name | body (integer keys) | protocol |
|---|------|---------------------|----------|
| 1 | PING | `{0: nonce uint}` | any |
| 2 | PONG | `{0: nonce uint}` | any |
| 3, 4 | *retired* | 0.1.0's INVITE_REDEEM and INVITE_RESULT; never reused, rejected like any unknown type | |
| 5 | INVITE_REDEEM | `{0: secret bytes(16), 1: hints [text], 2: name text}` | `/beluga/contact/0.2.0` |
| 6 | INVITE_RESULT | `{0: ok bool, 1: name text}` | `/beluga/contact/0.2.0` |
| 10 | CHAT_MSG | `{0: text, 1: sent_at_ms uint}` | `/beluga/chat/0.2.0` |
| 11 | CHAT_ACK | `{0: acked_id bytes(16)}` | `/beluga/chat/0.2.0`, `/beluga/chat/0.3.0` |
| 12 | HINTS | `{0: hints [text]}` | `/beluga/chat/0.2.0`, `/beluga/chat/0.3.0` |
| 13 | TEXT | `{0: text, 1: sent_at_ms uint, 2: reply_to bytes, 3: lamport uint}` | `/beluga/chat/0.3.0` |
| 14 | REACT | `{0: target bytes(16), 1: emoji text, 2: lamport uint}` | `/beluga/chat/0.3.0` |
| 15 | EDIT | `{0: target bytes(16), 1: text, 2: lamport uint}` | `/beluga/chat/0.3.0` |
| 16 | DELETE | `{0: target bytes(16), 1: lamport uint}` | `/beluga/chat/0.3.0` |
| 17 | READ | `{0: lamport uint}` | `/beluga/chat/0.3.0` |
| 18 | STICKER | `{0: pack uint, 1: index uint, 2: reply_to bytes, 3: sent_at_ms uint, 4: lamport uint}` | `/beluga/chat/0.3.0` |
| 20 | FILE_OFFER | `{0: file_id bytes(16), 1: name text, 2: size uint, 3: chunk_size uint, 4: blake3 bytes(32)}` | `/beluga/filex/0.2.0` |
| 21 | FILE_ACCEPT | `{0: file_id bytes(16), 1: accept bool}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 22 | CHUNK_REQ | `{0: file_id bytes(16), 1: index uint}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 23 | CHUNK | `{0: file_id bytes(16), 1: index uint, 2: data bytes}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 24 | FILE_DONE | `{0: file_id bytes(16), 1: ok bool}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 25 | FILE_OFFER (0.3) | `{0: file_id bytes(16), 1: name text, 2: size uint, 3: chunk_size uint, 4: blake3 bytes(32), 5: kind uint, 6: mime text, 7: duration_ms uint, 8: thumb bytes}` | `/beluga/filex/0.3.0` |
| 30 | SHARE_WALK | `{0: path text}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 31 | SHARE_STAT | `{0: name text, 1: dir bool, 2: size uint, 3: mtime uint}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 32 | SHARE_READDIR | `{0: path text, 1: offset uint}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 33 | SHARE_ENTRIES | `{0: entries [[name text, dir bool, size uint, mtime uint]], 1: more bool}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 34 | SHARE_READ | `{0: path text}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 35 | SHARE_ERROR | `{0: code uint}` | `/beluga/filex/0.2.0`, `/beluga/filex/0.3.0` |
| 40 | PROFILE | `{0: version uint, 1: name text, 2: portrait text, 3: picture bytes}` | `/beluga/profile/0.1.0` |
| 41 | PICTURE_GET | `{0: picture bytes(32)}` | `/beluga/profile/0.1.0` |
| 42 | PICTURE | `{0: data bytes}` | `/beluga/profile/0.1.0` |

Every body must contain exactly the listed keys with the listed types. Decoders reject anything else, including
unknown keys, so the vectors pin one encoding per message. Unknown `t` values close the stream. A message type
number is never reused for a different body: a changed body gets a new number (ADR 0012).

Body limits, checked on decode:

| Field | Rule |
|-------|------|
| INVITE_REDEEM `hints` | at most 16 entries, each 1–256 UTF-8 bytes |
| HINTS `hints` | 1–16 entries, each 1–256 UTF-8 bytes (§4 hint formats) |
| INVITE_REDEEM, INVITE_RESULT `name` | 0–64 UTF-8 bytes; no control characters (U+0000–U+001F, U+007F–U+009F) and no bidirectional formatting characters (U+061C, U+200E, U+200F, U+202A–U+202E, U+2066–U+2069). Empty means no name |
| CHAT_MSG, TEXT, EDIT `text` | 1–16384 UTF-8 bytes |
| TEXT, STICKER `reply_to` | a byte string of 0 bytes (not a reply) or 16 (the message it answers); never null |
| REACT, EDIT, DELETE `target` | 16 bytes |
| REACT `emoji` | 0–32 UTF-8 bytes, the same characters as a display name; empty removes the sender's reaction |
| STICKER `pack`, `index` | 0–65535 each |
| every `lamport` | 1 to 2⁵³ − 1, so that every client can hold it exactly |
| FILE_OFFER, FILE_OFFER (0.3) `name` | 1–255 UTF-8 bytes; no `/`, `\` or NUL; not `.` or `..` |
| FILE_OFFER, FILE_OFFER (0.3) `chunk_size` | 1–262144 |
| FILE_OFFER (0.3) `kind` | 0 file, 1 image, 2 voice, 3 video |
| FILE_OFFER (0.3) `mime` | empty, or 3–127 bytes `type/subtype`: lowercase ASCII letters, digits and `+ - .` on both sides of one `/` |
| FILE_OFFER (0.3) `duration_ms` | 0 (none or not known) to 86400000 |
| FILE_OFFER (0.3) `thumb` | empty, or 1–8192 bytes, a JPEG, PNG or WebP image (checked by its first bytes) |
| CHUNK `data` | at most 262144 bytes |
| SHARE_* `path` | 0–1024 UTF-8 bytes; empty is the share root; otherwise components joined by `/`, each a valid FILE_OFFER `name` (so no empty component, no leading or trailing `/`, no `.` or `..`) |
| SHARE_STAT `name` | empty for the root, otherwise a valid FILE_OFFER `name` |
| SHARE_ENTRIES `entries` | at most 64; each a 4-element array with a valid FILE_OFFER `name`; `size` is 0 for directories |
| SHARE_ERROR `code` | 1 not shared, 2 not found, 3 not a directory, 4 is a directory |
| PROFILE `name` | as INVITE_REDEEM `name` |
| PROFILE `portrait` | empty, or `<pose>-<tint>`: a pose of 1–16 lowercase ASCII letters and one decimal digit (assets/brand/portraits) |
| PROFILE `picture` | empty, or 32 bytes (BLAKE3-256 of the picture). `portrait` and `picture` are not both non-empty |
| PICTURE `data` | 1–65536 bytes, a JPEG, PNG or WebP image (checked by its first bytes) |

### 5.1 Contact protocol (`/beluga/contact/0.2.0`)

First contact after an out-of-band invite (§4). The invitee opens the stream to the inviter, whose public key it
already knows from the invite, so the transport handshake authenticates the inviter.

1. Invitee → INVITE_REDEEM with the invite's `secret`, the invitee's own address hints, and its display name (or "").
2. Inviter compares the secret in constant time with its unexpired, unused invites. On a match it marks the invite
   used (one-time), stores the invitee's authenticated public key and hints as a contact, and replies
   INVITE_RESULT `{0: true, 1: <the inviter's display name>}`. Otherwise it replies `{0: false, 1: ""}`: the
   inviter's name goes only to someone who held a valid invite. An inviter should remember which key used an invite
   until it expires, and answer that same key `true` again (both nodes do): an invitee whose INVITE_RESULT was lost
   tries again, and a plain `false` would leave the inviter with the contact and the invitee without it. Any other
   key still gets `false`, and removing the contact forgets it.
3. Either side closes. On `true` the invitee stores the inviter as a contact.

Display names are suggestions, chosen by the person they name. A node uses a received name only for a **new**
contact, and only when its user gave none. It never renames an existing contact. If another contact already has the
name, it appends ` 2`, ` 3`… so names stay usable as references.

Only this protocol accepts peers that are not contacts. Chat and filex streams from non-contacts are reset.

### 5.2 Chat protocol (`/beluga/chat/0.2.0`)

The node that opens a chat stream first writes HINTS with its own current addresses (if it has any), then CHAT_MSG.
A node may open a chat stream for HINTS alone, when a contact connects: the Go node does, because libp2p's identify
message, which goes to anyone, names its public addresses only. HINTS has no reply. The receiver replaces its stored hints for that contact with them, so a contact whose IP or port
changed is reachable again after either side restarts. A HINTS message anywhere but first closes the stream.

The sender writes CHAT_MSG; the receiver answers each one with CHAT_ACK carrying the CHAT_MSG envelope `id`.
A stream may carry many messages. `sent_at_ms` is the sender's clock and is display-only.

A sender may resend a message whose ACK it never got, with the same envelope `id`. Receivers ACK every CHAT_MSG
but treat a repeated `id` from the same contact as the same message: they record and show it once. Both nodes
remember at least the last 4096 IDs per contact.

A receiver may limit how much a contact sends (local policy, not wire format). It then closes the stream without
acknowledging, and the messages wait at the sender. Both nodes allow 16 MiB at once and 32 KiB/s after that per contact,
counting 256 bytes per message on top of its text, and stop when less than 64 MiB of disk space is left.

### 5.3 File exchange (`/beluga/filex/0.2.0`)

One file per stream. The receiver pulls chunks, so it controls the pace.

1. Sender → FILE_OFFER. `size` in bytes; `blake3` = BLAKE3-256 of the whole file; `name` is a base name only.
2. Receiver → FILE_ACCEPT. On `accept: false` both sides close. The receiver may first ask its user: senders wait up
   to **10 minutes** for FILE_ACCEPT. Both nodes accept files up to 25 MiB without asking and ask above that (local
   policy, not wire format); an unanswered offer is declined after 10 minutes.
3. Receiver → CHUNK_REQ for indices `0 … ceil(size / chunk_size) − 1`, with at most 8 requests outstanding.
   Sender → CHUNK for each request, in request order. Chunk `i` holds bytes `[i·chunk_size, min(size, (i+1)·chunk_size))`.
   A request for an index out of range, or a chunk of the wrong length, ends the transfer.
4. Receiver checks BLAKE3 over the received bytes → FILE_DONE `{1: ok}`. Both sides close. `ok: true` means the file is
   verified, saved and recorded. A receiver that can't save or record it keeps nothing and closes without FILE_DONE, so
   the sender tries again. A sender that served every chunk waits up to 2 minutes for FILE_DONE. A receiver that still
   has the file from an attempt whose FILE_DONE got lost may answer FILE_ACCEPT and FILE_DONE without requesting chunks.
   To know which one that is, a sender closes its side in good order only after it recorded the delivery, and ends the
   stream abruptly (a reset, where the transport has one) if it gives up; a receiver that doesn't see a good end within 30 s
   of its FILE_DONE remembers contact, name, size and hash for up to 7 days. It answers without chunks only if all four
   match and the file on disk still has that hash. After a good end the same file is a new one. An end that came before
   FILE_DONE went out says nothing: over plain TCP (Python) the system ends a killed program's connection in good order
   too. So a second copy is still possible if the sender is killed there while FILE_DONE is on its way, and in Go if the
   receiver is killed in the moment between saving the file and recording it.

All `file_id` values on a stream must equal the offer's. The default `chunk_size` is 61440, so a CHUNK fits the
65536-byte padding bucket. Receivers may refuse any offer with FILE_ACCEPT `{1: false}`: the user declined, or the file
is above a local size limit. The sender only learns that the offer was declined, and doesn't try again by itself. A
receiver that can't take the file *now* (too many transfers or unanswered offers, disk space short) closes the stream
without FILE_ACCEPT; the sender treats that like an unreachable contact and tries again later. Offers that wait for the
user hold no transfer slot.

### 5.4 Shared folder (`/beluga/filex/0.2.0`, ADR 0008)

A node may share one folder, read-only, with the contacts it chooses (off by default). The operations mirror 9P:
walk and stat, read a directory, read a file. A stream whose first message is a SHARE_* request is a browse stream;
one whose first message is FILE_OFFER is §5.3.

1. Browser → SHARE_WALK `path` → owner replies SHARE_STAT for that entry.
2. Browser → SHARE_READDIR `path, offset` → owner replies SHARE_ENTRIES with up to 64 entries starting at `offset`,
   in ascending byte order of name, and `more` if entries remain. `offset` past the end gives an empty list.
3. Browser → SHARE_READ `path` → owner replies FILE_OFFER for that file, and the stream continues as §5.3 from step 2
   (FILE_ACCEPT, CHUNK_REQ …, FILE_DONE). The transfer ends the stream.

Requests 1 and 2 may repeat on one stream, answered in order. Any failure is answered with SHARE_ERROR and the
stream stays open: code 1 if this contact is not allowed or nothing is shared (for every request), 2 if a path does
not exist, 3 for READDIR on a file, 4 for READ on a directory. Only regular files and directories are visible:
owners resolve paths component by component without following symbolic links, and leave out symbolic links and
special files from listings, so no request reaches outside the shared folder. `mtime` is Unix seconds.

### 5.5 Profile (`/beluga/profile/0.1.0`)

How a contact learns a new display name or profile picture after the invite. Only contacts may open the stream.

1. The node that opens the stream writes PROFILE with its current profile. `version` grows by one with every change
   of name, portrait or picture, and starts at 1. A node opens a profile stream to a contact when they connect and
   when its profile changes.
2. If `picture` is set and the receiver has no picture with that hash, it writes PICTURE_GET with the hash. The
   opener answers PICTURE with the picture's bytes, and the receiver checks that BLAKE3-256 of `data` equals the
   hash and drops it otherwise. Either side then closes.

A receiver keeps the highest `version` it has seen per contact and ignores a PROFILE with a lower or equal one.
The profile is a suggestion, chosen by the person it names, like the name in the invite (§5.1): a received name
replaces the contact's name only while the user hasn't named the contact themselves, with the same ` 2`, ` 3` rule.
A portrait names one of the drawn Balus by pose and colour index; an unknown pose or index shows the contact's
default portrait. Pictures are made on the sender's device from the user's image: decoded, cropped to a square,
scaled to at most 256×256 and encoded again, which drops its metadata (location, camera, time). The receiver checks
the size and the image's width and height (at most 512×512) before decoding it, and decodes it again before showing
it.

A peer without this protocol keeps the name from the invite; nothing else changes.

### 5.6 Chat protocol 0.3.0: the conversation log (`/beluga/chat/0.3.0`)

Status: the six bodies are in both nodes' decoders and in the vectors. The Go node offers 0.3.0 next to 0.2.0
and opens chat streams with 0.3.0 first. The Python node doesn't offer it yet. Nearby (Bluetooth) streams name one
protocol in their hello and stay on 0.2.0 for now. ADR 0019 explains the choices.

0.3.0 keeps 0.2.0's flow (§5.2): HINTS first, then messages and events, each answered with CHAT_ACK and resent
with the same envelope `id` until acknowledged. A receiver records a repeated `id` once. What changes is what a
conversation holds:

- **Messages** are TEXT and STICKER. A sticker sends no picture: `pack` 0 is the built-in pack that every node
  ships, and a receiver shows a placeholder for a pack or index it doesn't know. `reply_to` names the message
  answered.
- **Events** point at a message by its **target**: a TEXT or STICKER envelope `id`, or a FILE_OFFER `file_id`
  (a 0.3.0 node keeps a file under its offer's `file_id`, on the sending and on the receiving side, so both name it
  alike; a receiver that already holds that ID for the contact keeps the file under a new one, which no event can
  name).
  - **REACT** sets the sender's one reaction to a message (a later one replaces it), or removes it with an empty `emoji`.
  - **EDIT** replaces the text of one of the sender's own TEXT messages. The receiver keeps only the latest text and marks the message edited.
  - **DELETE** asks the receiver to delete one of the sender's own messages. The receiver keeps a tombstone
    ("deleted") in its place. This is a request: the contact's software decides, and a changed client can keep the
    text. Applications say so.
  - **READ** says the sender has read the conversation up to its `lamport`. Read receipts are **off by default**. A
    node sends READ only while its user has turned receipts on, and shows the contact's READ only while they are on,
    so they work only between two people who both chose them.

**Lamport counter.** Each node keeps one counter per conversation, starting at 0. Before sending a message or an
event it sets the counter to `counter + 1` and puts it in `lamport`. On receiving one it sets
`counter = max(counter, lamport)`. Display order is arrival order, then `sent_at_ms`. `lamport` orders what refers
to messages:
- of two EDITs to one message, the higher `lamport` wins;
- of two REACTs from one sender to one target, the higher wins;
- a DELETE wins over any EDIT;
- READ `L` covers the reader's own view of every message with `lamport ≤ L`.

Ties between two senders cannot happen, because each may change only its own messages and reactions. A counter that
would pass 2⁵³ − 1 stays there. Only the contact in that conversation can push it up, so only that conversation is
affected.

**Authorization.**
- An EDIT or DELETE applies only when its target is a message **from the same contact**.
- A REACT applies only when its target is a message in this conversation.
- Anything else is dropped and still acknowledged, so that it is not resent forever.

**Unknown targets.** Messages and events can travel on different streams and arrive out of order. An event whose
target is unknown is kept aside, at most 256 per contact and for 7 days, and applied when its target arrives.

**Talking to a 0.2.0 node.**
- A TEXT goes as CHAT_MSG (t = 10), without its reply.
- A STICKER goes as CHAT_MSG with the sticker's text, for example `[Balu waves]`.
- REACT, EDIT, DELETE and READ are not sent. The application tells its user that the contact's Beluga is too old for them.

The sender chooses the encoding when it sends, from the protocol the stream negotiated, so a stored message is
never tied to a version.

### 5.7 File exchange 0.3.0: resume, and what a file is (`/beluga/filex/0.3.0`, ADR 0020)

Status: in both nodes' decoders and in the vectors. The Go node offers 0.3.0 next to 0.2.0, opens file streams with
0.3.0 first, and resumes broken transfers. The Python node offers and opens 0.3.0 but keeps no partial files. Nearby
(Bluetooth) streams stay on 0.2.0 for now.

0.3.0 keeps §5.3 and §5.4 with three changes:

1. **The offer is FILE_OFFER (0.3)**, type 25: the 0.2.0 fields and four more, all of them hints from the sender.
   `kind` says how the sender means the file: 0 a file, 1 a picture, 2 a voice message, 3 a video. `mime` is the
   sender's media type for it, or empty. `duration_ms` is the length of a voice message or video, 0 if none or not
   known. `thumb` is an optional preview picture. A receiver decides how to show a file from its own reading of the
   bytes, never from `kind` or `mime`; it checks `thumb`'s size before decoding it, decodes it in the platform's image
   code and encodes it again before showing it, and may ignore it. A share owner on a 0.3.0 stream answers SHARE_READ
   with this offer. On a 0.3.0 stream an offer is always type 25, and on a 0.2.0 stream always type 20; the other one
   ends the stream.
2. **Chunk requests go in ascending order and may start at any index.** The receiver requests indices
   `k … ceil(size / chunk_size) − 1` for a `k` of its choosing, each once, at most 8 outstanding. A sender serves any
   index in range, and waits up to 2 minutes for FILE_DONE once it has served the last index (for an empty file, at
   once).
3. **A receiver may resume** (local policy, not wire format). It may keep a partial file for up to **24 hours** after
   the transfer broke, keyed by contact and `file_id`, with the number of chunks from the start that are on disk.
   When the same contact offers the same `file_id`, `size`, `chunk_size` and `blake3` again, the receiver hashes the
   kept chunks and requests only the ones after them. The BLAKE3 check over the whole file at the end is unchanged; if
   it fails, the receiver deletes the partial file, and the next attempt starts from 0. A partial file is also deleted
   when the user declines the offer, when it expires, and when the contact is removed. A sender keeps the same
   `file_id` for a file across attempts (§5.6), so a retry resumes without any new state on the sender.

A node that supports 0.3.0 and talks to a node that has only 0.2.0 sends the 0.2.0 offer: no resume, no hints.

## 6. Rendezvous (DHT, P2)

A node publishes its current addresses for each contact under a key that only that contact can compute, encrypted so
that only that contact can read it. DHT peers see random-looking keys and ciphertext of fixed sizes, and cannot tell
whose record it is or who looks it up. The Go node publishes and fetches records when started with `--dht`. Python has
no DHT (out of scope) and implements the derivation and record codec for the vectors only.

**Pair secret.** Both contacts compute it from their identities, with no extra state:

```
dh          = X25519(x25519_priv(my_seed), x25519_pub(their_pub))     # Ed25519 → X25519 map, as for Noise (§1)
pair_secret = HKDF-SHA256(ikm=dh, salt="", info="beluga/pair" ‖ lo_pub ‖ hi_pub, L=32)
```

`lo_pub`/`hi_pub` are the two Ed25519 public keys in ascending byte order, so both sides get the same value. An
all-zero `dh` is rejected.

**Record keys.** Time is split into epochs of one day, `epoch = floor(unix_seconds / 86400)`. For publisher `P`:

```
okm      = HKDF-SHA256(ikm=pair_secret, salt=epoch_u64be, info="beluga/rdv" ‖ pub_P, L=64)
key_id   = okm[0:32]            # DHT key: "/beluga-rdv/" ‖ key_id (raw bytes)
aead_key = okm[32:64]
```

Including `pub_P` gives each direction of a pair its own record.

**Record value.** `nonce(12) ‖ ChaCha20-Poly1305(aead_key, nonce, padded, ad=key_id)`, where `padded` is
`pad_len:u16be ‖ body_cbor ‖ zero[pad_len]` with the §3 rules, bucket 256 or 1024, and `body_cbor` is
`{0: published uint (Unix seconds), 1: hints array of text}`, with 1–16 hints of at most 256 bytes each (§4 format).
The nonce is random. A record is therefore exactly 284 or 1052 bytes.

- DHT peers validate only the key length (32 bytes after the namespace) and the value length (284 or 1052). They
  cannot check anything else, so a malicious peer can drop or replace records: that blocks a lookup, but cannot
  forge addresses.
- Readers try the current epoch, then the previous one. They reject records that fail to decrypt, have non-canonical
  padding, unknown or missing keys, an empty or oversized hint list, or `published` more than one epoch in the future.
- Publishers republish every 30 minutes and when the epoch changes.

## 7. LAN beacon

Contacts on one network find each other with UDP multicast that nobody else can read. Both nodes send and understand
this format; it replaces the Python prototype's version 0 beacon (public key in the clear) and the Go node's mDNS.

- Group `239.255.66.85`, UDP port `7402` (administratively scoped, RFC 2365), multicast TTL `1`. A node sends on start
  and every 15 s. LAN discovery is on by default.
- Beacon = deterministic CBOR `{0: 1, 1: nonce bytes(16), 2: port uint, 3: transport uint, 4: tags [bytes(8)]}`, at
  most 1024 bytes. `port` is 1–65535: the TCP port to dial. `transport` is `0` for the Python transport profile and
  `1` for libp2p; a node ignores beacons for the other transport (ADR 0004).
- `nonce` is fresh and random for every beacon. For each contact `C`, a sender `S` adds one tag:

```
lan_key = HKDF-SHA256(ikm=pair_secret(S, C), salt="", info="beluga/lan" ‖ pub_S, L=32)    # §6 pair secret
tag     = HMAC-SHA256(lan_key, nonce)[0:8]
```

- The tags are padded with random filler to 8, 16, 32 or 64 entries (the smallest that fits), then sorted in ascending
  byte order; tags are distinct. A node with more than 64 contacts sends several beacons per round, each with its own
  nonce. A node with no contacts still sends one beacon of filler.
- Decoders reject anything else: another version, wrong lengths, a tag count that isn't a bucket, unsorted or repeated
  tags, unknown or missing keys, an unknown transport, a non-canonical encoding.
- A receiver computes, for each of its contacts `C`, the tag `C` would have made for it (`lan_key` with `pub_C`) and
  looks for it in the beacon. A match means contact `C` is at `<sender IP>:<port>`; it tries that address first, for 10
  minutes. Its own beacons never match (their tags use its own public key).

A stranger sees that a Beluga node is on the network, its port, its transport and the size bucket of its contact list,
but nothing that stays the same from one beacon to the next. A forged or replayed beacon can only make a dial fail:
the handshake still checks the contact's key. Golden vectors: `vectors/lan.json`.

## 8. Vectors

| File | Covers |
|------|--------|
| `identity.json` | seed → public key → NodeID → short → file bytes (seed = RFC 8032 test 1) |
| `envelope.json` | envelope fields → CBOR → padded → message bytes, and back |
| `padding.json` | bucket boundaries + invalid inputs that must be rejected |
| `invite.json` | invite fields ↔ URI, and invalid URIs |
| `messages.json` | one valid body per message type (§5, including chat 0.3.0's) → message bytes, and invalid bodies |
| `rendezvous.json` | two seeds → pair secret → per-epoch keys → sealed record, and records that must be rejected (§6) |
| `safety.json` | two public keys → each half → safety number (§1.2), the same from either side |
| `lan.json` | pair secret → each direction's `lan_key` → tag → a whole beacon, and beacons that must be rejected (§7) |
| `py-transport.json` | a whole XX and IK session of the Python transport profile, byte for byte (spec/py-transport.md; Go's Bluetooth channel) |

Vectors are generated by `beluga-py/scripts/gen_vectors.py` and checked in. Both implementations' tests load them.
