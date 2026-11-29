# ADR 0017: New installs are encrypted by default, with the key in the system keyring

- Status: accepted · 2026-11-29 · amends ADR 0013

**Context.** The identity file and the store keyed from it (ADR 0013) were encrypted only for people who set a
passphrase. Nobody does that in a chat app, and no app said so, so a stolen laptop showed the identity and the whole
history. Asking for a passphrase on first run would be a question most people can't answer well, and a forgotten one
loses everything.

**Decision.**
- **A new Go install makes a random 32-byte key,** stores it in the system keyring (Secret Service, Keychain, Windows
  Credential Manager), reads it back, and only then writes the identity, encrypted with it (file version 2, unchanged).
  No question, no new concept.
- **No usable keyring** (headless, locked, missing, no answer in 20 s): the node starts unprotected, as before, and
  `node.info` says so (`protection: "none"`, `keyring_available`).
- **The entry belongs to the folder, not to its path.** Its account is a random ID kept in `keyring.id` in the data
  folder: a moved folder keeps its key, a new folder at an old path never uses or overwrites the old one's, and a keyring
  call that hangs past the time limit and completes later writes an entry nothing refers to. (A passphrase of the
  user's own, `--remember-passphrase`, stays under the path and is only used for a folder that is already protected.)
- **An existing install is never changed by itself,** whatever the keyring holds. `identity.protect` (local API, `beluga protect`) does it on
  request, with a keyring key or the user's passphrase. The clear file is replaced by a rename after the encrypted one
  was written, synced and opened again; a crash at any step leaves a file that opens. `keyring.id` is written first, so a protect that was cut off after the
  key was stored is finished at the next start; nothing else makes a start encrypt anything.
- **A missing key is an error, never a new identity.** belugad doesn't start, changes nothing, says what helps and exits
  with 3, so an app can ask for a passphrase or explain the restore. An identity file that is missing next to a store is
  refused as well.
- **A key that Beluga made is never dropped from the keyring** by `--forget-passphrase`: nobody else has it.
- **Backups are independent of the keyring** (recovery code), so they restore on another computer. `node.info`
  `backup_made` lets an app remind people: the keyring is one more thing that can be lost.
- Android already works this way (Keystore). Python reports its state; it stays the comparison subject.

**Consequences.** On a desktop that is powered off or logged out, contacts and messages are unreadable without the
account's login. A program running as the same user can read the keyring as well as the files, so this is not a defence
against malware. Losing the keyring (a new login password set by an administrator, a reinstalled system) loses the data
unless there is a backup. A clear identity file from before `identity.protect` may still be recoverable from the disk.
