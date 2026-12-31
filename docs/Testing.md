# Testing Pagehound Mobile

Follow the [build instructions](Build.md) for your platform first. The shared Go tests run without a server unless you set one of the fixture flags below.

```sh
go test -race ./mobile
```

## Start a test library

Use a disposable server and a dedicated emulator or simulator. The tests change account settings, reading positions and library data. Keep personal files off the test device.

You need Python 3, OpenSSL, ImageMagick with `convert`, FFmpeg and a compiled [Pagehound Server](https://github.com/Pagehound/PagehoundServer) binary with its web assets. From the mobile repository root, run

```sh
python3 scripts/fixture.py /absolute/path/to/pagehound-server --library
```

The script starts a temporary HTTPS server at `127.0.0.1:29432` and prints its working directory. The sample account is `reader` with password `synthetic-fixture`. Press Ctrl-C when finished to stop the server and remove its temporary state.

The expanded library has 14 EPUBs, two audiobooks, author profiles, series, shelves and a stream-only guest. The two-track recording of *Bracken* is a hum that rises and falls, so it has a waveform on Pagehound Server 0.1.3 and later. *Signals* is silent and shows an even line. *Bracken* also has Read Along timing data. Omit `--library` for the smaller three-EPUB library when testing basic playback. Use the expanded library for browsing and the commands below.

## Check the server connection

In a second terminal, set `FIXTURE` to the directory printed by the script. Run one suite at a time because the tests share an account.

```sh
export FIXTURE=/path/printed/by/the/script
PAGEHOUND_FIXTURE=1 PAGEHOUND_LIBRARY_FIXTURE=1 PAGEHOUND_ACTIVITY_FIXTURE=1 \
  SSL_CERT_FILE="$FIXTURE/res/raw/testca.pem" go test -race -count=1 ./mobile
```

Omit `PAGEHOUND_LIBRARY_FIXTURE` for the smaller library. Omit `PAGEHOUND_ACTIVITY_FIXTURE` on servers without rolling sessions. Add `PAGEHOUND_SLOW_CHECK=1` to exercise the 92-second upload inspection timeout.

To check appearance sync, set the test account to Light, Autumn and Same as main on the website. The second command reads the saved settings. The server needs GET and PUT support for `/v1/appearance`.

```sh
python3 scripts/fixture_appearance.py "$FIXTURE" light autumn same
python3 scripts/fixture_appearance.py "$FIXTURE"
```

## Android

Set `SERIAL` to the dedicated emulator’s serial from `adb devices`. The `fixtureResources` property makes the debug app trust the temporary certificate only at `127.0.0.1` and `10.0.2.2`. Build without that property for normal use.

```sh
adb -s "$SERIAL" reverse tcp:29432 tcp:29432
(cd android && ./gradlew -PfixtureResources="$FIXTURE/res" :app:assembleDebug :app:assembleDebugAndroidTest)
adb -s "$SERIAL" install -r android/app/build/outputs/apk/debug/app-debug.apk
adb -s "$SERIAL" install -r android/app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb -s "$SERIAL" shell am instrument -w codes.noli.pagehound.debug.test/androidx.test.runner.AndroidJUnitRunner
adb -s "$SERIAL" reverse --remove tcp:29432
```

To check the local network permission prompt on Android 17 or later, connect to `10.0.2.2:29432` in the emulator. Try both allowing and denying access.

## iPhone and iPad

Set `SIM` to the UDID of a dedicated, booted simulator. If the test server runs on another host, forward loopback port 29432 to that host and copy only the public fixture certificate to the Mac. Set `FIXTURE` on the Mac so the certificate is at the path below.

```sh
xcrun simctl keychain "$SIM" add-root-cert "$FIXTURE/res/raw/testca.pem"
```

Before each run, use the [server checks](#check-the-server-connection) to reset *Bracken* to the first chapter and set the website appearance to Light, Autumn and Same as main. The appearance test changes it to Dark.

The following selection covers the library, browsing, cover loading and appearance without requiring files in the simulator’s document picker.

```sh
xcodebuild -project ios/Pagehound.xcodeproj -scheme Pagehound \
  -destination "platform=iOS Simulator,id=$SIM" -derivedDataPath build/sim \
  -parallel-testing-enabled NO -collect-test-diagnostics never \
  -only-testing:FlowTests/ArtworkTests \
  -only-testing:FlowTests/WaveformTests \
  -only-testing:FlowTests/FlowTests/testWaveformSeeking \
  -only-testing:FlowTests/FlowTests/testNavigationAndBookOptions \
  -only-testing:FlowTests/FlowTests/testPlayerReadingModes \
  -only-testing:FlowTests/FlowTests/testLibrary \
  -only-testing:FlowTests/FlowTests/testBrowse \
  -only-testing:FlowTests/FlowTests/testCoverScroll \
  -only-testing:FlowTests/FlowTests/testAppearance test
```

For the full suite, create a folder named `Probe` in the simulator’s Files app. Put a new test EPUB named `Paperboat.epub` and a test JPEG named `Sunlight.jpg` in it. The EPUB must be distinct from those on the server. Remove the `-only-testing` options and leave `test` at the end of the command. The picker tests cancel at the server preview. Delete the dedicated simulator when you finish.

## Offline library

`scripts/outage.py` puts a connection that can fail in front of the fixture. Start it next to the fixture. It listens on `127.0.0.1:29434`, and the tests switch it through port 29435.

```sh
python3 scripts/outage.py
```

- **iOS** — Select `-only-testing:FlowTests/FlowTests/testOfflineLibrary`. If the server runs on another host, also forward ports 29434 and 29435. The test is skipped when the script isn’t running.
- **Android** — Run `adb reverse` for ports 29434 and 29435 too. Clear the app’s data, then add `-e outage true -e class codes.noli.pagehound.OfflineLibraryTest` after `am instrument -w`. Run it alone.

To measure large libraries, run `go test ./mobile -v -run LargeSaved`. It prints the file size, the time to save and open 1,000 and 5,000 books, and the longest lock.

## Several files of one book

Start a fresh fixture with `--library --copies`. The server must be 0.1.7 or later. It adds *The Tall Tower*: two EPUB files with the same text, one joined to an audiobook in a second library.

- **iOS** — Select `-only-testing:FlowTests/FlowTests/testTwoFilesOfOneBook`. With `scripts/outage.py` running, it also checks the saved library offline.
- **Android** — Add `-e class codes.noli.pagehound.OneBookTest` after `am instrument -w`.

Both change places and collections, so start a new fixture for each.

## Waveforms

Both apps check the same input and bar heights as the web player, through the compiled Go client. The test is `SharedWaveformTest` on Android and `WaveformTests` on iOS. The bar sizes in `Waveform.kt` and `Waveform.swift` must stay equal.

To see a waveform arrive during playback, stop the app and delete the `PagehoundOffline.waves-…` folder from its private storage. In the fixture’s `library.sqlite`, set `levels` to null in the `native_waveforms` row for *Bracken*. Start playing it, then put the levels back. The bars should replace the even line within 30 seconds, without moving the playhead.

Servers after 0.1.3 also report waveform progress. To see each state in **Activity** and the player, edit the fixture’s `library.sqlite` while the app is open. A null `levels` with the current time in `tried` is a failure. Zero in `tried` puts the book back in the queue. Set `hours` to `night` or `late` in `server_options`, whichever excludes the current UTC hour, to pause the queue.

## Changing window size

Use the expanded test library. In Library, check Books, Authors, Series and Genres on a phone and tablet. Each option should have one accessible name, and only the current one should be selected. When all four names fit beside the icons on a wide screen, the category menu becomes a row of tabs. Try larger text, then a narrower window. Enter a search, choose the same category and check that it stays. Open Activity, visit a job and go back twice. The query should still be there. Change categories and check that the query clears.

For the Read Along prompt, use *Bracken* with independent saved places. Keep the ebook in the first section and pause the recording at 36 seconds, inside the gap in the test timing. With **Ask me** selected, start Read Along on Home. Rotate a large phone to landscape and back while the choice is open. Check that both starting positions are still offered. Cancel or tap outside the popover. Neither position should move. Repeat from the Android player.

## Catalog recovery

Start a fresh fixture with `--busy` in place of `--library` for each recovery test. Use the new certificate and the same device setup as above. Run this test before signing in or running any other checks. The fixture adds 600 entries backed by one synthetic EPUB and changes an edition for seven seconds after the first sign-in.

- **iOS** — Select only `-only-testing:FlowTests/FlowTests/testCatalogRecovery` and check the log for a tap on **Retry library**. The test also accepts an ordinary stable server.
- **Android** — Add `-e busyCatalog true -e class codes.noli.pagehound.AudioBrowserTest#catalogRecovery` after `am instrument -w` in the Android command. The test checks that the app waits to publish the session, retries and loads all 616 editions.
