package codes.noli.pagehound

import android.Manifest
import android.app.SearchManager
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.BitmapFactory
import android.os.Build
import android.os.Bundle
import android.provider.MediaStore
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.grid.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.*
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.font.*
import androidx.compose.ui.text.input.*
import androidx.compose.ui.unit.*
import androidx.core.content.ContextCompat
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import codes.noli.pagehound.Library as app
import kotlinx.coroutines.*

class MainActivity : ComponentActivity() {
    private val controller by lazy {
        MediaController.Builder(
                this,
                SessionToken(this, ComponentName(this, AudioService::class.java)),
            )
            .buildAsync()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (applicationInfo.flags and android.content.pm.ApplicationInfo.FLAG_DEBUGGABLE == 0)
            window.addFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE)
        controller
        if (savedInstanceState == null) handleSearch(intent)
        setContent { Pagehound() }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handleSearch(intent)
    }

    // The public activity shows a match for confirmation. Trusted media controllers
    // can play from a voice query directly through AudioService.
    private fun handleSearch(intent: Intent) {
        if (intent.action != MediaStore.INTENT_ACTION_MEDIA_PLAY_FROM_SEARCH) return
        app.search = intent.getStringExtra(SearchManager.QUERY).orEmpty().take(256)
        app.route = "home"
    }

    override fun onDestroy() {
        MediaController.releaseFuture(controller)
        super.onDestroy()
    }
}

internal val display = FontFamily(Font(R.font.source_serif))
internal val reading = FontFamily(Font(R.font.literata))
internal val day =
    lightColorScheme(
        primary = Color(0xff23594a),
        onPrimary = Color(0xfffcfbf8),
        surface = Color(0xfffcfbf8),
        onSurface = Color(0xff272722),
        onSurfaceVariant = Color(0xff565850),
        secondaryContainer = Color(0xffd3e8db),
        onSecondaryContainer = Color(0xff164737),
        surfaceVariant = Color(0xffe6ece7),
        outline = Color(0xff747a73),
    )
internal val night =
    darkColorScheme(
        primary = Color(0xffa8d9c4),
        onPrimary = Color(0xff211f1c),
        surface = Color(0xff211f1c),
        onSurface = Color(0xfff6f2e9),
        onSurfaceVariant = Color(0xffc9c8bf),
        secondaryContainer = Color(0xff315449),
        onSecondaryContainer = Color(0xffe4f6ed),
        surfaceVariant = Color(0xff303730),
        outline = Color(0xff9faaa2),
    )

internal val colors
    @Composable get() = MaterialTheme.colorScheme
internal val pad = Modifier.padding(horizontal = 20.dp)

@Composable
internal fun Heading(text: String, size: Int = 26) =
    Text(
        text,
        fontFamily = display,
        fontSize = size.sp,
        lineHeight = (size * 1.15).sp,
        modifier = Modifier.semantics { heading() },
    )

@Composable
internal fun Hint(text: String) =
    Text(text, color = colors.onSurfaceVariant, style = MaterialTheme.typography.bodyMedium)

@Composable
internal fun Action(text: String, primary: Boolean = false, onClick: () -> Unit) {
    if (primary) Button(onClick) { Text(text) } else TextButton(onClick) { Text(text) }
}

@Composable
internal fun Cover(b: Book, modifier: Modifier) {
    val c = app.client ?: return
    val bitmap by
        produceState<ImageBitmap?>(null, c, b.id) {
            value =
                withContext(Dispatchers.IO) {
                    try {
                        val data = c.cover(b.id)
                        val opts = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                        BitmapFactory.decodeByteArray(data, 0, data.size, opts)
                        opts.inJustDecodeBounds = false
                        while (
                            maxOf(opts.outHeight, opts.outWidth) /
                                opts.inSampleSize.coerceAtLeast(1) > 1024
                        ) opts.inSampleSize = opts.inSampleSize.coerceAtLeast(1) * 2
                        BitmapFactory.decodeByteArray(data, 0, data.size, opts)?.asImageBitmap()
                    } catch (_: Exception) {
                        null
                    }
                }
            if (c.closed() && app.client === c) app.logout("Your session ended. Sign in again.")
        }
    Box(
        modifier
            .aspectRatio(if (b.audio) 1f else 2f / 3f)
            .clip(RoundedCornerShape(4.dp))
            .background(Color(0xff284b42))
    ) {
        bitmap?.let { Image(it, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) }
            ?: Text(
                b.title,
                Modifier.padding(12.dp),
                fontFamily = display,
                color = Color.White,
                maxLines = 4,
            )
    }
}

@Composable
private fun Pagehound() {
    val dark = isSystemInDarkTheme()
    WatchAppearance()
    val scheme = app.appearance.scheme(dark)
    val activity = androidx.activity.compose.LocalActivity.current
    SideEffect {
        activity?.let {
            val controller =
                androidx.core.view.WindowCompat.getInsetsController(it.window, it.window.decorView)
            controller.isAppearanceLightStatusBars = scheme.surface.luminance() > .5f
            controller.isAppearanceLightNavigationBars = scheme.surface.luminance() > .5f
        }
    }
    MaterialTheme(colorScheme = scheme) {
        Surface(Modifier.fillMaxSize()) {
            Column(Modifier.safeDrawingPadding().imePadding()) {
                val s = app.shelf
                if (app.error.isNotEmpty())
                    Row(pad.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            app.error,
                            Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite },
                            color = colors.error,
                        )
                        if (app.blocked)
                            Action("Refresh") { app.perform(reload = true) { it.reload() } }
                        else Action("Dismiss") { app.error = "" }
                    }
                if (s == null) SignIn()
                else
                    key(app.client) {
                        val b = s.books[app.selected]
                        val active = s.books[app.current]
                        val back = {
                            app.route =
                                if (app.route in listOf("read", "player") && b != null) "book"
                                else "home"
                        }
                        BackHandler(app.route != "home", back)
                        if (app.route != "home" && app.route != "account")
                            Row(
                                pad.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                IconButton(back) {
                                    Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back")
                                }
                                Spacer(Modifier.weight(1f))
                                if (app.route == "read" && b != null) {
                                    if (s.audio(b) != null && b.raw.getString("MapID").isNotEmpty())
                                        Action(if (app.marker) "Hide marker" else "Show marker") {
                                            app.marker = !app.marker
                                        }
                                    Action("Bookmark") {
                                        app.edit(
                                            b.id,
                                            "bookmark",
                                            spine = app.section,
                                            paragraph = app.para,
                                        )
                                    }
                                }
                            }
                        Box(
                            Modifier.weight(1f).fillMaxWidth(),
                            contentAlignment = Alignment.TopCenter,
                        ) {
                            when {
                                app.route == "appearance" -> app.appearance.Screen()
                                app.route == "book" && b != null -> Details(s, b)
                                app.route == "read" && b != null -> Reader(s, b)
                                app.route == "player" && active != null -> PlayerScreen(s, active)
                                else -> Home(s)
                            }
                        }
                        if (active != null && app.route != "player") MiniPlayer(active)
                    }
            }
        }
    }
}

@Composable
private fun SignIn() {
    var address by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var pass by remember { mutableStateOf("") }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var checking by remember { mutableStateOf(false) }
    fun submit() {
        checking = false
        if (address.isBlank() || name.isBlank() || pass.isEmpty()) return
        app.login(address, name, pass)
        pass = ""
    }
    val localPermission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            if (granted) submit()
            else {
                checking = false
                pass = ""
                app.error =
                    "Allow nearby devices in Android settings to connect to your local Pagehound server."
            }
        }
    fun connect() {
        if (
            Build.VERSION.SDK_INT < 37 ||
                ContextCompat.checkSelfPermission(
                    context,
                    Manifest.permission.ACCESS_LOCAL_NETWORK,
                ) == PackageManager.PERMISSION_GRANTED
        ) {
            submit()
            return
        }
        val origin = address
        checking = true
        scope.launch {
            if (withContext(Dispatchers.IO) { localServer(origin) })
                localPermission.launch(Manifest.permission.ACCESS_LOCAL_NETWORK)
            else submit()
        }
    }
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(24.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Column(Modifier.widthIn(max = 380.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            Image(
                painterResource(R.drawable.pagehound),
                null,
                Modifier.size(92.dp).clip(RoundedCornerShape(20.dp)),
            )
            Heading("Pagehound", 42)
            val field = Modifier.fillMaxWidth()
            OutlinedTextField(
                address,
                { address = it },
                field,
                enabled = !checking && !app.busy,
                label = { Text("Server") },
                placeholder = { Text("https://books.example.org") },
                singleLine = true,
                keyboardOptions =
                    KeyboardOptions(keyboardType = KeyboardType.Uri, autoCorrectEnabled = false),
            )
            OutlinedTextField(
                name,
                { name = it },
                field,
                enabled = !checking && !app.busy,
                label = { Text("Username") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(autoCorrectEnabled = false),
            )
            OutlinedTextField(
                pass,
                { pass = it },
                field,
                enabled = !checking && !app.busy,
                label = { Text("Password") },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
            )
            Button(
                { connect() },
                field.heightIn(min = 48.dp),
                enabled =
                    !checking &&
                        !app.busy &&
                        address.isNotBlank() &&
                        name.isNotBlank() &&
                        pass.isNotEmpty(),
            ) {
                Text(if (app.busy || checking) "Signing in…" else "Sign in")
            }
        }
    }
}

@Composable
private fun Home(s: Shelf) {
    val wide =
        with(androidx.compose.ui.platform.LocalDensity.current) {
            androidx.compose.ui.platform.LocalWindowInfo.current.containerSize.width.toDp() >=
                720.dp
        }
    val q = app.search
    val list =
        remember(s, q) {
            s.works
                .filter {
                    it.title.contains(q, true) ||
                        it.author.contains(q, true) ||
                        it.raw.getString("Series").contains(q, true)
                }
                .sortedByDescending { it.raw.getLong("Added") }
        }
    val recent = s.works.filter { s.recent(it) > 0 }.maxByOrNull(s::recent)
    fun open(b: Book) {
        app.selected = b.id
        app.route = "book"
    }
    LazyVerticalGrid(
        GridCells.Adaptive(if (wide) 180.dp else 144.dp),
        modifier = Modifier.widthIn(max = 1200.dp),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(16.dp),
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        item(span = { GridItemSpan(maxLineSpan) }) {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Image(
                        painterResource(R.drawable.pagehound),
                        null,
                        Modifier.size(40.dp).clip(RoundedCornerShape(10.dp)),
                    )
                    Spacer(Modifier.width(8.dp))
                    Heading("Pagehound", 26)
                    Spacer(Modifier.weight(1f))
                    IconButton(
                        { app.perform(reload = true) { it.reload() } },
                        enabled = !app.busy,
                    ) {
                        Icon(Icons.Default.Refresh, "Refresh library")
                    }
                    IconButton({ app.route = "account" }) {
                        Icon(Icons.Default.AccountCircle, "Account")
                    }
                }
                if (app.route == "account") {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Action("Appearance") { app.route = "appearance" }
                        Action("Sign out") { app.logout() }
                        Action("Close") { app.route = "home" }
                    }
                }
                OutlinedTextField(
                    q,
                    { app.search = it },
                    Modifier.fillMaxWidth(),
                    label = { Text("Search books and authors") },
                    singleLine = true,
                    leadingIcon = { Icon(Icons.Default.Search, null) },
                    shape = RoundedCornerShape(16.dp),
                )
                if (app.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        }
        if (recent != null && q.isBlank())
            item(span = { GridItemSpan(maxLineSpan) }) {
                val audio = s.audio(recent)
                Row(
                    Modifier.fillMaxWidth()
                        .clip(RoundedCornerShape(16.dp))
                        .background(colors.surfaceVariant)
                        .clickable { open(recent) }
                        .padding(16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    Cover(recent, Modifier.width(if (wide) 192.dp else 104.dp))
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Heading(recent.title, if (wide) 38 else 23)
                        Hint(recent.author)
                        if (audio != null) Wave(audio.seconds / audio.duration)
                        FlowRow {
                            if (!recent.audio && s.download) Action("Read") { app.read(recent) }
                            if (audio != null)
                                Action("Listen", true) {
                                    app.selected = recent.id
                                    app.listen(audio)
                                }
                        }
                    }
                }
            }
        item(span = { GridItemSpan(maxLineSpan) }) {
            if (!app.busy && list.isEmpty())
                Text(
                    if (q.isBlank())
                        "No books yet. Add books on your Pagehound server, then refresh."
                    else "No matches. Try another title or author."
                )
            else Heading(if (q.isBlank()) "Recently added" else "Search results")
        }
        items(list, key = { it.id }) { b ->
            Column(
                Modifier.clickable { open(b) },
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Box(
                    Modifier.fillMaxWidth().aspectRatio(2f / 3),
                    contentAlignment = Alignment.BottomCenter,
                ) {
                    Cover(b, Modifier.fillMaxWidth())
                }
                Spacer(Modifier.height(4.dp))
                Heading(b.title, 19)
                Hint(b.author)
            }
        }
    }
}
