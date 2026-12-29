package codes.noli.pagehound

import android.graphics.BitmapFactory
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.*
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.filled.List
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import codes.noli.pagehound.Library as app
import kotlinx.coroutines.*
import org.json.*

internal fun JSONObject.strings(name: String): List<String> =
    optJSONArray(name)?.let { a -> List(a.length()) { a.getString(it) } }.orEmpty()

internal fun JSONArray.objects() = List(length()) { getJSONObject(it) }

internal class Section(
    val kind: String = "Books",
    val group: String = "",
    title: String = "",
    initialState: String = "",
    initialSort: String = "",
) {
    var title by mutableStateOf(title)
    var lastFilters: List<String>? = null
    var fromBook: String? = null
    var query by mutableStateOf("")
    var format by mutableStateOf("")
    var status by mutableStateOf(initialState)
    var order by mutableStateOf(initialSort)
    var branch by mutableStateOf("")
    val scroll = LazyGridState()
    val jobScroll by lazy { androidx.compose.foundation.lazy.LazyListState() }

    fun clearFilters() {
        format = ""
        status = ""
        order = ""
        branch = ""
    }

    fun clear() {
        query = ""
        clearFilters()
    }
}

internal class BrowseState {
    val pages =
        mutableStateMapOf(
            "Home" to Section(),
            "Library" to Section(),
            "Collections" to Section("Collections"),
        )
    var tab by mutableStateOf("Home")
    var list by mutableStateOf(false)
    val stack = mutableStateListOf<Section>()
    val page
        get() = stack.lastOrNull() ?: pages.getValue(tab)

    fun select(value: String) {
        stack.clear()
        tab = value
    }

    fun push(p: Section) {
        if (app.route == "book") p.fromBook = app.selected
        stack.add(p)
        app.route = "home"
    }

    fun back() {
        if (stack.isNotEmpty())
            stack.removeAt(stack.lastIndex).fromBook?.let { id ->
                app.shelf?.books?.get(id)?.let { app.open(it) }
            }
    }
}

// Size every cell for the longest name, even when another tab is selected.
@Composable
internal fun BoxWithConstraintsScope.fitsLabels(titles: List<String>, gap: Dp = 0.dp): Boolean {
    val count = titles.size
    if (maxWidth < 480.dp || count == 0) return false
    val style = MaterialTheme.typography.labelLarge.copy(fontWeight = FontWeight.SemiBold)
    val measurer = rememberTextMeasurer()
    val width = titles.maxOf { measurer.measure(it, style, maxLines = 1).size.width }
    // Up to 32dp for the icon, an 8dp gap and 12dp padding on either side.
    val textWidth = with(androidx.compose.ui.platform.LocalDensity.current) { width.toDp() }
    return maxWidth >= (textWidth + 64.dp) * count + gap * (count - 1)
}

@Composable
internal fun Destinations() {
    val tabs =
        listOf(
                "Home" to R.drawable.house,
                "Library" to R.drawable.books,
                "Collections" to R.drawable.shelves,
            )
            .take(if (app.offline) 2 else 3)
    DestinationRow(tabs, app.browser.tab) { app.browser.select(it) }
}

@Composable
private fun DestinationRow(
    tabs: List<Pair<String, Int>>,
    selected: String,
    select: (String) -> Unit,
) {
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val labels = fitsLabels(tabs.map { it.first })
        Row(Modifier.fillMaxWidth().selectableGroup(), verticalAlignment = Alignment.CenterVertically) {
            tabs.forEach { (title, icon) ->
                Destination(title, icon, labels, title == selected) { select(title) }
            }
        }
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
private fun RowScope.Destination(
    title: String,
    icon: Int,
    labels: Boolean,
    selected: Boolean,
    select: () -> Unit,
) {
    val tint = if (selected) colors.primary else colors.onSurface.copy(alpha = .72f)
    Box(Modifier.weight(1f)) {
        TooltipBox(
            positionProvider =
                TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Above),
            tooltip = { PlainTooltip { Text(title) } },
            state = rememberTooltipState(),
        ) {
            Box(
                Modifier.fillMaxWidth()
                    .heightIn(min = 56.dp)
                    .selectable(selected, role = Role.Tab, onClick = select),
                contentAlignment = Alignment.Center,
            ) {
                Row(
                    Modifier.widthIn(min = 60.dp)
                        .background(
                            if (selected) colors.primary.copy(alpha = .10f) else Color.Transparent,
                            CircleShape,
                        )
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
                ) {
                    Icon(painterResource(icon), if (labels) null else title, tint = tint)
                    if (labels)
                        Text(
                            title,
                            color = tint,
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                            maxLines = 1,
                        )
                }
            }
        }
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
private fun ActivityAction() {
    if (app.offline) return
    val open = {
        if (!app.offline && app.route == "home" && app.browser.stack.isEmpty())
            app.browser.push(Section("Activity"))
    }
    val roomy = with(androidx.compose.ui.platform.LocalDensity.current) {
        androidx.compose.ui.platform.LocalWindowInfo.current.containerSize.width.toDp() >=
            640.dp * fontScale.coerceAtLeast(1f)
    }
    if (roomy) {
        TextButton(open) {
            Icon(painterResource(R.drawable.activity), null)
            Spacer(Modifier.width(8.dp))
            Text("Activity")
        }
    } else {
        TooltipBox(
            positionProvider =
                TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Below),
            tooltip = { PlainTooltip { Text("Activity") } },
            state = rememberTooltipState(),
        ) {
            IconButton(open) { Icon(painterResource(R.drawable.activity), "Activity") }
        }
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
private fun Masthead() {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Image(
            painterResource(R.drawable.pagehound),
            null,
            Modifier.size(38.dp).clip(RoundedCornerShape(9.dp)),
        )
        Spacer(Modifier.width(10.dp))
        BoxWithConstraints(Modifier.weight(1f)) {
            val scale = androidx.compose.ui.platform.LocalDensity.current.fontScale
            val size = minOf(26, (maxWidth.value / (5.25f * scale)).toInt())
            if (size >= 17)
                Text("Pagehound", fontFamily = display, fontSize = size.sp, maxLines = 1)
        }
        if (app.offline) Hint("Offline")
        else {
            ActivityAction()
            IconButton({ app.refresh() }, enabled = !app.busy) {
                Icon(Icons.Default.Refresh, "Refresh library")
            }
        }
        app.client
            ?.serverToolsTitle()
            ?.takeIf { it.isNotEmpty() }
            ?.let { label ->
                TooltipBox(
                    positionProvider =
                        TooltipDefaults.rememberTooltipPositionProvider(
                            TooltipAnchorPosition.Below
                        ),
                    tooltip = { PlainTooltip { Text(label) } },
                    state = rememberTooltipState(),
                ) {
                    IconButton({ app.route = "administration" }) {
                        Icon(painterResource(R.drawable.server_tools), label)
                    }
                }
            }
        IconButton({ app.route = "account" }) { Icon(Icons.Default.AccountCircle, "Account") }
    }
}

private val categories = listOf(
    "Books" to R.drawable.volume,
    "Authors" to R.drawable.author,
    "Series" to R.drawable.series,
    "Genres" to R.drawable.genre,
)

@Composable
private fun LibraryHeader(nav: BrowseState, p: Section) {
    var menu by remember { mutableStateOf(false) }
    val choose: (String) -> Unit = { name ->
        menu = false
        if (name != p.kind) nav.pages["Library"] = Section(name)
    }
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val wide = maxWidth >= 600.dp
        Row(verticalAlignment = Alignment.CenterVertically) {
            BoxWithConstraints(Modifier.weight(1f)) {
                if (wide && fitsLabels(categories.map { it.first })) {
                    DestinationRow(categories, p.kind, choose)
                } else {
                    Row(
                        Modifier.clickable { menu = true }.heightIn(min = 48.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(painterResource(categories.first { it.first == p.kind }.second), null)
                        Text(p.kind, Modifier.weight(1f, fill = false), fontSize = 26.sp, fontFamily = display)
                        Icon(Icons.Default.KeyboardArrowDown, "Choose category")
                    }
                    DropdownMenu(menu, { menu = false }) {
                        categories.forEach { (name, icon) ->
                            DropdownMenuItem(
                                text = { Text(name) },
                                leadingIcon = { Icon(painterResource(icon), null) },
                                trailingIcon = {
                                    if (name == p.kind) Icon(Icons.Default.Check, null)
                                },
                                modifier = Modifier.semantics { selected = name == p.kind },
                                onClick = { choose(name) },
                            )
                        }
                    }
                }
            }
            if (app.offline) Hint("Offline") else ActivityAction()
            IconButton({ app.route = "account" }) { Icon(Icons.Default.AccountCircle, "Account") }
        }
    }
}

@Composable
private fun LibrarySearch(nav: BrowseState, p: Section, filter: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val filtered = (p.format + p.status + p.order + p.branch).isNotEmpty()
    val fill = colors.onSurface.copy(alpha = .06f)
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        TextField(
            value = p.query,
            onValueChange = { p.query = it },
            modifier = Modifier.weight(1f),
            placeholder = { Text("Search " + p.kind.lowercase()) },
            singleLine = true,
            leadingIcon = { Icon(Icons.Default.Search, null) },
            trailingIcon = if (p.query.isEmpty()) null else {
                { IconButton({ p.query = "" }) { Icon(Icons.Default.Clear, "Clear search") } }
            },
            shape = RoundedCornerShape(14.dp),
            colors = TextFieldDefaults.colors(
                focusedContainerColor = fill, unfocusedContainerColor = fill,
                focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
            ),
        )
        Box {
            IconButton(
                { menu = true },
                Modifier.semantics { if (filtered) stateDescription = "Filtered" },
            ) {
                Icon(
                    Icons.Default.MoreVert, "View options",
                    if (filtered) Modifier.background(colors.primary, CircleShape).padding(3.dp) else Modifier,
                    tint = if (filtered) colors.surface else colors.onSurface,
                )
            }
            DropdownMenu(menu, { menu = false }) {
                DropdownMenuItem({ Text("Filter library") }, {
                    menu = false
                    filter()
                })
                if (filtered) DropdownMenuItem({ Text("Clear filters") }, {
                    menu = false
                    p.clearFilters()
                })
                DropdownMenuItem({ Text(if (nav.list) "Show covers" else "Show list") }, {
                    menu = false
                    nav.list = !nav.list
                })
                if (!app.offline) {
                    DropdownMenuItem({ Text("Refresh library") }, {
                        menu = false
                        app.refresh()
                    }, enabled = !app.busy)
                    app.client?.serverToolsTitle()?.takeIf { it.isNotEmpty() }?.let { label ->
                        DropdownMenuItem({ Text(label) }, {
                            menu = false
                            app.route = "administration"
                        }, trailingIcon = { Icon(painterResource(R.drawable.server_tools), null) })
                    }
                }
            }
        }
    }
}

@Composable
internal fun Portrait(id: String, name: String, modifier: Modifier) {
    val c = app.client ?: return
    val bitmap by
        produceState<ImageBitmap?>(null, id, c, app.artRevision) {
            value =
                withContext(Dispatchers.IO) {
                    runCatching {
                            val data = c.portrait(id)
                            val op = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                            BitmapFactory.decodeByteArray(data, 0, data.size, op)
                            op.inSampleSize =
                                (maxOf(op.outHeight, op.outWidth) / 430).coerceAtLeast(1)
                            op.inJustDecodeBounds = false
                            BitmapFactory.decodeByteArray(data, 0, data.size, op)?.asImageBitmap()
                        }
                        .getOrNull()
                }
        }
    Box(
        modifier.aspectRatio(1f).clip(CircleShape).background(colors.surfaceVariant),
        contentAlignment = Alignment.Center,
    ) {
        bitmap?.let { Image(it, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) }
            ?: Heading(name.split(" ").take(2).joinToString("") { it.take(1) }, 24)
    }
}

@Composable
private fun GroupArt(s: Shelf, row: JSONObject, author: Boolean, modifier: Modifier) {
    val covers = row.strings("Covers").mapNotNull { s.books[it] }.take(3)
    BoxWithConstraints(modifier.aspectRatio(1.2f), contentAlignment = Alignment.Center) {
        if (author) Portrait(row.getString("ID"), row.getString("Name"), Modifier.fillMaxHeight())
        else if (covers.isEmpty())
            Icon(Icons.Default.Add, "Empty collection", Modifier.size(42.dp), tint = colors.primary)
        else
            covers.indices.reversed().forEach { n ->
                val book = covers[n]
                val side =
                    when {
                        covers.size == 2 -> if (n == 0) -1f else 1f
                        n == 0 -> 0f
                        n == 1 -> -1f
                        else -> 1f
                    }
                val shift = if (covers.size == 2) .11f else .18f
                val inset = if (book.audio) .03f else 0f
                Cover(
                    book,
                    Modifier.width(maxWidth * if (book.audio) .55f else .46f)
                        .offset(x = maxWidth * side * (shift - inset))
                        .rotate(side * 8)
                        .shadow(maxWidth * .012f, RoundedCornerShape(4.dp)),
                )
            }
    }
}

@Composable
private fun TextPair(name: String, info: String, centered: Boolean = false) {
    val textWidth = if (centered) Modifier.fillMaxWidth() else Modifier
    val align = if (centered) TextAlign.Center else TextAlign.Start
    Text(
        name,
        modifier = textWidth,
        textAlign = align,
        fontFamily = display,
        fontSize = 19.sp,
        lineHeight = 23.sp,
        maxLines = 2,
        overflow = TextOverflow.Ellipsis,
    )
    if (info.isNotEmpty())
        Text(
            info,
            modifier = textWidth,
            textAlign = align,
            fontSize = 14.sp,
            lineHeight = 18.sp,
            color = colors.onSurface.copy(alpha = .72f),
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
}

@Composable
private fun Tile(s: Shelf, p: Section, row: JSONObject, list: Boolean) {
    val directory = p.group.isEmpty() && p.kind != "Books"
    val id = row.getString("ID")
    val book = if (directory) null else s.books[id] ?: return
    val total = row.optInt("Count")
    val number = row.optString("Number")
    val title = (if (number.isBlank()) "" else "$number. ") + row.getString("Name")
    val info =
        book?.author
            ?: ((if (row.optBoolean("Shared")) "Shared, " else "") +
                "$total " +
                if (total == 1) "book" else "books")
    val content: @Composable () -> Unit = {
        TextPair(title, info, centered = directory && !list)
        if (book != null) {
            val status = row.optString("Status")
            val caption =
                when {
                    status == "Finished" -> status
                    status == "In progress" -> (s.books[row.optString("RecentID")] ?: book).location
                    book.pair.isNotEmpty() && s.download -> "Read and listen"
                    list -> if (book.audio) "Audiobook" else "Ebook"
                    else -> ""
                }
            if (caption.isNotEmpty()) Text(caption, fontSize = 13.sp, color = colors.primary)
        }
    }
    val base =
        Modifier.fillMaxWidth().clickable {
            if (book != null) app.open(book)
            else
                app.browser.push(
                    Section(p.kind, id, title).also {
                        it.query = p.query
                        it.format = p.format
                        it.status = p.status
                        it.branch = p.branch
                    }
                )
        }
    if (list)
        Row(
            base,
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            if (book != null) Cover(book, Modifier.width(60.dp))
            else GroupArt(s, row, p.kind == "Authors", Modifier.width(78.dp))
            Column(Modifier.weight(1f)) { content() }
            Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null)
        }
    else
        Column(base, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (book != null)
                Box(
                    Modifier.fillMaxWidth().aspectRatio(2f / 3f),
                    contentAlignment = Alignment.Center,
                ) {
                    Cover(book, Modifier.fillMaxWidth())
                }
            else GroupArt(s, row, p.kind == "Authors", Modifier.fillMaxWidth())
            content()
        }
}

@Composable
private fun Lead(s: Shelf, b: Book, row: JSONObject, wide: Boolean) {
    // The action row moves into the cover row when the window becomes wide.
    val choosing = remember(b.id, b.pair) { mutableStateOf(false) }
    val a = s.audio(b)
    val listening = a != null && (row.optString("RecentID") == a.id || !s.download || b.audio)
    val words: @Composable () -> Unit = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Heading(b.title, if (wide) 36 else 25)
            Hint(b.author)
            if (a != null && row.optString("RecentID") == a.id) {
                a.chapter(a.seconds)?.takeIf { it != a.title }?.let { Hint(it) }
                Wave((a.seconds / a.duration).coerceIn(0.0, 1.0))
                Hint(time(a.duration - a.seconds) + " left")
            } else
                Hint(
                    "Section " +
                        ((s.books[row.optString("RecentID")] ?: b).place.optInt("Spine") + 1)
                )
            if (wide) BookButtons(s, b, listening, choosing)
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        val open = Modifier.fillMaxWidth().clickable { app.open(b) }
        if (androidx.compose.ui.platform.LocalDensity.current.fontScale > 1.35f && !wide)
            Column(open, verticalArrangement = Arrangement.spacedBy(16.dp)) {
                Cover(b, Modifier.width(142.dp))
                words()
            }
        else
            Row(
                open,
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(20.dp),
            ) {
                Cover(b, Modifier.width(if (wide) 184.dp else 120.dp))
                Box(Modifier.weight(1f)) { words() }
            }
        if (!wide) BookButtons(s, b, listening, choosing)
    }
}

@Composable
private fun Filters(s: Shelf, p: Section, directory: Boolean, close: () -> Unit) {
    AlertDialog(
        onDismissRequest = close,
        title = { Heading("Filter library") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                @Composable
                fun options(
                    title: String,
                    choices: List<Pair<String, String>>,
                    value: String,
                    set: (String) -> Unit,
                ) {
                    Text(title, style = MaterialTheme.typography.titleMedium)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        choices.forEach { (id, label) ->
                            FilterChip(value == id, { set(id) }, { Text(label) })
                        }
                    }
                }
                options(
                    "Format",
                    listOf(
                        "" to "All",
                        "epub" to "Ebooks",
                        "audio" to "Audiobooks",
                        "both" to "Read and listen",
                    ),
                    p.format,
                ) {
                    p.format = it
                }
                options(
                    "Progress",
                    listOf(
                        "" to "Any",
                        "current" to "In progress",
                        "new" to "Not started",
                        "finished" to "Finished",
                    ),
                    p.status,
                ) {
                    p.status = it
                }
                if (!directory)
                    options(
                        "Sort by",
                        listOf(
                            "" to "Default",
                            "title" to "Title",
                            "author" to "Author",
                            "recent" to "Last opened",
                            "added" to "Date added",
                        ),
                        p.order,
                    ) {
                        p.order = it
                    }
                val libs = s.data.list("Libraries")
                if (libs.size > 1)
                    options(
                        "Library",
                        listOf("" to "All libraries") +
                            libs.map { it.getString("ID") to it.getString("Name") },
                        p.branch,
                    ) {
                        p.branch = it
                    }
            }
        },
        confirmButton = { Action("Done", true, close) },
        dismissButton = {
            Action("Clear filters") {
                p.clearFilters()
                close()
            }
        },
    )
}

@Composable
private fun Profile(s: Shelf, p: Section) {
    val c = app.client ?: return
    val bio by
        produceState("", c, p.group) {
            value =
                withContext(Dispatchers.IO) {
                    runCatching { c.biography(p.group) }.getOrDefault("")
                }
        }
    Row(
        horizontalArrangement = Arrangement.spacedBy(16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Portrait(p.group, p.title, Modifier.width(98.dp))
        Column(Modifier.weight(1f)) {
            if (bio.isNotBlank()) Text(bio, fontFamily = reading)
            if (
                s.data.optBoolean("NativeManage") &&
                    s.data.optBoolean("Metadata") &&
                    !p.group.startsWith("name:")
            )
                Action("Change portrait") { app.tools("/portraits/" + p.group) }
        }
    }
}

@Composable
internal fun Browser(s: Shelf) {
    val nav = app.browser
    val p = nav.page
    val c = app.client ?: return
    val home = nav.tab == "Home" && nav.stack.isEmpty()
    val directory = p.group == "" && p.kind != "Books"
    val wide =
        with(androidx.compose.ui.platform.LocalDensity.current) {
            androidx.compose.ui.platform.LocalWindowInfo.current.containerSize.width.toDp() >=
                700.dp
        }
    if (p.kind == "Activity") {
        Column(pad.widthIn(max = 1080.dp)) { Jobs(s, p) }
        return
    }
    val library = nav.tab == "Library" && nav.stack.isEmpty()
    var filter by remember(p) { mutableStateOf(false) }
    if (filter) Filters(s, p, directory) { filter = false }
    val query = p.query
    val showHome = home && query.isBlank()
    val list = nav.list && !showHome
    val format = p.format
    val status = p.status
    val order = p.order
    val branch = p.branch
    // A new section must load its own rows before the grid can measure
    // the saved scroll position. Keep existing rows during search or autosave.
    val content =
        key(p) {
            produceState<Pair<List<JSONObject>, List<JSONObject>>?>(
                    null,
                    s,
                    p,
                    query,
                    format,
                    status,
                    order,
                    branch,
                    showHome,
                ) {
                    value =
                        withContext(Dispatchers.Default) {
                            if (showHome) {
                                val active =
                                    JSONArray(
                                            c.browse("Books", "", "", "", "current", "recent", "")
                                        )
                                        .objects()
                                val newest =
                                    JSONArray(
                                            c.browse(
                                                "Books",
                                                "",
                                                "",
                                                "",
                                                if (active.isEmpty()) "" else "new",
                                                "added",
                                                "",
                                            )
                                        )
                                        .objects()
                                active to newest
                            } else
                                emptyList<JSONObject>() to
                                    JSONArray(
                                            c.browse(
                                                p.kind,
                                                p.group,
                                                query,
                                                format,
                                                status,
                                                order,
                                                branch,
                                            )
                                        )
                                        .objects()
                        }
                }
                .value
        }
    if (content == null) {
        CircularProgressIndicator()
        return
    }
    val (active, rows) = content
    val newest = if (showHome) rows.take(8) else emptyList()
    val data = if (showHome) newest else rows
    LaunchedEffect(p, query, p.format, p.status, p.order, p.branch) {
        val current = listOf(query, p.format, p.status, p.order, p.branch)
        if (p.lastFilters != null && p.lastFilters != current) p.scroll.scrollToItem(0)
        p.lastFilters = current
    }
    LazyVerticalGrid(
        if (list) GridCells.Fixed(1) else GridCells.Adaptive(if (wide) 154.dp else 135.dp),
        p.scroll.let { Modifier.widthIn(max = 1120.dp) },
        state = p.scroll,
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(18.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        fun full(body: @Composable () -> Unit) {
            item(span = { GridItemSpan(maxLineSpan) }) { body() }
        }
        full {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (library) LibraryHeader(nav, p)
                else if (nav.stack.isEmpty()) Masthead()
                else
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        IconButton({ nav.back() }) {
                            Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back")
                        }
                        Heading(p.title)
                    }
                if (p.kind == "Authors" && p.group != "") Profile(s, p)
                if (p.kind == "Collections") CollectionControls(s, p)
                if (library) LibrarySearch(nav, p) { filter = true }
                else Row(verticalAlignment = Alignment.CenterVertically) {
                    OutlinedTextField(
                        query,
                        { p.query = it },
                        Modifier.weight(1f),
                        label = {
                            Text(
                                if (home) "Search your library"
                                else
                                    "Search " + (if (p.group == "") p.kind.lowercase() else "books")
                            )
                        },
                        singleLine = true,
                        shape = RoundedCornerShape(14.dp),
                        leadingIcon = { Icon(Icons.Default.Search, null) },
                        trailingIcon =
                            if (query != "") {
                                {
                                    IconButton({ p.query = "" }) {
                                        Icon(Icons.Default.Clear, "Clear search")
                                    }
                                }
                            } else null,
                    )
                    if (!showHome) {
                        Action(
                            if (p.format + p.status + p.branch + p.order == "") "Filter"
                            else "Filtered"
                        ) {
                            filter = true
                        }
                        IconButton({ nav.list = !nav.list }) {
                            if (list) Icon(painterResource(R.drawable.covers), "Show covers")
                            else Icon(Icons.AutoMirrored.Filled.List, "Show list")
                        }
                    }
                }
                if (!showHome && (query + p.format + p.status + p.branch + p.order).isNotBlank())
                    Hint(
                        "${data.size} " +
                            (if (directory)
                                p.kind.lowercase().let {
                                    if (data.size == 1 && it != "series") it.dropLast(1) else it
                                }
                            else if (data.size == 1) "book" else "books")
                    )
                if (app.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        }
        if (showHome) {
            active.firstOrNull()?.let { r ->
                s.books[r.getString("ID")]?.let { b -> full { Lead(s, b, r, wide) } }
            }
            if (active.size > 1) {
                full {
                    ShelfHeading("In progress") {
                        nav.push(
                            Section(
                                title = "In progress",
                                initialState = "current",
                                initialSort = "recent",
                            )
                        )
                    }
                }
                full {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                        items(minOf(8, active.size - 1)) { i ->
                            val r = active[i + 1]
                            val b = s.books[r.getString("ID")] ?: return@items
                            Row(
                                Modifier.width(232.dp).clickable { app.open(b) },
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Cover(b, Modifier.width(64.dp))
                                Column {
                                    TextPair(b.title, b.author)
                                    val edition = s.books[r.optString("RecentID")] ?: b
                                    Hint(
                                        if (edition.audio)
                                            time(edition.duration - edition.seconds) + " left"
                                        else "Section " + (edition.place.optInt("Spine") + 1)
                                    )
                                }
                            }
                        }
                    }
                }
            }
            if (newest.isNotEmpty())
                full {
                    ShelfHeading("Recently added") {
                        nav.push(Section(title = "Recently added", initialSort = "added"))
                    }
                }
        }
        if (data.isEmpty() && (!showHome || active.isEmpty()))
            full {
                Column {
                    val filtered = (query + p.status + p.format + p.order + p.branch).isNotBlank()
                    Text(
                        when {
                            filtered -> "No matches."
                            p.kind == "Collections" && p.group.isNotEmpty() ->
                                "No books in this collection."
                            p.kind == "Collections" -> "No collections yet."
                            s.books.isEmpty() -> "No books yet."
                            else -> "No " + p.kind.lowercase() + " yet."
                        }
                    )
                    if (filtered) Action("Clear filters") { p.clear() }
                }
            }
        items(data, key = { it.getString("ID") }) { Tile(s, p, it, list) }
    }
}

@Composable
private fun ShelfHeading(title: String, all: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Heading(title, 24)
        Spacer(Modifier.weight(1f))
        Action("See all", onClick = all)
    }
}
