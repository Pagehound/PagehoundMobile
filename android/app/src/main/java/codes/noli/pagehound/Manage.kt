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

private fun JSONObject.includes(b: Book) = strings("Items").any { it == b.id || it == b.pair }

@Composable
internal fun CollectionControls(s: Shelf, p: Section) {
    var dialog by remember(p) { mutableStateOf("") }
    val v = s.collections.find { it.getString("ID") == p.group }
    val name = v?.getString("Name").orEmpty()
    val revision = v?.getLong("Revision") ?: 0
    fun close() {
        dialog = ""
    }
    if (p.group == "")
        Row(verticalAlignment = Alignment.CenterVertically) {
            Heading("Collections")
            Spacer(Modifier.weight(1f))
            Action("New collection") { dialog = "new" }
        }
    else if (v?.getBoolean("Shared") == true) Hint("Shared collection")
    else if (v != null)
        FlowRow {
            Action("Add books", true) { dialog = "choose" }
            Action("Rename") { dialog = "rename" }
            Action("Delete") { dialog = "delete" }
        }
    when (dialog) {
        "delete" ->
            Confirm("Delete “$name”? The books will stay in your library.", ::close) {
                app.manage("delete", p.group, base = revision) { app.browser.back() }
            }
        "new",
        "rename" ->
            Input(
                if (v == null) "New collection" else "Rename collection",
                name,
                dismiss = ::close,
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
                    onDismissRequest = ::close,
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
                                        if (v.includes(b))
                                            Action("Remove") { dialog = "remove-" + b.id }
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
                    confirmButton = { Action("Done", onClick = ::close) },
                )
            }
        else ->
            if (dialog.startsWith("remove-")) {
                val id = dialog.removePrefix("remove-")
                Confirm("Remove ${s.books[id]?.title} from $name?", { dialog = "choose" }) {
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
        Action("Undo bookmark removal") {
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
    if (notes) IconButton({ edit = true }) { Icon(Icons.Default.Edit, "Edit bookmark note") }
    IconButton({ remove = true }) { Icon(Icons.Default.Delete, "Remove bookmark") }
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
internal fun Organize(s: Shelf, b: Book) {
    val editions = listOfNotNull(s.ebook(b), s.audio(b))
    val tools = s.data.optBoolean("NativeManage")
    var show by remember(b.id) { mutableStateOf("") }
    val close = { show = "" }
    Column {
        val creators =
            editions.flatMap { it.raw.list("Contributors") }.distinctBy { it.getString("Name") }
        FlowRow {
            creators.forEach { a ->
                Action(a.getString("Name")) {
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
                    Action((name + " " + a.getString("Number")).trim()) {
                        app.browser.push(
                            Section("Series", a.getString("ID").ifEmpty { "name:" + name }, name)
                        )
                    }
                }
            editions
                .flatMap { it.raw.strings("Genres") }
                .distinctBy { it.lowercase() }
                .forEach { g -> Action(g) { app.browser.push(Section("Genres", g, g)) } }
        }
        s.audio(b)
            ?.raw
            ?.strings("Narrators")
            ?.takeIf { it.isNotEmpty() }
            ?.let { Hint("Narrated by " + it.joinToString()) }
        FlowRow {
            Action("Collections") { show = "collections" }
            Action("Manage editions") { show = if (show == "editions") "" else "editions" }
        }
        if (show == "collections") {
            var new by remember { mutableStateOf(false) }
            var removal by remember { mutableStateOf<JSONObject?>(null) }
            for (v in s.collections) {
                val has = v.includes(b)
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
            Action("Create and add") { new = true }
            if (new)
                Input("Create and add", dismiss = { new = false }) {
                    app.manage("create", value = it, extra = b.id) { new = false }
                }
            Action("Done", onClick = close)
        }
        for (ed in editions) {
            val r = ed.raw
            val p = ed.place
            val label = if (ed.audio) "Audiobook" else "Ebook"
            if (show == "editions")
                key(ed.id) {
                    var editing by remember { mutableStateOf(false) }
                    var confirm by remember { mutableStateOf("") }
                    HorizontalDivider()
                    Heading(label + " · " + ed.title, 21)
                    Hint(
                        if (p.getBoolean("Finished")) "Finished"
                        else if (ed.audio) time(ed.seconds) + " of " + time(ed.duration)
                        else "Section ${p.optInt("Spine")+1}, paragraph ${p.getInt("Paragraph")+1}"
                    )
                    s.data
                        .list("Libraries")
                        .find { it.getString("ID") == r.getString("Library") }
                        ?.let { Hint(it.getString("Name")) }
                    for (key in
                        listOf(
                            "Subtitle",
                            "Publisher",
                            "PublishedYear",
                            "Language",
                            "ISBN",
                            "ASIN",
                        )) r.optString(key)
                        .takeIf { it != "" }
                        ?.let { Hint(key.replace("PublishedYear", "Published") + "  " + it) }
                    if (r.strings("Tags").isNotEmpty())
                        Hint("Tags  " + r.strings("Tags").joinToString())
                    val wasFinished = p.getBoolean("Finished")
                    FlowRow {
                        if (ed.audio || s.download) {
                            Action(if (wasFinished) "Mark unfinished" else "Mark finished") {
                                confirm = if (wasFinished) "unfinished" else "finish"
                            }
                            if (p.getLong("Revision") > 0)
                                Action("Mark unread") { confirm = "reset" }
                            r.optJSONObject("Previous")?.let {
                                Action("Restore previous place") { confirm = "return" }
                            }
                        }
                        if (s.data.optBoolean("Metadata")) {
                            Action("Edit metadata") { editing = true }
                            if (tools) {
                                Action("Change cover") { app.tools("/covers/" + ed.id) }
                                Action("Match or restore metadata") { app.tools("/edit/" + ed.id) }
                            }
                        }
                        if (ed.audio && tools && s.data.optBoolean("Convert"))
                            Action("Convert audio") { app.tools("/convert/" + ed.id) }
                        if (
                            ed == editions.first() &&
                                editions.size == 2 &&
                                editions.none {
                                    it.raw.getBoolean("MigrationHeld") ||
                                        it.raw.getBoolean("ListeningHeld") ||
                                        it.raw.list("Held").isNotEmpty()
                                } &&
                                s.download
                        ) {
                            Action("Finish both") { confirm = "finishBoth" }
                            Action("Reset both") { confirm = "resetBoth" }
                        }
                    }
                    if (editing) Metadata(ed) { editing = false }
                    if (confirm != "") {
                        val op = confirm
                        val question =
                            when (op) {
                                "reset" ->
                                    "Reset this ${label.lowercase()} on every device? Bookmarks will stay."
                                "return" -> "Restore the previous saved place?"
                                "finishBoth" -> "Mark both editions finished?"
                                "resetBoth" -> "Reset both editions on every device?"
                                "finish" -> "Mark this ${label.lowercase()} finished?"
                                else -> "Mark this ${label.lowercase()} unfinished?"
                            }
                        Confirm(question, { confirm = "" }) {
                            app.manage(
                                op,
                                ed.id,
                                base =
                                    r.optJSONObject("Previous")
                                        ?.getJSONObject("Place")
                                        ?.getLong("Revision") ?: 0L,
                            )
                        }
                    }
                }
        }
    }
}

@Composable
internal fun Jobs(s: Shelf, visit: Section) {
    val c = app.client ?: return
    var jobs by remember { mutableStateOf<List<JSONObject>?>(null) }
    var reload by remember { mutableIntStateOf(0) }
    LaunchedEffect(c, reload) {
        while (isActive) {
            try {
                jobs = withContext(Dispatchers.IO) { JSONArray(c.activity()).objects() }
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
        if (rows.isEmpty()) item { Text("No jobs yet. Open a book to request analysis.") }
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
                    Text(
                        if (j.optBoolean("Expired")) "Expired"
                        else state.replaceFirstChar { it.uppercase() }
                    )
                    if (state in listOf("running", "queued", "paused")) {
                        val n = j.getInt("Progress")
                        LinearProgressIndicator({ n / 100f }, Modifier.fillMaxWidth())
                    }
                }
            }
        }
    }
}

@Composable
private fun AccountLink(
    title: String,
    icon: Int? = null,
    opensPage: Boolean = true,
    go: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().clickable(role = Role.Button, onClick = go).heightIn(min = 48.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            Icon(painterResource(icon), null, Modifier.size(24.dp), tint = colors.primary)
            Spacer(Modifier.width(12.dp))
        }
        Text(title, Modifier.weight(1f), color = colors.primary)
        if (opensPage) Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null)
    }
}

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
            }
            AccountLink("Sign out", R.drawable.sign_out, opensPage = false) {
                app.noteUse()
                app.requestExit()
            }
        }
        item { PrivacyPolicyLink() }
        if (app.offline) return@LazyColumn
        item {
            Heading("Read Along", 22)
            app.preferences?.let { pref ->
                val f = pref.getString("Follow")
                val h = pref.getBoolean("Highlight")
                Text("When switching formats")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    listOf("ask" to "Ask me", "together" to "Together", "apart" to "Separate")
                        .forEach { (v, t) ->
                            FilterChip(v == f, { app.updatePreferences(v, h) }, { Text(t) })
                        }
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Mark the narrated paragraph", Modifier.weight(1f))
                    Switch(h, { app.updatePreferences(f, it) })
                }
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Mark the ebook as read when I finish listening", Modifier.weight(1f))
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
        item {
            var show by remember { mutableStateOf(false) }
            if (d.list("Libraries").isNotEmpty()) {
                Action(if (show) "Hide libraries" else "Libraries") { show = !show }
                if (show) d.list("Libraries").forEach { lib -> Text(lib.getString("Name")) }
            }
        }
        if (!d.optBoolean("NativeManage"))
            item {
                Hint("Update Pagehound on the server and sign in again for account management.")
            }
        if (d.optBoolean("NativeManage"))
            item {
                AccountLink("Account preferences and sessions", R.drawable.account_settings) {
                    app.tools("/settings")
                }
            }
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
        if (d.optBoolean("Upload") || d.optBoolean("Convert")) {
            Spacer(Modifier.height(10.dp))
            Heading("Books", 22)
            if (d.optBoolean("Upload")) AccountLink("Upload to Pagehound") { app.tools("/upload") }
            if (d.optBoolean("Convert")) AccountLink("Convert to EPUB") { app.tools("/epub") }
        }
        if (d.optBoolean("Invite") && !d.optBoolean("Admin")) {
            Spacer(Modifier.height(10.dp))
            Heading("People", 22)
            AccountLink("Add reader") { app.tools("/add-reader") }
        }
        if (d.optBoolean("Admin") || d.optBoolean("Install")) {
            Spacer(Modifier.height(10.dp))
            Heading("Server", 22)
            if (d.optBoolean("Admin"))
                AccountLink("Server settings and readers") { app.tools("/admin") }
            if (d.optBoolean("Install")) AccountLink("Install a theme") { app.tools("/themes") }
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
    var menu by mutableStateOf(false)
    var face by mutableStateOf("Literata")
    var size by mutableIntStateOf(21)
    var width by mutableIntStateOf(720)
    var wide by mutableStateOf(false)
}

@Composable
internal fun ReadOptions(page: JSONObject, b: Book, select: (Int, Int) -> Unit) {
    val pref = app.type
    if (!pref.menu) return
    var search by remember { mutableStateOf("") }
    var tab by remember { mutableStateOf("Contents") }
    val rows = page.getJSONArray("Rows")
    AlertDialog(
        onDismissRequest = {
            app.noteUse()
            pref.menu = false
        },
        title = { Heading("Reading options", 23) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                FlowRow {
                    listOf("Contents", "Find", "Text", "Bookmarks").forEach {
                        Action(it, tab == it) { tab = it }
                    }
                }
                when (tab) {
                    "Text" -> {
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
                    }
                    "Find" -> {
                        OutlinedTextField(
                            search,
                            { search = it },
                            label = { Text("Find in section") },
                            singleLine = true,
                        )
                        if (search.isNotBlank()) {
                            val found =
                                (0 until rows.length())
                                    .filter { rows.getString(it).contains(search, true) }
                                    .take(40)
                            if (found.isEmpty()) Text("No matches in this section.")
                            found.forEach { i ->
                                Action(rows.getString(i).take(140)) { select(app.section, i) }
                            }
                        }
                    }
                    "Bookmarks" -> {
                        if (b.marks.isEmpty()) Text("No bookmarks yet.")
                        b.marks.forEach { m ->
                            if (!m.isNull("Spine"))
                                Action(
                                    m.getString("Label").ifEmpty {
                                        "Section ${m.getInt("Spine")+1}, paragraph ${m.getInt("Paragraph")+1}"
                                    }
                                ) {
                                    select(m.getInt("Spine"), m.getInt("Paragraph"))
                                }
                        }
                    }
                    else ->
                        page.strings("Titles").forEachIndexed { i, t ->
                            Action(t.ifEmpty { "Section ${i+1}" }, app.section == i) {
                                select(i, 0)
                            }
                        }
                }
            }
        },
        confirmButton = { Action("Done", true) { pref.menu = false } },
    )
}
