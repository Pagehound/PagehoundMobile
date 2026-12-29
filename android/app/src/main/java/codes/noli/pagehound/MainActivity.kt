package codes.noli.pagehound

import android.Manifest
import android.app.SearchManager
import android.content.ActivityNotFoundException
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.BitmapFactory
import android.os.Build
import android.os.Bundle
import android.provider.MediaStore
import android.view.MotionEvent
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
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.*
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.font.*
import androidx.compose.ui.text.input.*
import androidx.compose.ui.unit.*
import androidx.core.content.ContextCompat
import androidx.core.net.toUri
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
        app.start(this)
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
        if (app.grant != null) return
        app.browser.select("Library")
        app.browser.page.query = intent.getStringExtra(SearchManager.QUERY).orEmpty().take(256)
        app.route = "home"
    }

    override fun onStart() {
        super.onStart()
        app.readerStarted()
    }

    override fun dispatchTouchEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_UP) app.noteUse()
        return super.dispatchTouchEvent(event)
    }

    override fun dispatchGenericMotionEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_SCROLL) app.noteUse()
        return super.dispatchGenericMotionEvent(event)
    }

    override fun onResume() {
        super.onResume()
        app.expireRetry()
        app.checkSignIn()
        if (app.restoring && app.openingLibrary && !app.needsPermission &&
            !app.busy && app.confirming == null) app.retryLibrary()
    }

    override fun onStop() {
        app.readerStopped(isChangingConfigurations)
        if (app.upload != null) app.finishTools("Transfer stopped. Check the server for changes.")
        super.onStop()
    }

    override fun onDestroy() {
        if (app.grant != null) app.finishTools()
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
    val perform = {
        app.noteUse()
        onClick()
    }
    if (primary) Button(perform) { Text(text) } else TextButton(perform) { Text(text) }
}

@Composable
internal fun Cover(b: Book, modifier: Modifier) {
    val c = app.client ?: return
    val bitmap by
        produceState<ImageBitmap?>(null, c, b.id, app.artRevision) {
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
    if (!app.offline) WatchAppearance()
    DownloadWorker()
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
        Surface(
            Modifier.fillMaxSize().onPreviewKeyEvent {
                if (it.type == KeyEventType.KeyUp && !it.nativeKeyEvent.isCanceled) app.noteUse()
                false
            }
        ) {
            Column(Modifier.safeDrawingPadding().imePadding()) {
                val s = app.shelf
                if (app.error.isNotEmpty()) {
                    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
                        Text(
                            listOf(app.error, app.unconfirmed)
                                .filter { it.isNotBlank() }
                                .joinToString(" "),
                            Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                            color = colors.error,
                        )
                        if (app.blocked) {
                            val c = app.client
                            val saved by
                                produceState(false, c) {
                                    value =
                                        withContext(Dispatchers.IO) { c?.hasDownloads() == true }
                                }
                            FlowRow {
                                if (saved && app.route != "downloads")
                                    TextButton({ app.useDownloads() }, enabled = !app.busy) {
                                        Text("Open downloads")
                                    }
                                TextButton({ app.refresh() }, enabled = !app.busy) {
                                    Text("Discard and refresh")
                                }
                            }
                        } else Action("Dismiss") { app.error = "" }
                    }
                }
                if (app.confirmSwitch) {
                    AlertDialog(
                        onDismissRequest = { app.confirmSwitch = false },
                        title = {
                            Text(
                                if (app.offline) "Leave without saving this place?"
                                else "Open downloads without saving?"
                            )
                        },
                        text = {
                            Text(
                                listOf(
                                        app.unconfirmed,
                                        "Your last change is unconfirmed. Previously saved places will stay on this device.",
                                    )
                                    .filter { it.isNotBlank() }
                                    .joinToString("\n")
                            )
                        },
                        dismissButton = { Action("Cancel") { app.confirmSwitch = false } },
                        confirmButton = {
                            Action(
                                if (app.offline) "Leave without saving" else "Open without saving"
                            ) {
                                app.confirmSwitch = false
                                if (app.offline) app.leaveDownloads(discard = true)
                                else app.useDownloads(discard = true)
                            }
                        },
                    )
                }
                app.confirming?.let { n ->
                    AlertDialog(
                        onDismissRequest = { app.confirming = null },
                        title = { Text("Sign out and remove downloads?") },
                        text = { if (n > 0) Text("Unsynced places will be lost.") },
                        confirmButton = {
                            Action("Sign out and remove downloads") {
                                app.logout(erase = true)
                            }
                        },
                        dismissButton = {
                            Action(if (n > 0 && s != null) "Review places" else "Cancel") {
                                app.confirming = null
                                if (n > 0 && s != null) app.showDownloads()
                            }
                        },
                    )
                }
                if (s == null) SignIn()
                else
                    key(app.clientEpoch) {
                        val b = s.books[app.selected]
                        var panel by remember(b?.id, app.route) { mutableStateOf("") }
                        val active = s.books[app.current]
                        val back = { app.back() }
                        BackHandler(app.route != "home" || app.browser.stack.isNotEmpty(), back)
                        if (app.route != "home" && app.route != "read")
                            Row(
                                pad.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                IconButton(back) {
                                    Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back")
                                }
                                Spacer(Modifier.weight(1f))
                                if (app.route == "book" && b != null) BookMenu(s, b) { panel = it }
                                if (app.route == "tools") {
                                    if (!app.toolBusy) Action("Done") { app.finishTools() }
                                }
                            }
                        Box(
                            Modifier.weight(1f).fillMaxWidth(),
                            contentAlignment = Alignment.TopCenter,
                        ) {
                            when {
                                app.route == "downloads" -> DownloadSettings()
                                app.route == "appearance" -> app.appearance.Screen()
                                app.route == "book" && b != null ->
                                    key(b.id) { Details(s, b, panel) { panel = it } }
                                app.route == "read" && b != null -> key(b.id) { Reader(s, b) }
                                app.route == "player" && active != null -> PlayerScreen(s, active)
                                app.route == "account" -> Account(s)
                                app.route == "administration" -> Administration(s)
                                app.route == "tools" -> ServerTools()
                                else -> Browser(s)
                            }
                        }
                        if (active != null && app.route != "player" && app.route != "read")
                            MiniPlayer(active)
                        if (app.route == "home" && app.browser.page.kind != "Activity") Destinations()
                    }
            }
        }
    }
}

private enum class LoginField(val prompt: String) {
    SERVER("Enter your Pagehound server address."),
    NAME("Enter your username."),
    PASSWORD("Enter your password."),
}

@Composable
private fun SignIn() {
    var address by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var pass by remember { mutableStateOf("") }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var checking by remember { mutableStateOf(false) }
    var missing by remember { mutableStateOf<LoginField?>(null) }
    val focus = remember { LoginField.entries.associateWith { FocusRequester() } }
    fun submit() {
        checking = false
        if (address.isBlank() || name.isBlank() || pass.isEmpty()) return
        app.login(address.trim(), name.trim(), pass)
        pass = ""
    }
    val localPermission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            if (app.restoring) {
                checking = false
                if (granted) app.retryLibrary()
            } else if (granted) submit()
            else {
                checking = false
                pass = ""
                app.error =
                    "Allow nearby devices in Android settings to connect to your local Pagehound server."
            }
        }
    fun connect() {
        if (checking || app.busy || app.openingLibrary) return
        app.error = ""
        missing =
            when {
                address.isBlank() -> LoginField.SERVER
                name.isBlank() -> LoginField.NAME
                pass.isEmpty() -> LoginField.PASSWORD
                else -> null
            }
        missing?.let {
            focus.getValue(it).requestFocus()
            return
        }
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
        val origin = address.trim()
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
        Column(
            Modifier.widthIn(max = 380.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) form@{
            Image(
                painterResource(R.drawable.pagehound),
                null,
                Modifier.size(92.dp).clip(RoundedCornerShape(20.dp)),
            )
            Heading("Pagehound", 42)
            val field = Modifier.fillMaxWidth()
            if (app.restoring) {
                if (app.busy) {
                    LinearProgressIndicator(field)
                    Text("Opening your library…")
                    var slow by remember { mutableStateOf(false) }
                    LaunchedEffect(Unit) {
                        delay(6000)
                        slow = true
                    }
                    if (slow && app.openingLibrary)
                        TextButton({ app.pauseRestore() }, field) { Text("Stop loading") }
                } else {
                    Text(app.recovery)
                    Button({
                        if (app.needsPermission && Build.VERSION.SDK_INT >= 37)
                            localPermission.launch(Manifest.permission.ACCESS_LOCAL_NETWORK)
                        else app.retryLibrary()
                    }, field.heightIn(min = 48.dp)) {
                        Text(if (app.openingLibrary || app.needsPermission) "Retry" else "Reconnect")
                    }
                    SavedSignIn(reconnecting = true)
                    TextButton({ app.requestExit() }, field) { Text("Sign out") }
                }
                return@form
            }
            if (app.openingLibrary || app.busy) {
                if (app.busy) {
                    LinearProgressIndicator(field)
                    Text(if (app.openingLibrary) "Loading your library…" else "Signing in…")
                } else {
                    Text("Your library is still updating. Try again in a moment.")
                    Button({ app.retryLibrary() }, field.heightIn(min = 48.dp)) {
                        Text("Retry library")
                    }
                }
                if (app.openingLibrary) TextButton({ app.logout() }, field) { Text("Sign out") }
                return@form
            }
            SavedSignIn()
            @Composable
            fun issue(fieldName: LoginField) {
                if (missing == fieldName)
                    Text(
                        fieldName.prompt,
                        Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                        color = colors.error,
                        style = MaterialTheme.typography.bodyMedium,
                    )
            }
            OutlinedTextField(
                address,
                {
                    address = it
                    if (missing == LoginField.SERVER) missing = null
                },
                field.focusRequester(focus.getValue(LoginField.SERVER)),
                isError = missing == LoginField.SERVER,
                enabled = !checking && !app.busy,
                label = { Text("Server") },
                placeholder = { Text("Enter your server address") },
                singleLine = true,
                keyboardOptions =
                    KeyboardOptions(
                        keyboardType = KeyboardType.Uri,
                        autoCorrectEnabled = false,
                        imeAction = ImeAction.Next,
                    ),
            )
            issue(LoginField.SERVER)
            OutlinedTextField(
                name,
                {
                    name = it
                    if (missing == LoginField.NAME) missing = null
                },
                field.focusRequester(focus.getValue(LoginField.NAME)),
                isError = missing == LoginField.NAME,
                enabled = !checking && !app.busy,
                label = { Text("Username") },
                singleLine = true,
                keyboardOptions =
                    KeyboardOptions(autoCorrectEnabled = false, imeAction = ImeAction.Next),
            )
            issue(LoginField.NAME)
            OutlinedTextField(
                pass,
                {
                    pass = it
                    if (missing == LoginField.PASSWORD) missing = null
                },
                field.focusRequester(focus.getValue(LoginField.PASSWORD)),
                isError = missing == LoginField.PASSWORD,
                enabled = !checking && !app.busy,
                label = { Text("Password") },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions =
                    KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Go),
                keyboardActions = KeyboardActions(onGo = { connect() }),
            )
            issue(LoginField.PASSWORD)
            Button({ connect() }, field.heightIn(min = 48.dp), enabled = !checking && !app.busy) {
                Text(if (app.busy || checking) "Signing in…" else "Sign in")
            }
        }
        PrivacyPolicyLink()
    }
}

private const val POLICY_URL = "https://github.com/Pagehound/PagehoundMobile/blob/main/PRIVACY.md"

@Composable
internal fun PrivacyPolicyLink() {
    val context = LocalContext.current
    var unavailable by remember { mutableStateOf(false) }
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        TextButton(
            onClick = {
                unavailable =
                    try {
                        context.startActivity(Intent(Intent.ACTION_VIEW, POLICY_URL.toUri()))
                        false
                    } catch (_: ActivityNotFoundException) {
                        true
                    } catch (_: SecurityException) {
                        true
                    }
            },
            modifier = Modifier.heightIn(min = 48.dp),
        ) { Text("Privacy policy") }
        if (unavailable) {
            Text("Couldn’t open the policy. Copy this address into a browser.")
            SelectionContainer { Text(POLICY_URL) }
        }
    }
}
