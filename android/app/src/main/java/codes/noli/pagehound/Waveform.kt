package codes.noli.pagehound

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.*
import androidx.compose.material3.Slider
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.semantics.*
import androidx.compose.ui.unit.*
import codes.noli.pagehound.Library as app
import kotlin.math.*
import kotlinx.coroutines.*
import org.json.JSONArray

// The web, iPhone, Android and desktop players draw the same bars. Keep
// these numbers in step with Waveform.swift.
internal object WaveShape {
    const val COUNT = 96
    const val MUTED = .19f
    private const val FILL = .58f
    private const val TALLEST = .92f

    /** Sizes share the caller's unit. No height yet means a low, even line. */
    fun bar(i: Int, value: Double, width: Float, area: Float, least: Float): Rect {
        val pitch = width / COUNT
        val bar = pitch * FILL
        val height = maxOf(TALLEST * area * value.toFloat(), bar, least)
        return Rect(Offset(i * pitch + (pitch - bar) / 2, (area - height) / 2), Size(bar, height))
    }

    /** The web's drawing for job progress. It stands for no recording. */
    val decoration = List(COUNT) { i ->
        val x = i.toDouble() / COUNT
        fun peak(center: Double, width: Double) = exp(-((x - center) / width).pow(2))
        (3 + (25 * peak(.01, .039) + 8 * peak(.085, .043) + 27 * peak(.236, .048) + 6 * peak(.35, .032) +
            30 * peak(.48, .06) + 7 * peak(.59, .034) + 20 * peak(.724, .05) + 8 * peak(.83, .035) +
            27 * peak(.946, .05)) * (.88 + .12 * sin(x * 398))) / 33
    }

    fun played(i: Int, progress: Double) = i.toDouble() / COUNT < progress

    /** Chapter marks that fit without touching. The start needs no mark. */
    fun marks(starts: List<Double>, duration: Double, width: Float, gap: Float, edge: Float): List<Float> {
        var last = Float.NEGATIVE_INFINITY
        if (duration <= 0) return emptyList()
        return starts.filter { it > 0 }.map { (it / duration * width).toFloat() }
            .filter { x -> (x - last >= gap && x <= width - edge).also { if (it) last = x } }
    }

    fun parse(text: String): List<Double> =
        if (text.isEmpty()) emptyList()
        else JSONArray(text).let { row -> List(row.length()) { row.getDouble(it) } }
            .takeIf { it.size == COUNT }.orEmpty()
}

@Composable
private fun waveHeights(book: Book, plain: (Boolean) -> Unit): List<Double> =
    key(app.clientEpoch, book.id, book.generation) {
        var heights by remember { mutableStateOf(emptyList<Double>()) }
        // The server can finish measuring while this is on screen. Ask again
        // after each catalog check, but only until there is something to draw.
        val check = if (heights.isEmpty()) app.waveChecks else -1
        LaunchedEffect(check) {
            val c = app.client
            if (heights.isNotEmpty() || c == null) return@LaunchedEffect
            val text = withContext(Dispatchers.IO) { c.waveform(book.id, book.generation) }
            if (app.client !== c) return@LaunchedEffect
            if (c.closed()) app.logout("Your session ended. Sign in again.")
            else {
                heights = WaveShape.parse(text)
                plain(heights.isEmpty())
            }
        }
        heights
    }

private fun DrawScope.drawBars(heights: List<Double>, progress: Double, accent: Color, text: Color, top: Float = 0f) {
    for (i in 0 until WaveShape.COUNT) {
        val bar = WaveShape.bar(i, heights.getOrElse(i) { 0.0 }, size.width, size.height - top, 2.dp.toPx())
        drawRoundRect(
            if (WaveShape.played(i, progress)) accent else text.copy(alpha = WaveShape.MUTED),
            bar.topLeft.copy(y = top + bar.top),
            bar.size,
            CornerRadius(bar.width / 2),
        )
    }
}

/** Library progress. The counts beside it are what a screen reader needs. */
@Composable
internal fun WaveMeter(progress: Double) {
    val accent = colors.primary
    val text = colors.onSurface
    Canvas(Modifier.fillMaxWidth().height(32.dp)) { drawBars(WaveShape.decoration, progress, accent, text) }
}

/**
 * A recording's measured loudness, and the seek control when [seek] is set.
 * [plain] learns whether there was anything to draw.
 */
@Composable
internal fun Wave(
    book: Book,
    seconds: Double,
    preview: (Double?) -> Unit = {},
    plain: (Boolean) -> Unit = {},
    seek: ((Double) -> Unit)? = null,
) {
    var drag by remember(book.id) { mutableStateOf<Float?>(null) }
    val heights = waveHeights(book, plain)
    val progress =
        drag?.toDouble() ?: if (book.duration > 0) (seconds / book.duration).coerceIn(0.0, 1.0) else 0.0
    val accent = colors.primary
    val text = colors.onSurface
    val chapters = remember(book) { book.chapters.map { it.getDouble("Start") } }
    Box(
        Modifier.fillMaxWidth().height(if (seek == null) 32.dp else 64.dp),
        contentAlignment = Alignment.Center,
    ) {
        Canvas(Modifier.fillMaxSize()) {
            // Chapter marks have their own strip, clear of the tallest bar.
            val top = if (seek == null) 0f else 8.dp.toPx()
            val area = size.height - top
            val line = 2.dp.toPx()
            if (size.width <= line || area <= 0) return@Canvas
            drawBars(heights, progress, accent, text, top)
            if (seek == null) return@Canvas
            for (x in WaveShape.marks(chapters, book.duration, size.width, 8.dp.toPx(), 3.dp.toPx()))
                drawCircle(text.copy(alpha = .55f), 1.5.dp.toPx(), Offset(x, 2.5.dp.toPx()))
            val x = (size.width * progress.toFloat()).coerceIn(line / 2, size.width - line / 2)
            drawRoundRect(accent, Offset(x - line / 2, top), Size(line, area), CornerRadius(line / 2))
        }
        if (seek != null) {
            Slider(
                progress.toFloat(),
                {
                    drag = it
                    preview(it.toDouble())
                },
                // Skip drawing instead of using zero alpha, which would also hide
                // the control from TalkBack.
                Modifier.fillMaxWidth()
                    .drawWithContent {}
                    .semantics { contentDescription = "Playback position" },
                onValueChangeFinished = {
                    drag?.let { seek(it.toDouble()) }
                    drag = null
                    preview(null)
                },
            )
        }
    }
}
