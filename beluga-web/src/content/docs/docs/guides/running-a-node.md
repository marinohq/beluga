---
title: Run a node
description: Start a node, choose where it keeps its data, and run several on one machine.
sidebar: { order: 5 }
---

![Balu surfacing from the water](../../../../assets/belu-splash.svg)

The desktop and Android apps start a node by themselves; you need this page for servers, scripts and the terminal app.

A **node** holds your keys and talks to peers. The `beluga` command is a client that controls a running node through
a local socket. Start the node first and leave it running.

```sh
./bin/belugad                 # Go: listens on TCP and QUIC, port 7401
uv run beluga run             # Python: listens on TCP port 7400
```

On first start the node creates an identity in its data directory. Then tell it the name your new contacts should see:

```sh
beluga name "Marino"
```

The defaults are meant to work without changes: your friends help you connect, and your node helps them. Most people
only ever use `--nearby`.

| Option | Go (`belugad`) | Python (`beluga … run`) |
|--------|----------------|-------------------------|
| Bluetooth nearby mode (never discoverable) | `--nearby`, `--bt-channel N` (default 7) | `--nearby`, `--bt-channel N` |
| Data directory | `--data DIR` | `beluga --data DIR run` |
| Received files | `--downloads DIR` | `--downloads DIR` |
| Passphrase for the identity | `--passphrase-file FILE` or `BELUGA_PASSPHRASE` | `--passphrase-file FILE` or `BELUGA_PASSPHRASE` |
| Listen address | `--listen /ip4/0.0.0.0/tcp/7401` (repeatable multiaddr) | `--listen 0.0.0.0:7400` |
| Help your contacts reach each other (you see their IPs and timing, never contents) | on for contacts; `--relay off`, or `--relay any` to help strangers too | on for contacts; `--relay off` |
| Find contacts whose address changed, via the private DHT | on; `--dht=false` to turn off | not available |
| Find contacts on the local network (beacons only your contacts recognise) | on; `--lan=false` to turn off | on; `--no-lan` to turn off |
| Debug logs | `-v` | `-v` |

Options used only for measurements (`--behind-nat`, `--holepunch`, `--upnp`, `--nearby-tcp`, `--advertise`,
`--attach`) are described in the testbed documentation.

### Behind a home router

Nodes get past home routers with help from contacts, never from servers. Go nodes ask the router to forward a port,
punch holes (DCUtR), and otherwise use a relay run by one of your contacts. Python nodes attach to contacts who relay.
Every node relays for its contacts by default, so a friend whose machine is reachable from the internet already helps.
Your node reserves a slot with up to two such contacts and adds the relayed address to your invites and rendezvous
records. A relay only serves its own contacts, so both of you must be its contacts. It sees your IP addresses and when
you talk, never what you say (see the [threat model](../../reference/threat-model/)).

### Nearby mode (Bluetooth)

With `--nearby` a node listens on Bluetooth RFCOMM and adds a `bt:` hint to its invites, so two contacts within about
10 m can chat and send small files with no network at all. Go and Python nodes understand each other here. The
adapter is never made discoverable: the other side dials the address from your invite. That address is a fixed
hardware ID, so turn nearby mode off when you don't need it.

To try it on two Linux laptops with BlueZ, pair them once (`bluetoothctl`, then `pair <MAC>` and `trust <MAC>`),
start both nodes with `--nearby`, exchange an invite while both are online, then turn Wi-Fi off and send a message.

Default data directories: `$XDG_DATA_HOME/beluga` for Go and `$XDG_DATA_HOME/beluga-py` for Python, which fall back to
`~/.local/share/…` on Linux. Without `XDG_DATA_HOME`, the Go node uses `~/Library/Application Support/Beluga` on macOS
and `%LOCALAPPDATA%\Beluga` on Windows. Everything the node knows lives there: delete the folder to delete your identity
and contacts.

## Encrypt your data

A new Go node encrypts your identity key (Argon2id and ChaCha20-Poly1305) and everything else it stores (contacts,
invites, your name and your message history) with a random key that it keeps in your system keyring: GNOME Keyring or
KWallet through the Secret Service, the Keychain on macOS, the Credential Manager on Windows. You don't have to do
anything. Move or copy the data folder only as a whole: `keyring.id` in it names the key. Make a [backup](#back-up-and-restore-go-node): if the keyring is lost, so is the key.

Without a usable keyring (a server, for example), and for a node you set up before, the data isn't encrypted until you
protect it:

```sh
beluga protect                                             # with a key in the system keyring
beluga protect --passphrase-file FILE                      # or with your own passphrase
BELUGA_PASSPHRASE='a long sentence only you know' ./bin/belugad   # then needed at every start
belugad --passphrase-file ~/.config/beluga/passphrase      # or: first line of a file; keep it mode 0600
belugad --remember-passphrase …                            # keep your passphrase in the keyring
belugad --forget-passphrase                                # remove it from the keyring again
```

A protected node whose key can't be found doesn't start and changes nothing: unlock the keyring, give the passphrase,
or restore from a backup into a new data folder. Nobody can recover a passphrase for you.
Even encrypted, the database shows how many contacts and messages it holds. See the
[threat model](../../reference/threat-model/).

## Back up and restore (Go node)

A backup holds your identity, your name, your contacts (with their verified marks) and your message history. Received
files and the shared-folder settings are not in it.

```sh
beluga backup ~/beluga-backup        # prints a recovery code once: write it down, keep it apart from the file
belugad --restore ~/beluga-backup    # on the new device, into an empty data folder; asks for the code
```

The code is the only way to open the backup, and nobody can recover it for you. A restored node starts as the same
Beluga ID, so your contacts reach it without a new invite. Stop the node on the old device first: one identity should
run on one node at a time. The restored data is protected like a new install (above).

## Several nodes on one machine

Give each node its own data directory and port, and pass the same `--data` to the CLI:

```sh
./bin/belugad --data /tmp/alice --listen /ip4/127.0.0.1/tcp/7411 &
./bin/belugad --data /tmp/bob   --listen /ip4/127.0.0.1/tcp/7412 &
./bin/beluga --data /tmp/alice info
```

The control socket is `<data-dir>/api.sock`. Unix socket paths are limited to about 100 bytes, so keep data
directory paths short.
