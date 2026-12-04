# ADR 0011: Beluga design rules

- Status: accepted · 2026-11-20 · rule 7 amended by ADR 0018 (Tor as an untrusted transport)

**Context.** Beluga has no servers, no phone numbers and no accounts, so the usual answers to "how does a message
get there" and "who is this person" are not available. Every option that exposes networking to the user (LAN
beacons, relay scope, NAT flags) is a decision a non-technical person cannot make well. Signal's development
ideology (more options is not the answer, the user doesn't know what a key is) and the research in
the comparison with other messengers both point the same way. These rules guide every later decision.

**Decision.** Beluga follows eight rules:

1. **Fix the leak, don't add a switch.** If a feature needs a privacy flag, make it safe and turn it on, or leave it
   out. Precedent: blinded rendezvous made the DHT safe (ADR 0009). LAN beacons are next.
2. **Names, not keys.** People are the names you gave them and the invites you exchanged. Keys appear only when
   verifying a contact.
3. **Your friends are the infrastructure.** Relays, rendezvous and address reflection are all done by contacts. The
   interface says "your friends help you connect", never "relay scope".
4. **Waiting is normal.** Friends are often offline. A message that can't go yet is pending, not an error.
5. **Clocks are hints.** Nothing new may need clocks to agree. Existing uses tolerate drift (invite expiry, the ±1 day
   rendezvous window).
6. **Evaluation knobs stay hidden.** `--nearby-tcp`, `--behind-nat` and `--holepunch` belong in the testbed docs,
   not the user guide.
7. **Your own devices before anyone else's.** When reliability needs an always-on helper, it is a device the user
   owns (a mailbox, a relay), then a friend's. Never a server that the project or a third party runs.
8. **Every wire change is versioned.** New semantics get a new protocol ID and new vectors. Decoding stays strict
   within a version (ADR 0012).

**Not taken from Signal:** "no ACKs" (Beluga's CHAT_ACK confirms delivery over a direct connection with no server in
between), phone numbers as identity (invites keep the social graph out of any directory), and its contribution
process.

**Consequences.**
- A new flag needs a reason that survives rule 1. Most user-facing options are expected to disappear (the defaults
  pass): `--dht` and `--relay contacts` turn on, and NAT detection becomes automatic.
- Rule 7 decides how offline delivery and mobile wake-up are solved (an own-device mailbox, not a push server).
- Changes that break a rule need an ADR that says why.
