# Beluga for Android

A Jetpack Compose app around the Go node. The node runs inside the app (`beluga-go/mobile`, bound with gomobile);
the screens call the local API's methods in-process (`Node.call`) and get its events through a listener, so the
phone speaks the same API as the desktop app and the CLI.

## Build and install

Releases carry two signed APKs, `beluga-android-<version>-arm64.apk` and `beluga-android-<version>-arm.apk` (the release
workflow's `android` job builds with `-PabiSplits=true`, so each carries only its own processor's Go core). A local
build stays one APK with every core `build-core.sh` made. Its key is in the repository secrets `ANDROID_KEYSTORE_B64`, `ANDROID_KEYSTORE_PASSWORD` and `ANDROID_KEY_ALIAS`;
`./gradlew assembleRelease` signs with it when `BELUGA_KEYSTORE` and the passwords are set, and builds unsigned otherwise.
To build and install your own:

```sh
beluga-android/build-core.sh                       # Go core -> app/libs/beluga-core.aar (gomobile, Android NDK)
cd beluga-android && ./gradlew assembleDebug       # -> app/build/outputs/apk/debug/app-debug.apk
./gradlew testDebugUnitTest                         # JVM tests of the logic in core/ (plain JUnit 4)
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

Needs the Android SDK (`local.properties`: `sdk.dir=…`, or `$ANDROID_HOME`), an NDK, JDK 17+ and
`gomobile`/`gobind` (`go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest`).

## What it does today

Welcome (name, first invite), contacts with a Balu each (pose and colour from the ID, paler while offline), chat with pending/delivered states, invite as QR code and
share/copy link, add from a link (or a tapped `beluga://invite/…` link), verify (safety number), rename, remove,
send and receive files as items of the conversation: pictures inline with a full-screen viewer (pinch-zoom, Share),
other files with Open/Share, progress in the bubble and Retry when a send failed. Photos are resized (2048 px) and
re-encoded before they go, which removes their metadata (location, camera), under a neutral name; sent copies stay in
the app's storage (a folder per contact, deleted with the contact) for previews and Retry, received files in the app's
internal storage (`files/received`). The identity
passphrase is random and sealed by the Android Keystore; the app has no cloud backup.

It keeps running when the window is closed (a foreground service, on by default, Settings can turn it off), so messages
arrive and are announced: "New message from Ana", never the text (on a locked screen not the name either, if the
phone hides sensitive notifications there). A message's notification has Reply and Mark as read (`NoticeReceiver`, not
exported; only the reply's intent is mutable, and it names its receiver); a reply that can't go joins the draft. Unread counts are the node's, so they survive a restart. Starting with the phone
is opt-in (the receiver is disabled until then, and again when running in the background is turned off). Settings says when
the phone blocks notifications.

The service's type is `specialUse`: `dataSync` ends after six hours a day on Android 15, and `remoteMessaging` is for a
user's own devices. A store needs the declaration in the manifest reviewed. The app doesn't ask to be exempt from battery
saving: in deep Doze the phone takes no connections, and messages wait at their sender until its next try. While the
window is closed the multicast lock is released. Battery cost, Doze behaviour and the 30-second goal are **not measured
yet** (no phone was attached when this was built).

Not yet: QR scanning, and Nearby
(Bluetooth): Android doesn't let apps read their own Bluetooth address, which the `bt:` invite hint needs (ADR 0006
needs a service-UUID variant first).

Type and colour follow the design system (`assets/brand/design-system.md`); `ui/Theme.kt` mirrors `system.json`.

## Accessibility

What every screen keeps to; `AccessibilityTest` and Android lint (its accessibility checks are errors, but they don't
read Compose) check what can be checked without a phone:

- Icons and pictures have a spoken name, or `null` if the words beside them say the same. Titles are headings.
- An error is a `Problem`: a live region. New messages in the open conversation are announced (`spokenNews`).
- Everything tappable is 48 dp and has a role; what a long press does is also an accessibility action and a key.
- Text screens are a `Page` (scrolls, at most 600 dp wide), button rows are `Buttons` (wrap at 200% text).
- Text meets 4.5:1 in every theme, field edges and focus 3:1. `LocalReduceMotion` turns animations off.

Not checked yet: a run with TalkBack, a hardware keyboard and 200% text on a real phone.
