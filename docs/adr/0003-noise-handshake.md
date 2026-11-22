# ADR 0003: Noise Protocol Framework for sessions

- Status: accepted · 2026-11-14

**Decision.** Both stacks use Noise with X25519 and ChaCha20-Poly1305 (§2.3.8).
- **Go:** libp2p's Noise security transport.
- **Python:** `Noise_XX_25519_ChaChaPoly_BLAKE2s` for first contact and `Noise_IK_…` for known contacts, as a minimal
  implementation on `cryptography`, validated against the public Noise test vectors.

**Why.** It is formally analysed, and Tox, libp2p and WireGuard converged on it. Never invent a custom handshake.

**Note (2026-11-17).** go-libp2p's QUIC transport always secures connections with its built-in TLS 1.3 handshake, so
Go connections use Noise over TCP and TLS 1.3 over QUIC. Both authenticate the Ed25519 peer key. Python and the
Bluetooth profile use Noise only. See [`../threat-model.md`](../threat-model.md).
