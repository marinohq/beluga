---
title: Use the Android app
description: Build and install Beluga on Android, and what it does in the background.
sidebar: { order: 2 }
---

The Android app holds a whole Go node. There is nothing else to install and no account to make. It needs Android 8 or later
on an ARM phone (64- or 32-bit, which is nearly every phone).

## Install

Download `beluga-android-<version>-arm64.apk` from the [download box on the home page](../../../#download) or from the
newest [release](https://github.com/marinohq/beluga/releases). That's the one for nearly every phone; an older phone
with a 32-bit processor needs `beluga-android-<version>-arm.apk` (releases up to 0.1.0-alpha.2 had a single
`beluga-android-<version>.apk` for both). Beluga isn't in a store yet, so the first time your phone asks whether your
browser may install apps. Allow it for this one install.

Every release is signed with the same key, so later versions install over this one and keep your identity. To check that
the file is ours, its signing certificate's SHA-256 fingerprint is:

```text
FF:D2:99:97:C8:D0:3A:A5:AF:AE:24:B4:57:A8:E2:07:F3:4A:F9:01:39:91:0A:D0:E8:7B:D0:0C:10:E7:81:E0
```

(`apksigner verify --print-certs beluga-android-<version>-arm64.apk` shows it; `SHA256SUMS` in the release has the file's own
checksum.)

If a download screen covers the whole page and stays there, the page was opened inside another app (an in-app browser,
as GitHub's or a chat app's). Open the page in your browser itself: there the download runs in the background, and the
notification installs it when it's done.

## Build it yourself

You need the Android SDK and an NDK, JDK 17 or later, Go, and gomobile:

```sh
go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest
beluga-android/build-core.sh                  # the Go node, as a library
cd beluga-android && ./gradlew assembleDebug
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

## Use it

- **Add a friend:** show your invite as a QR code or share the link. A `beluga://invite/…` link that you tap opens in the
  app. It can't scan codes itself yet, but the phone's camera app can read one and open the link.
- **Verify** them by comparing the safety number, in person or on a call.
- **Pictures** show in the conversation, and **videos** play there when you tap them; other files open or can be shared
  on. Photos are made smaller and lose their location and camera data before they go; a photo that can't be cleaned
  isn't sent. Videos go without the place and time they were recorded. Other files go as they are.
- **Links** to web pages open in your browser when you tap them, after Beluga names the site. Known
  trackers, such as `utm_source`, are taken off first. It never loads a preview.
- **Settings** has the same themes and wallpapers as the desktop app.
- **Your picture** is in Settings too: one of the Balus in a colour, or a photo from the system photo picker, which shows
  Beluga only the photo you pick. It becomes a small square on your phone first, without its location or camera data.

## In the background

The app keeps running when you close it, so that messages arrive: no server can wake your phone for you. Android shows a
small permanent notification for that. You can turn it off in Settings, where you can also let it start with the phone (off
at first). A notification says who wrote, never what. If your phone hides sensitive notifications on the lock screen, the
name is hidden there too. You can reply from the notification or mark it as read; a locked phone asks to be unlocked first
(Android 12 and newer).

When the phone is in deep sleep it takes no connections. Messages then wait at their sender until its next try. How much
battery all of this costs hasn't been measured yet.

## What is stored

Your identity, contacts and messages are encrypted with a key in the phone's Keystore, and the app stays out of cloud
backups. Received files are in the app's own storage. There is no way yet to make or restore a recovery file on the phone,
so **uninstalling the app deletes your identity**.

Nearby mode (Bluetooth) isn't available on Android.
