# ADR 0014: One account on several devices: move first, then linked devices

- Status: part A accepted · 2026-12-01 · part B proposed · nothing is built yet

**Context.** A Beluga identity is one Ed25519 key. It is the libp2p peer ID, what contacts pin, and half of the safety
number, so an identity means one device. People expect the same account on a phone and a computer. Copying the key to
both doesn't work: two nodes with one peer ID take each other's connections, messages arrive at whichever was reached,
and a stolen device can't be shut out alone. The recovery file (`backup.export`) already carries the identity, contacts
and history, but it can be restored only with `belugad --restore`, and nothing keeps the old device from going on.

No server may hold or pass on any of it (design rules 3 and 7), and nothing here may need new cryptography.

**Decision, part A: move to another device.** One device at a time.

- **Linking.** The device in use shows a QR code, the new one scans it, never the other way round: nobody can be talked
  into scanning a code that links someone else's device. Showing it needs the device's own unlock where there is one
  (screen lock, or the passphrase).
- **The code** is `beluga://link/…`: the old device's public key, its addresses and a one-time secret of 32 random bytes.
  It is valid for two minutes and for one connection. Without a camera it is pasted, which the screen discourages: whoever
  has it can ask for the account.
- **The channel** is a new protocol, `/beluga/link/0.1.0` (ADR 0012), on the connection Beluga already has: the new
  device uses a fresh temporary key, the connection is encrypted and proves that the old device holds the key in the
  code, and the new device proves it has read the code by sending the secret first. It is never relayed through a contact:
  same network, or a direct path, or it fails with words that say so.
- **Both screens show six digits,** derived with HKDF-SHA-256 from the secret and both public keys. The old device waits
  until the person says they are the same. A second connection with the same secret ends the attempt on both sides, so
  someone who photographed the code either comes second, or comes first and is seen, because the new device has no digits.
- **What moves:** the identity, profile, contacts and their verified marks always. History as the person chooses:
  everything, the last 30 days, or nothing. Files that were sent and received stay, unless chosen. The content is the
  backup's, encoded as there, sent in bounded parts with a BLAKE3 hash over all of it. Nothing is written in the clear on
  the new device: it has to be able to protect the key first (ADR 0017, Android Keystore), or it asks for a passphrase.
- **Never two at once.** (1) The new device stores everything, inactive, and says so. (2) The old one records that it has
  moved, closes its node for good, and only then (3) says "go". (4) The new one starts. If it breaks off after step 2,
  neither runs: the old device can send "go" again, or take the account back after the new one confirmed, over the same
  link, that it deleted its copy. Without the new device, taking it back needs a clear warning, since nothing can prove it isn't
  running.
- **Afterwards** the old device shows that the account moved. Contacts need to do nothing: the key, the ID and the safety
  number are the same, and the new addresses reach them as address updates do today.
- **The old device's data is never deleted by itself.** Once the new device has said that it runs, the old one asks:
  "Delete from this computer" or "Keep it here, locked", with nothing chosen beforehand. It names what exists only there
  (history or files that weren't brought along). Without an answer it keeps everything and asks again when it is opened.
- **Pending messages and waiting files.** Pending messages move with the history, and even when it isn't chosen. A waiting
  file moves with its file, or is marked failed: it isn't dropped without a word.

**Decision, part B: linked devices (proposed).** Several at a time.

- **The identity of today becomes the account key.** Contacts go on pinning it, so no ID or safety number changes. The
  device that holds it is the **main device**. Every other device makes an Ed25519 key of its own, which never leaves it.
- **A device list,** signed by the account key: a version number that only grows, and for each device its public key and
  the date it was added. The names of devices are for their owner only: they pass between siblings, never to contacts. Contacts store the highest version they have seen and refuse a lower one. At most five
  devices.
- **Which device is which** travels as a new protocol version on contact streams. A device proves its own key on the
  connection, and the list shows that the account vouches for it.
- **Sending** goes to each device on the contact's list, with the same message ID, and each is acknowledged separately.
  "Delivered" means one of them has it. Devices that were off get it later from the sender, or from a sibling.
- **Siblings** (the devices of one account) pass each other sent messages, deletions here, read marks, verified marks,
  names and contact changes, over the same encrypted connections, directly. Each event carries its author device and that
  device's counter, so every device ends up with the same conversation.
- **Contacts can be added from any device:** an invite carries the account key and the signed list, so it needs no new
  signature. Rendezvous and LAN secrets (ADR 0009) are per pair of devices, since a linked device doesn't hold the account
  key.
- **Removing a device** is a new list without it. Contacts refuse it from the moment they have the list. Until then they
  can't know, and what it already has can't be taken back. The screen says both.
- **Losing the main device** means restoring the account from a recovery file on another device, which becomes the main
  one and signs a new list. Whoever has the lost device and can unlock it still holds the account key: then a new identity
  is the only clean way out. Part B therefore asks for a recovery file before the first link.

**What protocol 0.3 has to keep open** (decided now, because adding it later is another version): every message and event
names its author device, and ordering counters are per device, not per account. Until part B the author is the account
itself.

**Alternatives.**

| Option | Why not |
|--------|---------|
| Copy the key to every device | one peer ID on two nodes; no way to shut one out |
| The phone as a remote control of the desktop | nothing works while the desktop is off; a listener outside the local user that today's local API doesn't have |
| Account key only in a recovery file, every device equal | safest, but adding a device would need the file each time, and people would keep it on the device |
| Sync through a cloud drive | a third party by default; learns when and how much |

**Screens.** Settings > Devices. Part A: "Move to another device" here, "I already use Beluga" on first run there. Part B
adds the list of devices (name, last seen, Remove) and one question after the digits match: "Use Beluga on both" or "Move
here". Beluga says "device" and "account", never "key" or "certificate".

**Consequences.**
- Part A needs no change for contacts and none to the app protocol between them; it adds a protocol between a person's own
  devices, Go only. Python stays the comparison subject: it refuses the link protocol.
- Part B changes what contacts send and store, in both implementations, with vectors. Contacts learn how many devices
  someone has, when one is added, and where each connects from; this goes into `PRIVACY.md` before it ships.
- With every device off, messages wait at their sender as today. A mailbox on a device of one's own (planned, see the
  roadmap) is the answer, and it will be a device on the list.
- The account key is worth more than before. It stays on one device and in the recovery file.

**Open questions.** Whether 30 days is the right middle choice, and how a main device hands its role to another without a
recovery file.
