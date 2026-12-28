# Native API observations

Source reference is the Pagehound checkout at 16ad84a. The following probes used the locally built debug pagehound-server against a new loopback-only state directory. All media and positions were synthetic. This is a protocol check, independent of the app builds.

* Discovery returned Pagehound v1 with a generation greater than 2^53. Keep Int64 values end to end. Session and refresh return the account inline. Logout accepts POST.
* A 34.038 second silent MP3 with a 272612 byte track had a one-based files path. GET on the playback route with range 20 through 33 returned HTTP 206, Content-Range bytes 20-33/272612 and 14 bytes.
* A rating, audio place at 11.25 seconds, and audio bookmark each independently advanced their revision from zero to one. The unpaired rating receipt had a null otherRevision.
* Joining an EPUB and that recording advanced both pair revisions to one. Saving spine zero, paragraph one without a map moved only the book. The EPUB textProfile appeared after background indexing.
* For the map test, the fixture database was seeded with a synthetic ready job for the current pair and generations and 25 server cue rows spaced one second apart. The server returned a final gap [24001,34038). An explicit consent operation on paragraph two with version 1 global word 9 returned tied true and moved the companion recording to 9 seconds. The earlier 11.25 second listening place appeared under otherPrevious. No analysis was run.

## Constraints observed in handlers

Read-only sources include the native router, catalog, change, positions and maps handlers, web jobs, media package parser, and stream range implementation. The API exposes no native chapter-text endpoint. A stream-only account gets an empty EPUB path and no usable map ID. A permitted reader can request parts of the EPUB archive. The range ETag is the quoted track digest. A mismatched If-Range may yield HTTP 200 and must be rejected before reading the body.

Native page-to-audio propagation uses a word in the supplied anchor. The web fallback by paragraph is unavailable for a native edit. Direct audio timestamps use absolute seconds across all tracks. A place can save successfully without the other format moving. Use the server receipt and avoid predicting a tie. Follow, place, rating, bookmarks, pairing and analysis each have separate optimistic concurrency checks.
