package codes.noli.pagehound

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import codes.noli.pagehound.Library as app
import kotlinx.coroutines.delay

// The library must not reconnect under something the reader is editing.
@Composable
internal fun Hold() {
    DisposableEffect(Unit) {
        app.holds++
        onDispose { app.holds-- }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun BookSheet(close: () -> Unit, body: @Composable ColumnScope.() -> Unit) {
    ModalBottomSheet(
        onDismissRequest = close,
        containerColor = colors.surface,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        Hold()
        Column(
            pad.fillMaxWidth().verticalScroll(rememberScrollState()).padding(bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            content = body,
        )
    }
}

@Composable
internal fun ChoosePlace(prompt: ModePrompt) {
    val (target, e, a, choices) = prompt
    fun choose(move: Move) {
        app.modePrompt = null
        app.switchMode(e, a, target, move, prompt)
    }
    AlertDialog(
        onDismissRequest = { app.modePrompt = null },
        title = { Heading("Where should you start?", 22) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                if (target == Mode.READ || choices and 1 != 0)
                    EdgeAction("Reading position · Section ${e.resumeSpine + 1}") {
                        choose(if (target == Mode.READ) Move.NONE else Move.FROM_TEXT)
                    }
                if (target == Mode.LISTEN || choices and 2 != 0)
                    EdgeAction("Listening position · ${time(a.resumeSeconds)}") {
                        choose(if (target == Mode.LISTEN) Move.NONE else Move.FROM_AUDIO)
                    }
                if (target == Mode.ALONG)
                    Hint("The other edition will move to the matching passage.")
            }
        },
        confirmButton = { Action("Cancel") { app.modePrompt = null } },
    )
}

@Composable
internal fun FollowPicker(mode: String, select: (String) -> Unit) {
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        followOptions.forEach { (value, label) ->
            FilterChip(mode == value, { if (mode != value) select(value) }, { Text(label) })
        }
    }
}

@Composable
internal fun AnalysisActions(s: Shelf, e: Book, a: Book, activity: Boolean = false, done: () -> Unit = {}) {
    val j = e.job
    val requested = j?.optString("State") == "requested"
    val cancel = if (requested) "Cancel request" else "Cancel analysis"
    var confirming by remember(e.id, a.id, j?.optString("ID"), j?.optLong("Revision")) { mutableStateOf(false) }
    val actions = s.analysisOptions(e, a).filter { !activity || it == "cancel" || it == "retry" }
    if (actions.isEmpty()) return
    if (confirming && "cancel" in actions) {
        Text(
            when {
                requested -> "Withdraw this request for Read Along?"
                e.private || a.private -> "Stop matching these editions?"
                else -> "Stop matching these editions for everyone?"
            }
        )
        FlowRow {
            Action(cancel, true) {
                confirming = false
                app.analyze(e, "cancel", done)
            }
            Action("Keep") { confirming = false }
        }
        return
    }
    FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
        for (op in actions) {
            val label = when (op) {
                "start" -> if (s.analyze) "Analyze editions" else "Request analysis"
                "again" -> if (s.analyze) "Analyze again" else "Request analysis again"
                "cancel" -> cancel
                else -> op.replaceFirstChar { it.uppercase() }
            }
            val icon = when (op) {
                "again" -> R.drawable.refresh
                "retry" -> R.drawable.retry
                "approve" -> R.drawable.finished
                "pause" -> R.drawable.pause
                "resume" -> R.drawable.resume
                "cancel" -> R.drawable.stop_analysis
                else -> R.drawable.narration
            }
            val perform = {
                if (op == "cancel") confirming = true else app.analyze(e, op, done)
            }
            if (!activity && op in listOf("start", "retry", "approve", "resume"))
                Action(label, true, icon, perform)
            else EdgeAction(label, icon = icon, onClick = perform)
        }
    }
}

// The sheet owns polling while visible. Waiting for each receipt also
// prevents slow responses from queuing more polls behind the first one.
@Composable
internal fun watchAnalysis(e: Book, opening: Boolean = false): Boolean {
    if (app.offline) return true
    var verified by remember(e.id, e.generation, e.pair) { mutableStateOf(!opening) }
    var checks by remember(e.id, e.generation, e.pair) { mutableIntStateOf(0) }
    var failed by remember(e.id, e.generation, e.pair) { mutableStateOf(false) }
    if (failed && opening) {
        if (verified) e.job?.let {
            Text(analysisStatus(it.optString("State"), it.optString("Cause")))
        }
        EdgeAction("Retry") { verified = false; failed = false }
        return false
    }
    if (!app.busy && !app.blocked && (!verified || e.analysisActive)) {
        LaunchedEffect(e.id, e.generation, e.pair, checks) {
            if (verified) delay(6000)
            app.perform(
                editions = listOf(e.id),
                done = {
                    verified = true
                    checks++
                },
                failed = {
                    failed = true
                    checks++
                },
            ) { it.poll(e.id) }
        }
    }
    if (!verified) LinearProgressIndicator(Modifier.fillMaxWidth())
    return verified && !app.blocked && !app.busy
}

@Composable
internal fun NarrationSettings(s: Shelf, e: Book, a: Book) {
    val j = e.job
    val state = j?.optString("State")
    val mapped = e.raw.optString("MapID").isNotBlank()
    Heading("Read Along")
    if (!watchAnalysis(e, opening = true)) return
    if (app.offline || mapped || j == null || e.held || a.held || e.finished || a.finished)
        app.client?.narrationHelp(e.id)?.takeIf(String::isNotBlank)?.let { Text(it) }
    if (app.offline) return
    if (j != null && state != null) {
        Text(analysisStatus(state, j.optString("Cause")), style = MaterialTheme.typography.titleMedium)
        if (state == "running" || state == "paused") {
            val pct = j.optInt("Progress")
            Row(verticalAlignment = Alignment.CenterVertically) {
                LinearProgressIndicator({ pct / 100f }, Modifier.weight(1f))
                Spacer(Modifier.width(12.dp))
                Text("$pct%")
            }
        }
        j.optString("Note").takeIf { it.isNotBlank() }?.let { Hint(it) }
    }
    AnalysisActions(s, e, a)
    if (mapped) {
        Text("When switching formats in this book")
        FollowPicker(e.raw.optString("Follow")) { app.edit(e.id, "follow", it) }
    }
}
