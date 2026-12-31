<img src="assets/res/drawable-nodpi/pagehound.png" width="88" height="88" alt="A hound resting on an open book">

# Pagehound Mobile

Read and listen to books from your [self-hosted Pagehound library](https://github.com/Pagehound/PagehoundServer) on Android, iPhone, and iPad.

Pagehound matches the audiobook to the EPUB on your server. Choose **Read Along** to follow the text as the audiobook plays. You can start from the book or jump to the current paragraph from the player.

<p align="center">
  <a href="docs/screenshots/home-android.png"><img src="docs/screenshots/home-android.png" width="31%" alt="Android home screen with Bracken ready to resume and a shelf of books in progress"></a>
  <a href="docs/screenshots/book-iphone.png"><img src="docs/screenshots/book-iphone.png" width="32%" alt="Bracken on iPhone in dark mode, with a four-star rating and more books in the Salt Coast series"></a>
  <a href="docs/screenshots/read-along-iphone.png"><img src="docs/screenshots/read-along-iphone.png" width="32%" alt="Read Along in Bracken on iPhone with a green line beside the paragraph being narrated"></a>
</p>

## Get started

[Build the app from source](docs/Build.md) for Android 8+, iOS 18.4+, or iPadOS 18.4+. There are no prebuilt releases on GitHub yet.

Enter your server’s HTTPS address, such as `https://books.example.org`, and sign in with the same account you use in the browser. If you’re starting a new library, [set up Pagehound Server](https://github.com/Pagehound/PagehoundServer#run-it-with-docker-compose) first.

## Downloads

Pagehound streams audiobooks by default and saves EPUBs automatically if your account allows downloads. Open **Book options → Downloads** to save an audiobook. For offline Read Along, save both editions and the timing data.

Your library stays browsable [without a connection](docs/Guide.md#without-a-connection), including books you haven’t downloaded.

[Reader guide](docs/Guide.md) · [Download settings and sync](docs/Guide.md#downloads) · [Android Auto and CarPlay](docs/Build.md#android-auto-and-carplay) · [Privacy policy](PRIVACY.md)

## License

Pagehound Mobile’s original source code is licensed under the [GNU Affero General Public License, version 3 only](LICENSE) (`AGPL-3.0-only`). The dog and book artwork is excluded. See [credits and third-party licenses](assets/NOTICE).
