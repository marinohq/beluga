# Security & Privacy Standards

Applies to both implementations.

- **No custom crypto.** Only the primitives named in `spec/` (X25519, ChaCha20-Poly1305, BLAKE2s, BLAKE3, HKDF, Argon2id).
- **Randomness:** Go `crypto/rand`; Python `secrets` / `os.urandom`. Never `math/rand` or `random`.
- **Compare secrets in constant time:** Go `subtle.ConstantTimeCompare`; Python `hmac.compare_digest`.
- **Never log** keys, plaintext, pair secrets, invite links, or peer IPs above `debug`. Redact by default.
- **Metadata:** every encrypted frame is padded to a bucket (see `spec/app-protocol.md`). Do not add plaintext fields to headers.
- **Zero telemetry.** No analytics, crash reporting or third-party endpoints. No default relays operated by third parties; Tor is used only as an untrusted transport (ADR 0018).
- **Parsing:** treat every inbound byte as hostile. Enforce length limits before allocating, and fuzz all decoders.
- **Keys at rest** are encrypted (Argon2id → key, ChaCha20-Poly1305; identity file v2, `spec/app-protocol.md` §1.1)
  and stored with file mode `0600` (on Windows, which has no file modes, the files are private through the ACL of
  the user's own data folder, `%LOCALAPPDATA%\Beluga`; tests check modes only on Unix). Never log the passphrase, and report a wrong passphrase and a damaged file as the
  same error.
