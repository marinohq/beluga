# ADR 0006: Bluetooth RFCOMM nearby channel (Python + Go, interoperable)

- Status: accepted · 2026-11-15

**Context.** Users want to message each other with no network at all (as in Briar's local mode). The machines are
GNU/Linux with BlueZ. Python's standard library supports `AF_BLUETOOTH`/`BTPROTO_RFCOMM` sockets, and Go reaches
them through `golang.org/x/sys/unix` (`SockaddrRFCOMM`).

**Decision.**
- Use Bluetooth Classic **RFCOMM** stream sockets, not BLE (BLE is slow and Python has no solid GATT-server library).
- No discovery: invites carry a hint `bt:<MAC>/<channel>`, and the peer dials it directly. Never enter discoverable mode.
- The channel follows `spec/py-transport.md` (Noise XX/IK + framing) in **both** implementations. Go uses
  `x/sys/unix` + `flynn/noise` for this channel only. It is the one path where Python and Go nodes interoperate.
- Listening is off by default and runs only while the user enables "nearby" mode.

**Consequences.**
- Point-to-point only, about 10 m, low throughput: chat and small files. No multi-hop mesh.
- The Bluetooth MAC is a stable identifier. It goes in invites only and is documented in PRIVACY.md.
- Containers can't emulate radios, so tests need two physical machines. Unit tests use socketpairs.
- Planned for week 7 of the 13-week schedule.

**Implemented (2026-11-20).** Both nodes (`--nearby`, `--bt-channel`). Go uses `flynn/noise` v1.1.0, already in the
module graph through go-libp2p, and reproduces Python's transcript vectors byte for byte. `testbed/nearby.sh` runs a Go
and a Python node against each other over the profile on TCP (invite, chat both ways, files both ways). The radio
test on two laptops is still to do.
