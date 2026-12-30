package codes.noli.pagehound

import android.text.format.Formatter
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.Icons
import androidx.compose.ui.res.painterResource
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import org.json.JSONObject

internal data class CatalogScope(val audience: String = "", val branch: String = "") {
    val filtered get() = audience.isNotEmpty() || branch.isNotEmpty()

    fun showLibraries(hasPrivate: Boolean, count: Int) =
        audience != "private" && (branch.isNotEmpty() || count > 1 && (!hasPrivate || audience == "shared"))

    // Sharing can move an edition without changing its ID.
    fun afterSharing(origin: String, current: Book?): String =
        if (origin == "book" && (current == null || !includes(current))) "home" else origin

    fun includes(book: Book) =
        (branch.isEmpty() || branch == book.library) &&
            when (audience) {
                "" -> true
                "private" -> book.private
                "shared" -> !book.private
                else -> false
            }
}

internal data class Destination(val id: String, val name: String, val private: Boolean)

internal class UploadChoices(options: JSONObject?, libraries: List<JSONObject>) {
    val negotiated = options != null
    val destinations =
        (options?.list("Destinations") ?: libraries).filter {
            it.optString("ID").isNotBlank() && (!negotiated || it.optString("Visibility") in listOf("shared", "private"))
        }.map {
            Destination(it.getString("ID"), it.getString("Name"), it.optString("Visibility") == "private")
        }
    val shared = destinations.filterNot { it.private }
    private val defaultPrivate = options?.optBoolean("DefaultPrivate") == true

    fun canUpload(scope: CatalogScope) =
        destinations.any { destination ->
            when {
                scope.branch.isNotEmpty() -> !destination.private && scope.branch == destination.id
                scope.audience == "private" -> destination.private
                scope.audience == "shared" -> !destination.private
                else -> scope.audience.isEmpty()
            }
        }

    // Opening an exact copy requires only read access. A contribution
    // requires an eligible shared destination at both display and commit.
    fun alternative(match: JSONObject?): String? =
        when {
            match == null -> null
            match.optBoolean("Duplicate") -> "open_shared"
            shared.any { it.id == match.optString("Library") } -> "share"
            else -> null
        }

    fun initial(scope: CatalogScope): String {
        if (scope.branch.isNotEmpty()) return shared.find { it.id == scope.branch }?.id.orEmpty()
        if (scope.audience == "private" || defaultPrivate)
            return destinations.singleOrNull { it.private }?.id.orEmpty()
        return (shared.singleOrNull() ?: destinations.singleOrNull())?.id.orEmpty()
    }
}

@Composable
internal fun DestinationPicker(
    choices: List<Destination>,
    selected: String,
    label: String = "Add to",
    enabled: Boolean = true,
    select: (String) -> Unit,
) {
    val empty = if (choices.isEmpty()) "No destinations available" else "Choose a library"
    HorizontalDivider()
    ChoiceRow(label, selected, choices.map { it.id to it.name }, enabled, empty, select)
    HorizontalDivider()
}

@Composable
internal fun ChoiceRow(
    label: String,
    selected: String,
    choices: List<Pair<String, String>>,
    enabled: Boolean = true,
    empty: String = "Unavailable",
    select: (String) -> Unit,
) {
    val current = choices.find { it.first == selected }
    val canChange = choices.isNotEmpty() && (choices.size > 1 || current == null)
    var expanded by remember(choices, selected) { mutableStateOf(false) }
    val stacked = LocalDensity.current.fontScale >= 1.45f
    val name = current?.second ?: empty
    Column {
        val row = Modifier.fillMaxWidth().heightIn(min = 52.dp)
            .then(if (canChange) Modifier.clickable(enabled = enabled, role = Role.Button) { expanded = true } else Modifier)
            .padding(vertical = 12.dp)
        val value: @Composable () -> Unit = {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    name, Modifier.weight(1f, fill = false),
                    style = MaterialTheme.typography.titleMedium,
                    color = if (canChange) colors.primary else colors.onSurface,
                    textAlign = if (stacked) TextAlign.Start else TextAlign.End,
                )
                if (canChange) Box {
                    Icon(Icons.Default.KeyboardArrowDown, null, tint = colors.primary)
                    DropdownMenu(expanded, { expanded = false }) {
                        choices.forEach { choice ->
                            val active = selected == choice.first
                            DropdownMenuItem(
                                text = { Text(choice.second, Modifier.padding(vertical = 8.dp)) },
                                modifier = Modifier.semantics { this.selected = active },
                                trailingIcon = { if (active) Icon(Icons.Default.Check, null) },
                                onClick = {
                                    expanded = false
                                    if (!active) select(choice.first)
                                },
                            )
                        }
                    }
                }
            }
        }
        if (stacked) {
            Column(row, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(label)
                value()
            }
        } else {
            Row(row, verticalAlignment = Alignment.CenterVertically) {
                Text(label)
                Spacer(Modifier.width(16.dp))
                Box(Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) { value() }
            }
        }
    }
}

@Composable
internal fun PrivateLabel(text: String) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Icon(painterResource(R.drawable.lock), null, Modifier.size(16.dp))
        Text(text, style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
internal fun StorageUsage(options: JSONObject?) {
    if (options == null || !options.optBoolean("Enabled")) return
    val context = LocalContext.current
    val used = Formatter.formatFileSize(context, options.getLong("UsedBytes"))
    val total = if (options.isNull("QuotaBytes")) "" else " of " + Formatter.formatFileSize(context, options.getLong("QuotaBytes"))
    Text(
        "Private storage uses $used$total.", color = colors.onSurfaceVariant,
        style = MaterialTheme.typography.bodyMedium.copy(fontFeatureSettings = "tnum"),
    )
}

// Never let a publication retry consume the refresh needed for an unsaved place.
internal class LibraryNotices(
    error: String, place: String, blocked: Boolean, pending: Boolean, route: String,
) {
    val message = listOf(error, place).filter { it.isNotBlank() }.joinToString(" ")
    val showRetry = pending && !blocked && place.isEmpty() &&
        route != "read" && route != "player" && route != "tools"
}
