# Build Pagehound Mobile

The [Android app](#android) uses Kotlin, Jetpack Compose and Media3. The [iPhone and iPad app](#iphone-and-ipad) uses SwiftUI and AVPlayer. Both use the [Go client](../mobile) for server requests, audio streaming, downloads and Read Along timing.

## Prepare the shared client

Install Go 1.27 on each build machine. For Android, set up the SDK and NDK listed below. For iOS, use a Mac with Xcode. Run the following commands in the same terminal you’ll use to build the app.

```sh
git clone https://github.com/Pagehound/PagehoundMobile.git
cd PagehoundMobile
export GOBIN="$PWD/build/bin"
export PATH="$GOBIN:$PATH"
go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
go test -race ./mobile
```

The Go module pins both tools. The race tests need a C compiler. Run `scripts/bind` for your platform again whenever you change the Go client. Git ignores the generated bindings.

## Android

Use JDK 21, Android SDK Platform 37.2, Build Tools 37 and the Android NDK. We tested NDK 27.1.12297006. Set `ANDROID_HOME` to your SDK directory. The app runs on Android 8 (API 26) and later on `arm64-v8a` and `x86_64`.

From the repository root, after [preparing the shared client](#prepare-the-shared-client), run

```sh
scripts/bind android
(cd android && ./gradlew :app:assembleDebug)
```

The debug APK is at `android/app/build/outputs/apk/debug/app-debug.apk`. To install it over USB, enable USB debugging and set `SERIAL` to the device serial shown by `adb devices`.

```sh
adb -s "$SERIAL" install -r android/app/build/outputs/apk/debug/app-debug.apk
```

To build the unsigned release APK and run lint, use

```sh
(cd android && ./gradlew :app:assembleRelease :app:lintDebug)
```

## iPhone and iPad

Use a Mac with Xcode and the iOS SDK. We tested Xcode 27. The app runs on iOS and iPadOS 18.4 or later.

After [preparing the shared client](#prepare-the-shared-client), generate the framework and open the project.

```sh
scripts/bind ios
open ios/Pagehound.xcodeproj
```

In Xcode, select the **Pagehound** scheme, choose an iPhone or iPad simulator and press Run. For a physical device, choose your development team and a bundle identifier that matches your provisioning profile.

To check both builds from the command line, run

```sh
xcodebuild -project ios/Pagehound.xcodeproj -scheme Pagehound -configuration Debug \
  -destination 'generic/platform=iOS Simulator' -derivedDataPath build/sim build
xcodebuild -project ios/Pagehound.xcodeproj -scheme Pagehound -configuration Release \
  -destination 'generic/platform=iOS' -derivedDataPath build/device CODE_SIGNING_ALLOWED=NO build
```

The second command produces an unsigned app for build verification.

## Android Auto and CarPlay

Android Auto uses the app’s Media3 library service. The service accepts connections from the app itself and trusted media controllers. Search results opened from outside the app require confirmation before playback.

CarPlay requires [Apple’s audio entitlement](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.carplay-audio). Once the app ID and provisioning profile include that entitlement, set `CODE_SIGN_ENTITLEMENTS` to `Pagehound/CarPlay.entitlements` on the app target. An unsigned build cannot verify the grant. Neither integration has been verified on a vehicle display.

## Development notes

- [Test with a disposable library](Testing.md)
- [Why the apps use native interfaces and a shared client](../PLAN.md)
- [Pagehound API checks](API.md)
- [Feature coverage and test limits](Parity.md)
