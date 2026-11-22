# ADR 0013: An encrypted SQLite store, keyed from the identity

- Status: accepted · 2026-11-20

**Context.** The Go node kept contacts, pending invites and the profile in JSON files and message history only in
memory. A restart forgot every conversation, and a stolen laptop showed the whole social graph. Messages that wait for
an offline contact (design rule 4, ADR 0011) also need somewhere to wait that survives a restart. The threat model
listed "contacts and invites encrypted at rest" as planned since P1.

**Decision.**
- **One database per node:** `beluga.db` (mode 0600) in the data directory, through `modernc.org/sqlite` (pure Go, no
  cgo, so the distroless image and a later gomobile build keep working). It holds contacts, pending invites, the
  profile and message history, including pending messages. The share settings stay in `share.json`.
- **Every row sealed:** ChaCha20-Poly1305 with a random nonce, the row's table and lookup key as associated data, so
  a row cannot be moved to another place. Lookup columns hold HMAC-SHA256 values, not public keys, message IDs or
  invite secrets. The `secure_delete` pragma overwrites deleted rows.
- **Keyed from the identity:** `store_key = HKDF-SHA256(seed, info "beluga/store/v1")`, then separate HKDF subkeys
  for sealing and for the HMAC lookups. There is one secret to protect, not two: the store is exactly as protected as
  `identity.cbor`. With a passphrase (identity file v2) both are encrypted at rest. Without one, both are readable by
  whoever can read the data directory. A marker row sealed with the key makes a node refuse another identity's
  database.
- **The passphrase can live in the OS keyring** (`github.com/zalando/go-keyring`: Secret Service on Linux, Keychain on
  macOS). `belugad --remember-passphrase` saves it, keyed by the data directory, and later starts read it from there;
  `--forget-passphrase` removes it. Without a keyring the node behaves as before.
- **Migration:** a node that finds `contacts.json`, `invites.json` or `profile.json` moves them into the database
  and deletes the files.
- **Python stays as it is:** JSON files and in-memory history. It is the comparison subject, not the product
  (`docs/architecture.md`), and it implements the same local API, with pending messages kept in memory.

**Consequences.**
- History and pending messages survive restarts, and a powered-off device with a passphrase shows nothing about its
  contacts or messages.
- What the file still shows: how many contacts, invites and messages it holds, their order, and which messages are
  still pending (a clear column, so the outbox can find them without decrypting every row). Recorded in the threat
  model.
- Deleting the JSON files doesn't scrub the disk; data written by older versions may remain recoverable from the
  filesystem.
- Losing the identity seed now also loses the history. `beluga backup` (Go node) covers both: identity, profile,
  contacts and history in one file sealed under a recovery code.
- A stolen seed decrypts the store. A stolen seed already lets the thief impersonate the user, so this adds little.

**Update 2026-11-21: WAL journal.** With SQLite's default rollback journal and `synchronous=FULL`, every commit cost
several fsyncs, and a chat message commits on both sides: the 2026-11-21 benchmark showed the Go node at a median of
6.3 ms per message and a ceiling near 180 messages/s (0.3 ms and over 15 000/s before the store). The store now opens
with `journal_mode=WAL` and `synchronous=NORMAL`: commits append to `beluga.db-wal` without an fsync. A power cut can
lose the last commits but cannot corrupt the database. A lost outgoing message stays pending at its sender, which
resends it, and the receiver deduplicates. Until a checkpoint the WAL can still hold rows that `secure_delete` removed
from the main file; they are sealed like every row, and the `-wal` and `-shm` files get the database's mode (0600).
