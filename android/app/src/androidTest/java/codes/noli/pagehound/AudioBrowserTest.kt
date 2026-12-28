package codes.noli.pagehound

import android.content.ComponentName
import android.os.SystemClock
import androidx.media3.common.MediaItem
import androidx.media3.session.MediaBrowser
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.util.concurrent.TimeUnit
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith

/** Same-process controller harness. Requires the isolated loopback fixture. */
@RunWith(AndroidJUnit4::class)
class AudioBrowserTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()

    private fun <T> main(action: () -> T): T {
        var result: Result<T>? = null
        instrumentation.runOnMainSync { result = runCatching(action) }
        return result!!.getOrThrow()
    }

    private fun until(check: () -> Boolean) {
        val end = SystemClock.elapsedRealtime() + 15000
        while (SystemClock.elapsedRealtime() < end) {
            if (main(check)) return
            SystemClock.sleep(100)
        }
        fail(main { "Timed out. " + Library.error })
    }

    @Test
    fun permissionIsScopedToLocalServers() {
        assertTrue(
            localServer("https://books.local:8080") {
                error("multicast resolution before permission")
            }
        )
        assertTrue(localServer("192.168.1.10:443"))
        assertTrue(localServer("https://[fd01::2]"))
        assertTrue(
            localServer("books.example.org") { arrayOf(java.net.InetAddress.getByName("10.0.0.8")) }
        )
        assertFalse(localServer("https://127.0.0.1:29432"))
        assertFalse(
            localServer("books.example.org") {
                arrayOf(java.net.InetAddress.getByName("203.0.113.1"))
            }
        )
    }

    @Test
    fun browseAndPlayById() {
        val context = instrumentation.targetContext
        val future = main {
            MediaBrowser.Builder(
                    context,
                    SessionToken(context, ComponentName(context, AudioService::class.java)),
                )
                .buildAsync()
        }
        val browser = future.get(10, TimeUnit.SECONDS)
        try {
            val root = main { browser.getLibraryRoot(null) }.get(5, TimeUnit.SECONDS).value!!
            fun browse(id: String) =
                main { browser.getChildren(id, 0, 25, null) }.get(5, TimeUnit.SECONDS).value!!
            assertEquals("login", browse(root.mediaId).single().mediaId)
            main { Library.login("127.0.0.1:29432", "reader", "synthetic-fixture") }
            until { !Library.busy }
            assertTrue(main { Library.error }, main { Library.client != null })
            assertTrue(browse(root.mediaId).any { it.mediaId == "all" })
            val b = browse("all").first { it.mediaMetadata.title == "Bracken" }
            assertNull(b.localConfiguration)
            main { browser.search("June Lane", null) }.get(5, TimeUnit.SECONDS)
            val matches =
                main { browser.getSearchResult("June Lane", 0, 25, null) }
                    .get(5, TimeUnit.SECONDS)
                    .value!!
            assertEquals(b.mediaId, matches.single().mediaId)
            main {
                browser.setMediaItem(MediaItem.Builder().setMediaId(b.mediaId).build())
                browser.prepare()
                browser.play()
            }
            until { browser.isPlaying }
            val before = main { Library.at }
            main { browser.seekTo(2000) }
            until { Library.at in 1.9..5.0 }
            main { browser.pause() }
            until {
                !Library.playing &&
                    (Library.shelf?.books?.get(b.mediaId)?.seconds ?: -1.0) in 1.9..5.0
            }
            assertTrue(before >= 0)
            // Exercise absolute time across tracks and drain a live player before
            // replacing the catalog for an unrelated pair.
            main { Library.service!!.seek(40.0) }
            until { browser.currentMediaItemIndex == 1 && Library.at in 39.9..40.1 }
            main {
                Library.service!!.seek(2.0)
                browser.play()
            }
            until { browser.isPlaying && browser.currentMediaItemIndex == 0 }
            val e = main { Library.shelf!!.works.first { it.title == "Low Water" } }
            val a = main { Library.shelf!!.recordings.first { it.title == "Signals" } }
            main { Library.edit(e.id, "join", a.id) }
            until { !Library.busy && browser.mediaItemCount == 0 }
            assertFalse(main { Library.playing })
            assertEquals(a.id, main { Library.shelf!!.books[e.id]!!.pair })
            main { Library.edit(e.id, "separate") }
            until { !Library.busy }
            assertEquals("", main { Library.shelf!!.books[e.id]!!.pair })
            assertEquals("", main { Library.error })
            // The Go catalog can close before the main thread sees expiry.
            val expired = main { Library.client!! }
            val stale = main { Library.shelf!!.books[b.mediaId]!! }
            expired.close()
            main { Library.service!!.start(stale, 0.0) }
            assertEquals(0, main { browser.mediaItemCount })
            main { Library.logout() }
            until { browser.mediaItemCount == 0 }
            assertTrue(browse("all").isEmpty())
            assertEquals("login", browse(root.mediaId).single().mediaId)
        } finally {
            main {
                Library.logout()
                MediaController.releaseFuture(future)
            }
        }
    }
}
