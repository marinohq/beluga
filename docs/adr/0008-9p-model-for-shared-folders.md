# ADR 0008: Model shared folders on 9P operations

- Status: accepted · 2026-11-18

**Context.** filex sends one file at a time (spec §5.3). Users also want to browse what a contact chose to share.
The thesis discusses Plan 9 and 9P (§2.3.3), where every resource is a file tree reached by a few operations. A
complete 9P export (a server, a stream bridge, a kernel or FUSE mount) would take one to two weeks of plumbing that
does not support the research questions.

**Decision.**
- Each contact may expose one **read-only shared folder**. It is browsed with new message types on
  `/beluga/filex/0.1.0`, mirroring 9P: **walk** (resolve a path to a handle), **stat** (name, size, type, mtime),
  **readdir**, and **read** (implemented as the existing FILE_OFFER/CHUNK pull).
- Types 30 and up, with bodies, limits and vectors added to `spec/app-protocol.md` in one atomic change for both
  implementations, as usual.
- Paths are relative to the share root. `..` and absolute paths are rejected, and symlinks are not followed outside
  the root.
- A real `beluga mount` (9P2000 over a Beluga stream, mounted with v9fs or 9pfuse) is future work for Chapter 5.

**Why.** It gives §2.3.3 a concrete purpose at small cost (one to two days on top of filex, weeks 3–4), keeps the
custom protocol small, and leaves a clear path to a real 9P export later.

**Implemented (2026-11-20).** Spec §5.4. Walk and stat are one exchange (SHARE_WALK → SHARE_STAT) and requests
carry paths instead of 9P fids, so the owner keeps no per-stream state. READDIR pages by entry offset, 64 at a time.

**Consequences.** A share reveals file names and sizes to every contact allowed to browse it, so sharing is off by
default and per contact. Writes, locking and change notification are out of scope.
