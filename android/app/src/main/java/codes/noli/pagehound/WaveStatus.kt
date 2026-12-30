package codes.noli.pagehound

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.*
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import codes.noli.pagehound.Library as app
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.first
import mobile.Client
import org.json.JSONObject

// Grouping, order and wording come from the shared client (wavestatus.go).
internal class ActivityView(text: String) {
    private val raw = JSONObject(text)
    val summary: JSONObject? = raw.optJSONObject("Summary")
    val entries = raw.list("Entries")
    val empty: String = raw.optString("Empty")
    val every = raw.optInt("Every")
    val paths = raw.optLong("Paths")
    val refresh = entries.flatMap { it.list("Jobs") }
        .filter { it.optBoolean("Refresh") }.map { it.getString("Ebook") }.distinct().take(4)
}

// Wait for the next refresh. A waveform that arrives by a catalog check is
// worth one more look even when nothing is polled.
private suspend fun pause(c: Client, seconds: Int, seen: Long) {
    val arrival: suspend CoroutineScope.() -> Unit = {
        snapshotFlow { app.waveChecks }.first { c.wavePaths() != seen }
    }
    if (seconds > 0) withTimeoutOrNull(seconds * 1000L, arrival) else coroutineScope(arrival)
}

// Both sign-out and lost access close the current screen.
private fun usable(c: Client): Boolean {
    if (app.client !== c) return false
    if (c.closed()) app.logout("Your session ended. Sign in again.")
    else if (c.accessChanged()) app.checkAccess(c)
    else return true
    return false
}

@Composable
internal fun Jobs(s: Shelf, visit: Section) {
    val c = app.client ?: return
    var view by remember(visit) { mutableStateOf<ActivityView?>(null) }
    var shown by remember(visit) { mutableStateOf("") }
    var reload by remember { mutableIntStateOf(0) }
    // Keep the buttons off until a list from after the retry has arrived.
    var sending by remember(visit) { mutableStateOf(false) }
    var sent by remember(visit) { mutableStateOf(false) }
    val retrying = sending || sent
    val scope = rememberCoroutineScope()
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(app.clientEpoch, reload, lifecycle) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (isActive) {
                try {
                    val playing = app.current
                    val text = withContext(Dispatchers.IO) { c.activity("", playing) }
                    if (app.client !== c || !usable(c)) return@repeatOnLifecycle
                    if (text.isEmpty()) {
                        delay(1000)
                        continue
                    }
                    sent = false
                    // An unchanged answer must not redraw or be read out again.
                    if (text != shown) {
                        view = ActivityView(text)
                        shown = text
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (usable(c)) app.failure(c, e)
                    return@repeatOnLifecycle
                }
                view?.refresh?.forEach { id -> app.perform { it.poll(id) } }
                pause(c, view?.every ?: 0, view?.paths ?: 0)
            }
        }
    }
    val retry: (String) -> Unit = retry@{ item ->
        if (sending || sent) return@retry
        sending = true
        scope.launch {
            try {
                withContext(Dispatchers.IO) { c.retryWaveforms(item) }
                sent = true
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (usable(c)) app.failure(c, e)
            }
            sending = false
            reload++
        }
    }
    Row(verticalAlignment = Alignment.CenterVertically) {
        IconButton({ app.back() }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back") }
        Box(Modifier.weight(1f)) { Heading("Activity") }
        Action("Refresh") { reload++ }
    }
    // Measuring a single loading row would reset the saved position on return from a book.
    val current = view
    if (current == null) {
        CircularProgressIndicator()
        return
    }
    LazyColumn(
        state = visit.jobScroll,
        contentPadding = PaddingValues(vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        current.summary?.let { item("summary") { WaveSummary(it) } }
        if (current.empty.isNotEmpty()) item("empty") { Text(current.empty) }
        items(current.entries, key = { it.getString("Key") }) { entry ->
            entry.optJSONObject("Failures")?.let {
                WaveFailures(s, it, retrying, retry)
                return@items
            }
            val b = s.books[entry.getString("Item")] ?: return@items
            val cover = s.ebook(b) ?: b
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                // The title below is the spoken link.
                Cover(cover, Modifier.width(76.dp).clearAndSetSemantics {}.clickable { app.open(cover) })
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Box(Modifier.fillMaxWidth().clickable { app.open(cover) }) { Heading(b.title, 22) }
                    val wave = entry.optJSONObject("Wave")
                    if (wave?.optBoolean("First") == true) WaveTask(wave, b, retrying, retry)
                    entry.list("Jobs").forEach { j ->
                        key(j.getString("ID")) { JobTask(s, b, j, visit) { reload++ } }
                    }
                    if (wave?.optBoolean("First") == false) WaveTask(wave, b, retrying, retry)
                }
            }
        }
    }
}

@Composable
private fun WaveSummary(row: JSONObject) {
    Column(
        Modifier.fillMaxWidth().semantics(mergeDescendants = true) {},
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            Text("Audiobook waveforms", Modifier.padding(end = 16.dp), style = MaterialTheme.typography.titleMedium)
            Hint(row.getString("Ready"))
        }
        val progress = row.getDouble("Meter")
        if (progress >= 0) WaveMeter(progress)
        row.getString("Detail").takeIf { it.isNotEmpty() }?.let { Hint(it) }
        HorizontalDivider(Modifier.padding(top = 8.dp))
    }
}

@Composable
private fun WaveFailures(s: Shelf, row: JSONObject, busy: Boolean, retry: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val books = row.strings("Items").mapNotNull { s.books[it] }
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Heading(row.getString("Title"), 22)
        Text(row.getString("Text"))
        if (row.getBoolean("Retry"))
            EdgeAction("Try all again", enabled = !busy, icon = R.drawable.retry) { retry("") }
        if (books.isNotEmpty()) EdgeAction(if (open) "Hide books" else "Show books") { open = !open }
        if (open) books.forEach { b ->
            Text(
                b.title,
                Modifier.fillMaxWidth().clickable { app.open(s.ebook(b) ?: b) }.padding(vertical = 12.dp),
            )
        }
    }
}

@Composable
private fun WaveTask(row: JSONObject, b: Book, busy: Boolean, retry: (String) -> Unit) {
    val heading = row.getString("Heading")
    Column {
        if (heading.isEmpty()) {
            Hint(row.getString("Label"))
            return@Column
        }
        Column(Modifier.semantics(mergeDescendants = true) {}) {
            Hint(heading)
            Text(row.getString("Label"))
            row.getString("Text").takeIf { it.isNotEmpty() }?.let { Hint(it) }
        }
        if (row.getBoolean("Retry"))
            EdgeAction("Try again", enabled = !busy, icon = R.drawable.retry) { retry(b.id) }
    }
}

@Composable
private fun JobTask(s: Shelf, b: Book, j: JSONObject, visit: Section, changed: () -> Unit) {
    val a = j.getString("Kind") == "align"
    val state = j.getString("State")
    val e = if (a) s.ebook(b)?.takeIf { it.matchesActivity(j) } else null
    Column {
        Column(
            Modifier.fillMaxWidth().clickable {
                if (a) {
                    val id = (s.ebook(b) ?: b).id
                    app.perform(
                        done = {
                            if (app.route == "home" && app.browser.page === visit)
                                app.shelf?.books?.get(id)?.let { app.open(it) }
                        }
                    ) {
                        it.poll(id)
                    }
                } else if (!s.data.optBoolean("NativeManage")) app.open(s.ebook(b) ?: b)
                else app.tools("/activity?job=" + j.getString("ID"))
            }
        ) {
            Hint(if (a) "Read Along analysis" else "Convert to " + j.getString("Kind").uppercase())
            Text(
                if (j.optBoolean("Expired")) "Expired"
                else if (a) analysisStatus(state, j.optString("Cause").ifBlank { e?.job?.optString("Cause").orEmpty() })
                else state.replaceFirstChar { it.uppercase() }
            )
            if (state in listOf("running", "queued", "paused")) {
                val n = j.getInt("Progress")
                LinearProgressIndicator({ n / 100f }, Modifier.fillMaxWidth())
            }
        }
        if (e != null) AnalysisActions(s, e, b, activity = true, done = changed)
    }
}

/** Says why the player has an even line. Compose it only while it does. */
@Composable
internal fun WaveNote(book: Book) {
    var note by remember { mutableStateOf<JSONObject?>(null) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(app.clientEpoch, lifecycle) {
        val c = app.client ?: return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (isActive) {
                var poll = true
                var seen = c.wavePaths()
                try {
                    val playing = app.current
                    val next = JSONObject(withContext(Dispatchers.IO) {
                        c.waveformNote(book.id, book.generation, "", playing)
                    })
                    if (!usable(c)) return@repeatOnLifecycle
                    if (next.getBoolean("Ready")) {
                        note = null
                        app.drawWaves()
                        return@repeatOnLifecycle
                    }
                    if (next.toString() != note?.toString()) note = next
                    poll = next.getBoolean("Poll")
                    seen = next.getLong("Paths")
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    if (!usable(c)) return@repeatOnLifecycle
                }
                pause(c, if (poll) 10 else 0, seen)
            }
        }
    }
    val shown = note?.takeIf { it.getString("Text").isNotEmpty() } ?: return
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
        Text(
            shown.getString("Text"),
            Modifier.semantics { liveRegion = LiveRegionMode.Polite },
            color = colors.onSurfaceVariant,
            style = MaterialTheme.typography.bodyMedium,
            textAlign = TextAlign.Center,
        )
        if (shown.getBoolean("Link")) Action("See progress") { app.browser.openActivity() }
    }
}
