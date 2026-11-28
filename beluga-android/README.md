# Beluga for Android

A Jetpack Compose app around the Go node. The node runs inside the app (`beluga-go/mobile`, bound with gomobile);
the screens call the local API's methods in-process (`Node.call`) and get its events through a listener, so the
phone speaks the same API as the desktop app and the CLI. Plan and limits: `localspace/notes/mobile.md` (private).

## Build and install

```sh
beluga-android/build-core.sh                       # Go core -> app/libs/beluga-core.aar (gomobile, Android NDK)
cd beluga-android && ./gradlew assembleDebug       # -> app/build/outputs/apk/debug/app-debug.apk
./gradlew testDebugUnitTest                         # JVM tests of the logic in core/ (plain JUnit 4)
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

Needs the Android SDK (`local.properties`: `sdk.dir=…`, or `$ANDROID_HOME`), an NDK, JDK 17+ and
`gomobile`/`gobind` (`go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest`).

## What it does today

Welcome (name, first invite), contacts with Balu presence, chat with pending/delivered states, invite as QR code and
share/copy link, add from a link (or a tapped `beluga://invite/…` link), verify (safety number), rename, remove,
send and receive files as items of the conversation: pictures inline with a full-screen viewer (pinch-zoom, Share),
other files with Open/Share, progress in the bubble and Retry when a send failed. Photos are resized (2048 px) and
re-encoded before they go, which removes their metadata (location, camera), under a neutral name; sent copies stay in
the app's storage (a folder per contact, deleted with the contact) for previews and Retry, received files in the app's
internal storage (`files/received`). The identity
passphrase is random and sealed by the Android Keystore; the app has no cloud backup.

Not yet: a foreground service (the node stops when Android ends the app), notifications, QR scanning, and Nearby
(Bluetooth): Android doesn't let apps read their own Bluetooth address, which the `bt:` invite hint needs (ADR 0006
needs a service-UUID variant first).

Type and colour follow the design system (`assets/brand/design-system.md`); `ui/Theme.kt` mirrors `system.json`.
