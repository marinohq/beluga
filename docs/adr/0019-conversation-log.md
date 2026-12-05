# ADR 0019: The conversation log (chat 0.3.0)

- Status: accepted · 2026-12-04

**Context.** People expect to reply to a message, react to it, fix a typo, take a message back, and know whether it
was read. Each of these changes the same thing: what a conversation is. Until now it was a list of texts, each
delivered once. Under ADR 0012 each change to the chat protocol costs a new version, its spec text, its vectors and
a support window.

The partition test (`testbed/partition.sh`, E15) showed what arrival order gives after a network cut. Each sender's
order is kept: the outbox sends oldest first on one stream. How two people's messages were interleaved is lost:
each side sees a block of its own messages, then a block of the other's. Edits and deletes made on both sides
during a cut need an order that does not depend on when the network came back.

**Decision.**
- **One version for all of it:** `/beluga/chat/0.3.0` with TEXT, REACT, EDIT, DELETE, READ and STICKER (types
  13–18, spec §5.5). Shipping them one by one would mean four versions in a few weeks. Profiles have their own
  protocol, and typing indicators stay out because they aren't stored. Voice-note metadata describes a file, so it
  belongs to the file protocol.
- **A Lamport counter per conversation** in every message and event. It gives edits, reactions and receipts an order
  that both sides agree on after a partition, at a cost of a few bytes. Display order stays arrival order: what a
  person saw first stays where they saw it.
- **Only your own.** EDIT and DELETE apply only to the sender's own messages, and a REACT replaces the sender's
  own earlier one. Two people never change the same thing, so the protocol needs no merge rules beyond "the higher
  counter wins".
- **Delete is a request.** The other side's software carries it out. A changed client can keep the text, and
  applications say so, as PRIVACY.md does for everything else it cannot promise.
- **Edits keep only the latest text** and an "edited" mark. This means less old plaintext kept on either device.
  The cost is that nobody can see what was changed.
- **Read receipts are off by default, and reciprocal.** When you read a message is metadata about you. A node sends
  READ only while its user has turned receipts on, and shows the contact's READ only while they are on. Receipts
  therefore only work between two people who both chose them, and nobody configures anything to keep their privacy.
- **Stickers carry no picture.** A sticker is a pack and an index into art that every node ships. Nothing new is
  parsed from the network, and a sticker costs a few bytes.
- **The Python node does not get the onion route** (ADR 0018). pip cannot ship a Tor binary, and asking people to
  install Tor would be setup. Python stays the reference for the protocol, not a product (ADR 0004).

**Consequences.**
- A 0.3.0 node talking to a 0.2.0 node sends texts and stickers as plain CHAT_MSG and drops the rest. The
  application says the contact's Beluga is too old for that.
- Events can arrive before the message they point at, because sends run on parallel streams. Receivers keep a small
  bounded set of waiting events (256 per contact, 7 days).
- The store needs an apply step for events, and backups need to carry the new fields.
