# ADR 0010: Python gets past NATs with a contact relay, not STUN and UDP punching

- Status: accepted · 2026-11-20

**Context.** ADR 0004 and the plan gave the Python prototype STUN mapping discovery and UDP hole punching. Two things
stand in the way. STUN needs a server, and Beluga runs no infrastructure and uses no third-party servers by default
(§1.3). And the prototype's transport is TCP with one connection per stream: punching UDP would need a reliability and
congestion layer on top before any app protocol could use it.

**Decision.**
- Python implements the contacts-only relay of ADR 0005 itself (spec/py-transport.md, "Contact relay"). A node behind
  a NAT (`--behind-nat`) keeps an attach stream to up to two contacts that relay (`--relay contacts`); a dialer asks
  the relay to connect it, the target opens a second stream, and the relay splices them. The end peers run their own
  Noise handshake through the splice, so the relay forwards only ciphertext.
- The relay tells the attached node the address it sees. That is STUN's address reflection, done by a contact.
- Dialing races the hints with a 0.5 s stagger (direct first, relayed last), so an address the NAT silently drops no
  longer costs a 10 s timeout.
- Hole punching for Python (TCP simultaneous open, signalled over the relayed stream) and UDP are future work
  (Chapter 5).

**Update 2026-11-20: TCP hole punching built** (spec/py-transport.md, "Hole punching"). Nodes dial their attach
stream from the listen port (`SO_REUSEPORT`), so the observed address is the listen port's NAT mapping; over a relayed
`/beluga/punch/0.1.0` stream the peers swap those addresses, the dialer times the round trip, and both connect from
their listen ports at once. The prototype has one TCP connection per stream and no multiplexer, so only **file
streams** are moved onto a punched connection (each file punches anew); chat stays relayed, where a punch would cost
more than it saves. UDP remains future work. `--no-holepunch` (testbed) keeps a node relay-only.

**Consequences.** Both implementations reach a node behind a NAT through a contact (`testbed/p3.sh`). Go may move the
whole session to a direct connection with DCUtR; Python moves file streams only, which Chapter 4 measures as
`py-punch` next to the relay-only `py-relay`. The relay sees both IP addresses and the timing, as in Go.
