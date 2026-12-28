package codes.noli.pagehound

import androidx.compose.runtime.*
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import mobile.Client
import mobile.Mobile
import mobile.Reply
import mobile.Transport
import okhttp3.*
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject

/** Uses Android's trust store, without an HTTP cache or a cookie jar. */
internal class Network : Transport {
    private val http =
        OkHttpClient.Builder()
            .followRedirects(false)
            .followSslRedirects(false)
            .retryOnConnectionFailure(false)
            .callTimeout(30, TimeUnit.SECONDS)
            .build()

    override fun cancel() = http.dispatcher.cancelAll()

    override fun fetch(
        method: String,
        address: String,
        body: String,
        bearer: String,
        span: String,
        tag: String,
        limit: Long,
    ): Reply {
        val request =
            Request.Builder()
                .url(address)
                .apply {
                    header("Accept-Encoding", "identity")
                    if (body.isNotEmpty())
                        method(method, body.toRequestBody("application/json".toMediaType()))
                    if (bearer.isNotEmpty()) header("Authorization", "Bearer $bearer")
                    if (span.isNotEmpty()) {
                        header("Range", span)
                        header("If-Range", tag)
                    }
                }
                .build()
        return http.newCall(request).execute().use { response ->
            Reply().apply {
                code = response.code.toLong()
                this.span = response.header("Content-Range").orEmpty()
                this.tag = response.header("ETag").orEmpty()
                if (code == (if (span.isEmpty()) 200L else 206L)) {
                    val source = response.body.source()
                    require(response.body.contentLength() <= limit && !source.request(limit + 1))
                    data = source.readByteArray()
                }
            }
        }
    }
}

internal fun JSONObject.list(key: String) =
    optJSONArray(key)
        ?.let { a ->
            List(a.length()) { a.getJSONObject(it) }
        }
        .orEmpty()

internal class Book(val raw: JSONObject) {
    val id = raw.getString("ID")
    val pair = raw.getString("Pair")
    val generation = raw.getString("Generation")
    val timeline = raw.getLong("Timeline")
    val title = raw.getString("Title")
    val author = raw.getString("Author")
    val audio = raw.getString("Kind") == "audio"
    val place = raw.getJSONObject("Place")
    val seconds = place.getDouble("Seconds")
    val played = place.getLong("Updated")
    val tracks = raw.list("Tracks")
    val chapters = raw.list("Chapters")
    val duration = tracks.sumOf { it.getDouble("Seconds") }
    val marks = raw.list("Bookmarks")
    val job = raw.optJSONObject("Analysis")

    fun chapter(at: Double) =
        chapters.lastOrNull { it.getDouble("Start") <= at }?.getString("Title")
}

internal class Shelf(data: JSONObject) {
    val download = data.getBoolean("Download")
    val manage = data.getBoolean("Manage")
    val analyze = data.getBoolean("Analyze")
    val books = data.list("Items").map(::Book).associateBy { it.id }
    val works = books.values.filter { !it.audio || it.pair.isEmpty() }
    val recordings = books.values.filter { it.audio }.sortedByDescending { it.played }

    fun audio(b: Book) = if (b.audio) b else books[b.pair]

    fun ebook(b: Book) = if (b.audio) books[b.pair] else b

    fun recent(b: Book) =
        listOfNotNull(b, books[b.pair])
            .filterNot { it.place.optBoolean("Finished") }
            .maxOfOrNull { it.played } ?: 0L
}

// Main-thread state survives activity changes for the life of this login.
internal object Library {
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val ordered = Mutex()
    var client by mutableStateOf<Client?>(null)
        private set

    var appearance by mutableStateOf(Appearance())
    var shelf by mutableStateOf<Shelf?>(null)
    var error by mutableStateOf("")
    var busy by mutableStateOf(false)
    var blocked by mutableStateOf(false)
    var service by mutableStateOf<AudioService?>(null)
    var current by mutableStateOf("")
    var at by mutableDoubleStateOf(0.0)
    var playing by mutableStateOf(false)
    var speed by mutableFloatStateOf(1f)
    var route by mutableStateOf("home")
    var search by mutableStateOf("")
    var selected by mutableStateOf("")
    var section by mutableIntStateOf(0)
    var para by mutableIntStateOf(0)
    var saveJump = false
    var marker by mutableStateOf(true)
    private var epoch = 0

    fun login(address: String, name: String, password: String) {
        if (busy) return
        val attempt = ++epoch
        busy = true
        error = ""
        scope.launch {
            var incoming: Client? = null
            try {
                val (session, listing) =
                    withContext(Dispatchers.IO) {
                        val c = Mobile.connect(address, name, password, Network())
                        incoming = c
                        c.reload()
                        c to Shelf(JSONObject(c.view()))
                    }
                if (attempt != epoch) return@launch
                client = session
                shelf = listing
                incoming = null
                service?.changed()
            } catch (e: Exception) {
                if (attempt == epoch) error = e.message ?: "Couldn’t sign in. Check the address."
            } finally {
                incoming?.let { scope.launch(Dispatchers.IO) { it.close() } }
                if (attempt == epoch) busy = false
            }
        }
    }

    fun logout(reason: String = "") {
        epoch++
        val old = client
        client = null
        appearance = Appearance()
        service?.clear()
        shelf = null
        current = ""
        at = 0.0
        playing = false
        marker = true
        speed = 1f
        search = ""
        selected = ""
        section = 0
        para = 0
        saveJump = false
        busy = false
        blocked = false
        error = reason
        route = "home"
        service?.changed()
        scope.launch(Dispatchers.IO) { old?.close() }
    }

    fun failure(c: Client, e: Exception) {
        if (client !== c) return
        if (c.closed()) logout("Your session ended. Sign in again.")
        else error = e.message ?: "Couldn’t reach Pagehound. Try again."
    }

    fun perform(
        reload: Boolean = false,
        write: Boolean = false,
        source: String? = null,
        task: (Client) -> Unit,
    ) {
        val c = client ?: return
        if (busy || blocked && !reload) return
        if (reload) {
            service?.pause()
            service?.clear()
            current = ""
            route = "home"
            busy = true
        }
        scope.launch {
            ordered.withLock {
                if (client !== c || blocked && !reload) return@withLock
                try {
                    val next =
                        withContext(Dispatchers.IO) {
                            task(c)
                            Shelf(JSONObject(c.view()))
                        }
                    if (client !== c) return@withLock
                    val prior = shelf?.books?.get(current)
                    val result = next.books[current]
                    shelf = next
                    // Adopt a confirmed companion move even during active playback.
                    if (
                        prior != null &&
                            result != null &&
                            source == result.pair &&
                            prior.timeline != result.timeline
                    )
                        service?.adopt(result)
                    if (reload) {
                        error = ""
                        blocked = false
                    }
                    if (reload || write) service?.changed()
                } catch (e: Exception) {
                    if (client === c && write && c.needsReload()) {
                        blocked = true
                        service?.pause()
                    }
                    failure(c, e)
                } finally {
                    if (reload && client === c) busy = false
                }
            }
        }
    }

    fun edit(
        id: String,
        kind: String,
        value: String = "",
        time: Double = 0.0,
        spine: Int = 0,
        paragraph: Int = 0,
    ) {
        // Pair changes replace the catalog. Drain playback against its original
        // revisions, then stop it before installing anyone else's newer places.
        val pairing = kind == "join" || kind == "separate"
        if (blocked || busy) return
        // Capture on the main thread before waiting for earlier saves.
        val audio = shelf?.books?.get(id)?.takeIf { kind == "place" && it.audio }
        perform(reload = pairing, write = true, source = if (kind == "place") id else null) {
            if (audio != null) it.playback(id, audio.timeline, time, value)
            else it.change(id, kind, value, time, spine.toLong(), paragraph.toLong())
        }
    }

    fun read(b: Book, spine: Int? = null, paragraph: Int? = null, along: Boolean = false) {
        if (!along) service?.pause()
        selected = b.id
        saveJump = spine != null
        section = spine ?: b.place.optInt("Spine", 0)
        para = paragraph ?: b.place.getInt("Paragraph")
        route = "read"
    }

    fun listen(b: Book, position: Double? = null, stay: Boolean = false) {
        if (blocked || busy) return
        val owner =
            service
                ?: run {
                    error = "The player is starting. Try again."
                    return
                }
        if (current != b.id || position != null) owner.start(b, position) else owner.resume()
        if (!stay) route = "player"
    }
}
