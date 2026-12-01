---
title: Use the Android app
description: Build and install Beluga on Android, and what it does in the background.
sidebar: { order: 2 }
---

The Android app holds a whole Go node. There is nothing else to install and no account to make. It needs Android 8 or later
on a 64-bit ARM phone.

## Build and install

There is no packaged app yet. You need the Android SDK and an NDK, JDK 17 or later, Go, and gomobile:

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
- **Pictures** show in the conversation, other files open or can be shared on. Photos are made smaller and lose their
  location and camera data before they go; a photo that can't be cleaned isn't sent. Other files go as they are.
- **Settings** has the same themes and wallpapers as the desktop app.

## In the background

The app keeps running when you close it, so that messages arrive: no server can wake your phone for you. Android shows a
small permanent notification for that. You can turn it off in Settings, where you can also let it start with the phone (off
at first). A notification says who wrote, never what. If your phone hides sensitive notifications on the lock screen, the
name is hidden there too.

When the phone is in deep sleep it takes no connections. Messages then wait at their sender until its next try. How much
battery all of this costs hasn't been measured yet.

## What is stored

Your identity, contacts and messages are encrypted with a key in the phone's Keystore, and the app stays out of cloud
backups. Received files are in the app's own storage. There is no way yet to make or restore a recovery file on the phone,
so **uninstalling the app deletes your identity**.

Nearby mode (Bluetooth) isn't available on Android.
