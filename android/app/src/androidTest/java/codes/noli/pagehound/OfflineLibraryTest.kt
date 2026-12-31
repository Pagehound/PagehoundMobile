package codes.noli.pagehound

import android.content.Context
import android.content.ContextWrapper
import android.os.SystemClock
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.net.Socket
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The whole offline library, from a start without a server to sign-out. Run it
 * alone, with scripts/outage.py in front of the isolated fixture.
 */
@RunWith(AndroidJUnit4::class)
class OfflineLibraryTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()

    private fun <T> main(action: () -> T): T {
        var result: Result<T>? = null
        instrumentation.runOnMainSync { result = runCatching(action) }
        return result!!.getOrThrow()
    }

    private fun until(what: String, timeout: Long = 15_000, check: () -> Boolean): Long {
        val start = SystemClock.elapsedRealtime()
        while (SystemClock.elapsedRealtime() < start + timeout) {
            if (main(check)) return SystemClock.elapsedRealtime() - start
            SystemClock.sleep(50)
        }
        throw AssertionError(main { "Timed out: $what. " + Library.error + Library.recovery })
    }

    private fun connection(mode: String) =
        Socket("127.0.0.1", 29435).use {
            it.getOutputStream().write("GET /$mode HTTP/1.0\r\n\r\n".toByteArray())
            assertTrue(it.getInputStream().readBytes().decodeToString().contains("200"))
        }

    // Everything a new process does, without ending the test's own.
    private fun restart() {
        main { Library.useDownloads() }
        until("open saved") { Library.offline && !Library.busy }
        val shown = main { Library.clientEpoch }
        main { Library.leaveDownloads(discard = true) }
        until("restart") { Library.clientEpoch > shown }
    }

    @Test
    fun offlineAndBack() {
        assumeTrue(InstrumentationRegistry.getArguments().getString("outage") == "true")
        val root = File(instrumentation.targetContext.noBackupFilesDir, "offline-test")
        root.deleteRecursively()
        root.mkdirs()
        val context = object : ContextWrapper(instrumentation.targetContext) {
            override fun getNoBackupFilesDir() = root
            override fun getApplicationContext(): Context = this
        }
        connection("up")
        main { Library.start(context) }
        val screen = ActivityScenario.launch(MainActivity::class.java)
        try {
            until("no sign-in") { !Library.busy }
            main { Library.login("127.0.0.1:29434", "reader", "synthetic-fixture") }
            until("sign in") { Library.client != null && !Library.busy && Library.service != null }
            val audio = main { Library.shelf!!.recordings.first { it.title == "Bracken" } }
            val total = main { Library.shelf!!.books.size }
            main { Library.client!!.download(audio.id, true) }
            until("download", 30_000) { mobile.Mobile.canOpenSaved(root.path) &&
                Library.client!!.downloads(audio.id).contains("\"Key\":\"${audio.id}\",\"Title\":\"Audiobook\",\"State\":\"Downloaded\"") }

            connection("refuse")
            restart()
            until("saved library", 5_000) { Library.offline && Library.savedAt > 0 }
            main {
                val shelf = Library.shelf!!
                assertEquals(total, shelf.books.size)
                assertTrue(shelf.books.getValue(audio.id).ready)
                assertEquals(listOf(audio.id), shelf.carRecordings(CatalogScope()).map { it.id })
                val other = shelf.recordings.first { it.id != audio.id }
                Library.listen(other)
                assertEquals("home", Library.route)
                Library.browser.select("Library")
                Library.listen(shelf.books.getValue(audio.id), 12.0)
            }
            until("playing") { Library.playing && Library.at > 12.5 }

            // Nothing interrupts playback, however long the server is back.
            connection("up")
            val epoch = main { Library.clientEpoch }
            val end = SystemClock.elapsedRealtime() + 36_000
            while (SystemClock.elapsedRealtime() < end) {
                main {
                    assertEquals(epoch, Library.clientEpoch)
                    if (Library.at > 50) Library.service!!.seek(20.0)
                    assertTrue(Library.playing)
                }
                SystemClock.sleep(500)
            }
            val place = main {
                Library.service!!.pause()
                Library.back()
                Library.at
            }
            SystemClock.sleep(5_000)
            assertEquals("a short pause", epoch, main { Library.clientEpoch })
            until("reconnect after a pause", 90_000) { !Library.offline && Library.client != null }
            main {
                assertEquals("Library", Library.browser.tab)
                assertEquals("", Library.current)
                assertEquals(place, Library.shelf!!.books.getValue(audio.id).seconds, 1.0)
                assertEquals(1L, mobile.Mobile.unsyncedCount(root.path))
                Library.listen(Library.shelf!!.books.getValue(audio.id))
            }
            until("continue") { Library.playing && Library.at >= place - 1 && Library.at < place + 5 }
            main {
                Library.service!!.pause()
                Library.back()
            }

            // The same after starting over, without a library on screen.
            connection("refuse")
            restart()
            until("offline again") { Library.offline && Library.savedAt > 0 }
            main { Library.listen(Library.shelf!!.books.getValue(audio.id), 40.0) }
            until("playing offline") { Library.playing && Library.at > 40.5 }
            val further = main {
                Library.service!!.pause()
                Library.back()
                Library.at
            }
            connection("up")
            until("saved") { Library.client!!.canLeaveLibrary() }
            main { Library.leaveDownloads(discard = true) }
            until("online") { !Library.offline && Library.client != null && !Library.busy }
            main {
                assertEquals(further, Library.shelf!!.books.getValue(audio.id).seconds, 1.0)
                assertEquals(1L, mobile.Mobile.unsyncedCount(root.path))
            }

            // If the last place can't be saved, nothing is replaced or unloaded.
            connection("refuse")
            restart()
            until("offline once more") { Library.offline && Library.savedAt > 0 }
            main { Library.listen(Library.shelf!!.books.getValue(audio.id), 20.0) }
            until("playing once more") { Library.playing && Library.at > 20.5 }
            connection("up")
            val blocked = File(root, "PagehoundOffline/index.new")
            assertTrue(blocked.mkdir())
            val kept = main {
                Library.back()
                Library.reconnect()
                Library.clientEpoch
            }
            until("last save fails") { !Library.connecting && Library.unconfirmed.isNotEmpty() }
            SystemClock.sleep(1_000)
            main {
                assertEquals(kept, Library.clientEpoch)
                assertEquals(audio.id, Library.current)
                Library.confirmSwitch = false
                assertTrue(blocked.delete())
                Library.service!!.seek(21.0)
            }
            until("saved after all") { Library.unconfirmed.isEmpty() }
            main {
                Library.service!!.clear()
                Library.current = ""
                Library.error = ""
            }

            // Asking while the server is away says so and changes nothing.
            connection("silent")
            restart()
            val waited = until("silent server", 9_000) { Library.offline && Library.savedAt > 0 }
            assertTrue("$waited", waited in 2_000..6_000)
            connection("refuse")
            until("first attempt ends") { !Library.openingLibrary }
            main { Library.reconnect() }
            until("answer") { !Library.connecting && Library.error.isNotEmpty() }
            assertTrue(main { Library.offline })

            // Sign out in the middle of an attempt.
            connection("silent")
            main {
                Library.error = ""
                Library.reconnect()
            }
            until("attempt") { Library.openingLibrary }
            main { Library.logout(erase = true) }
            until("signed out") { Library.client == null && !Library.busy }
            assertFalse(mobile.Mobile.canOpenSaved(root.path))
            assertEquals(emptyList<String>(), root.list()!!.toList())
        } finally {
            connection("up")
            main { Library.logout() }
            screen.close()
            root.deleteRecursively()
        }
    }
}
