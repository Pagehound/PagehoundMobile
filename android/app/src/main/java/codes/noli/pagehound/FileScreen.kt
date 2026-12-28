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
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.*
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
        cookie: String,
        origin: String,
        csrf: String,
        contentType: String,
        data: ByteArray?,
        limit: Long,
    ): FileResponse {
        val req = Request.Builder().url(address).header("Cookie", cookie)
        if (contentType.isNotEmpty()) {
            req.post((data ?: byteArrayOf()).toRequestBody(contentType.toMediaType()))
                .header("Origin", origin)
            if (csrf.isNotEmpty()) req.header("X-Pagehound-Csrf", csrf)
        }
        return http
            .newCall(req.build())
            .apply {
                if (address.endsWith("/cancel")) timeout().timeout(4, TimeUnit.SECONDS)
                else if (
                    !address.contains("/web/uploads/") &&
                        !contentType.startsWith("multipart/form-data")
                )
                    timeout().timeout(90, TimeUnit.SECONDS)
            }
            .execute()
            .use { r ->
                require(
                    r.headers("Location").size <= 1 &&
                        r.body.contentLength() <= limit &&
                        !r.body.source().request(limit + 1)
                )
                FileResponse().apply {
                    code = r.code.toLong()
                    location = r.header("Location").orEmpty()
                    cookies = r.headers("Set-Cookie").joinToString("\n")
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

@Composable
internal fun FileScreen(target: String) {
    val s = app.shelf ?: return
    val client = app.client ?: return
    val grant = app.grant ?: return
    val resolver = LocalContext.current.contentResolver
    val libraries = s.data.list("Libraries")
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
    var library by remember { mutableStateOf(libraries.singleOrNull()?.getString("ID").orEmpty()) }
    var licensed by remember { mutableStateOf(false) }
    var uris by remember { mutableStateOf(emptyList<Uri>()) }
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
    fun run(publishing: Boolean) {
        if (busy || app.grant !== grant) return
        val transfer =
            app.upload
                ?: client.uploader(target, "", FileHTTP())?.also { app.upload = it }
                ?: return
        busy = true
        owner.launch {
            try {
                if (publishing) {
                    withContext(Dispatchers.IO) { transfer.publish(name, author) }
                    if (app.grant === grant) app.finishTools()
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
                    busy = false
                }
            } catch (e: Exception) {
                if (app.grant === grant)
                    app.finishTools(
                        if (e.javaClass.name.startsWith("go.")) e.message.orEmpty()
                        else "Transfer stopped. Check the file and the server before trying again."
                    )
            }
        }
    }
    Column(
        pad.widthIn(max = 640.dp).verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Heading(title)
        val review = result
        if (busy) {
            Text(
                if (review != null) "Saving…"
                else if (progress == 1f) "Checking the files…" else "Sending to Pagehound…"
            )
            LinearProgressIndicator(progress = { progress }, modifier = Modifier.fillMaxWidth())
        } else if (review == null) {
            if (isBook) {
                Text("Library")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    for (lib in libraries) {
                        val key = lib.getString("ID")
                        FilterChip(
                            library == key,
                            { library = key },
                            { Text(lib.getString("Name")) },
                        )
                    }
                }
            }
            Hint(
                when {
                    theme -> "VSIX or JSON, up to 8 MiB"
                    isBook ->
                        "One EPUB up to 128 MiB, one M4B or M4A, or up to 512 numbered MP3 tracks. Audiobooks can be up to 8 GiB."
                    else -> "JPEG, PNG or WebP, up to 8 MiB"
                }
            )
            Action("Choose files") {
                if (isBook) choose.launch(arrayOf("*/*")) else single.launch(arrayOf("*/*"))
            }
            if (uris.isNotEmpty()) {
                Text(if (uris.size == 1) "1 file selected" else "${uris.size} files selected")
                if (theme)
                    Row {
                        Checkbox(licensed, { licensed = it })
                        Text("I have permission to use and share these colors.")
                    }
                if ((!isBook || library.isNotEmpty()) && (!theme || licensed))
                    Action("Upload for review", true) { run(false) }
            }
        } else {
            val restoring = review.optBoolean("Restoring")
            if (isBook) {
                if (restoring) Text("Restore an existing edition")
                OutlinedTextField(
                    name,
                    { name = it },
                    label = { Text("Title") },
                    readOnly = restoring,
                )
                OutlinedTextField(
                    author,
                    { author = it },
                    label = { Text("Author") },
                    readOnly = restoring,
                )
                review.strings("Files").forEach { Text(it) }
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
                Text("This change is shared with everyone in the library.")
            }
            if (!isBook || name.isNotBlank())
                Action(
                    if (theme) "Install theme"
                    else if (!isBook) "Use image"
                    else if (restoring) "Restore book" else "Add to library",
                    true,
                ) {
                    run(true)
                }
        }
        Action("Cancel") { app.finishTools() }
    }
}
