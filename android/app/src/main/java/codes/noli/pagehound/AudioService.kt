@file:androidx.annotation.OptIn(androidx.media3.common.util.UnstableApi::class)

package codes.noli.pagehound

import android.net.Uri
import androidx.media3.common.*
import androidx.media3.datasource.*
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.session.*
import androidx.media3.session.MediaSession.ControllerInfo
import androidx.media3.session.MediaSession.MediaItemsWithStartPosition
import com.google.common.util.concurrent.Futures
import java.io.IOException
import kotlinx.coroutines.*
import mobile.Client

private class Stream(private val client: Client?) : BaseDataSource(true) {
    private var source: Uri? = null
    private var bytes = ByteArray(0)
    private var cursor = 0
    private var offset = 0L
    private var left = 0L

    override fun getUri() = source

    override fun open(dataSpec: DataSpec): Long {
        transferInitializing(dataSpec)
        val uri = dataSpec.uri
        if (client == null || uri.scheme != "pagehound" || uri.pathSegments.size != 4)
            throw IOException()
        source = uri
        offset = dataSpec.position
        left = uri.lastPathSegment!!.toLong() - offset
        if (dataSpec.length != C.LENGTH_UNSET.toLong()) left = minOf(left, dataSpec.length)
        transferStarted(dataSpec)
        return left.coerceAtLeast(0)
    }

    override fun read(buffer: ByteArray, dest: Int, length: Int): Int {
        if (length == 0) return 0
        if (left <= 0) return C.RESULT_END_OF_INPUT
        if (cursor == bytes.size) {
            val p = source!!.pathSegments
            bytes =
                try {
                    client!!.audio(p[0], p[1], p[2].toLong(), offset, minOf(left, 256L * 1024))
                } catch (e: Exception) {
                    throw IOException("Stream interrupted", e)
                }
            cursor = 0
        }
        val n = minOf(length, bytes.size - cursor)
        bytes.copyInto(buffer, dest, cursor, cursor + n)
        cursor += n
        offset += n
        left -= n
        bytesTransferred(n)
        return n
    }

    override fun close() {
        if (source != null) transferEnded()
        bytes = ByteArray(0)
        cursor = 0
        source = null
    }
}

class AudioService : MediaLibraryService(), Player.Listener {
    private lateinit var session: MediaLibrarySession
    private lateinit var player: ExoPlayer
    private val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
    private var savedAt = 0L
    private var adopting = false
    private var last: Pair<String, Double>? = null
    private val lib = Library
    private val audio
        get() =
            if (lib.accessLost || lib.client?.accessChanged() != false || lib.client?.closed() == true)
                emptyList()
            else lib.shelf?.carRecordings(lib.browser.filter).orEmpty()

    override fun onCreate() {
        super.onCreate()
        player =
            ExoPlayer.Builder(this)
                .setMediaSourceFactory(
                    DefaultMediaSourceFactory(DataSource.Factory { Stream(lib.client) })
                )
                .setSeekBackIncrementMs(15000)
                .setSeekForwardIncrementMs(15000)
                .setHandleAudioBecomingNoisy(true)
                .setWakeMode(C.WAKE_MODE_NETWORK)
                .setAudioAttributes(
                    AudioAttributes.Builder()
                        .setUsage(C.USAGE_MEDIA)
                        .setContentType(C.AUDIO_CONTENT_TYPE_SPEECH)
                        .build(),
                    true,
                )
                .build()
        player.addListener(this)
        session = MediaLibrarySession.Builder(this, player, Browser()).build()
        lib.service = this
        lib.start(this)
        scope.launch {
            while (isActive) {
                if (player.isPlaying) {
                    tick()
                    if (lib.client?.accessChanged() == true) {
                        lib.client?.let { lib.checkAccess(it) }
                        delay(1000)
                        continue
                    }
                    if (lib.client?.accessEnded() == true) {
                        lib.leaveDownloads(expired = true)
                        delay(1000)
                        continue
                    }
                    if (android.os.SystemClock.elapsedRealtime() - savedAt >= 15000) save()
                }
                delay(250)
            }
        }
    }

    override fun onGetSession(controllerInfo: ControllerInfo) =
        session.takeIf { controllerInfo.isTrusted || controllerInfo.uid == applicationInfo.uid }

    private fun item(b: Book, index: Int? = null): MediaItem {
        val builder =
            MediaItem.Builder()
                .setMediaId(b.id)
                .setMediaMetadata(
                    MediaMetadata.Builder()
                        .setTitle(b.title)
                        .setArtist(b.author)
                        .setIsPlayable(true)
                        .setIsBrowsable(false)
                        .setMediaType(MediaMetadata.MEDIA_TYPE_AUDIO_BOOK)
                        .build()
                )
        if (index != null) {
            val t = b.tracks[index]
            builder
                .setUri(
                    Uri.Builder()
                        .scheme("pagehound")
                        .authority("track")
                        .appendPath(b.id)
                        .appendPath(b.generation)
                        .appendPath(index.toString())
                        .appendPath(t.getLong("Bytes").toString())
                        .build()
                )
                .setMimeType(t.getString("MIME"))
        }
        return builder.build()
    }

    private fun queue(b: Book, at: Double?): MediaItemsWithStartPosition? {
        val client = lib.client ?: return null
        if (b.id in lib.lockedBooks || lib.busy || lib.grant != null || lib.blocked || client.closed()) return null
        val seconds =
            (at ?: b.resumeSeconds).coerceIn(0.0, b.duration)
        val index = client.trackAt(b.id, seconds).toInt()
        if (index !in b.tracks.indices || client.closed()) return null
        val ms = ((seconds - b.tracks[index].getDouble("Offset")) * 1000).toLong().coerceAtLeast(0)
        return MediaItemsWithStartPosition(b.tracks.indices.map { item(b, it) }, index, ms)
    }

    private inner class Browser : MediaLibrarySession.Callback {
        private fun folder(id: String, title: String) =
            MediaItem.Builder()
                .setMediaId(id)
                .setMediaMetadata(
                    MediaMetadata.Builder()
                        .setTitle(title)
                        .setIsBrowsable(true)
                        .setIsPlayable(false)
                        .setMediaType(MediaMetadata.MEDIA_TYPE_FOLDER_AUDIO_BOOKS)
                        .build()
                )
                .build()

        private fun children(id: String): List<MediaItem> =
            when (id) {
                "root" ->
                    if (lib.client == null)
                        listOf(folder("login", "Sign in on your phone while parked"))
                    else listOf(folder("resume", "Continue listening"), folder("all", "Audiobooks"))
                "resume" ->
                    audio
                        .filter { it.played > 0 && !it.place.optBoolean("Finished") }
                        .take(12)
                        .map { item(it) }
                "all" -> audio.sortedBy { it.title }.map { item(it) }
                else -> emptyList()
            }

        private fun results(q: String) =
            audio.filter {
                q.isBlank() || it.title.contains(q, true) || it.author.contains(q, true)
            }

        private fun List<MediaItem>.page(page: Int, size: Int) =
            drop((page.toLong() * size).coerceIn(0, this.size.toLong()).toInt())
                .take(size.coerceAtLeast(0))

        override fun onGetLibraryRoot(
            s: MediaLibrarySession,
            c: ControllerInfo,
            p: LibraryParams?,
        ) = Futures.immediateFuture(LibraryResult.ofItem(folder("root", "Pagehound"), p))

        override fun onGetChildren(
            s: MediaLibrarySession,
            c: ControllerInfo,
            id: String,
            page: Int,
            size: Int,
            p: LibraryParams?,
        ) = Futures.immediateFuture(LibraryResult.ofItemList(children(id).page(page, size), p))

        override fun onGetItem(s: MediaLibrarySession, c: ControllerInfo, id: String) =
            Futures.immediateFuture(
                (children("root") + children("all") + folder("root", "Pagehound"))
                    .find { it.mediaId == id }
                    ?.let { LibraryResult.ofItem(it, null) }
                    ?: LibraryResult.ofError<MediaItem>(SessionError.ERROR_BAD_VALUE)
            )

        override fun onSearch(
            s: MediaLibrarySession,
            c: ControllerInfo,
            q: String,
            p: LibraryParams?,
        ) =
            Futures.immediateFuture(
                LibraryResult.ofVoid().also {
                    s.notifySearchResultChanged(c, q, results(q).size, p)
                }
            )

        override fun onGetSearchResult(
            s: MediaLibrarySession,
            c: ControllerInfo,
            q: String,
            page: Int,
            size: Int,
            p: LibraryParams?,
        ) =
            Futures.immediateFuture(
                LibraryResult.ofItemList(results(q).map { item(it) }.page(page, size), p)
            )

        override fun onAddMediaItems(s: MediaSession, c: ControllerInfo, items: List<MediaItem>) =
            Futures.immediateFuture<List<MediaItem>>(emptyList())

        override fun onSetMediaItems(
            s: MediaSession,
            c: ControllerInfo,
            items: List<MediaItem>,
            startIndex: Int,
            startPositionMs: Long,
        ): com.google.common.util.concurrent.ListenableFuture<MediaItemsWithStartPosition> {
            val request = items.firstOrNull()
            val b =
                request?.requestMetadata?.searchQuery?.let { results(it).firstOrNull() }
                    ?: audio.find { it.id == request?.mediaId }
            if (b == null || lib.blocked || lib.busy || lib.grant != null)
                return Futures.immediateFailedFuture(IllegalArgumentException())
            save()
            val start = when {
                lib.current != b.id -> null
                player.playbackState == Player.STATE_ENDED -> 0.0
                else -> lib.at
            }
            val requested =
                queue(b, start)
                    ?: return Futures.immediateFailedFuture(IllegalStateException("Session ended"))
            lib.noteUse()
            return Futures.immediateFuture(requested)
        }
    }

    internal fun start(b: Book, position: Double?) {
        save()
        val q = queue(b, position) ?: return
        player.setMediaItems(q.mediaItems, q.startIndex, q.startPositionMs)
        player.prepare()
        player.play()
        tick()
    }

    // The receipt already saved this position. Changing the queue without
    // seeking avoids turning it into a second direct listening observation.
    internal fun adopt(b: Book) {
        val q = queue(b, b.seconds) ?: return
        val resume = player.playWhenReady && !b.place.optBoolean("Finished")
        adopting = true
        try {
            last = b.id to b.seconds
            savedAt = android.os.SystemClock.elapsedRealtime()
            player.setMediaItems(q.mediaItems, q.startIndex, q.startPositionMs)
            player.playWhenReady = resume
            player.prepare()
            tick()
        } finally {
            adopting = false
        }
    }

    internal fun pause() {
        player.pause()
        save()
    }

    internal fun resume() {
        if (lib.current in lib.lockedBooks || lib.blocked || lib.busy || lib.grant != null || lib.client?.closed() != false) return
        if (player.playbackState == Player.STATE_ENDED) player.seekTo(0, 0)
        if (player.playbackState == Player.STATE_IDLE) player.prepare()
        player.play()
    }

    internal fun speed(rate: Float) {
        player.setPlaybackSpeed(rate)
        lib.speed = rate
    }

    internal fun seek(seconds: Double) {
        val b = lib.shelf?.books?.get(lib.current) ?: return
        val q = queue(b, seconds) ?: return
        player.seekTo(q.startIndex, q.startPositionMs)
        tick()
        save()
    }

    private fun tick() {
        val b = lib.shelf?.books?.get(player.currentMediaItem?.mediaId ?: return) ?: return
        val t = b.tracks.getOrNull(player.currentMediaItemIndex) ?: return
        lib.current = b.id
        lib.at = (t.getDouble("Offset") + player.currentPosition / 1000.0).coerceIn(0.0, b.duration)
    }

    private fun save(finish: Boolean = false) {
        if (
            adopting ||
                player.currentMediaItem == null ||
                player.currentMediaItem?.mediaId in lib.lockedBooks ||
                lib.client == null ||
                lib.blocked ||
                lib.busy
        )
            return
        tick()
        val b = lib.shelf?.books?.get(lib.current) ?: return
        val now = b.id to if (finish) b.duration else lib.at
        if ((now == last || player.playbackState == Player.STATE_ENDED) && !finish) return
        last = now
        savedAt = android.os.SystemClock.elapsedRealtime()
        lib.edit(b.id, "place", if (finish) "finished" else "", now.second)
    }

    override fun onMediaItemTransition(item: MediaItem?, reason: Int) {
        tick()
        if (reason == Player.MEDIA_ITEM_TRANSITION_REASON_AUTO) save()
    }

    override fun onPositionDiscontinuity(
        old: Player.PositionInfo,
        new: Player.PositionInfo,
        reason: Int,
    ) {
        if (reason == Player.DISCONTINUITY_REASON_SEEK) save()
    }

    override fun onIsPlayingChanged(active: Boolean) {
        if (active && player.currentMediaItem?.mediaId in lib.lockedBooks) {
            player.pause()
            return
        }
        lib.playing = active
        if (active) savedAt = android.os.SystemClock.elapsedRealtime()
        else if (player.playbackState == Player.STATE_READY) save()
    }

    override fun onPlaybackStateChanged(state: Int) {
        if (state == Player.STATE_ENDED) save(true)
    }

    override fun onPlayerError(error: PlaybackException) {
        if (lib.client?.closed() == true) lib.logout("Your session ended. Sign in again.")
        else if (lib.client?.accessChanged() == true) lib.client?.let { lib.checkAccess(it) }
        else lib.error = "Playback stopped. Check your connection and press play."
    }

    internal fun changed() {
        session.notifyChildrenChanged("root", if (lib.client == null) 1 else 2, null)
        session.notifyChildrenChanged("all", audio.size, null)
        session.notifyChildrenChanged(
            "resume",
            audio.count { it.played > 0 && !it.place.optBoolean("Finished") }.coerceAtMost(12),
            null,
        )
    }

    internal fun clear() {
        player.stop()
        player.clearMediaItems()
        last = null
        speed(1f)
    }

    override fun onDestroy() {
        save()
        scope.cancel()
        lib.service = null
        lib.current = ""
        lib.playing = false
        session.release()
        player.release()
        super.onDestroy()
    }
}
