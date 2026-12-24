# Beluga Local API — v0 (shared by both nodes)

Status: **draft (P1)**. The daemon/client split is proposed in ADR 0007.

The node (`belugad` in Go, `beluga run` in Python) is the only process that holds keys and talks to peers.
Clients (the `beluga` CLI now, a desktop GUI later) control it through this API. Both implementations expose the
same methods, so either CLI works against either node.

## Transport

- **Unix domain socket** at `<data-dir>/api.sock`, file mode `0600`, inside a `0700` data directory.
  Only the local user can connect, so the API has no tokens. There is no TCP listener.
  Socket paths are limited to 104 bytes (the smallest `sun_path` among supported systems), so nodes refuse to start
  when `<data-dir>/api.sock` is longer.
- **Framing:** newline-delimited JSON. Each line is one [JSON-RPC 2.0](https://www.jsonrpc.org/specification)
  object. Request lines longer than 1 MiB close the connection. A node never sends a longer line: an answer that
  wouldn't fit becomes an error (code 1). Clients should still skip a line they find too long, and open a new connection
  after a read error instead of reading on.
- Requests on one connection are answered in order. Batches are not supported.

Default data directories (override with `--data`):

| Node | Default |
|------|---------|
| Go | `$XDG_DATA_HOME/beluga` if set; else `%LOCALAPPDATA%\Beluga` (Windows), `~/Library/Application Support/Beluga` (macOS), `~/.local/share/beluga` (Linux, BSD, Android) |
| Python | `$XDG_DATA_HOME/beluga-py` (else `~/.local/share/beluga-py`) |

## Methods

`<contact>` is a contact name, or a hex prefix (at least 4 characters) of its NodeID.

| Method | Params | Result |
|--------|--------|--------|
| `node.info` | none | `{impl, name, portrait, picture, node_id, short, public_key, listen: [text], contacts: int}`, plus `links` (Go), `observed` and `punched` (Python), below, and `protection`, `keyring_available`, `backup_made` ("Protection"). `name` is this node's display name, "" when unset |
| `update.check` | none | `{current, latest, newer: bool, url, download, notes}`: whether a newer Beluga is out. `current` is this build's version ("dev" for a development build, which is never `newer`), `latest` the newest release (pre-releases included), `url` its page, `download` the prefix of its files (+ a file name such as `beluga-android-<latest>-arm64.apk`), `notes` what changed (its `NOTES.md`, Markdown, at most 8 KiB, "" when it has none or isn't newer). The node reads GitHub's releases feed through Tor when tor runs, directly otherwise, and keeps the answer for an hour. Error code 1 when GitHub can't be reached. **Go only** |
| `profile.set` | `{name}` | `{name}`; sets the display name, sent to new contacts (app-protocol §5.1) and to every contact (§5.5); 0–64 bytes, no control or bidi formatting characters; "" clears it |
| `profile.picture` | `{portrait}` or `{path}` | `{portrait, picture}`; sets the profile picture (§5.5): `portrait` a drawn Balu (`<pose>-<digit>`, "" for none), or `path` (Go node only) a JPEG, PNG or GIF file of the user's, made into a 256×256 picture without its metadata. Contacts get it when they connect |
| `picture.get` | `{picture}` | `{data: base64}`; a profile picture by its hex hash: this node's or a contact's |
| `invite.create` | `{ttl_s?: int, max_hints?: int}` (ttl 60 to 2592000, default 86400; max_hints 1 to 16, default all) | `{uri}`. Addresses are ranked best first, so `max_hints` keeps the best ones: a QR code needs a short invite |
| `contact.add` | `{uri, name?}` | `Contact`. **Go:** when the inviter doesn't answer (offline, or reachable only through Tor, whose first connection can take a minute), error code 4: the node keeps the invite (sealed) and tries again by itself, with a pause that doubles from 15 s to 5 minutes, until the invite expires. That is not a failure: the contact comes as `contact.added` once the inviter answers, or `contact.add_failed` when the invite expired or was turned down. A node that runs Tor only when needed (phones) runs it while it keeps an invite. Python answers code 1 and keeps nothing |
| `contact.pending` | none | `{pending: [Pending]}`, the invites the node keeps trying (code 4 above), oldest first. **Go only** |
| `contact.cancel` | `{contact}` (a `Pending`'s `short`) | `{pending: [Pending]}`; stops trying that invite. **Go only** |
| `contact.list` | none | `{contacts: [Contact]}` |
| `contact.safety` | `{contact}` | `{contact: short, name, safety_number: text, verified: bool}`; the 60-digit number to compare (app-protocol §1.2), as twelve space-separated groups of five |
| `contact.remove` | `{contact}` | `{contact: short, name, removed: true}`; deletes the contact, its conversation (history and pending messages) and its share permission. Sent and received files stay where they are on disk. Its streams are refused from then on; it can return only with a new invite |
| `contact.verify` | `{contact, verified: bool}` | `Contact`; records that the user compared the number (or takes it back). Kept across restarts and re-redeemed invites |
| `contact.rename` | `{contact, name}` | `Contact`; gives the contact a new local name (1–64 bytes, same rules as `profile.set`, trimmed). Nobody else sees it, and a re-redeemed invite keeps it. An error if another contact already has that name |
| `nearby.get` | none | `{on: bool, available: bool}`; whether nearby mode (Bluetooth, ADR 0006) is on, and whether this system can turn it on at all |
| `nearby.set` | `{on: bool}` | like `nearby.get`; turns nearby mode on or off while the node runs, and the node remembers the choice for its next start (`--nearby` still turns it on at start). An error if the system has no Bluetooth or the adapter is off. Invites created while it is on carry the `bt:` hint |
| `backup.export` | `{path}` (absolute; must not exist) | `{path, recovery_code, contacts: int, messages: int}`. **Go only.** Writes an encrypted backup of the identity, profile, contacts and history (mode `0600`); `recovery_code` is shown once and never stored. Restore with `belugad --restore FILE`. Python answers method not found |
| `identity.protect` | `{passphrase?}` (at least 8 bytes) | `{protection}`. **Go only.** Encrypts the identity file, and with it the store, of a node that isn't protected: with a new random key in the system keyring (only one that is known to keep it, "Protection"), or with `passphrase`, which is then needed at every start. The clear file is replaced only after the encrypted one was written and opened again. An error if the node is protected already, or if there is no such keyring: code 3, ask for a passphrase (nothing is changed then). Python answers method not found |
| `chat.send` | `{contact, text}` or `{contact, sticker: {pack, index}}`, and `reply_to?: hex` | `Message`. `state` is `delivered` once the contact ACKed it, or `pending` if it couldn't be reached: the node keeps the message and sends it when the contact shows up (`chat.state` event). Not an error. `reply_to` is a message of this conversation (an error otherwise). **Go:** a contact whose node is older (chat 0.2.0) gets a reply without what it answers, and a sticker as the text `[sticker]` |
| `chat.react` | `{contact, id, emoji}` | `Message`; sets the user's one reaction to that message (0–32 bytes, no control or bidi formatting characters), or removes it with `""`. **Go only** |
| `chat.edit` | `{contact, id, text}` | `Message`; replaces the text of one of the user's own text messages, which shows as edited on both sides. An error for someone else's message, a sticker or a file. **Go only** |
| `receipts.get` | none | `{on: bool}`: whether read receipts are on. **Go only** |
| `receipts.set` | `{on: bool}` | `{on: bool}`. Off by default. While they are on, `chat.read` also tells the contact how far the user read, and the contact's receipts show: an outgoing message they read has `state` `read` in `chat.history`. They only work between two people who both turned them on (ADR 0019). **Go only** |
| `chat.history` | `{contact, before?: hex, limit?: int}` (limit 1 to 1000, default 1000) | `{messages: [Message], more: bool}`, the last messages, oldest first: those older than the message with id `before`, or the newest without it. An answer holds at most 900 KiB of messages (and always at least one, if there is one), so it can hold fewer than `limit`; `more` says that older ones exist: ask again with the first message's `id` as `before`. An unknown `before` is an error. Go keeps history in its store across restarts; Python keeps it in memory |
| `chat.read` | `{contact, id?}` | `{contact: short, unread: int}`; the user saw the conversation up to that message (all of it without `id`). The mark never moves back. Kept by the node (Go: across restarts) and shared by its clients. Nothing goes to the contact, unless the user turned read receipts on (`receipts.set`) |
| `chat.delete` | `{contact, id, for?: "me" or "both"}` | With `for` "me" (the default): `{contact: short, id, deleted: true}`; removes the message from this device only. A pending message or waiting file doesn't go any more; a file on disk stays; the contact keeps their copy. An error if there is no such message, or its file is being sent right now. A resent copy of a deleted message stays deleted. With `for` "both" (**Go only**): `Message`, now `deleted`; one of the user's own messages is replaced by a "deleted" mark here, and the contact's node is asked to do the same. That is a request: a changed client can keep it |
| `chat.search` | `{query, contact?, limit?: int}` (query 1 to 256 bytes; limit 1 to 200, default 50) | `{messages: [Message], more: bool}`, newest first: the messages whose text or file name contains `query`, letter case ignored, in one conversation or in all. Bounded in size like `chat.history`; `more` says that there are others. The node opens its sealed rows one by one; there is no index in plain text |
| `file.send` | `{contact, path, kind?, duration_ms?, clean?}` | `{transfer, name, size, contact, id, state}` when the attempt ends. The file is an item of the conversation from the start (`id` is its `Message`, below). `state` is `delivered`, or `waiting` when the contact couldn't be reached or the transfer broke: the node keeps the item and sends it by itself when the contact shows up (like a pending message, `chat.state` events), which is not an error. An error when retrying can't help: the contact declined (the item is then `failed`), or a transfer of it broke 5 times. Waits up to 10 minutes if the contact's node asks its user first. `kind` is `file`, `image`, `voice` or `video` (default: from `mime`, below); `voice` makes it a voice message. `duration_ms` (0 to 86400000) is the length of a voice message or video. Both go to contacts in the 0.3.0 offer (app-protocol §5.7) and are lost on a 0.2.0 one. `clean: true` sends a photo (JPEG, PNG, WebP) or a video (MP4, MOV) as a copy without its hidden details (where and when it was taken, the camera), kept in the data folder until the contact is removed; one that can't be cleaned is an error and isn't sent. Other files go as they are. The Python node can't clean: with `clean` it refuses photos and videos |
| `file.retry` | `{contact, id}` | like `file.send`; sends a `waiting` or `failed` outgoing file item again now ("try now"), as the same item (`sending` again, with a new `transfer`). An error if the item is not such a file, its file is gone (it becomes `failed`), or it is being sent right now |
| `file.accept` | `{transfer, accept: bool}` | `{transfer, accept}`; answers a `file.offer` event. An error if no such offer is waiting |
| `share.set` | `{path: text or null}` | `{root: text or null}`; shares that folder (null stops sharing) |
| `share.allow` | `{contact, allow: bool}` | `{contact: short, allowed: bool}` |
| `share.status` | none | `{root: text or null, allowed: [Contact]}` |
| `share.stat` | `{contact, path}` | `Entry` from the contact's shared folder |
| `share.list` | `{contact, path?, offset?}` | `{entries: [Entry], more: bool}` |
| `share.get` | `{contact, path}` | `{transfer, name, size, contact, path}`, after FILE_DONE; `path` is where it was saved |
| `events.subscribe` | none | `{}`, then `event` notifications on this connection until it closes |

```
Contact = {node_id: hex, short: text, name: text, verified: bool, online: bool, route?: text, unread: int, portrait: text, picture: hex}
          route (Go only), there while online: "direct", "relay" (another node passes it on) or "tor"
Pending = {short: text, name: text, since_ms: int, expires_ms: int}   (short: the inviter's; name: the one the user gave, "" for none; never the invite itself)
Message = {id: hex, contact: short, outgoing: bool, text: text, sent_at_ms: int, state: text, file?: File,
           reply_to?: hex, sticker?: {pack: int, index: int}, edited?: true, deleted?: true,
           reactions?: {mine?: text, theirs?: text}, lamport?: int}
          state: "pending", "delivered" or "read" (outgoing), "received" (incoming);
                 file items: "sending", then "delivered", "waiting" or "failed" (outgoing), "received" (incoming)
File    = {name: text, size: int, mime: text, path?: text, transfer?: text}
Entry   = {name: text, dir: bool, size: int, mtime: int}
```

`sent_at_ms` is the sender's clock, bounded by the node to 0..253402300799999 (the end of the year 9999), also for messages
stored before. An entry's `size` is at most 2^53-1 and its `mtime` (seconds) at most 253402300799.

A **file item** is a `Message` with `file` set and `text` "": every file sent with `file.send` or received through
FILE_OFFER becomes one, so apps show files in the conversation, in order with the messages. It is local to each node:
nothing about it goes on the wire beyond the transfer itself (app-protocol §5.3), and each side gives it its own `id`
and `sent_at_ms` (the receiver's is when the file arrived). `path` is where the file is on this machine: the sender's
original, or where the receiver saved it. `mime` comes from the name's extension (below; "" when
unknown); apps use it to choose a preview and never trust the content because of it. `kind` is `file`, `image`,
`voice` or `video`: what the sender said in a 0.3.0 offer, or what `file.send` was given, else `image` or `video` when
`mime` starts with that, else `file`. `duration_ms` is there when the sender gave one; like `kind`, it is the sender's
word and nothing checks it against the file. `transfer` links the item to the `file.*` events. A
file still `sending` when the node stops is `waiting` at its next start, and goes when its contact shows up. Files fetched with `share.get` are not items.

### Media types

`File.mime` depends only on the name, so it is the same on every system: the part after the last dot, if the dot is not
the first character, matched without regard to ASCII case in this table. Anything else is "".

| `mime` | Extensions |
|--------|------------|
| `image/jpeg` | `jpg`, `jpeg` |
| `image/png` | `png` |
| `image/gif` | `gif` |
| `image/webp` | `webp` |
| `image/heic` | `heic` |
| `image/heif` | `heif` |
| `image/avif` | `avif` |
| `image/bmp` | `bmp` |
| `image/tiff` | `tif`, `tiff` |
| `image/svg+xml` | `svg` |
| `video/mp4` | `mp4`, `m4v` |
| `video/quicktime` | `mov` |
| `video/webm` | `webm` |
| `video/x-matroska` | `mkv` |
| `video/x-msvideo` | `avi` |
| `video/3gpp` | `3gp` |
| `audio/mpeg` | `mp3` |
| `audio/mp4` | `m4a` |
| `audio/aac` | `aac` |
| `audio/ogg` | `ogg`, `oga`, `opus` |
| `audio/flac` | `flac` |
| `audio/wav` | `wav` |
| `text/plain` | `txt` |
| `text/markdown` | `md` |
| `text/csv` | `csv` |
| `text/html` | `html`, `htm` |
| `application/json` | `json` |
| `application/xml` | `xml` |
| `application/pdf` | `pdf` |
| `application/rtf` | `rtf` |
| `application/epub+zip` | `epub` |
| `application/msword` | `doc` |
| `application/vnd.openxmlformats-officedocument.wordprocessingml.document` | `docx` |
| `application/vnd.ms-excel` | `xls` |
| `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet` | `xlsx` |
| `application/vnd.ms-powerpoint` | `ppt` |
| `application/vnd.openxmlformats-officedocument.presentationml.presentation` | `pptx` |
| `application/vnd.oasis.opendocument.text` | `odt` |
| `application/vnd.oasis.opendocument.spreadsheet` | `ods` |
| `application/vnd.oasis.opendocument.presentation` | `odp` |
| `application/zip` | `zip` |
| `application/gzip` | `gz` |
| `application/x-bzip2` | `bz2` |
| `application/x-xz` | `xz` |
| `application/x-tar` | `tar` |
| `application/x-7z-compressed` | `7z` |
| `application/vnd.rar` | `rar` |
| `application/vnd.android.package-archive` | `apk` |

`unread` counts the incoming messages after the last one marked with `chat.read` (at most 1000).

`online` is what this node knows about its own link to the contact; nothing is announced to anyone. Go: a libp2p
connection to it is open (direct or relayed). Python, which has one connection per stream: a stream with it succeeded
in the last 120 seconds.

### Protection

What encrypts this node's data at rest (ADR 0017), in `node.info`:

- `protection`: `"keyring"` (a key in the system keyring, or the Android Keystore), `"passphrase"` (the user gave one at
  start) or `"none"`. The Go node's identity and store are protected together; Python encrypts only the identity file.
- `keyring_available`: whether `identity.protect` can use the keyring, as seen when the node started: one that is known
  to keep the key across a logout and was unlocked (macOS Keychain, Windows Credential Manager; on Linux the login or
  default collection of GNOME Keyring, KWallet or KeePassXC, ADR 0017). Where it is false, a new node starts with
  `protection: "none"`. Looking makes the keyring ask the user nothing. Always false in Python.
- `backup_made`: whether a backup was ever exported from this node (Go; false in Python).

The keyring entry is named by a random ID in `<data-dir>/keyring.id`, not by the path. A protected node whose key can't be found doesn't start: `belugad` changes nothing, says what helps on stderr and exits
with code **3** (also for a wrong passphrase, and for a keyring that asks to be unlocked and gets no answer in 20 s). Apps that start it can ask for the passphrase and pass it in
`BELUGA_PASSPHRASE`. A node also refuses to start when the identity file is missing next to a store.

Implementation-specific `node.info` fields, for diagnostics and the testbed:

- `links` (Go): `[{contact: short, direct: int, relayed: int}]`, the open connections per connected contact, so a
  client can see whether hole punching replaced a relayed connection.
- `observed` (Python, with `--behind-nat`): the `host:port` addresses the node's relay contacts see for it.
- `punched` (Python): short IDs of contacts reached over a punched direct connection in this session.

`file.send` reads `path` on the node's machine, which is the same machine as the client. The share settings are kept
in `<data-dir>/share.json` (mode `0600`). The nearby choice is kept in the Go store (sealed like the profile) and in
`<data-dir>/settings.json` (Python, mode `0600`). `share.*` paths on a contact's folder use the §5.4 path rules.

## Events

Notifications: `{"jsonrpc": "2.0", "method": "event", "params": Event}`. Every event has `type` and `at_ms`.

| `type` | Extra fields |
|--------|--------------|
| `contact.added` | `contact: Contact` |
| `contact.pending` | `pending: [Pending]`, when the invites the node keeps trying changed (one was kept, redeemed, dropped or cancelled). **Go only** |
| `contact.add_failed` | `short, name, error`: a kept invite ended without a contact (`error` says why: expired, or turned down). **Go only** |
| `contact.removed` | `contact: Contact` |
| `contact.presence` | `contact: short, online: bool`, and `route` as in `Contact`, when this node's link to a contact comes or goes |
| `contact.route` | `contact: short, route: text`, when a contact stays online and its route changes. **Go only** |
| `contact.updated` | `contact: Contact`, when a contact's PROFILE changed its name, portrait or picture |
| `chat.message` | `message: Message`, `name` (incoming), and `unread`, the contact's count with it |
| `chat.read` | `contact: short, unread: int`, when a client marked messages read |
| `chat.deleted` | `contact: short, id, unread: int`, when a message was deleted on this device |
| `chat.sent` | `message: Message`, when the user sent it (usually `pending` until the ACK) |
| `chat.state` | `message: Message`, when an outgoing message changed state (it was delivered) |
| `chat.updated` | `message: Message`, when a message got a reaction, an edit or a delete, from the user or the contact. **Go only** |
| `chat.read_by` | `contact: short, lamport: int`: the contact read every outgoing message whose `lamport` is at most this (receipts on). **Go only** |
| `chat.too_old` | `contact: short, event: "react", "edit", "delete" or "read"`: the contact's node is older and that change didn't go to them. **Go only** |
| `file.offer` | `transfer, contact, name, size`, and `from` (the contact's name): an incoming file above 25 MiB waits for `file.accept`, at most 10 minutes, then is declined |
| `file.started` | `transfer, direction ("out"), contact, name, size, id` (the file item), when an outgoing transfer begins (after the stream to the contact opened), before its first `file.progress` |
| `file.progress` | `transfer, direction ("in" or "out"), done, total` |
| `file.done` | `transfer, direction, contact, name, size`, `id` (the file item; not for `share.get`), and `path` for incoming files. An incoming file item also comes as `chat.message`; an outgoing one as `chat.sent` when it starts and `chat.state` when it ends |
| `file.failed` | `transfer, direction`, `id` for outgoing file items, and `contact` for incoming files (also when the user declined an offer) |

A slow subscriber loses events instead of slowing the node (each subscriber has a bounded queue).

## Errors

| Code | Meaning |
|------|---------|
| -32700 | Parse error |
| -32600 | Invalid request |
| -32601 | Method not found |
| -32602 | Invalid params |
| 1 | Node error: unknown contact, peer unreachable (contact protocol and files; a chat message waits instead), invite rejected, transfer failed. `message` says which |
| 2 | Node error: the file of a file item is no longer on this machine (`file.retry`) |
| 3 | Node error: there is no keyring that can be trusted to keep the key (`identity.protect` without a passphrase); ask for one |
| 4 | Not an error to show as one: `contact.add` couldn't reach the inviter yet, and the node keeps trying (`contact.pending`). **Go only** |

Error messages never contain keys, invite secrets or peer addresses.

## Example

```
→ {"jsonrpc":"2.0","id":1,"method":"chat.send","params":{"contact":"alice","text":"hi"}}
← {"jsonrpc":"2.0","id":1,"result":{"id":"9f…","contact":"3a7c…","outgoing":true,"text":"hi","sent_at_ms":1763400000000}}
```
