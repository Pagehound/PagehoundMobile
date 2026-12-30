package codes.noli.pagehound

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.*
import codes.noli.pagehound.Library as app
import kotlinx.coroutines.*
import org.json.*

@Composable
internal fun Confirm(title: String, dismiss: () -> Unit, action: () -> Unit) {
    AlertDialog(
        onDismissRequest = dismiss,
        title = { Heading(title, 22) },
        confirmButton = {
            Action("Confirm", true) {
                dismiss()
                action()
            }
        },
        dismissButton = { Action("Cancel", onClick = dismiss) },
    )
}

@Composable
private fun Input(
    title: String,
    initial: String = "",
    label: String = "Collection name",
    dismiss: () -> Unit,
    save: (String) -> Unit,
) {
    var text by remember { mutableStateOf(initial) }
    AlertDialog(
        onDismissRequest = dismiss,
        title = { Heading(title, 23) },
        text = {
            Column {
                OutlinedTextField(text, { text = it }, label = { Text(label) }, singleLine = true)
                if (app.error != "") Text(app.error, color = colors.error)
            }
        },
        confirmButton = { Action("Save", true) { save(text) } },
        dismissButton = { Action("Cancel", onClick = dismiss) },
    )
}

@Composable
internal fun CollectionDialog(s: Shelf, p: Section, dialog: String, show: (String) -> Unit) {
    val close = { show("") }
    val v = s.collections.find { it.getString("ID") == p.group }
    val allowed = if (dialog == "new") p.group.isEmpty() else v?.getBoolean("Shared") == false
    if (!allowed) {
        LaunchedEffect(Unit) { close() }
        return
    }
    val name = v?.getString("Name").orEmpty()
    val revision = v?.getLong("Revision") ?: 0
    when (dialog) {
        "delete" ->
            Confirm("Delete “$name”? The books will stay in your library.", close) {
                app.manage("delete", p.group, base = revision) { app.browser.back() }
            }
        "new",
        "rename" ->
            Input(
                if (v == null) "New collection" else "Rename collection",
                name,
                dismiss = close,
            ) {
                app.manage(if (v == null) "create" else "rename", p.group, it, base = revision) {
                    close()
                    if (v != null) p.title = it.trim()
                }
            }
        "choose" ->
            if (v != null) {
                var q by remember { mutableStateOf("") }
                AlertDialog(
                    onDismissRequest = close,
                    title = { Heading("Books in $name", 22) },
                    text = {
                        Column {
                            OutlinedTextField(
                                q,
                                { q = it },
                                label = { Text("Find a book") },
                                singleLine = true,
                            )
                            if (app.error != "") Text(app.error, color = colors.error)
                            LazyColumn {
                                items(
                                    s.works
                                        .filter {
                                            it.title.contains(q, true) ||
                                                it.author.contains(q, true)
                                        }
                                        .sortedBy { it.title },
                                    key = { it.id },
                                ) { b ->
                                    Row(
                                        Modifier.fillMaxWidth().padding(vertical = 6.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Cover(b, Modifier.width(36.dp))
                                        Text(
                                            b.title,
                                            Modifier.weight(1f).padding(horizontal = 8.dp),
                                        )
                                        if (s.includes(v, b))
                                            Action("Remove") { show("remove-" + b.id) }
                                        else
                                            Action("Add") {
                                                app.manage(
                                                    "add",
                                                    p.group,
                                                    extra = b.id,
                                                    base = revision,
                                                )
                                            }
                                    }
                                }
                            }
                        }
                    },
                    confirmButton = { Action("Done", onClick = close) },
                )
            }
        else ->
            if (dialog.startsWith("remove-")) {
                val id = dialog.removePrefix("remove-")
                Confirm("Remove ${s.books[id]?.title} from $name?", { show("choose") }) {
                    app.manage("remove", p.group, extra = id, base = revision)
                }
            }
    }
}

@Composable
internal fun UndoMark(b: Book) {
    val removed = b.raw.optJSONObject("Removed") ?: return
    val until = removed.getLong("Until")
    var visible by remember(until) { mutableStateOf(until > System.currentTimeMillis()) }
    LaunchedEffect(until) {
        delay((until - System.currentTimeMillis()).coerceAtLeast(0))
        visible = false
    }
    if (visible && removed.getLong("Revision") == b.raw.getLong("BookmarksRevision"))
        EdgeAction("Undo bookmark removal") {
            app.manage(
                "restoreBookmark",
                b.id,
                removed.getJSONObject("Mark").getString("ID"),
                base = removed.getLong("Revision"),
            )
        }
}

@Composable
internal fun NoteActions(s: Shelf, b: Book, m: JSONObject) {
    val id = m.getString("ID")
    var edit by remember(id) { mutableStateOf(false) }
    var remove by remember(id) { mutableStateOf(false) }
    val notes = s.data.optBoolean("BookmarkNotes")
    if (notes) IconButton({ edit = true }) { Icon(painterResource(R.drawable.edit), "Edit bookmark note") }
    IconButton({ remove = true }) { Icon(painterResource(R.drawable.trash), "Remove bookmark") }
    if (edit) {
        val revision = remember { b.raw.getLong("BookmarksRevision") }
        Input("Edit bookmark", m.getString("Label"), "Private note", { edit = false }) {
            app.manage("bookmarkNote", b.id, id, it, revision) { edit = false }
        }
    }
    if (remove)
        Confirm(
            if (notes) "Remove this bookmark?" else "Permanently delete this bookmark?",
            { remove = false },
        ) {
            if (notes)
                app.manage("removeBookmark", b.id, id, base = b.raw.getLong("BookmarksRevision"))
            else app.edit(b.id, "unbookmark", id)
        }
}

@Composable
private fun Metadata(b: Book, dismiss: () -> Unit) {
    val initial = remember {
        mapOf(
            "title" to b.title,
            "author" to b.raw.list("Contributors").joinToString("; ") { it.getString("Name") },
            "series" to b.raw.getString("Series"),
            "number" to b.raw.getString("Number"),
            "genres" to b.raw.strings("Genres").joinToString(", "),
            "description" to b.raw.getString("Description"),
        )
    }
    val draft = remember { initial.toList().toMutableStateMap() }
    val rev = remember { b.raw.getLong("MetadataRevision") }
    val labels =
        listOf(
            "Title",
            "Authors separated by ;",
            "Primary series",
            "Series number",
            "Genres separated by commas",
            "Description",
        )
    AlertDialog(
        onDismissRequest = dismiss,
        title = { Heading("Edit metadata", 23) },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                initial.keys.forEachIndexed { i, key ->
                    OutlinedTextField(
                        draft.getValue(key),
                        { draft[key] = it },
                        Modifier.fillMaxWidth(),
                        label = { Text(labels[i]) },
                        singleLine = key != "description",
                        maxLines = if (key == "description") 6 else 1,
                    )
                }
                if (app.error.isNotEmpty()) Text(app.error, color = colors.error)
            }
        },
        confirmButton = {
            Action("Save changes", true) {
                app.manage(
                    "metadata",
                    b.id,
                    JSONObject(draft.filter { initial[it.key] != it.value }).toString(),
                    base = rev,
                    done = dismiss,
                )
            }
        },
        dismissButton = { Action("Cancel", onClick = dismiss) },
    )
}

@Composable
internal fun PlaceDecision(s: Shelf, b: Book) {
    Column {
        for (ed in listOfNotNull(s.ebook(b), s.audio(b))) {
            val r = ed.raw
            r.list("Held").firstOrNull()?.let { held ->
                Heading("Where should listening resume?", 20)
                FlowRow {
                    for (op in listOf("keep", "accept")) Action(
                        if (op == "keep") "Keep " + time(ed.seconds)
                        else "Use " + time(held.getDouble("Seconds"))
                    ) {
                        app.manage(op, ed.id, held.getString("ID"), base = held.getLong("Revision"))
                    }
                }
            }
        }
    }
}

@Composable
internal fun Organize(s: Shelf, b: Book, manage: () -> Unit) {
    val editions = listOfNotNull(s.ebook(b), s.audio(b))
    var show by remember(b.id) { mutableStateOf("") }
    val close = { show = "" }
    Column {
        val creators =
            editions.flatMap { it.raw.list("Contributors") }.distinctBy { it.getString("Name") }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            creators.forEach { a ->
                EdgeAction(a.getString("Name")) {
                    val name = a.getString("Name")
                    app.browser.push(
                        Section("Authors", a.getString("ID").ifEmpty { "name:" + name }, name)
                    )
                }
            }
            editions
                .flatMap { it.raw.list("SeriesList") }
                .distinctBy { it.getString("Name") }
                .forEach { a ->
                    val name = a.getString("Name")
                    EdgeAction((name + " " + a.getString("Number")).trim()) {
                        app.browser.push(
                            Section("Series", a.getString("ID").ifEmpty { "name:" + name }, name)
                        )
                    }
                }
            editions
                .flatMap { it.raw.strings("Genres") }
                .distinctBy { it.lowercase() }
                .forEach { g -> EdgeAction(g) { app.browser.push(Section("Genres", g, g)) } }
        }
        s.audio(b)
            ?.raw
            ?.strings("Narrators")
            ?.takeIf { it.isNotEmpty() }
            ?.let { Hint("Narrated by " + it.joinToString()) }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            EdgeAction("Collections", icon = R.drawable.shelves) { show = "collections" }
            EdgeAction(EDITIONS, icon = R.drawable.editions, onClick = manage)
        }
        if (show == "collections") {
            var new by remember { mutableStateOf(false) }
            var removal by remember { mutableStateOf<JSONObject?>(null) }
            for (v in s.collections) {
                val has = s.includes(v, b)
                if (v.getBoolean("Shared") && !has) continue
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(v.getString("Name"), Modifier.weight(1f))
                    if (v.getBoolean("Shared")) Hint("Shared")
                    else
                        Action(if (has) "Remove" else "Add") {
                            if (has) removal = v
                            else
                                app.manage(
                                    "add",
                                    v.getString("ID"),
                                    extra = b.id,
                                    base = v.getLong("Revision"),
                                )
                        }
                }
            }
            removal?.let { v ->
                Confirm("Remove from " + v.getString("Name") + "?", { removal = null }) {
                    app.manage(
                        "remove",
                        v.getString("ID"),
                        extra = b.id,
                        base = v.getLong("Revision"),
                    )
                }
            }
            EdgeAction("Create and add", icon = R.drawable.add) { new = true }
            if (new)
                Input("Create and add", dismiss = { new = false }) {
                    app.manage("create", value = it, extra = b.id) { new = false }
                }
            EdgeAction("Done", onClick = close)
        }
    }
}

@Composable
internal fun ManageEditions(s: Shelf, b: Book, close: () -> Unit) {
    val editions = listOfNotNull(s.ebook(b), s.audio(b))
    var confirm by remember { mutableStateOf<Pair<Book, ProgressAction>?>(null) }
    var companion by remember { mutableStateOf<Book?>(null) }
    val pending = confirm
    if (pending != null) {
        val (book, action) = pending
        Text(action.confirmation(book, companion), style = MaterialTheme.typography.titleMedium)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Button(
                colors = if (action.action == "reset")
                    ButtonDefaults.buttonColors(containerColor = colors.error, contentColor = colors.onError)
                else ButtonDefaults.buttonColors(),
                onClick = {
                    app.noteUse()
                    close()
                    app.progress(book, action, companion)
                },
            ) {
                Text(action.label)
            }
            Action("Cancel") { confirm = null }
        }
        return
    }
    val tools = s.data.optBoolean("NativeManage")
    Heading(EDITIONS)
    fun review(book: Book, action: ProgressAction) {
        companion = app.shelf?.books?.get(book.pair)
        confirm = book to action
    }
    for (ed in editions) key(ed.id) {
        val r = ed.raw
        val p = ed.place
        var editing by remember { mutableStateOf(false) }
        var restore by remember { mutableStateOf(false) }
        val options = s.progressOptions(ed, app.offline)
        if (!app.offline || options.isNotEmpty()) {
            HorizontalDivider()
            Heading(ed.format, 21)
            if (ed.title != b.title) Text(ed.title, fontFamily = display)
            if (ed.private) PrivateLabel("Private") else Hint(s.libraryName(ed))
            Text(when {
                ed.finished -> "Finished"
                !ed.hasProgress -> "Not started"
                ed.audio -> time(ed.seconds) + " of " + time(ed.duration)
                else -> "Section ${p.optInt("Spine")+1}, paragraph ${p.getInt("Paragraph")+1}"
            })
            FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                for (action in options.filterNot { it.both }) EdgeAction(action.label, icon = action.icon) {
                    if (ed.progressV1 && action.action != "reset")
                        app.progress(ed, action, app.shelf?.books?.get(ed.pair))
                    else review(ed, action)
                }
                if (!app.offline && !r.isNull("Previous") && (ed.audio || s.download))
                    EdgeAction("Restore previous place", icon = R.drawable.restore) { restore = true }
            }
        }
        if (!app.offline) {
            if (s.uploadOptions?.optBoolean("Enabled") == true && ed.hasSharing)
                EditionMenu(s, ed)
            for (key in listOf("Subtitle", "Publisher", "PublishedYear", "Language", "ISBN", "ASIN"))
                r.optString(key).takeIf { it.isNotEmpty() }
                    ?.let { Hint(key.replace("PublishedYear", "Published") + "  " + it) }
            if (r.strings("Tags").isNotEmpty()) Hint("Tags  " + r.strings("Tags").joinToString())
            FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                if (s.data.optBoolean("Metadata")) {
                    EdgeAction("Edit metadata", icon = R.drawable.edit) { editing = true }
                    if (tools) {
                        EdgeAction("Change cover", icon = R.drawable.artwork) { app.tools("/covers/" + ed.id) }
                        EdgeAction("Match or restore metadata", icon = R.drawable.lookup) { app.tools("/edit/" + ed.id) }
                    }
                }
                if (ed.audio && tools && s.data.optBoolean("Convert"))
                    EdgeAction("Convert audio", icon = R.drawable.convert) { app.tools("/convert/" + ed.id) }
            }
            if (editing) Metadata(ed) { editing = false }
            if (restore) Confirm("Restore the previous saved place?", { restore = false }) {
                app.manage("return", ed.id, base = r.getJSONObject("Previous").getJSONObject("Place").getLong("Revision"))
            }
        }
    }
    val first = editions.first()
    val pair = s.progressOptions(first, app.offline).filter { it.both }
    if (pair.isNotEmpty()) {
        HorizontalDivider()
        FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            pair.forEach { action -> EdgeAction(action.label, icon = action.icon) { review(first, action) } }
        }
    }
}

@Composable
internal fun Jobs(s: Shelf, visit: Section) {
    val c = app.client ?: return
    var jobs by remember(visit) { mutableStateOf<List<JSONObject>?>(null) }
    var reload by remember { mutableIntStateOf(0) }
    LaunchedEffect(c, reload) {
        while (isActive) {
            try {
                val latest = withContext(Dispatchers.IO) { JSONArray(c.activity()).objects() }
                if (app.client !== c) return@LaunchedEffect
                jobs = latest
                latest.asSequence().filter { it.optBoolean("Refresh") }
                    .map { it.getString("Ebook") }.distinct().take(4).forEach { id ->
                        app.perform { it.poll(id) }
                    }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                app.failure(c, e)
                break
            }
            delay(12000)
        }
    }
    Row(verticalAlignment = Alignment.CenterVertically) {
        IconButton({ app.back() }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back") }
        Box(Modifier.weight(1f)) { Heading("Activity") }
        Action("Refresh") { reload++ }
    }
    // Measuring a single loading row would reset the saved position on return from a book.
    val rows = jobs
    if (rows == null) {
        CircularProgressIndicator()
        return
    }
    LazyColumn(verticalArrangement = Arrangement.spacedBy(20.dp), state = visit.jobScroll) {
        if (rows.isEmpty()) item { Text("No jobs yet.") }
        items(rows) { j ->
            val b = s.books[j.getString("Item")] ?: return@items
            val a = j.getString("Kind") == "align"
            val state = j.getString("State")
            Row(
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
                },
                horizontalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Cover(s.ebook(b) ?: b, Modifier.width(76.dp))
                Column(Modifier.weight(1f)) {
                    Hint(
                        if (a) "Read Along analysis"
                        else "Convert to " + j.getString("Kind").uppercase()
                    )
                    Heading(b.title, 22)
                    val e = if (a) s.ebook(b)?.takeIf { it.matchesActivity(j) } else null
                    Text(
                        if (j.optBoolean("Expired")) "Expired"
                        else if (a) analysisStatus(state, j.optString("Cause").ifBlank { e?.job?.optString("Cause").orEmpty() })
                        else state.replaceFirstChar { it.uppercase() }
                    )
                    if (state in listOf("running", "queued", "paused")) {
                        val n = j.getInt("Progress")
                        LinearProgressIndicator({ n / 100f }, Modifier.fillMaxWidth())
                    }
                    if (e != null) AnalysisActions(s, e, b, activity = true) { reload++ }
                }
            }
        }
    }
}

private val ProgressAction.icon get() = when (action) {
    "finish" -> R.drawable.finished
    "unfinished" -> R.drawable.unfinished
    else -> R.drawable.reset_progress
}

@Composable
private fun AccountLink(
    title: String,
    icon: Int,
    opensPage: Boolean = true,
    enabled: Boolean = true,
    expanded: Boolean? = null,
    go: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().clickable(enabled = enabled, role = Role.Button, onClick = go)
            .semantics {
                if (expanded != null) stateDescription = if (expanded) "Expanded" else "Collapsed"
            }.heightIn(min = 48.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val color = if (enabled) colors.primary else colors.onSurface.copy(alpha = .38f)
        Icon(painterResource(icon), null, Modifier.size(24.dp), tint = color)
        Spacer(Modifier.width(12.dp))
        Text(title, Modifier.weight(1f), color = color)
        if (opensPage) Icon(
            if (expanded == true) Icons.Default.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
            null, tint = if (enabled) LocalContentColor.current else color,
        )
    }
}

internal fun JSONObject?.hasStorageLimit() = this?.optBoolean("Enabled") == true && !isNull("QuotaBytes")

@Composable
internal fun Account(s: Shelf) {
    val d = s.data
    LazyColumn(
        pad.widthIn(max = 720.dp).fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Heading("Account")
            Text(d.getString("Username"))
            SelectionAddress()
            if (s.uploadOptions.hasStorageLimit()) StorageUsage(s.uploadOptions)
            if (s.download || app.client?.storagePaused() == true)
                AccountLink("Downloads", R.drawable.downloads) { app.showDownloads() }
            if (app.offline) {
                AccountLink(app.reconnectLabel, R.drawable.reconnect, opensPage = false) {
                    app.noteUse()
                    app.leaveDownloads()
                }
            } else {
                AccountLink("Appearance", R.drawable.appearance) {
                    app.noteUse()
                    app.route = "appearance"
                }
                val libraries = d.list("Libraries")
                if (libraries.isNotEmpty()) {
                    var show by remember { mutableStateOf(false) }
                    AccountLink("Libraries", R.drawable.books, expanded = show) {
                        app.noteUse()
                        show = !show
                    }
                    if (show) Column(
                        Modifier.padding(start = 36.dp, bottom = 8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        libraries.forEach { Text(it.getString("Name")) }
                    }
                }
                if (d.optBoolean("NativeManage"))
                    AccountLink("Account preferences and sessions", R.drawable.account_settings) {
                        app.tools("/settings")
                    }
            }
            AccountLink("Sign out", R.drawable.sign_out, opensPage = false) {
                app.noteUse()
                app.requestExit()
            }
        }
        if (!app.offline) item {
            Heading("Read Along", 22)
            app.preferences?.let { pref ->
                val f = pref.getString("Follow")
                val h = pref.getBoolean("Highlight")
                Text("When switching formats")
                FollowPicker(f) { app.updatePreferences(it, h) }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Mark the narrated paragraph", Modifier.weight(1f))
                    Switch(h, { app.updatePreferences(f, it) })
                }
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Mark the ebook finished when I finish listening", Modifier.weight(1f))
                Switch(
                    d.getBoolean("MarkRead"),
                    {
                        app.manage(
                            "finishPreference",
                            value = it.toString(),
                            base = d.getLong("FinishRevision"),
                        )
                    },
                )
            }
        }
        if (!app.offline && !d.optBoolean("NativeManage"))
            item {
                Hint("Update Pagehound on the server and sign in again for account management.")
            }
        item { PrivacyPolicyLink(inAccount = true) }
    }
}

@Composable
internal fun Administration(s: Shelf) {
    val title = app.client?.serverToolsTitle().orEmpty()
    if (title.isEmpty()) {
        LaunchedEffect(Unit) { app.back() }
        return
    }
    val d = s.data
    Column(
        pad.widthIn(max = 720.dp).fillMaxWidth().verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Heading(title, 30)
        val canUpload = d.optBoolean("Upload") && s.choices.destinations.isNotEmpty()
        if (canUpload || d.optBoolean("Convert")) {
            Spacer(Modifier.height(10.dp))
            Heading("Books", 22)
            if (canUpload)
                AccountLink("Upload book", R.drawable.upload, enabled = !app.busy && !app.blocked && app.pendingChoice.isEmpty()) {
                    app.tools("/upload")
                }
            if (d.optBoolean("Convert")) AccountLink("Convert to EPUB", R.drawable.convert) { app.tools("/epub") }
        }
        if (d.optBoolean("Invite") && !d.optBoolean("Admin")) {
            Spacer(Modifier.height(10.dp))
            Heading("People", 22)
            AccountLink("Add reader", R.drawable.add_reader) { app.tools("/add-reader") }
        }
        if (d.optBoolean("Admin") || d.optBoolean("Install")) {
            Spacer(Modifier.height(10.dp))
            Heading("Server", 22)
            if (d.optBoolean("Admin"))
                AccountLink("Server settings and readers", R.drawable.server_tools) { app.tools("/admin") }
            if (d.optBoolean("Install")) AccountLink("Install a theme", R.drawable.appearance) { app.tools("/themes") }
        }
    }
}

@Composable
private fun SelectionAddress() {
    androidx.compose.foundation.text.selection.SelectionContainer {
        Hint(app.client?.server().orEmpty())
    }
}

internal class TypographyChoice {
    var menu by mutableStateOf("")
    var face by mutableStateOf("Literata")
    var size by mutableIntStateOf(21)
    var width by mutableIntStateOf(720)
    var wide by mutableStateOf(false)
}

@Composable
internal fun Bookmarks(b: Book, close: () -> Unit, select: (JSONObject) -> Unit) {
    if (!app.offline)
        Action("Add bookmark here", true, icon = R.drawable.add) {
            if (b.audio) app.edit(b.id, "bookmark", time = app.at)
            else app.edit(b.id, "bookmark", spine = app.section, paragraph = app.para)
            close()
        }
    if (app.offline && b.marks.isEmpty()) Text("No bookmarks on this device.")
    b.marks.forEach { m ->
        val label = m.optString("Label").ifBlank {
            if (b.audio) time(m.getDouble("Seconds"))
            else if (!m.isNull("Spine")) "Section ${m.getInt("Spine")+1}, paragraph ${m.getInt("Paragraph")+1}"
            else "No matching passage"
        }
        TextButton(
            onClick = { select(m) },
            enabled = b.audio || !m.isNull("Spine"),
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
            contentPadding = PaddingValues(0.dp),
        ) { Text(label, Modifier.fillMaxWidth()) }
    }
}

@Composable
internal fun ReadOptions(page: JSONObject, b: Book, audio: Book?, select: (Int, Int) -> Unit) {
    val pref = app.type
    if (pref.menu.isEmpty()) return
    var search by remember { mutableStateOf("") }
    val rows = page.getJSONArray("Rows")
    val close = { pref.menu = "" }
    BookSheet(close) {
        if (pref.menu == "Reading options") {
            Heading("Reading options")
            Text("Typeface")
            FlowRow {
                listOf(
                        "Literata",
                        "Source Serif",
                        "Atkinson",
                        "System sans",
                        "Book’s own",
                    )
                    .forEach { f ->
                        FilterChip(pref.face == f, {
                            app.noteUse()
                            pref.face = f
                        }, { Text(f) })
                    }
            }
            Text("Text size ${pref.size}")
            Slider(
                pref.size.toFloat(),
                { pref.size = it.toInt() },
                onValueChangeFinished = { app.noteUse() },
                valueRange = 10f..32f,
                steps = 21,
            )
            Text("Line spacing")
            FlowRow {
                Action("Normal", !pref.wide) { pref.wide = false }
                Action("Wide", pref.wide) { pref.wide = true }
            }
            Text("Page width")
            FlowRow {
                listOf(510 to "Narrow", 720 to "Standard", 920 to "Wide").forEach {
                    (width, t) ->
                    Action(t, pref.width == width) { pref.width = width }
                }
            }
        } else {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                listOf("Contents", "Find", "Bookmarks").forEach { tab ->
                    FilterChip(tab == pref.menu, { pref.menu = tab }, { Text(tab) })
                }
            }
            when (pref.menu) {
                "Find" -> {
                    OutlinedTextField(
                        search,
                        { search = it },
                        label = { Text("Find in section") },
                        singleLine = true,
                    )
                    if (search.isNotBlank()) {
                        val found = (0 until rows.length())
                            .filter { rows.getString(it).contains(search, true) }.take(40)
                        if (found.isEmpty()) Text("No matches in this section.")
                        found.forEach { i ->
                            EdgeAction(rows.getString(i).take(140)) { select(app.section, i) }
                        }
                    }
                }
                "Bookmarks" -> Bookmarks(b, close) { m -> select(m.getInt("Spine"), m.getInt("Paragraph")) }
                else -> {
                    if (!app.offline && audio != null && page.getBoolean("Ready") &&
                        app.client?.canFollow(b.id) == true)
                        EdgeAction("Move audio to this passage", icon = R.drawable.narration) {
                            close()
                            if (audio.id == app.current) app.service?.pause()
                            app.edit(b.id, "place", "consent", spine = app.section, paragraph = app.para)
                        }
                    page.strings("Titles").forEachIndexed { i, title ->
                        TextButton(
                            { select(i, 0) }, Modifier.fillMaxWidth().heightIn(min = 48.dp),
                            contentPadding = PaddingValues(0.dp),
                        ) {
                            Text(title.ifEmpty { "Section ${i+1}" }, Modifier.fillMaxWidth(),
                                color = if (app.section == i) colors.primary else colors.onSurface)
                        }
                    }
                }
            }
        }
    }
}
