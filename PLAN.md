# Pagehound Mobile

## Decision before implementation

| Criterion | React Native with native modules | Two native apps |
|---|---|---|
| Functionality | Shared phone and tablet screens, excellent for catalog forms. Platform services still need access to session, bytes and progress without a mounted JS view. | Compose and SwiftUI adapt to each OS, including accessible type, input and split layouts. |
| Reliable audio | Reliable if native modules own the queue, authorization, focus and progress. Needs explicit JS state restoration and ordering across runtime lifetimes. | One Media3 service or AVPlayer owner per process. Phone, lock screen and car use that owner directly. |
| Cars | Still needs a native Android media browser and CarPlay scene delegate. | The same native components serve the car even when no phone UI is connected. |
| Maintenance | Less view code, extra Codegen, framework updates and two audio adapters. | Duplicate views and lifecycle tests. Share a narrow compiled library for the unusual Pagehound contracts. |
| Tests | JS component tests plus module boundaries and both platform suites. | Shared contract/race tests plus platform builds and synthetic device flows with actual players. |

Choose two native apps, Kotlin/Compose (Android 8+), SwiftUI (iOS/iPadOS 18.4+), with a small Go library compiled via pinned gomobile into AAR and XCFramework. Native playback and library UI. Share only the protocol, bounded byte reads, text decoding and cue lookup. Keep the binding typed and synchronous, call off the UI thread, return lean models or JSON with exact 64-bit integers. This adds a build toolchain but avoids implementing two separate range ZIP readers and two sets of sync rules. Keep the project and git history independent.

## Product and visual plan

Use the final theme overrides and published screenshots in Pagehound 16ad84a. Paper #fcfbf8, ink #272722, spruce #23594a, night #211f1c, ivory #f6f2e9, mint #a8d9c4. Original dog and book artwork, Source Serif 4 titles, Literata reading text, system labels. Keep font licenses and artwork notice. Space in 4/8 steps, generous margins and 44–48+ point controls. Left-align book text, center only the player. Use system appearance, scalable text and named controls.

    Phone                         Tablet
    dog Pagehound     account     dog Pagehound                 account
    [search               ]       search
    [cover] Title                 [cover] Title         waveform
            waveform                       Read   Listen
    Recent covers                 cover   cover   cover   cover   cover
    [mini player when active]     [player]              [chapter list]

    Reading                       Listening
      Chapter                       square jacket
    | current paragraph             title and chapter
      next paragraph                waveform seek
      [audio when following]        speed   -15   play   +15   mark

Design critique: remove generic dashboard tiles, decorative badges and repeated format labels. Lead with one real in-progress edition and pair its two actions. Use the server's measured waveform as an interactive time scale (no local audio analysis), subdued end times, cover geometry by edition and a single optional gutter mark beside the narrated paragraph. Cap reading measure on tablets. Review rendered screens with the unslop-ui checklist including narrow, dark, loading, empty and larger layouts where available.

## Contract and behavior

* Use only the observed Pagehound native v1 router, docs/NATIVE.md and handlers in crates/server/src/http/web/native at 16ad84a. One HTTPS origin with platform trust, no userinfo, redirects, cookies, arbitrary returned URLs, cleartext fallback or credential logging. Verify /v1/info before /v1/session. Bind instance, generation and user to a fresh per-login client, single-flight /v1/refresh on 401, retry once. On logout or terminal auth failure cancel work, stop playback, discard buffers, UI and tokens, best effort /v1/logout. Guard late results by session identity. Keep credentials in memory. Follow the revised offline policy below. After process death, car surfaces direct the user to sign in on the phone while parked.
* Stage paginated /v1/catalog in memory, restart on 410 with a limit, recheck account and grants. Use exact reciprocal pairs only. Search and resume, server covers, edition details, manager join/separate, paired ratings and per-format bookmark add, jump and remove. No upstream service logins. Refresh explicitly and after edits. Handle loading, retry, empty, stale permissions and conflicts. Avoid automatic rebasing on new positions.
* Serialize /v1/change with UUID, generations, resource and companion revisions, pair/follow revisions and map ID where applicable. Keep identical payload in RAM for a bounded retry on uncertain delivery. Report unsaved changes and require refresh/choice after conflict. Unacknowledged online moves can be lost at abrupt termination. Save direct section/paragraph moves and absolute listening seconds periodically and at pause, seek and transitions. Apply server receipts including changed companion and tied state. Offer follow modes and explicit choice of source for consent only, respect holds and gaps. Never turn a passive marker into a write. Test ebook-to-audio movement using a version 1 word from an exact server paragraph cue. Leave unmatched passages without a word anchor.
* For EPUBs, native v1 only grants /v1/files/{id}/1 and maps to download-enabled accounts. Use authenticated bounded HTTP 206 ranges with ETag, length and Content-Range checks for ZIP directory, package and active linear section only. Parse plain paragraphs matching server block rules, no scripts, external resources or unbounded expansion. Stream-only accounts can listen via /v1/playback/{id}/{index} and see why reading is unavailable. Only a verified download can replace the live range reader.
* Use only server-generated /v1/maps/{id}, within 32 MiB. Validate identity, both generations, ordered tracks, spine counts/hashes against server textProfile, sorted in-bounds anchors and gaps. No inferred matches, models or local analysis. Suppress invalid or absent cues and support reading independently. Read Along can advance to the named section, with a marker toggle. Show server job state/progress and state-appropriate start/request, approve, pause, resume, retry, cancel and analyze again actions, gated by grants. Refresh while viewing active work.
* Authenticated progressive ranges for indexed tracks, bounded chunks to a Media3 DataSource and AVAssetResourceLoader. Opaque player IDs only. Map absolute seconds to track offsets across transitions, speed, ±15, chapters, interruption and route loss handling. Background playback and controls independent of the screen. Android Auto uses an exported MediaLibraryService, trusted controllers, browsable audio catalog and ID-only playback, media descriptor, foreground playback type and permissions. CarPlay uses a CPTemplateApplicationScene, CPListTemplate and shared Now Playing, audio background mode and remote commands. No visual reader, text entry or pairing while driving. Include the CarPlay audio entitlement as an opt-in signing configuration. Real CarPlay requires Apple's approval and matching profile. No store submissions or account changes.
* Verify with synthetic fixtures only, shared protocol tests (auth rotation, ranges, pagination, edits/conflicts, EPUB, cues and gaps), Android builds and a new isolated emulator, Xcode builds and dedicated iPhone and iPad simulators on apis-cerana. Exercise the media boundaries and sign-out, inspect screenshots and report coverage gaps including car hardware and physical devices. No production writes, other applications or existing devices. Obtain both council approvals on this plan before app code, then repeat on tested implementation and fixes.

## Platform references

[React Native modules](https://reactnative.dev/docs/turbo-native-modules-introduction), [Media3 library](https://developer.android.com/media/media3/session/serve-content), [background playback](https://developer.android.com/media/media3/session/background-playback), [Android Auto declaration](https://developer.android.com/training/cars/media/auto), [CarPlay setup](https://developer.apple.com/documentation/carplay/preparing-your-ios-app-for-carplay-development), [audio templates](https://developer.apple.com/documentation/carplay/audio), [audio entitlement](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.carplay-audio).

## Additional plan gate for account appearance

The owner also wants the website, Android, iPhone and iPad to share installed themes and account appearance in both directions. The server is owned separately. Mobile changes only.

* Extend the existing bearer client with GET and PUT /v1/appearance. Treat revision as opaque. Decode mode, theme, night, defaultTheme and the installed themes list. Each theme has id, name and light/dark variants with background, text, accent (#RRGGBB) and generated flag. Accept validated literals only. No remote code, assets or installation UI. Use the provided variants even when generated. A missing endpoint falls back to system Paper & Ink, leaving the library usable.
* Account → Appearance has style, main theme and dark theme selectors, paired color samples and an explicit save for the user's draft. Offer the server default (empty ID), named themes and same as main for dark (night = same). Resolve defaults dynamically. Match the web system, light, dark, day and contrast modes. Use the web client's IANA zone reference and sunrise/sunset rules locally for day, with 06:00–18:00 fallback and no location permission. Contrast uses white, black and #002c84. Apply tokens to the whole app including the reader, player, labels and surfaces. System-owned car templates remain driver-safe.
* Refresh on sign-in, foreground, appearance open and approximately every 30 seconds while active. Reevaluate system and time changes without writing them back. Keep the confirmed state and pending choice in memory per login. Serialize refresh and save, ignore results after logout or client replacement, leave a draft tied to its original revision and notify the user about concurrent changes. PUT exactly revision, mode, theme and night. Publish the full confirmed response, never echo a poll. On a conflict fetch current appearance for review and require a new explicit choice. A failed request must not erase the last good colors or block progress writes.
* Add fixture tests for selection, malformed data, fallback, PUT shape and conflicts. Verify website-compatible changes in both directions on isolated test accounts with the new server when available, exercise the phone and tablet builds, and include the feature in both reviewers' implementation gate.

## Revised native and offline plan

The owner approved native management and changed the original storage boundary. Use the native API in Pagehound d13aae2. Both platforms own navigation, disclosure, editing, document selection, destructive confirmations and previews. Gate each action by account flags and the current server response. Invalidate operations on ambiguous writes and ask for a fresh query. Preserve original covers, jackets, type and color. Emphasize the most recently used format, real locations on shelves, and chapter-aware seeking.

Use separate automatic switches for EPUBs, audio and timing with the defaults in the [user guide](docs/Guide.md#downloads). Allow explicit transfers on the current network. Use a single worker, resume only verified blocks for the same generation and promote a whole edition atomically. Reject malformed or stale timing. Persist only the state needed for authorized offline use in app-private, backup-excluded storage. Lock expired downloads after seven days, check time rollback, preserve pending positions on expiry and purge after confirmed sign-out or loss of access. Reconcile by explicit choice and use the same saved request ID after an uncertain reply.

Keep the book, headphones and narrated book in one row with common artwork, accessible names and long-press hints. Put file status in the book menu. Use that space for the description and other books in reading order. Keep personal preferences in Account and show a separate Administration or Library tools destination when the server allows it. Preserve server option values including Match source.

The owner later replaced the rule that the full catalog stays in memory. Save the last complete catalog for every account, partitioned by origin, instance, generation, account and negotiated scope. Commit it together with its seven-day lease and the download index, in an order where a crash can only lock offline access. Delete it on sign-out, an account switch, a scope change and confirmed loss of access. The saved list decides which books exist offline, so a withdrawn book can’t come back from the download index. Never open an unstored edition offline and never add new kinds of offline edits. Reconnect in place only while nothing is being read, played or edited.

Verify with an isolated HTTPS server, tests of interruptions and grants, both native build suites and independent council review before updating the phone.
