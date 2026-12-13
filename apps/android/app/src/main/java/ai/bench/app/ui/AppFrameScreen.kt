package ai.bench.app.ui

import android.annotation.SuppressLint
import android.content.Intent
import android.net.Uri
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.OpenInBrowser
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import ai.bench.app.data.AppGateway
import ai.bench.app.data.BenchError
import ai.bench.app.data.BenchStore
import ai.bench.app.data.LabOpen
import ai.bench.app.data.LabStore
import ai.bench.app.data.LabUnit
import ai.bench.app.data.promiseFact
import ai.bench.app.data.worstPromise
import ai.bench.app.ui.theme.Bench
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Weight
import ai.bench.app.ui.theme.Leading
import ai.bench.app.ui.theme.Size
import ai.bench.app.data.lab.Role
import ai.bench.app.data.lab.SpecElement
import ai.bench.app.data.lab.Tone
import ai.bench.app.data.lab.appFrameOpens
import ai.bench.app.data.lab.appFrameSpec
import ai.bench.app.ui.lab.Glyph
import ai.bench.app.ui.lab.PrimaryButton
import ai.bench.app.ui.lab.weightOf
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.style.TextAlign
import kotlinx.coroutines.launch

/**
 * The App frame (Design-brief.md, App frame, Android): a top bar over a full-bleed WebView.
 * The WebView talks to a loopback gateway, which carries each request to the Bench server's
 * native App route with the person's token and the App's ticket, so the App runs on its own
 * origin and never sees either.
 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
fun AppFrameScreen(
    store: BenchStore,
    lab: LabStore,
    ref: String,
    onBack: () -> Unit,
) {
    val c = Bench.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snapshot = lab.units.collectAsState().value?.firstOrNull { it.id == ref || it.slug == ref }
    var unit by remember(ref) { mutableStateOf<LabUnit?>(snapshot) }
    var open by remember(ref) { mutableStateOf<LabOpen?>(null) }
    var opening by remember(ref) { mutableStateOf(true) }
    var error by remember(ref) { mutableStateOf<String?>(null) }
    var attempt by remember(ref) { mutableIntStateOf(0) }
    var loaded by remember(ref) { mutableStateOf(false) }
    var webView by remember { mutableStateOf<WebView?>(null) }
    val dialogs = remember(ref) { AppWebDialogs() }

    LaunchedEffect(ref) {
        if (unit == null) runCatching { store.api.labUnit(ref) }.onSuccess { unit = it }
    }
    LaunchedEffect(ref, attempt) {
        opening = true
        error = null
        loaded = false
        try {
            // A pause that reaches the App is read first: an App stopped with its automation is
            // not opened at all; the frame shows its paused state instead (AppFrameSpec).
            runCatching { lab.unit(ref) }.onSuccess { unit = it }
            if (appFrameOpens(unit)) open = store.api.openApp(ref)
            else open = null
        } catch (e: BenchError) {
            error = e.message
        } finally {
            opening = false
        }
    }
    val spec = appFrameSpec(unit)
    val opens = appFrameOpens(unit)
    var resuming by remember(ref) { mutableStateOf(false) }

    val o = open
    val gateway = remember(o) {
        o?.let { AppGateway(store.api, unit?.ref ?: ref, it.unit?.slug ?: "", it.ticket) }
    }
    LaunchedEffect(gateway) { gateway?.start() }
    // Each effect closes only its own gateway. The WebView is destroyed by its own view's
    // onRelease below: reading `webView` here destroyed the new page when the gateway first
    // arrived (the cleanup of the effect with no gateway ran after the new WebView was made).
    DisposableEffect(gateway) {
        onDispose { gateway?.close() }
    }

    Column(Modifier.fillMaxSize().background(c.bg)) {
        Row(
            Modifier.fillMaxWidth().statusBarsPadding().height(48.dp).background(c.surfaceRail).padding(horizontal = 2.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(onClick = onBack, modifier = Modifier.size(44.dp)) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back", tint = c.text)
            }
            HealthDot(unit?.state, 8.dp)
            Text(
                unit?.name ?: "App",
                fontSize = Type.md, fontWeight = Weight.medium, color = c.text,
                maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).padding(start = Space.sm),
            )
            IconButton(onClick = { if (error != null) attempt++ else webView?.reload() }, modifier = Modifier.size(44.dp)) {
                Icon(Icons.Default.Refresh, "Reload", tint = c.muted)
            }
            IconButton(
                onClick = { o?.url?.let { url -> runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) } } },
                modifier = Modifier.size(44.dp),
            ) {
                Icon(Icons.Default.OpenInBrowser, "Open in browser", tint = c.muted)
            }
            // The "…" menu: pin the App to Home, or take it off.
            val pins by lab.pins.collectAsState()
            val pinned = pins.any { it.kind == "unit" && it.id == (unit?.ref ?: ref) }
            var menu by remember { mutableStateOf(false) }
            Box {
                IconButton(onClick = { menu = true }, modifier = Modifier.size(44.dp).testTag("app.menu")) {
                    Icon(Icons.Default.MoreVert, "More", tint = c.muted)
                }
                androidx.compose.material3.DropdownMenu(menu, { menu = false }, containerColor = c.surface1) {
                    androidx.compose.material3.DropdownMenuItem({ Text(ai.bench.app.data.lab.pinWords(pinned), fontSize = Type.md, color = c.text) },
                        { menu = false; scope.launch { runCatching { lab.setPin("unit", unit?.ref ?: ref, !pinned) } } },
                        modifier = Modifier.testTag("app.menu.pin"))
                }
            }
        }

        // Kept open while its automation is paused: a slim, untoned note across the top.
        if (opens) spec.first(Role.Notice)?.let { n ->
            Row(Modifier.fillMaxWidth().background(c.surfaceRail).padding(horizontal = Space.lg, vertical = Space.sm).testTag("app.paused.note"),
                verticalAlignment = Alignment.CenterVertically) {
                Glyph(Tone.Paused, Size.iconXs)
                Spacer(Modifier.width(Space.sm))
                Text(n.text, fontSize = Type.sm, color = c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }

        Box(Modifier.weight(1f).fillMaxWidth().navigationBarsPadding()) {
            if (!opens && unit != null) {
                PausedState(spec, resuming) { e ->
                    resuming = true
                    scope.launch {
                        runCatching { lab.lifecycle(e.target, "resume") }
                        resuming = false
                        attempt++
                    }
                }
                return@Box
            }
            if (gateway != null) {
                key(gateway) {
                    AndroidView(
                        modifier = Modifier.fillMaxSize(),
                        factory = { ctx ->
                            WebView(ctx).apply {
                                setBackgroundColor(c.bg.toArgb())
                                settings.javaScriptEnabled = true
                                settings.domStorageEnabled = true
                                settings.databaseEnabled = true
                                settings.allowFileAccess = false
                                settings.allowContentAccess = false
                                settings.mediaPlaybackRequiresUserGesture = true
                                webChromeClient = dialogs.client
                                webViewClient = object : WebViewClient() {
                                    override fun onPageFinished(view: WebView, url: String) {
                                        loaded = true
                                    }

                                    override fun onReceivedError(view: WebView, req: WebResourceRequest, err: WebResourceError) {
                                        if (req.isForMainFrame) error = err.description?.toString() ?: "The App did not answer"
                                    }

                                    override fun onReceivedHttpError(view: WebView, req: WebResourceRequest, res: WebResourceResponse) {
                                        if (req.isForMainFrame && (res.statusCode >= 500 || res.statusCode == 401 || res.statusCode == 403)) {
                                            error = "The App answered ${res.statusCode}"
                                        }
                                    }

                                    override fun shouldOverrideUrlLoading(view: WebView, req: WebResourceRequest): Boolean {
                                        val url = req.url
                                        val here = gateway.url("/")
                                        if (url.toString().startsWith(here.substringBeforeLast("/"))) return false
                                        if (url.scheme in setOf("http", "https", "mailto", "tel")) {
                                            runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, url).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
                                        }
                                        return true
                                    }
                                }
                                webView = this
                                loadUrl(gateway.url(o?.let { startPath(it) } ?: "/"))
                            }
                        },
                        onRelease = { w ->
                            dialogs.cancelAll()
                            if (webView === w) webView = null
                            w.stopLoading()
                            w.destroy()
                        },
                    )
                }
            }
            AppWebDialogHost(dialogs, unit?.name ?: "App")
            if (error != null) DownState(
                name = unit?.name ?: "App",
                unit = unit,
                message = error ?: "",
                pageUrl = o?.url,
                onRetry = { attempt++ },
                onOpen = { url -> runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) } },
            )
            else if (opening || !loaded) Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Space.sm)) {
                    Text(unit?.name ?: "App", fontSize = Type.lg, fontWeight = Weight.medium, color = c.text)
                    Text("Opening…", fontSize = Type.sm, color = c.muted)
                }
            }
        }
    }
}

/** Stopped with its automation, or paused on its own: a calm state whose one action resumes it. */
@Composable
private fun PausedState(spec: ai.bench.app.data.lab.Spec, busy: Boolean, onResume: (SpecElement) -> Unit) {
    val c = Bench.colors
    Box(Modifier.fillMaxSize().background(c.bg).testTag("app.paused"), contentAlignment = Alignment.Center) {
        Column(Modifier.padding(Space.xl).fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
            Glyph(Tone.Paused, Size.iconButton)
            spec.first(Role.StateLine)?.let { Text(it.text, fontSize = Type.xl, fontWeight = weightOf(it.type), color = c.text, textAlign = TextAlign.Center, modifier = Modifier.padding(top = Space.md)) }
            (spec.first(Role.Cause) ?: spec.first(Role.Quote))?.let {
                Text(it.text, fontSize = Type.md, lineHeight = Leading.md, color = c.muted, textAlign = TextAlign.Center, modifier = Modifier.padding(top = Space.sm))
            }
            spec.first(Role.Primary)?.let { p ->
                PrimaryButton(if (busy) "Resuming…" else p.text, Modifier.padding(top = Space.lg).testTag("app.paused.resume"), enabled = !busy) { onResume(p) }
            }
        }
    }
}

/** The App's own start page, with the ticket query removed: the gateway adds the ticket. */
private fun startPath(open: LabOpen): String {
    val url = open.url
    val origin = open.origin
    if (url.isBlank()) return "/"
    val after = if (url.startsWith(origin)) url.substring(origin.length) else {
        runCatching { Uri.parse(url).encodedPath ?: "/" }.getOrDefault("/")
    }
    val path = after.substringBefore('?').ifEmpty { "/" }
    val query = after.substringAfter('?', "").split('&').filter { it.isNotBlank() && !it.startsWith("bench_app_ticket=") }.joinToString("&")
    return if (query.isEmpty()) path else "$path?$query"
}

@Composable
private fun DownState(
    name: String,
    unit: LabUnit?,
    message: String,
    pageUrl: String?,
    onRetry: () -> Unit,
    onOpen: (String) -> Unit,
) {
    val c = Bench.colors
    val w = unit?.let { worstPromise(it) }
    Box(Modifier.fillMaxSize().background(c.bg), contentAlignment = Alignment.Center) {
        Column(
            Modifier.padding(Space.xl).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(Space.sm),
        ) {
            Text("The $name is not answering", fontSize = Type.xl, fontWeight = Weight.medium, color = Bench.colors.text)
            Text(message, fontSize = Type.md, color = c.muted)
            if (w != null && w.state?.state != "kept") {
                Text(
                    "${w.says.ifBlank { w.name }}: ${promiseFact(w)}",
                    fontSize = Type.sm, color = c.muted,
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(Space.sm), modifier = Modifier.padding(top = Space.sm)) {
                Text(
                    "Try again", fontSize = Type.md, fontWeight = Weight.medium, color = c.onAccent,
                    modifier = Modifier.clip(RoundedCornerShape(10.dp)).background(c.accent).clickable(onClick = onRetry).padding(horizontal = Space.md, vertical = Space.sm),
                )
                pageUrl?.let { url ->
                    Text(
                        "Open in browser", fontSize = Type.md, fontWeight = Weight.medium, color = c.accent,
                        modifier = Modifier.clip(RoundedCornerShape(10.dp)).background(c.surface1).clickable { onOpen(url) }.padding(horizontal = Space.md, vertical = Space.sm),
                    )
                }
            }
        }
    }
}
