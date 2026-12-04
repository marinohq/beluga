# Beluga Threat Model

Status: **draft, tracks the code as of 2026-12-02**. Each protection is marked **in place** (implemented and tested)
or **planned** (designed, not built yet). Read this together with [`PRIVACY.md`](../PRIVACY.md), which says the same
things in plain words, and [`standards/security.md`](standards/security.md), which holds the coding rules.

## 1. What Beluga is trying to protect

| Asset | Meaning |
|-------|---------|
| Message and file contents | What you write and send |
| Integrity and authenticity | A message really comes from the contact it claims, unchanged |
| The social graph | Who your contacts are |
| Long-term identity keys | The Ed25519 seed that *is* your identity |
| Activity metadata | When you talk, to whom, and how much |

## 2. What "server-less" means here

Beluga has **no central messaging server, account provider, directory, or telemetry service**, and the project does
not run or ship any default third-party relays or bootstrap peers. That does not mean every connection works without
help from someone else:

- **First contact** needs an out-of-band invite (link or QR code) that carries the inviter's current addresses. If
  none of those addresses is reachable, the invite cannot be used. Planned (ADR 0018): invites also carry a Tor onion
  address, so a first contact works across any router or carrier. Tor is an untrusted transport run by many
  volunteers, not by the project; it carries only traffic that is already end-to-end encrypted.
- **The DHT (P2) needs an entry point.** Beluga seeds it only from peers you already know (contacts and the local
  network), not from public bootstrap lists such as the IPFS ones. The cost: a fresh node with no reachable contact
  cannot join the DHT. If someone deploys Beluga with well-known bootstrap peers, those peers are infrastructure, even
  when they are ordinary volunteers, and they learn which IP addresses join.
- **Relays and hole-punch coordination (P3)** are done by volunteer peers, by default only your contacts (ADR 0005).
  A relay is a third party for that connection and sees its metadata (§4).

## 3. Adversaries and what Beluga does about them

| Adversary | What Beluga protects | What they can still learn or do | Status |
|-----------|----------------------|---------------------------------|--------|
| **Passive network observer** (Wi-Fi, ISP) | Contents and integrity on every connection: Noise (X25519 + ChaCha20-Poly1305) in Python and on Go TCP; TLS 1.3 on Go QUIC, which go-libp2p mandates. App messages are padded to size buckets | Your IP, your peer's IP, timing, and traffic volume. File sizes are visible to within a bucket. That you use Beluga (the Python transport sends a clear `BLG0` hello) | in place |
| **Active network attacker** (MITM) | Peers are authenticated by their Ed25519 keys: by libp2p's peer-ID check in Go; in Python the Noise static key must map to the claimed Ed25519 key. Tampering breaks the handshake | Can block, delay or drop traffic (denial of service) | in place |
| **Malicious relay** | Cannot read or alter contents (end-to-end encryption between the two peers). Go nodes reserve slots only with contacts. Relay service is on by default, for contacts only (`--relay contacts`): a node relays only between two of its own contacts (ACL on reserve and connect), with no data limit; `--relay off` turns it off; `--relay any` serves anyone with libp2p's default limits (2 min, 128 KiB). DCUtR tries to replace a relayed connection with a direct one. Python (ADR 0010): the same contacts-only rule; the relay splices two Noise streams and the end peers' own Noise handshake runs through it; file streams then move to a direct connection by TCP hole punching when the NATs allow it, and the relay only learns that a punch was tried | Both IP addresses, timing, volume, how long the session lasts. It can refuse or cut the circuit | in place (Go and Python) |
| **Tor relays and the onion directory** (planned, ADR 0018) | Contents and identity: traffic on the onion route is the same end-to-end encrypted Noise/TLS session as on any other route, and no single Tor relay sees both ends. The onion route is used only for first contact and when no direct, punched or contact-relayed route works; peers move to a direct connection as soon as one does | That a Tor user is reaching an onion service, timing and volume; a relay can drop the circuit. The onion address is a stable identifier while it is published (shared only in invites and with contacts). Using Tor at all is visible to the local network, and it is blocked in some countries | planned |
| **Malicious DHT participant** | On by default, Go only (`--dht=false` turns it off): a private DHT (`/beluga` protocol prefix, no public bootstrap peers) seeded only from contacts, used only to find a contact whose addresses changed. It stores only rendezvous records: keys blinded per pair, direction and day (`HKDF(pair_secret, epoch)`, pair secret from static X25519 of the two identities), values ChaCha20-Poly1305-encrypted for the contact and padded to two fixed sizes (spec §6). Nodes never look a peer up by ID | That a record exists and when it is published or fetched, plus the querier's or publisher's IP. It can drop or replace records (the lookup fails) but cannot forge addresses. A compromised identity key exposes that identity's past and future rendezvous keys (no forward secrecy) | in place (opt-in, Go) |
| **Device on the same LAN** | Beacons are blinded (spec §7): a fresh nonce and one 8-byte HMAC tag per contact, keyed from the pair secret, padded to 8/16/32/64 tags. Only a contact can tell whose beacon it is, and no field repeats from one beacon to the next. Addresses heard on the LAN are only used for existing contacts; strangers are never dialled. Multicast TTL 1 | That a Beluga node is running at this IP, its port and transport, and the size bucket of its contact list. Anyone who knows your public key **and** is your contact can recognise you (by design). Turn it off with `--lan=false` / `--no-lan` | in place (on by default) |
| **Someone who intercepts an invite** | Invites are one-time and expire (default 24 h) | An invite is a **bearer token**: whoever redeems it first becomes the contact, and can suggest any display name (for example the name of the friend you meant to invite). It also reveals the inviter's addresses. Share invites over a channel you trust, or in person. **Verifying a contact closes this:** both sides see a 60-digit safety number computed from the two public keys (spec §1.2, `beluga verify`), and anyone who used the invite in your friend's place holds a different key, so the numbers differ. It only helps if the two people actually compare. The Balu shown for each contact is no substitute: it comes from the ID, has 56 variants, and anyone can make an ID that gets a given one | in place (verification is up to the user) |
| **Contact browsing your shared folder** | Sharing is off by default and allowed per contact (`share.json`, mode `0600`). Paths are checked on decode (no `..`, no absolute paths), resolved one component at a time without following symbolic links, and Go opens files through `os.Root`; links and special files are hidden (spec §5.4, ADR 0008) | Names, sizes and modification times of everything in the shared folder, and any file in it | in place (opt-in) |
| **Malicious contact** | Nothing about what you send them. Go accepts a public address observed by a single contact (libp2p asks for four observers), because a NATed node may have only one; a contact that lies about it can only make one dial attempt fail. The addresses a contact reports for itself (HINTS on its chat streams in both nodes, libp2p identify in Go) replace its stored ones, so a lying contact can only make itself unreachable. Addresses in invites and from contacts are IP addresses only; names are never looked up, so nobody can make this node ask a DNS server of their choice. Its display name is its own suggestion: it names a contact the user didn't name, and a newer one from its profile (spec §5.5) replaces only a name it suggested, never one the user gave. Its **profile picture** is fetched without a click: at most 64 KiB, JPEG, PNG or WebP by its bytes, at most 512×512 by its header (checked before anything decodes it), and matching the BLAKE3 hash in its PROFILE; nothing else is stored. Your own picture is made on your device from the pixels alone (centre square, 256×256, encoded again), so no location or camera data in the photo leaves it | Everything you send: they can copy, screenshot or forward it, and your name and profile picture. They see your IP on direct connections. They know your addresses, including local and VPN ones (invites, HINTS). They can name private IP addresses as their own, so that this node tries a connection to them (an authenticated handshake that fails); contacts on one network need exactly those addresses, so they are not refused | by design |
| **Contact sending files** | Files above 25 MiB wait for the user to accept them (declined after 10 minutes without an answer). A contact may run at most 2 incoming transfers at once, and all contacts together 8. At most 4 offers of a contact (16 in all) wait for the user, without holding a transfer slot. An offer is put off unless the downloads volume keeps 256 MiB free after it. Offers above the local limit (4 GiB) are declined. The desktop marks offers of programs and of documents with macros, and ignores Accept for 500 ms after the offers move, so a timed offer can't catch a click | The mark goes by the name only, and files of up to 25 MiB show no offer and so no mark. Files up to 25 MiB arrive without asking, so a contact can still fill the downloads folder slowly, one small file at a time. **Pictures are decoded without a click** (inline previews): the desktop serves only JPEG, PNG, GIF and WebP whose bytes match, at most 50 MiB and 40 megapixels (header checked first), never SVG, with `nosniff` and a sandboxed CSP; Android checks the size and pixel count before a bounded, downsampled decode. The system image decoders (WebKitGTK, Android's) are still exposed to contacts' files. **Videos play only on a click:** the desktop page asks for nothing before Play (`preload="none"`, no autoplay) and gets only MP4 or WebM whose bytes match, at most 4 GiB, with `nosniff`; Android plays MP4, 3GP and WebM whose first bytes match with the system player after a tap. Then the system media stack (GStreamer under WebKitGTK, Android's media server) decodes a contact's file | in place |
| **Contact flooding your chat** | Each contact may store 16 MiB of messages at once and 32 KiB/s after that; above it, and when less than 64 MiB of disk space is left, messages are not acknowledged and wait on the sender's side | A contact can still fill the disk slowly (up to about 2.7 GB a day). Removing the contact deletes its messages | in place |
| **Someone holding your unlocked phone, or reading its notifications** | Notifications hold a contact's name or a count, never text or file names. On a locked screen only "New message", if the phone hides sensitive notifications there | Names on the locked screen if the phone shows all notifications (often the default), in the notification list, and in the logs of notification listeners the user installed. The Android app keeps the node, with the identity unlocked in memory, running in the background (like `belugad`); Settings turns that off | in place |
| **Contact receiving your files** | Android re-encodes photos (JPEG, PNG, WebP, HEIC on Android 9+) before sending, which drops EXIF/XMP (location, camera, time), and refuses a photo it can't re-encode | Everything else in a file as it is: metadata in desktop/CLI sends, GIFs, videos and documents, and the file name (camera names carry the date and time; re-encoded photos get a neutral name) | partly in place (Android photos only) |
| **Stranger who knows your address** | Chat and file streams from non-contacts are refused before any app data is read. Contact-protocol attempts from non-contacts share one budget (30 a minute, bursts of 10) in both nodes; Python also drops connections beyond 64 handshakes in progress, and Go relies on libp2p's resource manager for connection limits | Your **public key**, a stable identifier: the handshake shows the responder's key to anyone who connects (Noise XX in libp2p, the TLS certificate on QUIC; Python's XX on the contact protocol), so a node can be recognised across networks. In Go also that it is Beluga (libp2p identify: the agent name `beluga` without version or build, and the protocol list) and its public addresses. Local, VPN (100.64/10, ULA) and virtual-machine addresses are not announced; only contacts get them (invites, HINTS, sealed records). IPv6 addresses built from the network card's MAC address (EUI-64) go to nobody, not even contacts. Handshakes still cost CPU within the limits | partly in place |
| **Stolen device, powered off** | New Go installs encrypt the identity with a random key from the system keyring, without asking, if that keyring is known to keep it across a logout (strict list) and is unlocked (ADR 0017); a passphrase works too, and `identity.protect` covers older installs. Then the identity key is encrypted at rest (identity file v2: Argon2id, ChaCha20-Poly1305), and the Go node's store (contacts, invites, profile, message history) is sealed row by row with a key derived from that identity (ADR 0013). A lost key is an error, never a new identity over the old data | How many contacts, invites and messages there are, their order, and which messages are pending and which file items are sending or waiting (the `pending` column: 1, 2, 3). How many messages were deleted lately (keyed hashes, at most 4096 per contact), and how many received files their sender may not know of (sealed, keyed hashes, at most 64 per contact, 7 days). Received files in the downloads folder. **Without protection (older installs, no keyring on the list, a keyring that was locked at the first start), everything** (the store key comes from the identity, which is then in the clear); `node.info` reports it. After protecting an older install, the clear identity file may still be recoverable from the disk. A program running as the user, or someone with the unlocked login session, can read the keyring. Python keeps contacts, invites and the paths of received files not confirmed yet (`received.json`) in `0600` JSON files | Go: in place (new installs by default) · Python: identity only, with a passphrase |
| **Someone who gets a backup file** | Go only: `beluga backup` seals the identity, profile, contacts and history under a generated recovery code (160 bits, shown once, never stored) with the identity file v2 construction (Argon2id, ChaCha20-Poly1305) under its own version number, so it never opens as an identity file. A wrong code and an altered file fail the same way | The file's size, so roughly how much history it holds. **With the recovery code, everything in it and the ability to act as you.** Keep the code apart from the file | in place (Go) |
| **Compromised or unlocked device** | Nothing | Everything on that device: keys, contacts, received files, and the ability to impersonate you | out of scope |
| **Nearby observer** (Bluetooth range) | Contents and integrity: the same Noise XX/IK handshake and frames as the Python transport, pinned by `spec/vectors/py-transport.json` in both implementations. Nearby mode is off by default; the adapter is never made discoverable, and the address travels only in invites. Chat and file streams from non-contacts are refused during the handshake | Your Bluetooth hardware address and that you are using it, while nearby mode is on; timing and volume | in place (opt-in; radio test on two laptops pending) |
| **Global passive adversary** | Nothing beyond padding | Can correlate traffic timing and volume across the internet | out of scope |

## 4. Cryptographic properties

| Property | Holds? | Notes |
|----------|--------|-------|
| Confidentiality and integrity in transit | Yes | AEAD on every frame |
| Mutual authentication | Yes | Static keys bound to Ed25519 identities |
| Forward secrecy per connection | Yes, for transport data | Each connection runs a fresh handshake with ephemeral X25519 keys, so a later theft of a long-term key does not decrypt recorded sessions. In the Python IK pattern the first handshake message's payload (only the sender's public key) is encrypted without forward secrecy |
| Post-compromise security | **No** | There is no ratchet. Anyone who steals your identity seed can impersonate you until you create a new identity and re-invite your contacts |
| Replay protection | Within a connection; across connections for recorded messages (Go) or recent ones (Python) | Noise nonces within a connection. A resent message (a retry after a lost ACK, or a replay by the contact) is acknowledged but recorded once: Go records each message ID of a contact once, in its store, also across restarts and for messages deleted here (up to a bound); Python remembers the last 4096 IDs per contact while it runs |
| Deniability | Not analysed | Not a design goal yet |
| Metadata hiding | Partial | Sizes are bucketed; IPs and timing are not hidden |
| Identity key at rest | Yes: by default on new Go installs with a trusted keyring (ADR 0017), else with a passphrase | Argon2id (64 MiB, 3 passes, 4 lanes) then ChaCha20-Poly1305, header bound as associated data. A short passphrase is still guessable offline; the cost only slows each guess |
| Local store at rest (Go) | Yes, whenever the identity is | Rows sealed with ChaCha20-Poly1305 under HKDF(identity seed); lookup columns are HMACs. Counts, order and the pending flag are visible (ADR 0013) |

## 5. What Beluga does not guarantee

- **Anonymity.** Your contacts, relays and network observers see your IP address.
- **Resistance to global traffic analysis.** That needs a mixnet or similar, which is out of scope.
- **Protection from compromised devices,** yours or your contact's.
- **Message delivery to an offline contact.** A message that can't go stays pending on the sender's device and goes
  when the contact shows up, but only while the sender's node runs. Nobody holds it for the contact in the meantime;
  that needs a mailbox on a device the contact owns (future work).
- **Post-compromise security** (§4).
- **Availability against a determined attacker.** Anyone on the path can block traffic.
- **Audited security.** This is research software and has not had an independent audit.

## 6. Where each guarantee lives in the code

| Guarantee | Go | Python |
|-----------|----|--------|
| Transport encryption, peer authentication | `internal/p2p` (libp2p Noise on TCP, TLS 1.3 on QUIC) | `crypto/noise.py`, `session/secure.py` |
| Contact-only access | `internal/node` (`guard`) | `node/node.py` (`_authorize`) |
| One-time, expiring invites | `internal/store` (`Redeem`) | `store/store.py` (`redeem`) |
| Identity encrypted at rest | `internal/identity` (`encrypted.go`), `internal/node` (`LoadIdentity`) | `identity/keys.py`, `node/node.py` (`load_identity`) |
| Local store sealed (Go) | `internal/store` (`db.go`), `internal/identity` (`StoreKey`) | n/a (JSON, history in memory) |
| Pending messages (outbox) | `internal/node` (`outbox.go`) | `node/outbox.py` |
| Blinded LAN beacons | `internal/discovery/lan` | `discovery/lan.py` |
| Hole punching (Python) | n/a (libp2p DCUtR) | `nat/punch.py`, `node/node.py` (`_punch`, `_serve_punch`) |
| Padding buckets, strict decoding | `internal/wire` | `wire/` |
| Peer limits: dedupe, transfer slots, stranger budget | `internal/node` (`limits.go`) | `node/limits.py` |
| Contact addresses kept current | `internal/node` (`addrbook.go`), `internal/store` (`UpdateHints`) | `store/store.py` (`remember_hint`) |
| Vectors that pin all of the above | `spec/vectors/` (both), plus the public Noise vectors (Python) | |

Changes that weaken a row in §3 or §4 need an ADR.
