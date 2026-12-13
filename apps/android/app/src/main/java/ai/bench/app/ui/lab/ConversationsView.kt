package ai.bench.app.ui.lab

import ai.bench.app.ui.theme.Leading
import ai.bench.app.ui.theme.Weight
import androidx.compose.ui.unit.dp
import ai.bench.app.ui.theme.Size
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Bench
import ai.bench.app.data.BenchStore
import ai.bench.app.data.LabBudget
import ai.bench.app.data.LabEvent
import ai.bench.app.data.LabRunbook
import ai.bench.app.data.LabStore
import ai.bench.app.data.LabUnit
import ai.bench.app.data.ServerClock
import ai.bench.app.data.Session
import ai.bench.app.data.actorLabel
import ai.bench.app.data.groupEvents
import ai.bench.app.data.lab.ConversationsState
import ai.bench.app.data.lab.Role
import ai.bench.app.data.lab.SpecElement
import ai.bench.app.data.lab.Tone
import ai.bench.app.data.lab.agoWords
import ai.bench.app.data.lab.conversationsSpec
import ai.bench.app.data.lab.moneyWords
import ai.bench.app.ui.MarkdownText
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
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
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Text
import androidx.compose.material3.rememberSwipeToDismissBoxState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import kotlinx.coroutines.launch

// The four screens behind a System's tiles (Design-brief.md, "View: Conversations" and "View: a
// System" item 5): Conversations (Open, Done, Closed; swipe to close, Reopen), History by day,
// Notes as written, and Cost and details. Same page, same cards, same type as the System page.

@Composable
internal fun DetailPage(back: String, title: String, sub: String = "", onBack: () -> Unit, pill: (@Composable () -> Unit)? = null, content: @Composable ColumnScope.() -> Unit) {
    val c = Bench.colors
    Box(Modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize().statusBarsPadding().verticalScroll(rememberScrollState())) {
            Row(Modifier.padding(start = Space.s10, top = Space.xs)) { BackLink(back, Modifier.testTag("detail.back"), onClick = onBack) }
            DisplayName(title, Modifier.padding(start = Space.s20, end = Space.s20, top = Space.s6))
            if (sub.isNotBlank()) Text(sub, fontSize = Type.sm, color = c.muted, modifier = Modifier.padding(start = Space.s20, end = Space.s20, top = Space.xs))
            content()
            Spacer(Modifier.height(if (pill != null) Size.pillGap + Space.lg else Space.xxl))
            Spacer(Modifier.navigationBarsPadding())
        }
        if (pill != null) {
            Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(Size.fade)
                .background(Brush.verticalGradient(listOf(c.bg.copy(alpha = 0f), c.bg.copy(alpha = 0.92f), c.bg))))
            Box(Modifier.align(Alignment.BottomCenter).navigationBarsPadding().padding(start = Space.lg, end = Space.lg, bottom = Space.lg)) { pill() }
        }
    }
}

@Composable
private fun GroupLabel(text: String) {
    Text(text, fontSize = Type.sm, fontWeight = Weight.medium, color = Bench.colors.muted,
        modifier = Modifier.padding(start = Space.s20, end = Space.s20, top = Space.s18, bottom = Space.sm))
}

// -- Conversations ---------------------------------------------------------------------------

@Composable
fun ConversationsView(store: BenchStore, lab: LabStore, ref: String, onBack: () -> Unit, onOpen: (String) -> Unit, onCompose: (ComposeTarget, String) -> Unit) {
    val c = Bench.colors
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val unit = remember(ref) { lab.find(ref) }
    var list by remember(ref) { mutableStateOf<List<Session>?>(null) }
    var failed by remember { mutableStateOf<String?>(null) }
    // Preview conversations close and reopen on this screen only.
    var local by remember { mutableStateOf(mapOf<String, Boolean>()) }
    suspend fun read() {
        runCatching { store.api.unitSessions(ref).sessions }.onSuccess { list = withPreview(context, it, unit?.id) }
            .onFailure { failed = it.message; if (LabPreview.active(context)) list = withPreview(context, emptyList(), unit?.id ?: ref) }
    }
    LaunchedEffect(ref) { read() }
    val name = unit?.name ?: "Back"
    val shown = list?.map { s -> local[s.id]?.let { closed -> s.copy(archived_at = if (closed) (s.archived_at ?: s.updated_at) else null) } ?: s }
    val spec = conversationsSpec(ConversationsState(name, shown, ServerClock.now()))

    fun toggle(e: SpecElement) {
        val close = e.caption == "Close"
        if (LabPreview.isPreview(e.target)) { local = local + (e.target to close); return }
        scope.launch { runCatching { store.api.archive(e.target, close) }.onFailure { failed = it.message }; read() }
    }

    DetailPage(name, spec.first(Role.Name)!!.text, onBack = onBack, pill = {
        ComposerPill(spec.first(Role.Composer)!!.text, Modifier.testTag("conversations.composer"), lead = Icons.Outlined.ChatBubbleOutline,
            trailing = { Box(Modifier.size(Size.pillButton), contentAlignment = Alignment.Center) { Icon(Icons.Outlined.Mic, null, tint = c.text, modifier = Modifier.size(Size.icon)) } },
        ) { unit?.let { onCompose(ComposeTarget(unit = it), "") } }
    }) {
        failed?.let { Notice(it) }
        Column(Modifier.testTag("conversations.list")) {
            val els = spec.elements
            els.firstOrNull { it.role == Role.Empty }?.let { Text(it.text, fontSize = Type.md, color = c.muted, modifier = Modifier.padding(Space.s20)) }
            els.filter { it.role == Role.Section }.forEach { sec ->
                GroupLabel(sec.text)
                val rows = els.filter { it.role == Role.Row && it.group == sec.text }
                InsetGroup {
                    rows.forEachIndexed { i, r ->
                        if (i > 0) RowDivider(Space.rowInset + Space.xxs)
                        // Opens as any session does; a made-up one opens seeded (Preview.kt), never asking the server.
                        SwipeRow(r, onSwipe = { toggle(r) }) { onOpen(r.target) }
                    }
                }
            }
            spec.first(Role.Footnote)?.let { Text(it.text, fontSize = Type.sm, lineHeight = Leading.sm, color = c.muted, modifier = Modifier.padding(start = Space.s20, end = Space.s20, top = Space.md)) }
        }
    }
}

/** A conversation row: swipe it left to close it (or to reopen a closed one). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SwipeRow(r: SpecElement, onSwipe: () -> Unit, onClick: () -> Unit) {
    val c = Bench.colors
    val state = rememberSwipeToDismissBoxState(confirmValueChange = { v -> if (v == SwipeToDismissBoxValue.EndToStart) onSwipe(); false })
    SwipeToDismissBox(
        state, enableDismissFromStartToEnd = false,
        backgroundContent = {
            Box(Modifier.fillMaxSize().background(if (r.caption == "Close") c.accent else c.accent).padding(end = Space.s20), contentAlignment = Alignment.CenterEnd) {
                Text(r.caption, fontSize = Type.md, fontWeight = Weight.medium, color = c.onAccent)
            }
        },
    ) {
        val closed = r.tone == Tone.Closed
        Row(
            Modifier.fillMaxWidth().background(c.surface1).heightIn(min = Size.rowDense).clickable(onClick = onClick)
                .padding(start = Space.s14, end = Space.s14, top = Space.s10, bottom = Space.s10),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Glyph(r.tone, Size.stepNumber)
            Spacer(Modifier.width(Space.md))
            Column(Modifier.weight(1f)) {
                Text(r.text, fontSize = Type.md, lineHeight = Leading.md, fontWeight = weightOf(r.type), color = c.text, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(r.detail, fontSize = Type.sm, color = c.muted, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = Space.hair))
            }
            if (closed) Text("Reopen", fontSize = Type.sm, fontWeight = Weight.medium, color = c.accent,
                modifier = Modifier.padding(start = Space.sm).clip(RoundedCornerShape(Bench.spec.radiusSm.dp)).clickable(onClick = onSwipe).padding(Space.xs))
            else Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = c.dotIdle, modifier = Modifier.size(Size.icon))
        }
    }
}

// -- History ---------------------------------------------------------------------------------

@Composable
fun HistoryView(store: BenchStore, lab: LabStore, ref: String, onBack: () -> Unit) {
    val c = Bench.colors
    val scope = rememberCoroutineScope()
    val unit = remember(ref) { lab.find(ref) }
    val sessions = store.state.value.sessions
    var events by remember(ref) { mutableStateOf<List<LabEvent>?>(null) }
    var next by remember(ref) { mutableStateOf<Long?>(null) }
    LaunchedEffect(ref) {
        runCatching { store.api.labEvents(ref, 50) }.onSuccess { r ->
            events = ai.bench.app.data.LabStore.previewEvents?.invoke(unit?.slug ?: ref, r.events) ?: r.events; next = r.next_before
        }.onFailure { ai.bench.app.data.LabStore.previewEvents?.let { f -> events = f(unit?.slug ?: ref, emptyList()) } }
    }
    val now = ServerClock.now()
    DetailPage(unit?.name ?: "Back", "History", sub = "Who changed what, and why", onBack = onBack) {
        val list = events
        when {
            list == null -> Text("Reading…", fontSize = Type.md, color = c.muted, modifier = Modifier.padding(Space.s20))
            list.isEmpty() -> Text("Nothing has happened yet.", fontSize = Type.md, color = c.muted, modifier = Modifier.padding(Space.s20))
            else -> {
                groupEvents(list, now).forEach { day ->
                    GroupLabel(day.day)
                    InsetGroup {
                        day.events.forEachIndexed { i, ev ->
                            if (i > 0) RowDivider(Space.lg + Size.appIconLabel * 0.55f)
                            val who = actorLabel(ev, sessions)
                            Row(Modifier.fillMaxWidth().padding(horizontal = Space.s14, vertical = Space.s10), verticalAlignment = Alignment.Top) {
                                Text(ai.bench.app.data.lab.clockWords(ev.at, java.time.ZoneId.systemDefault()), fontSize = Type.sm, color = c.muted,
                                    modifier = Modifier.width(Size.appIconLabel * 0.55f).padding(top = Space.xxs))
                                Box(Modifier.size(Size.iconSm).clip(CircleShape).background(if (who == "Bench") c.accent else c.surface3), contentAlignment = Alignment.Center) {
                                    Text(if (who == "Bench") "B" else who.take(1).uppercase(), fontSize = Type.xs, color = if (who == "Bench") c.onAccent else c.text)
                                }
                                Spacer(Modifier.width(Space.s10))
                                Column(Modifier.weight(1f)) {
                                    Text(ai.bench.app.data.lab.eventWords(ev, unit), fontSize = Type.md, lineHeight = Leading.md, color = c.text)
                                    Text("By $who", fontSize = Type.sm, color = c.muted, modifier = Modifier.padding(top = Space.hair))
                                }
                            }
                        }
                    }
                }
                if (next != null) Row(Modifier.padding(start = Space.lg, top = Space.lg)) {
                    TonalButton("Older") {
                        scope.launch {
                            runCatching { store.api.labEvents(ref, 50, next) }.onSuccess { r ->
                                val known = list.map { it.id }.toSet()
                                events = list + r.events.filter { it.id !in known }; next = r.next_before
                            }
                        }
                    }
                }
            }
        }
    }
}

// -- Notes -----------------------------------------------------------------------------------

@Composable
fun NotesView(store: BenchStore, lab: LabStore, ref: String, onBack: () -> Unit) {
    val c = Bench.colors
    val unit = remember(ref) { lab.find(ref) }
    var notes by remember(ref) { mutableStateOf<LabRunbook?>(null) }
    var failed by remember { mutableStateOf<String?>(null) }
    var whole by remember { mutableStateOf(false) }
    LaunchedEffect(ref) { runCatching { store.api.unitRunbook(ref) }.onSuccess { notes = it }.onFailure { failed = it.message } }
    val n = notes
    val updated = n?.modified_at?.let { agoWords(it, ServerClock.now()) }?.takeIf { it.isNotBlank() }?.let { "Updated $it" }.orEmpty()
    DetailPage(unit?.name ?: "Back", "Notes", sub = updated, onBack = onBack) {
        failed?.let { Notice(it) }
        when {
            n == null -> Text("Reading…", fontSize = Type.md, color = c.muted, modifier = Modifier.padding(Space.s20))
            !n.found -> Column(Modifier.padding(Space.lg).fillMaxWidth().labSurface(RoundedCornerShape(Bench.spec.radius.dp)).padding(Space.lg), verticalArrangement = Arrangement.spacedBy(Space.s6)) {
                Text("No notes yet", fontSize = Type.md, fontWeight = Weight.medium, color = c.text)
                Text("Bench writes them the first time it fixes something: what it is, how its jobs fit together, and what to do when something stops.",
                    fontSize = Type.md, lineHeight = Leading.md, color = c.muted)
            }
            else -> {
                // Notes past this are a report; drawing all of it as rich text stalls the screen.
                val limit = 12_000
                val head = if (n.text.length > limit && !whole) n.text.take(limit).substringBeforeLast("\n") else n.text
                Column(Modifier.padding(start = Space.lg, end = Space.lg, top = Space.lg).fillMaxWidth().labSurface(RoundedCornerShape(Bench.spec.radius.dp))
                    .padding(horizontal = Space.lg, vertical = Space.s14)) {
                    MarkdownText(head, tokens = true)
                }
                if (head.length < n.text.length) Row(Modifier.padding(start = Space.lg, top = Space.md)) { TonalButton("Show the rest") { whole = true } }
            }
        }
    }
}

// -- Cost and details ------------------------------------------------------------------------

@Composable
fun CostView(store: BenchStore, lab: LabStore, ref: String, onBack: () -> Unit, onUnit: (String) -> Unit) {
    val c = Bench.colors
    var unit by remember(ref) { mutableStateOf(lab.find(ref)) }
    var budget by remember(ref) { mutableStateOf<LabBudget?>(null) }
    LaunchedEffect(ref) {
        runCatching { lab.unit(ref) }.onSuccess { unit = it }
        runCatching { store.api.unitBudget(ref) }.onSuccess { budget = it }
    }
    val u = unit
    DetailPage(u?.name ?: "Back", "Cost and details", onBack = onBack) {
        GroupLabel("Cost")
        val b = budget
        Row(Modifier.padding(horizontal = Space.lg).fillMaxWidth().labSurface().padding(horizontal = Space.lg, vertical = Space.s14)) {
            CostCell("Today", b?.spent?.today?.cost?.let { moneyWords(it) } ?: "…", Modifier.weight(1f))
            CostCell("This week", b?.spent?.week?.cost?.let { moneyWords(it) } ?: "…", Modifier.weight(1f))
            CostCell("Limit a day", b?.declared?.money_per_day?.let { moneyWords(it) } ?: if (b == null) "…" else "None", Modifier.weight(1f))
        }
        Text("From the conversations that worked on it. Its own jobs may spend money outside Bench.", fontSize = Type.sm, lineHeight = Leading.sm, color = c.muted,
            modifier = Modifier.padding(start = Space.s20, end = Space.s20, top = Space.sm))
        if (u != null) {
            GroupLabel("About")
            InsetGroup {
                val rows = buildList {
                    if (u.purpose.isNotBlank()) add("What it does" to u.purpose)
                    if (u.area.isNotBlank()) add("Area" to u.area)
                    u.project?.name?.takeIf { it.isNotBlank() }?.let { add("Code" to it) }
                    add("Restarts and changes" to "Ask you first")
                }
                rows.forEachIndexed { i, (k, v) ->
                    if (i > 0) RowDivider(Space.lg)
                    Column(Modifier.fillMaxWidth().padding(horizontal = Space.lg, vertical = Space.md)) {
                        Text(k, fontSize = Type.sm, color = c.muted)
                        Text(v, fontSize = Type.md, lineHeight = Leading.md, color = c.text, modifier = Modifier.padding(top = Space.xxs))
                    }
                }
            }
            val uses = u.links?.uses.orEmpty()
            if (uses.isNotEmpty()) {
                GroupLabel("It uses")
                InsetGroup {
                    uses.forEachIndexed { i, l ->
                        if (i > 0) RowDivider()
                        val other = l.id?.let { lab.find(it) } ?: l.slug?.let { lab.find(it) }
                        LabRow(l.name ?: l.ref, if (l.found) "" else "Not found", if (l.found) Tone.Plain else Tone.Bad, minHeight = Size.rowDense, chevron = other != null,
                            leading = { Glyph(other?.let { ai.bench.app.data.lab.unitTone(it) } ?: Tone.Muted, Size.iconSm) }) { other?.let { onUnit(it.ref) } }
                    }
                }
            }
        }
    }
}

@Composable
private fun CostCell(label: String, value: String, modifier: Modifier) {
    val c = Bench.colors
    Column(modifier) {
        Text(value, fontSize = Type.xl, color = c.text)
        Text(label, fontSize = Type.sm, color = c.muted)
    }
}

/** Kept so a unit's details can be read by name elsewhere. */
fun LabUnit.costLine(b: LabBudget?): String = b?.spent?.today?.cost?.let { "${moneyWords(it)} today" }.orEmpty()
