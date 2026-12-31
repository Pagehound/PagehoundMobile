package codes.noli.pagehound

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.BatteryManager
import android.text.format.Formatter
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.*
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import codes.noli.pagehound.Library as app
import java.text.DateFormat
import java.util.Date
import kotlinx.coroutines.*
import mobile.Mobile
import org.json.JSONObject

@Composable
internal fun DownloadWorker() {
    val client = app.client ?: return
    val context = LocalContext.current.applicationContext
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(app.clientEpoch, lifecycle) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            val network =
                context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
            val power = context.getSystemService(Context.BATTERY_SERVICE) as BatteryManager
            while (isActive && app.client === client) {
                if (client.accessChanged()) {
                    app.checkAccess(client)
                    delay(1000)
                    continue
                }
                val idle = !app.playing && app.route != "read" && !app.busy && app.grant == null
                val more =
                    try {
                        withContext(Dispatchers.IO) {
                            client.checkAccess()
                            val cap = network.getNetworkCapabilities(network.activeNetwork)
                            val wifi =
                                cap?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true &&
                                    cap.hasCapability(
                                        NetworkCapabilities.NET_CAPABILITY_NOT_METERED
                                    ) &&
                                    !network.isActiveNetworkMetered
                            client.runDownloads(wifi, power.isCharging, idle)
                        }
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        if (app.client !== client) return@repeatOnLifecycle
                        if (client.accessChanged()) app.checkAccess(client)
                        else if (client.accessEnded()) {
                            if (!app.busy) {
                                app.leaveDownloads(expired = true)
                                return@repeatOnLifecycle
                            }
                        } else app.error = e.message ?: "Couldn’t save on this device."
                        delay(2000)
                        continue
                    }
                if (client.closed() && app.client === client) {
                    app.logout("Your session ended. Sign in again.")
                    return@repeatOnLifecycle
                }
                delay(if (more) 40L else 1500L)
            }
        }
    }
}

@Composable
internal fun SavedSignIn(reconnecting: Boolean = false) {
    var count by remember { mutableIntStateOf(0) }
    var canOpen by remember { mutableStateOf(false) }
    var pending by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) {
        val summary =
            withContext(Dispatchers.IO) {
                Mobile.savedCount(app.directory).toInt() to
                    Mobile.unsyncedCount(app.directory).toInt()
            }
        canOpen = withContext(Dispatchers.IO) { Mobile.canOpenSaved(app.directory) }
        count = summary.first
        pending = summary.second
    }
    if (canOpen)
        OutlinedButton({ app.useDownloads() }, Modifier.fillMaxWidth()) { Text("Open offline library") }
    if (count > 0) {
        if (!reconnecting) Hint(
            "Signing in to another account removes these downloads" +
                if (pending > 0) ". Unsynced places stay with that account." else "."
        )
    }
}

@Composable
internal fun DownloadSettings() {
    Column(
        Modifier.widthIn(max = 700.dp)
            .fillMaxWidth()
            .verticalScroll(rememberScrollState())
            .padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Heading("Downloads")
        DownloadPanel("")
    }
}

internal val JSONObject.deviceAction: ProgressAction?
    get() = optString("ProgressAction").takeIf { it in listOf("finish", "unfinished", "reset") }
        ?.let { ProgressAction(it, optBoolean("Both")) }

internal val JSONObject.canUseDevicePlace: Boolean
    get() = !optBoolean("Held") && !optBoolean("PairChanged") && !optBoolean("Unavailable")

@Composable
internal fun DownloadPanel(id: String) {
    val client = app.client ?: return
    val context = LocalContext.current
    val epoch = app.clientEpoch
    var info by remember(epoch, id) { mutableStateOf<JSONObject?>(null) }
    var selected by remember(epoch, id) { mutableStateOf<JSONObject?>(null) }
    var changes by remember { mutableIntStateOf(0) }
    var paused by remember(epoch) { mutableStateOf(client.storagePaused()) }
    var reset by remember { mutableStateOf(false) }
    LaunchedEffect(epoch, id, changes) {
        while (isActive) {
            val raw = withContext(Dispatchers.IO) { client.downloads(id) }
            paused = client.storagePaused()
            info = raw.takeIf { it.isNotEmpty() }?.let { JSONObject(it) }
            delay(1000)
        }
    }
    if (paused) {
        Text(
            "Downloads are paused. Free up space and sign in again. If the problem continues you can remove the local copies."
        )
        EdgeAction("Remove downloads") { reset = true }
        if (reset)
            Confirm(
                "Remove all downloads and unsynced places from this device and sign out?",
                { reset = false },
            ) {
                app.logout(erase = true)
            }
        return
    }
    val d = info ?: return
    val local = d.getBoolean("Offline")
    val assets = app.shelf?.downloadAssets(id, app.scopeFor(id), d.list("Assets")).orEmpty()
    fun size(n: Long) = Formatter.formatFileSize(context, n)
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (id.isEmpty()) {
            Hint(size(d.getLong("Bytes")) + " saved on this device")
            val date =
                DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT)
                    .format(Date(d.getLong("Until") * 1000))
            Hint("Offline access until $date.")
            Heading("Automatic downloads", 22)
            val prefs = d.getJSONObject("Settings")
            for ((key, name) in
                listOf(
                    "EPUB" to "EPUBs",
                    "Audio" to "Audiobooks",
                    "Timing" to "Read Along timing",
                )) {
                val on = prefs.getBoolean(key)
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(name, Modifier.weight(1f))
                    Switch(
                        on,
                        { value ->
                            app.perform(done = { changes++ }) {
                                it.setAutomatic(key.lowercase(), value)
                            }
                        },
                        Modifier.semantics { contentDescription = name },
                    )
                }
            }
            Hint("Downloads run on unmetered Wi-Fi while Pagehound is idle.")
            if (prefs.getBoolean("Timing")) Hint("Read Along timing needs both files and a charger.")
            val pending = d.list("Pending")
            if (pending.isNotEmpty()) {
                HorizontalDivider()
                Heading("Places on this device", 22)
                for (p in pending) {
                    Text(p.getString("Title"), style = MaterialTheme.typography.titleMedium)
                    val action = p.deviceAction
                    Text("This device · " + p.getString("Device"))
                    if (action != null) Text(action.label)
                    if (!local) {
                        val pairChanged = p.optBoolean("PairChanged")
                        val uncertain = p.getBoolean("Uncertain")
                        val review = p.getString("Review")
                        if (p.optBoolean("Unavailable")) {
                            EdgeAction("Discard device place") { app.resolve(p.getString("ID"), "server", review) }
                            continue
                        }
                        Text(
                            (if (uncertain) "Last confirmed · " else "Pagehound · ") +
                                p.getString("Server")
                        )
                        if (pairChanged)
                            Hint("The companion changed. Your place stays on this device.")
                        else if (p.optBoolean("Held"))
                            Hint("Pagehound can’t apply this change to the current editions. It will stay on this device.")
                        else if (p.optBoolean("AudienceChanged"))
                            Hint("This book changed libraries.")
                        else if (uncertain)
                            Hint(
                                if (p.getBoolean("Later"))
                                    "Retry the first save, then review your newer place."
                                else "Pagehound didn’t confirm the last save."
                            )
                        else if (p.getBoolean("Changed"))
                            Hint("The place on Pagehound changed.")
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                            if (p.canUseDevicePlace)
                                EdgeAction(if (uncertain) "Retry same save" else if (action != null) "Apply change" else "Use device place") {
                                    app.resolve(
                                        p.getString("ID"),
                                        if (uncertain) "retry" else "device",
                                        review,
                                    )
                                }
                            EdgeAction(when {
                                action != null -> "Discard device change"
                                pairChanged || uncertain -> "Discard device place"
                                else -> "Keep server place"
                            }) {
                                app.resolve(p.getString("ID"), "server", review)
                            }
                        }
                    }
                }
            }
            if (local) EdgeAction(app.reconnectLabel, enabled = !app.connecting) { app.reconnect() }
            else if (d.getInt("Count") > 0) EdgeAction("Open offline library") { app.useDownloads() }
        } else Heading("On this device", 22)
        if (d.optString("Notice").isNotBlank()) Hint(d.getString("Notice"))
        for (a in assets) {
            val state = a.getString("State")
            val reason = a.getString("Reason")
            val n = a.getLong("Size")
            val verb =
                when (state) {
                    "Downloaded" -> "Remove"
                    "Queued",
                    "Downloading" -> "Cancel"
                    else -> "Download"
                }
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(a.getString("Title"))
                    Hint(
                        listOfNotNull(
                                if (n > 0) size(n) else null,
                                reason.ifEmpty { state }.takeIf { it.isNotEmpty() },
                            )
                            .joinToString(" · ")
                    )
                }
                if (!local)
                    TextButton(
                        { selected = a },
                        modifier =
                            Modifier.semantics {
                                contentDescription = verb + " " + a.getString("Title")
                            },
                        enabled = !reason.startsWith("Requires"),
                    ) {
                        Text(verb)
                    }
            }
            if (n > 0 && state == "Downloading")
                LinearProgressIndicator(
                    { a.getLong("Received").toFloat() / n },
                    Modifier.fillMaxWidth(),
                )
        }
    }
    selected?.takeIf { picked -> assets.any { it.getString("Key") == picked.getString("Key") } }?.let { a ->
        val title = a.getString("Title")
        val key = a.getString("Key")
        val n = a.getLong("Size")
        val verb =
            when (a.getString("State")) {
                "Downloaded" -> "Remove download"
                "Queued",
                "Downloading" -> "Cancel download"
                else -> "Download"
            }
        val prompt =
            when (verb) {
                "Remove download" ->
                    if (key.startsWith("timing:")) "Remove Read Along timing from this device?"
                    else "Remove $title and its Read Along timing from this device?"
                "Cancel download" -> "Stop downloading $title?"
                else ->
                    "Download $title" +
                        (if (n > 0) " (" + size(n) + ")" else "") +
                        " over the current connection?"
            }
        AlertDialog(
            onDismissRequest = { selected = null },
            title = { Text(prompt) },
            confirmButton = {
                Action(verb, true) {
                    selected = null
                    app.download(key, verb == "Download") { changes++ }
                }
            },
            dismissButton = { Action("Cancel") { selected = null } },
        )
    }
}
