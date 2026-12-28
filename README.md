# Pagehound Mobile

Android, iPhone and iPad clients for a Pagehound v1 server. Open the app, enter an HTTPS server origin, and sign in with one Pagehound account. A bare host or host and port uses HTTPS. Use a trusted certificate. On Android 17 and later the app asks for nearby device access when you connect to a local server. The server must be at the origin root.

If the catalog changes during sign-in, Pagehound retries from the first page. If updates continue, choose **Retry library** to load it again without entering your password. You can also **Sign out** while it loads. The waiting session expires after five idle minutes.

Open **Home** to continue a book or browse recent additions. **Library** includes books, author profiles, numbered series and genres. Switch between covers and rows, filter by library, progress or format, and change the order. **Collections** includes private lists and shared shelves. **Activity** shows server jobs.

The library groups paired editions. Search by title, author or series, open a cover for details, rate a work, manage bookmarks, or choose **Read** or **Listen**. Managers can join or separate editions. **Read along** shows the server job and the available controls. For a paired book, choose **Read with narration**. If your places differ, choose which one to start from. Pagehound checks the matching passage before moving the other edition. **Hide marker** turns off the paragraph highlight while the text continues to follow narration. **Separate** keeps the two places independent. The waveform is a time control drawn in the style of the site. It never examines the audio. **Account → Appearance** lists installed themes and synchronizes the five site styles with the same account. A conflicting change needs review before saving.

The Android client uses Kotlin, Compose and a Media3 library service. The Apple client uses SwiftUI, AVPlayer and a CarPlay audio scene. The Go package shares the protocol, range reader and map validation. See [the design decision](PLAN.md) and [server probes](docs/API.md).

For edition details, metadata and artwork open **Manage editions**. Open **Account** for reading defaults, libraries, server uploads and permission-dependent tools. Advanced functions require a Pagehound server with scoped tools sessions. The app supports Android 8+ and iOS/iPadOS 18.4+. See the [feature audit and verification limits](docs/Parity.md).

## Session and data boundaries

* Authentication, draft settings, active catalog, section text and stream buffers live in memory. There is no saved sign-in. Closing a screen can leave background playback running. Signing out stops playback and closes the session. After process termination sign in again on the phone while parked. Media controls and Now Playing expose the title, author and playback state to the OS.
* Only Pagehound can supply content, positions, themes and read-along timing. There is no local import, offline queue or media cache. The app requests byte ranges for EPUBs and audio. Reading uses linear EPUB text and needs the server's download grant. Stream-only users can play audio. An unavailable map, missing match or failed text check leaves the text readable without a marker.
* Updates use revision checks. Conflicts and uncertain writes require a refresh. Unexpected termination or network loss may lose recent unconfirmed progress. A server without the appearance endpoint keeps the system light or dark palette. Device time zone suffices for Day & Night.
* Advanced tools use a private session of the same server. Only a user-selected system document can be sent for upload. A stopped process may leave an unpublished draft on the server for up to the idle timeout. Check the server before repeating an interrupted publication.
* Android Auto browses the audio library through Media3. CarPlay uses Apple's list and Now Playing templates. A new process has no credentials. Both surfaces direct the driver to sign in on the phone while parked.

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

Use a Mac with Xcode and the iOS SDK (tested on Xcode 27). Deployment starts at iOS and iPadOS 18.4 for native WebKit file-panel denial. Open the Xcode project after binding, or build from the project root.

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

See [artwork, typography and data credits](assets/NOTICE).
