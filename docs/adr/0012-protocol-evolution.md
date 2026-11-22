# ADR 0012: Protocol evolution through versioned protocol IDs

- Status: accepted · 2026-11-20

**Context.** The application protocol is strict on purpose: every body must contain exactly the listed keys, and
decoders reject unknown keys and close the stream on an unknown message type (spec §5). That strictness pins one
encoding per message in the vectors and removes a whole class of parser bugs. It also means that any new field
(a display name, a thumbnail, a reply reference) breaks every older peer. The coming work (protocol 0.2: names in the
contact handshake, file accept, address updates; 0.3: replies and reactions) needs a way to change the protocol
without a flag day.

**Decision.**
- **New semantics get a new protocol ID.** A change to any body or flow on `/beluga/<name>/0.1.0` ships as
  `/beluga/<name>/0.2.0`. The envelope (`v = 0`), framing and padding stay the same. Envelope `v` changes only if
  those change.
- **Type numbers are never reused.** A changed body gets a new message type number, and the old number is retired.
  Decoders look bodies up by type, so a node that supports two versions still decodes each body strictly.
- **Strict decoding stays.** Within a protocol version, bodies keep exactly their listed keys. There are no
  "optional, ignore if unknown" fields: an extension is a new version, not a tolerated extra key.
- **Negotiation uses what each transport already has.** Go registers handlers for every supported version and opens
  streams with the newest first (libp2p multistream-select picks the first one both sides support). Python and the
  Bluetooth profile put the protocol ID in the hello, which is bound into the Noise prologue. A responder that doesn't
  support it refuses the handshake, and the dialer retries with the next older version.
- **Support window.** A node supports the current version and the one before it. A version is removed one release
  after its successor ships.
- **Capabilities are protocol IDs.** A node's supported protocols are its capabilities. libp2p identify already lists
  them, and no separate capability message is added.
- **Vectors per version.** `spec/vectors/messages.json` gains one section per version, and old sections stay until the
  version is removed. The atomic-change rule (spec + vectors + both implementations) applies to each version.

**First use (2026-11-20).** Protocol 0.2.0 adds display names to the contact protocol (types 5 and 6 replace 3 and 4),
HINTS on chat streams (type 12), and a 10-minute wait for FILE_ACCEPT. Version 0.1.0 never shipped in a release, so
0.2.0 replaces it outright: no node needs to keep speaking 0.1.0, and the support window starts with 0.2.0.

**Consequences.**
- Two Beluga releases next to each other can always talk. A peer that is two versions behind gets a clear refusal
  (the handshake or multistream fails), which the node reports as "your friend's Beluga is too old" rather than as
  unreachable.
- Python pays one extra round trip when it dials an older peer. Go pays nothing.
- Each new version adds spec text and vectors. That cost is the price of keeping strict decoding.
