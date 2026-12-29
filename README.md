# Pagehound Mobile

Android, iPhone and iPad clients for a Pagehound v1 server. Open the app, enter an HTTPS server origin, and sign in with one Pagehound account. A bare host or host and port uses HTTPS. Use a trusted certificate. On Android 17 and later the app asks for nearby device access when you connect to a local server. The server must be at the origin root.

Pagehound remembers your sign-in across restarts and updates. After upgrading from build 6 or earlier, sign in once. With a server that supports rolling sessions, your login lasts for 90 days of inactivity. Older servers can still impose their original 30-day limit. You’ll need to sign in again if the session expires or is revoked. If Pagehound can’t reach your server, choose **Retry** or **Open downloads**.

If the catalog changes during a new sign-in, Pagehound retries from the first page. If updates continue, choose **Retry library** to load it again without entering your password. You can also **Sign out** while it loads. The waiting session expires after five idle minutes.

Open **Home** to continue a book or browse recent additions. **Library** includes books, author profiles, numbered series and genres. Switch between covers and rows, filter by library, progress or format, and change the order. **Collections** includes private lists and shared shelves. **Activity** shows server jobs.

The library groups paired editions. Search by title, author or series, open a cover for details, manage bookmarks, or use the open book to read and the headphones to listen. The headphones over a book start **Read with narration**. Long press for the control name. Managers can join or separate editions. **Book options → Read-along settings** shows the server job and its controls. If your places differ, choose which one to start from. Pagehound checks the matching passage before moving the other edition. **Hide marker** turns off the paragraph highlight while the text continues to follow narration. **Separate** keeps the two places independent. The waveform is a time control drawn in the style of the site. It never examines the audio. **Account → Appearance** lists installed themes and synchronizes the five site styles with the same account. A conflicting change needs review before saving.

While online, tap the stars under a book’s cover to set or clear your rating. Paired editions share the rating. Book descriptions and author biographies appear as plain text. The metadata editor keeps the original formatting codes.

Tap the text to show or hide the reading controls and player. Scrolling hides them. During playback they also hide after five seconds of inactivity. With a screen reader active, the controls stay available.

The Android client uses Kotlin, Compose and a Media3 library service. The Apple client uses SwiftUI, AVPlayer and a CarPlay audio scene. The Go package shares the protocol, range reader and map validation. See [the design decision](PLAN.md) and [server probes](docs/API.md).

For edition details, metadata and artwork open **Manage editions**. Open **Account** for your reading defaults, appearance, sessions, downloads and libraries. The server icon next to Account opens **Administration** or **Library tools** when you have access. Uploads, theme installation, EPUB conversion and server management appear there. The account theme pickers show the themes installed on this server. Conversion rates follow the server choices, including **Match source** when available. Advanced functions require a Pagehound server advertising `nativeManage`. The app supports Android 8+ and iOS/iPadOS 18.4+. See the [feature audit and verification limits](docs/Parity.md).

## Downloads

On the phone or tablet go to **Account → Downloads**. These choices apply to this device and the current account. Only users with download permission can save media.

| Switch | Default | When off |
|---|---|---|
| EPUBs | On | Read the current section from the server as you go. |
| Audiobooks | Off | Stream from Pagehound. |
| Read-along timing | On | Request verified timing from Pagehound when you read along. |

Automatic downloads run while Pagehound is open, idle and on unmetered Wi-Fi. Automatic timing also waits for power and both editions to be saved. Streaming alone never saves timing. Open **Book options → Downloads** and choose **Download** for an immediate transfer over the current connection. Timing needs a downloaded pair and a completed server map. Pagehound performs all analysis.

Turn all three off for on-demand use, or turn all three on to save the library as space permits. Turning a switch off keeps existing copies. Choose **Remove** in the same menu to stop using a saved copy. Removed items stay excluded from automatic downloads until you choose Download again. Removing either edition removes that pair’s timing.

On iPhone and iPad, Pagehound loads nearby covers and author portraits as you scroll. With download permission, it automatically keeps up to 512 thumbnails (64 MiB) on this device. Older thumbnails make room for new ones, and book downloads take priority. **Refresh library** checks for changed artwork. Open **Downloads** offline to see saved books with their artwork. Browsing a cover alone doesn’t download the book or add it to the offline library.

If the connection drops while playing or reading a saved book, Pagehound keeps your place on this device. A lost response may mean the server already applied the first save. Retry it in Downloads, then review any newer place. If you were streaming an unsaved audiobook, choose **Open downloads** to switch to your saved books. Check the unsaved time first. Cancel keeps your current session, and **Open without saving** leaves the unconfirmed change behind. The same choice protects you when a save fails as you leave offline mode.

If storage fails, you can still use the server. Try signing in again after freeing space. Removing downloads to repair local storage also discards unsynced places.

**Open downloads** on the sign-in screen or in Downloads opens just the saved editions, without a server connection. Choose **Reconnect** to return online with the saved session. If no session is saved, choose **Sign in to sync** and use the same account. Review saved places in Downloads. You can keep the server place or apply the device place separately for each edition. If the reply was lost, **Retry same save** reuses the exact request. Ratings, edits, bookmarks, job management and matching one edition’s position to the other require an online session.

## What counts as activity

Opening Pagehound or using it while connected restarts the 90-day window on supported servers. This includes reading saved books in the online library. The app batches interactions, sends a final update if you used it in the last ten minutes, and uses successful reading saves and streamed audio when available. The activity request has an empty body. It contains no gesture details or book identifiers.

An idle screen, a background library check and renewing access credentials do not keep a session alive. **Open downloads** remains offline. Choose **Reconnect** to resume online activity. A device without a connection cannot extend the server deadline.

## Session and data boundaries

* The app never saves your password. It keeps one server address, server and account identifiers, and the rotating access and refresh tokens on this device. Apple uses a device-only Keychain item after first unlock. Android uses a Keystore key and an encrypted file excluded from backups. If the server replaces the tokens but the response is lost before the device saves them, sign in again. The full catalog stays in memory.
* **Sign out** removes the device’s downloads and pending places. Switching accounts or losing download permission removes them too. Offline access lasts seven days after verification. When access expires, choose **Reconnect** to renew it with your saved login. Revocations cannot take effect on a disconnected device until it reconnects or the lease expires.
* The private, backup-excluded folder holds saved files, jackets, server timing, the information needed to open those editions, device settings and pending places. A transfer leaves at least 1 GiB free and verifies every track before making a book available. No local import or on-device analysis. Stream-only accounts can listen via the server.
* Car audio shares the same session and waits for the library to open. If a sign-in or offline choice is needed, use your phone while parked. Close a screen to keep listening in the background. Now Playing and media controls share title, author and playback state with the OS.
* Native management uses the same Pagehound login. Only a selected system document can be sent for upload. An interrupted upload can leave a temporary server draft. Check the server before repeating an interrupted publication. A converted copy explicitly exported through Files is independent of the private library and survives sign-out.

## Build

Use Go 1.27 and the tools pinned in the module on each build host. From the project root run

```sh
export GOBIN="$PWD/build/bin"
export PATH="$GOBIN:$PATH"
go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
go test -race ./mobile
```

Regenerate bindings after changing the shared package. Artifacts and generated bindings are ignored by git.

### Android

Requires JDK 21, Android SDK platform 37.2 and build tools 37 and the NDK (tested with 27.1.12297006). Set ANDROID_HOME to the SDK. Supports API 26 and later on arm64-v8a and x86_64.

```sh
scripts/bind android
(cd android && ./gradlew :app:assembleDebug :app:assembleRelease :app:lintDebug)
```

The debug APK is under android/app/build/outputs/apk/debug. Release output is unsigned. The exported media service admits the same UID and trusted media controllers. The public search activity displays a match for confirmation.

### iPhone and iPad

Use a Mac with Xcode and the iOS SDK (tested on Xcode 27). Deployment starts at iOS and iPadOS 18.4 for the Apple app. Open the Xcode project after binding, or build from the project root.

```sh
scripts/bind ios
xcodebuild -project ios/Pagehound.xcodeproj -scheme Pagehound -configuration Debug \
  -destination 'generic/platform=iOS Simulator' -derivedDataPath build/sim build
xcodebuild -project ios/Pagehound.xcodeproj -scheme Pagehound -configuration Release \
  -destination 'generic/platform=iOS' -derivedDataPath build/device CODE_SIGNING_ALLOWED=NO build
```

For a device, use your development team and a matching bundle ID and profile. CarPlay requires [Apple's audio entitlement](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.carplay-audio). When enabled for the app ID and profile, set CODE_SIGN_ENTITLEMENTS to Pagehound/CarPlay.entitlements on the app target. An unsigned build cannot verify this grant.

## Isolated tests

Use only disposable test devices and a disposable server. The fixture script takes a compiled Pagehound server binary and needs Python 3, OpenSSL, ImageMagick with convert, and FFmpeg. It starts a loopback TLS server on port 29432 with fresh temporary state, three short books, two silent MP3 recordings including a two-track audiobook, synthetic server cues and a single-variant Autumn palette. The synthetic user is reader with password synthetic-fixture. Interrupt the script to shut down and remove the temporary state.

```sh
python3 scripts/fixture.py /absolute/path/to/pagehound-server
```

For the expanded library suite append `--library` to the fixture command. Use a server built with its web UI and embedded browser assets. This seeds 14 synthetic ebooks, two recordings, profiles, shelves, reading places and a stream-only guest. Include `PAGEHOUND_LIBRARY_FIXTURE=1` alongside `PAGEHOUND_FIXTURE=1` for these Go tests. The browse and file tests require this larger fixture. File UI tests also require the dedicated test provider described below.

With a server implementing rolling sessions, set PAGEHOUND_ACTIVITY_FIXTURE=1 alongside PAGEHOUND_FIXTURE=1 to check that the new bodyless activity request is accepted.

In a separate terminal set FIXTURE to the directory printed at startup. Run the suites one at a time since they update the same test account.

```sh
PAGEHOUND_FIXTURE=1 SSL_CERT_FILE="$FIXTURE/res/raw/testca.pem" go test -race -count=1 ./mobile
python3 scripts/fixture_appearance.py "$FIXTURE" light autumn same
python3 scripts/fixture_appearance.py "$FIXTURE"
```

Set PAGEHOUND_SLOW_CHECK=1 to include a 92-second inspection timeout check. The second command saves through the website form. The last command reads the website's saved choice. The appearance tests need a server with GET and PUT /v1/appearance.

For Apple picker tests, provide an invented EPUB called Paperboat.epub and a JPEG called Sunlight.jpg in the dedicated simulator’s Probe folder in Files. The EPUB must be distinct from the library. These tests cancel at the server preview. Run only the library, browse and appearance tests if the test provider is absent. Keep the test device free of personal files.

Choose a dedicated Android emulator serial in SERIAL. The optional Gradle property allows the fixture CA only for loopback and the Android emulator host alias 10.0.2.2 in debug builds. Use 10.0.2.2:29432 on Android 17 to exercise both permission outcomes. Build again without the property for normal use.

```sh
adb -s "$SERIAL" reverse tcp:29432 tcp:29432
(cd android && ./gradlew -PfixtureResources="$FIXTURE/res" :app:assembleDebug :app:assembleDebugAndroidTest)
adb -s "$SERIAL" install -r android/app/build/outputs/apk/debug/app-debug.apk
adb -s "$SERIAL" install -r android/app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb -s "$SERIAL" shell am instrument -w codes.noli.pagehound.debug.test/androidx.test.runner.AndroidJUnitRunner
adb -s "$SERIAL" reverse --remove tcp:29432
```

On a dedicated booted Apple simulator set SIM to its UDID. Forward loopback port 29432 if the server is on another host. Copy only the fixture public CA to the Mac. Before each Apple run use the Go fixture command to return to the first chapter and the web command to set Light, Autumn and Same as main. The UI test saves Dark. Delete the test simulator when finished.

```sh
xcrun simctl keychain "$SIM" add-root-cert "$FIXTURE/res/raw/testca.pem"
xcodebuild -project ios/Pagehound.xcodeproj -scheme Pagehound \
  -destination "platform=iOS Simulator,id=$SIM" -derivedDataPath build/sim \
  -parallel-testing-enabled NO -collect-test-diagnostics never test
```

### Catalog recovery

Start a fresh fixture with `--busy` for each recovery test. It adds 600 catalog entries backed by one synthetic EPUB and changes an edition for seven seconds after the first sign-in. Use the same isolated device, CA and forwarding setup as above. Run the recovery test first, with no prior test logins.

* On iOS, select `-only-testing:FlowTests/FlowTests/testCatalogRecovery` and check that the log records a tap on **Retry library**. The same flow also accepts a stable server in the normal suite.
* On Android, add `-e busyCatalog true -e class codes.noli.pagehound.AudioBrowserTest#catalogRecovery` after `am instrument -w`. The test checks for an unpublished session, retries and verifies all 616 editions.

## License

Pagehound Mobile’s original source code is licensed under the [GNU Affero General Public License, version 3 only](LICENSE) (`AGPL-3.0-only`).

The dog and book artwork is excluded from the source code license. Fonts and third-party components retain their own licenses. See [credits and notices](assets/NOTICE).
