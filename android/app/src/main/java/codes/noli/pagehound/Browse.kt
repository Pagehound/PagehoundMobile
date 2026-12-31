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
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import android.text.format.DateUtils
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.clearAndSetSemantics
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

internal fun CatalogScope.resultCount(count: Int, kind: String, libraries: List<JSONObject>): String {
    val plural = kind.lowercase()
    val noun = if (count == 1 && kind != "Series") plural.dropLast(1) else plural
    if (branch.isNotEmpty()) {
        val name = libraries.find { it.optString("ID") == branch }?.optString("Name")
        if (!name.isNullOrBlank()) return "$count $noun in $name"
    }
    return when (audience) {
        "private" -> if (kind == "Books") "$count private $noun" else "$count $noun in Private"
        "shared" -> if (kind == "Books") "$count shared $noun" else "$count $noun in Shared"
        else -> "$count $noun"
    }
}

internal class Section(
    val kind: String = "Books",
    val group: String = "",
    title: String = "",
    val continuing: Boolean = false,
    initialSort: String = "",
) {
    var title by mutableStateOf(title)
    var lastFilters: List<String>? = null
    var fromBook: String? = null
    var fromPlayer = false
    var query by mutableStateOf("")
    var format by mutableStateOf("")
    var status by mutableStateOf("")
    var order by mutableStateOf(initialSort)
    val scroll = LazyGridState()
    val jobScroll by lazy { androidx.compose.foundation.lazy.LazyListState() }
    val hasFilters
        get() = format.isNotEmpty() || status.isNotEmpty()

    fun clearFilters() {
        format = ""
        status = ""
    }
}

internal class BrowseState {
    private val scopes = mutableStateMapOf<String, CatalogScope>()
    var filter: CatalogScope
        get() = scopes[tab] ?: CatalogScope()
        set(value) { scopes[tab] = value }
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
        if (value == "Home") {
            filter = CatalogScope()
            pages["Home"] = Section()
        }
    }

    fun push(p: Section) {
        if (app.route == "book") p.fromBook = app.selected
        p.fromPlayer = app.route == "player"
        stack.add(p)
        app.route = "home"
    }

    // The player can be opened from Activity and lead back to it.
    fun openActivity() {
        val open = stack.lastOrNull()?.takeIf { it.kind == "Activity" } ?: return push(Section("Activity"))
        open.fromPlayer = true
        app.route = "home"
    }

    // A library can be gone after a reconnection. Keep everything else.
    fun keepFilters(s: Shelf) {
        val libraries = s.data.list("Libraries").map { it.optString("ID") }
        scopes.filterValues { it.branch.isNotEmpty() && it.branch !in libraries }.keys.forEach { scopes.remove(it) }
    }

    fun back() {
        if (stack.isEmpty()) return
        val left = stack.removeAt(stack.lastIndex)
        // Playback can have ended meanwhile.
        if (left.fromPlayer && app.shelf?.books?.containsKey(app.current) == true) app.route = "player"
        else left.fromBook?.let { id -> app.shelf?.books?.get(id)?.let { app.open(it) } }
    }
}

// Reserve enough room for each actual label, including the selected font
// weight. Divide spare space between them, or fall back to equal icon cells.
@Composable
internal fun BoxWithConstraintsScope.labelWidths(
    titles: List<String>,
    gap: Dp = 0.dp,
    modes: Boolean = false,
): List<Dp>? {
    if (titles.isEmpty()) return null
    val density = LocalDensity.current
    val style = MaterialTheme.typography.labelLarge.copy(fontWeight = FontWeight.SemiBold)
    val measurer = rememberTextMeasurer()
    val widths = titles.map { label ->
        val text = measurer.measure(label, style, maxLines = 1, softWrap = false)
        val icon = if (modes) (if (label == "Read Along") 32.dp else 28.dp) else 24.dp
        with(density) { text.size.width.toDp() } + icon + 8.dp + (if (modes) 16.dp else 24.dp)
    }
    val spare = maxWidth - widths.reduce { a, b -> a + b } - gap * (titles.size - 1)
    return if (spare < 0.dp) null else widths.map { it + spare / titles.size }
}

@Composable
internal fun Destinations() {
    val tabs =
        listOf(
                "Home" to R.drawable.house,
                "Library" to R.drawable.books,
                "Collections" to R.drawable.shelves,
            )
            .take(if (app.offline && app.savedAt == 0L) 2 else 3)
    DestinationRow(tabs, app.browser.tab) { app.browser.select(it) }
}

@Composable
private fun DestinationRow(
    tabs: List<Pair<String, Int>>,
    selected: String,
    select: (String) -> Unit,
) {
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val widths = labelWidths(tabs.map { it.first })
        Row(Modifier.fillMaxWidth().selectableGroup(), verticalAlignment = Alignment.CenterVertically) {
            tabs.forEachIndexed { i, (title, icon) ->
                Destination(title, icon, widths?.get(i), title == selected) { select(title) }
            }
        }
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
private fun RowScope.Destination(
    title: String,
    icon: Int,
    width: Dp?,
    selected: Boolean,
    select: () -> Unit,
) {
    val tint = if (selected) colors.primary else colors.onSurface.copy(alpha = .72f)
    val labels = width != null
    Box(Modifier.weight(width?.value ?: 1f)) {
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
private fun More(nav: BrowseState, layout: Boolean = true, collectionAction: ((String) -> Unit)? = null) {
    if (app.offline && !layout) return
    var menu by remember { mutableStateOf(false) }
    Box {
        IconButton({ menu = true }) {
            Icon(Icons.Default.MoreVert, if (collectionAction == null) "More" else "Collection options")
        }
        DropdownMenu(menu, { menu = false }) {
            if (collectionAction != null) MenuAction("Rename", R.drawable.edit) {
                menu = false
                collectionAction("rename")
            }
            if (layout) MenuAction(
                if (nav.list) "Show covers" else "Show list",
                if (nav.list) R.drawable.covers else R.drawable.contents,
            ) {
                menu = false
                nav.list = !nav.list
            }
            if (!app.offline) {
                MenuAction("Refresh library", R.drawable.refresh, enabled = !app.busy) {
                    menu = false
                    app.refresh()
                }
                app.client?.serverToolsTitle()?.takeIf { it.isNotEmpty() }?.let { label ->
                    MenuAction(label, R.drawable.server_tools) {
                        menu = false
                        app.route = "administration"
                    }
                }
            }
            if (collectionAction != null) {
                HorizontalDivider()
                MenuAction("Delete", R.drawable.trash, destructive = true) {
                    menu = false
                    collectionAction("delete")
                }
            }
        }
    }
}

@Composable
private fun AccountActions(layout: Boolean = true) {
    ActivityAction()
    More(app.browser, layout)
    IconButton({ app.route = "account" }) { Icon(Icons.Default.AccountCircle, "Account") }
}

// Said once, where the reader starts. Nothing on the books repeats it.
@Composable
private fun OfflineLine() {
    if (!app.offline) return
    val context = LocalContext.current
    val text =
        if (app.connecting) "Connecting…"
        else if (app.savedAt == 0L) "Offline. Downloads only."
        else "Offline. Library from ${savedTime(context, app.savedAt)}."
    FlowRow(Modifier.fillMaxWidth(), itemVerticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(Modifier.semantics { liveRegion = LiveRegionMode.Polite }) { Hint(text) }
        EdgeAction(app.reconnectLabel, enabled = !app.connecting && !app.busy) { app.reconnect() }
    }
}

private fun savedTime(context: android.content.Context, seconds: Long): String {
    val at = seconds * 1000
    val day =
        when {
            DateUtils.isToday(at) -> "today"
            DateUtils.isToday(at + DateUtils.DAY_IN_MILLIS) -> "yesterday"
            else -> DateUtils.formatDateTime(context, at, DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_ABBREV_MONTH)
        }
    return day + ", " + android.text.format.DateFormat.getTimeFormat(context).format(java.util.Date(at))
}

@Composable
private fun Masthead(layout: Boolean) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Image(
            painterResource(R.drawable.pagehound),
            null,
            Modifier.size(38.dp).clip(RoundedCornerShape(9.dp)),
        )
        Spacer(Modifier.width(10.dp))
        BoxWithConstraints(Modifier.weight(1f)) {
            val scale = LocalDensity.current.fontScale
            val size = minOf(26, (maxWidth.value / (5.25f * scale)).toInt())
            if (size >= 17)
                Text("Pagehound", fontFamily = display, fontSize = size.sp, maxLines = 1)
        }
        AccountActions(layout)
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
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        BoxWithConstraints(Modifier.weight(1f)) {
            if (labelWidths(categories.map { it.first }) != null) {
                DestinationRow(categories, p.kind, choose)
            } else {
                val roomy = maxWidth >= 184.dp * LocalDensity.current.fontScale
                Row(
                    Modifier.clickable(role = Role.Button) { menu = true }.heightIn(min = 48.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (roomy) Icon(painterResource(categories.first { it.first == p.kind }.second), null)
                    Text(p.kind, Modifier.weight(1f, fill = false), fontSize = if (roomy) 26.sp else 20.sp,
                        fontFamily = display)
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
        AccountActions()
    }
}

@Composable
private fun LibrarySearch(nav: BrowseState, p: Section, filter: () -> Unit) {
    val filtered = p.hasFilters || nav.filter.filtered
    val fill = colors.onSurface.copy(alpha = .06f)
    val shelf = app.shelf
    val upload = !app.offline && shelf != null && shelf.data.optBoolean("Upload") &&
        shelf.choices.canUpload(nav.filter)
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val roomy = maxWidth >= 520.dp * LocalDensity.current.fontScale.coerceAtLeast(1f)
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            TextField(
                value = p.query,
                onValueChange = { p.query = it },
                modifier = Modifier.weight(1f),
                label = { Text("Search") },
                singleLine = true,
                leadingIcon = if (roomy) ({ Icon(Icons.Default.Search, null) }) else null,
                trailingIcon = if (p.query.isEmpty()) null else {
                    { IconButton({ p.query = "" }) { Icon(Icons.Default.Clear, "Clear search") } }
                },
                shape = RoundedCornerShape(14.dp),
                colors = TextFieldDefaults.colors(
                    focusedContainerColor = fill, unfocusedContainerColor = fill,
                    focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
                ),
            )
            Spacer(Modifier.width(8.dp))
            val state = Modifier.semantics { if (filtered) stateDescription = "Filtered" }
                .then(if (filtered) Modifier.background(colors.secondaryContainer, RoundedCornerShape(24.dp)) else Modifier)
            if (roomy)
                TextButton(filter, state) {
                    Icon(painterResource(R.drawable.filters), null)
                    Spacer(Modifier.width(8.dp))
                    Text("Filters")
                }
            else IconButton(filter, state) {
                Icon(painterResource(R.drawable.filters), "Filters",
                    tint = if (filtered) colors.primary else colors.onSurface)
            }
            if (upload) {
                val enabled = !app.busy && !app.blocked && app.pendingChoice.isEmpty()
                val open = { app.tools("/upload") }
                if (roomy) TextButton(open, enabled = enabled) {
                    Icon(painterResource(R.drawable.upload), null)
                    Spacer(Modifier.width(8.dp))
                    Text("Upload book")
                }
                else IconButton(open, enabled = enabled) { Icon(painterResource(R.drawable.upload), "Upload book") }
            }
        }
    }
}

@Composable
internal fun Portrait(id: String, name: String, modifier: Modifier) {
    val c = app.client ?: return
    val bitmap by key(id, app.clientEpoch, app.browser.filter, app.artRevision) {
        produceState<ImageBitmap?>(null) {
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

internal class BookFormats(tile: JSONObject) {
    val ebook = tile.optBoolean("HasEbook")
    val audio = tile.optBoolean("HasAudio")
    val label = when {
        ebook && audio -> "Ebook and audiobook"
        ebook -> "Ebook"
        audio -> "Audiobook"
        else -> ""
    }
}

private fun Modifier.bookFormats(formats: BookFormats?): Modifier =
    if (formats == null || formats.label.isEmpty()) this
    else semantics { stateDescription = formats.label }

// A card already has a title, even while its cover uses fallback lettering.
@Composable
private fun CardCover(book: Book, modifier: Modifier) {
    Cover(book, modifier.clearAndSetSemantics {})
}

@Composable
internal fun BookByline(formats: BookFormats, text: String) {
    val tint = colors.onSurface.copy(alpha = .72f)
    val density = LocalDensity.current
    val stacked = density.fontScale > 1.35f
    val size = with(density) { 16.sp.toDp().coerceAtMost(24.dp) }
    val marks: @Composable () -> Unit = {
        Row(
            Modifier.height(if (stacked) size else with(density) { 18.sp.toDp() }),
            horizontalArrangement = Arrangement.spacedBy(4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (formats.ebook) Icon(painterResource(R.drawable.read_book), null, Modifier.size(size), tint)
            if (formats.audio) Icon(painterResource(R.drawable.headphones), null, Modifier.size(size), tint)
        }
    }
    val byline: @Composable () -> Unit = {
        if (text.isNotBlank())
            Text(text, fontSize = 14.sp, lineHeight = 18.sp, color = tint,
                maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
    if (formats.label.isEmpty()) byline()
    else if (stacked)
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            marks()
            byline()
        }
    else
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            marks()
            byline()
        }
}

@Composable
private fun TextPair(name: String, info: String, centered: Boolean = false, formats: BookFormats? = null) {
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
    if (formats != null) BookByline(formats, info)
    else if (info.isNotEmpty())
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
    val formats = if (directory) null else BookFormats(row)
    val total = row.optInt("Count")
    val number = row.optString("Number")
    val title = (if (number.isBlank()) "" else "$number. ") + row.getString("Name")
    val info =
        book?.author
            ?: ((if (row.optBoolean("Shared")) "Shared, " else "") +
                "$total " +
                if (total == 1) "book" else "books")
    val content: @Composable () -> Unit = {
        TextPair(title, info, centered = directory && !list, formats = formats)
        if (book != null) {
            val status = row.optString("Status")
            val caption =
                when {
                    p.continuing -> (s.books[row.optString("RecentID")] ?: book).location
                    status == "Finished" -> status
                    status == "In progress" -> s.books[row.optString("RecentID")]?.location ?: status
                    else -> ""
                }
            if (caption.isNotEmpty()) Text(caption, fontSize = 13.sp, color = colors.primary)
        }
    }
    val base =
        Modifier.fillMaxWidth().bookFormats(formats).clickable {
            if (book != null) app.open(book)
            else
                app.browser.push(
                    Section(p.kind, id, title).also {
                        it.query = p.query
                        it.format = p.format
                        it.status = p.status
                    }
                )
        }
    if (list)
        Row(
            base,
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            if (book != null) CardCover(book, Modifier.width(60.dp))
            else GroupArt(s, row, p.kind == "Authors", Modifier.width(78.dp))
            Column(Modifier.weight(1f)) { content() }
            Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null)
        }
    else
        Column(base, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (book != null)
                Box(
                    Modifier.fillMaxWidth().aspectRatio(2f / 3f),
                    contentAlignment = Alignment.BottomCenter,
                ) {
                    CardCover(book, Modifier.fillMaxWidth())
                }
            else GroupArt(s, row, p.kind == "Authors", Modifier.fillMaxWidth())
            content()
        }
}

@Composable
private fun Lead(s: Shelf, b: Book, row: JSONObject, wide: Boolean) {
    // The action row moves into the cover row when the window becomes wide.
    val a = s.audio(b)
    val listening = a != null && (row.optString("RecentID") == a.id || !s.download || b.audio)
    val words: @Composable () -> Unit = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Heading(b.title, if (wide) 36 else 25)
            Hint(b.author)
            if (a != null && row.optString("RecentID") == a.id) {
                a.chapter(a.seconds)?.takeIf { it != a.title }?.let { Hint(it) }
                Wave(a, a.seconds)
                Hint(time(a.duration - a.seconds) + " left")
            } else
                Hint(
                    "Section " +
                        ((s.books[row.optString("RecentID")] ?: b).place.optInt("Spine") + 1)
                )
            if (wide) BookButtons(s, b, listening)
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
        if (!wide) BookButtons(s, b, listening)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Filters(s: Shelf, p: Section, directory: Boolean, close: () -> Unit) {
    val nav = app.browser
    val libraries = s.data.list("Libraries").filterNot { it.optString("Visibility") == "private" }
    ModalBottomSheet(
        onDismissRequest = close,
        containerColor = colors.surface,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        Hold()
        Column(pad.fillMaxWidth().padding(bottom = 16.dp)) {
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState())) {
                Heading("Filters")
                Spacer(Modifier.height(8.dp))
                if (s.hasPrivate || nav.filter.audience.isNotEmpty())
                    ChoiceRow(
                        "Scope", nav.filter.audience,
                        listOf("" to "All books", "shared" to "Shared", "private" to "Private"),
                    ) { nav.filter = CatalogScope(it) }
                if (nav.filter.showLibraries(s.hasPrivate, libraries.size))
                    ChoiceRow(
                        "Library", nav.filter.branch,
                        listOf("" to "All libraries") +
                            libraries.map { it.getString("ID") to it.getString("Name") },
                    ) {
                        val audience = if (it.isNotEmpty() && s.hasPrivate) "shared" else nav.filter.audience
                        nav.filter = CatalogScope(audience, it)
                    }
                ChoiceRow(
                    "Format", p.format,
                    listOf(
                        "" to "All formats", "epub" to "Ebooks", "audio" to "Audiobooks",
                        "both" to "Both formats", "missing_epub" to "Missing ebook",
                        "missing_audio" to "Missing audiobook",
                    ),
                ) { p.format = it }
                if (!p.continuing) ChoiceRow(
                    "Progress", p.status,
                    listOf(
                        "" to "Any progress", "new" to "Not started", "current" to "In progress",
                        "finished" to "Finished",
                    ),
                ) { p.status = it }
                if (!directory) {
                    val customOrder = p.kind == "Series" || p.kind == "Collections"
                    ChoiceRow(
                        "Sort by", if (!customOrder && p.order.isEmpty()) "title" else p.order,
                        (if (customOrder) listOf("" to (if (p.kind == "Series") "Series order" else "Collection order")) else emptyList()) +
                            listOf(
                                "title" to "Title", "author" to "Author",
                                "recent" to "Last opened", "added" to "Date added",
                            ),
                    ) { p.order = it }
                }
            }
            HorizontalDivider()
            FlowRow(
                Modifier.fillMaxWidth().padding(top = 8.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                EdgeAction("Clear filters", enabled = p.hasFilters) { p.clearFilters() }
                Action("Done", true, onClick = close)
            }
        }
    }
}

@Composable
private fun Profile(s: Shelf, p: Section) {
    val c = app.client ?: return
    val bio by
        produceState("", app.clientEpoch, p.group) {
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
                EdgeAction("Change portrait", icon = R.drawable.artwork) { app.tools("/portraits/" + p.group) }
        }
    }
}

@Composable
internal fun Browser(catalog: Shelf) {
    val nav = app.browser
    val scope = nav.filter
    val s = remember(catalog, scope) { catalog.scoped(scope) }
    LaunchedEffect(scope) { app.service?.changed() }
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
        Column(pad.widthIn(max = 1080.dp)) { Jobs(catalog, p) }
        return
    }
    val library = nav.tab == "Library" && nav.stack.isEmpty()
    var dialog by remember(p) { mutableStateOf("") }
    val collection = if (p.kind == "Collections" && p.group.isNotEmpty())
        s.collections.find { it.getString("ID") == p.group } else null
    val editable = collection?.getBoolean("Shared") == false && !app.offline
    if (dialog.isNotEmpty()) CollectionDialog(s, p, dialog) { dialog = it }
    var filter by remember(p) { mutableStateOf(false) }
    if (filter) Filters(catalog, p, directory) { filter = false }
    val query = p.query
    val showHome = home && query.isBlank() && !p.hasFilters && !scope.filtered && p.order.isEmpty()
    val list = nav.list && !showHome
    val format = p.format
    val status = if (p.continuing) "continue" else p.status
    val order = p.order
    val branch = scope.branch
    // A new section must load its own rows before the grid can measure
    // the saved scroll position. Keep existing rows during search or autosave.
    val content =
        key(p, scope) {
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
                                            c.browse("Books", "", "", "", "continue", "recent", "")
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
                                            c.browseScoped(
                                                p.kind,
                                                p.group,
                                                query,
                                                format,
                                                status,
                                                order,
                                                branch,
                                                scope.audience,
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
    LaunchedEffect(p, query, p.format, p.status, p.order, scope) {
        val current = listOf(query, p.format, p.status, p.order, branch, scope.audience)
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
                else if (nav.stack.isEmpty()) Masthead(layout = !showHome)
                else
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        IconButton({ nav.back() }) {
                            Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back")
                        }
                        Box(Modifier.weight(1f)) { Heading(collection?.getString("Name") ?: p.title) }
                        More(nav, collectionAction = if (editable) { action -> dialog = action } else null)
                    }
                if (nav.stack.isEmpty()) OfflineLine()
                if (p.kind == "Authors" && p.group != "" && data.isNotEmpty()) Profile(s, p)
                if (p.kind == "Series" && p.group.isNotEmpty() && !p.group.startsWith("name:") &&
                    !app.offline && s.choices.shared.isNotEmpty() && s.books.values.any { book ->
                        book.canShare && book.raw.list("SeriesList").any { it.optString("ID") == p.group }
                    }) {
                    OutlinedButton({ app.noteUse(); app.sharing(series = p.group) },
                        enabled = !app.busy && app.pendingChoice.isEmpty()) {
                        ActionIcon(R.drawable.share)
                        Text("Share series")
                    }
                }
                if (p.kind == "Collections") {
                    when {
                        p.group.isEmpty() -> FlowRow(
                            Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween,
                            itemVerticalAlignment = Alignment.CenterVertically,
                        ) {
                            Heading("Collections")
                            if (!app.offline) EdgeAction("New collection", icon = R.drawable.add) { dialog = "new" }
                        }
                        editable -> EdgeAction("Add books", icon = R.drawable.add) { dialog = "choose" }
                        collection?.getBoolean("Shared") == true -> Hint("Shared collection")
                    }
                }
                LibrarySearch(nav, p) { filter = true }
                if (!showHome && data.isNotEmpty() && (scope.filtered || query.isNotBlank() || p.hasFilters))
                    Hint(scope.resultCount(data.size, if (directory) p.kind else "Books", s.data.list("Libraries")))
                if (app.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        }
        if (showHome) {
            active.firstOrNull()?.let { r ->
                s.books[r.getString("ID")]?.let { b -> full { Lead(s, b, r, wide) } }
            }
            if (active.size > 1) {
                full {
                    ShelfHeading("Continue") {
                        nav.push(
                            Section(
                                title = "Continue",
                                continuing = true,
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
                            val formats = BookFormats(r)
                            Row(
                                Modifier.width(232.dp).bookFormats(formats)
                                    .clickable { app.open(b) },
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Box(Modifier.size(64.dp, 96.dp), contentAlignment = Alignment.BottomCenter) {
                                    CardCover(b, Modifier.fillMaxWidth())
                                }
                                Column {
                                    TextPair(b.title, b.author, formats = formats)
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
                    Text(
                        when {
                            scope.filtered -> scope.resultCount(0, if (directory) p.kind else "Books", s.data.list("Libraries"))
                            query.isNotBlank() || p.hasFilters -> "No matches."
                            p.kind == "Collections" && p.group.isNotEmpty() ->
                                "No books in this collection."
                            p.kind == "Collections" -> "No collections yet."
                            s.books.isEmpty() -> "No books yet."
                            else -> "No " + p.kind.lowercase() + " yet."
                        }
                    )
                    if (p.hasFilters) EdgeAction("Clear filters") { p.clearFilters() }
                }
            }
        items(data, key = { it.getString("ID") }) { Tile(s, p, it, list) }
    }
}

@Composable
private fun ShelfHeading(title: String, all: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.weight(1f)) { Heading(title, 24) }
        Action("See all", onClick = all)
    }
}
