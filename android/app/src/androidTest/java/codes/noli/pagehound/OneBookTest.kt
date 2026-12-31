package codes.noli.pagehound

import android.os.SystemClock
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.json.JSONArray
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Two EPUB files of one book. Requires the isolated fixture, started with --copies. */
@RunWith(AndroidJUnit4::class)
class OneBookTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()

    private fun <T> main(action: () -> T): T {
        var result: Result<T>? = null
        instrumentation.runOnMainSync { result = runCatching(action) }
        return result!!.getOrThrow()
    }

    private fun until(what: String, check: () -> Boolean) {
        val end = SystemClock.elapsedRealtime() + 15_000
        while (SystemClock.elapsedRealtime() < end) {
            if (main(check)) return
            SystemClock.sleep(50)
        }
        throw AssertionError(main { "Timed out: $what. " + Library.error })
    }

    private fun titles() = instrumentation.uiAutomation.run {
        val found = mutableListOf<String>()
        fun visit(node: android.view.accessibility.AccessibilityNodeInfo?) {
            node ?: return
            listOfNotNull(node.text, node.contentDescription).forEach { found.add(it.toString()) }
            for (i in 0 until node.childCount) visit(node.getChild(i))
        }
        visit(rootInActiveWindow)
        found
    }

    private fun shows(vararg text: String, without: String? = null) {
        val end = SystemClock.elapsedRealtime() + 8_000
        while (SystemClock.elapsedRealtime() < end) {
            if (titles().let { it.containsAll(text.toList()) && (without == null || without !in it) }) return
            SystemClock.sleep(200)
        }
        fail(titles().toString())
    }

    private fun node(match: (android.view.accessibility.AccessibilityNodeInfo) -> Boolean): android.view.accessibility.AccessibilityNodeInfo {
        fun find(node: android.view.accessibility.AccessibilityNodeInfo?): android.view.accessibility.AccessibilityNodeInfo? {
            node ?: return null
            if (match(node)) return node
            for (i in 0 until node.childCount) find(node.getChild(i))?.let { return it }
            return null
        }
        return checkNotNull(find(instrumentation.uiAutomation.rootInActiveWindow)) { titles().toString() }
    }

    private fun tap(text: String) {
        val place = android.graphics.Rect()
        node { it.text?.toString() == text }.getBoundsInScreen(place)
        val command = instrumentation.uiAutomation.executeShellCommand("input tap ${place.centerX()} ${place.centerY()}")
        android.os.ParcelFileDescriptor.AutoCloseInputStream(command).use { it.readBytes() }
    }

    @Test
    fun filesAreOneBookAndStaySeparate() {
        val root = File(instrumentation.targetContext.noBackupFilesDir, "one-book-test")
        root.deleteRecursively()
        root.mkdirs()
        val previous = main { Library.directory.also { Library.directory = root.path } }
        val screen = ActivityScenario.launch(MainActivity::class.java)
        try {
            main { Library.login("127.0.0.1:29432", "reader", "synthetic-fixture") }
            until("sign in") { Library.client != null && !Library.busy && Library.shelf != null }
            val files = main { Library.shelf!!.books.values.filter { it.title == "The Tall Tower" } }
            assumeTrue("start the fixture with --copies", files.size == 3)
            val audio = files.single { it.audio }
            val first = files.single { it.id == audio.pair }
            val second = files.single { !it.audio && it.pair.isEmpty() }
            assertEquals(1, files.map { it.work }.toSet().size)
            fun size(b: Book) = "${(b.tracks.sumOf { it.getLong("Bytes") } + 500) / 1000} KB · Shelf"
            fun tiles(format: String = "", branch: String = "") = main {
                val rows = JSONArray(Library.client!!.browseScoped("Books", "", "tall tower", format, "", "", branch, ""))
                List(rows.length()) { rows.getJSONObject(it).getString("ID") }
            }
            assertEquals(listOf(first.id), tiles())
            assertEquals(emptyList<String>(), tiles("missing_audio"))

            // One page lists all three, and opens the other file on its own.
            main { Library.open(first) }
            shows("Editions", "Read", "Listen", size(second))
            main { Library.open(second, related = true) }
            shows("Editions", "Read", "With audiobook · " + size(first), without = "Listen")

            // Places, ratings and pairs stay with their file.
            main { Library.edit(second.id, "rating", time = 4.0) }
            main { Library.edit(second.id, "place", spine = 0, paragraph = 9) }
            until("saved") { Library.shelf!!.books.getValue(second.id).place.getInt("Paragraph") == 9 }
            main {
                val books = Library.shelf!!.books
                assertEquals(4, books.getValue(second.id).raw.getInt("Rating"))
                assertEquals(0, books.getValue(first.id).raw.getInt("Rating"))
                assertEquals(0, books.getValue(first.id).place.getInt("Paragraph"))
                assertEquals("", books.getValue(second.id).pair)
                val next = JSONArray(Library.client!!.browse("Books", "", "tall tower", "", "continue", "recent", "")).getJSONObject(0)
                assertEquals(second.id, next.getString("ID"))
                val tile = JSONArray(Library.client!!.browse("Books", "", "tall tower", "", "", "", "")).getJSONObject(0)
                assertEquals(first.id, tile.getString("ID"))
                assertEquals("", tile.getString("RecentID"))
            }
            // The Library tile opens the first file, so it only says this.
            main {
                Library.browser.select("Library")
                Library.browser.page.query = "tall tower"
                Library.route = "home"
            }
            shows("The Tall Tower", "In progress")

            // A collection with only the second file holds the book.
            main { Library.manage("create", value = "Towers", extra = second.id) }
            until("collection") { Library.shelf!!.collections.any { it.getString("Name") == "Towers" } }
            main {
                val shelf = Library.shelf!!
                val towers = shelf.collections.first { it.getString("Name") == "Towers" }
                assertTrue(first.work in shelf.worksIn(towers))
                Library.browser.select("Collections")
                Library.browser.push(Section("Collections", towers.getString("ID"), "Towers"))
            }
            // Its picker has one row for the book.
            shows("Add books", "The Tall Tower")
            SystemClock.sleep(500)
            tap("Add books")
            shows("Find a book")
            node { it.isEditable }.performAction(
                android.view.accessibility.AccessibilityNodeInfo.ACTION_SET_TEXT,
                android.os.Bundle().apply { putCharSequence(android.view.accessibility.AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, "tall tower") },
            )
            shows("The Tall Tower", "Remove", without = "Add")
            assertEquals(1, titles().count { it == "The Tall Tower" })
            SystemClock.sleep(1_500) // the keyboard moves the button
            tap("Done")
            shows("Add books")
            main {
                val towers = Library.shelf!!.collections.first { it.getString("Name") == "Towers" }
                Library.manage("remove", towers.getString("ID"), extra = first.id, base = towers.getLong("Revision"))
            }
            until("removed") { Library.shelf!!.collections.first { it.getString("Name") == "Towers" }.strings("Items").isEmpty() }

            // A filter hides the audiobook, so the file opened last leads. The
            // row of the audiobook still opens it.
            assertEquals(listOf(second.id), tiles(branch = first.library))
            main {
                Library.browser.filter = CatalogScope(branch = first.library)
                Library.open(Library.shelf!!.books.getValue(first.id))
            }
            shows("Editions", "Read", "0:40 · Annex", without = "Listen")
            main { Library.open(audio, related = true) }
            shows("Listen")
        } finally {
            main {
                Library.logout()
                Library.directory = previous
            }
            screen.close()
            root.deleteRecursively()
        }
    }
}
