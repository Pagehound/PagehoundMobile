package codes.noli.pagehound

import android.accessibilityservice.AccessibilityServiceInfo
import android.os.Build
import android.view.accessibility.AccessibilityManager
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.*
import androidx.compose.ui.input.InputMode
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalAccessibilityManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalInputModeManager
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.font.*
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import codes.noli.pagehound.Library as app
import kotlin.math.*
import kotlinx.coroutines.*
import mobile.Mobile
import org.json.JSONArray
import org.json.JSONObject

internal fun time(t: Double): String {
    val n = t.toInt().coerceAtLeast(0)
    return (if (n >= 3600) "%d:%02d:%02d".format(n / 3600, n / 60 % 60, n % 60)
    else "%d:%02d".format(n / 60, n % 60))
}

@Composable
internal fun Wave(
    progress: Double,
    book: Book? = null,
    preview: (Double?) -> Unit = {},
    seek: ((Double) -> Unit)? = null,
) {
    var drag by remember { mutableStateOf<Float?>(null) }
    val shade = colors.primary
    Box(
        Modifier.fillMaxWidth().height(if (seek == null) 32.dp else 56.dp),
        contentAlignment = Alignment.Center,
    ) {
        Canvas(Modifier.fillMaxSize()) {
            val count = (size.width / 4.dp.toPx()).toInt().coerceAtLeast(1)
            for (i in 0 until count) {
                val x = (i + .5f) * size.width / count
                val height =
                    (.11 +
                            .54 *
                                abs(sin(i * .18) + .37 * cos(i * .41)) *
                                (.6 + .4 * abs(sin(i * .76))))
                        .toFloat() * size.height / 2
                drawLine(
                    if (i < (drag?.toDouble() ?: progress) * count) shade
                    else shade.copy(alpha = .25f),
                    Offset(x, center.y - height),
                    Offset(x, center.y + height),
                    2.dp.toPx(),
                    StrokeCap.Round,
                )
            }
            if (book != null)
                for (chapter in book.chapters) {
                    val x = size.width * (chapter.getDouble("Start") / book.duration).toFloat()
                    drawLine(
                        shade,
                        Offset(x, size.height - 6.dp.toPx()),
                        Offset(x, size.height),
                        2.dp.toPx(),
                    )
                }
        }
        if (seek != null) {
            Slider(
                drag ?: progress.toFloat(),
                {
                    drag = it
                    preview(it.toDouble())
                },
                Modifier.fillMaxWidth()
                    .graphicsLayer { alpha = 0f }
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

@Composable
internal fun BookButtons(
    s: Shelf,
    b: Book,
    recent: Boolean? = null,
    choosing: MutableState<Boolean> = remember(b.id, b.pair) { mutableStateOf(false) },
    unavailable: (() -> Unit)? = null,
) {
    val e = s.ebook(b)
    val a = s.audio(b)
    val listening =
        recent
            ?: (a != null &&
                (e == null ||
                    !s.download ||
                    (!a.place.optBoolean("Finished") &&
                        (e.place.optBoolean("Finished") || a.played > e.played))))
    val read = e != null && s.download
    val along = read && a != null && (unavailable != null || app.client?.canFollow(e.id) == true)
    BoxWithConstraints(Modifier.widthIn(max = 640.dp).fillMaxWidth()) {
        val titles = buildList {
            if (read) add("Read")
            if (a != null) add("Listen")
            if (along) add("Read Along")
        }
        val labels = fitsLabels(titles, 12.dp)
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            if (read) FormatButton("Read", R.drawable.read_book, !listening, labels) { app.read(e) }
            if (a != null)
                FormatButton("Listen", R.drawable.headphones, listening, labels) { app.listen(a) }
            if (along)
                Narration(e, a, false, choosing, unavailable ?: { app.open(b) }) { start ->
                    FormatButton("Read Along", R.drawable.narration, false, labels, start)
                }
        }
    }
}

private const val READ_ALONG_SETTINGS = "Read Along settings"

@Composable
internal fun BookMenu(s: Shelf, b: Book, choose: (String) -> Unit) {
    val paired = s.ebook(b) != null && s.audio(b) != null && !app.offline
    if (!s.download && !paired) return
    var show by remember(b.id) { mutableStateOf(false) }
    Box {
        IconButton({ show = true }) { Icon(Icons.Default.MoreVert, "Book options") }
        DropdownMenu(expanded = show, onDismissRequest = { show = false }) {
            if (s.download)
                DropdownMenuItem(
                    text = { Text("Downloads") },
                    trailingIcon = {
                        Icon(painterResource(R.drawable.downloads), null, Modifier.size(24.dp))
                    },
                    onClick = {
                        show = false
                        choose("Downloads")
                    },
                )
            if (paired)
                DropdownMenuItem(
                    text = { Text(READ_ALONG_SETTINGS) },
                    trailingIcon = {
                        Icon(painterResource(R.drawable.narration), null, Modifier.size(24.dp))
                    },
                    onClick = {
                        show = false
                        choose(READ_ALONG_SETTINGS)
                    },
                )
        }
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
private fun RowScope.FormatButton(
    title: String,
    icon: Int,
    primary: Boolean,
    labels: Boolean,
    action: () -> Unit,
) {
    Box(Modifier.weight(1f)) {
        TooltipBox(
            positionProvider =
                TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Above),
            tooltip = { PlainTooltip { Text(title) } },
            state = rememberTooltipState(),
        ) {
            Surface(
                onClick = action,
                modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).semantics { role = Role.Button },
                shape = RoundedCornerShape(16.dp),
                color = if (primary) colors.primary else colors.primary.copy(alpha = .10f),
                contentColor = if (primary) colors.surface else colors.primary,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
                ) {
                    Icon(
                        painterResource(icon),
                        if (labels) null else title,
                        Modifier.size(if (icon == R.drawable.narration) 32.dp else 28.dp),
                    )
                    if (labels)
                        Text(title, style = MaterialTheme.typography.labelLarge, maxLines = 1)
                }
            }
        }
    }
}

@Composable
private fun RelatedRow(row: JSONObject, s: Shelf) {
    val kind = row.getString("Kind")
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (kind == "Books") Heading(row.getString("Heading"), 23)
        else
            Row(
                Modifier.fillMaxWidth()
                    .clickable {
                        app.browser.push(
                            Section(kind, row.getString("Group"), row.getString("Name"))
                        )
                    }
                    .heightIn(min = 48.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(Modifier.weight(1f)) { Heading(row.getString("Heading"), 23) }
                Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = colors.primary)
            }
        LazyRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            items(row.list("Books"), key = { it.getString("ID") }) { tile ->
                s.books[tile.getString("ID")]?.let { book ->
                    val number = tile.getString("Number")
                    val detail = if (number.isEmpty()) book.author else "Book " + number
                    Column(
                        Modifier.width(116.dp)
                            .clickable { app.open(book, related = true) }
                            .clearAndSetSemantics {
                                contentDescription =
                                    listOf(book.title, detail)
                                        .filter { it.isNotBlank() }
                                        .joinToString()
                                role = Role.Button
                                onClick {
                                    app.open(book, related = true)
                                    true
                                }
                            },
                        verticalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        Box(Modifier.height(174.dp), contentAlignment = Alignment.BottomCenter) {
                            Cover(book, Modifier.fillMaxWidth())
                        }
                        Text(
                            book.title,
                            fontFamily = display,
                            fontWeight = FontWeight.Bold,
                            fontSize = 17.sp,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            lineHeight = 22.sp,
                        )
                        Text(
                            detail,
                            style = MaterialTheme.typography.bodyMedium,
                            color = colors.onSurfaceVariant,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun RatedCover(b: Book, width: Dp = 116.dp) {
    Column(Modifier.width(width), horizontalAlignment = Alignment.CenterHorizontally) {
        Cover(b, Modifier.fillMaxWidth())
        if (!app.offline) {
            val rating = b.raw.getInt("Rating")
            var open by remember { mutableStateOf(false) }
            Box {
                Row(
                    Modifier.fillMaxWidth()
                        .height(48.dp)
                        .clickable(enabled = !app.blocked && !app.busy, role = Role.Button) {
                            open = true
                        }
                        .semantics {
                            contentDescription = "Your rating"
                            stateDescription =
                                if (rating == 0) "Not rated" else "$rating of 5 stars"
                        },
                    horizontalArrangement =
                        Arrangement.spacedBy(4.dp, Alignment.CenterHorizontally),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    for (value in 1..5) {
                        val filled = value <= rating
                        Icon(
                            painterResource(
                                if (filled) R.drawable.star_filled else R.drawable.star_outline
                            ),
                            null,
                            Modifier.size(20.dp),
                            tint =
                                if (filled) colors.primary else colors.onSurface.copy(alpha = .62f),
                        )
                    }
                }
                DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
                    for (value in 1..5) {
                        DropdownMenuItem(
                            text = { Text(if (value == 1) "1 star" else "$value stars") },
                            onClick = {
                                app.noteUse()
                                open = false
                                if (value != rating)
                                    app.edit(b.id, "rating", time = value.toDouble())
                            },
                            modifier = Modifier.semantics { selected = value == rating },
                            trailingIcon = { if (value == rating) Icon(Icons.Default.Check, null) },
                        )
                    }
                    if (rating > 0)
                        DropdownMenuItem(
                            text = { Text("Clear rating") },
                            onClick = {
                                open = false
                                app.noteUse()
                                app.edit(b.id, "rating")
                            },
                        )
                }
            }
        }
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
internal fun Details(s: Shelf, b: Book, panel: String, choose: (String) -> Unit) {
    val a = s.audio(b)
    val e = s.ebook(b)
    var cancelJob by remember { mutableStateOf(false) }
    if (cancelJob)
        Confirm("Cancel analysis for everyone?", { cancelJob = false }) {
            e?.let { app.edit(it.id, "analysis", "cancel") }
        }
    var joining by remember { mutableStateOf(false) }
    var search by remember { mutableStateOf("") }
    var separate by remember { mutableStateOf(false) }
    val j = e?.job
    val state = j?.getString("State")
    LaunchedEffect(state, e?.id) {
        if (state in listOf("queued", "running", "requested", "stopping"))
            while (isActive) {
                delay(6000)
                app.perform { it.poll(e?.id ?: b.id) }
            }
    }
    if (panel != "") {
        ModalBottomSheet(
            onDismissRequest = { choose("") },
            containerColor = colors.surface,
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        ) {
            Column(
                Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(20.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                if (panel == "Downloads" && s.download) DownloadPanel(b.id)
                else if (panel == READ_ALONG_SETTINGS && e != null && a != null) {
                    Heading(panel, 22)
                    app.client?.narrationHelp(e.id)?.takeIf { it.isNotBlank() }?.let { Text(it) }
                    if (!app.offline) {
                        if (state != null && state != "complete") {
                            Text(
                                when (state) {
                                    "complete" -> "Analysis complete"
                                    "requested" -> "Awaiting approval"
                                    "running" -> "Preparing Read Along"
                                    else -> state.replaceFirstChar { it.uppercase() }
                                }
                            )
                            if (state == "running" || state == "paused") {
                                val pct = j.getInt("Progress")
                                LinearProgressIndicator({ pct / 100f }, Modifier.fillMaxWidth())
                                Hint("$pct%")
                            }
                            j.optString("Note").takeIf { it.isNotBlank() }?.let { Hint(it) }
                        }
                        val mapped = e.raw.getString("MapID").isNotEmpty()

                        FlowRow {
                            val actions =
                                when (state) {
                                    null,
                                    "canceled" -> listOf("start")
                                    "running",
                                    "queued" -> listOf("pause", "cancel")
                                    "paused" -> listOf("resume", "cancel")
                                    "failed" ->
                                        if (j.optString("Cause") == "mismatch") listOf("again")
                                        else listOf("retry", "again")
                                    "requested" -> listOf("approve", "cancel")
                                    "complete" -> listOf("again")
                                    else -> emptyList()
                                }
                            actions
                                .filter { s.analyze || it == "start" || it == "again" }
                                .forEach { op ->
                                    Action(
                                        when (op) {
                                            "start" ->
                                                if (s.analyze) "Analyze editions"
                                                else "Request analysis"
                                            "again" -> "Analyze again"
                                            else -> op.replaceFirstChar { it.uppercase() }
                                        }
                                    ) {
                                        if (op == "cancel") cancelJob = true
                                        else app.edit(e.id, "analysis", op)
                                    }
                                }
                        }
                        if (mapped) {
                            val mode = e.raw.getString("Follow")
                            Text("When switching formats")
                            FlowRow {
                                listOf(
                                        "ask" to "Ask me",
                                        "apart" to "Separate",
                                        "together" to "Together",
                                    )
                                    .forEach { (value, label) ->
                                        FilterChip(
                                            mode == value,
                                            { app.edit(e.id, "follow", value) },
                                            { Text(label) },
                                        )
                                        Spacer(Modifier.width(8.dp))
                                    }
                            }
                        }
                    }
                }
                Action("Done") { choose("") }
            }
        }
    }
    val raw = b.raw.getString("Description")
    val description by
        key(raw) {
            produceState("") {
                if (raw.isNotEmpty())
                    value = withContext(Dispatchers.Default) { Mobile.descriptionText(raw) }
            }
        }
    val expanded = app.synopsisExpanded
    val client = app.client ?: return
    val rows by
        produceState<List<JSONObject>?>(null, client, s, b.id) {
            value = withContext(Dispatchers.Default) { JSONArray(client.related(b.id)).objects() }
        }
    val notice by
        produceState("", client, b.id) {
            while (isActive && s.download) {
                value = withContext(Dispatchers.IO) { client.downloadAlert(b.id) }
                delay(3000)
            }
        }
    LazyColumn(
        pad.widthIn(max = 840.dp).fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(16.dp),
        contentPadding = PaddingValues(vertical = 16.dp),
    ) {
        item {
            val words: @Composable () -> Unit = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Heading(b.title, 28)
                    Hint(b.author)
                    val series = b.raw.getString("Series")
                    val number = b.raw.getString("Number")
                    if (series.isNotBlank())
                        Hint(series + if (number.isBlank()) "" else " · Book " + number)
                    if (a != null && a.seconds > 0 && !a.place.optBoolean("Finished"))
                        Text(
                            a.location,
                            color = colors.primary,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                }
            }
            if (LocalDensity.current.fontScale > 1.35f) {
                Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    RatedCover(b, 128.dp)
                    words()
                }
            } else
                Row(
                    verticalAlignment = Alignment.Top,
                    horizontalArrangement = Arrangement.spacedBy(20.dp),
                ) {
                    RatedCover(b)
                    Box(
                        Modifier.weight(1f).heightIn(min = if (b.audio) 116.dp else 174.dp),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        words()
                    }
                }
        }
        item { BookButtons(s, b, unavailable = { choose(READ_ALONG_SETTINGS) }) }
        if (!app.offline && listOfNotNull(e, a).any { it.raw.list("Held").isNotEmpty() })
            item { PlaceDecision(s, b) }
        if (e != null && !s.download)
            item {
                Hint(
                    "Reading requires download permission on Pagehound. Ask the server administrator for access."
                )
            }
        if (notice.isNotBlank()) item { Action(notice) { app.showDownloads() } }
        if (!app.offline && state == "failed")
            item { Action("Read Along needs attention") { choose(READ_ALONG_SETTINGS) } }
        if (description.isNotBlank())
            item {
                Column {
                    val preview = !expanded && description.length > 190
                    Text(
                        if (preview) description.replace("\n\n", " ") else description,
                        fontFamily = reading,
                        lineHeight = 26.sp,
                        maxLines = if (preview) 4 else Int.MAX_VALUE,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (description.length > 190)
                        Action(if (expanded) "Less" else "More") {
                            app.synopsisExpanded = !expanded
                        }
                }
            }
        rows?.forEach { row -> item { RelatedRow(row, s) } }
        if (rows?.isEmpty() == true && a != null && a.chapters.isNotEmpty())
            item {
                var chapters by remember { mutableStateOf(false) }
                Column {
                    Action(if (chapters) "Hide chapters" else "Chapters") { chapters = !chapters }
                    if (chapters)
                        a.chapters.forEachIndexed { i, ch ->
                            Action(ch.optString("Title").ifEmpty { "Chapter " + (i + 1) }) {
                                app.listen(a, ch.getDouble("Start"))
                            }
                        }
                }
            }
        if (app.offline) return@LazyColumn
        item { HorizontalDivider() }
        item { Organize(s, b) }
        val marks = listOfNotNull(e, a).flatMap { book -> book.marks.map { book to it } }
        for (book in listOfNotNull(e, a)) item { UndoMark(book) }
        if (marks.isNotEmpty()) item { Heading("Bookmarks") }
        items(marks) { (book, m) ->
            val spine = m.optInt("Spine", -1)
            val p = m.getInt("Paragraph")
            val sec = m.getDouble("Seconds")
            val label =
                m.getString("Label").ifBlank {
                    if (book.audio) time(sec)
                    else if (spine >= 0) "Section ${spine+1}, paragraph ${p+1}"
                    else "No matching passage"
                }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    label,
                    Modifier.weight(1f)
                        .clickable(enabled = book.audio || spine >= 0 && s.download) {
                            if (book.audio) app.listen(book, sec)
                            else {
                                app.read(book, spine, p)
                            }
                        }
                        .padding(vertical = 12.dp),
                )
                NoteActions(s, book, m)
            }
        }
        if (s.manage)
            item {
                if (b.pair.isNotEmpty()) {
                    if (separate) {
                        Text("Separate these editions for the whole library?")
                        FlowRow {
                            Action("Separate editions") {
                                app.edit(b.id, "separate")
                                separate = false
                            }
                            Action("Cancel") { separate = false }
                        }
                    } else Action("Separate editions") { separate = true }
                } else {
                    Action(if (joining) "Cancel" else "Join editions") { joining = !joining }
                    if (joining)
                        OutlinedTextField(
                            search,
                            { search = it },
                            label = { Text("Find an edition") },
                        )
                }
            }
        if (joining && b.pair.isEmpty())
            items(
                s.works.filter {
                    it.audio != b.audio && it.pair.isEmpty() && it.title.contains(search, true)
                }
            ) { candidate ->
                Text(
                    "Join with ${candidate.title} by ${candidate.author}",
                    Modifier.fillMaxWidth()
                        .clickable {
                            app.edit(b.id, "join", candidate.id)
                            joining = false
                        }
                        .padding(vertical = 12.dp),
                    color = colors.primary,
                )
            }
    }
}

@Composable
private fun Narration(
    e: Book,
    a: Book,
    switching: Boolean,
    choosing: MutableState<Boolean>,
    unavailable: () -> Unit = {},
    content: @Composable (() -> Unit) -> Unit = { action ->
        val along = app.client?.canFollow(e.id) == true
        TextButton({
            app.noteUse()
            action()
        }) {
            Icon(
                painterResource(if (along) R.drawable.narration else R.drawable.read_book),
                contentDescription = null,
                modifier = Modifier.size(if (along) 24.dp else 21.dp),
            )
            Spacer(Modifier.width(8.dp))
            Text(if (along) "Read Along" else "Switch to reading")
        }
    },
) {
    content {
        if (app.client?.canFollow(e.id) != true) {
            if (switching) app.read(e) else unavailable()
        } else if (
            !app.offline &&
                !e.raw.getBoolean("Tied") &&
                e.place.optLong("Revision") > 0 &&
                !e.place.isNull("Spine") &&
                !e.place.optBoolean("Finished") &&
                !a.place.optBoolean("Finished")
        )
            choosing.value = true
        else {
            app.read(e, along = true)
            if (!switching) app.listen(a, stay = true)
        }
    }
    if (choosing.value)
        AlertDialog(
            onDismissRequest = { choosing.value = false },
            title = { Text("Where should Read Along start?") },
            text = {
                Column {
                    Text("Pagehound will move the other edition to the matching passage.")
                    Action("Start at reading position") {
                        choosing.value = false
                        app.startAlong(e.id, true)
                    }
                    Action("Start at listening position") {
                        choosing.value = false
                        app.startAlong(e.id, false)
                    }
                }
            },
            confirmButton = { Action("Cancel") { choosing.value = false } },
        )
}

// A password manager can enable the system accessibility service without
// needing reader controls pinned. Keep spoken and switch access reachable.
private fun AccessibilityManager.needsReaderControls(): Boolean {
    if (isTouchExplorationEnabled) return true
    val spoken =
        AccessibilityServiceInfo.FEEDBACK_SPOKEN or AccessibilityServiceInfo.FEEDBACK_BRAILLE
    return getEnabledAccessibilityServiceList(AccessibilityServiceInfo.FEEDBACK_ALL_MASK).any {
        it.feedbackType and spoken != 0 || (Build.VERSION.SDK_INT >= 31 && it.isAccessibilityTool)
    }
}

@Composable
internal fun Reader(s: Shelf, b: Book) {
    val context = LocalContext.current
    val accessibility =
        remember(context) { context.getSystemService(AccessibilityManager::class.java) }
    var assisted by
        remember(accessibility) { mutableStateOf(accessibility?.needsReaderControls() == true) }
    DisposableEffect(accessibility) {
        fun update() {
            assisted = accessibility?.needsReaderControls() == true
        }
        val state = AccessibilityManager.AccessibilityStateChangeListener { update() }
        val exploration = AccessibilityManager.TouchExplorationStateChangeListener { update() }
        accessibility?.addAccessibilityStateChangeListener(state)
        accessibility?.addTouchExplorationStateChangeListener(exploration)
        onDispose {
            accessibility?.removeAccessibilityStateChangeListener(state)
            accessibility?.removeTouchExplorationStateChangeListener(exploration)
        }
    }
    if (Build.VERSION.SDK_INT >= 33 && accessibility != null) {
        DisposableEffect(accessibility) {
            val services = AccessibilityManager.AccessibilityServicesStateChangeListener {
                assisted = it.needsReaderControls()
            }
            accessibility.addAccessibilityServicesStateChangeListener(services)
            onDispose { accessibility.removeAccessibilityServicesStateChangeListener(services) }
        }
    }
    val pinned = assisted || LocalInputModeManager.current.inputMode == InputMode.Keyboard
    var showing by remember { mutableStateOf(false) }
    var interaction by remember { mutableIntStateOf(0) }
    val touch = { interaction += 1 }
    val timeout =
        LocalAccessibilityManager.current?.calculateRecommendedTimeoutMillis(
            5000L,
            containsIcons = true,
            containsText = true,
            containsControls = true,
        ) ?: 5000L
    LaunchedEffect(showing, pinned, app.type.menu, app.playing, interaction, timeout) {
        if (showing && !pinned && !app.type.menu && app.playing) {
            delay(timeout)
            showing = false
        }
    }
    Box(Modifier.fillMaxSize().semantics { isTraversalGroup = true }) {
        ReaderPage(
            s,
            b,
            toggle = { if (!pinned) showing = !showing },
            scrolling = { showing = false },
        ) { loaded, waiting ->
            if (showing || pinned || waiting) {
                ReaderBar(b, loaded, touch)
                s.books[app.current]?.let { active ->
                    Box(
                        Modifier.align(Alignment.BottomCenter).semantics {
                            isTraversalGroup = true
                            traversalIndex = -1f
                        }
                    ) {
                        MiniPlayer(active, touch)
                    }
                }
            }
        }
    }
}

@Composable
private fun ReaderBar(b: Book, loaded: Boolean, touch: () -> Unit) {
    Row(
        Modifier.fillMaxWidth()
            .height(56.dp)
            .background(colors.surface)
            .padding(horizontal = 12.dp)
            .semantics {
                isTraversalGroup = true
                traversalIndex = -2f
            },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton({ app.back() }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back") }
        Spacer(Modifier.weight(1f))
        IconButton(
            {
                touch()
                app.type.menu = true
            },
            enabled = loaded,
        ) {
            Text(
                "Aa",
                Modifier.semantics { contentDescription = "Reading options" },
                fontFamily = display,
                fontSize = 19.sp,
            )
        }
        if (app.client?.canFollow(b.id) == true) {
            val marker = app.marker
            IconButton({
                touch()
                app.marker = !marker
            }) {
                val ink = if (marker) colors.primary else colors.onSurfaceVariant
                Canvas(
                    Modifier.size(24.dp).semantics {
                        contentDescription = if (marker) "Hide marker" else "Show marker"
                    }
                ) {
                    val stroke = 2.dp.toPx()
                    for (y in listOf(0.25f, 0.5f, 0.75f)) drawLine(
                        ink,
                        Offset(size.width * .36f, size.height * y),
                        Offset(size.width * (if (y > .7f) .74f else .94f), size.height * y),
                        stroke,
                    )
                    if (marker)
                        drawLine(
                            ink,
                            Offset(size.width * .1f, size.height * .12f),
                            Offset(size.width * .1f, size.height * .88f),
                            stroke,
                        )
                }
            }
        }
        if (!app.offline)
            IconButton(
                {
                    touch()
                    app.edit(b.id, "bookmark", spine = app.section, paragraph = app.para)
                },
                enabled = loaded,
            ) {
                Icon(painterResource(R.drawable.bookmark), "Bookmark page")
            }
    }
}

@Composable
private fun ReaderPage(
    s: Shelf,
    b: Book,
    toggle: () -> Unit,
    scrolling: () -> Unit,
    overlay: @Composable (loaded: Boolean, waiting: Boolean) -> Unit,
) {
    val c = app.client ?: return
    val index = app.section
    val audio = s.audio(b)
    val following = audio != null && audio.id == app.current && app.playing && c.canFollow(b.id)
    val cue = if (following) c.cue(app.current, app.at) else -1L
    val target = if (cue >= 0) (cue / 100001).toInt() else -1
    val line = if (cue >= 0) (cue % 100001).toInt() else -1
    var page by
        remember(index, b.id, b.raw.getString("MapID")) { mutableStateOf<JSONObject?>(null) }
    var retry by remember { mutableIntStateOf(0) }
    var loadError by remember(index) { mutableStateOf<String?>(null) }
    LaunchedEffect(index, retry, b.raw.getString("MapID")) {
        loadError = null
        try {
            val result = withContext(Dispatchers.IO) { JSONObject(c.section(b.id, index.toLong())) }
            if (c !== app.client || index != app.section || b.id != app.selected)
                return@LaunchedEffect
            page = result
            // Section() verifies the destination map before a bookmark or
            // section jump is sent. Passive narration never sets saveJump.
            if (app.saveJump) {
                app.saveJump = false
                app.para = app.para.coerceIn(0, maxOf(0, result.getJSONArray("Rows").length() - 1))
                app.edit(b.id, "place", spine = index, paragraph = app.para)
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (c.closed()) app.failure(c, e)
            else loadError = e.message?.takeIf { it.isNotBlank() } ?: "Couldn’t open this section."
        }
    }
    val data = page
    val tap by rememberUpdatedState(toggle)
    if (data == null) {
        var delayed by remember(index) { mutableStateOf(false) }
        LaunchedEffect(index) {
            delay(400)
            delayed = true
        }
        Box(
            Modifier.fillMaxSize().pointerInput(Unit) { detectTapGestures { tap() } },
            contentAlignment = Alignment.Center,
        ) {
            val message = loadError
            if (message != null) {
                Column(
                    Modifier.padding(start = 24.dp, end = 24.dp, top = 56.dp, bottom = 80.dp)
                        .verticalScroll(rememberScrollState()),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Text(message)
                    Action("Retry") { retry++ }
                }
            } else CircularProgressIndicator()
        }
        overlay(false, delayed || loadError != null)
        return
    }
    val rows = data.getJSONArray("Rows")
    val ready = data.getBoolean("Ready")
    val state = key(index) { remember { LazyListState(app.para.coerceIn(0, rows.length())) } }
    val choice = app.type
    val scope = rememberCoroutineScope()
    ReadOptions(data, b) { part, para ->
        app.noteUse()
        choice.menu = false
        app.service?.pause()
        app.para = para
        if (part == index) {
            scope.launch { state.scrollToItem(para) }
            app.edit(b.id, "place", spine = index, paragraph = para)
        } else {
            app.saveJump = true
            app.section = part
        }
    }
    val bodyFace =
        when (choice.face) {
            "Atkinson" -> FontFamily(Font(R.font.atkinson))
            "System sans" -> FontFamily.SansSerif
            "Source Serif" -> display
            "Book’s own" ->
                when (data.optString("Publisher").lowercase()) {
                    "arial",
                    "helvetica",
                    "sans-serif",
                    "roboto" -> FontFamily.SansSerif
                    "monospace",
                    "courier" -> FontFamily.Monospace
                    else -> FontFamily.Serif
                }
            else -> reading
        }
    var manual by remember(state) { mutableStateOf(false) }
    LaunchedEffect(ready, target, line, index, choice.menu) {
        if (choice.menu || manual || state.isScrollInProgress) return@LaunchedEffect
        if (ready && target >= 0) {
            if (target != index) {
                app.para = line
                app.section = target
            } else if (line < rows.length()) {
                app.para = line
                if (
                    state.layoutInfo.visibleItemsInfo.none {
                        it.index == line &&
                            it.offset >= 0 &&
                            it.offset <= state.layoutInfo.viewportEndOffset / 5 &&
                            it.offset + it.size <= state.layoutInfo.viewportEndOffset
                    }
                )
                    state.scrollToItem(line)
            }
        }
    }
    // Only a real drag or wheel event owns a direct reading observation.
    // Automated cue positioning uses scrollToItem and never sets this flag.
    val input =
        remember(state) {
            object : NestedScrollConnection {
                override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                    if (source == NestedScrollSource.UserInput && available.y != 0f) {
                        manual = true
                        scrolling()
                    }
                    return Offset.Zero
                }
            }
        }
    LaunchedEffect(state) {
        snapshotFlow { manual && !state.isScrollInProgress }
            .collect { finished ->
                if (finished) {
                    app.noteUse()
                    manual = false
                    val row = state.firstVisibleItemIndex
                    if (row != app.para && row < rows.length()) {
                        app.para = row
                        app.edit(b.id, "place", spine = index, paragraph = row)
                    }
                }
            }
    }
    BoxWithConstraints(
        Modifier.fillMaxSize().pointerInput(Unit) { detectTapGestures { tap() } },
        contentAlignment = Alignment.TopCenter,
    ) {
        // LazyList's first visible index excludes the leading padding.
        // Cue jumps, manual saves and restored places all use this line.
        val clearance =
            with(LocalDensity.current) {
                56.dp + (choice.size * if (choice.wide) 1.92 else 1.58).sp.toDp()
            }
        val narrated = audio != null && audio.id == app.current && c.canFollow(b.id)
        val preferred =
            if (narrated) maxOf(clearance, minOf(180.dp, maxHeight * 0.18f)) else clearance
        val readingLine = minOf(preferred, maxOf(56.dp, maxHeight * 0.35f))
        LazyColumn(
            Modifier.widthIn(max = choice.width.dp).fillMaxWidth().nestedScroll(input),
            state,
            contentPadding =
                PaddingValues(start = 20.dp, end = 20.dp, top = readingLine, bottom = 96.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            items(rows.length()) { i ->
                Row(Modifier.height(IntrinsicSize.Min)) {
                    Box(
                        Modifier.width(3.dp)
                            .fillMaxHeight()
                            .background(
                                if (app.marker && ready && target == index && i == line)
                                    colors.primary
                                else Color.Transparent
                            )
                    )
                    Text(
                        rows.getString(i),
                        Modifier.padding(start = 12.dp),
                        fontFamily = bodyFace,
                        fontSize = choice.size.sp,
                        lineHeight = (choice.size * if (choice.wide) 1.92 else 1.58).sp,
                    )
                }
            }
            item {
                Column {
                    Hint("Section ${index+1} of ${data.getInt("Count")}")
                    if (!app.offline && ready && c.canFollow(b.id))
                        Action("Use this reading position") {
                            app.service?.pause()
                            app.edit(b.id, "place", "consent", spine = index, paragraph = app.para)
                        }
                    FlowRow {
                        fun move(n: Int) {
                            app.service?.pause()
                            app.section = n
                            app.para = 0
                            app.saveJump = true
                        }
                        if (index > 0) Action("Previous section") { move(index - 1) }
                        if (index + 1 < data.getInt("Count"))
                            Action("Next section") { move(index + 1) }
                        else
                            Action("Finish book") {
                                app.edit(
                                    b.id,
                                    "place",
                                    "finished",
                                    spine = index,
                                    paragraph = maxOf(0, rows.length() - 1),
                                )
                                app.route = "book"
                            }
                    }
                }
            }
        }
    }
    overlay(true, false)
}

@Composable
private fun Toggle(touched: () -> Unit = {}) {
    val ink = colors.onPrimary
    FilledIconButton(
        {
            touched()
            if (app.playing) app.service?.pause() else app.service?.resume()
        },
        Modifier.size(48.dp),
    ) {
        if (app.playing)
            Canvas(Modifier.size(20.dp).semantics { contentDescription = "Pause" }) {
                for (x in listOf(.32f, .68f)) drawLine(
                    ink,
                    Offset(size.width * x, 0f),
                    Offset(size.width * x, size.height),
                    4.dp.toPx(),
                )
            }
        else Icon(Icons.Default.PlayArrow, "Play")
    }
}

@Composable
private fun Skip(forward: Boolean, touched: () -> Unit = {}) {
    val label = if (forward) "Forward 15 seconds" else "Back 15 seconds"
    IconButton(
        {
            touched()
            app.service?.seek(app.at + if (forward) 15 else -15)
        },
        Modifier.clearAndSetSemantics {
            contentDescription = label
            role = Role.Button
            onClick {
                touched()
                app.service?.seek(app.at + if (forward) 15 else -15)
                true
            }
        },
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                painterResource(R.drawable.forward_jump),
                null,
                Modifier.size(34.dp).graphicsLayer { scaleX = if (forward) 1f else -1f },
            )
            Text("15", fontSize = 11.sp, modifier = Modifier.offset(y = 2.dp))
        }
    }
}

@Composable
private fun Timestamp(value: String) =
    Text(
        value,
        color = colors.onSurfaceVariant,
        style = MaterialTheme.typography.bodyMedium.copy(fontFeatureSettings = "tnum"),
    )

@Composable
internal fun MiniPlayer(b: Book, touched: () -> Unit = {}) {
    Row(
        Modifier.fillMaxWidth()
            .background(colors.surfaceVariant)
            .clickable {
                if (app.route != "read") app.returnTo = if (app.route == "book") "book" else "home"
                app.route = "player"
            }
            .padding(horizontal = 20.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(b.title, fontFamily = display, maxLines = 1)
            Timestamp(time(app.at) + " of " + time(b.duration))
        }
        Skip(false, touched)
        Toggle(touched)
        Skip(true, touched)
    }
}

@Composable
internal fun PlayerScreen(s: Shelf, b: Book) {
    val choosing = remember(b.id, b.pair) { mutableStateOf(false) }
    val controls: @Composable () -> Unit = {
        Column(
            Modifier.fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Cover(b, Modifier.widthIn(max = 320.dp).fillMaxWidth(.76f))
            Heading(b.title, 26)
            Hint(b.author)
            var scrub by remember(b.id) { mutableStateOf<Double?>(null) }
            val at = scrub?.times(b.duration) ?: app.at
            val chapter = b.chapter(at)
            if (!chapter.isNullOrBlank() && chapter != b.title) Text(chapter)
            Wave(app.at / b.duration, b, { scrub = it }) { app.service?.seek(it * b.duration) }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Timestamp(time(at))
                Timestamp("−" + time(b.duration - at))
            }
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box {
                    var menu by remember { mutableStateOf(false) }
                    Action("${app.speed}×") { menu = true }
                    DropdownMenu(menu, { menu = false }) {
                        for (rate in
                            listOf(.75f, 1f, 1.25f, 1.5f, 1.75f, 2f, 2.5f, 3f)) DropdownMenuItem(
                            { Text("$rate×") },
                            {
                                app.service?.speed(rate)
                                menu = false
                            },
                        )
                    }
                }
                Skip(false)
                Toggle()
                Skip(true)
                if (!app.offline)
                    IconButton({ app.edit(b.id, "bookmark", time = app.at) }) {
                        Icon(painterResource(R.drawable.bookmark), "Bookmark position")
                    }
            }
            s.ebook(b)?.takeIf { s.download }?.let { e -> Narration(e, b, true, choosing) }
            Action("Close player") {
                app.service?.pause()
                app.service?.clear()
                app.current = ""
                app.back()
            }
        }
    }
    BoxWithConstraints(pad.fillMaxSize()) {
        val wide = maxWidth >= 720.dp
        Row(horizontalArrangement = Arrangement.spacedBy(32.dp)) {
            if (wide) Box(Modifier.weight(1f).verticalScroll(rememberScrollState())) { controls() }
            LazyColumn(Modifier.weight(1f), contentPadding = PaddingValues(vertical = 12.dp)) {
                if (!wide) item { controls() }
                if (b.chapters.isNotEmpty()) item { Heading("Chapters") }
                items(b.chapters) { chapter ->
                    val at = chapter.getDouble("Start")
                    Row(
                        Modifier.fillMaxWidth()
                            .clickable { app.service?.seek(at) }
                            .padding(vertical = 16.dp)
                    ) {
                        Text(
                            chapter.getString("Title"),
                            Modifier.weight(1f),
                            color =
                                if (
                                    chapter ===
                                        b.chapters.lastOrNull { it.getDouble("Start") <= app.at }
                                )
                                    colors.primary
                                else colors.onSurface,
                        )
                        Timestamp(time(at))
                    }
                }
            }
        }
    }
}
