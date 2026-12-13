package ai.bench.app.ui.session

import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material.icons.outlined.Image
import androidx.compose.ui.graphics.graphicsLayer

import ai.bench.app.ui.sharedTitle

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.AttachFile
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.InputChip
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SmallFloatingActionButton
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import ai.bench.app.BenchApp
import ai.bench.app.data.Mode
import ai.bench.app.ui.ApprovalSheet
import ai.bench.app.data.Block
import ai.bench.app.data.blocks
import androidx.compose.foundation.border
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.draw.shadow
import ai.bench.app.ui.Card
import ai.bench.app.ui.NavRow
import ai.bench.app.ui.SwitchRow
import ai.bench.app.ui.Custom
import ai.bench.app.ui.PickDialog
import ai.bench.app.ui.Confirm
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material.icons.filled.Check
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.height
import kotlinx.serialization.json.put
import kotlinx.serialization.json.contentOrNull
import androidx.compose.material.icons.filled.ArrowUpward
import ai.bench.app.ui.MarkdownText
import ai.bench.app.ui.MutedText
import ai.bench.app.ui.StatusDot
import ai.bench.app.ui.statusLabel
import ai.bench.app.ui.theme.Bench
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Leading
import ai.bench.app.data.lab.Tone
import ai.bench.app.data.lab.conversationChrome
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SessionScreen(vm: SessionViewModel, onBack: () -> Unit, onTask: (String) -> Unit = {}, onTerminal: () -> Unit = {}, onResume: () -> Unit = {}, onKeepWatching: (ai.bench.app.data.SchedulePrefill) -> Unit = {}, onOpen: (String) -> Unit = {},
                  systemName: (String) -> String? = { null }) {
    // When you last looked, read before this visit marks it seen: "Since you looked" starts there.
    val lookedAt = remember(vm.sessionId) { vm.store.state.value.sessions.firstOrNull { it.id == vm.sessionId }?.takeIf { it.unseen }?.seen_at }
    var recentOpen by remember { mutableStateOf(false) }
    var providers by remember { mutableStateOf<List<ai.bench.app.data.ProviderInfo>>(emptyList()) }
    var picking by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { providers = vm.providers() }
    // Seen on the way in and on the way out, so what arrived while it was open counts as seen too.
    DisposableEffect(vm.sessionId) {
        vm.markSeen()
        onDispose { vm.markSeen() }
    }
    val session by vm.session.collectAsState()
    val rows by vm.rows.collectAsState()
    val stream by vm.stream.collectAsState()
    val approvals by vm.approvals.collectAsState()
    val loading by vm.loading.collectAsState()
    val hasOlder by vm.hasOlder.collectAsState()
    val suggestion by vm.suggestion.collectAsState()
    var savingRecipe by remember { mutableStateOf(false) }
    val attachments by vm.attachments.collectAsState()
    val busy by vm.busyApprovals.collectAsState()
    val thinking by vm.thinking.collectAsState()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    val list = rememberLazyListState()
    // What is typed and not sent is kept per conversation, so leaving and coming back finds it.
    val draftField = remember(vm.sessionId) { ai.bench.app.data.DraftField(ai.bench.app.data.ComposerDrafts.session(vm.sessionId)) }
    var draft by remember(vm.sessionId) { mutableStateOf(draftField.text) }
    // Saved at once, not after a pause, so leaving the page right after typing loses nothing.
    LaunchedEffect(draft) { draftField.text = draft }
    val haptics = androidx.compose.ui.platform.LocalHapticFeedback.current
    var menu by remember { mutableStateOf(false) }
    var modeMenu by remember { mutableStateOf(false) }
    var renaming by remember { mutableStateOf(false) }

    val running = session?.status == "running"
    val cwd = session?.cwd.orEmpty()
    // A System's conversation is this same screen; only its own words differ (ConversationsSpec.kt).
    val chrome = session?.let { s -> s.unit_id?.let(systemName)?.let { conversationChrome(s, it, approvals.isNotEmpty()) } }

    LaunchedEffect(Unit) { vm.errors.collect { snackbar.showSnackbar(it) } }

    // A file shared into the app while this session was chosen lands here.
    val shared by BenchApp.instance.pendingShare.collectAsState()
    LaunchedEffect(shared) {
        if (shared.isNotEmpty()) {
            vm.attach(context.contentResolver, shared)
            BenchApp.instance.pendingShare.value = emptyList()
        }
    }
    val sharedText by BenchApp.instance.pendingText.collectAsState()
    LaunchedEffect(sharedText) {
        sharedText?.let { t -> draft = if (draft.isBlank()) t else draft.trimEnd() + "\n\n" + t; BenchApp.instance.pendingText.value = null }
    }

    // Live dictation: words land in the message box as you speak. What was typed before the
    // take stays put; the take replaces itself as the recogniser revises it.
    var beforeTake by remember { mutableStateOf("") }
    val live = rememberLiveDictation { heard, _ -> draft = if (beforeTake.isBlank()) heard else beforeTake.trimEnd() + " " + heard }
    val askMic = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok -> if (ok) { beforeTake = draft; live.start() } }
    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(8)) { uris ->
        if (uris.isNotEmpty()) vm.attach(context.contentResolver, uris)
    }
    // Dictation goes through the phone's own speech recogniser and lands in the message box.
    val dictate = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        r.data?.getStringArrayListExtra(android.speech.RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()?.let { said -> draft = if (draft.isBlank()) said else "$draft $said" }
    }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { uris ->
        if (uris.isNotEmpty()) vm.attach(context.contentResolver, uris)
    }

    // The transcript is drawn bottom-up (reverseLayout): it opens on the latest message, and
    // while you are at the bottom, new messages and streaming text keep it there without any
    // scrolling of ours. Scrolled up to read, it stays put. Where you were reading is kept per
    // session and restored next time; at the bottom, nothing is kept and it opens at the end.
    val bl = remember(rows) { blocks(rows) }
    val files = remember(vm.sessionId) { SessionFiles(vm.api, vm.sessionId) }
    LaunchedEffect(bl) { files.stat(bl.mapNotNull { (it as? Block.Turn)?.reply?.takeIf { r -> r.isNotEmpty() } }) }
    val atBottom by remember { derivedStateOf { list.firstVisibleItemIndex == 0 && list.firstVisibleItemScrollOffset < 48 } }
    // Following the conversation: on while you're at the bottom, off once you scroll up to read,
    // on again when you come back down, jump to latest, or send. A list keeps the item you were
    // looking at in place when one is added below it, so following means scrolling to the new one.
    var restored by remember(vm.sessionId) { mutableStateOf(false) }
    var stick by remember(vm.sessionId) { mutableStateOf(true) }
    LaunchedEffect(list) {
        snapshotFlow { list.isScrollInProgress to atBottom }.collect { (scrolling, bottom) -> if (scrolling || bottom) stick = bottom }
    }
    // How many messages arrived since you scrolled up to read; shown on the jump button.
    var seenAt by remember(vm.sessionId) { mutableStateOf(0) }
    LaunchedEffect(stick, bl.size) { if (stick) seenAt = bl.size }
    val unseen = (bl.size - seenAt).coerceAtLeast(0)
    val newest = (if (stream.text.isNotEmpty() || stream.thinking.isNotEmpty()) "stream" else "") + (bl.lastOrNull()?.key ?: "") + approvals.size
    // Following: hold the newest item in place without an animated scroll per step, which
    // fought the list's own movement. Only nudge when something actually pushed it off.
    LaunchedEffect(newest) {
        if (stick && restored && (list.firstVisibleItemIndex != 0 || list.firstVisibleItemScrollOffset != 0)) list.scrollToItem(0)
    }
    val memory = remember { BenchApp.instance.getSharedPreferences("scroll", 0) }
    LaunchedEffect(bl.isNotEmpty(), loading) {
        if (restored || bl.isEmpty() || loading) return@LaunchedEffect
        restored = true
        val key = memory.getString(vm.sessionId, null)
        val i = key?.substringBefore('|')?.let { k -> listKeys(bl, stream.text.isNotEmpty()).indexOf(k) } ?: -1
        if (i > 0) list.scrollToItem(i, key!!.substringAfter('|').toIntOrNull() ?: 0) else list.scrollToItem(0)
    }
    DisposableEffect(vm.sessionId) {
        onDispose {
            val e = memory.edit()
            if (list.firstVisibleItemIndex == 0 && list.firstVisibleItemScrollOffset < 48) e.remove(vm.sessionId)
            else list.layoutInfo.visibleItemsInfo.firstOrNull()?.let { e.putString(vm.sessionId, "${it.key}|${list.firstVisibleItemScrollOffset}") }
            e.apply()
        }
    }

    Scaffold(
        // The screen handles the bottom itself: the message box sits on the keyboard when it is
        // up and above the navigation bar when it is down, never both.
        contentWindowInsets = androidx.compose.foundation.layout.WindowInsets(0),
        snackbarHost = { SnackbarHost(snackbar) },
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(containerColor = Bench.colors.bg),
                navigationIcon = { IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back") } },
                modifier = Modifier.pointerInput(Unit) {
                    // Swipe down on the header: the Recent sheet, to jump without going Home.
                    var pulled = 0f
                    detectVerticalDragGestures(onDragStart = { pulled = 0f }) { _, dy -> pulled += dy; if (pulled > 60f) { recentOpen = true; pulled = -10_000f } }
                },
                title = {
                    val st = session?.status ?: "idle"
                    val waiting = approvals.isNotEmpty() || st == "waiting"
                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(session?.title ?: "Session", maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 17.sp, fontWeight = FontWeight.Medium, modifier = Modifier.sharedTitle(vm.sessionId))
                        if (chrome != null) Text(
                            "${chrome.state} · ${chrome.where}", fontSize = 12.5.sp, maxLines = 1,
                            color = when (chrome.tone) { Tone.Waiting -> Bench.colors.warn; Tone.Accent -> Bench.colors.accent; Tone.Bad -> Bench.colors.bad; else -> Bench.colors.muted },
                        ) else Text(
                            if (waiting) "Needs you" else statusLabel(st) + (session?.let { " · " + Mode.of(it.permission_mode).label } ?: ""),
                            fontSize = 12.5.sp, maxLines = 1,
                            color = when { waiting -> Bench.colors.warn; st == "running" -> Bench.colors.accent; st == "error" -> Bench.colors.bad; else -> Bench.colors.muted },
                        )
                    }
                },
                actions = {
                    IconButton(onClick = onTerminal) { Icon(Icons.Default.Terminal, "Terminal") }
                    IconButton(onClick = { menu = true }) { Icon(Icons.Default.MoreVert, "Session settings") }
                },
            )
        },
        containerColor = Bench.colors.bg,
    ) { pad -> androidx.compose.runtime.CompositionLocalProvider(LocalMessageActions provides MessageActions(
        quote = { t -> draft = (if (draft.isBlank()) "" else draft.trimEnd() + "\n\n") + quoted(t) },
        retry = { t -> scope.launch { haptics.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.LongPress); stick = true; list.scrollToItem(0); vm.send(t) } },
    )) { WithFiles(files) {
        Column(Modifier.fillMaxSize().padding(pad).consumeWindowInsets(pad).imePadding()) {
            // In a call: listening, how freely it speaks, and Stop.
            val meeting by vm.store.meeting.collectAsState()
            LaunchedEffect(vm.sessionId) { vm.store.loadMeeting() }
            meeting?.takeIf { it.session_id == vm.sessionId }?.let { m -> CallBar(m, vm.store) }
            var since by remember(vm.sessionId) { mutableStateOf<String?>(null) }
            LaunchedEffect(loading, lookedAt) { if (!loading && lookedAt != null && since == null) since = vm.sinceYouLooked(lookedAt) }
            since?.let { line ->
                Row(
                    Modifier.padding(horizontal = Space.lg, vertical = Space.xs).fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Bench.colors.surface1).clickable { since = null }.padding(horizontal = 14.dp, vertical = 10.dp),
                ) {
                    Text(
                        androidx.compose.ui.text.buildAnnotatedString {
                            withStyle(androidx.compose.ui.text.SpanStyle(fontWeight = FontWeight.SemiBold, color = Bench.colors.text)) { append("Since you looked: ") }
                            append(line)
                        },
                        fontSize = 14.sp, lineHeight = 20.sp, color = Bench.colors.muted,
                    )
                }
            }
            Box(Modifier.weight(1f)) {
                LazyColumn(
                    state = list,
                    reverseLayout = true,
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(start = Space.lg, end = Space.lg, top = Space.md, bottom = Space.lg),
                    verticalArrangement = Arrangement.spacedBy(18.dp, Alignment.Bottom),
                ) {
                    // Newest first: item 0 sits at the bottom of the screen.
                    if (stream.text.isNotEmpty() || stream.thinking.isNotEmpty()) item("stream") {
                        Column(verticalArrangement = Arrangement.spacedBy(Space.xs)) {
                            if (stream.thinking.isNotEmpty() && stream.text.isEmpty()) MutedText("Thinking…")
                            val smooth = rememberSmoothText(stream.text)
                            if (smooth.isNotEmpty()) MarkdownText(smooth)
                        }
                    }
                    items(bl.asReversed(), key = { it.key }, contentType = { it::class }) { b ->
                        Box {
                            when (b) {
                                is Block.User -> TranscriptRow(b.row, cwd, thinking, vm::openThinking)
                                is Block.Note -> TranscriptRow(b.row, cwd, thinking, vm::openThinking)
                                is Block.Turn -> TurnBlock(b, running && b.key == bl.lastOrNull()?.key, cwd, thinking, vm::openThinking)
                            }
                        }
                    }
                    if (!loading && rows.isEmpty()) item("empty") {
                        MutedText("Nothing here yet. Tell Claude what to work on.", Modifier.fillMaxWidth().padding(Space.xl))
                    }
                    if (loading && rows.isEmpty()) item("loading") { ai.bench.app.ui.TranscriptSkeleton() }
                    if (hasOlder) item("older") {
                        // Reaching the top loads the earlier part on its own.
                        LaunchedEffect(Unit) { vm.loadOlder() }
                        Box(Modifier.fillMaxWidth().padding(Space.md), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp) }
                    }
                }
                androidx.compose.animation.AnimatedVisibility(
                    !atBottom, Modifier.align(Alignment.BottomCenter).padding(Space.md),
                    enter = androidx.compose.animation.fadeIn() + androidx.compose.animation.scaleIn(initialScale = 0.8f),
                    exit = androidx.compose.animation.fadeOut() + androidx.compose.animation.scaleOut(targetScale = 0.8f),
                ) {
                    Row(
                        Modifier.height(36.dp).shadow(8.dp, RoundedCornerShape(18.dp)).background(Bench.colors.surface3, RoundedCornerShape(18.dp))
                            .clip(RoundedCornerShape(18.dp)).clickable { stick = true; scope.launch { list.animateScrollToItem(0) } }.padding(horizontal = 14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(Icons.Default.KeyboardArrowDown, null, modifier = Modifier.size(18.dp))
                        Text(if (unseen > 0) "$unseen new" else "Latest", fontSize = 13.5.sp)
                    }
                }
            }

            session?.pause?.let { p ->
                Text(
                    p.message.ifBlank { "Paused by the usage limit" },
                    color = Bench.colors.warn,
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.fillMaxWidth().background(Bench.colors.warn.copy(alpha = 0.10f)).padding(horizontal = Space.lg, vertical = Space.sm),
                )
            }

            val commands by vm.commands.collectAsState()
            val slash = if (draft.startsWith("/") && !draft.contains(' ')) commands.filter { it.name.startsWith(draft.drop(1), ignoreCase = true) }.take(6) else emptyList()
            if (slash.isNotEmpty()) {
                Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp).background(Bench.colors.surface2, RoundedCornerShape(22.dp)).clip(RoundedCornerShape(22.dp))) {
                    slash.forEach { cmd ->
                        Column(Modifier.fillMaxWidth().clickable { draft = "/${cmd.name} " }.padding(horizontal = 16.dp, vertical = 10.dp)) {
                            Text("/" + cmd.name + if (cmd.argumentHint.isNotBlank()) " " + cmd.argumentHint else "", fontFamily = ai.bench.app.ui.theme.Mono, fontSize = 14.sp)
                            if (cmd.description.isNotBlank()) Text(cmd.description, fontSize = 12.5.sp, color = Bench.colors.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
            } else if (!session?.next_steps.isNullOrEmpty() && !running && approvals.isEmpty() && draft.isEmpty()) {
                // What the reply offered to do next ("Then: …"): a tap puts it in the composer.
                Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 2.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    session?.next_steps.orEmpty().forEach { step ->
                        Text(step, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.background(Bench.colors.surface1, RoundedCornerShape(18.dp)).clickable { draft = step }.padding(horizontal = 14.dp, vertical = 9.dp))
                    }
                }
            } else if (suggestion.isNotBlank() && !running && approvals.isEmpty() && draft.isEmpty()) {
                Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 2.dp)) {
                    Text(suggestion, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.background(Bench.colors.surface1, RoundedCornerShape(18.dp)).clickable { draft = suggestion }.padding(horizontal = 14.dp, vertical = 9.dp))
                }
            }

            if (attachments.isNotEmpty()) {
                LazyRow(contentPadding = PaddingValues(horizontal = Space.lg, vertical = Space.xs), horizontalArrangement = Arrangement.spacedBy(Space.sm)) {
                    items(attachments, key = { it.key }) { a ->
                        ai.bench.app.ui.AttachmentTile(
                            a.name, a.uri, a.type.startsWith("image/"), a.size,
                            progress = if (a.ref == null) a.progress else null, error = a.error,
                        ) { vm.removeAttachment(a.key) }
                    }
                }
            }

            val pending = approvals.firstOrNull()
            var takingOver by remember { mutableStateOf(false) }
            val closedNote = chrome?.closedNote
            if (closedNote != null) {
                // Closed: read-only, with Reopen where the composer was (R7).
                Column(
                    Modifier.fillMaxWidth().navigationBarsPadding().padding(start = Space.md, end = Space.md, top = Space.s6, bottom = Space.md)
                        .background(Bench.colors.surface2, RoundedCornerShape(Bench.spec.radius.dp)).padding(Space.lg),
                    verticalArrangement = Arrangement.spacedBy(Space.md),
                ) {
                    Text(closedNote, fontSize = Type.md, lineHeight = Leading.md, color = Bench.colors.muted)
                    ai.bench.app.ui.lab.TonalButton(chrome.action) { vm.setClosed(false) }
                }
            } else if (pending != null) {
                ApprovalSheet(pending, cwd, onAnswer = { vm.answer(pending.id, it) }, busy = pending.id in busy, waiting = approvals.size, onTakeOver = { takingOver = true })
                if (takingOver) ai.bench.app.ui.BrowserView(vm.api) { takingOver = false }
            } else Composer(
                placeholder = chrome?.placeholder,
                model = session?.let { modelLine(it, providers) } ?: "",
                onModel = { picking = true },
                draft = draft,
                onDraft = { draft = it },
                running = running,
                canSend = draft.isNotBlank() || attachments.any { it.ref != null },
                onAttach = { picker.launch("*/*") },
                onPhotos = { photos.launch(androidx.activity.result.PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) },
                listening = live.listening,
                level = live.level,
                onDictate = if (live.available) ({
                    when {
                        live.listening -> live.stop()
                        androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.RECORD_AUDIO) == android.content.pm.PackageManager.PERMISSION_GRANTED -> { beforeTake = draft; live.start() }
                        else -> askMic.launch(android.Manifest.permission.RECORD_AUDIO)
                    }
                }) else ({ runCatching { dictate.launch(android.content.Intent(android.speech.RecognizerIntent.ACTION_RECOGNIZE_SPEECH).putExtra(android.speech.RecognizerIntent.EXTRA_LANGUAGE_MODEL, android.speech.RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)) }; Unit }),
                onSend = {
                    if (live.listening) live.stop()
                    haptics.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.TextHandleMove)
                    val text = draft
                    draft = ""
                    stick = true
                    scope.launch { list.scrollToItem(0); if (!vm.send(text)) draft = text }
                },
                onStop = { vm.interrupt() },
            )
        }
    } } }

    if (menu) session?.let { ses ->
        SessionSheet(ses, providers, vm, conversation = chrome?.action, onDismiss = { menu = false }, onRename = { menu = false; renaming = true }, onTask = onTask, onResume = { menu = false; onResume() }, onDeleted = onBack,
            onRecipe = { menu = false; savingRecipe = true },
            onKeepWatching = { menu = false; onKeepWatching(ai.bench.app.data.SchedulePrefill(ses.title, firstPrompt(rows), ses.project_id)) })
    }
    if (savingRecipe) session?.let { ses ->
        ai.bench.app.ui.SaveRecipeSheet(vm.store, ses.title, firstPrompt(rows), ses.project_id, onDismiss = { savingRecipe = false }) { savingRecipe = false }
    }

    if (recentOpen) RecentSheet(vm.store, vm.sessionId, onDismiss = { recentOpen = false }) { recentOpen = false; onOpen(it) }

    if (picking) session?.let { ses ->
        ModelSheet(ses, providers, onDismiss = { picking = false }) { vm.configure(it) }
    }

    if (renaming) {
        var title by remember { mutableStateOf(session?.title.orEmpty()) }
        AlertDialog(
            onDismissRequest = { renaming = false },
            title = { Text("Rename session") },
            text = { OutlinedTextField(title, { title = it }, singleLine = true) },
            confirmButton = { TextButton(onClick = { renaming = false; vm.rename(title) }, enabled = title.isNotBlank()) { Text("Rename") } },
            dismissButton = { TextButton(onClick = { renaming = false }) { Text("Cancel") } },
        )
    }
}

/** "Opus 4.7 · High": the session's model and effort, in words. */
private fun modelLine(s: ai.bench.app.data.Session, providers: List<ai.bench.app.data.ProviderInfo>): String {
    val m = providers.flatMap { it.models }.firstOrNull { it.id == s.model_id }?.label ?: "Default model"
    val e = s.effort?.let { ai.bench.app.data.Effort.of(it)?.label }
    return listOfNotNull(m, e).joinToString(" · ")
}

/** Choose the provider's model and the effort for this session; applies from the next turn. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ModelSheet(s: ai.bench.app.data.Session, providers: List<ai.bench.app.data.ProviderInfo>, onDismiss: () -> Unit, onSet: (kotlinx.serialization.json.JsonObject) -> Unit) {
    val c = Bench.colors
    androidx.compose.material3.ModalBottomSheet(onDismissRequest = onDismiss, modifier = Modifier.statusBarsPadding(), containerColor = c.surface2, shape = RoundedCornerShape(topStart = 30.dp, topEnd = 30.dp), dragHandle = { Box(Modifier.padding(top = 12.dp, bottom = 8.dp).size(36.dp, 4.dp).background(c.surface3, RoundedCornerShape(2.dp))) }) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).navigationBarsPadding().padding(start = 20.dp, end = 20.dp, bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text("Model", fontSize = 20.sp, fontWeight = FontWeight.Medium, modifier = Modifier.padding(start = 6.dp, bottom = 4.dp))
            // A short list: the provider in use, open; the rest fold behind their name (Claude's "More models").
            var open by remember { mutableStateOf(setOfNotNull(providers.firstOrNull { p -> p.models.any { it.id == s.model_id } }?.id ?: providers.firstOrNull { it.enabled && it.ready }?.id)) }
            providers.filter { it.enabled }.sortedByDescending { it.id in open }.forEach { p ->
                val shown = p.id in open
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 44.dp).clip(RoundedCornerShape(12.dp)).clickable { open = if (shown) open - p.id else open + p.id }.padding(horizontal = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(if (p.ready) p.name else "${p.name} · not set up", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = c.muted, modifier = Modifier.weight(1f))
                    if (!shown) Text("${p.models.count { it.enabled }}", fontSize = 13.sp, color = c.muted)
                    Icon(if (shown) Icons.Default.KeyboardArrowUp else Icons.Default.KeyboardArrowDown, null, tint = c.muted, modifier = Modifier.size(18.dp))
                }
                if (shown) p.models.filter { it.enabled }.forEach { m ->
                    val on = m.id == s.model_id
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 52.dp)
                            .background(if (on) c.accent.copy(alpha = 0.12f) else androidx.compose.ui.graphics.Color.Transparent, RoundedCornerShape(16.dp))
                            .then(if (p.ready) Modifier.clickable { onSet(kotlinx.serialization.json.buildJsonObject { put("providerId", p.id); put("modelId", m.id) }) } else Modifier)
                            .padding(horizontal = 14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(m.label, fontSize = 15.sp, color = if (p.ready) c.text else c.muted, modifier = Modifier.weight(1f))
                        if (on) Icon(Icons.Default.Check, null, tint = c.accent, modifier = Modifier.size(18.dp))
                    }
                }
            }
            Text("Effort", fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = c.muted, modifier = Modifier.padding(start = 6.dp, top = 18.dp, bottom = 8.dp))
            ai.bench.app.ui.Segmented(
                listOf("" to "Auto") + listOf("low", "medium", "high", "max").map { it to ai.bench.app.data.Effort.of(it)!!.label },
                s.effort ?: "",
                { e -> onSet(kotlinx.serialization.json.buildJsonObject { if (e.isEmpty()) put("effort", kotlinx.serialization.json.JsonNull) else put("effort", e) }) },
            )
            Text("Applies from your next message.", fontSize = 12.sp, color = c.muted, modifier = Modifier.padding(start = 6.dp, top = 10.dp))
        }
    }
}

@Composable
private fun Composer(
    placeholder: String?,
    model: String,
    onModel: () -> Unit,
    draft: String,
    onDraft: (String) -> Unit,
    running: Boolean,
    canSend: Boolean,
    onAttach: () -> Unit,
    onPhotos: () -> Unit,
    listening: Boolean,
    level: Float,
    onDictate: () -> Unit,
    onSend: () -> Unit,
    onStop: () -> Unit,
) {
    val c = Bench.colors
    Column(
        Modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .padding(start = 12.dp, end = 12.dp, top = 6.dp, bottom = 12.dp)
            .background(c.surface2, RoundedCornerShape(28.dp))
            .padding(6.dp),
    ) {
        androidx.compose.foundation.text.BasicTextField(
            value = draft,
            onValueChange = onDraft,
            textStyle = androidx.compose.ui.text.TextStyle(fontSize = 16.sp, lineHeight = 22.sp, color = c.text),
            cursorBrush = androidx.compose.ui.graphics.SolidColor(c.accent),
            modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp, max = 180.dp).padding(start = 14.dp, end = 14.dp, top = 12.dp, bottom = 6.dp),
            decorationBox = { inner ->
                Box {
                    if (draft.isEmpty()) Text(if (listening) "Listening…" else placeholder ?: if (running) "Queue a message" else "Message Claude", fontSize = 16.sp, color = c.muted)
                    inner()
                }
            },
        )
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            IconButton(onClick = onAttach, modifier = Modifier.size(40.dp)) { Icon(Icons.Default.Add, "Attach a file", tint = c.muted) }
            IconButton(onClick = onPhotos, modifier = Modifier.size(40.dp)) { Icon(Icons.Outlined.Image, "Attach photos", tint = c.muted) }
            Row(
                Modifier.height(32.dp).background(c.text.copy(alpha = 0.06f), RoundedCornerShape(16.dp)).clickable(onClick = onModel).padding(horizontal = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(model, fontSize = 13.sp, color = c.text.copy(alpha = 0.85f), maxLines = 1)
                Icon(Icons.Default.KeyboardArrowDown, null, tint = c.muted, modifier = Modifier.size(16.dp))
            }
            Box(Modifier.weight(1f))
            if (listening) {
                // Listening: the mic pulses with your voice; tap to stop.
                val pulse by androidx.compose.animation.core.animateFloatAsState(1f + level * 0.35f, androidx.compose.animation.core.spring(stiffness = 900f), label = "mic")
                FilledIconButton(
                    onClick = onDictate, modifier = Modifier.size(44.dp).graphicsLayer { scaleX = pulse; scaleY = pulse },
                    colors = IconButtonDefaults.filledIconButtonColors(containerColor = c.accent.copy(alpha = 0.2f), contentColor = c.accent),
                ) { Icon(Icons.Default.Mic, "Stop dictating") }
            } else if (running && !canSend) {
                // Stop takes Send's place and shape while Claude works.
                FilledIconButton(onClick = onStop, modifier = Modifier.size(44.dp), colors = IconButtonDefaults.filledIconButtonColors(containerColor = c.accent, contentColor = c.onAccent)) {
                    Box(Modifier.size(12.dp).background(c.onAccent, RoundedCornerShape(3.dp)))
                }
            } else if (!canSend) {
                IconButton(onClick = onDictate, modifier = Modifier.size(44.dp)) { Icon(Icons.Default.Mic, "Dictate", tint = c.muted) }
            } else {
                FilledIconButton(
                    onClick = onSend, enabled = canSend, modifier = Modifier.size(44.dp),
                    colors = IconButtonDefaults.filledIconButtonColors(containerColor = c.accent, contentColor = c.onAccent, disabledContainerColor = c.surface3, disabledContentColor = c.muted),
                ) { Icon(Icons.Default.ArrowUpward, "Send", modifier = Modifier.size(20.dp)) }
            }
        }
    }
}

/** The session's first message: what a recipe or a schedule made from it repeats. */
private fun firstPrompt(rows: List<ai.bench.app.data.Row>): String =
    rows.firstNotNullOfOrNull { (it as? ai.bench.app.data.Row.User)?.text?.takeIf { t -> t.isNotBlank() } }.orEmpty()

/** The list's keys in drawing order (newest first), for finding a remembered item again. */
private fun listKeys(bl: List<Block>, streaming: Boolean): List<String> =
    (if (streaming) listOf("stream") else emptyList()) + bl.asReversed().map { it.key }

/** Session settings, as its board draws it: rename, mode, the usage limit, spend by model, archive and delete. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SessionSheet(
    s: ai.bench.app.data.Session, providers: List<ai.bench.app.data.ProviderInfo>, vm: SessionViewModel,
    /** A System's conversation: Close conversation or Reopen, in place of Archive (R7). */
    conversation: String? = null,
    onDismiss: () -> Unit, onRename: () -> Unit, onTask: (String) -> Unit, onResume: () -> Unit, onDeleted: () -> Unit,
    onRecipe: () -> Unit = {}, onKeepWatching: () -> Unit = {},
) {
    val c = Bench.colors
    var mode by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    androidx.compose.material3.ModalBottomSheet(onDismissRequest = onDismiss, modifier = Modifier.statusBarsPadding(), containerColor = c.surface2, shape = RoundedCornerShape(topStart = 30.dp, topEnd = 30.dp),
        dragHandle = { Box(Modifier.padding(top = 12.dp, bottom = 8.dp).size(36.dp, 4.dp).background(c.surface3, RoundedCornerShape(2.dp))) }) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).navigationBarsPadding().padding(start = 16.dp, end = 16.dp, bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Text("Session", fontSize = 20.sp, fontWeight = FontWeight.Medium, modifier = Modifier.padding(start = 6.dp))
            Card {
                NavRow("Rename", null, s.title) { onRename() }
                NavRow("Permission mode", Mode.of(s.permission_mode).label) { mode = true }
                s.task_id?.let { t -> NavRow("Task", null, "Changes, log and loop") { onDismiss(); onTask(t) } }
                var routing by remember { mutableStateOf<kotlinx.serialization.json.JsonElement?>(null) }
                LaunchedEffect(s.id) { routing = vm.routing() }
                routing?.let { r ->
                    val all = (r as? kotlinx.serialization.json.JsonObject)?.get("all")?.let { (it as? kotlinx.serialization.json.JsonPrimitive)?.contentOrNull }
                    val off = (r as? kotlinx.serialization.json.JsonObject)?.get("enabled")?.toString() == "false"
                    val line = when {
                        all != null -> "All: ${ai.bench.app.ui.routingLabel(all, providers)}"
                        off -> "Off: as Claude Code decides"
                        else -> ai.bench.app.ui.TIERS.joinToString(" · ") { (k, label, _) -> "$label ${ai.bench.app.ui.routingLabel((r as kotlinx.serialization.json.JsonObject)[k]?.let { (it as? kotlinx.serialization.json.JsonPrimitive)?.contentOrNull }, providers)}" }
                    }
                    NavRow("Subagents", null, line, chevron = false)
                }
                if (s.claude_session_id != null) NavRow("Open in Claude Code", null, "Its own terminal UI, resumed on the server") { onResume() }
                SwitchRow("Resume after the usage limit", s.pause?.let { "Paused: ${it.message}" } ?: "Picks up where it stopped when the limit lifts", s.auto_resume ?: true) { vm.setAutoResume(it) }
                SwitchRow("Keep on Home", "Stays on Home after you've looked at it", s.pinned) { vm.setPinned(it) }
                if (s.pause != null) NavRow("Resume now", labelColor = c.accent, chevron = false) { vm.resumeNow(); onDismiss() }
            }
            // Doing it again: with new details each time, or on its own.
            Card {
                NavRow("Save as a recipe", null, "Run it again with new details") { onRecipe() }
                if (s.schedule_id == null && s.project_id != null) NavRow("Keep watching", null, "Run it again on a schedule, on one board") { onKeepWatching() }
            }
            val usage = s.model_usage?.entries?.mapNotNull { (k, v) -> (v as? kotlinx.serialization.json.JsonObject)?.get("cost")?.let { k to (it.toString().toDoubleOrNull() ?: 0.0) } }.orEmpty().sortedByDescending { it.second }
            Card {
                NavRow("Spend", ai.bench.app.data.Format.cost(s.cost), "${s.input_tokens + s.output_tokens} tokens", chevron = false)
                usage.forEach { (model, cost) ->
                    NavRow(providers.flatMap { it.models }.firstOrNull { it.name == model || it.id == model }?.label ?: model, ai.bench.app.data.Format.cost(cost), chevron = false)
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                if (conversation != null) ai.bench.app.ui.BigButton(conversation, Modifier.weight(1f), height = 52.dp) { vm.setClosed(s.archived_at == null); onDismiss() }
                else if (s.archived_at == null) ai.bench.app.ui.BigButton("Archive", Modifier.weight(1f), height = 52.dp) { vm.archive(onDeleted) }
                else ai.bench.app.ui.BigButton("Unarchive", Modifier.weight(1f), height = 52.dp) { vm.unarchive(); onDismiss() }
                ai.bench.app.ui.BigButton("Delete", Modifier.weight(1f), height = 52.dp, danger = true) { deleting = true }
            }
        }
    }
    if (mode) PickDialog("Permission mode", Mode.entries.map { it.wire to it.label }, s.permission_mode, onDismiss = { mode = false }) { vm.setMode(it) }
    if (deleting) Confirm("Delete this session?", "Its conversation is removed from Bench. This can't be undone.", "Delete", onDismiss = { deleting = false }) { vm.delete { onDismiss(); onDeleted() } }
}

/** Recent: the things you looked at, newest first, to jump between without going Home. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun RecentSheet(store: ai.bench.app.data.BenchStore, current: String, onDismiss: () -> Unit, onOpen: (String) -> Unit) {
    val c = Bench.colors
    val recent by store.recent.collectAsState()
    val st by store.state.collectAsState()
    val reports by store.reports.collectAsState()
    val list = recent.filter { it != current }.mapNotNull { id -> st.sessions.firstOrNull { it.id == id } }.take(8)
    androidx.compose.material3.ModalBottomSheet(modifier = Modifier.statusBarsPadding(), onDismissRequest = onDismiss, containerColor = c.surface2, shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        dragHandle = { Box(Modifier.padding(top = 12.dp, bottom = 8.dp).size(36.dp, 4.dp).background(c.surface3, RoundedCornerShape(2.dp))) }) {
        Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(start = 20.dp, end = 20.dp, bottom = 16.dp)) {
            Text("Recent", fontSize = 20.sp, fontWeight = FontWeight.SemiBold)
            Text("Swipe down on any header to open this", fontSize = 13.5.sp, color = c.muted, modifier = Modifier.padding(top = 2.dp, bottom = 8.dp))
            if (list.isEmpty()) Text("Nothing else yet.", fontSize = 15.sp, color = c.muted, modifier = Modifier.padding(vertical = 12.dp))
            list.forEachIndexed { i, s ->
                val waiting = st.approvals.any { it.session_id == s.id } || s.status == "waiting"
                val made = reports.firstOrNull { it.session_id == s.id }
                val (line, tone) = when {
                    waiting -> "Waiting for you" to c.warn
                    s.status == "running" -> "Working" to c.muted
                    s.status == "error" -> "Stopped with an error" to c.bad
                    made != null && !made.seen -> "Ready · ${made.kind}" to c.accent
                    made != null -> made.kind.replaceFirstChar { it.uppercase() } to c.muted
                    else -> statusLabel(s.status) to c.muted
                }
                if (i > 0) Box(Modifier.fillMaxWidth().height(1.dp).background(c.surface3))
                Row(Modifier.fillMaxWidth().clickable { onOpen(s.id) }.padding(vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(s.title, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(line, fontSize = 13.sp, color = tone, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    Text(ai.bench.app.data.Format.ago(s.updated_at), fontSize = 13.5.sp, color = c.muted)
                }
            }
        }
    }
}

/**
 * The call bar: the session is in a call. A one-on-one (only you in the call) hears you and
 * talks back freely; otherwise it speaks as your rule says. The voice is chosen here too.
 */
@Composable
private fun CallBar(m: ai.bench.app.data.MeetingState, store: ai.bench.app.data.BenchStore) {
    val c = Bench.colors
    val scope = rememberCoroutineScope()
    var picking by remember { mutableStateOf<String?>(null) }
    val words = mapOf("ask" to "Asks before each line", "some" to "Small talk on its own", "allow" to "Speaks freely")
    fun set(body: kotlinx.serialization.json.JsonObject) = scope.launch { runCatching { store.api.setMeeting(body) }.onSuccess { store.setMeeting(it) } }
    val voice = m.voices.firstOrNull { it.id == m.voice }?.name ?: "Voice"
    Column(
        Modifier.padding(horizontal = Space.lg, vertical = Space.xs).fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(c.surface1).padding(start = 14.dp, end = 6.dp, top = 8.dp, bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Box(Modifier.size(8.dp).background(c.bad, androidx.compose.foundation.shape.CircleShape))
            Column(Modifier.weight(1f)) {
                Text(
                    when { m.presenting -> if (m.trusted) "One-on-one · presenting" else "In a call · presenting"; m.trusted -> "One-on-one call"; m.ready.listen -> "In a call · listening"; else -> "In a call · can't hear it" },
                    fontSize = 14.sp, fontWeight = FontWeight.Medium,
                )
                (m.audio_problem?.let { "Its voice isn't reaching the call: $it" } ?: m.error)?.let { Text(it, fontSize = 12.5.sp, color = c.bad, maxLines = 2, overflow = TextOverflow.Ellipsis) }
            }
            androidx.compose.material3.TextButton(onClick = { scope.launch { runCatching { store.api.stopMeeting() }.onSuccess { store.setMeeting(it) } } }) { Text("Stop", color = c.muted) }
        }
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            CallChip("One-on-one", on = m.trusted) { set(kotlinx.serialization.json.buildJsonObject { put("trusted", !m.trusted) }) }
            if (!m.trusted) CallChip(words[m.speech] ?: m.speech) { picking = "speech" }
            if (m.ready.voice == "kokoro" && m.voices.isNotEmpty()) CallChip("Voice · $voice") { picking = "voice" }
        }
    }
    when (picking) {
        "speech" -> ai.bench.app.ui.PickDialog("In the call", words.entries.map { it.key to it.value }, m.speech, onDismiss = { picking = null }) { v ->
            picking = null; set(kotlinx.serialization.json.buildJsonObject { put("speech", v) })
        }
        "voice" -> ai.bench.app.ui.PickDialog("Voice", m.voices.map { it.id.toString() to "${it.name} · ${it.detail}" }, m.voice.toString(), onDismiss = { picking = null }) { v ->
            picking = null; set(kotlinx.serialization.json.buildJsonObject { put("voice", v.toInt()) })
        }
    }
}

@Composable
private fun CallChip(text: String, on: Boolean = false, onClick: () -> Unit) {
    val c = Bench.colors
    Text(
        text, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = if (on) c.onAccent else c.text,
        modifier = Modifier.clip(RoundedCornerShape(50)).background(if (on) c.accent else c.surface3).clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = 7.dp),
    )
}
