package codes.noli.pagehound

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.unit.*
import androidx.lifecycle.*
import androidx.lifecycle.compose.LocalLifecycleOwner
import codes.noli.pagehound.Library as app
import java.util.TimeZone
import kotlinx.coroutines.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import mobile.Mobile
import org.json.JSONObject

internal data class Choice(
    val revision: String,
    val mode: String,
    val theme: String,
    val night: String,
)

private class Paint(data: JSONObject) {
    val paper = Color(android.graphics.Color.parseColor(data.getString("Background")))
    val ink = Color(android.graphics.Color.parseColor(data.getString("Text")))
    val accent = Color(android.graphics.Color.parseColor(data.getString("Accent")))
}

private class Theme(data: JSONObject) {
    val id = data.getString("ID")
    val name = data.getString("Name")
    val light = Paint(data.getJSONObject("Light"))
    val dark = Paint(data.getJSONObject("Dark"))
}

private class Look(data: JSONObject) {
    val choice =
        Choice(
            data.getString("Revision"),
            data.getString("Mode"),
            data.getString("Theme"),
            data.getString("Night"),
        )
    val all = data.list("Themes").map(::Theme)
    val standard = all.first { it.id == data.getString("DefaultTheme") }

    fun theme(id: String) = all.firstOrNull { it.id == id } ?: standard

    fun paint(d: Choice, dark: Boolean): Paint =
        if (dark) theme(if (d.night == "same") d.theme else d.night).dark else theme(d.theme).light
}

private val modes =
    linkedMapOf(
        "system" to "System",
        "light" to "Light",
        "dark" to "Dark",
        "day" to "Day & Night",
        "contrast" to "High contrast",
    )

internal class Appearance {
    private val gate = Mutex()
    private var look by mutableStateOf<Look?>(null)
    private var draft by mutableStateOf<Choice?>(null)
    private var unsupported by mutableStateOf(false)
    private var message by mutableStateOf("")
    private var saving by mutableStateOf(false)
    private var clock by mutableLongStateOf(System.currentTimeMillis())

    fun refresh(explicit: Boolean = false, edit: Choice? = null) {
        val c = app.client ?: return
        clock = System.currentTimeMillis()
        if (unsupported && !explicit || saving || gate.isLocked && edit == null && !explicit) return
        if (edit != null) saving = true
        app.scope.launch {
            gate.withLock {
                if (c !== app.client) return@withLock
                try {
                    val data =
                        withContext(Dispatchers.IO) {
                            JSONObject(
                                c.appearance(
                                    edit?.revision.orEmpty(),
                                    edit?.mode.orEmpty(),
                                    edit?.theme.orEmpty(),
                                    edit?.night.orEmpty(),
                                )
                            )
                        }
                    if (c !== app.client) return@withLock
                    unsupported = data.getBoolean("Unsupported")
                    if (unsupported) {
                        look = null
                        draft = null
                        return@withLock
                    }
                    val next = Look(data)
                    look = next
                    message = ""
                    if (edit != null && !data.getBoolean("Conflict")) draft = null
                } catch (e: Exception) {
                    if (c.closed()) app.failure(c, e)
                    else message = "Couldn’t update appearance. Try again."
                } finally {
                    if (edit != null) saving = false
                }
            }
        }
    }

    @Composable
    fun scheme(systemDark: Boolean): ColorScheme {
        val style = look ?: return if (systemDark) night else day
        val mode = style.choice.mode
        val dark =
            when (mode) {
                "contrast",
                "light" -> false
                "dark" -> true
                "day" ->
                    TimeZone.getDefault().let {
                        Mobile.isNight(it.id, clock / 1000, it.getOffset(clock) / 60000L)
                    }
                else -> systemDark
            }
        val sample = style.paint(style.choice, dark)
        val contrast = mode == "contrast"
        val bg = if (contrast) Color.White else sample.paper
        val ink = if (contrast) Color.Black else sample.ink
        val accent = if (contrast) Color(0xff002c84) else sample.accent
        val tint = lerp(bg, accent, .10f)
        return (if (dark) night else day).copy(
            primary = accent,
            onPrimary = bg,
            surface = bg,
            onSurface = ink,
            background = bg,
            onBackground = ink,
            onSurfaceVariant = ink,
            surfaceVariant = tint,
            secondaryContainer = tint,
            onSecondaryContainer = ink,
            surfaceContainer = bg,
            surfaceContainerHigh = bg,
            surfaceContainerHighest = tint,
            surfaceContainerLow = bg,
            outline = lerp(bg, ink, .6f),
            outlineVariant = lerp(bg, ink, .25f),
        )
    }

    @Composable
    fun Screen() {
        LaunchedEffect(Unit) { refresh(explicit = true) }
        val current = look
        Column(
            Modifier.widthIn(max = 720.dp)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Heading("Appearance", 32)
            if (unsupported) {
                Text("Update Pagehound on your server to sync themes.")
                return@Column
            }
            if (message.isNotEmpty()) {
                Text(message)
                Action("Retry") { refresh(explicit = true) }
            }
            if (current == null) {
                if (message.isEmpty()) CircularProgressIndicator()
                return@Column
            }
            val d = draft ?: current.choice
            val stale = d.revision != current.choice.revision
            val themes = current.all.associate { it.id to it.name }
            val opts = mapOf("" to "Server default") + themes
            Selector("Style", modes, d.mode, !saving) { draft = d.copy(mode = it) }
            Selector("Main theme", opts, d.theme, !saving) { draft = d.copy(theme = it) }
            Selector("Dark theme", mapOf("same" to "Same as main") + opts, d.night, !saving) {
                draft = d.copy(night = it)
            }
            if (d.mode == "contrast")
                Text("High contrast uses black text on white instead of theme colors.")
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                listOf(false, true).forEach { dark ->
                    val p = current.paint(d, dark)
                    Column(
                        Modifier.weight(1f)
                            .background(p.paper, RoundedCornerShape(12.dp))
                            .border(1.dp, colors.outlineVariant, RoundedCornerShape(12.dp))
                            .padding(16.dp)
                    ) {
                        Text(if (dark) "Dark" else "Light", color = p.accent)
                        Text("Pagehound", fontFamily = display, fontSize = 20.sp, color = p.ink)
                    }
                }
            }
            if (stale) {
                Text(
                    "Appearance changed on another device. Review the latest settings before saving."
                )
                Action("Show latest settings") { draft = null }
            } else {
                Button({ refresh(edit = d) }, enabled = d != current.choice && !saving) {
                    Text(if (saving) "Saving…" else "Save appearance")
                }
            }
        }
    }

    @Composable
    private fun Selector(
        label: String,
        choices: Map<String, String>,
        selected: String,
        enabled: Boolean,
        onSelect: (String) -> Unit,
    ) {
        var open by remember { mutableStateOf(false) }
        Box {
            Column(
                Modifier.fillMaxWidth()
                    .clickable(enabled = enabled) { open = true }
                    .padding(vertical = 8.dp)
            ) {
                Hint(label)
                Text(choices[selected] ?: "Unavailable", color = colors.primary, fontSize = 18.sp)
            }
            DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
                choices.forEach { (id, name) ->
                    DropdownMenuItem(
                        text = { Text(name) },
                        onClick = {
                            open = false
                            onSelect(id)
                        },
                    )
                }
            }
        }
    }
}

@Composable
internal fun WatchAppearance() {
    val owner = LocalLifecycleOwner.current
    val c = app.client
    LaunchedEffect(owner, c) {
        if (c != null)
            owner.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                while (isActive) {
                    app.checkSignIn()
                    app.appearance.refresh()
                    delay(30000)
                }
            }
    }
}
