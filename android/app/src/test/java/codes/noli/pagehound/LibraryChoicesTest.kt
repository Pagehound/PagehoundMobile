package codes.noli.pagehound

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class LibraryChoicesTest {
    @Test
    fun cardFormatsDescribeOnlyTheProjectedEditions() {
        val tile = JSONObject().put("Pair", "hidden").put("HasEbook", true).put("HasAudio", false)
        assertEquals("Ebook", BookFormats(tile).label)
        tile.put("HasAudio", true)
        assertEquals("Ebook and audiobook", BookFormats(tile).label)
        tile.put("HasEbook", false)
        assertEquals("Audiobook", BookFormats(tile).label)
        assertEquals("", BookFormats(JSONObject()).label)
    }

    private val mine = JSONObject("""{"ID":"my","Name":"Private","Visibility":"private"}""")
    private val family = JSONObject("""{"ID":"one","Name":"Home","Visibility":"shared"}""")
    private val second = JSONObject("""{"ID":"two","Name":"School","Visibility":"shared"}""")

    private fun choices(vararg available: JSONObject, preferPrivate: Boolean = false) =
        UploadChoices(
            JSONObject().put("DefaultPrivate", preferPrivate).put("Destinations", JSONArray(available)),
            listOf(family, second),
        )

    @Test
    fun contributorChoosesAmongNamedDestinations() {
        assertEquals("one", choices(mine, family).initial(CatalogScope()))
        assertEquals("", choices(mine, family, second).initial(CatalogScope()))
        assertEquals("", choices(second, family, mine).initial(CatalogScope()))
        assertEquals("two", choices(second, family, mine).initial(CatalogScope(branch = "two")))
        assertEquals("my", choices(family, mine, preferPrivate = true).initial(CatalogScope()))
        assertEquals("one", choices(family, mine, preferPrivate = true).initial(CatalogScope(branch = "one")))
    }

    @Test
    fun privateOrRevokedSelectionNeverDefaultsToAnotherLibrary() {
        assertEquals("my", choices(mine, family).initial(CatalogScope("private")))
        assertEquals("", choices(family).initial(CatalogScope("private")))
        assertEquals("", choices(family, preferPrivate = true).initial(CatalogScope()))
        assertEquals("", choices(family).initial(CatalogScope(branch = "two")))
        assertEquals("", choices().initial(CatalogScope()))
        assertEquals("my", choices(mine).initial(CatalogScope()))
        assertTrue(choices().destinations.isEmpty())
    }

    @Test
    fun oldServersUseTheirGrantedLibraries() {
        assertEquals("one", UploadChoices(null, listOf(family)).initial(CatalogScope()))
        assertEquals("", UploadChoices(null, listOf(family, second)).initial(CatalogScope()))
    }

    private fun book(id: String, pair: String, kind: String, library: String, visibility: String) =
        JSONObject(
            """{"ID":"$id","Pair":"$pair","Generation":"g","Timeline":1,"Kind":"$kind",
                "Title":"Story","Author":"Reader","Place":{"Seconds":0,"Updated":0},
                "Library":"$library","Visibility":"$visibility"}"""
        )

    @Test
    fun sharingReturnsToTheFilteredLibraryWhenTheSameIdChangesAudience() {
        val personal = Book(book("volume", "", "epub", "my", "private"))
        val shared = Book(book("volume", "", "epub", "one", "shared"))
        assertEquals("home", CatalogScope("private").afterSharing("book", shared))
        assertEquals("home", CatalogScope("shared").afterSharing("book", personal))
        assertEquals("home", CatalogScope(branch = "two").afterSharing("book", shared))
        assertEquals("home", CatalogScope().afterSharing("book", null))
        assertEquals("book", CatalogScope("private").afterSharing("book", personal))
        assertEquals("book", CatalogScope().afterSharing("book", shared))
    }

    @Test
    fun mixedWorkHasOneVisibleEditionInEachScopedView() {
        val shelf = Shelf(
            JSONObject("""{"Download":true,"Analyze":false,"Manage":false}""")
                .put("Items", JSONArray()
                    .put(book("ebook", "audio", "epub", "my", "private"))
                    .put(book("audio", "ebook", "audio", "one", "shared")))
        )
        assertTrue(shelf.hasPrivate)
        val shared = shelf.scoped(CatalogScope("shared"))
        assertNull(shared.ebook(shared.books.values.single()))
        val private = shelf.scoped(CatalogScope("private"))
        assertNull(private.audio(private.books.values.single()))
        assertTrue(private.recordings.isEmpty())
        assertTrue(shelf.scoped(CatalogScope("private", "one")).books.isEmpty())
        assertEquals(2, shelf.books.size)
    }

    @Test
    fun collectionMembershipCountsEveryFileInTheSelectedScope() {
        val shelf = Shelf(
            JSONObject("""{"Download":true,"Analyze":false,"Manage":false,"PrivateLibrariesV1":true}""")
                .put("Items", JSONArray()
                    .put(book("ebook", "audio", "epub", "my", "private").put("Work", "audio"))
                    .put(book("audio", "ebook", "audio", "one", "shared").put("Work", "audio"))
                    .put(book("copy", "", "epub", "one", "shared").put("Work", "audio"))
                    .put(book("otherBook", "", "epub", "one", "shared").put("Work", "otherBook")))
        )
        val collection = JSONObject("""{"Items":["ebook"]}""")
        val audio = shelf.books.getValue("audio")
        assertTrue(audio.work in shelf.worksIn(collection))
        assertTrue(shelf.books.getValue("copy").work in shelf.worksIn(collection))
        assertFalse(shelf.books.getValue("otherBook").work in shelf.worksIn(collection))
        val shared = shelf.scoped(CatalogScope("shared"))
        assertFalse(audio.work in shared.worksIn(collection))
        assertTrue(audio.work in shared.worksIn(JSONObject("""{"Items":["copy","gone"]}""")))
    }

    @Test
    fun seriesActionHonorsPrivateEditionPermissions() {
        val b = book("ebook", "", "epub", "my", "private").put("AudienceRevision", 4)
        assertFalse(Book(b.put("SharingActions", JSONArray().put("delete_private"))).canShare)
        assertTrue(Book(b.put("SharingActions", JSONArray().put("share"))).canShare)
    }

    private fun pair(
        ebook: JSONObject = book("ebook", "audio", "epub", "my", "private"),
        audio: JSONObject = book("audio", "ebook", "audio", "one", "shared"),
        analyze: Boolean = false,
    ) = Shelf(
        JSONObject("""{"Download":true,"Manage":false,"PrivateLibrariesV1":true}""")
            .put("Analyze", analyze)
            .put("Items", JSONArray().put(ebook).put(audio))
    )

    @Test
    fun privateAnalysisNeedsDirectPermissionInEitherDirection() {
        val restricted = pair()
        val reversed = pair(
            book("ebook", "audio", "epub", "one", "shared"),
            book("audio", "ebook", "audio", "my", "private"),
        )
        val shared = pair(ebook = book("ebook", "audio", "epub", "one", "shared"))
        val permitted = pair(analyze = true)
        fun Shelf.allows(action: String) =
            allowsAnalysis(books.getValue("ebook"), books.getValue("audio"), action)
        for (op in listOf("start", "again", "pause", "approve", "retry", "cancel")) {
            assertFalse(restricted.allows(op))
            assertFalse(reversed.allows(op))
            assertTrue(permitted.allows(op))
            assertEquals(op == "start" || op == "again", shared.allows(op))
        }
    }

    @Test
    fun queuedActionsRemainBoundToBothEditions() {
        val original = pair()
        val unchanged = pair(audio = book("audio", "ebook", "audio", "one", "shared")
            .put("Place", JSONObject("""{"Seconds":5,"Updated":1}""")))
        assertTrue(original.samePair("ebook", unchanged))
        for ((field, value) in listOf(
            "Generation" to "new", "AudienceRevision" to 2, "PairRevision" to 3, "Pair" to "other"
        )) {
            val modified = pair(audio = book("audio", "ebook", "audio", "one", "shared").put(field, value))
            assertFalse(original.samePair("ebook", modified))
            assertFalse(original.samePair("audio", modified))
        }
        assertFalse(original.samePair("ebook", original.scoped(CatalogScope("private"))))
    }

    @Test
    fun uploadAlternativesRequireTheCorrectDestination() {
        val match = JSONObject("""{"Library":"one","Duplicate":false}""")
        assertNull(choices(mine).alternative(match))
        assertNull(choices(mine, second).alternative(match))
        assertEquals("share", choices(mine, family).alternative(match))
        match.put("Duplicate", true)
        assertEquals("open_shared", choices(mine).alternative(match))
        assertEquals("open_shared", choices(mine, family).alternative(match))
        assertFalse(choices(family).canUpload(CatalogScope("private")))
        assertTrue(choices(mine).canUpload(CatalogScope("private")))
        assertTrue(choices(family).canUpload(CatalogScope()))
        assertEquals(null, choices(mine).destinations.single().audienceHint())
        assertEquals("Everyone in Home can open this book.", choices(family).shared.single().audienceHint())
    }

    @Test
    fun duplicateReviewOnlyOpensTheExactDestination() {
        val private = choices(mine).destinations.single()
        val shared = choices(family).destinations.single()
        for (destination in listOf(private, shared)) {
            val other = if (destination.private) shared else private
            val existing = JSONObject()
                .put("Item", "exact-copy").put("Library", destination.id)
                .put("Duplicate", true).put("Kind", if (destination.private) "epub" else "audio")
                .put("Title", "Existing edition").put("Author", "A. Reader")
            val review = JSONObject().put("Library", destination.id)
                .put("Existing", existing).put("Title", "Incoming edition")
            assertEquals("Existing edition", review.existingAt(destination)?.getString("Title"))
            assertEquals("exact-copy", review.existingAt(destination)?.getString("Item"))
            assertNull(review.existingAt(other))
            assertNull(review.existingAt(null))
            assertNull(review.put("Library", other.id).existingAt(other))
            review.put("Library", destination.id)
            existing.put("Duplicate", false)
            assertNull(review.existingAt(destination))
            existing.put("Duplicate", true).put("Item", "")
            assertNull(review.existingAt(destination))
        }
        assertEquals("Open private edition", private.openEditionLabel())
        assertEquals("Open shared edition", shared.openEditionLabel())
    }

    @Test
    fun privateStorageOnlyShowsWhenLimited() {
        val options = JSONObject().put("Enabled", true).put("UsedBytes", 120)
        assertFalse(null.hasStorageLimit())
        assertFalse(options.hasStorageLimit())
        assertFalse(options.put("QuotaBytes", JSONObject.NULL).hasStorageLimit())
        assertTrue(options.put("QuotaBytes", 1024).hasStorageLimit())
        assertFalse(options.put("Enabled", false).hasStorageLimit())
    }

    @Test
    fun resultCountNamesTheLibraryOrAudienceAndDirectory() {
        val libraries = listOf(mine, family, second)
        fun CatalogScope.count(count: Int, kind: String = "Books") = resultCount(count, kind, libraries)
        assertEquals("1 private book", CatalogScope("private").count(1))
        assertEquals("2 shared books", CatalogScope("shared").count(2))
        assertEquals("1 book in Home", CatalogScope("shared", "one").count(1))
        assertEquals("3 authors in School", CatalogScope(branch = "two").count(3, "Authors"))
        assertEquals("1 series in Private", CatalogScope("private").count(1, "Series"))
        assertEquals("1 collection in Shared", CatalogScope("shared").count(1, "Collections"))
        assertEquals("1 genre", CatalogScope().count(1, "Genres"))
        assertEquals("2 books", CatalogScope().count(2))
    }

    @Test
    fun scopedAssetsHideCompanionsAndTiming() {
        val shelf = pair()
        val assets = listOf("ebook", "audio", "timing:ebook").map { JSONObject().put("Key", it) }
        fun visible(id: String, scope: CatalogScope) =
            shelf.downloadAssets(id, scope, assets).map { it.getString("Key") }
        assertEquals(listOf("ebook", "audio", "timing:ebook"), visible("audio", CatalogScope()))
        assertEquals(listOf("audio"), visible("audio", CatalogScope("shared")))
        assertEquals(listOf("ebook"), visible("ebook", CatalogScope("private")))
        assertEquals(listOf("audio"), visible("audio", CatalogScope(branch = "one")))
        assertEquals(emptyList<String>(), visible("ebook", CatalogScope("shared")))
        assertEquals(listOf("ebook"), visible("", CatalogScope("private")))
    }

    @Test
    fun carUsesProjectedRecordingWithItsOwnPlace() {
        val shelf = Shelf(
            JSONObject("""{"Download":true,"Analyze":false,"Manage":false,"RecordingIDs":["mine"]}""")
                .put("Items", JSONArray()
                    .put(book("mine", "", "audio", "my", "private"))
                    .put(book("copy", "", "audio", "one", "shared")
                        .put("Place", JSONObject("""{"Seconds":27,"Updated":100}"""))))
        )
        assertEquals("mine", shelf.carRecordings(CatalogScope()).single().id)
        assertEquals(0.0, shelf.carRecordings(CatalogScope()).single().seconds, 0.0)
        assertEquals(27.0, shelf.carRecordings(CatalogScope("shared")).single().seconds, 0.0)
        assertEquals("mine", shelf.carRecordings(CatalogScope("private")).single().id)
    }

    @Test
    fun pendingChoiceCannotMaskRecoveryOrDiscardAPlace() {
        for (route in listOf("read", "player", "home", "book")) {
            val focused = route == "read" || route == "player"
            val warning = LibraryNotices("Not saved", "Unsaved time 1:05", true, true, route)
            assertEquals("Not saved Unsaved time 1:05", warning.message)
            assertFalse(warning.showRetry)
            val stopped = LibraryNotices("Playback stopped", "", false, true, route)
            assertEquals("Playback stopped", stopped.message)
            assertEquals(!focused, stopped.showRetry)
            val pending = LibraryNotices("", "", false, true, route)
            assertTrue(pending.message.isEmpty())
            assertEquals(!focused, pending.showRetry)
        }
    }
}
