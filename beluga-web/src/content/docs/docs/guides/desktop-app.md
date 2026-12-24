---
title: Use the desktop app
description: Install Beluga on your computer, add a friend, send files, and protect what is stored.
sidebar: { order: 1 }
---

The desktop app has everything in one window: your contacts, your conversations and your files. It starts a node by
itself and stops it when you quit. If a node is already running for the same data folder, it uses that one and leaves
it running.

![The Beluga window: contacts with a Balu each on the left, a conversation with Bob on the right](../../../../assets/desktop-light.png)

## Install

Releases have packages for Linux, macOS and Windows (see [Install](../../start/install/)). The app is one program:
the node that keeps your contacts and messages runs inside it.

On Windows, open `beluga-desktop-…-windows-amd64-setup.exe`. It installs Beluga and lets contacts on other networks
reach it, so Windows Firewall asks nothing later. `beluga-desktop-…-windows-amd64.exe` is the same app without
installing; Windows Firewall then asks once on first start.

On Linux:

| System | Package |
|--------|---------|
| Ubuntu 24.04, Debian 13 and later | `sudo apt install ./beluga-desktop-…-amd64.deb` |
| Fedora 40 and later | `sudo dnf install ./beluga-desktop-…-amd64.rpm` |
| Arch | `sudo pacman -U beluga-desktop-…-amd64.pkg.tar.zst` |
| Others (glibc 2.39 or later) | the AppImage: `chmod +x beluga-desktop-…AppImage`, then start it. It brings GTK and WebKit; graphics drivers and fonts are your desktop's |

The packages bring the node (`belugad`), the command line (`beluga`) and the terminal app (`beluga-tui`) too.

On macOS, unpack `beluga-desktop-…-macos-arm64.tar.gz` and move **Beluga** to Applications. It is one app with the
node inside. The app isn't signed yet, so the first time macOS stops it: open **System Settings › Privacy & Security**
and choose **Open Anyway**. For the terminal app and the command line, get `beluga-…-darwin-arm64.tar.gz` too.

## Your first friend

1. Choose the name your friends will see. You can change it later in **Settings > You**, and pick your picture there:
   one of the Balus in a colour, or a photo of yours. A photo becomes a small square on your computer first, without its
   location or camera data. Contacts see your new name and picture the next time they're connected.
2. **Invite** makes a link that works once. Send it over a channel you trust, or show its QR code.
3. Or paste a link you were sent under **Add contact**.
4. **Verify** shows your safety number. Compare it with your friend, in person or on a call. A ✓ says you did.

Each contact gets a Balu of their own, so you can tell people apart quickly. It proves nothing: only the safety number
does. Paler with an empty dot means offline. Messages and files for someone offline wait on your computer and go when
they come back.

## Files

Drop a file on the conversation, or use the paper clip. Pictures show in the conversation, and videos (MP4, WebM) play
there when you press play: nothing of them is loaded before. Files up to 25 MiB arrive on
their own; for a bigger one you choose **Accept** or **Decline**. A program asks you to look twice: open it only if you
expected it.

Photos and videos go without their hidden details: where and when they were taken, and on what camera. The app sends
a cleaned copy (JPEG, PNG, WebP, MP4, MOV) and leaves your original as it is. The picture itself doesn't change.

## Protect this computer

New installs lock your messages and contacts with a key in your system's password store. **Settings > Protection** says
how it stands, and saves a **recovery file** with a code to write down. Files you send or receive are not locked: they
stay ordinary files.

If the key can't be had, the window says so and offers the ways back in.

![The locked screen: Balu under water guards a lock, beside "Welcome back" and the button "Try again"](../../../../assets/desktop-locked.png)

## Make it yours

**Settings > Appearance** has light and dark themes, wallpapers, bubble shapes and text sizes, and **Make your own
theme**. **Reduce motion** turns every animation off.

![The same window in the dark theme](../../../../assets/desktop-dark.png)

## Notifications

While the window is in the background, a notification says who wrote, never what. Each contact has one, which counts.
Click it to open that conversation.
