---
title: Add a contact
description: Create a one-time invite and redeem it on the other device.
sidebar: { order: 3 }
---

Beluga has no usernames or directory. You add someone by giving them an **invite**, a link that carries your public
key, your current addresses and a one-time secret.

On your device:

```sh
beluga invite             # valid for 24 hours; --ttl SECONDS to change
```

Send the printed `beluga://invite/…` link to your friend over a channel you trust, or show it as a QR code in person.
On their device:

```sh
beluga add 'beluga://invite/…'               # named the way you named yourself (beluga name)
beluga add 'beluga://invite/…' --name alice  # or pick the name yourself
```

### Your friend doesn't have Beluga yet

Send the invite as a web address instead: `beluga invite --web`, or **Copy as a web address** in the desktop app. It opens
a page that helps them install Beluga and then hands over the invite. The invite is in the part of the address after
`#`, which their browser doesn't send to the website. The website's host does see that someone opened the page, so use
the normal link or the QR code when your friend already has Beluga.

![Balu celebrating with confetti](../../../../assets/belu-party.svg)

Their node connects to yours, checks that you hold the key in the invite, and presents the secret. Your node accepts
it once, and from then on each of you is the other's contact. Each side also learns the name the other chose for
themselves and uses it, unless you already gave that contact a name. If two contacts pick the same name, the second
one becomes "Sam 2".

:::caution[An invite is a bearer token]
Whoever redeems an invite first becomes your contact and can call themselves anything, even the name of the friend
you meant to invite. The link also reveals your current network addresses. Don't post invites publicly. If one leaks
before it is used, it expires on its own; create a new one.
:::

### Verify your contact

To be sure the contact is really your friend, compare your **safety number** with them, in person or on a call:

```sh
beluga verify alice         # shows 60 digits; your friend runs the same for you
beluga verify alice --yes   # every digit matched: mark alice verified
```

You both see the same number, made from your two keys. If someone else used the invite, or sits between you, their key
is different, so the numbers won't match. Then remove that contact (`beluga remove alice`, which also deletes your
conversation) and swap a new invite in person. Verified contacts are marked in `beluga contacts`. `--undo` takes it
back.

```sh
beluga contacts           # list contacts by name
beluga info --verbose     # your Beluga ID, keys and addresses, when you need them
```

You can refer to a contact by name or by the first four or more characters of its Beluga ID.
