# Device library and on-device Read Along

Proposal for Pagehound Mobile · December 29, 2026

**Start on Android.** Someone with an EPUB and an audiobook in a folder should be able to install the app, stay in airplane mode, open the folder, start either edition and prepare Read Along. No account, server, upload or microphone should be required. This document estimates that work. The shipping apps still use Pagehound for analysis.

## Effort and delivery

These are engineering weeks for one experienced mobile developer with access to Android and Apple test hardware. They include integration and testing. They exclude store review, entitlement lead time and any delay obtaining redistribution rights. Re-estimate after the proof and again after the Android folder build.

| Milestone | Effort | What someone can try |
| --- | ---: | --- |
| 1. Prove the difficult parts | 1 week | On Android, select a folder, seek into a recording, recognize speech offline and mark a known paragraph. Check iOS file access and link the same recognition model in a small test target. |
| 2. Android library and shared storage | 3–5 weeks | Open EPUB, M4B and grouped MP3 files. Browse covers, read, listen, pair editions, rate, bookmark, switch libraries and resume after a restart. |
| 3. Android and shared Read Along | 3–5 weeks | Verify a pair, follow a prepared passage, switch positions, pause and resume analysis and recover a job after interruption. |
| 4. Android release checks | 1–2 weeks | Confirm recovery after card removal and upgrades, service-first startup, Android Auto, power limits and hosted regressions. |
| 5. iPhone and iPad library | 2–4 weeks | Choose folders in Files, play in place, handle permission changes, reopen after restart and use the shared catalog and positions. |
| 6. Apple Read Along and release checks | 2–4 weeks | Run analysis, resume after suspension, verify phone and tablet behavior, test the media session and check CarPlay where entitled. |

The first usable Android folder build is **4–6 weeks** including the proof. Android with local Read Along is **8–13 weeks total**. Apple adds **4–8 weeks**, for **12–21 engineer-weeks** across both. A second engineer can start Apple file and decoder work once the shared contracts stabilize. Calendar time depends on staffing and device access.

## What carries over from Sniff Reader

Reviewed Sniff Reader at `877326d` and Pagehound Mobile at `5a19587`. Sniff Reader already solves the hard Android recognition and folder problems. The two apps save books and places differently.

| Source in Sniff Reader | Proposed use |
| --- | --- |
| `data/folder/Folder.kt`, `AudioIndex.kt`, `listen/FolderSource.kt` | Adapt read grants, enumeration, tag extraction and seekable playback. Use Mobile’s existing Media3 owner. |
| `domain/FolderAudio.kt`, `FolderFiles.kt`, `Pairing.kt` | Use the same grouping, identity and conservative match rules for both apps. Bring the synthetic cases to Go so Apple gets identical results. |
| `listen/Ear.kt` | Adapt the Android decoder and recognizer. Replace Sniff’s audio store and account dependencies with a local read handle. |
| `domain/BookText.kt`, `Beforehand.kt`, `Follow.kt` | Port the alignment and confidence rules once to Go. Use Kotlin outputs as reference cases. Keep Mobile’s own paragraph rendering and cue lookup. |
| `data/Ahead.kt`, `Together.kt`, `FolderLibrary.kt` | Preserve scheduling, verification and recovery behavior. Replace Room, account sync and reader-specific integration. |

**51 existing Kotlin tests passed** on the JVM outside Sniff Reader across BookText, Pieces, FileMatcher and Follow. These tests exercise portable rules. Device scanning, audio decoding and recognition performance still need hardware tests.

Sniff’s pinned sherpa-onnx 2.0.4 Android package declares API 21. Its retained ONNX Runtime and JNI libraries have 16 KiB ELF load alignment on arm64 and x86-64. The four model files match Sniff’s build pins and total **41.6 MiB**. Model plus those libraries totals **69.5 MiB for arm64** or **73.2 MiB for x86-64** before packaging. Measure installed size, download size and memory separately. A multi-ABI APK will include additional native libraries.

## What a reader sees

- Offer **Open a folder** alongside **Sign in to Pagehound**. Remember the last choice. Someone who already uses Pagehound keeps their current library after upgrading.
- Let readers switch between **On this device** and their server in Library. Support a common root or separate roots for books and recordings. Deduplicate overlapping folders. Keep the same covers, book controls, typography, player and optional paragraph marker.
- Read and Listen work immediately after indexing. Suggest pairs conservatively. Let readers pair, separate or correct them. For an unprepared pair, the headphones-over-book button opens **Prepare Read Along**. Prioritize the current passage and show progress in Activity. A verified section is usable while the rest finishes.
- Offer on-device analysis only for local pairs. Use charging and idle time by default. Offer **Start now** in the foreground, optional gentle battery work, pause, resume, cancel and retry. Explain when the app needs to stay open. No completion time promise for a sleeping device.
- Keep the two libraries separate in this release. Sniff Reader also supports mixed-source links. A combined shelf, pairing a server edition with a folder edition, transferring places, automatic folder uploads and speculative live matching in unprepared passages need separate decisions. Server uploads already available to authorized managers remain independent.

## Implementation boundaries

### Keep ownership explicit

The existing [download store](../mobile/offline.go) expires after seven days and can be purged on sign-out, account switch or loss of permission. [Pending places](../mobile/places.go) are intended for server reconciliation. Neither mechanism fits personal files.

1. Introduce a small library interface for browse, covers, read, audio ranges, progress, bookmarks, ratings, pairing and timing. Keep the current network client behind the hosted implementation. Give the device implementation no credentials or HTTP transport. Hide account, upload, server administration and job controls that don’t apply. Never manufacture a server session, grant or download record.
2. Resolve the selected source before hosted recovery, including cold launches from the Android media service and CarPlay scene. Use source-qualified IDs for views, covers, player items, jobs and car queues. Stop and drain playback before switching. Preserve unsaved moves or offer retry and cancel. Reject late callbacks from an old source or generation. Keep hosted tokens, pending edits and revocation checks intact for the next hosted launch.
3. Keep a separate, backup-excluded store for device books, cover thumbnails, working copies, positions, marks, ratings, pair revisions, analysis checkpoints and maps. Use a local SQLite transaction per checkpoint or short batch. Verify the binding, migrations and concurrent access in the proof. Avoid rewriting the whole catalog on every save. A ten-hour recording has about 2,570 overlapping pieces.
4. A missing folder is recoverable. Offer **Reconnect folder**. Confirm **Remove folder** and explain that it clears the app’s copies, timing, places and marks for files unique to that root. Release access after draining users. Never change or delete originals. Explain that deleting the app loses device-only progress. Signing out of Pagehound must leave the device library intact.

### Import without taking ownership of the files

Use Android’s [system folder picker](https://developer.android.com/training/data-storage/shared/documents-files) and persisted read grants. On Apple devices, use [Files directory access](https://developer.apple.com/documentation/uikit/providing-access-to-directories), saved security-scoped bookmarks and coordinated reads. Hold each grant for the lifetime of the operation, including background and car playback. Close temporary access on completion, cancellation or failure. Keep persistent grants until the reader removes the folder.

Scan incrementally with bounded concurrency. Read tags and covers, order MP3 tracks by album, disc, track and natural filename, and flag incomplete groups. Use stable local IDs, provider identifiers and content checks to distinguish a rename from a replacement. Commit the new index only after a successful scan. Preserve progress through partial scans, revoked permissions and card removal. Quarantine changed pairs and require confirmation before attaching old places to new content.

Make a bounded private EPUB working copy and feed it to the [existing section reader](../mobile/reader.go). Keep original audio in place. Supply seekable local reads to [Media3](../android/app/src/main/java/codes/noli/pagehound/AudioService.kt) and [AVPlayer](../ios/Pagehound/Audio.swift). If a provider can’t seek or a cloud file is evicted, explain how to make it available locally. Avoid silent full-audio imports or hydration during scanning. A cloud provider may use its own network connection. Test the no-network promise with fully resident files.

### Prepare reliable timing

1. Start with **English** using Sniff’s bundled streaming Zipformer int8 model. Android uses MediaExtractor and MediaCodec. Apple uses AVAssetReader and the [sherpa-onnx Swift bindings](https://github.com/k2-fsa/sherpa-onnx/blob/master/Package.swift). Decode to 16 kHz mono and run inference natively. Pass only timed words to Go. Discard raw samples and recognized text after matching.
2. Use Mobile’s actual paragraphs and word numbering. Make Kotlin reference cases cover apostrophes, combining marks, chapter breaks and repeated text. Verify the pair at several distinct locations before publishing timing. Use 15-second windows with a one-second overlap, every eighth window first, then fill in the gaps. Respect track boundaries. Prioritize a verified contiguous span at the current position so a sparse pass alone never promises continuous highlighting.
3. Save each completed piece atomically against the EPUB fingerprint, ordered track identities, sizes, durations, offsets and hashes, pair revision, tokenizer, model and matcher versions. Issue a new map ID for each published revision. Validate anchors and gaps through [the existing cue rules](../mobile/maps.go) and revalidate the displayed section. Keep the previous valid map until replacement succeeds for that same pair. Never guess across an omission, changed file, ambiguous match or failed track.
4. Keep independent places until the user explicitly chooses a verified move. Commit both positions together, protect against stale player updates and support undo. Hosted `StartAlong` requires server consent and rejects offline calls. Local moves need their own transaction.
5. Give playback priority. Use bounded [Android WorkManager](https://developer.android.com/develop/background-work/background-tasks/persistent/how-to/long-running) jobs with cancellation and checkpoints. Android 16+ can impose job quotas. On iOS 18.4+, [background processing](https://developer.apple.com/documentation/backgroundtasks/bgprocessingtask) depends on system scheduling and can stop early. Consider [user-started continued processing](https://developer.apple.com/documentation/backgroundtasks/performing-long-running-tasks-on-ios-and-ipados) on iOS 26+. Both platforms need foreground progress and a reliable resume path.

## Proof and release gates

Week one is a decision point. Use original synthetic narration with a known script and timestamps, a wrong book, an abridged passage, a repeated passage and a multi-track boundary. Test on a representative physical Android phone and an iPhone or iPad. The following targets are proposals. Record the measured results separately.

- **Accuracy.** On the clean sample, hit the correct paragraph at least 95 times out of 100 labeled points away from boundaries. Require no false seeks in mismatched, ambiguous or missing passages. Record both coverage and wrong matches.
- **Cost.** On the reference Android phone, aim for 30 minutes of audio in 10 minutes or less while plugged in, under 200 MiB of extra peak memory and under 85 MiB of added uncompressed payload per mobile architecture. Record steady-state throughput, battery and heat. Pause on serious thermal pressure. Run a longer soak before release. If the model misses these budgets, ship the folder reader first and revisit packaging or inference.
- **Compatibility.** Keep Android API 26 and iOS 18.4 as floors. Sniff Reader targets API 36 with a minimum of 30. Check API 26, target 37, x86-64, arm64 and [16 KiB packaging](https://developer.android.com/guide/practices/page-sizes). Exercise the Apple framework on physical and simulator builds. Confirm source reuse rights before copying any Sniff code and check runtime, model and dependency licenses and notices before redistribution.
- **Integrity.** Kill during scan, save, analysis and map promotion. Test full storage, offline relaunch, USB or SD removal, revoked grants, stale bookmarks, duplicate roots, file replacement, track reorder and a crash during a paired move. Resume from committed work. Require no lost confirmed place or change to an original file.
- **Isolation.** With a synthetic server account and pending saves, verify zero Pagehound requests while using the device library. Check server sign-out, expiry, lease purge, switching during playback and old callbacks. Test local and hosted cold launches, car browsing and controls. Track [Android Auto and CarPlay](Build.md#android-auto-and-carplay) hardware and entitlement gaps explicitly.
- **Release.** Keep the local path behind a development flag until the isolation checks pass. Update privacy disclosures, user instructions and the previous server-only architecture decision when the feature ships. Require a tested implementation review before enabling it.
