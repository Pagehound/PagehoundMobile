package codes.noli.pagehound

import java.io.ByteArrayInputStream
import mobile.Mobile
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class FileTest {
    @Test
    fun shortProviderReads() {
        val bytes = ByteArray(8388611)
        val short =
            object : ByteArrayInputStream(bytes) {
                override fun read(buffer: ByteArray, off: Int, len: Int): Int =
                    super.read(buffer, off, minOf(53, len))
            }
        val counts = mutableListOf<Int>()
        readChunks(short, bytes.size.toLong()) { counts.add(it.size) }
        assertEquals(listOf(8388608, 3), counts)
        for (n in listOf(-1L, 0L, 2L, 4L)) {
            assertThrows(IllegalArgumentException::class.java) {
                readChunks(ByteArrayInputStream(ByteArray(3)), n) { fail("accepted wrong length") }
            }
        }
    }

    @Test
    fun nativePanels() {
        val c = Mobile.connect("127.0.0.1:29432", "reader", "synthetic-fixture", Network())
        try {
            c.reload()
            for (target in listOf("/settings", "/admin", "/themes", "/activity", "/epub")) {
                c.openTools(target)
                val panel = JSONObject(c.management(target, "", "{}"))
                assertTrue(panel.getString("Title").isNotEmpty())
                c.closeTools()
                c.reload()
            }
        } finally {
            c.close()
        }
    }

    @Test
    fun reviewAndCloseTheme() {
        val c = Mobile.connect("127.0.0.1:29432", "reader", "synthetic-fixture", Network())
        try {
            c.reload()
            val upload = checkNotNull(c.uploader("/themes", FileHTTP()))
            try {
                val data =
                    """{"name":"Dusk","colors":{"editor.background":"#212830","editor.foreground":"#ffeecc","textLink.foreground":"#aaddff"}}"""
                        .toByteArray()
                val manifest =
                    JSONArray().put(JSONObject().put("name", "dusk.json").put("size", data.size))
                upload.begin(manifest.toString(), "", true)
                assertTrue(c.needsReload())
                upload.feed(data)
                assertEquals(6, JSONObject(upload.review()).getJSONArray("Colors").length())
            } finally {
                upload.close()
                c.closeTools()
            }
            c.reload()
            assertFalse(c.needsReload())
        } finally {
            c.close()
        }
    }
}
