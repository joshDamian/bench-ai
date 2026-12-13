package ai.bench.app.ui.lab

import ai.bench.app.ui.theme.Leading
import ai.bench.app.ui.theme.Weight
import androidx.compose.ui.unit.dp
import ai.bench.app.ui.theme.Tint
import ai.bench.app.ui.theme.Size
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Bench
import ai.bench.app.data.BenchError
import ai.bench.app.data.BenchStore
import ai.bench.app.data.LabBudget
import ai.bench.app.data.LabEvent
import ai.bench.app.data.LabStore
import ai.bench.app.data.LabUnit
import ai.bench.app.data.ServerClock
import ai.bench.app.data.Session
import ai.bench.app.data.lab.ARCHIVE_WORDS
import ai.bench.app.data.lab.Act
import ai.bench.app.data.lab.Role
import ai.bench.app.data.lab.SpecElement
import ai.bench.app.data.lab.SystemState
import ai.bench.app.data.lab.Tone
import ai.bench.app.data.lab.checkFacts
import ai.bench.app.data.lab.checkSeen
import ai.bench.app.data.lab.checkText
import ai.bench.app.data.lab.jobFacts
import ai.bench.app.data.lab.jobNote
import ai.bench.app.data.lab.jobRhythm
import ai.bench.app.data.lab.pauseWords
import ai.bench.app.data.lab.pausableApps
import ai.bench.app.data.lab.pauseSheetSpec
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.selection.selectable
import ai.bench.app.data.lab.setUpText
import ai.bench.app.data.lab.systemSpec
import ai.bench.app.data.lab.systemSuggestions
import ai.bench.app.ui.theme.Mono
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.horizontalScroll
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import ai.bench.app.data.lab.partStatus
import ai.bench.app.data.lab.jobTail
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.Paid
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// A System on the phone (Design-brief.md, "View: a System", round 2): one screen that answers
// the visit whole. Drawn from systemSpec; depth is one tap (the "…" menu, a job's sheet, the
// four tiles).

/** What a System's page reads besides the System: its conversations, last event, notes, cost. */
class SystemData {
    var conversations by mutableStateOf<List<Session>?>(null)
    var lastEvent by mutableStateOf<LabEvent?>(null)
    var notesTitle by mutableStateOf<String?>(null)
    var budget by mutableStateOf<LabBudget?>(null)
}

/** The first heading of a notes file, as a person would title it. */
fun notesHeading(text: String): String =
    text.lineSequence().map { it.trim() }.firstOrNull { it.startsWith("#") }?.trimStart('#')?.trim()
        ?: text.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() }?.take(60).orEmpty()

@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
fun SystemView(
    store: BenchStore,
    lab: LabStore,
    ref: String,
    askPause: Boolean = false,
    onBack: () -> Unit,
    onApp: (String) -> Unit,
    onOpen: (String) -> Unit,
    onConversations: () -> Unit,
    onHistory: () -> Unit,
    onNotes: () -> Unit,
    onCost: () -> Unit,
    onCompose: (ComposeTarget, String) -> Unit,
    /** Another automation's page: the one this waits on. */
    onUnit: (String) -> Unit = {},
) {
    val c = Bench.colors
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    // The page's own state and its ways out, each in one object: as separate locals they
    // took every register this function has, and Android's verifier rejected the class.
    val ui = remember(ref) { SystemUi(lab.find(ref)) }
    val nav = SystemNav(onBack, onApp, onOpen, onConversations, onHistory, onNotes, onCost, onCompose, onUnit)
    val data = remember(ref) { SystemData() }
    val pins by lab.pins.collectAsState()

    suspend fun read() {
        try { ui.unit = lab.unit(ref); ui.error = null; ui.missing = false }
        catch (e: BenchError) { if (e.status == 404) ui.missing = true; ui.error = e.message }
        catch (e: Exception) { ui.error = e.message }
        runCatching { store.api.unitSessions(ref).sessions }.onSuccess { data.conversations = withPreview(context, it, ui.unit?.id) }
        // The History tile shows the latest event the state line does not already say.
        runCatching { store.api.labEvents(ref, 3).events }.onSuccess { evs ->
            val paused = ui.unit?.isPaused == true
            data.lastEvent = evs.firstOrNull { !(paused && it.kind == "unit.paused") } ?: evs.firstOrNull()
        }
        if (data.notesTitle == null) runCatching { store.api.unitRunbook(ref) }.onSuccess { r -> data.notesTitle = if (r.found) (ai.bench.app.data.lab.notesTitle(r.text) ?: ai.bench.app.data.lab.notesExcerpt(r.text, 56)) else "" }
        runCatching { store.api.unitBudget(ref) }.onSuccess { data.budget = it }
    }
    LaunchedEffect(ref) { while (true) { read(); delay(10_000) } }
    LaunchedEffect(ref, askPause, ui.unit != null) {
        val u = ui.unit
        if (askPause && u != null) { if (u.isPaused) act(lab, ref, "resume", null, scope, { ui.busy = it }) { ui.unit = it } else ui.pausing = true }
    }

    val u = ui.unit
    Box(Modifier.fillMaxSize().background(c.bg)) {
        if (u == null) {
            Column(Modifier.fillMaxSize().statusBarsPadding().padding(Space.s20)) {
                BackLink("Home", onClick = onBack)
                Spacer(Modifier.height(Space.s20))
                Text(if (ui.missing) "This is not here any more." else ui.error ?: "Reading…", fontSize = Type.md, color = c.muted)
            }
            return@Box
        }
        val app = u.links?.apps?.firstOrNull { it.found }?.let { l -> lab.find(l.id ?: l.slug ?: l.ref) }
        val spec = systemSpec(SystemState(u, data.conversations, app, data.lastEvent, data.notesTitle, data.budget?.spent?.today?.cost, ServerClock.now(), appSlugs = ai.bench.app.data.lab.appSlugs(lab.units.value.orEmpty()), pinned = pins.any { it.kind == "unit" && it.id == u.ref }))
        val suggestions = systemSuggestions(u)

        fun run(e: SpecElement) = systemAct(e, u, suggestions, nav, ui, lab, ref, scope, pins)

        Column(Modifier.fillMaxSize().statusBarsPadding().verticalScroll(rememberScrollState())) {
            // Back and the "…" menu.
            Row(Modifier.fillMaxWidth().padding(start = Space.s10, end = Space.md, top = Space.xs), verticalAlignment = Alignment.CenterVertically) {
                BackLink(spec.first(Role.Back)!!.text, Modifier.testTag("system.back")) { onBack() }
                Spacer(Modifier.weight(1f))
                Box {
                    RoundIconButton(Icons.Outlined.MoreHoriz, spec.first(Role.Menu)!!.text, Modifier.testTag("system.menu"), bg = c.surface3) { ui.menu = true }
                    DropdownMenu(ui.menu, { ui.menu = false }, containerColor = c.surface1) {
                        spec.of(Role.MenuItem).forEach { m ->
                            DropdownMenuItem({ Text(m.text, fontSize = Type.md, color = if (m.tone == Tone.Bad) c.bad else c.text) }, { ui.menu = false; run(m) },
                                modifier = Modifier.testTag("system.menu.${m.act.name.lowercase()}"))
                        }
                    }
                }
            }
            // The name, the state line, the cause, the actions.
            Column(Modifier.padding(start = Space.s20, end = Space.s20, top = Space.s6)) {
                DisplayName(spec.first(Role.Name)!!.text, weight = weightOf(spec.first(Role.Name)!!.type))
                val st = spec.first(Role.StateLine)!!
                Row(Modifier.padding(top = Space.s6).testTag("system.state"), verticalAlignment = Alignment.Top) {
                    Glyph(st.tone, Size.iconSm, Modifier.padding(top = Space.xxs))
                    Spacer(Modifier.width(Space.sm))
                    Text(st.text, fontSize = Type.md, lineHeight = Leading.md, fontWeight = weightOf(st.type),
                        color = when (st.tone) { Tone.Bad -> c.bad; Tone.WaitingOn -> c.warn; Tone.Paused -> c.accent; Tone.Good -> c.text; else -> c.muted })
                }
                val cause = spec.first(Role.Cause)
                if (cause != null && cause.act == Act.OpenUnit) {
                    // "Vault, which it uses, is failing." The name is the link to its page.
                    val name = u.waiting_on.firstOrNull()?.name.orEmpty()
                    val text = androidx.compose.ui.text.buildAnnotatedString {
                        val i = if (name.isBlank()) -1 else cause.text.indexOf(name)
                        if (i < 0) append(cause.text) else {
                            append(cause.text.substring(0, i))
                            pushStyle(androidx.compose.ui.text.SpanStyle(color = c.accent, fontWeight = Weight.medium)); append(name); pop()
                            append(cause.text.substring(i + name.length))
                        }
                    }
                    Row(Modifier.padding(top = Space.s6).clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).clickable { run(cause) }
                        .padding(vertical = Space.xxs).testTag("system.cause"), verticalAlignment = Alignment.CenterVertically) {
                        Text(text, fontSize = Type.md, lineHeight = Leading.md, fontWeight = weightOf(cause.type), color = c.text, maxLines = 3, overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false))
                        Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, "Open ${name.ifBlank { "it" }}", tint = c.accent, modifier = Modifier.size(Size.iconSm))
                    }
                } else (cause ?: spec.first(Role.Quote))?.let { cause ->
                    Text(cause.text, fontSize = Type.md, lineHeight = Leading.md, fontWeight = weightOf(cause.type), color = c.text, maxLines = 3, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(top = Space.s6))
                }
                val primary = spec.elements.firstOrNull { it.role == Role.Primary && it.group != "setup" }
                val appBtn = spec.first(Role.AppButton)
                if (primary != null || appBtn != null) Row(Modifier.padding(top = Space.s14), horizontalArrangement = Arrangement.spacedBy(Space.sm)) {
                    primary?.let { p -> PrimaryButton(if (ui.busy) "…" else p.text, Modifier.testTag("system.primary"), enabled = !ui.busy) { run(p) } }
                    appBtn?.let { a ->
                        TonalButton(a.text, Modifier.then(if (primary == null) Modifier.testTag("system.primary.app") else Modifier),
                            leading = { AppIcon(a.text, a.tint, Size.appIconSm, Bench.spec.radiusSm.dp, Type.xs) }) { run(a) }
                    }
                }
            }
            // The open conversation.
            spec.first(Role.Conversation)?.let { cv -> ConversationCard(cv, Modifier.testTag(if (cv.primary) "system.primary" else "system.conversation")) { run(cv) } }
            // Not live yet: what it needs.
            if (spec.first(Role.Setup) != null) SetupCard(spec.first(Role.Setup)!!.text, spec.of(Role.SetupStep), spec.elements.firstOrNull { it.role == Role.Primary && it.group == "setup" }) { run(it) }
            // One health card: the checks as lines, the jobs as chips.
            val checks = spec.of(Role.Check)
            val jobs = spec.of(Role.Job)
            if (spec.first(Role.Setup) == null && (checks.isNotEmpty() || jobs.isNotEmpty() || spec.elements.any { it.fact == "checks:none" })) {
                Column(Modifier.padding(start = Space.lg, end = Space.lg, top = Space.md).fillMaxWidth().labSurface()
                    .padding(start = Space.s14, end = Space.s14, top = Space.s10, bottom = Space.md).testTag("system.health")) {
                    Text("Checks", fontSize = Type.sm, fontWeight = Weight.medium, color = c.muted, modifier = Modifier.padding(bottom = Space.xs))
                    if (checks.isEmpty()) Text("No checks yet", fontSize = Type.md, color = c.muted, modifier = Modifier.padding(vertical = Space.xs))
                    checks.forEach { ck ->
                        Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).clickable { run(ck) }.padding(vertical = Space.xxs + Space.hair), verticalAlignment = Alignment.Top) {
                            Glyph(ck.tone, Size.iconSm, Modifier.padding(top = Space.xxs))
                            Spacer(Modifier.width(Space.s10))
                            Column {
                                Text(ck.text, fontSize = Type.md, lineHeight = Leading.md, color = if (ck.tone == Tone.Bad) c.bad else c.text,
                                    fontWeight = weightOf(ck.type), maxLines = 2, overflow = TextOverflow.Ellipsis)
                                if (ck.detail.isNotBlank()) Text(ck.detail, fontSize = Type.sm, color = c.muted)
                            }
                        }
                    }
                    if (jobs.isNotEmpty()) {
                        Text("Jobs", fontSize = Type.sm, fontWeight = Weight.medium, color = c.muted, modifier = Modifier.padding(top = Space.sm, bottom = Space.xs))
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(Space.s6), verticalArrangement = Arrangement.spacedBy(Space.s6)) {
                            jobs.forEach { j -> JobChip(j) { run(j) } }
                        }
                    }
                }
            }
            // The four tiles.
            val tiles = spec.of(Role.Tile)
            if (tiles.isNotEmpty()) Column(Modifier.padding(start = Space.lg, end = Space.lg, top = Space.s10).testTag("system.tiles"), verticalArrangement = Arrangement.spacedBy(Space.s10)) {
                tiles.chunked(2).forEach { pair ->
                    Row(Modifier.height(androidx.compose.foundation.layout.IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(Space.s10)) {
                        pair.forEach { t -> Tile(t, Modifier.weight(1f).fillMaxHeight()) { run(t) } }
                    }
                }
            }
            Spacer(Modifier.height(Size.pillGap + Space.lg))
            Spacer(Modifier.navigationBarsPadding())
        }

        Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(Size.fade)
            .background(Brush.verticalGradient(listOf(c.bg.copy(alpha = 0f), c.bg.copy(alpha = 0.92f), c.bg))))
        val pill = spec.first(Role.Composer)!!
        ComposerPill(
            pill.text,
            Modifier.align(Alignment.BottomCenter).navigationBarsPadding().padding(start = Space.lg, end = Space.lg, bottom = Space.lg).testTag("system.composer"),
            lead = if (u.isDraft) Icons.Outlined.AutoAwesome else Icons.Outlined.ChatBubbleOutline,
            trailing = {
                if (pill.act == Act.Reply) RoundIconButton(Icons.Outlined.Add, "New conversation", size = Size.pillButton, bg = c.surface3) { nav.onCompose(ComposeTarget(unit = u), "") }
                else Box(Modifier.size(Size.pillButton), contentAlignment = Alignment.Center) { Icon(Icons.Outlined.Mic, null, tint = c.text, modifier = Modifier.size(Size.icon)) }
            },
        ) { run(pill) }

        ui.sheet?.let { s -> PieceSheet(s, u, onAsk = { q -> ui.sheet = null; nav.onCompose(ComposeTarget(unit = u), q) }) { ui.sheet = null } }
        if (ui.pausing) PauseSheet(u, pausableApps(u, lab.units.value.orEmpty()), onDismiss = { ui.pausing = false }) { reason, apps ->
            ui.pausing = false; act(lab, ref, "pause", reason, scope, { ui.busy = it }, apps) { ui.unit = it }
        }
        if (ui.archiving) AlertDialog(
            onDismissRequest = { ui.archiving = false },
            title = { Text("Archive ${u.name}?") },
            text = { Text(ARCHIVE_WORDS) },
            confirmButton = { TextButton({ ui.archiving = false; act(lab, ref, "archive", null, scope, { ui.busy = it }) { ui.unit = it } }) { Text("Archive", color = c.bad) } },
            dismissButton = { TextButton({ ui.archiving = false }) { Text("Cancel") } },
        )
        if (ui.file) AlertDialog(
            onDismissRequest = { ui.file = false },
            title = { Text("Its file") },
            text = {
                Column(Modifier.heightIn(max = Size.sheetMaxText * 2.6f).verticalScroll(rememberScrollState())) {
                    // ui-lint: allow path "Show its file" is the one place its file's path is shown, behind a tap (UI-RULES R2)
                    Text(listOf(u.project?.name.orEmpty(), u.path).filter { it.isNotBlank() }.joinToString(" / "), fontSize = Type.sm, color = c.muted)
                    Spacer(Modifier.height(Space.sm))
                    // ui-lint: allow manifest "Show its file" shows the file itself, behind a tap (UI-RULES R2)
                    Text(u.manifest ?: u.declared?.toString().orEmpty(), fontSize = Type.sm, fontFamily = Mono, color = c.text)
                }
            },
            confirmButton = { TextButton({ ui.file = false }) { Text("Done") } },
        )
    }
}

/** The System page's own state, in one object (see SystemView). */
private class SystemUi(first: LabUnit?) {
    var unit by mutableStateOf(first)
    var error by mutableStateOf<String?>(null)
    var missing by mutableStateOf(false)
    var menu by mutableStateOf(false)
    var pausing by mutableStateOf(false)
    var archiving by mutableStateOf(false)
    var file by mutableStateOf(false)
    var sheet by mutableStateOf<SpecElement?>(null)
    var busy by mutableStateOf(false)
}

/** Where the System page can send the person. */
private class SystemNav(
    val onBack: () -> Unit, val onApp: (String) -> Unit, val onOpen: (String) -> Unit, val onConversations: () -> Unit,
    val onHistory: () -> Unit, val onNotes: () -> Unit, val onCost: () -> Unit,
    val onCompose: (ComposeTarget, String) -> Unit, val onUnit: (String) -> Unit,
)

/** What a tap on one of the page's elements does. */
private fun systemAct(
    e: SpecElement, u: LabUnit, suggestions: List<String>, nav: SystemNav, ui: SystemUi,
    lab: LabStore, ref: String, scope: kotlinx.coroutines.CoroutineScope, pins: List<ai.bench.app.data.Pin>,
) {
    when (e.act) {
        Act.AskAbout -> nav.onCompose(ComposeTarget(unit = u), suggestions.first())
        Act.AskUnit, Act.Compose, Act.NewConversation -> nav.onCompose(ComposeTarget(unit = u), "")
        Act.Reply -> nav.onCompose(ComposeTarget(unit = u, replyTo = e.target), "")
        Act.SetUp -> nav.onCompose(ComposeTarget(unit = u), setUpText(u))
        Act.Resume -> act(lab, ref, "resume", null, scope, { ui.busy = it }) { ui.unit = it }
        Act.Restore -> act(lab, ref, "restore", null, scope, { ui.busy = it }) { ui.unit = it }
        Act.Pause -> ui.pausing = true
        Act.Archive -> ui.archiving = true
        Act.ShowFile -> ui.file = true
        Act.OpenApp -> nav.onApp(e.target)
        Act.OpenUnit -> if (e.target.isNotBlank()) nav.onUnit(e.target)
        Act.OpenSession -> nav.onOpen(e.target)
        Act.OpenConversations -> nav.onConversations()
        Act.OpenHistory -> nav.onHistory()
        Act.OpenNotes -> nav.onNotes()
        Act.OpenCost -> nav.onCost()
        Act.OpenJob, Act.OpenCheck -> ui.sheet = e
        Act.Pin -> scope.launch { runCatching { lab.setPin("unit", u.ref, pins.none { it.kind == "unit" && it.id == u.ref }) }.onFailure { ui.error = it.message } }
        Act.Back -> nav.onBack()
        else -> {}
    }
}

private fun act(lab: LabStore, ref: String, action: String, reason: String?, scope: kotlinx.coroutines.CoroutineScope, busy: (Boolean) -> Unit, apps: String? = null, done: (LabUnit) -> Unit) {
    busy(true)
    scope.launch {
        runCatching { lab.lifecycle(ref, action, reason, apps) }.onSuccess(done)
        busy(false)
    }
}

@Composable
private fun ConversationCard(cv: SpecElement, modifier: Modifier, onClick: () -> Unit) {
    val c = Bench.colors
    val shape = RoundedCornerShape(Bench.spec.radius.dp)
    val (state, started) = cv.caption.split("|").let { it[0] to it.getOrNull(1).orEmpty() }
    Column(
        modifier.padding(start = Space.lg, end = Space.lg, top = Space.md).fillMaxWidth()
            .labSurface(shape, border = c.accent.copy(alpha = Tint.line), shadow = c.accent.copy(alpha = Tint.shadow), elevation = Size.shadowSoft)
            .border(Size.ring, c.accent.copy(alpha = Tint.line), shape).clickable(onClick = onClick).padding(Space.s14),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Glyph(cv.tone, Size.iconXs)
            Spacer(Modifier.width(Space.s6))
            Text(state, fontSize = Type.sm, color = if (cv.tone == Tone.Bad) c.bad else c.accent, modifier = Modifier.weight(1f))
            if (started.isNotBlank()) Text(started, fontSize = Type.sm, color = c.muted)
        }
        Text(cv.text, fontSize = Type.md, fontWeight = weightOf(cv.type), color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = Space.s6))
        if (cv.detail.isNotBlank()) Text(cv.detail, fontSize = Type.md, lineHeight = Leading.md, color = c.text, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = Space.xs))
    }
}

@Composable
private fun JobChip(j: SpecElement, onClick: () -> Unit) {
    val c = Bench.colors
    val bad = j.tone == Tone.Bad
    Row(
        Modifier.height(Size.chip).clip(CircleShape).background(if (bad) c.bad.copy(alpha = Tint.soft) else c.surface3)
            .then(if (bad) Modifier.border(Size.hairline, c.bad.copy(alpha = Tint.line), CircleShape) else Modifier)
            .clickable(onClick = onClick).padding(horizontal = Space.s10),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Dot(when (j.tone) { Tone.Bad -> c.bad; Tone.Good -> c.good; else -> c.dotIdle })
        Spacer(Modifier.width(Space.s6))
        Text(j.text, fontSize = Type.sm, fontWeight = weightOf(j.type), color = if (bad) c.bad else c.text, maxLines = 1)
    }
}

@Composable
private fun Tile(t: SpecElement, modifier: Modifier, onClick: () -> Unit) {
    val c = Bench.colors
    val icon: ImageVector = when (t.act) {
        Act.OpenConversations -> Icons.Outlined.ChatBubbleOutline
        Act.OpenHistory -> Icons.Outlined.Schedule
        Act.OpenNotes -> Icons.Outlined.Description
        else -> Icons.Outlined.Paid
    }
    // Compact: the icon sits on the title's line, so all four tiles stay above the pill even
    // when an open conversation's card takes its place on the page (UI-RULES R9).
    Column(modifier.labSurface(RoundedCornerShape(Bench.spec.radius.dp)).clickable(onClick = onClick).padding(horizontal = Space.md, vertical = Space.s10)) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Icon(icon, null, tint = c.text, modifier = Modifier.size(Size.iconSm))
            Spacer(Modifier.width(Space.sm))
            Text(t.text, fontSize = Type.md, fontWeight = weightOf(t.type), color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            if (t.badge > 0) Box(Modifier.size(Size.badge).clip(CircleShape).background(c.accent), contentAlignment = Alignment.Center) {
                Text("${t.badge}", fontSize = Type.xs, color = c.onAccent)
            }
        }
        Text(t.detail.ifBlank { " " }, fontSize = Type.sm, lineHeight = Leading.sm, color = c.muted, maxLines = 2, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(start = Size.iconSm + Space.sm, top = Space.xxs))
    }
}

@Composable
private fun SetupCard(title: String, steps: List<SpecElement>, primary: SpecElement?, run: (SpecElement) -> Unit) {
    val c = Bench.colors
    Column(
        Modifier.padding(start = Space.lg, end = Space.lg, top = Space.lg).fillMaxWidth().labSurface(RoundedCornerShape(Bench.spec.radius.dp)).padding(Space.lg)
            .testTag("system.health"),
        verticalArrangement = Arrangement.spacedBy(Space.md),
    ) {
        Text(title, fontSize = Type.sm, fontWeight = weightOf(ai.bench.app.data.lab.TypeRole.Section), color = c.muted)
        steps.forEachIndexed { i, s ->
            Row(verticalAlignment = Alignment.Top) {
                Box(Modifier.size(Size.stepNumber).clip(CircleShape).background(if (s.tone == Tone.Good) c.good.copy(alpha = Tint.soft) else c.surface3), contentAlignment = Alignment.Center) {
                    Text("${i + 1}", fontSize = Type.sm, color = if (s.tone == Tone.Good) c.good else c.text)
                }
                Spacer(Modifier.width(Space.md))
                Column {
                    Text(s.text, fontSize = Type.md, fontWeight = weightOf(s.type), color = c.text)
                    Text(s.detail, fontSize = Type.sm, color = c.muted)
                }
            }
        }
        primary?.let { p -> PrimaryButton(p.text, Modifier.padding(top = Space.xs).testTag("system.primary"), full = true) { run(p) } }
    }
}

/** A job's or a check's sheet: what it is, how it runs, its check, and what Bench can do. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun PieceSheet(e: SpecElement, u: LabUnit, onAsk: (String) -> Unit, onDone: () -> Unit) {
    val c = Bench.colors
    val now = ServerClock.now()
    val job = if (e.act == Act.OpenJob) u.parts.firstOrNull { it.name == e.target } else null
    val check = if (e.act == Act.OpenCheck) u.promises.firstOrNull { it.name == e.target } else null
    val title = job?.label ?: check?.let { checkText(it) } ?: e.text
    val sub = when {
        job != null -> listOf(if (u.isPaused) "Paused" else partStatus(job, now), jobRhythm(job).replaceFirstChar { it.lowercase() }).joinToString(" · ")
        check != null -> checkSeen(check, u, now)
        else -> ""
    }
    val about = job?.says?.trim().orEmpty()
    val facts = job?.let { jobFacts(it, u, now) } ?: check?.let { checkFacts(it, u, now) }.orEmpty()
    val question = when {
        job?.isDown == true -> "Why has the ${job.label.lowercase()} job stopped?"
        job?.isFailed == true -> "Why did the ${job.label.lowercase()} job fail?"
        job?.isAgent == true -> "How are the runs of ${job.label.lowercase()} going?"
        job != null -> "How is the ${job.label.lowercase()} job doing?"
        check != null && e.tone == Tone.Bad -> "Why is this check failing: ${checkText(check).replaceFirstChar { it.lowercase() }}?"
        else -> "What does this check watch for?"
    }
    ModalBottomSheet(
        onDismissRequest = onDone,
        modifier = Modifier.statusBarsPadding(),
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        shape = RoundedCornerShape(topStart = (Bench.spec.radius * 2).dp, topEnd = (Bench.spec.radius * 2).dp),
        containerColor = c.surface1, dragHandle = { GrabHandle() },
    ) {
        Column(Modifier.fillMaxWidth().tagsAsIds().verticalScroll(rememberScrollState()).padding(start = Space.s20, end = Space.s20, bottom = Space.s20).navigationBarsPadding().testTag("system.sheet")) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (job != null) Dot(when (e.tone) { Tone.Bad -> c.bad; Tone.Good -> c.good; else -> c.dotIdle }) else Glyph(e.tone, Size.iconSm)
                Spacer(Modifier.width(Space.md))
                Column {
                    Text(title, fontSize = Type.lg, fontWeight = Weight.medium, color = c.text)
                    if (sub.isNotBlank()) Text(sub, fontSize = Type.sm, color = if (e.tone == Tone.Bad) c.bad else c.muted)
                }
            }
            if (about.isNotBlank()) Text(about, fontSize = Type.md, lineHeight = Leading.md, color = c.text, modifier = Modifier.padding(top = Space.md))
            Column(Modifier.padding(top = Space.md)) {
                facts.forEach { (k, v) ->
                    Box(Modifier.fillMaxWidth().height(Size.hairline).background(c.line))
                    Row(Modifier.fillMaxWidth().padding(vertical = Space.s10), verticalAlignment = Alignment.Top) {
                        Text(k, fontSize = Type.md, color = c.muted, modifier = Modifier.width(Size.sheetMaxText * 0.6f))
                        Text(v, fontSize = Type.md, textAlign = TextAlign.End, modifier = Modifier.weight(1f),
                            color = if (v.startsWith("Failing")) c.bad else c.text)
                    }
                }
                if (facts.isNotEmpty()) Box(Modifier.fillMaxWidth().height(Size.hairline).background(c.line))
            }
            job?.let { jobTail(it) }?.let { tail ->
                // How the failed run ended, in its own output: the only place it is shown.
                Text("Its last output", fontSize = Type.sm, fontWeight = Weight.medium, color = c.muted, modifier = Modifier.padding(top = Space.lg, bottom = Space.xs))
                Text(tail.lines().takeLast(12).joinToString("\n"), fontSize = Type.xs, lineHeight = Leading.sm, fontFamily = Mono, color = c.text,
                    modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).background(c.surface3)
                        .horizontalScroll(rememberScrollState()).padding(Space.md).testTag("system.sheet.tail"), softWrap = false)
            }
            if (job != null) Text(jobNote(job), fontSize = Type.sm, lineHeight = Leading.md, color = c.muted, modifier = Modifier.padding(top = Space.md))
            Row(Modifier.padding(top = Space.lg)) { PrimaryButton("Ask about this") { onAsk(question) } }
        }
    }
}

/**
 * The pause sheet (Design-brief.md, "The pause sheet"): what a pause does, the reason, and, when
 * the System has Apps, the person's choice for them each time: Keep open (the default) or Stop
 * it too. Drawn from pauseSheetSpec, so the Mac's sheet says the same words.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
private fun PauseSheet(u: LabUnit, apps: List<String>, onDismiss: () -> Unit, onPause: (reason: String, apps: String?) -> Unit) {
    val c = Bench.colors
    var reason by remember { mutableStateOf("") }
    var stop by remember { mutableStateOf(false) }
    val spec = pauseSheetSpec(u, apps, stop)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        modifier = Modifier.statusBarsPadding(),
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        shape = RoundedCornerShape(topStart = (Bench.spec.radius * 2).dp, topEnd = (Bench.spec.radius * 2).dp),
        containerColor = c.surface1, dragHandle = { GrabHandle() },
    ) {
        Column(Modifier.fillMaxWidth().tagsAsIds().verticalScroll(rememberScrollState()).padding(start = Space.s20, end = Space.s20, bottom = Space.s20)
            .navigationBarsPadding().imePadding().testTag("system.pause")) {
            spec.first(Role.Name)?.let { Text(it.text, fontSize = Type.xl, fontWeight = weightOf(it.type), color = c.text) }
            spec.first(Role.Cause)?.let { Text(it.text, fontSize = Type.md, lineHeight = Leading.md, color = c.muted, modifier = Modifier.padding(top = Space.sm)) }
            spec.first(Role.Field)?.let { f ->
                OutlinedTextField(reason, { reason = it }, placeholder = { Text(f.text, fontSize = Type.md) }, singleLine = true,
                    modifier = Modifier.fillMaxWidth().padding(top = Space.lg).testTag("system.pause.reason"))
            }
            val choices = spec.of(Role.Choice)
            if (choices.isNotEmpty()) {
                spec.first(Role.Setup)?.let { Text(it.text, fontSize = Type.sm, fontWeight = weightOf(it.type), color = c.muted, modifier = Modifier.padding(top = Space.xl)) }
                spec.elements.firstOrNull { it.fact == "apps-names" }?.let { Text(it.text, fontSize = Type.md, color = c.text, modifier = Modifier.padding(top = Space.xxs)) }
                FlowRow(Modifier.padding(top = Space.md), horizontalArrangement = Arrangement.spacedBy(Space.sm), verticalArrangement = Arrangement.spacedBy(Space.sm)) {
                    choices.forEach { ch -> ChoiceCapsule(ch.text, ch.selected, Modifier.testTag("system.pause.${ch.target}")) { stop = ch.target == "stop" } }
                }
                spec.elements.firstOrNull { it.fact == "apps-effect" }?.let {
                    Text(it.text, fontSize = Type.sm, lineHeight = Leading.sm, color = c.muted, modifier = Modifier.padding(top = Space.sm).testTag("system.pause.effect"))
                }
            }
            Row(Modifier.fillMaxWidth().padding(top = Space.xl), horizontalArrangement = Arrangement.spacedBy(Space.sm, Alignment.End)) {
                spec.first(Role.Secondary)?.let { TonalButton(it.text, Modifier.testTag("system.pause.cancel")) { onDismiss() } }
                spec.first(Role.Primary)?.let { p ->
                    PrimaryButton(p.text, Modifier.testTag("system.pause.confirm")) { onPause(reason, if (choices.isEmpty()) null else if (stop) "stop" else "keep") }
                }
            }
        }
    }
}

/** A capsule option: the chosen one filled with the accent's soft tint and an accent ring. */
@Composable
fun ChoiceCapsule(text: String, selected: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val c = Bench.colors
    Box(
        modifier.height(Size.button).clip(CircleShape)
            .background(if (selected) c.accent.copy(alpha = Tint.soft) else c.surface3)
            .border(Size.ring, if (selected) c.accent else c.surface3, CircleShape)
            .selectable(selected = selected, role = androidx.compose.ui.semantics.Role.RadioButton, onClick = onClick)
            .padding(horizontal = Space.s14),
        contentAlignment = Alignment.Center,
    ) { Text(text, fontSize = Type.md, fontWeight = Weight.medium, color = if (selected) c.accent else c.text, maxLines = 1) }
}
