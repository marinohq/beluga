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
- **Only a keyring known to keep it across a logout** gets a key that nobody else has (strict list, 2026-11-29). The
  Keychain and the Credential Manager count. On Linux: the `login` collection, or else the default one, of GNOME
  Keyring, KWallet or KeePassXC, if it is unlocked already. The `session` collection (memory only), a locked collection,
  another program behind `org.freedesktop.secrets`, no collection, no bus, other Unix systems, or no answer in 20 s: the
  node starts unprotected, as before, and `node.info` says so (`protection: "none"`, `keyring_available: false`).
  `identity.protect` without a passphrase then answers that one is needed. Checking reads properties only: starting
  never makes the keyring ask the user anything on an install that isn't encrypted.
- **The program is identified by what runs, not by its name.** Any program of the user can take a bus name or call
  itself `kwalletd6`. The bus daemon says which process holds the name, and the kernel which file that process runs: it
  has to be a listed executable that belongs to root and that only root can write. GNOME Keyring hides its executable
  from its own user where it has a file capability (Debian, Ubuntu); there the kernel has to treat the process as
  privileged, its command name has to fit, and the same connection has to hold `org.gnome.keyring`.
- **What was checked is what is written to:** the collection's own path (not the default alias, which can move) at the
  connection that was checked (not the bus name, which can change hands), without `Unlock`. An entry that would need a
  prompt or landed elsewhere is taken back. go-keyring's `Set` picks a collection by itself and unlocks it, so it is used
  only for a passphrase the user knows (`--remember-passphrase`). That needs `godbus/dbus` directly (same version as
  before, through go-keyring).
- **An encrypted install opens with its key from any keyring and collection,** on the list or not, locked or not: the
  entry is searched for everywhere, and only a locked one makes the keyring ask. The list decides where a key is put,
  never whether one is read.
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
- **One question, one time limit.** All keyring calls of a start have 20 s together, and after "no" or no answer nothing
  is asked again, so belugad ends with 3 before the app that started it stops waiting (30 s). Told to stop meanwhile, it
  stops, and starts nothing. A key from the keyring is used only if it opens the identity: one that a cut off protect left
  behind doesn't shut out a passphrase that was set and remembered later.
- **A key that Beluga made is never dropped from the keyring** by `--forget-passphrase`: nobody else has it. Nor when
  a folder is protected with a passphrase instead: that removes `keyring.id` only, since a copy of the folder names the
  same entry. The one exception is a key made in the same call, when the identity could not be written.
- **Backups are independent of the keyring** (recovery code), so they restore on another computer. `node.info`
  `backup_made` lets an app remind people: the keyring is one more thing that can be lost.
- Android already works this way (Keystore). Python reports its state; it stays the comparison subject.

**Consequences.** On a desktop that is powered off or logged out, contacts and messages are unreadable without the
account's login. More Linux computers start unprotected than before (a window manager without a keyring, KeePassXC from
an AppImage or Flatpak, a wallet that is locked at that moment); the apps offer "Protect this computer". What can't be
known from outside: whether another program of the same user has taken the keyring's process over, whether the
collection's file is on a disk that lasts (a guest session), whether a KeePassXC database was ever saved, whether KWallet
asks about a new program when an entry is written, and whether the user deletes the keyring later. The backup covers
those. A program running as the same user can read the keyring as well as the files, so this is not a defence
against malware. Losing the keyring (a new login password set by an administrator, a reinstalled system) loses the data
unless there is a backup. A clear identity file from before `identity.protect` may still be recoverable from the disk.
