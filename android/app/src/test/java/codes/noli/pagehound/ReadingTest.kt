package codes.noli.pagehound

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class ReadingTest {
    private fun book(
        id: String,
        mate: String,
        modern: Boolean = true,
        policy: String = "ask",
        paragraph: Int = 2,
        seconds: Double = 23.0,
        finished: Boolean = false,
        manual: Boolean = false,
        job: JSONObject? = null,
        private: Boolean = false,
    ): JSONObject {
        val audio = id == "a"
        val result = JSONObject()
            .put("ID", id).put("Title", if (audio) "The Coast" else "The Sea")
            .put("Kind", if (audio) "audio" else "epub")
            .put("Generation", "g$id").put("Pair", mate).put("PairRevision", 12)
            .put("Library", if (private) "mine" else "household")
            .put("Visibility", if (private) "private" else "shared")
            .put("Timeline", 1).put("Author", "A. Poet").put("Follow", policy)
            .put("ProgressActionsV1", modern).put("Analysis", job)
            .put("Place", JSONObject().put("Seconds", if (audio) seconds else 0)
                .put("Updated", if (audio) 1 else 2).put("Revision", 7)
                .put("Spine", if (audio) null else 0)
                .put("Paragraph", if (audio) 0 else paragraph)
                .put("Finished", finished).put("Manual", manual))
        if (audio) result.put("Tracks", JSONArray().put(JSONObject().put("Seconds", 100)))
        return result
    }

    private fun shelf(vararg books: JSONObject, manager: Boolean = false, download: Boolean = true) =
        Shelf(JSONObject().put("Manage", false).put("Analyze", manager)
            .put("Download", download).put("Items", JSONArray(books)))

    @Test
    fun scopedProgressRequiresVisibleVerifiedPairsForBoth() {
        val s = shelf(book("e", "a", private = true), book("a", "e"))
        val e = s.books.getValue("e")
        val a = s.books.getValue("a")
        val resetBoth = ProgressAction("reset", true)
        val reset = ProgressAction("reset")
        for (offline in listOf(false, true)) {
            assertTrue(resetBoth in s.progressOptions(e, offline))
            assertTrue(reset in s.progressOptions(e, offline))
            assertTrue(reset in s.progressOptions(a, offline))
            assertFalse(resetBoth in s.progressOptions(a, offline))
        }
        val question = resetBoth.confirmation(e, a)
        assertTrue(listOf(e.title, a.title, "ebook", "audiobook", "Bookmarks will stay").all { it in question })
        assertFalse(reset.confirmation(e, a).contains(a.title))
        val other = s.scoped(CatalogScope("private"))
        assertTrue(reset in other.progressOptions(e, false))
        assertFalse(resetBoth in other.progressOptions(e, false))
        assertTrue(other.progressOptions(e, true).isEmpty())
        val mismatched = shelf(e.raw, book("a", "different"))
        assertTrue(mismatched.progressOptions(e, false).isEmpty())
        val mixed = shelf(e.raw, book("a", "e", modern = false))
        assertTrue(mixed.progressOptions(e, false).isEmpty())
        val held = shelf(e.raw, book("a", "e").put("ListeningHeld", true))
        assertTrue(held.progressOptions(e, false).isEmpty())
        val restricted = shelf(e.raw, a.raw, download = false)
        assertTrue(restricted.progressOptions(e, false).isEmpty())
        assertTrue(reset in restricted.progressOptions(a, false))
    }

    @Test
    fun legacyCatalogReloadDrainsAnUnrelatedPlayingBook() {
        for (mate in listOf("", "companion")) {
            val pair = setOf("other", mate).filter(String::isNotEmpty).toSet()
            val legacy = Book(book("other", mate, modern = false))
            val modern = Book(book("other", mate))
            assertEquals(ProgressDrain(true, pair + "a"), legacy.progressDrain("a"))
            assertEquals(ProgressDrain(true, pair), legacy.progressDrain(""))
            assertEquals(ProgressDrain(false, pair), modern.progressDrain("a"))
            for (active in pair) {
                assertEquals(ProgressDrain(true, pair), legacy.progressDrain(active))
                assertEquals(ProgressDrain(false, pair), modern.progressDrain(active))
            }
        }
    }

    @Test
    fun legacyResetNeverExpandsASingleRequestToBoth() {
        val s = shelf(book("e", "a", modern = false, private = true), book("a", "e", modern = false))
        val e = s.books.getValue("e")
        val a = s.books.getValue("a")
        val legacy = s.progressOptions(e, false)
        assertFalse(ProgressAction("reset") in legacy)
        assertEquals("resetBoth", legacy.single { it.action == "reset" }.legacy)
        assertFalse(s.progressOptions(a, false).any { it.action == "reset" })
        assertTrue(s.scoped(CatalogScope("shared")).progressOptions(a, false).isEmpty())
        assertTrue(s.progressOptions(a, true).isEmpty())
        assertTrue(ProgressAction("finish").confirmation(a, e).contains("Playback will move to the end"))
        val single = shelf(book("a", "", modern = false))
        assertTrue(ProgressAction("reset") in single.progressOptions(single.books.values.single(), false))
    }

    @Test
    fun completionChangesOnlyOfferTheApplicableDirection() {
        val s = shelf(book("e", "a", finished = true), book("a", "e"))
        val e = s.books.getValue("e")
        val a = s.books.getValue("a")
        assertEquals(listOf("unfinished", "reset"), s.progressOptions(e, false).map { it.action }.distinct())
        assertEquals(listOf("finish", "reset"), s.progressOptions(a, false).map { it.action })
        val fresh = shelf(book("e", "", paragraph = 0))
        assertEquals(listOf(ProgressAction("finish")), fresh.progressOptions(fresh.books.values.single(), false))
    }

    @Test
    fun resumeUsesExactManualPlaceAndReplaysNaturalEnd() {
        assertEquals(8, Book(book("e", "", paragraph = 8, finished = true, manual = true)).resumeParagraph)
        assertEquals(0, Book(book("e", "", paragraph = 8, finished = true)).resumeParagraph)
        assertEquals(8, Book(book("e", "", paragraph = 8)).resumeParagraph)
        fun at(time: Double, finished: Boolean = false, manual: Boolean = false) =
            Book(book("a", "", seconds = time, finished = finished, manual = manual)).resumeSeconds
        assertEquals(0.0, at(100.0, true), 0.0)
        assertEquals(0.0, at(100.0), 0.0)
        assertEquals(0.0, at(90.0), 0.0)
        assertEquals(89.999, at(89.999), 0.0)
        assertEquals(89.999, at(89.999, true, true), 0.0)
        assertEquals(0.0, at(90.0, true, true), 0.0)
        assertEquals(0.0, at(96.125, true, true), 0.0)
        assertEquals(0.0, at(100.0, true, true), 0.0)
        assertEquals(42.125, at(42.125, true), 0.0)
    }

    @Test
    fun switchesOnlyAskWhenThereAreTwoDistinctVerifiedPlaces() {
        val a = Book(book("a", "e"))
        for (policy in listOf("ask", "apart", "together")) {
            val e = Book(book("e", "a", policy = policy))
            val ask = policy == "ask"
            val apart = policy == "apart"
            for (mode in Mode.entries)
                assertEquals(Move.NONE, modeMove(mode, e, a, 0, false, true))
            val fromText = if (apart) Move.NONE else if (ask) Move.ASK else Move.FROM_TEXT
            val fromAudio = if (apart) Move.NONE else if (ask) Move.ASK else Move.FROM_AUDIO
            assertEquals(fromText, modeMove(Mode.LISTEN, e, a, 3, true, false))
            assertEquals(fromAudio, modeMove(Mode.READ, e, a, 3, false, true))
            assertEquals(fromAudio, modeMove(Mode.ALONG, e, a, 3, false, true))
            assertEquals(fromText, modeMove(Mode.ALONG, e, a, 3, true, false))
            assertEquals(Move.NONE, modeMove(Mode.LISTEN, e, a, 2, true, false))
            assertEquals(Move.NONE, modeMove(Mode.READ, e, a, 1, false, true))
        }
        val freshText = Book(book("e", "a", paragraph = 0))
        val freshAudio = Book(book("a", "e", seconds = 0.0))
        assertEquals(Move.FROM_AUDIO, modeMove(Mode.READ, freshText, a, 2, false, true))
        assertEquals(Move.FROM_AUDIO, modeMove(Mode.ALONG, freshText, a, 2, true, false))
        assertEquals(Move.FROM_TEXT, modeMove(Mode.ALONG, Book(book("e", "a")), freshAudio, 1, false, true))
        assertEquals(listOf("Read", "Listen", "Read Along"), Mode.entries.map { it.label })
        assertEquals(listOf("Ask me", "Keep together", "Keep separate"), followOptions.map { it.second })
    }

    @Test
    fun readAlongDoesNotPromptForASingleVerifiedDirectionOrReplaceANewerSource() {
        val e = Book(book("e", "a"))
        val a = Book(book("a", "e"))
        fun move(mask: Int, reading: Boolean = false, listening: Boolean = false) =
            modeMove(Mode.ALONG, e, a, mask, reading, listening)
        assertEquals(Move.ASK, move(3))
        assertEquals(Move.FROM_TEXT, move(1))
        assertEquals(Move.NONE, move(2))
        assertEquals(Move.FROM_TEXT, move(1, reading = true))
        assertEquals(Move.NONE, move(1, listening = true))
        assertEquals(Move.FROM_AUDIO, move(2, listening = true))
        assertEquals(Move.NONE, move(2, reading = true))
        val newerAudio = Book(book("a", "e").apply { getJSONObject("Place").put("Updated", 4) })
        assertEquals(Move.FROM_AUDIO, modeMove(Mode.ALONG, e, newerAudio, 2, false, false))
        assertEquals(Move.NONE, modeMove(Mode.ALONG, e, newerAudio, 1, false, false))
    }

    @Test
    fun identicalVerifiedPassagesCanStartWithoutPromptingOrMoving() {
        val e = Book(book("e", "a"))
        val a = Book(book("a", "e"))
        assertFalse(canStartAlong(e, a, 0, Move.NONE, false))
        assertTrue(canStartAlong(e, a, 4, Move.NONE, false))
        for (mode in Mode.entries)
            assertEquals(Move.NONE, modeMove(mode, e, a, 4, false, true))
        assertTrue(canStartAlong(e, a, 3, Move.ASK, false))
        assertTrue(canStartAlong(Book(book("e", "a", paragraph = 0)),
            Book(book("a", "e", seconds = 0.0)), 0, Move.NONE, false))
    }

    @Test
    fun aChangedFollowPolicyOrPlaceInvalidatesAPrompt() {
        val s = shelf(book("e", "a"), book("a", "e"))
        val prompt = ModePrompt(Mode.READ, s.books.getValue("e"), s.books.getValue("a"), 3)
        assertTrue(prompt.validFor(s))
        val changed = book("a", "e").apply { getJSONObject("Place").put("Revision", 8) }
        assertFalse(prompt.validFor(shelf(book("e", "a"), changed)))
        assertFalse(prompt.validFor(shelf(book("e", "a").put("FollowRevision", 3), book("a", "e"))))
        assertFalse(prompt.validFor(shelf(book("e", "a"), book("a", "e").put("Generation", "different"))))
    }

    @Test
    fun compatibleOfflineChangesCanBeReviewedWithoutChangingScope() {
        val pending = JSONObject().put("ProgressAction", "reset").put("Both", true)
        assertTrue(pending.canUseDevicePlace)
        assertEquals("Reset both editions", pending.deviceAction?.label)
        assertEquals("Reset progress", pending.put("Both", false).deviceAction?.label)
        for (field in listOf("PairChanged", "Held", "Unavailable")) {
            assertFalse(pending.put(field, true).canUseDevicePlace)
            pending.remove(field)
        }
    }

    @Test
    fun analysisPollingStopsForTerminalStates() {
        fun active(state: String) = Book(book("e", "a", job = JSONObject().put("State", state))).analysisActive
        for (state in listOf("requested", "queued", "running", "paused", "stopping"))
            assertTrue(active(state))
        for (state in listOf("complete", "failed", "canceled", ""))
            assertFalse(active(state))
        assertFalse(Book(book("e", "a")).analysisActive)
    }

    @Test
    fun requesterCancellationHonorsJobPermissionAndPrivatePairs() {
        fun allowed(state: String, manager: Boolean, permission: Boolean?, private: Boolean = false): List<String> {
            val job = JSONObject().put("ID", "job").put("State", state).put("CanCancel", permission)
            val s = shelf(book("e", "a", private = private, job = job), book("a", "e"), manager = manager)
            return s.analysisOptions(s.books.getValue("e"), s.books.getValue("a"))
        }
        for (state in listOf("requested", "running", "paused", "queued")) {
            assertTrue("cancel" in allowed(state, false, true))
            assertFalse("cancel" in allowed(state, false, false))
            assertFalse("cancel" in allowed(state, true, false))
            assertFalse("cancel" in allowed(state, false, null))
            assertTrue("cancel" in allowed(state, true, null))
            assertFalse("cancel" in allowed(state, false, true, true))
            assertTrue("cancel" in allowed(state, true, true, true))
        }
        for (state in listOf("failed", "canceled", "complete"))
            assertFalse("cancel" in allowed(state, true, true))
        assertFalse("retry" in allowed("failed", false, true))
        assertTrue("retry" in allowed("failed", true, true))
    }

    @Test
    fun activityRequiresThisJobAndRevision() {
        val job = JSONObject().put("ID", "job").put("State", "failed").put("Revision", 3)
            .put("Cause", "mismatch")
        val s = shelf(book("e", "a", job = job), book("a", "e"), manager = true)
        val e = s.books.getValue("e")
        val row = JSONObject(job.toString()).put("Item", "a").put("Ebook", "e").put("Kind", "align")
        assertTrue(e.matchesActivity(row))
        for ((field, value) in listOf("Item" to "other", "ID" to "other", "Ebook" to "other",
            "Revision" to 4, "Revision" to 0, "State" to "paused", "Expired" to true))
            assertFalse(e.matchesActivity(JSONObject(row.toString()).put(field, value)))
        job.put("Revision", 0)
        assertTrue(e.matchesActivity(row.put("Revision", 0)))
        assertFalse(e.matchesActivity(row.put("Revision", JSONObject.NULL)))
        row.remove("Revision")
        assertFalse(e.matchesActivity(row))
        assertFalse(e.matchesActivity(row.put("Revision", -1)))
        assertFalse("retry" in s.analysisOptions(e, s.books.getValue("a")))
        assertEquals("Edition mismatch", analysisStatus("failed", "mismatch"))
        assertEquals("Matching narration", analysisStatus("running"))
        assertEquals("Waiting to start", analysisStatus("queued"))
    }

    @Test
    fun libraryPickerFollowsScopeWithoutHidingAnExistingSelection() {
        assertFalse(CatalogScope().showLibraries(true, 2))
        assertTrue(CatalogScope("shared").showLibraries(true, 2))
        assertFalse(CatalogScope("shared").showLibraries(true, 1))
        assertTrue(CatalogScope().showLibraries(false, 2))
        assertFalse(CatalogScope("private").showLibraries(true, 2))
        assertTrue(CatalogScope(branch = "household").showLibraries(true, 1))
        assertTrue(CatalogScope("shared", "household").showLibraries(true, 0))
    }

    @Test
    fun invisibleDestinationsCannotBeSelectedForUpload() {
        val shared = JSONObject().put("ID", "household").put("Name", "Household").put("Visibility", "shared")
        val s = shelf(book("a", ""))
        val choices = UploadChoices(null, listOf(shared))
        val onlyPrivate = UploadChoices(
            JSONObject().put("Destinations", JSONArray().put(
                JSONObject().put("ID", "mine").put("Name", "Private").put("Visibility", "private")
            )), emptyList(),
        )
        assertFalse(onlyPrivate.canUpload(CatalogScope("shared")))
        assertFalse(onlyPrivate.canUpload(CatalogScope("shared", "mine")))
        assertTrue(onlyPrivate.canUpload(CatalogScope("private")))
        assertTrue(choices.canUpload(CatalogScope("shared")))
        assertFalse(UploadChoices(null, emptyList()).canUpload(CatalogScope()))
        assertTrue(choices.canUpload(CatalogScope("shared", "household")))
        for (branch in listOf("unknown", "revoked")) {
            val filter = CatalogScope("shared", branch)
            assertFalse(choices.canUpload(filter))
            assertTrue(choices.initial(filter).isEmpty())
            assertTrue(s.scoped(filter).books.isEmpty())
        }
        assertTrue(s.scoped(CatalogScope("unknown")).books.isEmpty())
    }

    @Test
    fun homeRestoresShelvesAndLibraryKeepsItsOwnSelection() {
        val nav = BrowseState()
        nav.select("Library")
        nav.filter = CatalogScope("shared", "household")
        val section = nav.page
        section.format = "audio"
        section.query = "sea"
        section.order = "recent"
        section.status = "current"
        nav.list = true
        section.clearFilters()
        assertFalse(section.hasFilters)
        assertEquals("sea", section.query)
        assertEquals("recent", section.order)
        assertTrue(nav.list)
        nav.select("Home")
        assertFalse(nav.filter.filtered)
        nav.filter = CatalogScope("private")
        nav.page.query = "temp"
        nav.page.status = "finished"
        nav.select("Home")
        assertFalse(nav.filter.filtered)
        assertFalse(nav.page.hasFilters)
        assertTrue(nav.page.query.isBlank())
        nav.select("Library")
        assertEquals(CatalogScope("shared", "household"), nav.filter)
        assertEquals("sea", nav.page.query)
        assertEquals("recent", nav.page.order)
    }

    @Test
    fun returningToLibraryPreservesPlaybackAndFilters() {
        val nav = BrowseState()
        val original = Library.browser
        val route = Library.route
        val returnTo = Library.returnTo
        val current = Library.current
        val playing = Library.playing
        val at = Library.at
        try {
            Library.browser = nav
            nav.select("Library")
            nav.filter = CatalogScope("private")
            nav.page.query = "June"
            val page = nav.page
            Library.current = "fixture-audio"
            Library.at = 42.0
            for (screen in listOf("read", "player")) {
                for (play in listOf(true, false)) {
                    nav.select("Collections")
                    nav.stack.add(Section("Collections", "club"))
                    Library.route = screen
                    Library.returnTo = "book"
                    Library.playing = play
                    Library.openLibrary()
                    assertEquals("home", Library.route)
                    assertEquals("home", Library.returnTo)
                    assertEquals("Library", nav.tab)
                    assertSame(page, nav.page)
                    assertEquals("June", nav.page.query)
                    assertEquals(CatalogScope("private"), nav.filter)
                    assertEquals("fixture-audio", Library.current)
                    assertEquals(play, Library.playing)
                    assertEquals(42.0, Library.at, 0.0)
                }
            }
        } finally {
            Library.browser = original
            Library.route = route
            Library.returnTo = returnTo
            Library.current = current
            Library.playing = playing
            Library.at = at
        }
    }
}
