package codes.noli.pagehound

import org.json.JSONObject

internal val Book.finished get() = place.optBoolean("Finished")
internal val Book.progressV1 get() = raw.optBoolean("ProgressActionsV1")
internal val Book.held get() = raw.optBoolean("MigrationHeld") ||
    raw.optBoolean("ListeningHeld") || raw.list("Held").isNotEmpty()

// Use Pagehound's end window even if the reader changed completion status.
internal val Book.resumeSeconds get() = if (seconds >= duration ||
    duration > 15 && duration - seconds <= 10
) 0.0 else seconds
internal val Book.resumeSpine get() = if (finished && !place.optBoolean("Manual")) 0 else place.optInt("Spine")
internal val Book.resumeParagraph get() = if (finished && !place.optBoolean("Manual")) 0 else place.optInt("Paragraph")
internal val Book.started get() = if (audio) resumeSeconds > 0 else resumeSpine > 0 || resumeParagraph > 0
internal val Book.hasProgress get() = finished || seconds > 0 || place.optInt("Spine") > 0 ||
    place.optInt("Paragraph") > 0
internal fun Book.companion(other: Book?) =
    other != null && pair == other.id && id == other.pair && audio != other.audio

// Legacy management reloads every place. A playing book outside this pair
// must drain against its current timeline before that catalog is installed.
internal data class ProgressDrain(val reload: Boolean, val locked: Set<String>)

internal fun Book.progressDrain(current: String) = ProgressDrain(
    reload = !progressV1,
    locked = buildSet {
        add(id)
        if (pair.isNotEmpty()) add(pair)
        if (!progressV1 && current.isNotEmpty()) add(current)
    },
)

internal data class ProgressAction(val action: String, val both: Boolean = false) {
    val label get() = when (action) {
        "finish" -> if (both) "Mark both editions finished" else "Mark finished"
        "unfinished" -> if (both) "Mark both editions unfinished" else "Mark unfinished"
        else -> if (both) "Reset both editions" else "Reset progress"
    }
    val legacy get() = if (both) action + "Both" else action

    fun confirmation(book: Book, other: Book?): String {
        val subject = when {
            !both || other == null -> "the ${book.format.lowercase()} “${book.title}”"
            book.title == other.title -> "the ebook and audiobook of “${book.title}”"
            else -> "the ${book.format.lowercase()} “${book.title}” and the ${other.format.lowercase()} “${other.title}”"
        }
        if (action == "reset") return "Reset progress for $subject on every device? Bookmarks will stay."
        val status = if (action == "finish") "finished" else "unfinished"
        val question = "Mark $subject $status?"
        if (book.progressV1 || action == "unfinished") return question
        return when {
            both -> "$question This server can move playback to the end."
            book.audio && other != null -> "$question Playback will move to the end and the ebook may also finish."
            book.audio -> "$question Playback will move to the end."
            other != null -> "$question This server may also finish the audiobook."
            else -> question
        }
    }
}

internal fun Shelf.progressOptions(book: Book, offline: Boolean): List<ProgressAction> {
    val other = books[book.pair]
    val paired = book.companion(other)
    if (!book.audio && !download || offline && (!book.progressV1 || book.pair.isNotEmpty() && !paired))
        return emptyList()
    if (book.pair.isNotEmpty() && !paired && !book.progressV1) return emptyList()
    if (other != null && (!paired || book.progressV1 != other.progressV1)) return emptyList()
    if (book.progressV1 && (book.held || other?.held == true)) return emptyList()
    return buildList {
        if (book.progressV1 || book.audio || !book.place.isNull("Spine"))
            add(ProgressAction(if (book.finished) "unfinished" else "finish"))
        if ((book.progressV1 || book.pair.isEmpty()) && book.hasProgress)
            add(ProgressAction("reset"))
        // A paired reset on an older server is available only through the
        // explicit pair command, with both editions in the visible scope.
        if (other != null && !book.audio && !book.held && !other.held) {
            if (!book.finished && !other.finished && (book.progressV1 || !book.place.isNull("Spine")))
                add(ProgressAction("finish", both = true))
            if (book.progressV1 && book.finished && other.finished)
                add(ProgressAction("unfinished", both = true))
            if (book.hasProgress || other.hasProgress) add(ProgressAction("reset", both = true))
        }
    }
}

internal enum class Mode(val label: String, val icon: Int) {
    READ("Read", R.drawable.read_book),
    LISTEN("Listen", R.drawable.headphones),
    ALONG("Read Along", R.drawable.narration),
}

internal val followOptions = listOf(
    "ask" to "Ask me", "together" to "Keep together", "apart" to "Keep separate",
)

internal enum class Move { NONE, FROM_TEXT, FROM_AUDIO, ASK }

internal fun canStartAlong(e: Book, a: Book, choices: Int, move: Move, offline: Boolean): Boolean =
    offline || e.raw.optBoolean("Tied") && a.raw.optBoolean("Tied") ||
        !e.started && !a.started || choices == 4 || move != Move.NONE

// Only offer a move verified by the client. Switching to one format can
// preserve its own position. Read Along needs a single starting passage.
internal fun modeMove(target: Mode, e: Book, a: Book, choices: Int, reading: Boolean, listening: Boolean): Move {
    if (choices == 0 || e.raw.optString("Follow") == "apart") return Move.NONE
    val text = choices and 1 != 0 && e.started
    val audio = choices and 2 != 0 && a.started
    val from = when (target) {
        Mode.READ -> if (audio) Move.FROM_AUDIO else Move.NONE
        Mode.LISTEN -> if (text) Move.FROM_TEXT else Move.NONE
        Mode.ALONG -> when {
            listening && a.started -> if (audio) Move.FROM_AUDIO else Move.NONE
            reading && e.started -> if (text) Move.FROM_TEXT else Move.NONE
            a.started && (!e.started || a.played > e.played) -> if (audio) Move.FROM_AUDIO else Move.NONE
            text -> Move.FROM_TEXT
            else -> Move.NONE
        }
    }
    if (from == Move.NONE) return from
    // Read and Listen can keep their own place. Read Along requires a
    // verified match in both directions to offer a choice between places.
    if (e.started && a.started && e.raw.optString("Follow") == "ask" &&
        (target != Mode.ALONG || text && audio)) return Move.ASK
    // The current format takes precedence over an older, separate place.
    if (e.started && a.started && !reading && !listening &&
        (target == Mode.READ && e.played >= a.played || target == Mode.LISTEN && a.played >= e.played))
        return Move.NONE
    return from
}

internal val Book.analysisActive get() =
    job?.optString("State") in listOf("queued", "running", "requested", "stopping", "paused")

internal fun analysisStatus(state: String, cause: String = "") = when (state) {
    "requested" -> "Awaiting approval"
    "queued" -> "Waiting to start"
    "running" -> "Matching narration"
    "paused" -> "Paused"
    "complete" -> "Ready"
    "failed" -> if (cause == "mismatch") "Edition mismatch" else "Needs attention"
    "canceled" -> "Canceled"
    "stopping" -> "Canceling"
    else -> "Needs attention"
}

internal fun Book.matchesActivity(row: JSONObject): Boolean {
    val j = job ?: return false
    return !audio && row.optString("Kind") == "align" && !row.optBoolean("Expired") &&
        row.optString("Item") == pair && row.optString("Ebook") == id &&
        row.optString("ID").isNotBlank() && row.optString("ID") == j.optString("ID") &&
        row.optLong("Revision", -1) >= 0 && row.optLong("Revision", -1) == j.optLong("Revision", -1) &&
        row.optString("State") == j.optString("State")
}

internal fun Shelf.analysisOptions(e: Book, a: Book): List<String> {
    val j = e.job
    val options = when (j?.optString("State")) {
        null, "canceled" -> listOf("start")
        "running", "queued" -> listOf("pause", "cancel")
        "paused" -> listOf("resume", "cancel")
        "failed" -> if (j.optString("Cause") == "mismatch") listOf("again") else listOf("retry", "again")
        "requested" -> listOf("approve", "cancel")
        "complete" -> listOf("again")
        else -> emptyList()
    }
    return options.filter { allowsAnalysis(e, a, it) }
}

internal data class ModePrompt(val target: Mode, val e: Book, val a: Book, val choices: Int) {
    fun validFor(s: Shelf): Boolean {
        fun unchanged(b: Book): Boolean {
            val latest = s.books[b.id] ?: return false
            return b.sameEdition(latest) && b.place.optLong("Revision") == latest.place.optLong("Revision") &&
                b.raw.optLong("FollowRevision") == latest.raw.optLong("FollowRevision") &&
                b.raw.optString("MapID") == latest.raw.optString("MapID")
        }
        return unchanged(e) && unchanged(a)
    }
}
