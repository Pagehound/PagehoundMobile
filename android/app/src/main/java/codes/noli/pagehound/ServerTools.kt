package codes.noli.pagehound

import android.graphics.BitmapFactory
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.input.*
import androidx.compose.ui.unit.dp
import codes.noli.pagehound.Library as app
import kotlinx.coroutines.*
import org.json.JSONObject

@Composable
internal fun ServerTools() {
    val grant = app.grant ?: return
    val client = app.client ?: return
    if (grant.has("file")) {
        FileScreen(grant.getString("file"))
        return
    }
    val target = grant.getString("target")
    var panel by remember(grant) { mutableStateOf<JSONObject?>(null) }
    var failure by remember(grant) { mutableStateOf("") }
    var notice by remember(grant) { mutableStateOf("") }
    val list = rememberLazyListState()
    fun load(handle: String = "", values: String = "{}") {
        if (app.toolBusy || app.grant !== grant) return
        app.toolBusy = true
        panel = null
        failure = ""
        notice = ""
        app.scope.launch {
            try {
                val (p, message) =
                    withContext(Dispatchers.IO) {
                        val answer = JSONObject(client.management(target, handle, values))
                        val next =
                            if (answer.optBoolean("Changed"))
                                JSONObject(client.management(target, "", "{}"))
                            else answer
                        next to answer.optString("Message")
                    }
                if (app.grant === grant) {
                    panel = p
                    notice = message
                    list.scrollToItem(0)
                }
            } catch (e: Exception) {
                if (app.grant === grant) {
                    failure = e.message ?: "Couldn’t load this page."
                    if (client.closed()) app.logout("Sign in again to continue.")
                }
            } finally {
                if (app.grant === grant) app.toolBusy = false
            }
        }
    }
    LaunchedEffect(grant) { load() }
    LazyColumn(
        Modifier.widthIn(max = 700.dp).fillMaxWidth(),
        state = list,
        contentPadding = PaddingValues(20.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        if (app.toolBusy) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
        if (failure.isNotEmpty())
            item {
                Text(failure, color = colors.error)
                Action("Reload") { load() }
            }
        val reply = panel ?: return@LazyColumn
        item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) { Heading(reply.getString("Title")) }
                Action("Reload") { load() }
            }
            if (notice.isNotEmpty()) SelectionContainer { Text(notice) }
            if (client.fileTarget(client.server() + target) == target)
                Action(if (target == "/themes") "Choose theme file" else "Choose image") {
                    app.files(target)
                }
        }
        for (section in reply.list("Sections")) {
            item {
                if (section.optString("Title").isNotEmpty()) Heading(section.getString("Title"), 22)
                if (section.optString("Detail").isNotEmpty())
                    SelectionContainer { Text(section.getString("Detail")) }
            }
            if (section.optString("Output").isNotBlank()) item { Conversion(section) }
            items(section.list("Actions"), key = { it.getString("ID") }) { a ->
                ToolEditor(a) { values -> load(a.getString("ID"), values) }
            }
            item { HorizontalDivider() }
        }
    }
}

@Composable
private fun ToolEditor(action: JSONObject, submit: (String) -> Unit) {
    val client = app.client ?: return
    val label = action.getString("Label")
    val fields = action.list("Fields")
    val values = remember(action) { mutableStateMapOf<String, String>() }
    var expanded by remember(action) { mutableStateOf(fields.isEmpty()) }
    var confirm by remember(action) { mutableStateOf(false) }
    val destructive = action.optBoolean("Destructive")
    val prompt = action.optString("Confirmation")
    fun clearSecrets() {
        fields
            .filter { it.getString("Kind") == "password" }
            .forEach { values.remove(it.getString("Key")) }
    }
    fun commit() {
        if (app.toolBusy) return
        val raw = JSONObject(values.toMap()).toString()
        clearSecrets()
        submit(raw)
    }
    if (confirm)
        AlertDialog(
            onDismissRequest = {
                confirm = false
                clearSecrets()
            },
            title = { Text(prompt.ifEmpty { label }) },
            confirmButton = {
                TextButton({
                    confirm = false
                    commit()
                }) {
                    Text(label, color = if (destructive) colors.error else colors.primary)
                }
            },
            dismissButton = {
                Action("Cancel") {
                    confirm = false
                    clearSecrets()
                }
            },
        )
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (action.optString("Detail").isNotEmpty())
            SelectionContainer { Hint(action.getString("Detail")) }
        if (action.optString("Image").isNotEmpty()) {
            var failed by remember(action) { mutableStateOf(false) }
            val bitmap by
                produceState<ImageBitmap?>(null, action) {
                    value =
                        withContext(Dispatchers.IO) {
                            runCatching {
                                    val bytes = client.artwork(action.getString("ID"))
                                    BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
                                        ?.asImageBitmap()
                                }
                                .getOrNull()
                        }
                    failed = value == null
                }
            val preview = bitmap
            if (preview == null) {
                if (failed) Hint("Preview unavailable. Reload to try again.")
                else CircularProgressIndicator()
                return@Column
            }
            Image(preview, "Artwork preview", Modifier.heightIn(max = 248.dp))
        }
        val colorsList = action.strings("Colors")
        if (colorsList.isNotEmpty())
            Row {
                colorsList.forEach {
                    Box(
                        Modifier.weight(1f)
                            .height(44.dp)
                            .background(Color(android.graphics.Color.parseColor(it)))
                    )
                }
            }
        if (fields.isNotEmpty()) {
            Row(
                Modifier.fillMaxWidth()
                    .clickable {
                        expanded = !expanded
                        if (!expanded) clearSecrets()
                    }
                    .heightIn(min = 48.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(label, Modifier.weight(1f), color = colors.primary)
                Text(if (expanded) "Hide" else "Edit", color = colors.primary)
            }
        }
        if (expanded) {
            fields.forEach { field ->
                val key = field.getString("Key")
                val kind = field.getString("Kind")
                val title =
                    field.getString("Label") +
                        if (field.optBoolean("Required")) " (required)" else ""
                val value = values[key] ?: field.optString("Value")
                when (kind) {
                    "toggle" ->
                        Row(
                            Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(title, Modifier.weight(1f))
                            Switch(
                                value == "1",
                                { values[key] = if (it) "1" else "0" },
                                Modifier.semantics { contentDescription = title },
                            )
                        }
                    "multi",
                    "choice" -> {
                        Text(title, style = MaterialTheme.typography.titleMedium)
                        if (kind == "choice" && field.optBoolean("Required") && value.isEmpty())
                            Hint("Choose an option")
                        for (option in field.list("Choices")) {
                            val v = option.getString("Value")
                            val selected =
                                value.split(",").filter { it.isNotEmpty() }.toMutableSet()
                            val choose = {
                                if (kind == "choice") values[key] = v
                                else {
                                    if (!selected.add(v)) selected.remove(v)
                                    values[key] = selected.joinToString(",")
                                }
                            }
                            Row(
                                Modifier.fillMaxWidth()
                                    .clickable { choose() }
                                    .heightIn(min = 48.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                if (kind == "choice") RadioButton(value == v, null)
                                else Checkbox(v in selected, null)
                                Text(option.getString("Label"), Modifier.padding(start = 12.dp))
                            }
                        }
                    }
                    else ->
                        OutlinedTextField(
                            value,
                            { values[key] = it },
                            Modifier.fillMaxWidth(),
                            label = { Text(title) },
                            singleLine = kind != "multiline",
                            minLines = if (kind == "multiline") 4 else 1,
                            keyboardOptions =
                                KeyboardOptions(
                                    keyboardType =
                                        when (kind) {
                                            "password" -> KeyboardType.Password
                                            "number" -> KeyboardType.Decimal
                                            else -> KeyboardType.Text
                                        }
                                ),
                            visualTransformation =
                                if (kind == "password") PasswordVisualTransformation()
                                else VisualTransformation.None,
                        )
                }
            }
            val click = { if (destructive || prompt.isNotEmpty()) confirm = true else commit() }
            if (destructive) TextButton(click) { Text(label, color = colors.error) }
            else Action(label, fields.isNotEmpty(), onClick = click)
        }
    }
}

@Composable
private fun Conversion(section: JSONObject) {
    val client = app.client ?: return
    val grant = app.grant ?: return
    val resolver = LocalContext.current.contentResolver
    val audio = section.getString("Format") == "m4b"
    var message by remember(section) { mutableStateOf("") }
    val picker =
        rememberLauncherForActivityResult(
            ActivityResultContracts.CreateDocument(if (audio) "audio/mp4" else "application/zip")
        ) { uri ->
            if (uri != null && app.grant === grant && !app.toolBusy) {
                app.toolBusy = true
                message = "Saving copy…"
                app.scope.launch {
                    try {
                        withContext(Dispatchers.IO) {
                            val output =
                                checkNotNull(client.conversion(section.getString("Output")))
                            checkNotNull(resolver.openOutputStream(uri, "w")).use { stream ->
                                while (output.more()) stream.write(output.next())
                            }
                        }
                        message = "Copy saved"
                    } catch (e: Exception) {
                        message =
                            "Couldn’t finish saving. Check the selected location for a partial copy."
                    } finally {
                        if (app.grant === grant) app.toolBusy = false
                    }
                }
            }
        }
    Button(
        { picker.launch(if (audio) "Pagehound.m4b" else "Pagehound.zip") },
        enabled = !app.toolBusy,
    ) {
        Text(if (audio) "Save M4B to files" else "Save ZIP to files")
    }
    if (message.isNotEmpty()) Hint(message)
}
