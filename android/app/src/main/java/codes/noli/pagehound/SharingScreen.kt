package codes.noli.pagehound

import android.graphics.BitmapFactory
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.Alignment
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.semantics.*
import androidx.compose.ui.unit.dp
import codes.noli.pagehound.Library as app
import kotlinx.coroutines.*
import org.json.JSONArray
import org.json.JSONObject

private fun actionName(action: String, name: String) =
    when (action) {
        "share" -> "Share with $name"
        "move_back" -> "Move back to Private"
        "delete_private" -> "Delete from Private"
        "withdraw" -> "Withdraw from $name"
        else -> error("Unknown sharing action")
    }

@Composable
private fun EditionHeading(
    title: String, author: String, audio: Boolean, item: String, decision: String = "",
    catalogBook: Book? = null,
    hasStatus: Boolean = false,
    status: @Composable () -> Unit = {},
) {
    val client = app.client ?: return
    val image by key(client, decision, item) {
        produceState<ImageBitmap?>(null) {
            if (decision.isEmpty()) return@produceState
            value = withContext(Dispatchers.IO) {
                runCatching {
                    val data = client.sharingCover(decision, item)
                    val opts = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                    BitmapFactory.decodeByteArray(data, 0, data.size, opts)
                    opts.inSampleSize = (maxOf(opts.outWidth, opts.outHeight) / 360).coerceAtLeast(1)
                    opts.inJustDecodeBounds = false
                    BitmapFactory.decodeByteArray(data, 0, data.size, opts)?.asImageBitmap()
                }.getOrNull()
            }
        }
    }
    val jacket: @Composable () -> Unit = {
        val size = Modifier.size(96.dp, if (audio) 96.dp else 144.dp).clip(RoundedCornerShape(4.dp))
        val cover = image
        // Before the reader chooses, show their catalog art. Once reviewed,
        // only the embedded jacket approved for that decision can be shown.
        if (decision.isEmpty() && catalogBook != null) {
            Cover(catalogBook, size)
        } else if (cover == null) {
            Box(size.background(colors.primary.copy(alpha = .10f)), contentAlignment = Alignment.Center) {
                Icon(painterResource(if (audio) R.drawable.headphones else R.drawable.read_book),
                    null, Modifier.size(34.dp), tint = colors.primary)
            }
        } else Image(cover, null, size)
    }
    val byline: @Composable () -> Unit = {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Heading(title)
            if (author.isNotBlank()) Text(author)
            Hint(if (audio) "Audiobook" else "Ebook")
            status()
        }
    }
    if (LocalDensity.current.fontScale >= 1.45f) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) { jacket(); byline() }
    } else {
        Row(verticalAlignment = if (hasStatus) Alignment.Top else Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            jacket()
            Box(Modifier.weight(1f)) { byline() }
        }
    }
}

@Composable
internal fun SharingChoices(s: Shelf, book: Book, destructive: Boolean? = null, close: () -> Unit) {
    val client = app.client ?: return
    val options by produceState(book.raw.strings("SharingActions"), client, book) {
        if (book.raw.isNull("SharingActions")) {
            value = withContext(Dispatchers.IO) {
                runCatching {
                    val actions = JSONArray(client.sharingActions(book.id))
                    List(actions.length()) { actions.getString(it) }
                }.getOrDefault(emptyList())
            }
        }
    }
    val format = book.format.lowercase()
    for (action in options) {
        val removes = action == "delete_private" || action == "withdraw"
        if (destructive != null && destructive != removes) continue
        val (label, icon) = when (action) {
            "share" -> if (s.choices.shared.isEmpty()) continue else "Share $format" to R.drawable.share
            "delete_private" -> "Delete from Private" to R.drawable.trash
            "move_back" -> "Move $format back to Private" to R.drawable.lock
            "withdraw" -> "Withdraw from ${s.libraryName(book)}" to R.drawable.withdraw
            else -> continue
        }
        MenuAction(
            label, icon, destructive = removes,
            enabled = !app.busy && !app.blocked && app.pendingChoice.isEmpty(),
            onClick = {
                close()
                app.sharing(item = book.id, action = action, canWithdraw = "withdraw" in options)
            },
        )
    }
}

@Composable
internal fun EditionMenu(s: Shelf, book: Book) {
    var expanded by remember(book.id) { mutableStateOf(false) }
    Box {
        EdgeAction("Sharing and access", icon = R.drawable.share) { expanded = true }
        DropdownMenu(expanded, { expanded = false }) { SharingChoices(s, book) { expanded = false } }
    }
}

internal fun sharingTitle(action: String, library: String?) = when (action) {
    "share" -> "Review sharing"
    "withdraw" -> library?.let { "Withdraw from $it?" } ?: "Review withdrawal"
    "move_back" -> "Move back to Private"
    else -> "Delete from Private"
}

@Composable
internal fun SharingScreen(grant: JSONObject) {
    val client = app.client ?: return
    val s = app.shelf ?: return
    val series = grant.getString("series")
    val itemID = grant.getString("share")
    val book = s.books[itemID]
    val action = grant.getString("action")
    val sharing = action == "share"
    val choices = s.choices.shared
    var library by remember(grant) { mutableStateOf(if (sharing) grant.optString("destination", choices.singleOrNull()?.id.orEmpty()) else "") }
    val selected = if (sharing) choices.find { it.id == library }?.id.orEmpty() else ""
    var attempt by remember(grant) { mutableIntStateOf(0) }
    var review by remember(grant, selected, attempt) { mutableStateOf<JSONObject?>(null) }
    var problem by remember(grant, selected, attempt) {
        mutableStateOf(if (attempt == 0 && selected == grant.optString("destination")) grant.optString("failure") else "")
    }
    val list = rememberLazyListState()

    fun fail(e: Exception) {
        if (app.sharingReview !== grant || app.client !== client) return
        review = null
        if (client.closed()) app.logout("Sign in again to continue.")
        else if (client.accessChanged()) app.checkAccess(client)
        else problem = e.message ?: "Couldn’t confirm this change. Review it again."
    }

    LaunchedEffect(grant, selected, attempt) {
        if (app.busy || problem.isNotEmpty() || sharing && selected.isEmpty()) return@LaunchedEffect
        try {
            val fresh = withContext(Dispatchers.IO) {
                JSONObject(client.previewSharing(action, itemID, series, selected))
            }
            if (app.sharingReview !== grant || app.client !== client || sharing && library != selected) return@LaunchedEffect
            check(fresh.getString("Action") == action && (!sharing || fresh.getString("Library") == selected))
            review = fresh
            list.scrollToItem(0)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            fail(e)
        }
    }

    fun confirm(checked: JSONObject) {
        if (app.busy || app.sharingReview !== grant || review !== checked || !checked.getBoolean("CanConfirm") ||
            sharing && library != checked.getString("Library")) return
        app.noteUse()
        app.confirmSharing(grant, checked.getString("DecisionID"), selected)
    }

    val checked = review
    val picker = sharing && (choices.size != 1 || selected.isEmpty())
    val candidates = remember(s, series, selected, sharing) {
        if (!sharing || series.isBlank() || selected.isNotEmpty()) emptyList()
        else s.books.values.mapNotNull { volume ->
            if (!volume.canShare) return@mapNotNull null
            val entry = volume.raw.list("SeriesList").firstOrNull { it.optString("ID") == series }
                ?: return@mapNotNull null
            volume to (entry.optString("Number").toDoubleOrNull() ?: Double.MAX_VALUE)
        }.sortedBy { it.second }.map { it.first }
    }
    val (ready, skipped) = checked?.list("Editions").orEmpty().partition { it.getString("Status") == "ready" }
    val allowed = checked?.getBoolean("CanConfirm") == true && ready.isNotEmpty()
    LazyColumn(
        pad.widthIn(max = 540.dp).fillMaxWidth(),
        state = list,
        contentPadding = PaddingValues(vertical = 20.dp),
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        if (series.isNotEmpty() && picker) item {
            val name = grant.optString("seriesName")
            if (name.isNotEmpty()) {
                Heading(name)
                Spacer(Modifier.height(16.dp))
            }
            DestinationPicker(choices, selected, "Library", enabled = !app.busy) { library = it }
        }
        if (checked != null) {
            items(ready + skipped, key = { it.getString("Item") }) { ed ->
                val status = ed.getString("Status")
                val existing = s.books[ed.optString("Existing")]?.takeIf {
                    status == "duplicate" && it.library == checked.getString("Library") &&
                        it.audio == (ed.getString("Kind") == "audio")
                }
                val open = if (existing == null) Modifier else Modifier.fillMaxWidth()
                    .clickable(enabled = !app.busy, role = Role.Button) { app.leaveSharing(openID = existing.id) }
                Box(open) {
                    EditionHeading(ed.getString("Title"), ed.getString("Author"),
                        ed.getString("Kind") == "audio", ed.getString("Item"), checked.getString("DecisionID"),
                        hasStatus = status != "ready") {
                        ed.strings("Details").forEach { Hint(it) }
                        when (status) {
                            "missing" -> Text(checked.getString("Name") + " has this edition, but its file is missing.")
                            "duplicate" -> {
                                Text("Already in " + checked.getString("Name"))
                                if (existing != null)
                                    Text(if (existing.private) "Open private edition" else "Open shared edition",
                                        color = colors.primary, style = MaterialTheme.typography.labelLarge)
                            }
                        }
                    }
                }
            }
        } else if (book != null) item {
            EditionHeading(book.title, book.author, book.audio, book.id, catalogBook = book)
        } else items(candidates, key = { it.id }) { volume ->
            EditionHeading(volume.title, volume.author, volume.audio, volume.id, catalogBook = volume)
        }
        if (series.isEmpty() && picker) item {
            DestinationPicker(choices, selected, "Library", enabled = !app.busy) { library = it }
        }
        if (problem.isNotEmpty()) item {
            Text(problem, Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = colors.error)
            if (problem != "A copy is already in Private.") EdgeAction("Review again") { attempt++ }
        } else if (checked != null) {
            if (ready.isNotEmpty() || !sharing) item { Text(checked.getString("Message")) }
        } else if (!sharing || selected.isNotEmpty()) item {
            LinearProgressIndicator(Modifier.fillMaxWidth())
        }
        if (action == "move_back" && grant.optBoolean("canWithdraw") && !allowed &&
            (problem.isNotEmpty() || checked != null)) item {
            EdgeAction("Review withdrawal") {
                if (!app.busy && app.sharingReview === grant)
                    app.sharingReview = JSONObject(grant.toString()).put("action", "withdraw").apply { remove("failure") }
            }
        }
        if (app.busy) item {
            Column(Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Saving…")
                LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        } else item {
            val stacked = LocalDensity.current.fontScale >= 1.45f
            val button = if (stacked) Modifier.fillMaxWidth() else Modifier
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                itemVerticalAlignment = Alignment.CenterVertically,
            ) {
                if (allowed) {
                    Button(
                        { confirm(checked) }, button.heightIn(min = 52.dp), enabled = !app.busy && !app.blocked,
                        colors = if (action == "delete_private" || action == "withdraw")
                            ButtonDefaults.buttonColors(containerColor = colors.error, contentColor = colors.onError)
                            else ButtonDefaults.buttonColors(),
                    ) { Text(actionName(action, checked.getString("Name")), textAlign = TextAlign.Center) }
                }
                EdgeAction("Cancel", enabled = !app.busy) { app.leaveSharing() }
            }
        }
    }
}
