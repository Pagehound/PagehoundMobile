package codes.noli.pagehound

import org.junit.Assert.*
import org.junit.Test

class WaveformTest {
    // Matches WaveformTests.swift. One unit is one dp or point.
    @Test
    fun bars() {
        val full = WaveShape.bar(0, 1.0, 480f, 56f, 2f)
        assertEquals(2.9f, full.width, .001f)
        assertEquals(1.05f, full.left, .001f)
        assertEquals(51.52f, full.height, .001f)
        assertEquals(28f, full.center.y, .001f)
        assertEquals(476.05f, WaveShape.bar(95, 1.0, 480f, 56f, 2f).left, .01f)
        // An even line on a wide player is round dots, on a card at least 2.
        assertEquals(2.9f, WaveShape.bar(0, 0.0, 480f, 56f, 2f).height, .001f)
        assertEquals(2f, WaveShape.bar(0, 0.0, 192f, 32f, 2f).height, .001f)
        assertTrue(full.width > 480f / 96 - full.width)
    }

    @Test
    fun position() {
        assertEquals(0, (0 until 96).count { WaveShape.played(it, 0.0) })
        assertEquals(48, (0 until 96).count { WaveShape.played(it, .5) })
        assertEquals(49, (0 until 96).count { WaveShape.played(it, .501) })
        assertEquals(96, (0 until 96).count { WaveShape.played(it, 1.0) })
    }

    @Test
    fun chapters() {
        assertEquals(listOf(10f, 20f, 90f), WaveShape.marks(listOf(0.0, 10.0, 12.0, 20.0, 90.0, 99.0), 100.0, 100f, 8f, 3f))
        assertTrue(WaveShape.marks(listOf(1.0), 0.0, 100f, 8f, 3f).isEmpty())
    }

    // The web's shape for job progress, never for a recording.
    @Test
    fun decoration() {
        assertEquals(96, WaveShape.decoration.size)
        for ((i, value) in listOf(0 to 0.7194, 46 to 0.9781, 95 to 0.3857)) assertEquals(value, WaveShape.decoration[i], .0001)
    }

    @Test
    fun activity() {
        val job = """{"ID":"%s","Item":"a","Ebook":"e%s","Kind":"align","State":"running","Refresh":true}"""
        val jobs = listOf("1" to "1", "2" to "1", "3" to "2", "4" to "3", "5" to "4", "6" to "5")
            .joinToString(",") { (id, book) -> job.format(id, book) }
        val view = ActivityView(
            """{"Summary":null,"Entries":[{"Key":"a","Item":"a","Jobs":[$jobs],"Wave":null,"Failures":null}],"Empty":"","Every":10}"""
        )
        assertNull(view.summary)
        assertEquals(10, view.every)
        assertEquals(listOf("e1", "e2", "e3", "e4"), view.refresh)
        assertNull(view.entries.single().optJSONObject("Wave"))
        assertEquals("No jobs yet.", ActivityView("""{"Summary":null,"Entries":[],"Empty":"No jobs yet.","Every":12}""").empty)
    }

    @Test
    fun answers() {
        assertTrue(WaveShape.parse("").isEmpty())
        assertTrue(WaveShape.parse("[0.2,1]").isEmpty())
        assertEquals(List(96) { .5 }, WaveShape.parse(List(96) { .5 }.toString()))
    }
}
