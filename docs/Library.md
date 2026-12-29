# Pagehound library expansion

Android and iOS share a Go protocol client. Both apps use Pagehound v1. There is no external account or embedded browser. This revision covers server d13aae2 and the owner’s updated offline policy.

## Inventory and scope

Compared web/view.rs, stacks.rs, activity.rs, settings.rs, native/catalog.rs, native/change.rs and positions.rs to Sniff Reader HomeScreen and both mobile clients. The first app has search, a recent book, details, ratings, join/separate, playback, Read Along and appearance. These additions fill the gaps.

| Web and Sniff behavior | Android and iOS/iPadOS delivery |
|---|---|
| Home lead book and See all | Use the most recently active unfinished place, cover, chapter, progress, remaining time or section and direct Read/Listen. Additional in-progress and recently added shelves open full filtered results. A fresh account gets latest books. |
| Library and Sniff directories | Home, Library and Collections in the bottom bar. Activity opens from the toolbar. The Library heading switches between Books, Authors, Series and Genres. Wider layouts show all four choices. View options holds filters, list and cover layouts, refresh and available server tools. Search titles, contributors, genres, series, narrators, collection names and identifiers across both editions. Filter by format, progress or granted library and sort by title, author, recent or added. Back preserves search, selections and scroll. |
| Web stacks and profiles | Use one shared grouping function after all catalog pages. Canonical work is the EPUB of a reciprocal pair, else standalone. Union memberships and searchable fields from both, dedupe by work and group, retain raw member IDs. Active progress on either takes precedence over finished, then finished over untouched. Ignore zero place after reset. Sort with stable tie breaks. Three offset jackets, count including zero, numeric series order including decimals, non-numeric last, retain shared rank. Authors keyed by contributor ID with portrait and accessible fallback, biography where provided and their books. Link bylines, genres and series from details. |
| Collections | List personal and read-only shared including empty. Create, rename, confirm delete, add from book and collection, create and add, remove. Add one member per work. When both editions were filed, remove each recorded member serially with its latest receipt revision. Report partial failure then require refresh. No shared writes in UI or core. |
| Book and account | Edit selected edition title, authors, series and sequence, genres and description with metadata permission. Show narration and library. Keep pairing with manager rights, ratings, follow controls, bookmark jump/delete, appearance and sign-out. Add labeled bookmarks at exact saved text/audio targets, mark finished and confirmed reset to unread (warn for both formats), listening conflict choices, finish preference and library totals. Keep ordinary playback end separate from explicit paired finish. |
| Reader and player | Native TOC with section jumps, find in loaded section and jump to matching paragraph, typeface, 10–32 text size, line spacing, measure, optional marker. Retain numbered section fallback and existing chapter and verified cue navigation. No local indexing or font downloads. Session-only reader choices unless covered by server preferences. Keep waveform, seeking, chapters, speed, background audio and car controllers. |
| Activity | Native, deduplicated analysis jobs with progress, cause, refresh and access to per-pair status, request/start, approval/resume/retry, pause, confirm cancel as allowed. Surface additional jobs when supplied. Use native controls for conversions. |
| Advanced server functions | Native account preferences, sessions, administration, reader invitations, artwork, metadata, upload, theme and conversion controls. Grants and revision checks are enforced by Pagehound. |

Web-only fields absent at baseline include additional series IDs and sequences, ISBN/tags, biographies and conversion feed. Use additive server contracts as available. Resolve profiles only from authenticated Pagehound endpoints with validated contributor IDs. Preserve primary series and bylines on older servers. Exclude Sniff's device-specific storage filters, sources and local processing.

## Visual direction

Paper #fcfbf8, ink #272722, spruce #23594a, night #211f1c, ivory #f6f2e9, mint #a8d9c4, with the account appearance applied throughout. Original dog/book at the masthead, Source Serif 4 for headings and book names, system controls and Literata prose. Left align shelves and labels on an 8 point rhythm with at least 44/48 point controls. A fan of actual jackets identifies each group, portraits identify people. No ornamental badges, repeated status lines or dashboard counters.

    A. Single long home       B. Three destinations         C. Always-open sidebar
    lead, shelves, indexes    Books       Activity Account  Home     | lead and shelf
    collections and activity  search          view options  Library  | portraits
    below the fold                                         ...      | book grid
                              covers or compact rows
                              Home Library Collections

Choose B with wider grids and a constrained reading column on tablets. A hides controls, C squeezes a phone. Use menus and routed editors for occasional actions, with clear selection state and confirmations. Preserve the mini player and server theme. Check real compact and tablet renders, scaled text, empty and populated states, touch targets, contrast and clipping. Review copy and hierarchy after rendering.

## Data and session safety

* Extend v1 models with grants, stable library and contributor IDs, metadata and revisions, original collection order and checkpoint details. Keep generations and revisions as Int64. Validate writes against the signed-in account, permissions, loaded keys and displayed revisions. Serialize with existing writes, use unique receipt IDs, retry identical bytes only for supported idempotent changes. No replay of a stale draft against a new revision. Keep presentation and draft state in memory scoped to the session.
* Patch non-position receipts without moving a player or replacing place revisions. For operations that require a full catalog replacement or move a position, freeze new playback, drain active progress first, abort on failure and invalidate queued observations via the existing timeline fence. Refresh after uncertain edits and session changes. Ignore late results from old sessions, cancel on logout, never poll a whole catalog under a live player. Retain revision and verified-anchor checks on reader jumps. No progress writes from opening an editor or a search result list.
* Manage each resource through the authenticated native API. Keep credentials, password fields and pending operation handles out of persisted UI state.

## Validation and release

Validate both native clients against a disposable HTTPS server. Use synthetic authors, portraits, numbered series, genres, paired and standalone titles, public and private lists, saved places, jobs and themes. See [coverage](Parity.md).

## Contract addendum and acceptance audit

The server owner has now specified role flags admin, invite, upload, convert, install and nativeManage, seriesList (stable id, name and number), tags, ISBN, subtitle, publisher, publishedYear, language and ASIN. Use these plus GET /v1/authors/{id} for biographies and GET /v1/activity for up to 80 authorized jobs. On older versions missing fields and 404s retain the native fallback, hide unsupported tools. Tests cover pairs split across pages, decimal sequences, exact filtered counts, expired sessions, logout/account changes and failed playback drains.

When opening a management area, drain playback and suspend conflicting car commands. Supply only a validated area and optional catalog identifier to POST /v1/manage. The shared client validates bounded replies and keeps revisions and fixed fields behind one-use operation IDs. SwiftUI and Compose render native controls. A failed mutation needs a new query before any retry.

For each row below, verify both clients against the server or identify the exact untested behavior in the packaged evidence. Both use the same paths in the interface. All functions use native controls. Management and uploads use the server’s JSON and binary endpoints.

| Web routes or actions | Access | Both client paths |
|---|---|---|
| /, /library, /authors, /author/{id}, /series, /genres, /collections | account and library grants | Four destinations, group, book. Cover/portrait bytes through v1. Collection ownership, ordering, search and edits per inventory. |
| /book/{item}, /join/{id}, /web/change | visible work, manage to pair | Book details and edition actions. Show separate edition info, individual places, paired actions, rating and removal, manager confirmation. Native held position resolution and previous-position return when present. |
| /read, /listen, /switch, /along, /web/position, /web/audio | streaming, download grant for EPUB and cues | Open, play/pause/close, scrubbing and 15 second skips, speed, chapters, remaining time, text options including Atkinson and publisher fallback, find, handoff via verified cues, user consent, finish, unfinished and reset. |
| /web/change bookmark, note, unmark and restore | own marks | Native add, jump, update private note, undo removal. Use bookmarkNotes capability for atomic bookmarkNote, removeBookmark and 60-second restoreBookmark with the returned revision. Older servers get hard deletion with confirmation and no editing. |
| Activity and conversion | analysis permission or request rights, conversion grant for copies | Native activity and per-book controls. Only an explicit export can send conversion results to Files. |
| Artwork and metadata | metadata | Native search, preview, edit, restore, match and publish. |
| Add to Pagehound | upload or conversion | Document picker, server draft, chunks, check, review, publish and cancel. EPUB conversion uses a server-side source. |
| Account | signed-in reader | Native preferences, appearance, reading defaults and session revocation. |
| Administration | admin, install or invite | Manage the server, users, invitations, themes and permission-dependent actions. |
| Saved editions | download | Independently control automatic EPUB, audio and timing transfers or choose individual files. |

Record actual outcomes and limitations by route, role and platform. Inspect Home, Library, group, profile, collection, book, player, reader, account and activity images for both clients. Share representative populated captures individually. Full review includes Claude Opus 5.6 as requested subsequently, plus Astra and Neon.

## Review corrections

These decisions take precedence over the sketches above.

* Track conflicts per resource. A definite collection, metadata, marks or preference error leaves position saves usable. For an uncertain independent write require reconciliation of that resource without replay. Preserve global blocking for uncertain position and pair operations. If the drain fails, abort the destructive step, show the unconfirmed time or reading place, and offer explicit discard and refresh. Never clear that block just by retrying an edit. Test duplicate collection and metadata conflicts followed by a successful active place write.
* Include pairs under both ebook and audiobook formats. Active takes precedence only in the displayed status. Let either edition match finished or in-progress filters. Search tags too. Author cards, portraits and biographies use IDs, membership uses exact author name across grants. Test an author and pair across libraries. Personal collections default to title, shared to server rank. Use stable series IDs with name fallback for old servers.
* Build authors from contributor names separated by semicolons. Submit changed fields only to avoid persisting a fallback description. Label the primary series. Refetch edition metadata with author and series IDs without replacing current places. Bundle licensed Atkinson.
* Ordinary per-edition finish, unfinished and reset use kind=place with current base, generation, pair, companion and follow revisions, no consent and an empty mapId except for an aligned audio finish. Include the current map ID for that finish because the server checks it before applying the mark-read preference. Finish sets finished true with audio at duration or existing ebook location, respecting the server's automatic finish preference. Unfinished uses the existing coordinates with finished false. Reset uses zero coordinates, finished false and a reset anchor. Offer explicit paired finish and unread reset via action=finish or reset with confirmation naming both, unavailable during holds. Never fabricate a coordinate for a missing spine. Use returned places.
* Use the actual server undoUntil epoch milliseconds for undo.

## Native transfers

The shared client sends bearer-authenticated JSON, binary chunks or multipart input to the same HTTPS origin. It refuses redirects and limits response and image sizes. Server previews use only the current nonce. Book uploads read the selected document in place. No automatic write retry on a lost response.

Downloaded files use authorized /v1/files ranges. Verify Content-Range, ETag and Pagehound’s digest of the byte count and per-block hashes. Write into a generation-specific staging directory and publish after all tracks verify. Maps use /v1/maps and must match reciprocal IDs, generations, profile and timing bounds. No local alignment. See [storage and synchronization](Guide.md#downloads).

## Book details

The open book, headphones and headphones over an open book mean Read, Listen and Read Along. Long press for the name of a control. Book options opens Downloads or Read Along settings. Use the latter for matching, approval, retries and the reading and listening mode. A missing match opens an explanation. It never changes a place by itself.

The next shelf starts at the following available volume and wraps around. Select the shelf heading for the full list. Series, author and genre matches use the same rules as Library. Only saved editions appear offline. The fallback shelf shows other available books. Titles, covers, descriptions and chapter names come from Pagehound.

Ratings, collections, edition management and pairing are further down the page. Bookmarks and decisions about conflicting places stay visible. File details and automatic transfers live in Downloads. Account holds personal controls. A separate server icon opens Administration or Library tools according to the current grants. Library also offers those tools in View options. The segmented clock opens Activity, which shows progress only for unfinished work.
