package codes.noli.pagehound

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.SystemClock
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
            .readTimeout(15, TimeUnit.MINUTES)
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
                    else if (method == "POST") post(ByteArray(0).toRequestBody(null))
                    if (bearer.isNotEmpty()) header("Authorization", "Bearer $bearer")
                    if (span.isNotEmpty()) {
                        header("Range", span)
                        header("If-Range", tag)
                    }
                }
                .build()
        return http
            .newCall(request)
            .apply { if (address.endsWith("/v1/manage")) timeout().timeout(15, TimeUnit.MINUTES) }
            .execute()
            .use { response ->
                Reply().apply {
                    code = response.code.toLong()
                    this.span = response.header("Content-Range").orEmpty()
                    this.tag = response.header("ETag").orEmpty()
                    if (code == (if (span.isEmpty()) 200L else 206L)) {
                        val source = response.body.source()
                        require(
                            response.body.contentLength() <= limit && !source.request(limit + 1)
                        )
                        data = source.readByteArray()
                    }
                }
            }
    }
}

internal fun JSONObject.list(key: String) =
    optJSONArray(key)?.let { a -> List(a.length()) { a.getJSONObject(it) } }.orEmpty()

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

    val location
        get() =
            if (audio) time(duration - seconds) + " left"
            else if (!place.isNull("Spine")) "Section " + (1 + place.optInt("Spine"))
            else "In progress"

    fun chapter(at: Double) =
        chapters.lastOrNull { it.getDouble("Start") <= at }?.getString("Title")
}

internal class Shelf(val data: JSONObject) {
    val download = data.getBoolean("Download")
    val collections = data.list("Collections")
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
    // gomobile compares all Client wrappers equal. An online-to-offline
    // switch can publish both clients within one Compose frame.
    var client by mutableStateOf<Client?>(null, referentialEqualityPolicy())
        private set

    var artRevision by mutableIntStateOf(0)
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
    var directory = ""
    private var sessions: mobile.Sessions? = null
    private var closing: Job? = null
    var restoring by mutableStateOf(false)
        private set
    var recovery by mutableStateOf("")
        private set
    var needsPermission by mutableStateOf(false)
        private set
    private var remembered by mutableStateOf(false)
    val reconnectLabel get() = if (remembered) "Reconnect" else "Sign in to sync"

    // Keep media-service startup separate from a visible reader. A replacement
    // Activity after rotation continues the same visit.
    private var windows = 0
    private var foreground = false

    fun readerStarted() {
        windows++
        if (!foreground) {
            foreground = true
            noteUse(entry = true)
        }
    }

    fun readerStopped(replacing: Boolean) {
        windows--
        if (windows == 0 && !replacing) {
            foreground = false
            noteUse(flush = true)
        }
    }

    fun noteUse(entry: Boolean = false, flush: Boolean = false) {
        val c = client ?: return
        val start = if (flush) c.flushUse() else c.noteUse(entry)
        if (!start) return
        scope.launch {
            withContext(Dispatchers.IO) { c.drainUse() }
            if (client === c && c.closed()) logout("Your session ended. Sign in again.")
        }
    }

    // Both a trusted media controller and the phone can start this process.
    fun start(context: Context) {
        if (sessions != null || directory.isNotEmpty()) return
        application = context.applicationContext
        directory = context.noBackupFilesDir.absolutePath
        sessions = Mobile.newSessions(SignInStore(directory), directory)
        restore(context.applicationContext)
    }

    private fun restore(context: Context) {
        val store = sessions ?: return
        if (busy || client != null || pending != null) return
        val attempt = epoch
        restoring = true
        busy = true
        error = ""
        recovery = ""
        scope.launch {
            try {
                closing?.join()
                if (attempt != epoch) return@launch
                val c = withContext(Dispatchers.IO) { Mobile.restore(store, Network()) }
                if (attempt != epoch) {
                    withContext(Dispatchers.IO) { c?.disconnect() }
                    return@launch
                }
                if (c == null) {
                    busy = false
                    remembered = false
                    restoring = false
                    return@launch
                }
                remembered = true
                pending = c
                if (Build.VERSION.SDK_INT >= 37 &&
                    context.checkSelfPermission(Manifest.permission.ACCESS_LOCAL_NETWORK) !=
                        PackageManager.PERMISSION_GRANTED &&
                    withContext(Dispatchers.IO) { localServer(c.server()) }
                ) {
                    needsPermission = true
                    recovery = "Allow nearby devices to reconnect to your local Pagehound server."
                    busy = false
                } else openLibrary(c)
            } catch (e: Exception) {
                if (attempt == epoch) {
                    busy = false
                    remembered = true
                    recovery = "Couldn’t open your saved sign-in. Unlock your device and try again."
                }
            }
        }
    }

    fun checkSignIn() {
        if (sessions?.saveFailed() == true)
            error = "Couldn’t save your sign-in. You may need to sign in again next time."
    }
    private var application: Context? = null
    val offline
        get() = client?.offline() == true

    var confirming by mutableStateOf<Int?>(null)

    fun requestExit() {
        if (busy) return
        val attempt = epoch
        scope.launch {
            val (empty, count) =
                withContext(Dispatchers.IO) {
                    Mobile.maySkipRemovalPrompt(directory) to Mobile.unsyncedCount(directory).toInt()
                }
            if (attempt != epoch || busy) return@launch
            if (empty && count == 0 && client?.storagePaused() != true) logout(erase = true)
            else confirming = count
        }
    }

    fun download(key: String, save: Boolean, done: () -> Unit) {
        if (!save && current == key) {
            service?.pause()
            service?.clear()
            current = ""
        }
        perform(done = done) { it.download(key, save) }
    }

    fun resolve(id: String, choice: String, review: String) {
        perform(reload = true, write = true, done = { route = "downloads" }) {
            it.resolveDownload(id, choice, review)
        }
    }

    var confirmSwitch by mutableStateOf(false)

    fun useDownloads(discard: Boolean = false) {
        if (busy || grant != null) return
        val attempt = epoch
        if (!blocked && !discard) service?.pause()
        busy = true
        scope.launch {
            ordered.withLock {
                if (attempt != epoch) return@withLock
                if (!discard && (blocked || client?.canLeaveLibrary() == false)) {
                    busy = false
                    confirmSwitch = true
                    return@withLock
                }
                try {
                    val (c, list) =
                        withContext(Dispatchers.IO) {
                            val local = checkNotNull(Mobile.openDownloads(directory))
                            local to Shelf(JSONObject(local.view()))
                        }
                    if (attempt != epoch) {
                        withContext(Dispatchers.IO) { c.close() }
                        return@withLock
                    }
                    logout(detach = true)
                    client = c
                    shelf = list
                    service?.changed()
                } catch (e: Exception) {
                    if (attempt == epoch) {
                        busy = false
                        error = e.message ?: "Couldn’t open downloads."
                    }
                }
            }
        }
    }

    fun leaveDownloads(expired: Boolean = false, discard: Boolean = false) {
        val c = client ?: return
        if (busy) return
        if (!discard) service?.pause()
        busy = true
        scope.launch {
            ordered.withLock {
                if (client !== c) return@withLock
                if (expired || c.accessEnded() || discard || c.canLeaveLibrary()) {
                    logout(
                        if (expired && !remembered) "Sign in to renew your downloads." else "",
                        detach = true,
                    )
                    // Expiration is a passive event, even if the reader is visible.
                    if (expired && remembered) {
                        restoring = true
                        recovery = "Reconnect to renew access to your downloads."
                    } else if (remembered) application?.let { restore(it) }
                } else {
                    busy = false
                    confirmSwitch = true
                }
            }
        }
    }

    var search by mutableStateOf("")
    var selected by mutableStateOf("")
    var section by mutableIntStateOf(0)
    var para by mutableIntStateOf(0)
    var saveJump = false
    var marker by mutableStateOf(true)
    var browser by mutableStateOf(BrowseState())
    var type by mutableStateOf(TypographyChoice())
    var preferences by mutableStateOf<JSONObject?>(null)
    var upload: mobile.Upload? = null
    var toolBusy by mutableStateOf(false)
    var grant by mutableStateOf<JSONObject?>(null)
    var returnTo by mutableStateOf("book")
    private val unsaved = androidx.compose.runtime.mutableStateMapOf<String, String>()
    val unconfirmed
        get() = unsaved.values.sorted().joinToString("\n")

    private var epoch by mutableIntStateOf(0)
    val clientEpoch get() = epoch

    private var downloadOrigin = "account"

    fun showDownloads() {
        downloadOrigin = route
        route = "downloads"
    }

    private data class BookVisit(val id: String, val expanded: Boolean)
    private val visited = ArrayDeque<BookVisit>()
    var synopsisExpanded by mutableStateOf(false)

    fun open(b: Book, related: Boolean = false) {
        if (related && route == "book") {
            if (visited.size >= 64) visited.removeFirst()
            visited.addLast(BookVisit(selected, synopsisExpanded))
        } else visited.clear()
        synopsisExpanded = false
        selected = b.id
        route = "book"
    }

    fun back() {
        when (route) {
            "home" -> browser.back()
            "book" -> {
                while (visited.isNotEmpty()) {
                    val previous = visited.removeLast()
                    if (shelf?.books?.containsKey(previous.id) == true) {
                        synopsisExpanded = previous.expanded
                        selected = previous.id
                        return
                    }
                }
                route = "home"
            }
            "read",
            "player" -> route = returnTo
            "appearance" -> route = "account"
            "downloads" ->
                route =
                    if (downloadOrigin == "book" && shelf?.books?.containsKey(selected) == true)
                        "book"
                    else "account"
            "tools" -> finishTools()
            else -> route = "home"
        }
    }

    fun readPreferences() {
        val c = client ?: return
        scope.launch {
            try {
                val text = withContext(Dispatchers.IO) { c.reading() }
                if (client === c && text.isNotEmpty()) {
                    preferences = JSONObject(text)
                    marker = preferences!!.getBoolean("Highlight")
                }
            } catch (e: Exception) {
                if (c.closed()) failure(c, e)
            }
        }
    }

    fun updatePreferences(follow: String, highlight: Boolean) {
        val rev = preferences?.getString("Revision") ?: return
        perform(
            reload = true,
            write = true,
            done = { readPreferences() },
            failed = { readPreferences() },
        ) {
            it.saveReading(rev, follow, highlight)
        }
    }

    fun manage(
        action: String,
        id: String = "",
        value: String = "",
        extra: String = "",
        base: Long = 0,
        done: () -> Unit = {},
    ) {
        val moving =
            action in
                listOf(
                    "finish",
                    "unfinished",
                    "reset",
                    "finishBoth",
                    "resetBoth",
                    "return",
                    "keep",
                    "accept",
                )
        perform(reload = moving, write = true, done = done) {
            it.manage(action, id, value, extra, base)
        }
    }

    private var toolOrigin = "home"

    fun tools(target: String) {
        if (grant == null) toolOrigin = route
        if (target == "/upload") {
            files(target)
            return
        }
        var result: JSONObject? = null
        perform(
            reload = true,
            write = true,
            done = {
                grant = result
                route = "tools"
            },
        ) {
            result = JSONObject(it.openTools(target))
        }
    }

    fun files(target: String) {
        if (busy || blocked || upload != null) return
        val switching = grant != null
        if (!switching) toolOrigin = route
        grant = null
        perform(
            reload = true,
            discard = switching,
            failed = { if (switching) blocked = true },
            done = {
                grant = JSONObject().put("file", target)
                route = "tools"
            },
        ) {
            if (switching) {
                it.closeTools()
                it.reload()
            }
            check(it.fileTarget(it.server() + target) == target)
        }
    }

    fun finishTools(message: String = "") {
        if (grant == null || toolBusy) return
        val transfer = upload
        upload = null
        grant = null
        perform(
            reload = true,
            discard = true,
            failed = { blocked = true },
            done = {
                artRevision++
                appearance.refresh()
                readPreferences()
                if (toolOrigin == "administration" && !client?.serverToolsTitle().isNullOrEmpty())
                    route = toolOrigin
                else if (toolOrigin == "account") route = toolOrigin
                else if (toolOrigin == "book" && shelf?.books?.get(selected) != null)
                    route = toolOrigin
                error = message
            },
        ) {
            transfer?.close()
            it.closeTools()
            it.reload()
        }
    }

    fun refresh() {
        perform(
            reload = true,
            discard = blocked,
            done = {
                artRevision++
                appearance.refresh()
                readPreferences()
            },
        ) {
            it.closeTools()
            it.reload()
        }
    }

    private var pending by mutableStateOf<Client?>(null)
    private var retryUntil: Long? = null
    val openingLibrary
        get() = pending != null

    fun login(address: String, name: String, password: String) {
        if (busy || pending != null || client != null) return
        val attempt = ++epoch
        busy = true
        error = ""
        scope.launch {
            try {
                val c =
                    withContext(Dispatchers.IO) {
                        Mobile.connect(address, name, password, Network())
                    }
                if (attempt != epoch) {
                    withContext(Dispatchers.IO) { c.close() }
                    return@launch
                }
                pending = c
                openLibrary(c)
            } catch (e: Exception) {
                if (attempt == epoch) {
                    error = e.message ?: "Couldn’t sign in. Check the address."
                    busy = false
                }
            }
        }
    }

    fun expireRetry() {
        val deadline = retryUntil ?: return
        if (SystemClock.elapsedRealtime() >= deadline) logout("Sign in again to load your library.")
    }

    fun pauseRestore() {
        val c = pending ?: return
        if (!restoring || !busy) return
        pending = null
        val attempt = ++epoch
        scope.launch {
            withContext(Dispatchers.IO) { c.disconnect() }
            if (attempt == epoch) {
                busy = false
                recovery = "Library loading paused."
            }
        }
    }

    fun retryLibrary() {
        expireRetry()
        if (busy) return
        needsPermission = false
        error = ""
        recovery = ""
        val c = pending
        if (c != null) openLibrary(c)
        else if (restoring) application?.let { restore(it) }
    }

    private fun openLibrary(c: Client) {
        val attempt = epoch
        busy = true
        retryUntil = null
        scope.launch {
            try {
                val listing =
                    withContext(Dispatchers.IO) {
                        c.openLibrary().takeIf { it.isNotEmpty() }?.let { Shelf(JSONObject(it)) }
                    }
                if (attempt != epoch || pending !== c) return@launch
                busy = false
                if (listing == null) {
                    if (restoring) {
                        recovery = "Your library is still updating. Try again in a moment."
                        return@launch
                    }
                    retryUntil = SystemClock.elapsedRealtime() + 300_000L
                    scope.launch {
                        delay(300_000L)
                        expireRetry()
                    }
                    return@launch
                }
                // The cancelable login ended at the epoch check above.
                // Do not touch another account's downloads before then.
                val resumed = restoring
                pending = null
                busy = true
                withContext(Dispatchers.IO) {
                    try {
                        c.enableDownloads(directory)
                        if (!resumed) sessions?.remember(c)
                    } catch (e: Exception) {
                        if (resumed) c.disconnect() else c.close()
                        throw e
                    }
                }
                if (attempt != epoch) {
                    withContext(Dispatchers.IO) { c.disconnect() }
                    return@launch
                }
                busy = false
                restoring = false
                remembered = sessions != null
                checkSignIn()
                if (c.storagePaused())
                    error =
                        "Downloads are paused. You can still stream. Check Downloads in Account."
                client = c
                if (foreground) noteUse(entry = true)
                readPreferences()
                shelf = listing
                service?.changed()
            } catch (e: Exception) {
                if (attempt != epoch) return@launch
                // A failure while attaching downloads deliberately detached the
                // temporary client. Retry from the still-valid saved login.
                if (restoring && (pending == null || !c.closed())) {
                    busy = false
                    recovery = e.message ?: "Couldn’t reach Pagehound. Try again."
                } else logout(e.message ?: "Couldn’t load the library.")
            }
        }
    }

    fun logout(reason: String = "", erase: Boolean = false, detach: Boolean = false) {
        if (erase) {
            if (busy) return
            busy = true
            confirming = null
            val attempt = epoch
            scope.launch {
                val issue = withContext(Dispatchers.IO) {
                    runCatching { sessions?.forget() }.exceptionOrNull()
                }
                if (epoch != attempt) return@launch
                if (issue != null) {
                    busy = false
                    error = "Couldn’t remove your saved sign-in. Try signing out again."
                } else reset(reason, erase = true, detach = false)
            }
        } else reset(reason, erase = false, detach = detach)
    }

    private fun reset(reason: String, erase: Boolean, detach: Boolean) {
        if (!detach) remembered = false
        restoring = false
        recovery = ""
        needsPermission = false
        confirming = null
        confirmSwitch = false
        toolBusy = false
        epoch++
        val transfer = upload
        upload = null
        grant = null
        preferences = null
        browser = BrowseState()
        type = TypographyChoice()
        unsaved.clear()
        val old = client ?: pending
        retryUntil = null
        pending = null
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
        synopsisExpanded = false
        visited.clear()
        section = 0
        para = 0
        saveJump = false
        busy = false
        blocked = false
        error = reason
        route = "home"
        service?.changed()
        if (erase) busy = true
        val previous = closing
        closing = scope.launch(Dispatchers.IO) {
            previous?.join()
            if (erase) {
                val issue = runCatching {
                    sessions?.removeDownloads() ?: old?.eraseDownloads()
                }.exceptionOrNull()
                withContext(Dispatchers.Main) {
                    busy = false
                    if (issue != null) error = "Couldn’t remove downloads."
                }
            }
            transfer?.close()
            if (detach) old?.disconnect() else old?.close()
        }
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
        discard: Boolean = false,
        done: () -> Unit = {},
        failed: () -> Unit = {},
        task: (Client) -> Unit,
    ) {
        val c = client ?: return
        if (busy || grant != null || blocked && !discard) return
        if (reload) {
            if (!discard) service?.pause()
            service?.clear()
            current = ""
            route = "home"
            busy = true
        }
        scope.launch {
            ordered.withLock {
                if (client !== c) return@withLock
                if (blocked && !discard) {
                    if (reload) busy = false
                    return@withLock
                }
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
                    if (reload) unsaved.clear()
                    if (reload) busy = false
                    done()
                } catch (e: Exception) {
                    if (reload && client === c && !c.needsReload() && !c.closed()) {
                        val reconciled = withContext(Dispatchers.IO) { Shelf(JSONObject(c.view())) }
                        if (client === c) shelf = reconciled
                    }
                    if (client === c && c.needsReload()) {
                        blocked = true
                        service?.pause()
                    }
                    if (client === c) failed()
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
        if (blocked || busy || grant != null) return
        // Capture on the main thread before waiting for earlier saves.
        val audio = shelf?.books?.get(id)?.takeIf { kind == "place" && it.audio }
        perform(
            reload = pairing,
            write = true,
            source = if (kind == "place") id else null,
            done = {
                if (kind == "place" && id in unsaved && client?.failedPlace(id) == false)
                    unsaved.remove(id)
            },
            failed = {
                if (kind == "place" && value != "consent")
                    unsaved[id] =
                        if (audio != null) "Unsaved time ${time(time)}"
                        else "Unsaved section ${spine+1}, paragraph ${paragraph+1}"
            },
        ) {
            if (audio != null) it.playback(id, audio.timeline, time, value)
            else it.change(id, kind, value, time, spine.toLong(), paragraph.toLong())
        }
    }

    fun startAlong(id: String, fromText: Boolean) {
        perform(
            reload = true,
            write = true,
            done = {
                val s = shelf ?: return@perform
                val e = s.books[id] ?: return@perform
                val a = s.audio(e) ?: return@perform
                read(e, along = true)
                listen(a, stay = true)
            },
        ) {
            it.startAlong(id, fromText)
        }
    }

    fun read(b: Book, spine: Int? = null, paragraph: Int? = null, along: Boolean = false) {
        if (busy || blocked || grant != null) return
        if (route != "player") returnTo = if (route == "book") "book" else "home"
        noteUse()
        if (!along) service?.pause()
        selected = b.id
        saveJump = spine != null
        section = spine ?: if (b.place.optBoolean("Finished")) 0 else b.place.optInt("Spine", 0)
        para = paragraph ?: if (b.place.optBoolean("Finished")) 0 else b.place.getInt("Paragraph")
        route = "read"
    }

    fun listen(b: Book, position: Double? = null, stay: Boolean = false) {
        if (blocked || busy || grant != null) return
        val owner =
            service
                ?: run {
                    error = "The player is starting. Try again."
                    return
                }
        noteUse()
        if (current != b.id || position != null) owner.start(b, position) else owner.resume()
        if (!stay) {
            returnTo = if (route == "book") "book" else "home"
            route = "player"
        }
    }
}
