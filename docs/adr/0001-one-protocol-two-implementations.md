# ADR 0001: One application protocol, two implementations

- Status: accepted · 2026-11-14 · amended by ADR 0004 (transports differ)

**Context.** The thesis prototypes in Python and migrates to Go (§1.4). Chapter 4 compares them.

**Decision.** `spec/app-protocol.md` (identity, invites, CBOR messages for chat and filex, padding) is shared and
validated by golden vectors in `spec/vectors/`. Transports are **not** shared: Python uses raw sockets
(`spec/py-transport.md`) and Go uses go-libp2p (ADR 0004).

**Consequences.** App-protocol changes touch spec, vectors and both implementations in one change. Package names stay
parallel where the layers exist in both. A Python node cannot dial a Go node.
