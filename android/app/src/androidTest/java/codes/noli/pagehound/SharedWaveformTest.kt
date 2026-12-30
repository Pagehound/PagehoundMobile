package codes.noli.pagehound

import java.security.MessageDigest
import mobile.Mobile
import org.json.JSONArray
import org.junit.Assert.*
import org.junit.Test

/** The values every Pagehound app checks, through the compiled Go library. */
class SharedWaveformTest {
    private fun bars(levels: ByteArray, count: Long) =
        JSONArray(Mobile.waveformBars(levels, count)).let { row -> DoubleArray(row.length(), row::getDouble) }

    @Test
    fun reduction() {
        val levels = ByteArray(1000) { (it * it % 151 + if (it / 125 % 2 == 1) 60 else 20).toByte() }
        assertEquals(
            "08ca9ab1ddf88b3880b58071e29b89f3248c4168301ddc58fbaa3d10f9a3da23",
            MessageDigest.getInstance("SHA-256").digest(levels).joinToString("") { "%02x".format(it) },
        )
        val near = .00005001
        assertArrayEquals(doubleArrayOf(.2532, .9173, .2461, .8979, .2354, 1.0, .2, .9315), bars(levels, 8), near)
        val all = bars(levels, 96)
        assertEquals(96, all.size)
        assertArrayEquals(doubleArrayOf(.2, .572, .6057, .3474, .4125, .4928), all.copyOf(6), near)
        assertArrayEquals(doubleArrayOf(.9402, .6473, .9568), all.copyOfRange(93, 96), near)
        assertEquals(61.1498, all.sum(), near)
        val quiet = byteArrayOf(150.toByte(), 152.toByte(), 151.toByte(), 150.toByte())
        assertArrayEquals(doubleArrayOf(.9373, 1.0, .9686, .9373), bars(quiet, 4), near)
        assertArrayEquals(DoubleArray(96), bars(ByteArray(200), 96), 0.0)
    }
}
