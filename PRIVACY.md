# Pagehound Mobile privacy policy

Last updated December 30, 2026

Pagehound Mobile lets you read and listen to books from your Pagehound server on Android, iPhone and iPad. The app has no ads, analytics or automatic crash reporting. It doesn’t send your reading history to the developers.

## On your device

The app saves your server address, account identifiers and session tokens to keep you signed in. Android encrypts this record with a Keystore key. iPhone and iPad use a device-only Keychain entry. The app doesn’t save passwords.

The app saves your library list so you can browse it without a connection. The list covers every book your account can see, including books in your private library and ones you haven’t downloaded. It holds titles, authors, descriptions, series, tags, chapters, collections and library names, along with your ratings, bookmarks, notes and places. The app also saves a small cover for each book, up to 250 MB. This happens for every account, even one that can only stream. The list is replaced each time the app loads your complete library. Books you no longer have access to disappear from it then.

Downloads include covers and book details such as titles, authors, descriptions and narrators. The app keeps these files, the library list, Read Along timing, download settings and saved places in private storage excluded from backups. The list isn’t encrypted by the app itself. It relies on your device’s own storage protection, like the downloads. The apps also save the waveforms of audiobooks you open or have in progress, even if your account can only stream. They fetch the ones in progress on unmetered Wi-Fi while idle. With download permission, iPhone and iPad cache covers and author photos as you browse.

By default, the app downloads EPUBs when permitted and streams audiobooks. Automatic downloads run while the app is open and idle on unmetered Wi-Fi. The app automatically saves Read Along timing once both editions are on the device and it’s charging. Change these defaults in **Account → Downloads**.

Media controls can show the title, author and playback progress on the lock screen. Android Auto, other trusted Android media apps and CarPlay can browse your audiobooks.

## Your Pagehound server

The app sends your username and password over HTTPS to your server. It may ask for local network access to reach it. Your server can see your IP address and requests for the catalog, artwork, waveforms, books and audio. Its operator controls access and decides what data to keep.

The app syncs reading and listening positions, bookmarks and their notes, ratings, collections and preferences. A position can include a section, paragraph, word number or playback time. After reading offline, review your place in **Account → Downloads**. Choose **Use device place** to send it or **Keep server place** to discard it.

Current servers keep you signed in for 90 days after your last online activity. The app sends a short activity update without details of what you tapped or typed. It sends progress separately.

For Read Along, the server matches its audiobook to its ebook. The app requests the analysis status and timing data. It doesn’t use your microphone or analyze narration on your device.

The server receives files you upload, including their names and sizes. Interrupted uploads can leave drafts there. Other readers can see edits to shared books. If you manage accounts, the server receives the usernames, new passwords, roles and library permissions you enter.

## Optional internet connections

**Library tools.** The app searches your library on your device. When you look up metadata or artwork, your server can send search terms such as a title, author or ISBN to Open Library or Audible and fetch images from Open Library or Amazon.

**Themes and Read Along.** Your server can send theme searches and preview requests to Open VSX and download speech models from Hugging Face. The model downloads send no books or audio. These services see the server’s IP address.

**This policy.** When you open this link in the app, GitHub receives the page request and your IP address. The link includes no Pagehound account or book information. See [GitHub’s privacy statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement).

## Deleting data

Choose **Remove** in a book’s downloads to delete a local copy. Seven days after the app last loaded your library from the server, it locks offline access to the library list and downloads. The files stay on your device until you reconnect or sign out.

**Sync before signing out.** Signing out clears the saved login, library list, downloads, cached artwork and waveforms, and unsynced places. Switching accounts clears the previous account’s library list, downloads, covers and waveforms once the app confirms the change. Places it hadn’t sent stay on the device without book titles, and only that account can review them. If the server ends your session or withdraws your access to a library, the app deletes the library list as soon as it learns of it. Losing download permission clears downloads. You keep the library list and waveforms while you can still stream. If the app can’t reach your server at sign-out, the session there can remain active until revoked or expired.

Sign out before deleting the app. A Keychain entry can remain on iPhone or iPad after deletion. A new installation ignores it.

On iPhone and iPad, the app makes a temporary copy when you export a converted book. Signing out leaves exported files where you saved them and keeps your library data on the server. To delete server data, contact your server operator.

## Children

Pagehound Mobile is for a general audience and is not directed at children.

## Contact

For questions about this policy, email [contact@noli.codes](mailto:contact@noli.codes).
