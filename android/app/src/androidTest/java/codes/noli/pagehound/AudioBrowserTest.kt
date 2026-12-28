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
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/** Same-process controller harness. Requires the isolated loopback fixture. */
@RunWith(AndroidJUnit4::class)
class AudioBrowserTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()

    // The controller tests have no MainActivity to supply the storage root.
    private lateinit var parent: java.nio.file.Path
    private var previousDirectory = ""

    @Before
    fun prepareStorage() {
        parent =
            java.nio.file.Files.createTempDirectory(
                instrumentation.targetContext.noBackupFilesDir.toPath(),
                "fixture",
            )
        main {
            previousDirectory = Library.directory
            Library.directory = parent.toString()
        }
    }

    @After
    fun removeStorage() {
        main { Library.directory = previousDirectory }
        parent.toFile().deleteRecursively()
    }

    private fun <T> main(action: () -> T): T {
        var result: Result<T>? = null
        instrumentation.runOnMainSync { result = runCatching(action) }
        return result!!.getOrThrow()
    }

    private fun until(timeout: Long = 15000, check: () -> Boolean) {
        val end = SystemClock.elapsedRealtime() + timeout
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
    fun catalogRecovery() {
        org.junit.Assume.assumeTrue(
            InstrumentationRegistry.getArguments().getString("busyCatalog") == "true"
        )
        main { Library.login("127.0.0.1:29432", "reader", "synthetic-fixture") }
        try {
            until { !Library.busy }
            main {
                assertTrue(Library.openingLibrary)
                assertNull(Library.client)
                assertNull(Library.shelf)
                Library.retryLibrary()
            }
            until { !Library.busy }
            main {
                assertFalse(Library.openingLibrary)
                assertNotNull(Library.client)
                assertEquals(616, Library.shelf?.books?.size)
            }
        } finally {
            main { Library.logout() }
        }
    }

    @Test
    fun downloadedPlayback() {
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
            main { Library.login("127.0.0.1:29432", "reader", "synthetic-fixture") }
            until { !Library.busy }
            val client = main { Library.client!! }
            val audio = main { Library.shelf!!.recordings.first { it.title == "Bracken" } }
            val opts = org.json.JSONObject(client.downloads("")).getJSONObject("Settings")
            assertTrue(opts.getBoolean("EPUB"))
            assertFalse(opts.getBoolean("Audio"))
            assertTrue(opts.getBoolean("Timing"))
            client.setAutomatic("epub", false)
            client.setAutomatic("timing", false)
            fun drain() {
                repeat(80) { if (!client.runDownloads(false, false, false)) return }
                fail("queue timeout")
            }
            client.download(audio.pair, true)
            client.download(audio.id, true)
            drain()
            client.download("timing:" + audio.pair, true)
            drain()
            main { Library.useDownloads() }
            until { !Library.busy && Library.offline }
            val local = main { Library.client!! }
            assertTrue(org.json.JSONObject(local.section(audio.pair, 0)).getBoolean("Ready"))
            assertEquals(2L, local.cue(audio.id, 9.0))
            main {
                browser.setMediaItem(MediaItem.Builder().setMediaId(audio.id).build())
                browser.prepare()
                browser.play()
            }
            until { browser.isPlaying }
            main { browser.seekTo(1, 1000) }
            until { browser.currentMediaItemIndex == 1 && Library.at > 34 }
            main { browser.pause() }
            until {
                !browser.isPlaying &&
                    !Library.playing &&
                    mobile.Mobile.unsyncedCount(parent.toString()).toInt() > 0
            }
            // Simulate a full disk at the last offline save. A voluntary
            // switch must leave the reader in control of this position.
            java.nio.file.Files.createDirectory(parent.resolve("PagehoundOffline/index.new"))
            main { Library.service!!.seek(44.0) }
            until { !local.canLeaveLibrary() && Library.unconfirmed.contains("44") }
            main { Library.leaveDownloads() }
            until { Library.confirmSwitch && !Library.busy }
            main {
                Library.confirmSwitch = false
                assertTrue(Library.offline)
                assertEquals("Unsaved time " + time(44.0), Library.unconfirmed)
            }
            val marker = parent.resolve("PagehoundOffline/index.new")
            java.nio.file.Files.delete(marker)
            main { Library.service!!.seek(45.0) }
            until { local.canLeaveLibrary() && Library.unconfirmed.isEmpty() }
            java.nio.file.Files.createDirectory(marker)
            main { Library.service!!.seek(46.0) }
            until { !local.canLeaveLibrary() && Library.unconfirmed.contains("46") }
            main { Library.leaveDownloads() }
            until { Library.confirmSwitch && !Library.busy }
            main {
                Library.confirmSwitch = false
                Library.leaveDownloads(discard = true)
            }
            until { Library.client == null }
            assertTrue(mobile.Mobile.unsyncedCount(parent.toString()).toInt() > 0)
        } finally {
            main {
                browser.release()
                Library.logout()
            }
        }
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
            // Resume may start on track two. Seek to the first track explicitly.
            main { browser.seekTo(0, 2000) }
            until { Library.at in 1.9..5.0 }
            main { browser.pause() }
            until {
                !Library.playing &&
                    (Library.shelf?.books?.get(b.mediaId)?.seconds ?: -1.0) in 1.9..5.0
            }
            assertTrue(before >= 0)
            // Establish a tie at 25s. A mapped manual scroll moves the active
            // recording into track two. Also queue a stale save behind the edit.
            val reader = main { Library.shelf!!.books[b.mediaId]!!.pair }
            val client = main { Library.client!! }
            client.section(reader, 1)
            main {
                Library.edit(reader, "follow", "together")
                Library.edit(reader, "place", "consent", spine = 1)
            }
            until {
                Library.at in 24.99..25.01 && Library.shelf!!.books[reader]!!.raw.getBoolean("Tied")
            }
            main { browser.play() }
            until { browser.isPlaying }
            main {
                Library.edit(reader, "place", spine = 1, paragraph = 6)
                Library.edit(b.mediaId, "place", time = 26.5)
            }
            until {
                browser.isPlaying && browser.currentMediaItemIndex == 1 && Library.at in 41.5..45.0
            }
            fun saved() = Library.shelf!!.books[b.mediaId]!!.seconds
            until(24000) { saved() in 56.0..61.0 }
            val automatic = main { saved() }
            until { Library.at > automatic + 0.4 }
            main { browser.pause() }
            until { !Library.playing && saved() > automatic }
            assertEquals(6, main { Library.shelf!!.books[reader]!!.place.getInt("Paragraph") })
            main { Library.edit(reader, "follow", "ask") }
            until { Library.shelf!!.books[reader]!!.raw.getString("Follow") == "ask" }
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
