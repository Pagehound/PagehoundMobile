package codes.noli.pagehound

import android.content.ContentResolver
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.*
import androidx.compose.ui.input.key.*
import androidx.compose.ui.semantics.*
import androidx.compose.ui.platform.*
import androidx.compose.ui.unit.dp
import codes.noli.pagehound.Library as app
import java.io.InputStream
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.*
import mobile.FileResponse
import mobile.FileTransport
import okhttp3.*
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.*

internal class FileHTTP : FileTransport {
    private val http =
        OkHttpClient.Builder()
            .followRedirects(false)
            .followSslRedirects(false)
            .retryOnConnectionFailure(false)
            .readTimeout(15, TimeUnit.MINUTES)
            .writeTimeout(15, TimeUnit.MINUTES)
            .callTimeout(15, TimeUnit.MINUTES)
            .build()

    override fun cancel() {
        http.dispatcher.cancelAll()
        http.connectionPool.evictAll()
    }

    override fun exchange(
        address: String,
        bearer: String,
        contentType: String,
        revision: String,
        data: ByteArray?,
        limit: Long,
    ): FileResponse {
        val req = Request.Builder().url(address).header("Authorization", "Bearer $bearer")
        if (revision.isNotEmpty()) req.header("X-Pagehound-Revision", revision)
        if (contentType.isNotEmpty()) {
            req.post((data ?: byteArrayOf()).toRequestBody(contentType.toMediaType()))
        }
        return http
            .newCall(req.build())
            .apply { if (address.endsWith("/cancel")) timeout().timeout(4, TimeUnit.SECONDS) }
            .execute()
            .use { r ->
                require(
                    r.headers("Location").size <= 1 &&
                        r.body.contentLength() <= limit &&
                        !r.body.source().request(limit + 1)
                )
                FileResponse().apply {
                    code = r.code.toLong()
                    this.data = r.body.source().readByteArray()
                }
            }
    }
}

private data class Picked(val uri: Uri, val name: String, val size: Long)

private fun ContentResolver.inspect(uri: Uri): Picked {
    require(uri.scheme == "content")
    return checkNotNull(
            query(
                uri,
                arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE),
                null,
                null,
                null,
            )
        )
        .use {
            require(it.moveToFirst() && !it.isNull(0) && !it.isNull(1))
            Picked(uri, it.getString(0), it.getLong(1))
        }
}

internal fun readChunks(input: InputStream, size: Long, send: (ByteArray) -> Unit) {
    var remaining = size
    while (remaining > 0L) {
        val buf = ByteArray(minOf(remaining, 8388608L).toInt())
        var offset = 0
        while (offset < buf.size) {
            val n = input.read(buf, offset, buf.size - offset)
            require(n > 0)
            offset += n
        }
        remaining -= buf.size
        if (remaining == 0L) require(input.read() == -1)
        send(buf)
    }
    require(size > 0)
}

internal fun Destination.audienceHint() =
    if (private) null else "Everyone in $name can open this book."

internal fun Destination.openEditionLabel() =
    if (private) "Open private edition" else "Open shared edition"

// Only the destination reviewed by the server can open this exact copy.
internal fun JSONObject.existingAt(destination: Destination?): JSONObject? {
    if (destination == null || optString("Library") != destination.id) return null
    return optJSONObject("Existing")?.takeIf {
        it.optBoolean("Duplicate") && it.optString("Library") == destination.id &&
            it.optString("Item").isNotBlank() && it.optString("Kind") in listOf("audio", "epub")
    }
}

@Composable
private fun UploadEdition(s: Shelf, edition: JSONObject, private: Boolean, showFormat: Boolean) {
    val scope = CatalogScope(if (private) "private" else "shared", edition.getString("Library"))
    val book = s.books[edition.getString("Item")]?.takeIf(scope::includes)
    val byline: @Composable () -> Unit = {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Heading(edition.getString("Title"), 22)
            edition.optString("Author").takeIf { it.isNotBlank() }?.let { Text(it) }
            if (showFormat) Hint(if (edition.getString("Kind") == "audio") "Audiobook" else "Ebook")
        }
    }
    if (book == null) byline()
    else if (LocalDensity.current.fontScale >= 1.45f) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Cover(book, Modifier.width(96.dp), scope)
            byline()
        }
    } else {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Cover(book, Modifier.width(96.dp), scope)
            Box(Modifier.weight(1f)) { byline() }
        }
    }
}

@Composable
internal fun FileScreen(target: String) {
    val s = app.shelf ?: return
    val client = app.client ?: return
    val grant = app.grant ?: return
    val resolver = LocalContext.current.contentResolver
    var options by remember(grant) { mutableStateOf(s.uploadOptions) }
    val choices = remember(options) { UploadChoices(options, s.data.list("Libraries")) }
    val isBook = target == "/upload"
    val theme = target == "/themes"
    val id = target.substringAfterLast('/')
    val title =
        when {
            isBook -> "Upload book"
            theme -> "Import theme"
            target.startsWith("/portraits/") ->
                "Portrait · " +
                    s.books.values
                        .flatMap { it.raw.list("Contributors") }
                        .firstOrNull { it.optString("ID") == id }
                        ?.getString("Name")
                        .orEmpty()
            else ->
                s.books[id]
                    ?.let { (if (it.audio) "Audiobook" else "Ebook") + " cover · " + it.title }
                    .orEmpty()
        }
    var library by remember(grant) { mutableStateOf(choices.initial(app.browser.filter)) }
    val destination = choices.destinations.find { it.id == library }
    var matching by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf("") }
    val scroll = rememberScrollState()
    var licensed by remember { mutableStateOf(false) }
    var uris by remember { mutableStateOf(emptyList<Uri>()) }
    val selectedName by produceState("", uris) {
        value = ""
        val file = uris.singleOrNull() ?: return@produceState
        value = withContext(Dispatchers.IO) { runCatching { resolver.inspect(file).name }.getOrDefault("") }
    }
    var busy by remember { mutableStateOf(false) }
    var progress by remember { mutableFloatStateOf(0f) }
    var result by remember { mutableStateOf<JSONObject?>(null) }
    var photo by remember { mutableStateOf<ImageBitmap?>(null) }
    var name by remember { mutableStateOf("") }
    var author by remember { mutableStateOf("") }
    val owner = rememberCoroutineScope()
    val choose =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) {
            if (app.grant === grant) uris = it
        }
    val single =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) {
            if (app.grant === grant) uris = listOfNotNull(it)
        }
    val view = LocalView.current
    DisposableEffect(view, busy) {
        val prior = view.keepScreenOn
        if (busy) view.keepScreenOn = true
        onDispose { view.keepScreenOn = prior }
    }
    DisposableEffect(grant) {
        onDispose {
            if (app.grant === grant)
                app.finishTools("Transfer closed. Check the server for changes.")
        }
    }
    fun backToReview() {
        if (busy || !matching || app.grant !== grant) return
        matching = false
        owner.launch { scroll.scrollTo(0) }
    }
    DisposableEffect(matching, busy) {
        if (matching) app.reviewBack = ::backToReview
        onDispose { if (app.grant === grant) app.reviewBack = null }
    }
    fun run(publishing: Boolean, changeTo: String = "", action: String = "") {
        if (busy || app.toolBusy || app.grant !== grant) return
        if (publishing && isBook && changeTo.isEmpty() && result?.isNull("Existing") == false) return
        val transfer =
            app.upload ?: client.uploader(target, FileHTTP())?.also { app.upload = it } ?: return
        busy = true
        problem = ""
        app.toolBusy = publishing
        // The transfer may leave the composition while a publication is
        // being confirmed. Finish the receipt against this login first.
        val worker = if (publishing) app.scope else owner
        worker.launch {
            try {
                if (publishing && isBook && choices.negotiated) {
                    val previous = checkNotNull(result)
                    val targetID = changeTo.ifEmpty { library }
                    val dest = choices.destinations.first { it.id == targetID }
                    val reviewed =
                        if (action.isEmpty()) withContext(Dispatchers.IO) {
                            JSONObject(transfer.decide(name, author, targetID))
                        }
                        else previous
                    if (app.grant !== grant) return@launch
                    library = targetID
                    result = reviewed
                    val restoring = reviewed.getBoolean("Restoring")
                    if (restoring || previous.optBoolean("Restoring")) {
                        name = reviewed.getString("Title")
                        author = reviewed.getString("Author")
                    }
                    val match = reviewed.optJSONObject("Match")
                    val alternative = choices.alternative(match)
                    if (action.isNotEmpty()) {
                        check(dest.private && matching && match != null &&
                            (action == "keep_private" || action == alternative))
                    }
                    if (changeTo.isNotEmpty() || reviewed.optString("Library") != targetID ||
                        previous.optString("Library") != targetID || restoring != previous.optBoolean("Restoring") ||
                        restoring && (name != previous.optString("Title") || author != previous.optString("Author")) ||
                        !reviewed.isNull("Existing")) {
                        matching = false
                        scroll.scrollTo(0)
                    } else if (action.isEmpty() && dest.private && alternative != null) {
                        matching = true
                        scroll.scrollTo(0)
                    } else {
                        val choice = action.ifEmpty { if (dest.private) "keep_private" else "publish" }
                        val item = withContext(Dispatchers.IO) {
                            transfer.commitDecision(reviewed.getString("DecisionID"), choice)
                        }
                        if (app.grant === grant) {
                            app.toolBusy = false
                            app.finishTools(openID = item)
                        }
                    }
                } else if (publishing) {
                    withContext(Dispatchers.IO) { transfer.publish(name, author) }
                    if (app.grant === grant) {
                        app.toolBusy = false
                        app.finishTools()
                    }
                } else {
                    val reply =
                        withContext(Dispatchers.IO) {
                            require(uris.size in 1..512)
                            val files = uris.map { resolver.inspect(it) }
                            val manifest = JSONArray()
                            files.forEach {
                                manifest.put(JSONObject().put("name", it.name).put("size", it.size))
                            }
                            transfer.begin(manifest.toString(), library, licensed)
                            val total = files.sumOf { it.size }
                            var sent = 0L
                            for (f in files) {
                                ensureActive()
                                checkNotNull(resolver.openInputStream(f.uri)).use { input ->
                                    readChunks(input, f.size) { bytes ->
                                        ensureActive()
                                        transfer.feed(bytes)
                                        sent += bytes.size
                                        progress = sent.toFloat() / total
                                    }
                                }
                            }
                            val v = JSONObject(transfer.review())
                            val bitmap =
                                transfer
                                    .image()
                                    ?.takeIf { it.isNotEmpty() }
                                    ?.let {
                                        BitmapFactory.decodeByteArray(it, 0, it.size)
                                            ?.asImageBitmap()
                                    }
                            v to bitmap
                        }
                    if (app.grant !== grant) return@launch
                    name = reply.first.optString("Title")
                    author = reply.first.optString("Author")
                    photo = reply.second
                    uris = emptyList()
                    result = reply.first
                    if (isBook && choices.negotiated && reply.first.optString("Library") != library) {
                        library = ""
                        problem = "Choose an available destination."
                        options = withContext(Dispatchers.IO) { JSONObject(transfer.refreshOptions()) }
                    }
                    scroll.scrollTo(0)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (app.grant !== grant) return@launch
                matching = false
                val message = if (e.javaClass.name.startsWith("go.")) e.message.orEmpty()
                    else "Transfer stopped. Check the file and try again."
                when {
                    client.closed() -> app.logout("Sign in again to upload.")
                    client.pendingDecision().isNotEmpty() -> {
                        app.toolBusy = false
                        app.finishTools()
                    }
                    publishing && isBook && choices.negotiated -> {
                        problem = message
                        // Server-side reviews remain valid only for the exact
                        // destination and identity. Never pick a replacement.
                        result?.remove("Match")
                        result?.remove("Existing")
                        result?.remove("DecisionID")
                        library = ""
                        val fresh = withContext(Dispatchers.IO) {
                            runCatching { JSONObject(transfer.refreshOptions()) }.getOrNull()
                        }
                        if (fresh != null) options = fresh
                        scroll.scrollTo(0)
                    }
                    else -> {
                        app.toolBusy = false
                        app.finishTools(message)
                    }
                }
            } finally {
                if (app.grant === grant) {
                    app.toolBusy = false
                    busy = false
                }
            }
        }
    }
    Column(
        pad.widthIn(max = 640.dp).fillMaxWidth().verticalScroll(scroll).onPreviewKeyEvent {
            if (it.key == Key.Escape && matching && !busy) {
                if (it.type == KeyEventType.KeyUp) backToReview()
                true
            } else false
        },
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        val review = result
        val match = review?.optJSONObject("Match")?.takeIf { matching }
        val duplicateAtDestination = isBook && review?.isNull("Existing") == false
        if (busy || app.toolBusy || match == null && !duplicateAtDestination) {
            val heading = if (isBook && review != null) {
                when (review.strings("Files").firstOrNull()?.substringAfterLast('.')?.lowercase()) {
                    "epub" -> "Upload ebook"
                    "m4b", "m4a", "mp3" -> "Upload audiobook"
                    else -> title
                }
            } else title
            Heading(heading)
        }
        if (problem.isNotEmpty()) Text(problem, Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = colors.error)
        if (busy || app.toolBusy) {
            Text(
                if (app.toolBusy || review != null) "Saving…"
                else if (progress == 1f) "Checking the files…" else "Sending to Pagehound…"
            )
            if (!app.toolBusy && review == null) LinearProgressIndicator(progress = { progress }, modifier = Modifier.fillMaxWidth())
        } else if (match != null) {
            val libraryName = match.getString("Name")
            val duplicate = match.getBoolean("Duplicate")
            val other = if (match.getString("Kind") == "audio") "audiobook" else "ebook"
            Heading(if (duplicate) "$libraryName already has this $other" else "$libraryName has the $other")
            UploadEdition(s, match, private = false, showFormat = false)
            val focus = remember { FocusRequester() }
            Button({ run(true, action = "keep_private") }, Modifier.focusRequester(focus)) {
                Text("Keep private")
            }
            LaunchedEffect(focus) { focus.requestFocus() }
            choices.alternative(match)?.let { action ->
                EdgeAction(if (duplicate) "Open shared edition" else "Share with $libraryName") {
                    run(true, action = action)
                }
            }
            EdgeAction("Back to review", onClick = ::backToReview)
        } else if (review == null) {
            if (isBook) {
                DestinationPicker(choices.destinations, library) { library = it }
                destination?.audienceHint()?.let { Hint(it) }
                if (destination?.private == true && options.hasStorageLimit()) StorageUsage(options)
            }
            if (uris.isEmpty()) Hint(
                when {
                    theme -> "VSIX or JSON, up to 8 MiB"
                    isBook -> "EPUB, M4B, M4A or numbered MP3 tracks"
                    else -> "JPEG, PNG or WebP, up to 8 MiB"
                }
            )
            FlowRow(verticalArrangement = Arrangement.Center, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                val chooseFiles = {
                    if (isBook) choose.launch(arrayOf("*/*")) else single.launch(arrayOf("*/*"))
                }
                if (isBook && uris.isEmpty()) Action("Choose files", true, onClick = chooseFiles)
                else EdgeAction("Choose files", onClick = chooseFiles)
                if (isBook && uris.isEmpty()) EdgeAction("Cancel upload") { app.finishTools() }
            }
            if (uris.isNotEmpty()) {
                if (uris.size > 1) Text("${uris.size} files selected")
                else if (selectedName.isNotBlank()) Text(selectedName)
                if (theme)
                    Row {
                        Checkbox(licensed, { licensed = it })
                        Text("I have permission to use and share these colors.")
                    }
                FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                    if ((!isBook || library.isNotEmpty()) && (!theme || licensed))
                        Action("Upload for review", true) { run(false) }
                    if (isBook) EdgeAction("Cancel upload") { app.finishTools() }
                }
            }
        } else {
            val restoring = review.optBoolean("Restoring")
            if (isBook) {
                if (choices.negotiated && (!duplicateAtDestination || choices.destinations.size > 1 || destination == null)) {
                    DestinationPicker(choices.destinations, library) {
                        if (it != library) run(true, changeTo = it)
                    }
                }
                if (duplicateAtDestination) {
                    val existing = review.existingAt(destination)
                    if (existing != null && destination != null) {
                        Heading("Already in " + destination.name)
                        UploadEdition(s, existing, private = destination.private, showFormat = true)
                        Action(destination.openEditionLabel(), true) {
                            app.finishTools(openID = existing.getString("Item"))
                        }
                    } else if (problem.isEmpty()) Text("Choose an available destination.")
                } else {
                    if (destination != null)
                        if (choices.negotiated) destination.audienceHint()?.let { Hint(it) }
                        else Hint("Add to " + destination.name)
                    OutlinedTextField(
                        name,
                        { name = it },
                        Modifier.fillMaxWidth(),
                        label = { Text("Title") },
                        readOnly = restoring,
                    )
                    OutlinedTextField(
                        author,
                        { author = it },
                        Modifier.fillMaxWidth(),
                        label = { Text("Author") },
                        readOnly = restoring,
                    )
                    val files = review.strings("Files")
                    if (files.size > 1) files.forEach { Text(it) }
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                        if (name.isNotBlank() && destination != null)
                            Action((if (restoring) "Restore in " else "Add to ") + destination.name, true) {
                                run(true)
                            }
                        EdgeAction("Cancel upload") { app.finishTools() }
                    }
                }
            } else {
                photo?.let { Image(it, "Server preview", Modifier.heightIn(max = 320.dp)) }
                if (theme) {
                    Text(name)
                    review.strings("Colors").chunked(3).forEach { colors ->
                        Row {
                            for (hex in colors) Box(
                                Modifier.size(64.dp)
                                    .background(Color(android.graphics.Color.parseColor(hex)))
                            )
                        }
                    }
                }
                if (s.books[id]?.private != true)
                    Text("This change is shared with everyone in the library.")
                Action(if (theme) "Install theme" else "Use image", true) { run(true) }
            }
        }
        if (!app.toolBusy && (busy || !isBook || match != null || duplicateAtDestination))
            EdgeAction(if (isBook) "Cancel upload" else "Cancel") { app.finishTools() }
    }
}
