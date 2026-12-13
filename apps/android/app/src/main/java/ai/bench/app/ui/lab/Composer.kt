package ai.bench.app.ui.lab

import ai.bench.app.ui.theme.Leading
import ai.bench.app.ui.theme.Weight
import androidx.compose.ui.unit.dp
import ai.bench.app.ui.theme.Tint
import ai.bench.app.ui.theme.Size
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Bench
import ai.bench.app.data.BenchStore
import ai.bench.app.data.LabStore
import ai.bench.app.data.LabUnit
import ai.bench.app.data.ProviderInfo
import ai.bench.app.data.labContext
import ai.bench.app.data.lab.Act
import ai.bench.app.data.lab.Command
import ai.bench.app.data.lab.ComposerFile
import ai.bench.app.data.lab.ComposerState
import ai.bench.app.data.lab.Role
import ai.bench.app.data.lab.Tone
import ai.bench.app.data.lab.automations
import ai.bench.app.data.lab.choiceOf
import ai.bench.app.data.lab.commands
import ai.bench.app.data.lab.composerSpec
import ai.bench.app.data.lab.matchCommands
import ai.bench.app.data.lab.modelGroups
import ai.bench.app.data.lab.needsUnits
import ai.bench.app.data.lab.problemQuestion
import ai.bench.app.data.lab.pulseOf
import ai.bench.app.data.lab.unitTone
import ai.bench.app.ui.Picked
import ai.bench.app.ui.theme.Mono
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Code
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.Pause
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextOverflow
import kotlinx.coroutines.launch

// The composer sheet (Design-brief.md, "The composer", phone): the text with the keyboard, the
// files as thumbnails or cards, then + (Photos, Camera, Files, Paste), / (commands), Talk, the
// model chip and send. Set to a System, its name is a chip and three suggestions fill the text.
// What it says comes from composerSpec; which model runs is startChoice. Nothing is sent until
// the person presses send.

/** Where the words go: Home, a System, a conversation already open, or a code folder. */
data class ComposeTarget(val unit: LabUnit? = null, val replyTo: String? = null, val codeId: String? = null, val codeName: String? = null)

private enum class Panel { None, Attach, Commands, Ask, Pause, Open, Code }

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun ComposerSheet(
    store: BenchStore,
    lab: LabStore,
    start: ComposeTarget,
    initialText: String = "",
    onDismiss: () -> Unit,
    onOpen: (String) -> Unit,
    onApp: (String) -> Unit,
    onPause: (String) -> Unit,
    onSearch: (String) -> Unit,
    onSettings: () -> Unit,
) {
    val c = Bench.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val state by store.state.collectAsState()
    val units = lab.units.collectAsState().value.orEmpty()
    var target by remember { mutableStateOf(start) }
    // What is typed and not sent is kept per place (Home, a System, a conversation), so closing the
    // sheet and opening it again finds it. Sending clears it; the files are kept in memory only.
    val drafts = ai.bench.app.data.ComposerDrafts.shared
    val place = remember(start) {
        when {
            start.replyTo != null -> ai.bench.app.data.ComposerDrafts.session(start.replyTo)
            start.unit != null -> ai.bench.app.data.ComposerDrafts.unit(start.unit.ref)
            start.codeId != null -> "code:${start.codeId}"
            else -> ai.bench.app.data.ComposerDrafts.HOME
        }
    }
    val startText = initialText.ifBlank { drafts.text(place) }
    var field by remember { mutableStateOf(TextFieldValue(startText, TextRange(startText.length))) }
    var files by remember { mutableStateOf(drafts.files<Picked>(place)) }
    LaunchedEffect(field.text) { if (field.text != initialText || initialText.isBlank()) drafts.setText(field.text, place) }
    LaunchedEffect(files) { drafts.setFiles(files, place) }
    var panel by remember { mutableStateOf(Panel.None) }
    var providers by remember { mutableStateOf<List<ProviderInfo>?>(null) }
    var picked by remember { mutableStateOf<Pair<String, String?>?>(null) }
    var choosing by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf<String?>(null) }
    var failed by remember { mutableStateOf<String?>(null) }
    val focus = remember { FocusRequester() }
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    LaunchedEffect(Unit) {
        providers = runCatching { store.api.providers() }.getOrDefault(emptyList())
        runCatching { focus.requestFocus() }
    }

    val text = field.text
    val cs = ComposerState(target = target.unit, replying = target.replyTo != null, text = text,
        files = files.map { ComposerFile(it.name, it.size, it.type.startsWith("image/")) },
        providers = providers, defaults = state.defaults, picked = picked, busy = busy != null)
    val spec = composerSpec(cs)
    val choice = choiceOf(cs)
    // Typing "/" first opens the commands, filtered as the person types.
    val typingCommand = text.startsWith("/") && !text.contains(' ')
    val showPanel = if (typingCommand && panel == Panel.None) Panel.Commands else panel

    fun setText(t: String) { field = TextFieldValue(t, TextRange(t.length)) }

    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(8)) { uris ->
        files = files + uris.map { Picked.of(context.contentResolver, it) }; panel = Panel.None
    }
    val docs = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { uris ->
        files = files + uris.map { Picked.of(context.contentResolver, it) }; panel = Panel.None
    }
    var shot by remember { mutableStateOf<android.net.Uri?>(null) }
    val camera = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { ok ->
        shot?.takeIf { ok }?.let { files = files + Picked.of(context.contentResolver, it) }; panel = Panel.None
    }
    fun takePhoto() {
        val dir = java.io.File(context.cacheDir, "camera").apply { mkdirs() }
        val f = java.io.File(dir, "photo-${System.currentTimeMillis()}.jpg")
        val uri = androidx.core.content.FileProvider.getUriForFile(context, context.packageName + ".files", f)
        shot = uri
        camera.launch(uri)
    }
    val cameraPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        if (ok) takePhoto() else failed = "Bench needs the camera permission to take a photo."
    }
    val talk = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        r.data?.getStringArrayListExtra(android.speech.RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()?.let { heard ->
            setText(if (text.isBlank()) heard else "${text.trimEnd()} $heard")
        }
    }

    fun paste() {
        val clip = (context.getSystemService(android.content.Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager).primaryClip
        val item = clip?.takeIf { it.itemCount > 0 }?.getItemAt(0)
        when {
            item?.uri != null -> files = files + Picked.of(context.contentResolver, item.uri)
            !item?.text.isNullOrBlank() -> setText(if (text.isBlank()) item!!.text.toString() else "${text.trimEnd()} ${item!!.text}")
            else -> failed = "Nothing to paste."
        }
        panel = Panel.None
    }

    fun send() {
        val t = text.trim()
        if (t.isEmpty() || busy != null || choice?.blocked != null || providers == null) return
        failed = null
        busy = "Starting…"
        val title = if (t.length > 60) t.take(57) + "…" else t
        val sending = files
        val to = target
        val ch = choice
        scope.launch {
            runCatching {
                suspend fun upload(id: String) = sending.mapIndexed { i, f ->
                    busy = "Uploading ${i + 1} of ${sending.size}…"
                    store.api.upload(id, f.name, f.type, f.size, { context.contentResolver.openInputStream(f.uri) ?: error("Cannot read ${f.name}") }) {}
                }
                when {
                    to.replyTo != null -> { store.api.send(to.replyTo, t, upload(to.replyTo)); to.replyTo }
                    to.codeId != null -> {
                        if (sending.isEmpty()) store.api.createTask(to.codeId, title, t, null).id
                        else store.api.createTask(to.codeId, title, null, null).also { s -> store.api.send(s.id, t, upload(s.id)) }.id
                    }
                    // A System's session: its id and the person's words. The server adds its notes,
                    // checks and recent events (docs/SYSTEMS.md section 12).
                    to.unit != null -> {
                        if (sending.isEmpty()) store.api.createSession(null, prompt = t, title = title, providerId = ch?.providerId, modelId = ch?.modelId, unitId = to.unit.ref).id
                        else store.api.createSession(null, title = title, providerId = ch?.providerId, modelId = ch?.modelId, unitId = to.unit.ref).also { s -> store.api.send(s.id, t, upload(s.id)) }.id
                    }
                    else -> {
                        val ctx = labContext(units)
                        if (sending.isEmpty()) store.api.createSession(null, prompt = t, title = title, context = ctx, providerId = ch?.providerId, modelId = ch?.modelId).id
                        else store.api.createSession(null, title = title, providerId = ch?.providerId, modelId = ch?.modelId).also { s -> store.api.send(s.id, t, upload(s.id), context = ctx) }.id
                    }
                }
            }.onSuccess { id -> drafts.clear(place); onDismiss(); onOpen(id) }
                .onFailure { failed = it.message ?: "Could not start." }
            busy = null
        }
    }

    fun pick(cmd: Command) {
        when (cmd.name) {
            "/ask" -> { setText(""); panel = Panel.Ask }
            "/fix" -> {
                val u = needsUnits(units).firstOrNull() ?: return
                target = ComposeTarget(unit = u)
                setText(pulseOf(u)?.takeIf { it.failing }?.let { problemQuestion(it, u.name) } ?: "What is wrong with ${u.name}?")
                panel = Panel.None
            }
            "/new" -> { target = ComposeTarget(); setText("Set up something new that runs on its own: "); panel = Panel.None }
            "/code" -> { setText(""); panel = Panel.Code }
            "/pause" -> { setText(""); panel = Panel.Pause }
            "/open" -> { setText(""); panel = Panel.Open }
            "/search" -> { onDismiss(); onSearch("") }
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        // At full height (the command list, the keyboard) the sheet stops below the status bar,
        // as every other sheet in the app does.
        modifier = Modifier.statusBarsPadding(),
        sheetState = sheet,
        shape = RoundedCornerShape(topStart = (Bench.spec.radius * 2).dp, topEnd = (Bench.spec.radius * 2).dp),
        containerColor = c.surface1,
        dragHandle = { GrabHandle() },
        contentWindowInsets = { WindowInsets(0) },
    ) {
        Column(Modifier.fillMaxWidth().navigationBarsPadding().imePadding().tagsAsIds().testTag("composer.sheet")) {
            // The sheet is its own window: its keyboard and focus are read here, not outside it.
            val keyboard = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
            val focusManager = androidx.compose.ui.platform.LocalFocusManager.current
            // A list under the tools takes the keyboard's place; closing it brings the keyboard back.
            fun openList() { focusManager.clearFocus(); keyboard?.hide() }
            fun closeList() { runCatching { focus.requestFocus() }; keyboard?.show() }
            // Set to a System or a code folder: its name as a chip, × to send to Home instead.
            val chip = spec.first(Role.TargetChip)
            if (chip != null || target.codeId != null) {
                Row(Modifier.padding(start = Space.s20, end = Space.s20, bottom = Space.xs)) {
                    TargetChip(chip?.text ?: target.codeName.orEmpty(), chip?.tone ?: Tone.Plain, code = chip == null, canRemove = target.replyTo == null) {
                        target = ComposeTarget()
                    }
                }
            }
            BasicTextField(
                field, { field = it; failed = null },
                textStyle = TextStyle(fontSize = Type.lg, lineHeight = Leading.lg, color = c.text),
                cursorBrush = SolidColor(c.accent),
                modifier = Modifier.fillMaxWidth().heightIn(min = Size.thumb, max = Size.sheetMaxText).padding(horizontal = Space.s20, vertical = Space.sm)
                    .focusRequester(focus).testTag("composer.text"),
                decorationBox = { inner ->
                    Box {
                        if (text.isEmpty()) Text(spec.first(Role.Composer)!!.text, fontSize = Type.lg, lineHeight = Leading.lg, color = c.dotIdle)
                        inner()
                    }
                },
            )
            if (files.isNotEmpty()) Row(
                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(start = Space.s20, end = Space.s20, top = Space.s10, bottom = Space.md),
                horizontalArrangement = Arrangement.spacedBy(Space.sm),
            ) { files.forEach { f -> Attachment(f) { files = files - f } } }
            val sugs = spec.of(Role.Suggestion)
            if (sugs.isNotEmpty()) FlowRow(
                Modifier.padding(start = Space.s20, end = Space.s20, top = Space.xs, bottom = Space.md),
                horizontalArrangement = Arrangement.spacedBy(Space.sm), verticalArrangement = Arrangement.spacedBy(Space.sm),
            ) { sugs.forEach { s -> Suggestion(s.text) { setText(s.text) } } }
            val line = failed?.let { it to Tone.Bad } ?: busy?.takeIf { it.startsWith("Uploading") }?.let { it to Tone.Muted }
                ?: spec.first(Role.ModelLine)?.let { it.text to it.tone }
            if (line != null) ModelLine(line.first, line.second, link = when {
                failed != null || busy != null -> null
                choice?.blocked != null && picked == null -> "Open Settings"
                else -> "Change"
            }) { if (choice?.blocked != null && picked == null) { onDismiss(); onSettings() } else choosing = true }

            // The tools.
            Row(Modifier.fillMaxWidth().padding(start = Space.s14, end = Space.md, top = Space.xs, bottom = Space.md), verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space.s6)) {
                Tool(Icons.Outlined.Add, "Add files", on = showPanel == Panel.Attach, tag = "composer.attach") {
                    panel = if (panel == Panel.Attach) Panel.None else Panel.Attach
                    if (panel == Panel.Attach) openList() else closeList()
                }
                ToolText("/", "Commands", on = showPanel in setOf(Panel.Commands, Panel.Ask, Panel.Pause, Panel.Open, Panel.Code), tag = "composer.commands") {
                    if (showPanel == Panel.Commands) { panel = Panel.None; if (typingCommand) setText(""); closeList() }
                    else { panel = Panel.Commands; if (text.isBlank()) setText("/"); openList() }
                }
                Tool(Icons.Outlined.Mic, "Talk", on = false, tag = "composer.talk") {
                    runCatching {
                        talk.launch(android.content.Intent(android.speech.RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
                            .putExtra(android.speech.RecognizerIntent.EXTRA_LANGUAGE_MODEL, android.speech.RecognizerIntent.LANGUAGE_MODEL_FREE_FORM))
                    }.onFailure { failed = "This phone has no speech recogniser." }
                }
                Spacer(Modifier.weight(1f))
                val m = spec.first(Role.ModelChip)!!
                ModelChip(m.text, m.tone) { choosing = true }
                val send = spec.first(Role.Send)!!
                Box(
                    Modifier.size(Size.send).clip(CircleShape).background(if (send.enabled) c.accent else c.lineStrong)
                        .clickable(enabled = send.enabled) { send() }.testTag("composer.send"),
                    contentAlignment = Alignment.Center,
                ) {
                    if (busy != null) CircularProgressIndicator(Modifier.size(Size.iconSm), strokeWidth = Size.ring, color = c.onAccent)
                    else Icon(Icons.Outlined.ArrowUpward, send.text, tint = if (send.enabled) c.onAccent else c.surface1, modifier = Modifier.size(Size.icon))
                }
            }

            when (showPanel) {
                Panel.Attach -> PanelList {
                    MenuRow(Icons.Outlined.Image, "Photos", "Screenshots, charts") { photos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) }
                    MenuRow(Icons.Outlined.PhotoCamera, "Camera", "A screen, a receipt, a whiteboard") {
                        if (androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.CAMERA) == android.content.pm.PackageManager.PERMISSION_GRANTED) takePhoto()
                        else cameraPermission.launch(android.Manifest.permission.CAMERA)
                    }
                    MenuRow(Icons.Outlined.Description, "Files", "Logs, CSVs, documents") { docs.launch("*/*") }
                    MenuRow(Icons.Outlined.ContentPaste, "Paste", "The picture or words you just copied", last = true) { paste() }
                }
                Panel.Commands -> PanelList {
                    val list = matchCommands(commands(units), if (typingCommand) text else "")
                    if (list.isEmpty()) Text("No command starts with that", fontSize = Type.sm, color = c.muted, modifier = Modifier.padding(horizontal = Space.s20, vertical = Space.md))
                    list.forEachIndexed { i, cmd ->
                        MenuRow(commandIcon(cmd.name), cmd.title, cmd.detail, trailing = cmd.name, enabled = cmd.enabled, last = i == list.lastIndex, tag = "composer.cmd${cmd.name.replace('/', '.')}") { pick(cmd) }
                    }
                }
                Panel.Ask, Panel.Pause -> PanelList {
                    val list = automations(units)
                    PanelHead(if (showPanel == Panel.Ask) "Ask which automation?" else "Pause or resume which?") { panel = Panel.Commands }
                    list.forEachIndexed { i, u ->
                        UnitPick(u, if (showPanel == Panel.Pause) (if (u.isPaused) "Paused · tap to resume" else "Running") else null, last = i == list.lastIndex) {
                            if (showPanel == Panel.Ask) { target = ComposeTarget(unit = u); panel = Panel.None } else { onDismiss(); onPause(u.ref) }
                        }
                    }
                }
                Panel.Open -> PanelList {
                    val apps = units.filter { it.isApp && !it.isDraft && !it.isArchived }.sortedBy { it.name.lowercase() }
                    PanelHead("Open which app?") { panel = Panel.Commands }
                    apps.forEachIndexed { i, a -> MenuRow(Icons.Outlined.GridView, a.name, "", last = i == apps.lastIndex) { onDismiss(); onApp(a.ref) } }
                }
                Panel.Code -> PanelList {
                    PanelHead("Change code in which folder?") { panel = Panel.Commands }
                    state.projects.sortedBy { it.name.lowercase() }.forEachIndexed { i, p ->
                        MenuRow(Icons.Outlined.Code, p.name, "Bench works on its own branch", last = i == state.projects.lastIndex) {
                            target = ComposeTarget(codeId = p.id, codeName = p.name); panel = Panel.None
                        }
                    }
                }
                Panel.None -> {}
            }
        }
    }

    if (choosing) ModelSheet(providers.orEmpty(), state.defaults, picked, onPick = { picked = it; choosing = false }, onSettings = { choosing = false; onDismiss(); onSettings() }) { choosing = false }
}

private fun commandIcon(name: String): ImageVector = when (name) {
    "/ask" -> Icons.Outlined.ChatBubbleOutline
    "/fix" -> Icons.Outlined.ErrorOutline
    "/new" -> Icons.Outlined.Add
    "/code" -> Icons.Outlined.Code
    "/pause" -> Icons.Outlined.Pause
    "/open" -> Icons.Outlined.GridView
    else -> Icons.Outlined.Search
}

@Composable
private fun TargetChip(name: String, tone: Tone, code: Boolean, canRemove: Boolean, onRemove: () -> Unit) {
    val c = Bench.colors
    Row(
        Modifier.height(Size.buttonSm - Space.s6).clip(CircleShape).background(c.accent.copy(alpha = Tint.soft))
            .padding(start = Space.s6, end = if (canRemove) Space.xxs else Space.sm).testTag("composer.target"),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (code) Icon(Icons.Outlined.Code, null, tint = c.accent, modifier = Modifier.size(Size.iconXs)) else Glyph(tone, Size.iconXs)
        Spacer(Modifier.width(Space.s6))
        Text(name, fontSize = Type.sm, color = c.accent, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = Size.sheetMaxText))
        if (canRemove) Icon(Icons.Outlined.Close, "Send to Home instead", tint = c.accent.copy(alpha = 0.7f),
            modifier = Modifier.padding(start = Space.xxs).size(Size.removeDot).clip(CircleShape).clickable(onClick = onRemove).padding(Space.xs))
    }
}

@Composable
private fun Suggestion(text: String, onClick: () -> Unit) {
    val c = Bench.colors
    Box(
        Modifier.height(Size.buttonSm).clip(CircleShape).border(Size.hairline, c.lineStrong, CircleShape)
            .clickable(onClick = onClick).padding(horizontal = Space.md).testTag("composer.suggestion"),
        contentAlignment = Alignment.Center,
    ) { Text(text, fontSize = Type.md, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis) }
}

@Composable
private fun ModelLine(text: String, tone: Tone, link: String?, onLink: () -> Unit) {
    val c = Bench.colors
    val bad = tone == Tone.Bad
    Row(Modifier.fillMaxWidth().padding(start = Space.s20, end = Space.s20, top = Space.xs, bottom = Space.s10), verticalAlignment = Alignment.Top) {
        Icon(if (bad) Icons.Outlined.WarningAmber else Icons.Outlined.Info, null, tint = if (bad) c.bad else c.muted, modifier = Modifier.padding(top = Space.xxs).size(Size.iconXs))
        Spacer(Modifier.width(Space.sm))
        // The fix sits at the end of the sentence, as a link.
        val words = androidx.compose.ui.text.buildAnnotatedString {
            append(text)
            if (link != null) {
                append(" ")
                withLink(androidx.compose.ui.text.LinkAnnotation.Clickable("fix", androidx.compose.ui.text.TextLinkStyles(
                    androidx.compose.ui.text.SpanStyle(color = if (bad) c.bad else c.accent,
                        textDecoration = if (bad) androidx.compose.ui.text.style.TextDecoration.Underline else null))) { onLink() }) { append(link) }
            }
        }
        Text(words, fontSize = Type.sm, lineHeight = Leading.sm, color = if (bad) c.bad else c.muted, modifier = Modifier.weight(1f).testTag("composer.modelline"))
    }
}

@Composable
private fun Tool(icon: ImageVector, label: String, on: Boolean, tag: String, onClick: () -> Unit) {
    val c = Bench.colors
    Box(Modifier.size(Size.tool).clip(CircleShape).background(if (on) c.accent.copy(alpha = Tint.soft) else c.surface1).clickable(onClick = onClick).testTag(tag), contentAlignment = Alignment.Center) {
        Icon(icon, label, tint = if (on) c.accent else c.text, modifier = Modifier.size(Size.icon))
    }
}

@Composable
private fun ToolText(symbol: String, label: String, on: Boolean, tag: String, onClick: () -> Unit) {
    val c = Bench.colors
    Box(Modifier.size(Size.tool).clip(CircleShape).background(if (on) c.accent.copy(alpha = Tint.soft) else c.surface1).clickable(onClick = onClick).testTag(tag)
        .semantics { contentDescription = label }, contentAlignment = Alignment.Center) {
        Text(symbol, fontSize = Type.lg, color = if (on) c.accent else c.text)
    }
}

@Composable
private fun ModelChip(label: String, tone: Tone, onClick: () -> Unit) {
    val c = Bench.colors
    // No model ready: the warning colour and its icon say it at rest (the sentence shows once
    // there is something to send). A fallback: the accent. As the Mac draws it.
    val fg = when (tone) { Tone.Accent -> c.accent; Tone.Bad -> c.warn; else -> c.text }
    val bg = when (tone) { Tone.Accent -> c.accent.copy(alpha = Tint.soft); Tone.Bad -> c.warn.copy(alpha = Tint.soft); else -> c.surface3 }
    Row(
        Modifier.height(Size.modelChip).clip(CircleShape).background(bg).clickable(onClick = onClick).padding(start = if (tone == Tone.Bad) Space.s10 else Space.md, end = Space.s10).testTag("composer.model"),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (tone == Tone.Bad) Icon(Icons.Outlined.WarningAmber, null, tint = fg, modifier = Modifier.padding(end = Space.xs).size(Size.iconXs))
        Text(label, fontSize = Type.md, color = fg, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = Size.sheetMaxText))
        Icon(Icons.Outlined.ExpandMore, null, tint = fg, modifier = Modifier.padding(start = Space.xxs).size(Size.iconSm))
    }
}

@Composable
private fun PanelList(content: @Composable () -> Unit) {
    val c = Bench.colors
    Column(Modifier.fillMaxWidth().heightIn(max = Size.sheetMaxText * 2.6f).verticalScroll(rememberScrollState())) {
        Box(Modifier.fillMaxWidth().height(Size.hairline).background(c.line))
        content()
        Spacer(Modifier.height(Space.sm))
    }
}

@Composable
private fun PanelHead(title: String, onBack: () -> Unit) {
    val c = Bench.colors
    Row(Modifier.fillMaxWidth().padding(start = Space.s20, end = Space.lg, top = Space.md, bottom = Space.xs), verticalAlignment = Alignment.CenterVertically) {
        Text(title, fontSize = Type.sm, fontWeight = Weight.medium, color = c.muted, modifier = Modifier.weight(1f))
        Text("All commands", fontSize = Type.sm, fontWeight = Weight.medium, color = c.accent,
            modifier = Modifier.clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).clickable(onClick = onBack).padding(Space.xs))
    }
}

@Composable
private fun MenuRow(icon: ImageVector, title: String, detail: String, trailing: String? = null, enabled: Boolean = true, last: Boolean = false, tag: String? = null, onClick: () -> Unit) {
    val c = Bench.colors
    Column {
        Row(
            Modifier.fillMaxWidth().clickable(enabled = enabled, onClick = onClick).then(if (tag != null) Modifier.testTag(tag) else Modifier)
                .padding(horizontal = Space.s20, vertical = Space.md),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(Size.fileIcon).clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).background(c.surface3), contentAlignment = Alignment.Center) {
                Icon(icon, null, tint = if (enabled) c.text else c.dotIdle, modifier = Modifier.size(Size.iconSm))
            }
            Spacer(Modifier.width(Space.md))
            Column(Modifier.weight(1f)) {
                Text(title, fontSize = Type.md, fontWeight = Weight.medium, color = if (enabled) c.text else c.dotIdle, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (detail.isNotBlank()) Text(detail, fontSize = Type.sm, lineHeight = Leading.sm, color = if (enabled) c.muted else c.dotIdle, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
            if (trailing != null) Text(trailing, fontSize = Type.sm, fontFamily = Mono, color = c.muted, modifier = Modifier.padding(start = Space.sm))
        }
        if (!last) Box(Modifier.padding(start = Space.s20 + Size.fileIcon + Space.md).fillMaxWidth().height(Size.hairline).background(c.line))
    }
}

@Composable
private fun UnitPick(u: LabUnit, line: String?, last: Boolean, onClick: () -> Unit) {
    val c = Bench.colors
    Column {
        Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = Space.s20, vertical = Space.md), verticalAlignment = Alignment.CenterVertically) {
            Glyph(unitTone(u), Size.glyph)
            Spacer(Modifier.width(Space.md))
            Column(Modifier.weight(1f)) {
                Text(u.name, fontSize = Type.md, fontWeight = Weight.medium, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (line != null) Text(line, fontSize = Type.sm, color = c.muted)
            }
        }
        if (!last) RowDivider(Space.s20 + Size.glyph + Space.md)
    }
}

/** A file waiting to be sent: a picture as a thumbnail, anything else as a card with its size. */
@Composable
private fun Attachment(f: Picked, onRemove: () -> Unit) {
    val c = Bench.colors
    val context = LocalContext.current
    val image = f.type.startsWith("image/")
    val thumb by produceState<ImageBitmap?>(null, f.uri) {
        if (image) value = runCatching {
            if (android.os.Build.VERSION.SDK_INT >= 29) context.contentResolver.loadThumbnail(f.uri, android.util.Size(192, 192), null).asImageBitmap()
            else context.contentResolver.openInputStream(f.uri)?.use { android.graphics.BitmapFactory.decodeStream(it) }?.asImageBitmap()
        }.getOrNull()
    }
    Box(Modifier.padding(top = Space.s6, end = Space.s6).testTag("composer.file")) {
        if (image) {
            Box(Modifier.size(Size.thumb).clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).background(c.surface3).border(Size.hairline, c.line, RoundedCornerShape(Bench.spec.radiusSm.dp)), contentAlignment = Alignment.Center) {
                val t = thumb
                if (t != null) Image(t, f.name, contentScale = ContentScale.Crop, modifier = Modifier.size(Size.thumb))
                else Icon(Icons.Outlined.Image, f.name, tint = c.muted, modifier = Modifier.size(Size.icon))
            }
        } else {
            Row(Modifier.height(Size.fileCard).widthIn(max = Size.sheetMaxText * 1.4f).clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).background(c.surface3)
                .padding(start = Space.s10, end = Space.md), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(Size.fileIcon, Size.fileIcon + Space.s6).clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).background(c.surface1).border(Size.hairline, c.lineStrong, RoundedCornerShape(Bench.spec.radiusSm.dp)),
                    contentAlignment = Alignment.Center) {
                    Text(f.name.substringAfterLast('.', "").take(4).uppercase().ifBlank { "FILE" }, fontSize = Type.xs, color = c.muted, maxLines = 1)
                }
                Spacer(Modifier.width(Space.s10))
                Column {
                    Text(f.name, fontSize = Type.md, fontWeight = Weight.medium, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(sizeWords(f.size), fontSize = Type.sm, color = c.muted)
                }
            }
        }
        Box(
            Modifier.align(Alignment.TopEnd).offset(x = Space.s6, y = -Space.s6).size(Size.removeDot).clip(CircleShape).background(c.accent).clickable(onClick = onRemove),
            contentAlignment = Alignment.Center,
        ) { Icon(Icons.Outlined.Close, "Remove ${f.name}", tint = c.onAccent, modifier = Modifier.size(Size.iconXs - Space.xxs)) }
    }
}

fun sizeWords(bytes: Long): String = when {
    bytes < 0 -> ""
    bytes < 1024 -> "$bytes B"
    bytes < 1024 * 1024 -> "${bytes / 1024} KB"
    else -> String.format(java.util.Locale.US, "%.1f MB", bytes / 1048576.0)
}

/** The model sheet: providers grouped, the default marked; one that is not ready stays listed with why and "Set up". */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ModelSheet(
    providers: List<ProviderInfo>,
    defaults: ai.bench.app.data.Defaults,
    picked: Pair<String, String?>?,
    onPick: (Pair<String, String?>?) -> Unit,
    onSettings: () -> Unit,
    onDone: () -> Unit,
) {
    val c = Bench.colors
    val groups = modelGroups(providers, defaults, picked)
    ModalBottomSheet(
        onDismissRequest = onDone,
        modifier = Modifier.statusBarsPadding(),
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        shape = RoundedCornerShape(topStart = (Bench.spec.radius * 2).dp, topEnd = (Bench.spec.radius * 2).dp),
        containerColor = c.surface1, dragHandle = { GrabHandle() },
    ) {
        Column(Modifier.fillMaxWidth().tagsAsIds().verticalScroll(rememberScrollState()).padding(bottom = Space.s20).testTag("composer.models")) {
            Row(Modifier.fillMaxWidth().padding(start = Space.s20, end = Space.lg, bottom = Space.sm), verticalAlignment = Alignment.CenterVertically) {
                Text("Model", fontSize = Type.lg, fontWeight = Weight.medium, color = c.text, modifier = Modifier.weight(1f))
                Text("Done", fontSize = Type.md, fontWeight = Weight.medium, color = c.accent,
                    modifier = Modifier.clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).clickable(onClick = onDone).padding(Space.xs))
            }
            groups.forEach { g ->
                Text(g.title, fontSize = Type.sm, fontWeight = Weight.medium, color = c.muted,
                    modifier = Modifier.padding(start = Space.s20, end = Space.s20, top = Space.lg, bottom = Space.xs))
                if (!g.ready) {
                    Row(Modifier.fillMaxWidth().padding(horizontal = Space.s20, vertical = Space.sm), verticalAlignment = Alignment.CenterVertically) {
                        // Said once: its state, then the way to fix it.
                        Text(g.why, fontSize = Type.md, color = c.muted, modifier = Modifier.weight(1f))
                        Text("Set up", fontSize = Type.md, fontWeight = Weight.medium, color = c.accent,
                            modifier = Modifier.clip(RoundedCornerShape(50)).clickable(onClick = onSettings).padding(Space.sm))
                    }
                }
                g.models.forEachIndexed { i, m ->
                    Row(
                        Modifier.fillMaxWidth().clickable { onPick(if (m.providerId == defaults.providerId && m.modelId == defaults.modelId) null else m.providerId to m.modelId) }
                            .padding(horizontal = Space.s20, vertical = Space.md),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(m.label, fontSize = Type.md, fontWeight = Weight.medium, color = c.text, modifier = Modifier.weight(1f))
                        if (m.selected) Icon(Icons.Outlined.Check, "Chosen", tint = c.accent, modifier = Modifier.size(Size.icon))
                    }
                    if (i < g.models.lastIndex) RowDivider(Space.s20)
                }
            }
        }
    }
}
