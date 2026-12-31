package codes.noli.pagehound

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Network as Connection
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
    val library = raw.optString("Library")
    val private = raw.optString("Visibility") == "private"
    val format get() = if (audio) "Audiobook" else "Ebook"
    val hasSharing
        get() = raw.optJSONArray("SharingActions")?.let { it.length() > 0 }
            ?: (raw.optLong("AudienceRevision") > 0)
    val canShare
        get() = private && if (raw.isNull("SharingActions")) hasSharing
            else "share" in raw.strings("SharingActions")
    val pair = raw.getString("Pair")
    val generation = raw.getString("Generation")
    val timeline = raw.getLong("Timeline")
    val title = raw.getString("Title")
    val author = raw.getString("Author")
    val audio = raw.getString("Kind") == "audio"
    val stored = raw.optBoolean("Stored")
    val place = raw.getJSONObject("Place")
    val seconds = place.getDouble("Seconds")
    val played = place.getLong("Updated")
    val tracks = raw.list("Tracks")
    val chapters = raw.list("Chapters")
    val duration = tracks.sumOf { it.getDouble("Seconds") }
    val marks = raw.list("Bookmarks")
    val job = raw.optJSONObject("Analysis")
    // Without a connection only what is on this device can be opened.
    val ready get() = !Library.offline || stored

    val location
        get() =
            if (audio) time(duration - seconds) + " left"
            else if (!place.isNull("Spine")) "Section " + (1 + place.optInt("Spine"))
            else "In progress"

    fun sameEdition(other: Book?) =
        other != null && id == other.id && generation == other.generation && pair == other.pair &&
            library == other.library && private == other.private &&
            raw.optLong("AudienceRevision") == other.raw.optLong("AudienceRevision") &&
            raw.optLong("PairRevision") == other.raw.optLong("PairRevision")

    fun chapter(at: Double) =
        chapters.lastOrNull { it.getDouble("Start") <= at }?.getString("Title")
}

internal class Shelf(
    val data: JSONObject,
    val books: Map<String, Book> = data.list("Items").map(::Book).associateBy { it.id },
) {
    val uploadOptions = data.optJSONObject("UploadOptions")
    val choices = UploadChoices(uploadOptions, data.list("Libraries"))
    val hasPrivate = uploadOptions?.optBoolean("Enabled") == true || books.values.any { it.private }
    fun scoped(filter: CatalogScope) =
        if (filter.filtered) Shelf(data, books.filterValues(filter::includes)) else this

    fun libraryName(b: Book) =
        if (b.private) "Private"
        else data.list("Libraries").find { it.optString("ID") == b.library }?.getString("Name") ?: "Shared"
    val download = data.getBoolean("Download")
    val collections = data.list("Collections")
    val manage = data.getBoolean("Manage")
    val analyze = data.getBoolean("Analyze")
    val works = books.values.filter { !it.audio || it.pair !in books }
    val recordings = books.values.filter { it.audio }.sortedByDescending { it.played }
    private val projectedRecordings = data.strings("RecordingIDs").toSet()

    fun carRecordings(scope: CatalogScope) =
        if (scope.filtered) recordings.filter { scope.includes(it) && it.ready }
        else recordings.filter { it.id in projectedRecordings }

    fun downloadAssets(id: String, scope: CatalogScope, assets: List<JSONObject>): List<JSONObject> {
        if (!scope.filtered) return assets
        if (id.isEmpty()) return assets.filter { asset ->
            val item = asset.optString("Key").removePrefix("timing:")
            val book = books[item] ?: return@filter false
            scope.includes(book) && (item == asset.optString("Key") || books[book.pair]?.let(scope::includes) == true)
        }
        val book = books[id]?.takeIf(scope::includes) ?: return emptyList()
        if (books[book.pair]?.let(scope::includes) == true) return assets
        return assets.filter { it.optString("Key") == id }
    }

    // All books collapses identical files. Both sides of a pair may have
    // other references, each with its own place and library.
    fun otherCopiesOf(book: Book): List<Book> {
        if (!data.optBoolean("PrivateLibrariesV1")) return emptyList()
        val editions = listOfNotNull(book, books[book.pair])
        return books.values.filter { copy ->
            editions.any { it.id != copy.id && it.audio == copy.audio && it.generation == copy.generation }
        }
    }

    fun samePair(id: String, current: Shelf?): Boolean {
        val b = books[id] ?: return false
        if (current == null || !b.sameEdition(current.books[id])) return false
        return b.pair.isEmpty() || books[b.pair]?.sameEdition(current.books[b.pair]) == true
    }

    fun allowsAnalysis(e: Book, a: Book, action: String): Boolean {
        if (e.audio || !e.companion(a) || (!analyze && (e.private || a.private))) return false
        val job = e.job
        if (action == "cancel" && job != null) {
            if (job.optString("State") !in setOf("requested", "queued", "running", "paused"))
                return false
            if (!job.isNull("CanCancel")) return job.optBoolean("CanCancel")
        }
        return analyze || action == "start" || action == "again"
    }

    fun includes(collection: JSONObject, b: Book) =
        collection.strings("Items").any { it == b.id || it == b.pair && it in books }

    fun audio(b: Book) = if (b.audio) b else books[b.pair]?.takeIf(b::companion)

    fun ebook(b: Book) = if (b.audio) books[b.pair]?.takeIf(b::companion) else b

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
    // Read only by a waveform that has nothing to draw yet.
    var waveChecks by mutableIntStateOf(0)
        private set

    fun drawWaves() { waveChecks++ }
    var appearance by mutableStateOf(Appearance())
    var shelf by mutableStateOf<Shelf?>(null)
    var error by mutableStateOf("")
    var busy by mutableStateOf(false)
    var blocked by mutableStateOf(false)
    var accessLost by mutableStateOf(false)
        private set
    var pendingChoice by mutableStateOf("")
        private set
    var retryFailed by mutableStateOf(false)
        private set
    var service by mutableStateOf<AudioService?>(null)
    var current by mutableStateOf("")
    var along by mutableStateOf(false)
    var modePrompt by mutableStateOf<ModePrompt?>(null)
    var lockedBooks by mutableStateOf(emptySet<String>())
        private set
    var at by mutableDoubleStateOf(0.0)
    private val sound = mutableStateOf(false)
    var playing: Boolean
        get() = sound.value
        set(value) {
            if (sound.value && !value) stoppedAt = System.nanoTime()
            sound.value = value
        }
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
            nudge()
        }
    }

    fun readerStopped(replacing: Boolean) {
        windows--
        if (windows == 0 && !replacing) {
            foreground = false
            noteUse(flush = true)
            client?.let { scope.launch(Dispatchers.IO) { it.saveLibrary() } }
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
        watchNetwork(context.applicationContext)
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
                val saved = withContext(Dispatchers.IO) { Mobile.canOpenSaved(directory) }
                if (attempt != epoch) return@launch
                if (needsNetwork(c)) {
                    if (saved && ordered.withLock { showSaved(attempt) }) {
                        drop(c)
                        return@launch
                    }
                    if (attempt != epoch) return@launch
                    needsPermission = true
                    recovery = "Allow nearby devices to reconnect to your local Pagehound server."
                    busy = false
                } else {
                    if (saved) scope.launch { watchStart(c, attempt) }
                    openLibrary(c)
                }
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

    // When the server sent the saved list, or 0 for downloads only.
    var savedAt by mutableLongStateOf(0)
        private set
    // The reader asked for a connection while the offline library is open.
    var connecting by mutableStateOf(false)
        private set
    var askNetwork by mutableStateOf(false)
        private set
    // Open sheets and dialogs. A new library must not replace what they edit.
    var holds = 0
    private var chosen = false // opened offline on purpose
    private var stoppedAt = 0L
    private var nextTry = 0L
    private var tryDelay = 0L
    private var trying = false

    private fun publish(c: Client, listing: Shelf) {
        client = c
        clientEpoch++
        shelf = listing
        savedAt = if (c.offline()) c.savedAt() else 0
        if (c.offline()) watchSaved(c)
        service?.changed()
    }

    private suspend fun needsNetwork(c: Client) =
        Build.VERSION.SDK_INT >= 37 &&
            application?.checkSelfPermission(Manifest.permission.ACCESS_LOCAL_NETWORK) !=
                PackageManager.PERMISSION_GRANTED &&
            withContext(Dispatchers.IO) { localServer(c.server()) }

    private suspend fun drop(c: Client) {
        if (pending === c) pending = null
        withContext(Dispatchers.IO) { c.disconnect() }
    }

    // A server that doesn't answer must not hold back what is on the device.
    // Once it answers, a large library may take its time.
    private suspend fun watchStart(c: Client, attempt: Int) {
        var answers = 0L
        var since = SystemClock.elapsedRealtime()
        while (attempt == epoch && pending === c && client == null) {
            delay(200)
            val now = SystemClock.elapsedRealtime()
            if (c.answers() != answers) {
                answers = c.answers()
                since = now
            }
            if (now - since >= if (answers == 0L) 3_000 else 10_000) {
                ordered.withLock { showSaved(attempt) }
                return
            }
        }
    }

    // Caller holds ordered, like everything that replaces the client.
    private suspend fun showSaved(attempt: Int): Boolean {
        if (attempt != epoch || client != null) return false
        val opened =
            withContext(Dispatchers.IO) {
                runCatching {
                    val local = checkNotNull(Mobile.openSaved(directory))
                    local to Shelf(JSONObject(local.view()))
                }.getOrNull()
            } ?: return false
        if (attempt != epoch) {
            withContext(Dispatchers.IO) { opened.first.disconnect() }
            return false
        }
        busy = false
        restoring = false
        recovery = ""
        publish(opened.first, opened.second)
        return true
    }

    // Never load a catalog that couldn't be shown right away.
    private val eligible: Boolean
        get() =
            offline && foreground && !busy && !blocked && !playing && holds == 0 && unsaved.isEmpty() &&
                grant == null && upload == null && sharingReview == null && modePrompt == null &&
                confirming == null && !confirmSwitch && lockedBooks.isEmpty() &&
                route !in setOf("read", "player", "tools", "sharing") &&
                (connecting || !chosen &&
                    (current.isEmpty() || System.nanoTime() - stoppedAt > 60_000_000_000))

    private fun nudge() {
        nextTry = minOf(nextTry, SystemClock.elapsedRealtime())
    }

    private fun watchNetwork(context: Context) {
        val network = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        network.registerDefaultNetworkCallback(
            object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Connection) {
                    scope.launch { nudge() }
                }
            }
        )
    }

    private fun watchSaved(local: Client) {
        tryDelay = 30_000
        nextTry = SystemClock.elapsedRealtime() + tryDelay
        scope.launch {
            while (client === local) {
                delay(1_000)
                if (client !== local) break
                if (local.sessionEnded()) logout("Your session ended. Sign in again.")
                else if (remembered && eligible && SystemClock.elapsedRealtime() >= nextTry) connect()
            }
        }
    }

    // The offline library stays open until the new one is complete.
    private fun connect() {
        // An attempt that is already running answers for this one too.
        if (trying || pending != null) return
        trying = true
        scope.launch {
            try {
                attempt()
            } finally {
                trying = false
            }
        }
    }

    private suspend fun attempt() {
        val attempt = epoch
        val local = client
        val store = sessions ?: return
        nextTry = SystemClock.elapsedRealtime() + tryDelay
        val saved = withContext(Dispatchers.IO) { runCatching { Mobile.restore(store, Network()) } }
        val c = saved.getOrNull()
        if (attempt != epoch || client !== local) {
            withContext(Dispatchers.IO) { c?.disconnect() }
            return
        }
        if (c == null) {
            if (saved.isSuccess) remembered = false
            else if (connecting) error = "Couldn’t open your saved sign-in. Unlock your device and try again."
            connecting = false
            return
        }
        if (needsNetwork(c)) {
            drop(c)
            askNetwork = connecting
            connecting = false
            return
        }
        pending = c
        val result = load(c)
        if (attempt == epoch && pending === c) swap(c, result)
    }

    private suspend fun load(c: Client) =
        withContext(Dispatchers.IO) {
            runCatching { c.openLibrary().takeIf { it.isNotEmpty() }?.let { Shelf(JSONObject(it)) } }
        }

    private suspend fun swap(c: Client, result: Result<Shelf?>) {
        val attempt = epoch
        val local = client
        val asked = connecting
        if (local == null || result.getOrNull() == null) {
            // A server that answers but can't deliver gets more time.
            nextTry = SystemClock.elapsedRealtime() + tryDelay
            if (c.answers() > 0) tryDelay = minOf(tryDelay * 2, 600_000)
            connecting = false
            if (asked) error = result.exceptionOrNull()?.message
                ?: "Your library is still updating. Try again in a moment."
            drop(c)
            return
        }
        if (!eligible) {
            nextTry = SystemClock.elapsedRealtime()
            connecting = false
            drop(c)
            return
        }
        // Queue the last place first. From then on nothing new may start.
        service?.pause()
        busy = true
        ordered.withLock {
            if (attempt != epoch || client !== local) return
            connecting = false
            if (!local.canLeaveLibrary()) {
                busy = false
                confirmSwitch = asked
                drop(c)
                return
            }
            service?.clear()
            current = ""
            pending = null
            val opened =
                withContext(Dispatchers.IO) {
                    runCatching {
                        c.enableDownloads(directory)
                        // Places reached offline are laid over the new list.
                        Shelf(JSONObject(c.view()))
                    }.onFailure { c.disconnect() }
                }
            if (attempt != epoch) {
                withContext(Dispatchers.IO) { c.disconnect() }
                return
            }
            busy = false
            val listing = opened.getOrNull()
            if (listing == null) {
                error = opened.exceptionOrNull()?.message ?: "Couldn’t save on this device."
                if (local.accessEnded()) {
                    // This device may no longer show the old list.
                    val issue = error
                    reset("", erase = false, detach = true)
                    restoring = true
                    recovery = issue
                }
                return
            }
            if (selected.isNotEmpty() && selected !in listing.books) {
                selected = ""
                if (route == "book") route = "home"
            }
            visited.removeAll { it.id !in listing.books }
            browser.keepFilters(listing)
            opened(c, listing)
            withContext(Dispatchers.IO) { local.disconnect() }
        }
    }

    // An online library is on screen.
    private fun opened(c: Client, listing: Shelf) {
        restoring = false
        remembered = sessions != null
        checkSignIn()
        if (c.storagePaused())
            error = "Downloads are paused. You can still stream. Check Downloads in Account."
        publish(c, listing)
        pendingChoice = c.pendingDecision()
        watchAccess(c)
        if (foreground) noteUse(entry = true)
        readPreferences()
    }

    fun reconnect() {
        val local = client ?: return
        if (busy || connecting || !local.offline()) return
        if (!remembered) {
            leaveDownloads()
            return
        }
        if (blocked || unsaved.isNotEmpty()) {
            confirmSwitch = true
            return
        }
        service?.pause()
        error = ""
        chosen = false
        connecting = true
        nudge()
        connect()
    }

    fun networkAnswer(granted: Boolean) {
        askNetwork = false
        if (granted) reconnect()
        else error = "Allow nearby devices in Android settings to connect to your local Pagehound server."
    }

    val offline
        get() = client?.offline() == true

    var confirming by mutableStateOf<Int?>(null)

    fun requestExit() {
        if (busy) return
        val attempt = epoch
        scope.launch {
            val (empty, count) =
                withContext(Dispatchers.IO) {
                    val pending = Mobile.unsyncedCount(directory).toInt()
                    Mobile.maySkipRemovalPrompt(directory) to
                        if (pending == 0 && sessions?.hasHeldPlaces() == true) 1 else pending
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
                    val previous = client
                    val (c, list) =
                        withContext(Dispatchers.IO) {
                            previous?.saveLibrary()
                            val local = checkNotNull(Mobile.openSaved(directory))
                            local to Shelf(JSONObject(local.view()))
                        }
                    if (attempt != epoch) {
                        withContext(Dispatchers.IO) { c.close() }
                        return@withLock
                    }
                    logout(detach = true)
                    chosen = previous != null
                    publish(c, list)
                } catch (e: Exception) {
                    if (attempt == epoch) {
                        busy = false
                        error = e.message ?: "Couldn’t open your saved library."
                    }
                }
            }
        }
    }

    fun leaveDownloads(expired: Boolean = false, discard: Boolean = false) {
        val c = client ?: return
        if (busy) return
        if (c.sessionEnded()) {
            logout("Your session ended. Sign in again.")
            return
        }
        if (!discard) service?.pause()
        busy = true
        scope.launch {
            ordered.withLock {
                if (client !== c) return@withLock
                if (expired || c.accessEnded() || discard || c.canLeaveLibrary()) {
                    // The server is answering, so go on with it at once.
                    val answered = expired && pending != null
                    logout(
                        if (expired && !remembered) "Sign in to renew offline access." else "",
                        detach = true,
                    )
                    // Expiration is a passive event, even if the reader is visible.
                    if (expired && remembered && !answered) {
                        restoring = true
                        recovery = "Reconnect to renew offline access."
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
    var reviewBack: (() -> Unit)? = null
    var returnTo by mutableStateOf("book")
    private val unsaved = androidx.compose.runtime.mutableStateMapOf<String, String>()
    val unconfirmed
        get() = unsaved.values.sorted().joinToString("\n")

    private var epoch by mutableIntStateOf(0)
    // Views belong to a sign-in and survive a reconnection. Whatever uses the
    // client restarts with it.
    val visit get() = epoch
    var clientEpoch by mutableIntStateOf(0)
        private set

    private var downloadOrigin = "account"

    fun showDownloads() {
        downloadOrigin = route
        route = "downloads"
    }

    private data class BookVisit(val id: String, val expanded: Boolean)
    private val visited = ArrayDeque<BookVisit>()
    var synopsisExpanded by mutableStateOf(false)

    // Opening a shared alternative from a private shelf must leave the
    // original Library selection intact for Back.
    fun scopeFor(id: String): CatalogScope {
        val book = shelf?.books?.get(id) ?: return browser.filter
        return browser.filter.takeIf { it.includes(book) } ?: CatalogScope()
    }

    fun open(b: Book, related: Boolean = false) {
        if (related && route == "book") {
            if (visited.size >= 64) visited.removeFirst()
            visited.addLast(BookVisit(selected, synopsisExpanded))
        } else visited.clear()
        synopsisExpanded = false
        selected = b.id
        route = "book"
    }

    fun openLibrary() {
        if ((route != "read" && route != "player") || lockedBooks.isNotEmpty()) return
        visited.clear()
        browser.select("Library")
        returnTo = "home"
        route = "home"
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
            "sharing" -> leaveSharing()
            "tools" -> if (!toolBusy) reviewBack?.invoke() ?: finishTools()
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
                    "return",
                    "keep",
                    "accept",
                )
        val filter = if (route == "book") scopeFor(selected) else browser.filter
        perform(
            reload = moving,
            write = true,
            editions = if (moving || action == "metadata") listOf(id) else emptyList(),
            done = done,
        ) {
            it.manageScoped(action, id, value, extra, base, filter.branch, filter.audience)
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
        if (busy || blocked || upload != null || target == "/upload" && pendingChoice.isNotEmpty()) return
        val switching = grant != null
        if (!switching) toolOrigin = route
        grant = null
        reviewBack = null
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

    // Previewing a share is ordinary navigation. In particular it must not
    // acquire a tools grant, which suspends playback saves and access polling.
    var sharingReview by mutableStateOf<JSONObject?>(null)
    private var sharingOrigin = "home"
    val notices get() = LibraryNotices(error, unconfirmed, blocked, pendingChoice.isNotEmpty(), route)

    fun sharing(item: String = "", series: String = "", action: String = "share", canWithdraw: Boolean = false) {
        if (offline || busy || blocked || grant != null || pendingChoice.isNotEmpty()) return
        sharingOrigin = route
        sharingReview = JSONObject().put("share", item).put("series", series)
            .put("seriesName", browser.page.title.takeIf { browser.page.group == series && series.isNotEmpty() })
            .put("action", action).put("canWithdraw", canWithdraw)
        route = "sharing"
    }

    fun leaveSharing(openID: String = "") {
        if (busy || route != "sharing") return
        sharingReview = null
        route = browser.filter.afterSharing(sharingOrigin, shelf?.books?.get(selected))
        if (sharingOrigin == "book" && route == "home") {
            selected = ""
            visited.clear()
        }
        shelf?.books?.get(openID)?.let { open(it) }
    }

    fun confirmSharing(request: JSONObject, decision: String, destination: String) {
        if (sharingReview !== request || route != "sharing" || blocked || pendingChoice.isNotEmpty()) return
        var confirmed = false
        perform(reload = true, write = true, keepReview = true, done = {
            artRevision++
            leaveSharing()
        }, reportFailure = { c, issue ->
            when {
                confirmed || blocked -> {
                    leaveSharing()
                    failure(c, issue)
                }
                c.pendingDecision().isNotEmpty() -> leaveSharing()
                sharingReview === request -> {
                    sharingReview = JSONObject(request.toString()).put("destination", destination).put("failure",
                        issue.message ?: "Couldn’t confirm this change. Review it again.")
                }
                else -> failure(c, issue)
            }
        }) {
            check(it.canLeaveLibrary()) { "Progress could not be saved. Review before refreshing." }
            it.confirmSharing(decision)
            confirmed = true
            it.reload()
        }
    }

    fun finishTools(message: String = "", openID: String = "") {
        if (grant == null || toolBusy) return
        val transfer = upload
        upload = null
        grant = null
        reviewBack = null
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
                else if (toolOrigin == "book" && shelf?.books?.get(selected)?.let(browser.filter::includes) == true)
                    route = toolOrigin
                shelf?.books?.get(openID)?.let { open(it) }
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
                waveChecks++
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
            val result = load(c)
            if (attempt != epoch || pending !== c) return@launch
            val first = ordered.withLock {
                if (attempt != epoch || pending !== c) return@launch
                (client == null).also { if (it) openFirst(c, result, attempt) }
            }
            // The saved library opened while this one was loading.
            if (!first) swap(c, result)
        }
    }

    private suspend fun openFirst(c: Client, result: Result<Shelf?>, attempt: Int) {
        val listing = result.getOrNull()
        if (listing == null) {
            val issue = result.exceptionOrNull()
            if (c.closed()) {
                logout(issue?.message ?: "Couldn’t load the library.")
                return
            }
            if (restoring && showSaved(attempt)) {
                if (c.answers() > 0) tryDelay = 60_000
                drop(c)
                return
            }
            if (attempt != epoch) return
            busy = false
            when {
                restoring -> recovery = issue?.let { it.message ?: "Couldn’t reach Pagehound. Try again." }
                    ?: "Your library is still updating. Try again in a moment."
                issue != null -> logout(issue.message ?: "Couldn’t load the library.")
                else -> {
                    retryUntil = SystemClock.elapsedRealtime() + 300_000L
                    scope.launch {
                        delay(300_000L)
                        expireRetry()
                    }
                }
            }
            return
        }
        // The cancelable login ended at the epoch check above.
        // Do not touch another account's downloads before then.
        val resumed = restoring
        pending = null
        val attached =
            withContext(Dispatchers.IO) {
                runCatching {
                    c.enableDownloads(directory)
                    if (!resumed) sessions?.remember(c)
                    // Continue where this device left off.
                    if (c.continuesOffline()) Shelf(JSONObject(c.view())) else listing
                }.onFailure { if (resumed) c.disconnect() else c.close() }
            }
        val issue = attached.exceptionOrNull()
        if (attempt != epoch) {
            withContext(Dispatchers.IO) { c.disconnect() }
            return
        }
        busy = false
        when {
            issue == null -> opened(c, attached.getOrThrow())
            // Attaching downloads failed and detached the temporary client.
            // Retry from the still valid saved login.
            restoring -> recovery = issue.message ?: "Couldn’t reach Pagehound. Try again."
            else -> logout(issue.message ?: "Couldn’t load the library.")
        }
    }

    // Playback can outlive the activity. Poll even if the player is using
    // a saved copy and no range request would otherwise detect revocation.
    private fun watchAccess(c: Client) {
        scope.launch {
            while (client === c) {
                delay(20_000)
                if (client !== c || busy || grant != null || blocked || !foreground && !playing) continue
                val reading = if (route == "read") selected else ""
                val audio = current
                withContext(Dispatchers.IO) { c.checkLibraryAccessFor(reading, audio) }
                if (client !== c) break
                if (c.closed()) logout("Your session ended. Sign in again.")
                else {
                    checkAccess(c)
                    waveChecks++
                }
            }
        }
    }

    fun checkAccess(c: Client) {
        if (client !== c || !c.accessChanged() || accessLost || busy) return
        accessLost = true
        sharingReview = null
        modePrompt = null
        blocked = true
        service?.clear()
        current = ""
        selected = ""
        browser = BrowseState()
        visited.clear()
        route = "home"
        service?.changed()
        if (grant != null) {
            toolBusy = false
            finishTools()
        } else refresh()
    }

    fun resolveChoice(retry: Boolean) {
        if (!notices.showRetry || offline || accessLost || busy || grant != null) return
        retryFailed = false
        var item = ""
        var warning: Exception? = null
        perform(reload = true, reportFailure = { c, issue ->
            if (!retry || blocked || c.pendingDecision().isEmpty() || !c.canLeaveLibrary()) failure(c, issue)
            else retryFailed = true
        }, done = {
            if (warning != null) error = warning?.message ?: "Pagehound couldn’t confirm this change."
            else shelf?.books?.get(item)?.let { open(it) }
        }) {
            check(it.canLeaveLibrary()) { "Progress could not be saved. Review before refreshing." }
            try {
                if (retry) item = it.retryDecision() else it.discardDecision()
            } catch (failure: Exception) {
                // A rejected receipt may describe a successful earlier save.
                // Publish a fresh shelf normally, preserving the original warning.
                if (!retry || !it.needsReload() || it.accessChanged() || it.closed()) throw failure
                warning = failure
            }
            try {
                it.reload()
            } catch (failure: Exception) {
                throw warning ?: failure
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
        connecting = false
        askNetwork = false
        chosen = false
        savedAt = 0
        toolBusy = false
        accessLost = false
        pendingChoice = ""
        retryFailed = false
        sharingReview = null
        epoch++
        clientEpoch++
        val transfer = upload
        upload = null
        grant = null
        reviewBack = null
        preferences = null
        browser = BrowseState()
        type = TypographyChoice()
        unsaved.clear()
        val old = listOfNotNull(client, pending)
        retryUntil = null
        pending = null
        client = null
        appearance = Appearance()
        service?.clear()
        shelf = null
        current = ""
        at = 0.0
        along = false
        lockedBooks = emptySet()
        modePrompt = null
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
                    sessions?.removeDownloads() ?: old.firstOrNull()?.eraseDownloads()
                }.exceptionOrNull()
                withContext(Dispatchers.Main) {
                    busy = false
                    if (issue != null) error = "Couldn’t remove downloads."
                }
            }
            transfer?.close()
            old.forEach { if (detach) it.disconnect() else it.close() }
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
        editions: List<String> = emptyList(),
        discard: Boolean = false,
        done: () -> Unit = {},
        failed: () -> Unit = {},
        keepReview: Boolean = false,
        reconcileOnFailure: Boolean = false,
        reportFailure: ((Client, Exception) -> Unit)? = null,
        lockPlaces: Set<String> = emptySet(),
        afterDrain: ((Shelf) -> Unit)? = null,
        task: (Client) -> Unit,
    ) {
        val c = client ?: return
        if (busy || grant != null || blocked && !discard) return
        val reviewed = shelf
        if (lockPlaces.isNotEmpty() && lockedBooks.isNotEmpty()) return
        if (reload) {
            if (!discard) service?.pause()
            service?.clear()
            current = ""
            if (!keepReview) {
                route = "home"
                sharingReview = null
            }
            busy = true
        }
        // The pause above queues the last playback save before the lock
        // starts rejecting new observations.
        if (lockPlaces.isNotEmpty()) lockedBooks = lockPlaces
        scope.launch {
            ordered.withLock {
                if (client !== c) return@withLock
                if (blocked && !discard) {
                    if (reload) busy = false
                    if (lockPlaces.isNotEmpty()) lockedBooks = emptySet()
                    return@withLock
                }
                try {
                    // Earlier saves may advance the playhead. A new edition or
                    // audience must never inherit a queued action.
                    check(editions.all { reviewed?.samePair(it, shelf) == true }) {
                        "The editions changed. Review the book again."
                    }
                    if (afterDrain != null) {
                        check(lockPlaces.none { it in unsaved }) { "Save your place before continuing." }
                        afterDrain(checkNotNull(shelf))
                    }
                    val next =
                        withContext(Dispatchers.IO) {
                            task(c)
                            Shelf(JSONObject(c.view()))
                        }
                    if (client !== c) return@withLock
                    val prior = shelf?.books?.get(current)
                    val result = next.books[current]
                    if (c.accessChanged()) return@withLock
                    if (reload && shelf?.books?.keys?.any { it !in next.books } == true) {
                        browser = BrowseState()
                        visited.clear()
                        selected = ""
                        artRevision++
                    }
                    shelf = next
                    accessLost = false
                    if (lockPlaces.isNotEmpty()) lockedBooks = emptySet()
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
                    // A rejected cancellation can still have refreshed the job in Go.
                    if ((reload || reconcileOnFailure) && client === c && !c.needsReload() && !c.closed()) {
                        val reconciled = withContext(Dispatchers.IO) { Shelf(JSONObject(c.view())) }
                        if (client === c) shelf = reconciled
                    }
                    if (client === c && c.needsReload()) {
                        blocked = true
                        service?.pause()
                    }
                    if (client === c) {
                        if (reload) busy = false
                        failed()
                        if (reportFailure != null && !c.closed()) reportFailure(c, e)
                        else failure(c, e)
                    }
                } finally {
                    if (client === c && lockedBooks === lockPlaces) lockedBooks = emptySet()
                    if (reload && client === c) {
                        busy = false
                        pendingChoice = c.pendingDecision()
                        if (pendingChoice.isEmpty()) retryFailed = false
                    }
                    checkAccess(c)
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
        done: () -> Unit = {},
    ) {
        // Pair changes replace the catalog. Drain playback against its original
        // revisions, then stop it before installing anyone else's newer places.
        val pairing = kind == "join" || kind == "separate"
        if (blocked || busy || grant != null || id in lockedBooks) return
        // Capture on the main thread before waiting for earlier saves.
        val book = shelf?.books?.get(id)
        val audio = book?.takeIf { kind == "place" && it.audio }
        // Drain narration before the final paragraph so a late playhead
        // cannot supersede the completed reading observation.
        val finishing = if (kind == "place" && value == "finished" && book?.audio == false)
            setOf(id, book.pair).filter(String::isNotEmpty).toSet() else emptySet()
        if (finishing.isNotEmpty() && lockedBooks.isNotEmpty()) return
        if (current in finishing) {
            service?.pause()
            service?.clear()
            current = ""
        }
        perform(
            reload = pairing,
            lockPlaces = finishing,
            write = true,
            source = if (kind == "place") id else null,
            editions = if (kind == "join") listOf(id, value) else listOf(id),
            done = {
                if (kind == "place" && id in unsaved && client?.failedPlace(id) == false)
                    unsaved.remove(id)
                done()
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

    fun analyze(book: Book, action: String, done: () -> Unit = {}) {
        if (!book.sameEdition(shelf?.books?.get(book.id))) return
        val job = book.job
        perform(write = true, editions = listOf(book.id), done = done, failed = done, reconcileOnFailure = true) {
            it.analysisAction(book.id, action, job?.optString("ID").orEmpty(), job?.optLong("Revision") ?: 0)
        }
    }

    fun progress(book: Book, action: ProgressAction, other: Book?) {
        if (blocked || busy || grant != null || lockedBooks.isNotEmpty()) return
        val reviewed = shelf ?: return
        fun unchanged(b: Book): Boolean {
            val now = reviewed.books[b.id] ?: return false
            return b.sameEdition(now) && b.place.optLong("Revision") == now.place.optLong("Revision")
        }
        if (!unchanged(book) || action.both && other == null || other != null && !unchanged(other)) {
            error = "The editions changed. Review the book again."
            return
        }
        val drain = book.progressDrain(current)
        val interrupted = current.takeIf {
            drain.reload && playing && it.isNotEmpty() && it != book.id && it != book.pair
        }
        val previousSpeed = speed
        if (!drain.reload && current in drain.locked) {
            service?.pause()
            service?.clear()
            current = ""
        }
        val filter = scopeFor(book.id)
        var base = 0L
        var otherBase = 0L
        var otherGeneration = ""
        perform(
            reload = drain.reload, keepReview = true,
            write = true, editions = listOf(book.id), lockPlaces = drain.locked,
            done = {
                // Resume from the reloaded position only. A replacement book
                // or a revoked recording must never inherit the old player.
                if (interrupted != null && current.isEmpty() && reviewed.samePair(interrupted, shelf)) {
                    shelf?.books?.get(interrupted)?.takeUnless { it.finished || it.held }?.let {
                        service?.start(it, null)
                        service?.speed(previousSpeed)
                    }
                }
            },
            afterDrain = { drained ->
                check(!drain.reload || unsaved.isEmpty()) { "Save your place before continuing." }
                val edition = drained.books.getValue(book.id)
                val mate = drained.books[book.pair]
                check(edition.progressV1 == book.progressV1 &&
                    action in drained.progressOptions(edition, offline)) {
                    "The saved places changed. Review the book again."
                }
                base = edition.place.getLong("Revision")
                otherBase = mate?.place?.getLong("Revision") ?: 0
                otherGeneration = mate?.generation.orEmpty()
            },
        ) {
            if (book.progressV1)
                it.progress(book.id, action.action, action.both, book.generation,
                    book.raw.getLong("PairRevision"), base, otherBase, otherGeneration)
            else
                it.manageScoped(action.legacy, book.id, "", "", base, filter.branch, filter.audience)
        }
    }

    fun switchMode(e: Book, a: Book, target: Mode, decision: Move? = null, prompt: ModePrompt? = null) {
        if (blocked || busy || grant != null || lockedBooks.isNotEmpty()) return
        val snapshot = shelf ?: return
        if (!e.sameEdition(snapshot.books[e.id]) || !a.sameEdition(snapshot.books[a.id]) ||
            prompt?.validFor(snapshot) == false) {
            error = "The editions changed. Review the book again."
            return
        }
        if (target == Mode.LISTEN && playing && current == a.id && prompt == null) {
            listen(a)
            return
        }
        val origin = route
        val visit = selected
        val reading = origin == "read"
        val listening = origin == "player" || current == a.id && playing
        if (current == a.id) service?.pause()
        var ask: ModePrompt? = null
        lateinit var page: Book
        lateinit var audio: Book
        perform(
            write = true, source = e.id, editions = listOf(e.id),
            lockPlaces = setOf(e.id, a.id),
            afterDrain = { drained ->
                check(prompt?.validFor(drained) != false) { "The saved places changed. Try again." }
                page = drained.books.getValue(e.id)
                audio = drained.books.getValue(a.id)
            },
            done = {
                if (route != origin || selected != visit || origin == "player" && current != a.id) return@perform
                if (ask != null) {
                    modePrompt = ask
                    return@perform
                }
                val s = shelf ?: return@perform
                val text = s.books.getValue(e.id)
                val recording = s.books.getValue(a.id)
                when (target) {
                    Mode.READ -> read(text)
                    Mode.LISTEN -> listen(recording)
                    Mode.ALONG -> {
                        read(text, along = true)
                        listen(recording, stay = true)
                    }
                }
            },
        ) { client ->
            val ready = client.canFollow(e.id)
            check(ready || target != Mode.ALONG) { "Check Read Along settings for this book." }
            if (!ready || decision == Move.NONE) return@perform
            val choices = if (decision == null) client.alongChoices(e.id).toInt() else 0
            val move = decision ?: modeMove(target, page, audio, choices, reading, listening)
            check(target != Mode.ALONG || canStartAlong(page, audio, choices, move, client.offline())) {
                "There’s no matching passage here. Try another position."
            }
            when (move) {
                Move.ASK -> ask = ModePrompt(target, page, audio, choices)
                Move.FROM_TEXT -> client.startAlong(e.id, true)
                Move.FROM_AUDIO -> client.startAlong(e.id, false)
                Move.NONE -> Unit
            }
        }
    }

    fun read(b: Book, spine: Int? = null, paragraph: Int? = null, along: Boolean = false) {
        if (busy || blocked || grant != null || !b.ready) return
        if (route != "player" && route != "read") returnTo = if (route == "book") "book" else "home"
        noteUse()
        if (!along && current == b.pair) service?.pause()
        this.along = along
        type.menu = ""
        selected = b.id
        saveJump = spine != null
        section = spine ?: b.resumeSpine
        para = paragraph ?: b.resumeParagraph
        route = "read"
    }

    fun listen(b: Book, position: Double? = null, stay: Boolean = false) {
        if (blocked || busy || grant != null || !b.ready) return
        val owner =
            service
                ?: run {
                    error = "The player is starting. Try again."
                    return
                }
        noteUse()
        if (current != b.id || position != null) owner.start(b, position) else owner.resume()
        if (!stay) {
            if (route != "player" && route != "read") returnTo = if (route == "book") "book" else "home"
            along = false
            route = "player"
        }
    }
}
