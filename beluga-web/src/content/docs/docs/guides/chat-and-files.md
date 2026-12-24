---
title: Chat and send files
description: Send messages and files from the command line, and follow what arrives.
sidebar: { order: 4 }
---

This page uses the command line. The [desktop](../desktop-app/), [Android](../android-app/) and
[terminal](../terminal-app/) apps do the same with buttons.

```sh
beluga send alice "hello"           # delivered at once, or waits until alice is online
beluga file alice ./photo.jpg       # streams the file; alice's node verifies it before saving
beluga history alice                # your conversation; "(waiting)" marks messages not delivered yet
beluga events                       # follow incoming messages and transfers live
```

Photos (JPEG, PNG, WebP) and videos (MP4, MOV) go without where and when they were taken. Add `--original` at the end to send
one exactly as it is.

Received files go to the node's downloads folder (`<data-dir>/downloads` unless `--downloads` is set). A file is only
kept if its BLAKE3 hash matches what the sender announced. Names are never allowed to contain path separators, and an
existing file is never overwritten: a numbered copy is created instead.

Files up to 25 MiB arrive on their own. A bigger one waits for you: `beluga events` shows who wants to send what, and
you answer within 10 minutes, or the file is declined.

```sh
beluga accept 3f9c0a1b2d4e5f60     # the ID from the event
beluga decline 3f9c0a1b2d4e5f60
```

Each node also has a limit for incoming file size (4 GiB by default) and declines bigger offers. A contact can send
at most two files to you at once. A file that would leave your disk with less than 256 MiB has to wait.

Add `--json` to any command for machine-readable output, for example `beluga --json events`.

## Shared folder

A node can share one folder, read-only, with the contacts you pick. Nobody can browse it until you allow them.

```sh
beluga share set ~/Shared         # share this folder (nobody can see it yet)
beluga share allow bob            # let bob browse it
beluga share status               # the folder and who may browse it
beluga share deny bob             # stop bob browsing
beluga share off                  # stop sharing altogether
```

On bob's side, browsing and downloading look like this:

```sh
beluga share ls alice             # top level of alice's shared folder
beluga share ls alice photos      # a subfolder
beluga share get alice photos/reef.png
```

Paths are relative to the shared folder, separated by `/`. Symbolic links and special files inside the folder are
hidden and can't be followed, so nothing outside it can be reached. Downloads are checked with BLAKE3 like any other
transfer. Anyone you allow sees the names, sizes and dates of everything in the folder.

## When sending fails

If alice is offline, `send` says so and keeps the message. Your node sends it the moment alice shows up: when they
connect or write to you, when they are heard on the local network, or on the next retry (every few minutes, then
every 15). `beluga events` prints "delivered to alice" when it goes. The message waits on your device only, so your
node has to be running; nobody else holds it for alice.

Files wait the same way: a file whose contact is offline, or whose transfer broke, goes by itself when they are back. A
declined file isn't sent again, and one that broke five times needs `file` again.
