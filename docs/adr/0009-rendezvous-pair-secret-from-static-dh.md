# ADR 0009: Rendezvous pair secret from the two identities (static X25519)

- Status: accepted · 2026-11-20

**Context.** Blinded DHT records (spec §6) need a secret that only the two contacts share. The architecture assumed
the peers would store a random pair secret at first contact, but the contact handshake never sent one, and contacts
made before P2 have none.

**Decision.**
- `pair_secret = HKDF-SHA256(X25519(my_x25519, their_x25519), info = "beluga/pair" ‖ lo_pub ‖ hi_pub)`, using the
  same Ed25519 → X25519 map as the Noise static key (ADR 0003). This is the `ss` step of Noise's KK pattern, not a
  new construction.
- Per day and per direction: `HKDF(pair_secret, salt = epoch, info = "beluga/rdv" ‖ publisher_pub)` → DHT key and
  ChaCha20-Poly1305 key. Values are padded to two fixed sizes.
- The Go node no longer looks contacts up by peer ID. Python implements the codec for the vectors only.

**Consequences.**
- Nothing new is stored or sent, and every existing contact works at once.
- No forward secrecy: whoever steals an identity key can derive all of that identity's rendezvous keys, past and
  future. Such a thief can already impersonate the user, so this adds little, and it is recorded in the threat model.
- DHT peers cannot verify records, so a malicious peer can drop or replace them (the lookup fails); it cannot forge
  addresses, because readers decrypt with the pair key.
- Records reveal when a node publishes and fetches, and the IP doing it.
- The same pair secret keys the blinded LAN beacons (spec §7, 2026-11-20): `lan_key = HKDF(pair_secret, info = "beluga/lan" ‖ sender_pub)`.
