# Reading and listening with Pagehound

[Connect](#connect-to-your-library) · [Read Along](#read-along) · [Downloads](#downloads) · [Sync your place](#sync-your-place) · [Account and privacy](#account-and-privacy)

## Connect to your library

Enter the address you use for Pagehound in a browser, such as `https://books.example.org` or `books.example.org:8080`. The app uses HTTPS even if you omit the scheme. Your device must trust the server certificate. The server must run at the root of the address. A path like `/books` won’t work.

Use your Pagehound username and password. An account with streaming access can listen to audiobooks. Reading EPUBs, using Read Along and saving books require download permission.

- **Android asks for nearby device access.** On Android 17 or later, grant this permission to connect to a server on your local network.
- **The library changes during sign-in.** Pagehound retries automatically. If the server is still updating, choose **Retry library** within five minutes to continue without re-entering your password.
- **The server is unreachable.** Choose **Retry** or **Reconnect** to try again. If your library was saved on this device, choose **Open offline library** to browse it and use your downloads.

## Find a book

**Home** shows where you left off and what’s new. Open **Collections** for your own lists and shelves shared with you.

In **Library**, tap the heading to choose **Books**, **Authors**, **Series** or **Genres**. On wider screens these choices appear side by side. Use the filters beside Search to choose a library, format, reading status or sort order. **Clear filters** removes the format and progress filters. Your search, library and sort order stay in place. The three-dot menu switches between covers and a list and lets you refresh the library.

Under each title, an open book means ebook and headphones mean audiobook. Paired editions show both icons, also offline.

If your library has several files of the same book, it still shows once. On servers from 0.1.7, that includes EPUB files with the same text. Another translation stays a separate book. The book’s page lists every file under **Editions**. Choose one to open its own page, where you can read or download it. Each file keeps its own place, bookmarks and rating. The file joined to an audiobook comes first, then the one you opened last. **Continue** always opens the file you were in.

<img src="screenshots/editions-android.png" width="280" alt="The page of The Tall Tower on Android. Under the buttons, Editions lists an ebook with an audiobook, the audiobook, and a second ebook file that opens on its own page.">

Open a title and tap the book to read or the headphones to listen. Long press a reading or navigation icon for its name. Wider layouts show names beside the icons. Tap the stars under the cover to rate the book or clear your rating. The rating applies to both editions.

Tap the text to show or hide the reader controls. Scrolling hides them. During Read Along they disappear after five seconds. With a screen reader active, the controls stay available. Tap the books beside Back to go straight to **Library**. Leaving the reader or player keeps audio playing or paused as you left it. **Stop listening** closes the player.

Open **Contents** to find text or jump to a section. In the player, drag across the waveform to seek or choose a chapter. The waveform shows how loud the recording is from start to finish. Until your server has measured a book, and on servers older than 0.1.3, you’ll see an even line that works the same way. On newer servers, a short note under the line says whether the waveform is being drawn, is waiting, or couldn’t be drawn. **See progress** opens **Activity**. Tap the bookmark ribbon in either view to revisit a saved place or choose **Add bookmark here**.

## Read Along

Tap the headphones over an open book to start **Read Along**. You can switch between **Read**, **Listen** and **Read Along** from the book, player or reader. **Read** pauses narration. **Both formats** in Library means the book has an ebook and an audiobook. They need a match before you can read along.

If you’ve read ahead of the narrator, choose **Start at reading position** to move the audio forward. Choose **Start at listening position** to return to the passage you last heard. Pagehound checks for a match before moving the other edition. If the recording skips that passage, try a nearby paragraph.

A line beside the text marks the current paragraph. Tap the text and choose **Hide marker** to turn it off. In **Book options → Read Along settings**, choose **Ask me**, **Keep together** or **Keep separate** for this book. You can change the default in **Account**.

### See what the server is working on

<img src="screenshots/activity-android.png" width="280" alt="Activity on Android. A summary counts the audiobook waveforms above Bracken, listed once with its waveform and Read Along analysis.">

Tap the segmented clock at the top of Home, Library or Collections to open **Activity**. Each book appears once, with its Read Along analysis, conversions and waveform together. The line at the top counts the audiobook waveforms that are ready. If a recording couldn’t be read, the server queues another try after about a day. With analysis permission, choose **Try again** to put it next in line.

### When Read Along isn’t ready

1. Check that the EPUB and audiobook appear together. A library manager can join them if they are separate entries.
2. Open **Book options → Read Along settings**. Choose **Analyze editions** or **Request analysis**, depending on your permissions.
3. Open **Activity** to follow it. You can read or listen while the server matches the recording to the text.

On supporting servers, you can cancel your own request from the book or **Activity**. Choose **Cancel request** while awaiting approval or **Cancel analysis** once approved. Managers can also pause and resume analysis. Canceling a job or choosing **Separate editions** affects everyone who uses that pair.

## Without a connection

Pagehound saves your library on the device each time it loads completely. If the server doesn’t answer within a few seconds when you open the app, your saved library opens instead. Home, Library, search, filters, series and collections all work, with covers, places, ratings and waveforms. This includes accounts that can only stream.

<img src="screenshots/offline-android.png" width="280" alt="Home on Android without a connection. A line at the top says when the library was loaded, next to Reconnect. Bracken shows its cover and waveform.">

The line at the top says when the library was last loaded. Books you’ve downloaded open as usual. Others show **Connect to read or listen** on their page. Ratings and collections are read-only until you reconnect.

When the server is back, Pagehound loads the new library and switches to it where you are. It waits while you read, listen or edit, and until a paused audiobook has rested for a minute. To switch right away, choose **Reconnect**. If you listened or read offline, you continue from the place on this device. [Review it](#sync-your-place) in Downloads to send it to the server.

Offline access lasts seven days from the last complete load. After that, or if your access to a library changes, connect again first. The app needs a little free space to save the list. If storage is full, or right after an update from an older version, only your downloads are available offline until the next successful load.

If you listened offline and one edition of a pair is waiting for review, its companion also asks you to review saved places before you change its progress.

Small covers take up to 250 MB, enough for about 5,000 books. They’re saved as you browse, and the rest follow on unmetered Wi-Fi while the app is open and idle. Books without a saved cover show their title. Author photos you haven’t seen may be missing.

## Downloads

In **Account → Downloads**, choose what to save automatically for this account on this device.

| Item | Automatic downloads | When you use the server on demand |
| --- | --- | --- |
| EPUBs | On by default | Load sections as you read |
| Audiobooks | Off by default | Stream as you listen |
| Read Along timing | On by default | Fetch timing during Read Along |

Automatic transfers run while Pagehound is open and idle on unmetered Wi-Fi. Timing also needs a charger, both editions on the device and completed server analysis. Streaming an audiobook alone won’t save its timing.

### Prepare for a trip

1. Open **Book options → Downloads**. Choose **Download** beside the EPUB or audiobook to start immediately on your current connection.
2. To use Read Along offline, save both editions, then download **Read Along timing**. Wait until all three show **Downloaded**.
3. Choose **Open offline library** in **Account → Downloads** to check what’s available offline. The Downloads screen shows when access expires.

Each complete load of your library renews offline access for seven days. Use **Reconnect** to renew it. Without a saved session, choose **Sign in to sync** and use the same account.

You can read, listen and use Read Along offline. To match a new position between editions, change bookmarks or ratings, edit a book or manage analysis, reconnect to the server.

### Manage storage

Turning off automatic downloads keeps existing copies. Choose **Remove** on a book to free space. It stays out of automatic downloads until you choose **Download** again. Removing either edition also removes its Read Along timing.

Pagehound reserves at least 1 GiB of free space for transfers and checks each track before making an audiobook available. If storage fails, you can keep using the server. Free some space and sign in again. Removing downloads to repair storage discards unsynced progress.

On iPhone and iPad, Pagehound loads nearby covers and portraits as you scroll. With download permission, it keeps up to 512 thumbnails or 64 MiB, whichever comes first. It removes older thumbnails to make room for books. **Refresh library** checks for changed artwork. A cached cover alone doesn’t make a book available to read offline.

A downloaded audiobook keeps its waveform for offline use. The app also saves the waveforms of audiobooks you open or have in progress, even if your account can only stream. They take up to 200 MB, enough for about 2,000 long books. After that, the ones you haven’t opened for longest go first.

## Sync your place

Open **Manage editions** to mark an edition finished or unfinished while keeping your place. Older servers may move playback to the end. The app warns you before that happens. **Reset progress** clears one edition’s place. **Reset both editions** clears both places. Either way, your bookmarks stay.

Pagehound saves your progress on the device while you’re offline. After reconnecting, open **Account → Downloads → Places on this device**. Review each edition separately.

- **Use device place** sends the position you reached offline to the server.
- **Keep server place** keeps the position already on the server.
- **Retry same save** resends an unconfirmed save. If you continued reading after the connection dropped, review the newer position once the first save is confirmed.

If the connection drops during streaming, an unsaved audiobook won’t appear in your downloads. Check the last playback time before switching. **Cancel** keeps the current session open. **Open without saving** or **Leave without saving** discards the unconfirmed change.

## Account and privacy

Read the [privacy policy](../PRIVACY.md) to see what stays on your device and what goes to your server. Open it from the sign-in screen or **Account**.

**Account** holds reading defaults, appearance, sessions, downloads and libraries. In **Appearance**, choose from the themes installed on your server. If another device changes the same preference, review that change before saving.

Pagehound remembers one account across restarts and updates. Current servers keep you signed in for 90 days after your last online activity. Opening or using the connected app renews that window, including when you read a saved book. An idle screen, a background check and offline reading don’t renew it. Older servers may require sign-in after 30 days. Upgrading from mobile build 6 or earlier requires one new sign-in.

The app batches activity updates. The session activity request carries no book identifiers or gesture details. Reading progress and audio requests go to your server separately.

The app stores your server address, account identifiers and rotating session tokens. It never saves your password. Apple devices use a device-only Keychain item available after first unlock. Android protects an encrypted file with a Keystore key. If the device misses a replacement token or the server revokes the session, sign in again.

The app keeps your library list, saved editions, artwork, waveforms, timing, download settings and pending progress in private storage excluded from backups. It deletes the list when you sign out, switch accounts or lose access.

**Sync before signing out.** Signing out, switching accounts or losing download permission removes saved books. Signing out also removes pending progress. A disconnected device learns about revoked access when it reconnects. Its offline access also expires at the end of the seven-day window.

### Car audio

Android Auto and CarPlay use the account open on your phone. Sign in or open downloads on the phone while parked. The operating system receives the title, author and playback state for media controls. See [car audio build requirements and test limits](Build.md#android-auto-and-carplay).

### Library management

Open **Manage editions** for metadata, artwork and pairing. The three-dot menu includes **Library tools** or **Administration** when your account has access.

Use **+** in Library to upload a book. Check the destination before adding the files. If a shared edition matches your private upload, **Back to review** keeps your files and edits. **Cancel upload** discards the draft. If the connection drops while publishing, check the outcome before trying again.

You can also install themes, inspect EPUBs and convert recordings. **Match source** uses the recording’s original rate. Copies you explicitly export through Files remain on the device after sign-out.
