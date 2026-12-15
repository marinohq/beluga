# Beluga Protocol Spec

- `app-protocol.md`: **shared** by beluga-go and beluga-py. Covers identity, invites, CBOR messages and padding (draft v0).
- `local-api.md`: **shared** local control API (JSON-RPC over a unix socket) between a node and its clients.
- `py-transport.md`: beluga-py only. Covers raw-socket framing and the Noise handshake.
- `vectors/`: golden test vectors (JSON) for the app protocol. Both implementations must pass them.

Go's transport is go-libp2p (ADR 0004). Its app protocols run as streams `/beluga/contact/0.2.0`, `/beluga/chat/0.2.0` and `/beluga/filex/0.2.0` (and the newer versions in app-protocol.md, such as `/beluga/filex/0.3.0`).

Rule: change the spec and vectors first, then both implementations, in the same change.
