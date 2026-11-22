# ADR 0005: Relay service is contacts-only by default

- Status: accepted · 2026-11-14

**Context.** With no dedicated infrastructure (§1.3), relays are volunteer peers using Circuit Relay v2. A relay sees
both peers' IP addresses and their traffic timing (PRIVACY.md, Honest limits).

**Decision.**
- Every Go node is a relay **client**.
- Relay **service** is off by default. When the user enables it, the default scope is `contacts`: the node only accepts
  reservations from peers in its contact list.
- A wider scope, `any`, is a separate, explicit opt-in for users who want to help the network.

**Consequences.** Metadata exposure through a relay stays within your social circle. Two strangers with no shared
contact who are both behind hard NATs may fail to connect. That trade-off is accepted and measured in Chapter 4.
