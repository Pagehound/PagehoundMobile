package codes.noli.pagehound

import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.viewinterop.AndroidView
import codes.noli.pagehound.Library as app
import java.util.UUID
import org.mozilla.geckoview.*
import org.mozilla.geckoview.GeckoSession.PromptDelegate.*

private object BrowserRuntime {
    var runtime: GeckoRuntime? = null
}

@Composable
internal fun ServerTools() {
    val grant = app.grant ?: return
    val client = app.client ?: return
    if (grant.has("file")) {
        FileScreen(grant.getString("file"))
        return
    }
    var target by remember(grant) { mutableStateOf(client.fileTarget(grant.getString("url"))) }
    var pending by remember(grant) { mutableStateOf("") }
    pending.takeIf { it.isNotEmpty() }?.let { destination ->
        Confirm("Leave this page and choose a file?", { pending = "" }) { app.files(destination) }
    }
    val context = LocalContext.current.applicationContext
    val runtime = remember {
        BrowserRuntime.runtime
            ?: GeckoRuntime.create(
                    context,
                    GeckoRuntimeSettings.Builder()
                        .enterpriseRootsEnabled(BuildConfig.FIXTURE)
                        .consoleOutput(false)
                        .debugLogging(false)
                        .remoteDebuggingEnabled(false)
                        .build(),
                )
                .also { BrowserRuntime.runtime = it }
    }
    val scope = remember(grant) { UUID.randomUUID().toString() }
    val browser =
        remember(scope) {
            GeckoSession(
                GeckoSessionSettings.Builder().usePrivateMode(true).contextId(scope).build()
            )
        }
    var loading by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf("") }
    DisposableEffect(browser) {
        var first = true
        browser.navigationDelegate =
            object : GeckoSession.NavigationDelegate {
                override fun onLoadRequest(
                    s: GeckoSession,
                    r: GeckoSession.NavigationDelegate.LoadRequest,
                ): GeckoResult<AllowOrDeny> {
                    val bootstrap = first && r.uri == grant.getString("url")
                    first = false
                    val allowed =
                        app.grant === grant &&
                            app.client === client &&
                            (bootstrap || client.toolPage(r.uri)) &&
                            r.target != GeckoSession.NavigationDelegate.TARGET_WINDOW_NEW
                    val file = client.fileTarget(r.uri)
                    if (!bootstrap && app.grant === grant && app.client === client) {
                        if (file == "/upload") {
                            pending = file
                        } else if (!allowed) error = "This page is outside server tools."
                        else if (file.isNotEmpty()) target = file
                        else if (
                            android.net.Uri.parse(r.uri).path !in
                                listOf("/web/art/search", "/web/themes")
                        )
                            target = ""
                    }
                    return GeckoResult.fromValue(
                        if (allowed) AllowOrDeny.ALLOW else AllowOrDeny.DENY
                    )
                }

                override fun onSubframeLoadRequest(
                    s: GeckoSession,
                    r: GeckoSession.NavigationDelegate.LoadRequest,
                ) = GeckoResult.fromValue(AllowOrDeny.DENY)

                override fun onLoadError(
                    s: GeckoSession,
                    uri: String?,
                    e: WebRequestError,
                ): GeckoResult<String>? {
                    error = "Couldn’t open these server tools. Close and try again."
                    loading = false
                    return null
                }
            }
        browser.progressDelegate =
            object : GeckoSession.ProgressDelegate {
                override fun onPageStop(s: GeckoSession, success: Boolean) {
                    loading = false
                }
            }
        browser.promptDelegate =
            object : GeckoSession.PromptDelegate {
                override fun onFilePrompt(
                    s: GeckoSession,
                    p: FilePrompt,
                ): GeckoResult<PromptResponse>? {
                    if (app.grant === grant && target.isNotEmpty()) pending = target
                    return GeckoResult.fromValue(p.dismiss())
                }
            }
        browser.open(runtime)
        browser.load(
            GeckoSession.Loader()
                .uri(grant.getString("url"))
                .headerFilter(GeckoSession.HEADER_FILTER_UNRESTRICTED_UNSAFE)
                .additionalHeaders(
                    mapOf("Cookie" to "__Host-pagehound-open=" + grant.getString("ticket"))
                )
        )
        onDispose {
            browser.close()
            runtime.storageController.clearDataForSessionContext(scope)
        }
    }
    Column {
        if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (error != "") Text(error, pad, color = colors.error)
        if (target.isNotEmpty())
            Action(
                if (target == "/themes") "Choose theme file"
                else if (target == "/upload") "Upload book" else "Choose image"
            ) {
                pending = target
            }
        AndroidView(
            {
                object : GeckoView(it) {
                        override fun dispatchDragEvent(event: android.view.DragEvent): Boolean =
                            false
                    }
                    .apply { setSession(browser) }
            },
            Modifier.fillMaxSize(),
        )
    }
}
