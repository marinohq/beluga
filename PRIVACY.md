# Beluga Privacy

Beluga is a research project, built as a university graduation thesis. It has no company behind it, no accounts and no servers.
This page explains, in plain words, what happens to your data. It is not a legal contract.

## The short version

- **We don't collect anything.** No sign-up, no phone number, no email, no analytics, no crash reports.
- **There is no "we" in the middle.** Beluga has no servers. Your device talks to your contacts' devices directly.
- **You own your data.** Messages, files and contacts live on your device, under your control. That is what the thesis
  calls *data sovereignty*.
- **Metadata counts as much as messages.** Who you talk to, when, and how much is treated as private, the same as
  what you say.

## Who can see what

| Party | Can see | Cannot see |
|-------|---------|------------|
| Your contact | Your messages and files, your Beluga key, your name and profile picture, your IP address when you connect directly | Anything you didn't send them, or the location and camera data of the photo your picture was made from |
| A relay peer (one of your contacts, when a direct connection fails or isn't there yet) | That two IP addresses are talking, when, and roughly how much | Message or file contents (end-to-end encrypted), who you are beyond your IP |
| Peers in the lookup network (DHT; on by default in the Go node and the apps, `--dht=false` turns it off) | That an encrypted record exists, when it is stored or fetched, and your IP address. These are your contacts, and nodes reached through them | Your messages, your addresses, whose record it is, or who is being looked for |
| Devices on the same local network | That a Beluga node is running at your IP, its port, and roughly how many contacts you have (8, 16, 32 or 64 or more) | Your Beluga key or any ID that stays the same between announcements, your name, who you talk to, or what you send. Only your contacts recognise your announcements |
| Bluetooth devices in range (only while nearby mode is on) | Your device's Bluetooth address while nearby mode is on | Message contents (encrypted), who you talk to |
| Someone watching the network | That you use encrypted connections, and your traffic timing | Contents. Message sizes are padded so lengths reveal less |
| GitHub (once a day, when the desktop or Android app checks for a newer version; off in Settings; the terminal asks only on `beluga update`) | That someone fetched the public list of Beluga releases, and through which Tor exit (or, when Tor can't reach GitHub, your IP address) | Who you are, your Beluga key, your contacts, which version you run. The request carries no cookie or identifier, and nothing is installed without you |
| GitHub, which hosts Beluga's website (only when you choose to share an invite **as a web address** and your friend opens it) | That someone at your friend's IP address opened the invite page, and when | The invite: it is in the part of the address that browsers keep to themselves, and the page sends it nowhere. Whoever controls the website could change the page, though, so the normal `beluga://` link and the QR code don't involve it |
| The Beluga developer | Nothing | Everything. There is nothing to see |

## How it works, briefly

- **Identity.** Your identity is a key pair generated on your device. There is no username list or phone directory.
- **Adding contacts.** You add people by sharing an invite link or QR code directly (out-of-band). Scanning it in
  person also proves you have the right person.
- **Encryption.** Every connection is encrypted end to end between you and your contact: the Noise protocol (X25519
  and ChaCha20-Poly1305), or TLS 1.3 when the Go version connects over QUIC. Only you and your contact hold the keys.
- **No dedicated infrastructure.** Bootstrapping, connection help and relaying are done by ordinary peers. A node relays for
  its own contacts by default, and for nobody else: it carries their encrypted traffic to each other and sees their IP
  addresses and timing (`--relay off` turns it off, `--relay any` serves strangers too). Your own traffic may go through a
  contact's node in the same way.
- **Nearby mode (Bluetooth).** With no internet, two contacts in range (about 10 m) can still chat over Bluetooth.
  Your Bluetooth address is only shared inside invites, and Beluga never makes your device discoverable.
- **Offline messages** (planned). Messages for you while you're offline are held, encrypted, only by contacts you
  choose. Nobody else stores them.

## What stays on your device

- Your keys, contacts, message history and received files. For each contact, Beluga keeps the network addresses
  it last reached them at, so it can find them again after they move.
- Your identity key, contacts, invites and message history are **encrypted on disk in a new install**, with a random key
  that Beluga keeps in your system keyring (Android: the Keystore). You can use your own passphrase instead
  (`BELUGA_PASSPHRASE`, `--passphrase-file`). Beluga puts that key only into a keyring that is known to keep it after you
  log out and that is unlocked at that moment (on Linux: GNOME Keyring, KWallet or KeePassXC, installed by the system).
  **An install from before, or a computer without such a keyring, is not encrypted** until you protect it (`beluga
  protect`): anyone who can read the data folder can read it and act as you.
  A key that is lost with the keyring can't be recovered: make a backup. A program running under your account can read
  the keyring too. (This is the Go node; the Python prototype encrypts only the identity, with a passphrase, and keeps
  history in memory.)
- Even encrypted, the store shows how many contacts and messages you have and which messages and files are still
  waiting.
- If a connection breaks just as a file arrives, Beluga remembers that file for up to 7 days (who sent it, where it was
  saved, and a fingerprint), so that the sender's next try doesn't make a second copy. The Go node keeps this encrypted
  with the rest; the Python prototype in a file in its data folder that only your account can read. It goes when the
  sender confirms, or with the contact.
- **Files you send or receive are part of the conversation history:** their names, sizes and where they are on this
  device are kept (encrypted, like messages). The files themselves sit in the downloads folder (received) or where
  they were (sent) and are **not** encrypted by Beluga. Removing a contact deletes the conversation but leaves those
  files where they are. The Android app keeps its own copy of each file you send, for previews and sending it again,
  and deletes those copies when you remove the contact; it keeps received files in its own storage, where other apps
  can't read them (files received by earlier versions on Android 8–10 stay where other apps with storage access can).
- **Photos and videos lose their hidden details before they go** (where and when they were taken, the camera):
  the Android app re-encodes photos and blanks the metadata of MP4 videos, and refuses to send a photo it can't
  re-encode (HEIC needs Android 9 or later). The desktop app sends a cleaned copy of JPEG, PNG and WebP photos and of
  MP4 and MOV videos, without decoding them again, so nothing is lost; it keeps a photo's orientation and colour
  profile, and refuses to send one that looks damaged. It keeps those copies in the node's data folder and deletes
  them when you remove the contact. Other files go as they are (GIFs, HEIC photos from the desktop, documents),
  and so does the command line (`beluga send`). A file's name (camera names often contain the date and time) goes
  with it; photos the Android app re-encodes get a neutral name.
- **Pictures from contacts are shown in the chat by themselves** (up to 25 MiB arrive without asking), so your
  device decodes them. Beluga checks the file's real type and size first and never displays SVG.
- **The Android app keeps running when you close its window** (you can turn that off), so that messages arrive: nobody else
  can wake your phone for you. Its notifications say who wrote, never what. A locked screen shows the name too,
  unless your phone is set to hide sensitive notifications there: then it shows only "New message". The system shows and
  may log notifications like any app's. You can reply from one, or mark it as read (which sends a read receipt if you
  turned those on); a reply typed there passes through the phone's notification system, which can show it for a moment
  while it is sent. From Android 12 a locked phone has to be unlocked for either. Starting with the phone is off until
  you turn it on.
- You can delete a message on your device. The other side keeps its copy, and a file on disk stays. Beluga remembers only
  a keyed hash of the deleted message's ID, so that a resent copy doesn't come back. Which messages you have seen is kept
  on your device for the unread counts; nobody is told. On the desktop and on Android a message counts as seen only while
  its conversation is on screen. Searching opens your encrypted messages in memory and writes
  nothing.
- Message history is kept until you delete it or the data folder. Messages to a friend who is offline wait on your device
  and go when they come back, as long as your node is running.
- A **shared folder** is off until you set one and allow a contact. Allowed contacts see the names, sizes and dates
  of everything in it and can download any file in it.
- A **backup** exists only if you make one (`beluga backup FILE`, Go node). It is encrypted with a recovery code
  that is shown once; anyone with both the file and the code can read it and act as you.
- **Notifications** from the desktop app and the terminal app name the contact ("New message from Alice") but never
  show the message text, because notifications can appear on a locked screen. The terminal app can show the text if
  you turn that on. The desktop app shows a file offer without the file's name.
- **To delete everything, delete Beluga's data folder** and any backups you made. No other copy exists. Your contacts keep the messages
  you already sent them, the same as any conversation.

## Honest limits

Beluga reduces what others can learn about you. It does not make you invisible.

- A **direct connection** shows your IP address to your contact. A **relay** sees both IP addresses and the timing.
- A **Bluetooth address** is a fixed hardware ID. Anyone in radio range can see it while nearby mode is on, so turn
  nearby mode off when you don't need it (the desktop app's Settings has a switch; it stays as you left it).
- A **global observer** who can watch large parts of the internet at once may still match traffic patterns. Defending
  against that needs a mixnet, which is outside this project's scope.
- If **your device or your contact's device is compromised**, messages on it are exposed. Encryption protects data in
  transit and at rest, not an unlocked, infected device.
- An **invite link works for whoever uses it first.** Send it over a channel you trust, or show the QR code in person.
  It also contains your current network addresses. To be sure a contact is really your friend, compare your
  **safety number** with them in person or on a call (`beluga verify`); it differs if someone else used the invite.
  A web address also stays in the browser history of whoever opened it, and works until it is used or expires.
- If a contact is **offline**, your message waits on your device and goes when they come back. Nobody else holds it
  for them, so if you both are rarely online at the same time, it can wait a long time.
- Beluga is **research software** and has not had an independent security audit. Don't rely on it where your safety
  depends on it.

The full list of adversaries and guarantees is in the [threat model](docs/threat-model.md).

## Changes

If this page changes, the change will be visible in the project history. There are no hidden versions.

## Questions

Open an issue in the project repository.
