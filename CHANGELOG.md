# Changelog

All notable changes to Beluga are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/) once the first release is tagged.

## [Unreleased]

### Added

- **A big file picks up where it stopped.** When a transfer breaks off (a phone loses its network, a laptop sleeps),
  the receiving Go node keeps what arrived for a day and asks only for the rest next time, after checking the part it
  kept. The whole file is still checked against its BLAKE3 hash at the end; a file that fails starts over. Python
  nodes send to it but don't resume yet. Files go over a new protocol, `/beluga/filex/0.3.0`; older nodes still get
  files over 0.2.0 (ADR 0020).
- **An offer says what a file is: a file, a picture, a video or a voice message**, with its media type and, for voice
  and video, its length. The local API's `file.send` takes `kind` and `duration_ms`, and file items show `kind`. No
  app records voice messages yet.

- **Click a desktop notification and its conversation opens.** The window comes to the front, whether the notification
  was about a message or about a file that waits for your answer.
- **Links in messages open in your browser** (desktop). Web addresses are underlined and open with a click or Enter,
  never inside Beluga. Nothing is loaded before that: no previews. When an address is written so that it looks like
  another site, the real one is shown beside it.

- **Links open without trackers** (desktop). Known tracking parameters, such as `utm_source` and `fbclid`, are taken off
  a link when you open it from a message. The message itself stays as it was written.

- **Beluga fits narrow windows and large text** (desktop). The window shows your contacts, with their names, or one
  conversation with a way back that counts what is unread elsewhere. What you were writing is kept. Buttons are larger
  on touch screens.

- **Beluga says why messages wait** (desktop), in one line above the message field: your contact is offline, they are
  online but it didn't get through yet, or Beluga itself has to be restarted. Each message has a small mark for
  waiting, delivered and read.

### Changed

- **A node protected with a passphrase uses about 130 MiB less memory.** Unlocking needs 64 MiB for a moment
  (Argon2id), and the Go node kept it for minutes afterwards: 158 MiB at rest instead of 31 MiB. It now gives it back
  right after unlocking. `testbed/mem.sh` measures a Go and a Python node at rest, with a contact, after 1000
  messages and after a 256 MiB file.

- **Built with Go 1.27.5** everywhere: the node, the apps, the phone core, the release images and the dev container
  (was 1.26.12). Building from source now needs Go 1.27.5 or newer.

- **On a Mac, Beluga is one app.** The macOS download is now Beluga.app, with the node inside it, to drag to
  Applications, instead of a folder of four programs. The terminal app and the command line are in the separate
  `beluga-…-darwin` download for whoever wants them.

- **New first-run screens** (desktop): Balu in his sea beside your first two steps, from phone-sized windows up.

- **The contact list shows the newest unread message** under the name (desktop), and your own picture beside yours.

- **A calmer look** (desktop): answers show what they answer inside their bubble, choices in Settings are buttons,
  dialogs stand out from the page, and a conversation keeps a readable width in a wide window.

### Security

- **Go 1.26.12 and pion/dtls 3.1.14** in every module, the dev container and the release image: closes nine known
  vulnerabilities in code the node calls. Three are in the standard library's `net/http`; six are in the DTLS library
  that go-libp2p's WebRTC transport uses, two of them a way around client authentication. Two accepted findings are
  left, listed with the reason in `beluga-go/vulncheck.sh`.

- **Every release file can be checked, and says what it is made of.** `SHA256SUMS` is signed with cosign
  (`SHA256SUMS.sigstore.json`), and each file has an SPDX SBOM beside it, plus one for the source's locked
  dependencies. How to check a download: `SECURITY.md`.

### Fixed

- **The onion route no longer gives up when Tor is slow to start** (Go node). If Tor's control-port file existed
  before Tor had written its address into it, Beluga tried to connect to an empty address and went without the onion
  route; it now waits for the address.

- **A node that stopped frees its data folder at once.** Its lock could stay taken for a moment when the same
  program had just started another one (tor, for example), so a quick restart was told "another Beluga node is already
  running". The lock is now released before the file closes.

- **A contact added by invite no longer ends up on one side only** (Go node: daemon, desktop, TUI, Android). When the
  inviter's answer was lost on the way (a network change, a closed app, a broken Tor circuit), the inviter had
  already stored the contact and used up the invite, so the retry was refused as "used or expired": the inviter saw
  the contact, the invitee didn't, and only a new invite fixed it. The inviter now remembers who used an invite
  until it expires and answers that same Beluga again; anyone else is still turned down.
- **Invites made on a Mac work for friends on the same Wi-Fi again.** A Mac keeps several IPv6 addresses at once, and
  they filled the short invite and the QR code, leaving out the local address; a friend whose router drops incoming
  IPv6 could not connect. Short invites now keep the best address of each kind first.
- **Android updates install over each other.** Release APKs carry a higher version number for Android, so a new
  release always installs over the one before, keeping your identity and chats.

- **The menu of a message is no longer cut off** in a narrow window or under the last message (desktop).

- **The safety number stays readable in a narrow window** (desktop): its groups of five digits no longer break in two.

- **Screen readers get a conversation as a list of messages again** (desktop), and the contacts have a heading in narrow
  windows. An automatic accessibility check (axe) now covers every main screen in both themes.

## [0.1.0-alpha.7] - 2026-12-05

### Added

- **Beluga tells you when a new version is out, and what changed in it.** The desktop and Android apps check once
  a day (off in Settings) and show a notice with the release notes and a button to get it; nothing is installed
  without you. In a terminal: `beluga update`. The check reads GitHub's public list of releases, through Tor when it
  can, and sends nothing about you.

### Fixed

- **Your onion address recovers by itself.** After a phone changes networks, or its carrier quietly drops an idle
  connection, Tor could keep the address published while nobody got through, until the app restarted. Tor now
  rebuilds its connections when the network changes, keeps them alive with a small keepalive every minute, and
  Beluga checks every few minutes that it can reach its own address. When it can't, Beluga publishes the address
  again (it stays the same) and, if that doesn't help, starts Tor over.
- **A friend can reach you through Tor.** Your onion address answered under a throwaway key that libp2p makes for
  its address checks, so everyone who came in through Tor turned the connection down. That is the only way to reach
  a phone on mobile data. Desktop and Android.

### Changed

- **When a friend can't be reached through Tor, Beluga says why**: their Beluga isn't online, it's online but not
  answering, the invite's address is broken, or a different Beluga answered. Before, every case read "tor could not
  reach it".

## [0.1.0-alpha.6] - 2026-12-05

### Fixed

- **Adding a friend on another network works through Tor.** The first connection to a friend's onion service often
  takes longer than the 15 seconds libp2p gave it, so it was cut off and the friend was "unreachable". Tor now gets
  the time it needs.
- **Phone invites carry the phone's real addresses** (Wi-Fi and IPv6), not only loopback: Android 11 and later
  refuse the call libp2p uses to list them, so the app now asks Android and tells the node.

### Changed

- **Adding a friend whose Beluga doesn't answer is no longer an error.** The app says it keeps trying, shows them as
  waiting in the contact list, and adds them by itself once they answer, until the invite expires (desktop and
  Android; Go node). A waiting invite can be stopped. On phones, Tor runs while one waits.

## [0.1.0-alpha.5] - 2026-12-05

The v0.1.0-alpha.4 release run failed (the Windows installer) and published nothing; this version carries everything
listed under 0.1.0-alpha.4 and 0.1.0-alpha.3.

### Fixed

- **The Windows installer builds,** with Tor inside it.

## [0.1.0-alpha.4] - 2026-12-05

The v0.1.0-alpha.3 release run failed (the Linux AppImage) and published nothing; this version carries everything
listed under 0.1.0-alpha.3.

### Fixed

- **The Linux AppImage builds again** with Tor inside it.

## [0.1.0-alpha.3] - 2026-12-05

### Added

- **`beluga call METHOD [PARAMS]`:** both command-line tools call any local API method with a JSON object and print the
  JSON answer, for scripts and for methods that have no command of their own.
- **The conversation log, protocol 0.3 (first part):** replies, reactions, edits, deletes, read receipts and stickers
  have their message types, limits and test vectors, and both nodes decode them. Read receipts are off by default and
  work only between two people who both turn them on (ADR 0019).
- **Replies, reactions, edits, delete for both, stickers and read receipts in the Go node:** the node speaks chat 0.3
  and still talks to older nodes. They get a reply as a plain message and a sticker as `[sticker]`, and the app hears
  when a reaction, edit or delete couldn't go to them. Every change is kept and sent again until the contact has it,
  like a message, and backups carry them. New local API methods: `chat.react`, `chat.edit`, `receipts.get` and
  `receipts.set`, plus `reply_to` and `sticker` for `chat.send` and `for: "both"` for `chat.delete`.
- **Replies, reactions, edits and deletes on Android:** a long press on a message opens its menu: react, reply, edit,
  delete for both or only on this phone. Replies quote what they answer, edited messages say so, and Settings has a
  read receipts switch (off). Stickers show as a placeholder until the sticker art is in.
- **Replies, reactions, edits and deletes in the desktop app:** each message has a menu to reply, react, edit or delete
  it for both of you; replies quote what they answer, edited messages say so, and Settings has a read receipts switch
  (off). Stickers show as a placeholder until the sticker art is in.
  work only between two people who both turn them on (ADR 0019). The nodes don't offer the new version yet.
- **The Python node speaks chat 0.3:** it sends replies and stickers, and reactions, edits, deletes for both and read
  receipts, over the local API (`chat.react`, `chat.edit`, `chat.delete` with `for: "both"`, `receipts.get`,
  `receipts.set`). A contact that only knows 0.2 still gets the messages: a reply without its quote, a sticker as
  "[sticker]"; the events can't reach it, and clients hear `chat.too_old`.
- **Photos and videos from the desktop app lose their hidden details:** JPEG, PNG and WebP photos and MP4 and MOV
  videos go out as a copy without their location, camera and times (EXIF, XMP, IPTC, comments, metadata boxes). The
  picture and the sound are copied as they are, never decoded again, so nothing is lost; photos keep their
  orientation. A photo that looks damaged isn't sent. The copies live in the node's data folder and go when you
  remove the contact.
- **Reach a contact on any network (Go):** when the tor program ships next to it, a node publishes a Tor onion service
  and puts its address in invites and HINTS. A contact behind any router or carrier can then reach it, with nothing to
  set up. Tor is tried last, after the direct and relayed routes, and two contacts that meet over Tor move to a direct
  connection as soon as one works. `--onion=false` turns it off.
- **Tor comes with the apps:** the release archives, the desktop packages and the Android app carry the Tor Project's
  tor program for the onion route, downloaded at build time and checked against a SHA-256 pinned in the repo
  (`beluga-go/tor/`), so nobody installs anything. Windows on ARM gets none: Tor doesn't build for it.
- **Tor sleeps on phones when it isn't needed:** the Android app runs tor only while an invite is live or nothing else
  reaches the phone (no public address, no contact's relay), and stops it ten minutes after that. Making an invite wakes
  it and waits for it, a few seconds, so the invite always holds the onion address. Desktops and servers keep it running.
- **Videos in the chat:** MP4 and WebM videos play in the conversation, in the desktop app and on Android, like pictures
  show there. Nothing plays or loads by itself: a video starts when you press play. On Android a video you send goes
  without the place and time it was recorded.
- **Profile pictures:** choose one of the drawn Balus or a photo of your own as your picture. Contacts see it, and your new
  name when you change it, the next time they connect; a name you gave a contact stays yours. A photo becomes a small
  256×256 picture on your device first, so its location and camera data never leave it. The Python node passes on
  pictures and drawn Balus, but makes none from photos. (Local API: `profile.picture`, `picture.get`, `contact.updated`.)
- **Choose your picture on Android:** Settings offers the eight Balus in seven colours and **Use a photo** (the system
  photo picker, no permission); contacts' own pictures and Balus show in the list and the chat.
- **Choose your picture in the desktop app:** **Settings > You** offers the eight Balus in seven colours and **Use a
  photo…**; contacts' own pictures and Balus show in the list and the conversation, and change as soon as they do.
- **A Windows installer that asks nothing later:** it adds one Windows Firewall rule for Beluga only, so contacts on
  other networks can reach you without a firewall question on first start.
- **Hole punching over IPv6 (Python):** a Python node offers its public IPv6 address first when it punches through to
  a contact, and dials it from its IPv6 listener, so two contacts with IPv6 connect directly more often.
- **The Python node reaches IPv6 too:** it listens on every IPv6 address as well as every IPv4 one, and its invites carry
  its public IPv6 address, so a phone on mobile data can reach it without a relay. Addresses made from the device's
  hardware address are never announced.
- **Contacts reach you over IPv6:** the Go node listens on IPv6 as well as IPv4, and invites list a public IPv6 address
  right after a public IPv4 one. Phones on mobile data and many homes have a public IPv6 address but no public IPv4
  one, so more people on different networks connect directly, with nothing to set up.

### Changed

- **The website's light theme reaches the bottom:** below the waterline the home page is now sunlit water with dark text
  in the light theme, instead of the deep night sea in both themes. The dark theme is unchanged.
- **Balu's calf on the website stays out of the way:** it starts where it rests and, when you scroll, stays in the middle
  of the window instead of swimming down from the top edge, under the browser's bar.
- **The website says what comes after the download:** a small card under the button, with the install step for your
  system (the command on Linux) and a link to the guide. It can be closed.
- **The Android app is a fifth of the download:** about 19 MB instead of 106 MB. Releases now carry one APK per
  processor (`-arm64` for nearly every phone, `-arm` for older 32-bit ones) with a compressed Go core without debug
  symbols. The website offers the 64-bit one and lets you pick the other.
- **The desktop app is one program:** the node runs from the app's own file, so there is no `belugad` to install or
  start beside it. On Windows a release is a single `.exe`, or an installer.

### Fixed

- **The website's fish, calf and bar:** scrolling back up turned the school of fish out of view instead of round (all
  but one fish vanished); Balu's calf was dragged along flat by the window and now swims after it; and the bar at the
  top is solid, so the page no longer shows through it while it scrolls.
- **Messages written during a network cut go soon after it ends:** each message sent while a contact couldn't be reached
  counted as a failed retry, so a few dozen of them pushed the next try out to 15 minutes. Only the outbox's own retries
  back off now, and when a node's own addresses change (its network comes back, or it joins another) every contact
  with waiting messages is tried again at once. Both nodes; found with the new partition test (`testbed/partition.sh`).
- **Selected text on the website is readable:** the highlight now sets the text colour too. Before, grey words and links
  nearly disappeared into it, and in the light theme the dark sections got a pale highlight under white text.

### Security

- **IPv6 addresses built from the network card's hardware address are never shared:** they would name the device on
  every network it joins. Invites and announcements use the system's private IPv6 addresses instead.

## [0.1.0-alpha.2] - 2026-12-02

### Added

- **An Android app to download:** releases now carry a signed APK, and the website's download box offers it to Android
  phones, like the desktop files to computers.

### Changed

- **The website's bar is quieter:** only the section being read has a line under it, a short blue wave, instead of a grey
  wave under every link.
- **The website is calmer on phones:** each step of "Follow one message down" has its own small Balu instead of one pinned
  over the words, the depth meter is gone from small screens, and the calf is smaller and keeps to the edge.

### Fixed

- **Hole punching in the Python node on macOS:** a contact that refused to relay left the two nodes' ports blocked for
  about half a minute, so a punch between them failed. A refused connection is now reset.

## [0.1.0-alpha.1] - 2026-12-02

### Added

- **A new bar on the website:** it marks the section being read, shows how far down the page is, makes room while reading,
  and brings the download along; on small screens a dock keeps the sections within reach. The roadmap line now ends at the
  last finished step.
- **A download button on the website** that guesses the visitor's system, with the Linux packages to choose from. It reads the
  newest release when the site is built, so a visitor's browser asks nobody else; a release rebuilds the site.
- **Linux packages of the desktop app**: deb, rpm, Arch and AppImage, with the node and the command line in them, a menu
  entry and icons; and a guide to the app with pictures in the docs.
- **Balu's calf on the website** swims after the cursor, or after you as you scroll on a phone; off under reduced motion.
- **A Balu for each contact** (desktop and Android): one of eight poses on one of seven colours, from the contact's short
  ID, so it stays after a rename and is the same in both apps. Offline is paler with a hollow dot, beside the same words
  as before. It is not proof of identity, and the verification screen doesn't show it.
- **An app icon** (desktop and Android): Balu and his signal, drawn from our own emote, in place of the framework's
  placeholder; also in notifications on Linux.
- **One notification per contact on the desktop**, counting what arrived since you last read it ("3 new messages from
  Bob") and changing at most every two seconds, instead of one per message.
- **A picture on the desktop's locked screen**: Balu under water guarding the lock, with the key while it opens, in the
  theme's colours and static.
- **One colour-theme format for all three apps** (`assets/brand/themes/*.json`, `beluga-go/internal/theme`): named
  roles, `#rrggbb` values only, unknown keys refused, and a contrast gate (WCAG AA for text) every theme must pass.
  31 themes: twelve new Beluga ones (below), Beluga light and dark, High contrast, Catppuccin, Nord, Gruvbox, Dracula, Tokyo Night,
  Rosé Pine, Solarized, Everforest, Kanagawa and One Dark. The terminal app now draws from the same files.
- **Theme picker on the desktop** (Settings > Appearance): one theme for light and one for dark, following the desktop
  or fixed, with a preview, and the partner theme offered (Catppuccin Latte with Mocha). A change applies at once, as
  CSS variables. New "Reduce motion" switch; "Compact layout" now tightens the conversation too.
- **Desktop conversation:** day separators, one time per run of messages, short chats sit above the composer, a "new
  messages" pill instead of a forced scroll, Rename and Remove in a menu, an error banner you can dismiss, hand-drawn
  icons, a field that grows with its text. Short motion (message arrival, dialogs, menus, pictures), opacity and
  transform only, off under reduced motion.
- **Android conversation and accessibility:** the same layout rules as the desktop (day separators, runs, newest at the
  bottom, "new messages" pill), icons with spoken names and 48 dp targets, announced errors and notices, notices that
  don't block the screen, short motion that follows "remove animations".
- **Twelve more Beluga themes**, six light and dark pairs (Blueprint, Woodcut, Linocut with Watercolour, Ink, Dusk and
  Dawn, Lagoon), and **chat wallpapers** on the desktop and Android: six drawings of our own in the theme's colours,
  Bubbles unless another or none is chosen (a saved "None" stays), static, with every text on its own plate. Message bubbles can be round, very round or square.
- **Desktop settings in sections** (Appearance, You, Nearby, About), with the preview in view while choosing, usable
  with the keyboard and down to 360 px. Bubbles, the selected row and lines now have a measured least difference from
  what is behind them, in every theme. Messages push the conversation up as they arrive, and Balu says hello once, to
  your first contact.
- **Desktop at any size:** long names keep their place, the window works without sideways scrolling down to 320 px and
  with 200 % text (the contact list becomes a rail), text runs in its own direction, the conversation scrolls from the
  keyboard and keeps following new messages, and the keyboard never loses its place. Reduced motion now really means
  none; a browser test checks it.
- **Make your own theme** (desktop, Settings > Appearance): start from any theme and pick four colours; the rest
  follows, with every colour open to change. What can't be read is said in plain words with a "Fix it", and isn't saved
  until it can. Themes are files in the app's settings folder, checked on every load; a damaged or deleted one falls
  back to Beluga's colours.
- **Protecting this computer, in plain words** (desktop, on a Go node): what is locked and what is not
  (files you send or receive are not), a recovery file that says it brings things back "up to when you saved it", and
  a one-time code that stays on screen until "I wrote it down". Closing Settings or changing tabs loses neither the
  work, a typed passphrase nor the code; if the window closes first, the next start says to save a new file. Only that
  flag is stored, never the code. A first run on an unprotected computer offers it once. If the key can't be had at
  start, the window says so and offers "Try again", a passphrase and the way back in, instead of an error.
- **Older messages on the desktop and Android**: the next page comes by itself near the top and
  what you are reading stays in place; "Show older messages" does the same from the keyboard.
- **Long conversations open at once on the desktop:** the last 200 messages are drawn first, the rest as you reach it
  (longest frame with 1000 messages in Chromium: opening 133 → 33 ms, switching 100 → 17 ms). No recovery file is made
  when Beluga couldn't remind you of its code, a settings error says what is wrong instead of naming a folder, and a
  name nobody could see (only accents or invisible characters) shows as the contact's ID.
- **Theme picker on Android** (Settings > Appearance): the same themes and choices; dialogs, menus and the status-bar
  icons follow the theme too.
- **Files are part of the conversation** (local API, both nodes): every file sent or received becomes a *file item*
  in the chat history (`Message.file`: name, size, media type, local path), in order with the messages, kept across
  restarts in the Go store (and in backups). Outgoing files go `sending` → `delivered`; a file whose contact is
  offline, or whose transfer broke, is `waiting` and **goes by itself when the contact shows up**, like a pending
  message (`file.send` answers `state: "waiting"` instead of an error). Only a declined file, a file that is gone or
  one that broke 5 times ends `failed`; the new `file.retry` sends a waiting or failed one now, as the same item. Before this, a sent picture left no trace in the chat on
  either side: the phone showed a pop-up with a folder path users can't open, the desktop a transfer row.
- **Pictures inline** on the desktop and on Android, with a full-window viewer (pinch-zoom on Android), progress
  inside the bubble, Retry on a failed send, "Show in folder" (desktop) and Open/Share (Android). The desktop serves
  pictures to its webview from a checked route: only files it was told about, only when the bytes are JPEG, PNG,
  GIF or WebP (never SVG), and the page never learns a path.
- **Android sends photos without their metadata:** JPEG, PNG, WebP and (Android 9+) HEIC are resized to 2048 px on the long edge
  and re-encoded, which drops EXIF (location, camera, time). Picking a file no longer copies it on the main thread,
  and leaving the chat no longer stops a send.
- **Android runs in the background and notifies:** a foreground service (type `specialUse`, on by default, Settings can
  turn it off) keeps the one node running with the window closed; notifications say who wrote, never what (on a locked
  screen not even who, if the phone hides sensitive notifications there); the switches are in Settings, which says so when
  the phone blocks notifications; unread counts survive a restart; starting with the phone is opt-in. Not measured on a phone yet.
- **Unread counts, deleting and search** (local API, both nodes; nothing on the wire): `Contact.unread` and `chat.read` keep
  what the user has seen in the node, so counts survive a restart and agree between apps; `chat.delete` removes a message
  from this device only; `chat.search` finds text and file names without an index in plain text. Events `chat.read` and
  `chat.deleted`. The terminal app uses the counts.

### Security

- **New installs are encrypted by default** (Go; ADR 0017): belugad makes a random key on first start, keeps it in the
  system keyring and encrypts the identity, contacts and history with it, without a question. The key goes only
  where it is known to survive a logout: the Keychain, the Credential Manager, or an unlocked login or default collection
  of GNOME Keyring, KWallet or KeePassXC, and nothing asks to unlock one just because Beluga starts. Without such a keyring
  it starts as before and says so (`node.info`: `protection`, `keyring_available`, `backup_made`). Existing installs
  change only on request: `beluga protect` or `identity.protect`, crash-safe, with a keyring key or a passphrase. A lost
  key is a plain error (belugad exits with 3), never a new identity; so is a missing identity file next to a store.
  The desktop app gets the calls for it (protect, recovery file, unlock) and starts even when the key is missing, to say
  so; the screens follow. `BELUGA_KEYRING=off` keeps tests and containers away from the keyring.

- **Go 1.26.11** in every module, the CI, the dev container and the release image: closes 24 known vulnerabilities in
  code the node calls (standard library, 27 → 3). CI now fails on any new one (`make vulncheck`); the three left come with
  go-libp2p's dependencies and are listed with the reason in `beluga-go/vulncheck.sh`.

### Fixed

- **The privacy page and the threat model said that the lookup network and relaying are off until turned on.** Both are on by
  default (relaying for your own contacts only), as the code and the guides say. The website's landing page, questions and
  docs describe what is built, including the desktop and Android apps.
- **The website on phones** no longer scrolls sideways, its terminal fits, and a tap on a jellyfish shows no box.
- **Python: a waiting message could go 30 seconds late** when its contact came back just as an attempt at the old address
  failed.
- **Python hole punching could miss a connection that came early**: the side that says when to start wasn't watching for
  it yet, so the punch failed and the file went through the relay.
- **A data folder with `#`, `?` or `%` in its path** (Go node): the database was opened at another path, possibly outside
  the folder, and two such folders could share one. A node kept in such a folder starts with an empty database now; the
  old file is where the path was cut off.
- **A contact who went offline could stay shown as online** when a connection opened and closed at once (Go node): the
  later of two updates was not always the one kept.
- **Desktop: unread counts are the node's and survive a restart**, and a message counts as read only in an open, loaded
  conversation while someone looks at the window; one that arrives in a hidden window or behind another one stays unread.
- **Desktop: Accept can't be hit by accident.** For half a second after the list of files moves for any reason but your
  own answer, a click on Accept does nothing: a new offer, or an older one that it pushes up, can't land under the pointer.
- **Desktop: programs are pointed out** in an offer ("Only accept files you expect."): also scripts, shortcuts, disk images
  and documents with macros, and names that hide their ending behind dots, spaces or invisible characters.
- **Desktop on a Python node claims no protection:** that node encrypts only its identity file and exports no backup, so
  the Protection card, the first-run line and the recovery reminder stay hidden there.
- **Desktop:** a failed transfer can be dismissed; a message waiting for someone who is online says "Waiting to be sent";
  no crash without a notification service; the log keeps following when several offers come at once; the window opens in
  the colour of the chosen theme.
- **Android:** turning "Keep running in the background" off also stops the start with the phone.
- **Python: a path that can't be one no longer cuts the local connection** (`share.set`, `file.send`: NUL, half a
  surrogate pair, an unknown `~user`), and a file whose name isn't UTF-8 is refused instead of waiting forever.
- **Desktop: a locked keyring that nobody answers no longer keeps the window from opening** (Go). belugad asked twice and
  took 40 s, longer than the app waits; now it asks once, gives up after 20 s, and the app offers the passphrase. Ending
  belugad meanwhile works at once. Also: a key left behind by an interrupted protect no longer shuts out a passphrase that
  was set and remembered later, and `node.info` answers while `identity.protect` waits for the keyring.
- **Desktop: the keyboard keeps its place** when what was used goes away (an answered offer, a dismissed message, a
  dialog that is done), and opening a chat is ready to write.
- **Desktop: messages stay in the order they arrived.** The list followed the sender's clock, so one message dated 2100
  stayed below everything, and later ones landed out of view above it.
- **Desktop: a settings file with values of the wrong type** made every later save fail. It is now kept aside as
  `desktop.toml.broken`, and a file from a newer Beluga is left alone whatever it holds.
- **Desktop: the smallest window with 200 % text** no longer squeezes the conversation away or pushes the send button
  out of view; every control can be reached there and down to 320 px.
- **Desktop: a draft stays with its contact.** Text typed to one contact stayed in the field when another conversation
  was opened, and Enter sent it there.
- **Desktop: labels that vanished.** "Accept" on a file offer and "Fix all" in the theme editor were drawn in the colour
  of their own background in every theme, and "Remove" lost its label under the pointer. A browser test now measures
  every text and icon on screen against the pixels behind it, in all 31 themes, plain and over each wallpaper, at rest
  and under the pointer.
- **Go: a message the receiver couldn't store is no longer acknowledged.** The node ACKed a chat message even when
  writing it to the store failed (disk full, database error), so the sender showed "Delivered" for a message that
  was lost. Now there is no ACK, and the sender keeps it pending and sends it again.
- **Go: sending to a contact no longer hangs while older messages to them are still going out.** `chat.send` waited
  for the whole running retry (up to a minute) instead of answering "pending" within its 10 s; the running retry now
  also takes the new message along.
- **A message can no longer fall off the retry schedule** (Go) when its sender gave up waiting just as the running
  retry ended; a long retry round now ends on time, and waiting files go even if an ACK could not be recorded.
- **A file is no longer sent twice** (both nodes) when "try now" delivers it while a round of automatic retries still
  holds it as waiting. Python: a cancelled send leaves the file waiting instead of "sending" forever.
- **Terminal app:** an incoming file is announced once, as "X sent a file", instead of also as a message without words.
- **A contact could hang the receiving node with a long file name** (both nodes): a second file whose name left no room
  for " (1)" kept a processor busy until restart. Names are now cut on a character, and the search for a free one ends.
- **Files with the same name arriving together no longer overwrite each other** (both nodes), and saving works on
  Windows, where the finished file was renamed while still open.
- **"Delivered" now means saved, for files too** (both nodes): the receiver confirmed a file before writing it under its
  name and recording it, so a full disk or a vanished folder lost a file its sender saw as delivered. Now nothing is
  confirmed and nothing stays behind, and the sender sends it again. A resend after a lost confirmation makes no copy,
  also across a restart of the receiver: files whose sender didn't end the stream in good order are remembered for 7 days
  (Go: in the encrypted store). Sending the same file again after a clean end still makes a second one. A copy is
  still possible in two short moments (a program killed right then), which spec §5.3 names.
- **One message can no longer shut a conversation for good** (both nodes, apps): a contact can send any number as a
  message's time, and one far in the future, or above 2^63, could not be read or shown by the apps. Times are now bounded
  to the year 9999 when they arrive and when older messages are read, and so are the numbers in shared folder listings.
- **A long conversation can be opened again** (both nodes and all socket clients): an answer above 1 MiB (64 messages of
  16 KB, or 12 hostile ones) could not be read and left the app's connection out of step, so later sends reported errors.
  `chat.history` now answers in pages of at most 900 KiB (`before`, `limit`, `more`), a node never sends a line above
  the limit, and clients skip an oversize answer and reconnect after a broken one.
- **Android:** an error without a message bubble is shown instead of lost; a missing file is recognised by error code; camera
  names (which carry the capture time) are replaced on re-encoded photos; names are cut without breaking characters; a
  picked file can no longer fill the phone; removing a contact deletes the copies of files sent to them; received files
  go to the app's internal storage (Android 8–10 let other apps read the old place); message text loses direction
  overrides; turning the phone no longer opens an invite link again. First JVM unit tests.
- **Go: strangers no longer learn local addresses or the build.** Anyone who connected could read the node's Wi-Fi, Tailscale
  and virtual-machine addresses and its exact build (libp2p identify). It now announces public addresses and the name
  `beluga`; contacts get the local addresses as before, and a connected contact is told them at once (HINTS), so a
  friend whose address on the LAN changed is still found.
- **Names in addresses are never looked up** (both nodes): an invite or a contact could make your node ask a DNS server
  of their choice. Hints are IP addresses; the hidden `--advertise` option takes `IP:PORT`.
- **Desktop:** a dark window no longer flashes white before the page draws.
- **Unanswered large files no longer hold up other files** (both nodes): two offers waiting for an answer took both of a
  contact's transfer slots, so even a one-byte file was refused as "declined". Offers now wait without a slot, and busy
  or short of disk space means "later" instead of "declined": the file waits and goes by itself.
- **A contact can't fill the disk with messages** (both nodes): a budget per contact and a disk reserve; messages above
  it wait on the sender's side.
- **One node per data folder** (both nodes): a second one used to take the first one's socket away. It now stops with an
  error. Parts of interrupted transfers are removed at the next start.
- **A removed contact stays removed** (both nodes): transfers and messages that were on their way no longer put it back on
  the retry schedule or leave a row in the store.
- **A declined file is no longer mistaken for a broken transfer:** the receiver used to reset the stream right after
  declining, which could overtake the answer; it now closes it, so the sender reads "declined".
- **Android:** failed messages no longer read "Delivered"; the system Back gesture from a chat no longer breaks its
  unread count; two picked files with the same name no longer overwrite each other.

### Changed

- **A file's media type is the same on every system** (both nodes): `File.mime` comes from one small table in
  `spec/local-api.md` instead of the platform's MIME database, where Go and Python (and Linux and Windows) disagreed
  on `.heic`, `.gz` and others. Local API only.
- **Shell scripts are POSIX sh** outside the testbed (the desktop e2e runner, the AppImage builder, the package hooks),
  with `#!/usr/bin/env bash` shebangs, or `#!/bin/sh` where bash may be missing; CI enforces it with
  `shellcheck --shell=sh` plus a shebang check. The testbed evaluation scripts stay Bash for now.
- **Cross-platform:** the Go node, CLI and terminal app build and run on Linux, macOS, Windows (10 1803 and later:
  AF_UNIX local API, belugad started without a console and stopped with TerminateProcess) and Android (arm64), and
  FreeBSD; the desktop app on Linux, macOS and Windows. Data and settings use each system's usual folder
  (`%LOCALAPPDATA%\Beluga`, `~/Library/Application Support/Beluga`, XDG on Linux; `XDG_*` still wins when set).
  CI tests on macOS and Windows, cross-compiles every target and builds the desktop app on all three; releases add
  Windows and Android binaries and a desktop bundle per OS. The app ID is `io.github.marinohq.Beluga`.
- **The project lives at `github.com/marinohq/beluga`:** the Go module paths (`github.com/marinohq/beluga/beluga-go`,
  `…/beluga-go/desktop`), links, container image names (`ghcr.io/marinohq/…`) and the Python package URLs move there
  (`github.com/marino` is an unrelated account). The Python distribution is published as `beluga-p2p`.
- **Testbed:** both nodes gain the evaluation knob `--auto-accept BYTES` (hidden from `--help`); the LAN pairs use
  256 MiB, because since protocol 0.2.0 the 64 MiB bench files otherwise wait for a FILE_ACCEPT nobody sends.
- **Blinded LAN beacons, on by default** (spec §7, both nodes, new vectors `lan.json`): a fresh nonce and one 8-byte
  HMAC tag per contact from the pair secret, padded to 8/16/32/64 tags, so only contacts recognise a beacon and no field
  repeats. The Go node drops libp2p mDNS for this beacon; Python's version 0 beacon (public key in the clear) is
  retired. `--lan=false` / `--no-lan` turn it off; the testbed pins it off.
- **Messages wait instead of failing** (both nodes, design rule 4): `chat.send` returns the message with `state`
  `pending` when the contact can't be reached, and the node sends it when the contact shows up (a connection, a chat
  stream from them, the LAN, or a retry with backoff up to 15 minutes), in order and under the same ID. New event
  `chat.state`; `Message` gains `state` (`pending`, `delivered`, `received`). Python keeps pending messages in memory.
- **Encrypted store for the Go node (ADR 0013):** contacts, invites, the profile and message history move into
  `beluga.db` (pure-Go SQLite), every row sealed with ChaCha20-Poly1305 under a key derived from the identity; lookup
  columns are HMACs. History now survives restarts. Existing JSON files are migrated and removed. Dedupe of incoming
  messages uses the database, so it also survives restarts.
- **Protocol 0.2.0** (spec §5, ADR 0012), in both nodes with new vectors: the contact protocol carries display names
  (INVITE_REDEEM and INVITE_RESULT are now types 5 and 6; 3 and 4 are retired), chat streams start with HINTS (type
  12) so contacts always have each other's current addresses, and a sender waits up to 10 minutes for FILE_ACCEPT.
  0.1.0 never shipped, so it is replaced, not kept alongside.
- **Defaults pass (ADR 0011):** the DHT and relaying for contacts are on by default (`--dht=false`, `--relay off` turn
  them off), and Python attaches to contacts who relay without `--behind-nat`. Evaluation flags are left out of
  `--help`, and the testbed pins the options it was measured with.
- **Names, not keys, in both CLIs:** contacts, history, events and results show names; `info` shows your name and
  Beluga ID (`--verbose` for keys and addresses); errors read "alice isn't reachable right now" instead of
  "peer unreachable".

### Added

- **Android app (`beluga-android/`, first version):** a Jetpack Compose app with the Go node inside, built with
  gomobile from `beluga-go/mobile`. It calls the local API's methods in-process (`api.Dispatch`). Screens: welcome,
  contacts with presence, chat, invite (QR + share), add (also from a tapped `beluga://invite/` link), verify, rename,
  remove, files. The identity passphrase is random and sealed by the Android Keystore; no cloud backup. Not yet:
  background service, notifications, QR scanning, Bluetooth.
- **Design system** (`assets/brand/system.css`, `system.json`, `design-system.md`): font roles (Belu Hand only for
  text the app writes), a type scale, spacing and radii, shared by the desktop app, the docs site and the Android app.
- **Desktop app, first run and Settings (G4):** a fresh install opens on two welcome screens (your name, then
  a first invite or link; both can be skipped). A Settings dialog sets your name, the **Nearby** switch and the
  appearance (light/dark/system, two brand accents, three text sizes, a compact contact list; kept in
  `desktop.toml` next to `tui.toml`). A contact can be renamed (only you see the name). The empty screens show Balu.
- **Local API (both nodes):** `contact.rename` gives a contact a local name. `nearby.get` and `nearby.set` turn
  Bluetooth nearby mode on or off while the node runs, and the node remembers the choice (`--nearby` still turns it
  on at start).
- **Desktop app `beluga-desktop`** (Wails v3 + Svelte 5, `beluga-go/desktop/`; milestones G1–G2 of the GUI plan): a
  local-API client like the TUI, on the Go or the Python node. It attaches to the node running for the data directory
  or starts `belugad` itself and stops it on exit (also on SIGTERM; on Linux the kernel stops it if the app dies).
  Contacts with presence emotes, conversation, sending with "waiting for … to come online", live events; invite (link
  + QR), add, verify (the 60-digit number with comparison guidance), remove. Small IPC surface (nine methods, each
  checks its arguments), contact text cleaned and rendered as text only, strict CSP. Tests: Vitest, and Playwright
  driving two apps on Go nodes and on Python nodes (`desktop/frontend/e2e/run.sh`, also in CI).
- **Desktop app files, notifications and tray** (milestone G3): send by dropping files on a conversation or with
  the file dialog (paths only ever come from the OS, never from the page); large offers get Accept/Decline; progress
  bars both ways; "Show in folder" for received files (opens the folder, never the file). Notifications for new
  messages and file offers while the window is in the background, naming the contact but not the text. A tray icon
  with the unread count. The verify screen also shows the safety number as a QR code; "Copy link" checks that the
  copy worked.
- **Local API `file.started` event** (both nodes): names an outgoing transfer (`transfer, contact, name, size`)
  before its progress events, so apps can label progress bars.
- **Contributor docs and repo tooling:** `CONTRIBUTING.md`, `SECURITY.md` (private vulnerability reports), issue
  and pull-request templates, path labels and a label set, Dependabot, a dev container and a test container
  (`make container-check`), a root `Makefile` (`make lint test e2e check`), and a release workflow (tags `vX.Y.Z`:
  Go binaries for Linux and macOS, the Python wheel, multi-arch container images on GHCR, all with provenance).
- **`internal/client`** (Go): the local-API connections, JSON types and text cleaner shared by the TUI and the desktop
  app.
- **CI** runs `make lint`, a repo job (actionlint, shellcheck) and a desktop job (bindings, svelte-check, Vitest,
  lint, Playwright end-to-end).

- **TUI keys and layout** (milestone 4): keymap presets `default`, `vim`, `emacs` (Settings or `keymap` in `tui.toml`),
  any action rebindable in `[keys]`, conflicts and fixed menu keys reported at start-up; Help lists the bindings in
  effect. In the message box a printable key is always text. Contact list `normal`, `narrow` or `hidden` (ctrl+b or
  Settings).
- **TUI plain mode** (milestone 5): `beluga-tui --plain` (or `accessible = true`) for screen readers and minimal
  terminals: one line per event, commands start with `/`, names accept any unique start, destructive commands need
  `yes`, progress only at 25 % steps. The QR view explains when the node is older than the app (it ignored
  `max_hints`). New guide: beluga-web "Use the terminal app".
- **Presence** (local API, both nodes): `Contact.online` and event `contact.presence`. Go: a libp2p connection is open;
  Python: a stream succeeded in the last 120 s. Local knowledge only, nothing announced. The TUI shows it.
- **Shorter invites** (Go): invite and HINTS addresses are ranked best first (one per IP: public, LAN, Tailscale/carrier
  NAT, IPv6, relays); loopback and link-local dropped when better exists; Docker/libvirt/Podman bridges last.
  `invite.create` takes `max_hints` (both nodes). The TUI's QR view asks for 3, 2, then 1 address until the code fits
  (one address: 255 characters, about 40 rows), and falls back to quarter blocks in narrow windows.
- **TUI dialogs never trap you:** clicking outside a dialog closes it and does what was clicked; F1–F5 switch straight
  to another dialog. A previewed theme stays for the session; a file offer you click away from keeps waiting.
- **Terminal app `beluga-tui`** (Go, Bubble Tea v2): a
  client of the local API, so it drives the Go and the Python node. Contacts with unread counts and verified marks,
  conversations with day separators and "(waiting)" for pending messages, a composer (Enter sends, Alt+Enter or
  Shift+Enter for a new line), live updates from the event stream. Text from contacts is stripped of escape
  sequences, control and bidi characters before it is drawn. **21 built-in themes** (terminal, mono, high-contrast,
  balu, balu-light, Catppuccin latte/frappé/macchiato/mocha, Nord, Gruvbox dark/light, Dracula, Tokyo Night,
  Solarized dark/light, Rosé Pine and Dawn, Everforest, Kanagawa, One Dark), each held to WCAG contrast by a test;
  **custom themes** as TOML files in `~/.config/beluga/themes/`, optionally inheriting a built-in. `tui.toml` picks the
  theme; `NO_COLOR` selects `mono`. `--list-themes`, `--print-paths`.
  **Mouse-first** (user request, for non-technical users): a clickable menu bar (`F1 Help · F2 Invite · F3 Add
  contact · F4 Settings · F10 Quit`, same labels for keys), click a contact to open it, click the message box to type,
  a **Send** button, wheel scrolling, hover highlights; clicks are resolved against the drawn layers, so they always
  hit what is shown. Dialogs with buttons: **Settings** (theme picker with live preview, Cancel restores; clock
  12/24 h; Save writes `tui.toml`), **Invite** (link + Copy via OSC 52), **Add contact** (paste a link), **Help**.
  `--no-mouse` (or `mouse = false`) gives the terminal its normal text selection back.
  Then (milestone 2 complete): chat-header buttons **Send file** (type a path or drag a file into the window),
  **Verify** (safety number, "The numbers match") and **Remove** (confirm); **invite QR code** (half blocks, dark on
  light, full screen when the window is big enough); **incoming file offers** as an Accept/Decline dialog, progress
  in the status line; **All actions** palette (F5, ctrl+p, `:`), searchable and clickable. **Toasts** replace status
  text for short messages (icon + word per level, auto-dismiss, click to dismiss or open the chat), placed so they
  never cover a control. **Notifications** for new messages and file offers: in the window by default, optionally as
  desktop notifications while the window is in the background (OSC 99/777/9, else the bell; message text only if
  enabled). Long calls (`file.send`, `contact.add`) run on their own API connection so chat stays responsive.
- **Remove a contact** (both nodes): local API `contact.remove` and event `contact.removed`, CLI `beluga remove CONTACT`.
  Deletes the contact, its conversation (history and pending messages) and its share permission; its streams are
  refused afterwards, and it can return only with a new invite.
- **Backup and restore** (Go node, design rule: Python gets no product-only features): `beluga backup FILE`
  (local API `backup.export`) writes the identity, profile, contacts and history, sealed under a generated recovery
  code (160 bits, shown once) with the identity file v2 construction under version 101; `belugad --restore FILE`
  fills an empty data directory, taking the code from a prompt or `$BELUGA_RECOVERY_CODE`. Received files and
  share settings are not included.
- **Verify a contact** (spec §1.2, both nodes, new vectors `safety.json`): a 60-digit safety number from the two public
  keys (per-key halves from 5200 iterations of SHA-512, as in Signal), computed locally and never sent, so no wire
  change. Local API `contact.safety` and `contact.verify`; `Contact` gains `verified`, kept across restarts and
  re-redeemed invites. CLI: `beluga verify CONTACT [--yes|--undo]`, a reminder after `beluga add`, and "(verified)"
  in `beluga contacts`.
- **Python TCP hole punching** (ADR 0010, spec/py-transport.md "Hole punching"): a file stream that could only go
  through a contact relay moves to a direct connection by TCP simultaneous open, timed over `/beluga/punch/0.1.0`
  (types 106, 107). Nodes listen with `SO_REUSEPORT` and attach from their listen port, so the observed address is
  punchable. `node.info` gains `punched`. Chapter 4 gets a `py-punch` subject in the nat2 benchmark (`py-q1`, `py-q2`).
- **Passphrase in the OS keyring:** `belugad --remember-passphrase` / `--forget-passphrase`
  (`github.com/zalando/go-keyring`); later starts read it from the keyring.
- **Display names:** `beluga name NAME` (local API `profile.set`); `node.info` gains `name`. A new contact is named
  the way they named themselves unless you choose a name; duplicates get a number.
- **Asking before large files:** offers above 25 MiB raise a `file.offer` event and wait for `beluga accept|decline ID`
  (local API `file.accept`), and are declined after 10 minutes.

- **ADR 0011 (design rules)** and **ADR 0012 (protocol evolution):** new semantics ship as new protocol IDs with their
  own vectors, and decoding stays strict within a version.
- **Contact addresses kept current** (both nodes): Go stores the addresses a contact reports through libp2p identify
  and the ones found in its rendezvous records. Python stores a hint once an authenticated dial over it works (for
  example one heard on the LAN). A contact who changed IP or port stays reachable after a restart, with no DHT or LAN
  discovery. First integration test: `beluga-go/test/integration` (`make integration`, now in CI).
- **Peer limits** (both nodes): a repeated message ID from a contact is ACKed but recorded once (the last 4096 per
  contact); at most 2 incoming transfers per contact and 8 in total, and an offer is declined unless 256 MiB stay free;
  contact-protocol attempts from strangers share a budget of 30 a minute; Python also caps handshakes in progress at 64.
- **Benchmark harness (Chapter 4):** `testbed/bench.sh` with a LAN scenario (Go, Python with the GIL, free-threaded
  Python 3.14t) and a two-NAT scenario (Go hole punching, Go relay-only, Python relay, tailcat); `bench_report.py`
  (CSV) and `bench_charts.py` (SVG). Both CLIs gain `beluga bench chat|file`; Go's `node.info` gains `links` and
  `belugad` gains `--holepunch`.
- **tailcat baseline (ADR 0002):** `tcbench`, its own Go module behind `-tags tailcat`, with the testbed's own DERP
  relay.
- **Bluetooth test kit:** `testbed/bluetooth/` (pre-flight checks, a run script for the four Go/Python pairs, runbook).
- **P4b, Bluetooth nearby mode (ADR 0006):** RFCOMM in both nodes (`--nearby`, `--bt-channel`), never discoverable.
  Go implements the Python transport profile with `flynn/noise` and matches new whole-session vectors
  (`spec/vectors/py-transport.json`) byte for byte. `testbed/nearby.sh` shows the first Go <-> Python exchange: invite,
  messages and 2 MiB files both ways, over the profile on TCP (`belugad --nearby-tcp`, evaluation only).
- **P3, Python (ADR 0010):** contact relay that splices two Noise streams (`--relay contacts`, `--behind-nat`,
  spec/py-transport.md "Contact relay"), address reflection by the relay, and a staggered dial race so an address the
  NAT drops costs 0.5 s instead of a 10 s timeout. `testbed/p3.sh` now runs both implementations.
- **P3, Go:** relay v2 client, DCUtR hole punching and UPnP/NAT-PMP on by default; opt-in relay service
  (`--relay contacts|any`, contacts-only ACL with no data limit for contacts, ADR 0005); the node reserves slots only
  with contacts and adds the relayed addresses to its hints (`--behind-nat` skips detection). Testbed P3 profile
  (`testbed/p3.sh`): a public node reaches a node behind the router through a contact's relay, including an 8 MiB file.
- Shared folders (spec §5.4, ADR 0008): a node shares one folder read-only with contacts it allows; others browse
  it with SHARE_WALK/READDIR/READ (types 30–35) and download through the usual chunk pull. `share.*` local API
  methods and `beluga share` commands in both implementations, with vectors in `spec/vectors/messages.json`.
- Blinded DHT rendezvous (spec §6, ADR 0009): each Go node publishes its addresses for each contact under a per-pair,
  per-day key, encrypted for that contact; lookups by peer ID are gone. Python implements the codec, with new vectors
  in `spec/vectors/rendezvous.json`.
- Landing page FAQ in four groups ("why this and not that", how it works, using it, trust).
- Identity file v2: the identity key is encrypted at rest with a passphrase (Argon2id, ChaCha20-Poly1305), with new
  vectors and an automatic upgrade from v1 (`spec/app-protocol.md` §1.1). `belugad` and both CLIs take
  `--passphrase-file` or `$BELUGA_PASSPHRASE`.
- **Go:** opt-in discovery, `--lan` (mDNS) and `--dht` (a private kad-dht seeded from contacts only), stopped with the
  node.
- **Python:** opt-in LAN beacon, UDP multicast answered by contacts only (`spec/py-transport.md`, "LAN beacon").
- Testbed NAT profile (`testbed/nat.sh`, `testbed/router/`): one node of each implementation behind a masquerading
  router, measuring reachability before hole punching.
- Site type-checking (`pnpm check`, run in CI), and builds under a subpath for GitHub Pages (`BELUGA_BASE`).
- Testbed demo (`testbed/demo.sh`): a Go pair and a Python pair on one container LAN run the same scenario (invite,
  redeem, chat both ways, an 8 MiB file checked by SHA-256, one-time invite refused) and print a comparison table.
- **P1, Python:** Noise XX/IK handshake (`crypto/noise.py`) checked against the public cacophony vectors; Ed25519 to
  X25519 key mapping; TCP transport; Noise-secured sessions with a hello frame and identity binding
  (`spec/py-transport.md`).
- **P1, Go:** go-libp2p v0.52.0 host (TCP and QUIC); contact, chat and filex stream handlers with contact-only access.
- **P1, both:** invite redemption (`/beluga/contact/0.1.0`), chat with acks, and receiver-pulled file exchange with
  whole-file BLAKE3 verification (`spec/app-protocol.md` §5.1–5.3), with new vectors in `spec/vectors/messages.json`.
- Local control API, JSON-RPC over a unix socket, shared by both nodes (`spec/local-api.md`), and a `beluga` CLI in
  both implementations. Go adds the `belugad` daemon.
- Threat model (`docs/threat-model.md`) with an in-place vs planned status for every protection.
- ADR 0007 (local API first, GUI later) and ADR 0008 (9P-style shared folders), both proposed.
- Documentation site in `beluga-web/` (Astro + Starlight, light and dark themes, local search), rendering the spec,
  privacy page and threat model from the repository.
- Continuous integration for Go, Python and the site (`.github/workflows/ci.yml`).
- Shared application protocol v0 (`spec/app-protocol.md`): identity, CBOR envelope, framing, padding and invites.
- Golden test vectors for identity, envelope, invite and padding (`spec/vectors/`).
- Architecture sketch and ADRs 0001 to 0006 (`docs/`).
- Brand kit: palette, Belu emotes, icons, wordmark and the Belu Hand font (`assets/`).
- Containerized testbed draft (`testbed/`).

### Changed

- PRIVACY.md now says plainly which protections are not built yet (keys at rest, offline delivery) and that invites
  are bearer tokens.
- ADRs 0007 and 0008 are accepted; the desktop GUI is built only if the schedule leaves room.
- The Go module path is `github.com/marinohq/beluga/beluga-go`.
- The mascot is now called Balu in everything users see; asset file names keep their `belu-` prefix.
- ADR 0003 notes that Go connections over QUIC use TLS 1.3, as go-libp2p requires.

### Fixed

- **The website builds from a fresh checkout:** ten Balu drawings its pages use were in no commit, and the sync script
  copied into a folder that only exists after a first build.
- The desktop AppImage builder quoted the glob in its final rename, so the AppImage was never renamed.
- Three lines in `beluga-py/scripts/gen_vectors.py` broke ruff's line limit (the Python CI job would fail); the
  vectors are unchanged.

- The TUI integration test no longer fails about half the time: it waited for "friend", which the empty-state hint
  also contains, and typed before the contact had loaded.

- **Concurrent file transfers were declined on slow receivers** (both nodes): the receiver freed a transfer slot only
  after sending FILE_DONE, so a sender's next offer could find both of the contact's slots taken (9 of 12 transfers
  failed between a laptop and a home server over Wi-Fi). An offer now waits up to 5 s for a slot; 0 failures since.
- **Docs site warnings:** the `i18n` content collection is defined (Starlight's loader and schema, empty `en.json` to
  override UI strings later), and Starlight's built-in 404 route is disabled so the site's own `404.md` is the 404
  page. The sitemap warning stays until the site has a public URL (`site`).
- **Invite redemption failed at once for some peers** (Go): with the DHT on, a node dials non-contacts it learns about
  from shared contacts; their connection gate refuses, and libp2p's dial backoff then made a redemption to that peer
  fail within a millisecond (13 of 420 in an 8-node circle). The node now clears the backoff before its own dials.
  Regression test: `test/integration/circle_test.go`.
- **Go chat throughput** (ADR 0013 update): the store's rollback journal fsynced every commit, capping a node at about
  180 messages/s (median 6.3 ms on the testbed LAN). It now uses WAL with `synchronous=NORMAL`.
- **Benchmark:** 64 MiB files waited for a FILE_ACCEPT nobody sent (new testbed knob `--auto-accept`), and the
  concurrent-files run now sends 2 at once, the per-contact limit, instead of 4.
- Redeeming a fresh invite no longer renames an existing contact to its short ID or resets when it was added (both
  nodes).

- Python nearby mode failed to listen on a real adapter (`EBADFD`): asyncio calls `listen()` itself, and RFCOMM refuses
  a second call.
- Go hole punching never started with few peers: libp2p wants four observers of a public address, so Go now accepts
  one, from an authenticated contact.
- Testbed routers now drop unsolicited packets to themselves, which had made every hole punch pick the wrong port, and
  the testbed wan uses a public-looking range so libp2p treats its addresses as public.
- `testbed/nat.sh` builds the node images itself instead of running whatever image the last demo left behind.
- The Python container image runs from its built virtualenv instead of `uv run`, which failed as `nobody` (no
  writable cache directory). Container builds no longer send local venvs and caches (`.containerignore`).
