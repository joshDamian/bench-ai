package ai.bench.app.ui.lab

import ai.bench.app.ui.theme.Leading
import ai.bench.app.ui.theme.Weight
import androidx.compose.ui.unit.dp
import ai.bench.app.ui.theme.appTint
import ai.bench.app.ui.theme.Tint
import ai.bench.app.ui.theme.Size
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Bench
import ai.bench.app.data.BenchStore
import ai.bench.app.data.LabStore
import ai.bench.app.data.ServerClock
import ai.bench.app.data.lab.Act
import ai.bench.app.data.lab.HomeAsk
import ai.bench.app.data.lab.HomeProject
import ai.bench.app.data.lab.HomeState
import ai.bench.app.data.lab.Role
import ai.bench.app.data.lab.SpecElement
import ai.bench.app.data.lab.Tone
import ai.bench.app.data.lab.HomeLimits
import ai.bench.app.data.lab.homeSpec
import ai.bench.app.data.lab.needCards
import ai.bench.app.data.AppOpened
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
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
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.Code
import androidx.compose.material.icons.outlined.MenuBook
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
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
import androidx.compose.ui.draw.alpha
import androidx.compose.foundation.layout.offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Home on the phone, option A "Pulse" (Design-brief.md, "View: Home"). Drawn from homeSpec:
// the header with Search and Settings, Needs you, Apps, every live automation by area, Not live
// yet, Code and knowledge, and the floating composer pill over a fade.

/** Tools whose answer is more than yes or no: they are answered inside the conversation. */
private val richTools = setOf("AskUserQuestion", "ExitPlanMode")

/** Home's state from the snapshot: the lab, the gate, the conversations that ask, the code. */
@Composable
fun rememberHomeState(store: BenchStore, lab: LabStore): HomeState {
    val units by lab.units.collectAsState()
    val gate by lab.approvals.collectAsState()
    val error by lab.error.collectAsState()
    val state by store.state.collectAsState()
    val asks = state.approvals.map { a ->
        val s = state.sessions.firstOrNull { it.id == a.session_id }
        HomeAsk(a.id, a.session_id, a.title?.takeIf { it.isNotBlank() } ?: "Wants to use ${a.tool.replace('_', ' ')}", s?.title ?: "A conversation", a.created_at,
            simple = a.tool !in richTools)
    }
    val pins by lab.pins.collectAsState()
    val projects = if (LabPreview.on && state.projects.isEmpty()) previewProjects() else state.projects.map { p ->
        val tasks = state.tasks.filter { it.project_id == p.id && it.state == "active" }
        val own = state.sessions.filter { it.project_id == p.id && it.unit_id == null && it.archived_at == null }
        HomeProject(p.id, p.name, active = tasks.size, review = tasks.count { it.check_status == "passed" }, failed = tasks.count { it.check_status == "failed" },
            running = own.count { it.status == "running" }, lastAt = (tasks.map { it.updated_at } + own.map { it.updated_at }).filter { it.isNotBlank() }.maxOrNull())
    }
    // Read again whenever Home is drawn again: an App opened since then moves up.
    val opened = remember(units) { AppOpened.shared.all() }
    return HomeState(units = units, gate = gate, asks = asks, projects = projects, pins = pins, opened = opened, now = ServerClock.now(), error = error)
}

@Composable
fun HomeView(
    store: BenchStore,
    lab: LabStore,
    onUnit: (String) -> Unit,
    onApp: (String) -> Unit,
    onOpen: (String) -> Unit,
    onProject: (String) -> Unit,
    /** Opens a full view: "needs", "apps", "automations", "automations:notlive" or "projects". */
    onList: (String) -> Unit,
    onSearch: () -> Unit,
    onSettings: () -> Unit,
    onCompose: (ComposeTarget, String) -> Unit,
) {
    val c = Bench.colors
    val scope = rememberCoroutineScope()
    val units by lab.units.collectAsState()
    LaunchedEffect(lab) {
        lab.load(quiet = units != null)
        while (true) { delay(20_000); lab.load(quiet = true) }
    }
    val spec = homeSpec(rememberHomeState(store, lab))
    var failed by remember { mutableStateOf<String?>(null) }
    val talk = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        r.data?.getStringArrayListExtra(android.speech.RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()?.let { onCompose(ComposeTarget(), it) }
    }

    fun act(e: SpecElement) {
        when (e.act) {
            Act.Search -> onSearch()
            Act.Settings -> onSettings()
            Act.OpenUnit -> onUnit(e.target)
            Act.OpenList -> onList(e.target)
            Act.OpenApp -> { AppOpened.shared.opened(e.target); onApp(e.target) }
            Act.OpenProject -> onProject(e.target)
            Act.OpenSession -> onOpen(e.target)
            Act.AskAbout, Act.AskUnit -> lab.find(e.target)?.let { onCompose(ComposeTarget(unit = it), "") }
            Act.Allow, Act.Deny -> scope.launch {
                val allow = e.act == Act.Allow
                runCatching {
                    val gate = lab.approvals.value.firstOrNull { it.id.toString() == e.target }
                    if (gate != null) lab.answer(gate, allow)
                    else { store.api.answer(e.target, buildJsonObject { put("allow", allow); if (!allow) put("message", "The person said no. Do not take that step; ask them what to do instead.") }); store.refresh() }
                }.onFailure { failed = it.message }
            }
            else -> {}
        }
    }

    Box(Modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize().statusBarsPadding().verticalScroll(rememberScrollState())) {
            val els = spec.elements
            // Header: the date over the greeting, Search and Settings on the right.
            Row(Modifier.fillMaxWidth().padding(start = Space.s20, end = Space.s20, top = Space.lg).testTag("home.header"), verticalAlignment = Alignment.Top) {
                Column(Modifier.weight(1f)) {
                    Text(spec.first(Role.Header)!!.text, fontSize = Type.sm, fontWeight = weightOf(spec.first(Role.Header)!!.type), color = c.muted)
                    Text(spec.first(Role.Greeting)!!.text, fontSize = Type.xxl, fontWeight = weightOf(spec.first(Role.Greeting)!!.type), color = c.text, modifier = Modifier.padding(top = Space.xxs))
                }
                Row(Modifier.padding(top = Space.s20), horizontalArrangement = Arrangement.spacedBy(Space.sm)) {
                    RoundIconButton(Icons.Outlined.Search, spec.first(Role.Search)!!.text, Modifier.testTag("home.search")) { onSearch() }
                    RoundIconButton(Icons.Outlined.Settings, spec.first(Role.Settings)!!.text, Modifier.testTag("home.settings")) { onSettings() }
                }
            }
            (failed ?: spec.first(Role.Notice)?.text)?.let { Notice(it) }
            spec.first(Role.Empty)?.takeIf { it.fact == "loading" }?.let {
                Text(it.text, fontSize = Type.md, color = c.muted, modifier = Modifier.padding(horizontal = Space.s20, vertical = Space.s20))
            }

            // Needs you: one card per group, then the entry for the rest.
            els.filter { it.role == Role.Needs }.forEach { head -> NeedCard(head, spec.group(head.group), ::act) }
            els.firstOrNull { it.fact == "needs:more" }?.let { EntryLine(it.text, Modifier.padding(top = Space.s14).testTag("home.needs.more")) { act(it) } }

            // The sections, in the spec's order, each ending with its entry.
            var firstAutomation = true
            var i = 0
            while (i < els.size) {
                val e = els[i]
                if (e.role == Role.Entry && e.group == "not-live") {
                    EntryLine(e.text, Modifier.padding(top = Space.s14).testTag("home.notlive"), muted = true) { act(e) }
                    i++; continue
                }
                if (e.role != Role.Section) { i++; continue }
                val items = els.drop(i + 1).takeWhile { it.role in setOf(Role.App, Role.Row, Role.Empty, Role.Entry) && it.group != "not-live" }
                Spacer(Modifier.height(Space.section))
                if (e.fact == "section:apps") HomeApps(e.text, items, ::act)
                else {
                    SectionLabel(e.text)
                    val rows = items.filter { it.role == Role.Row }
                    val all = items.firstOrNull { it.role == Role.Entry }
                    if (rows.isEmpty() && all == null) EmptyLine(items.firstOrNull()?.text.orEmpty())
                    else InsetGroup {
                        rows.forEachIndexed { k, r ->
                            if (k > 0) RowDivider()
                            val automation = r.fact.startsWith("pulse:")
                            val tag = if (automation && firstAutomation) Modifier.testTag("home.automations") else Modifier
                            if (automation) firstAutomation = false
                            LabRow(r.text, r.detail, r.tone, modifier = tag, leading = { RowLead(r) }) { act(r) }
                        }
                        if (all != null) {
                            if (rows.isNotEmpty()) RowDivider()
                            AllRow(all.text, Modifier.testTag("home.all.${all.target}")) { act(all) }
                        }
                    }
                }
                i += 1 + items.size
            }
            Spacer(Modifier.height(Size.pillGap + Space.s20))
            Spacer(Modifier.navigationBarsPadding())
        }

        // The fade the content scrolls under, and the pill over it.
        Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(Size.fade + Space.xxl)
            .background(Brush.verticalGradient(listOf(c.bg.copy(alpha = 0f), c.bg.copy(alpha = 0.92f), c.bg))))
        val pill = spec.first(Role.Composer)!!
        ComposerPill(
            pill.text,
            Modifier.align(Alignment.BottomCenter).navigationBarsPadding().padding(start = Space.lg, end = Space.lg, bottom = Space.lg).testTag("home.composer"),
            lead = Icons.Outlined.AutoAwesome,
            trailing = {
                RoundIconButton(Icons.Outlined.Mic, "Talk", size = Size.pillButton, bg = c.surface1) {
                    runCatching {
                        talk.launch(android.content.Intent(android.speech.RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
                            .putExtra(android.speech.RecognizerIntent.EXTRA_LANGUAGE_MODEL, android.speech.RecognizerIntent.LANGUAGE_MODEL_FREE_FORM))
                    }.onFailure { onCompose(ComposeTarget(), "") }
                }
            },
        ) { onCompose(ComposeTarget(), pill.detail) }
    }
}

@Composable
private fun RowLead(r: SpecElement) {
    val c = Bench.colors
    when (r.caption) {
        "Code" -> Icon(Icons.Outlined.Code, null, tint = c.text, modifier = Modifier.size(Size.icon))
        "Knowledge" -> Icon(Icons.Outlined.MenuBook, null, tint = c.text, modifier = Modifier.size(Size.icon))
        else -> Glyph(runCatching { Tone.valueOf(r.caption) }.getOrDefault(Tone.Muted))
    }
}

@Composable
fun Notice(text: String) {
    val c = Bench.colors
    Row(
        Modifier.padding(start = Space.lg, end = Space.lg, top = Space.lg).fillMaxWidth().clip(RoundedCornerShape(Bench.spec.radius.dp)).background(c.bad.copy(alpha = Tint.soft))
            .padding(horizontal = Space.s14, vertical = Space.s10),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Outlined.WarningAmber, null, tint = c.bad, modifier = Modifier.size(Size.iconSm))
        Spacer(Modifier.width(Space.s10))
        Text(text, fontSize = Type.sm, color = c.bad)
    }
}

@Composable
private fun EmptyLine(text: String) {
    Text(text, fontSize = Type.md, color = Bench.colors.muted, modifier = Modifier.padding(horizontal = Space.s20))
}

/** A Needs-you card: the problem as a headline, where and since when, a line per fact, then its actions. */
@Composable
internal fun NeedCard(head: SpecElement, group: List<SpecElement>, act: (SpecElement) -> Unit) {
    val c = Bench.colors
    val bad = head.tone == Tone.Bad
    val shape = RoundedCornerShape(Bench.spec.radius.dp)
    Column(
        Modifier.padding(start = Space.lg, end = Space.lg, top = Space.s22).fillMaxWidth()
            .labSurface(shape, border = if (bad) c.bad.copy(alpha = Tint.line) else c.accent.copy(alpha = Tint.line), shadow = if (bad) c.bad.copy(alpha = Tint.shadow) else c.accent.copy(alpha = Tint.shadow), elevation = Size.shadow)
            .clickable { group.firstOrNull { it.act == Act.OpenUnit || it.act == Act.OpenSession }?.let(act) }
            .padding(Space.lg).testTag("home.needs"),
    ) {
        Row(verticalAlignment = Alignment.Top) {
            Glyph(if (bad) Tone.Bad else Tone.Waiting, Size.glyphLg, Modifier.padding(top = Space.xxs))
            Spacer(Modifier.width(Space.md))
            Column(Modifier.weight(1f)) {
                Text(head.text, fontSize = Type.lg, lineHeight = Leading.lg, fontWeight = weightOf(head.type), color = c.text)
                if (head.detail.isNotBlank()) Text(head.detail, fontSize = Type.sm, color = c.muted, modifier = Modifier.padding(top = Space.xxs), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        val lines = group.filter { it.role == Role.NeedLine }
        if (lines.isNotEmpty()) Column(Modifier.padding(start = Space.needInset, top = Space.md)) {
            lines.forEach { l ->
                Box(Modifier.fillMaxWidth().height(Size.hairline).background(c.line))
                Text(l.text, fontSize = Type.md, lineHeight = Leading.md, fontWeight = weightOf(l.type), color = c.text, modifier = Modifier.padding(vertical = Space.s6 + Space.hair))
            }
        }
        Row(Modifier.padding(start = Space.needInset, top = Space.md), horizontalArrangement = Arrangement.spacedBy(Space.sm)) {
            group.firstOrNull { it.role == Role.Primary }?.let { p -> PrimaryButton(p.text) { act(p) } }
            group.firstOrNull { it.role == Role.Secondary }?.let { s -> TonalButton(s.text) { act(s) } }
        }
    }
}

/** Home's Apps (Design-brief.md, option D): one group of App rows, then the All Apps row with its paused line. */
@Composable
private fun HomeApps(title: String, items: List<SpecElement>, act: (SpecElement) -> Unit) {
    Column(Modifier.testTag("home.apps")) {
        SectionLabel(title)
        val apps = items.filter { it.role == Role.App }
        val all = items.firstOrNull { it.role == Role.Entry }
        if (apps.isEmpty() && all == null) EmptyLine(items.firstOrNull()?.text.orEmpty())
        else InsetGroup {
            apps.forEachIndexed { k, a ->
                if (k > 0) RowDivider()
                AppRow(a) { act(a) }
            }
            if (all != null) {
                if (apps.isNotEmpty()) RowDivider()
                AllRow(all.text, Modifier.testTag("home.all.apps"), line = all.detail) { act(all) }
            }
        }
    }
}

/** One App on Home: its 32pt icon (the pause mark on it when a pause reaches it), its name, what it belongs to, the pin mark, a chevron. */
@Composable
private fun AppRow(a: SpecElement, onClick: () -> Unit) {
    val c = Bench.colors
    Row(
        Modifier.fillMaxWidth().heightIn(min = Size.row).clickable(onClick = onClick).padding(start = Space.lg, end = Space.s14, top = Space.md, bottom = Space.md).testTag("home.app"),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box {
            AppIcon(a.text, a.tint, Size.appIconRow, letter = Type.md)
            if (a.tone == Tone.Paused) Box(Modifier.align(Alignment.TopEnd).offset(x = Space.xs, y = -Space.xs).clip(CircleShape).background(c.bg).padding(Space.hair)) {
                Glyph(Tone.Paused, Size.iconXs)
            }
        }
        Spacer(Modifier.width(Space.md))
        Column(Modifier.weight(1f)) {
            Text(a.text, fontSize = Type.lg, lineHeight = Leading.lg, fontWeight = weightOf(a.type), color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (a.detail.isNotBlank()) Text(a.detail, fontSize = Type.sm, lineHeight = Leading.sm, fontWeight = Weight.regular, color = c.muted, maxLines = 1,
                overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = Space.hair))
        }
        if (a.pinned) {
            Spacer(Modifier.width(Space.sm))
            Icon(Icons.Outlined.PushPin, "Pinned", tint = c.muted, modifier = Modifier.size(Size.iconSm).testTag("home.app.pin"))
        }
        Spacer(Modifier.width(Space.sm))
        Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = c.dotIdle, modifier = Modifier.size(Size.icon))
    }
}

/** One App on Home or in the Apps view: its icon, name and pause line. */
@Composable
internal fun AppTile(a: SpecElement, onClick: () -> Unit) {
    val c = Bench.colors
    Column(
        Modifier.width(Size.appIconLabel).clip(RoundedCornerShape(Bench.spec.radius.dp)).clickable(onClick = onClick).padding(vertical = Space.xxs),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        // An App whose automation is paused carries the pause mark on its icon; one stopped
        // with it is quieter, icon and name faded (Design-brief.md, "View: Home").
        Box {
            Box(Modifier.alpha(if (a.quiet) Tint.quiet else 1f)) { AppIcon(a.text, a.tint, Size.appIcon) }
            if (a.tone == Tone.Paused) Box(Modifier.align(Alignment.TopEnd).offset(x = Space.xs, y = -Space.xs).clip(CircleShape).background(c.bg).padding(Space.hair)) {
                Glyph(Tone.Paused, Size.iconXs)
            }
        }
        Text(a.text, fontSize = Type.sm, lineHeight = Leading.sm, fontWeight = weightOf(a.type), color = if (a.quiet) c.muted else c.text, textAlign = TextAlign.Center, maxLines = 2,
            overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = Space.s6 + Space.hair))
        if (a.detail.isNotBlank()) Text(a.detail, fontSize = Type.xs, lineHeight = Leading.sm, color = c.muted, textAlign = TextAlign.Center, maxLines = 2,
            overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = Space.xxs).testTag("home.app.pause"))
    }
}

/** The last row of a group: "All automations · 12", with a chevron; "All Apps · 12" may carry a line under it. */
@Composable
internal fun AllRow(text: String, modifier: Modifier = Modifier, line: String = "", onClick: () -> Unit) {
    val c = Bench.colors
    Row(modifier.fillMaxWidth().heightIn(min = Size.button).clickable(onClick = onClick).padding(start = Space.lg, end = Space.s14, top = Space.md, bottom = Space.md), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(text, fontSize = Type.md, fontWeight = Weight.medium, color = c.accent)
            if (line.isNotBlank()) Text(line, fontSize = Type.sm, lineHeight = Leading.sm, fontWeight = Weight.regular, color = c.muted, maxLines = 1,
                overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = Space.hair).testTag("home.apps.paused"))
        }
        Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = c.dotIdle, modifier = Modifier.size(Size.icon))
    }
}

/** A quiet line that opens a full view: "2 more need you", "3 not live yet". */
@Composable
internal fun EntryLine(text: String, modifier: Modifier = Modifier, muted: Boolean = false, onClick: () -> Unit) {
    val c = Bench.colors
    Text(text, fontSize = Type.md, fontWeight = Weight.medium, color = if (muted) c.muted else c.accent,
        modifier = modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = Space.s20, vertical = Space.s10))
}

/** An App's icon: its first letter on its own tint. */
@Composable
fun AppIcon(name: String, tint: Int, size: androidx.compose.ui.unit.Dp, radius: androidx.compose.ui.unit.Dp = Bench.spec.radius.dp, letter: androidx.compose.ui.unit.TextUnit = Type.xl) {
    Box(Modifier.size(size).clip(RoundedCornerShape(radius)).background(appTint(tint)), contentAlignment = Alignment.Center) {
        Text(name.trim().take(1).uppercase(), fontSize = letter, fontWeight = Weight.medium, color = androidx.compose.ui.graphics.Color.White)
    }
}

/** An App's place among the live Apps, alphabetically: the same tint on Home and on its System. */
fun appPlace(units: List<ai.bench.app.data.LabUnit>, ref: String): Int =
    units.filter { it.isApp && !it.isDraft && !it.isArchived }.sortedBy { it.name.lowercase() }.indexOfFirst { it.ref == ref }

/** A round chip for a small fact; used by the System page and the sheets. */
@Composable
fun Dot(color: androidx.compose.ui.graphics.Color) {
    Box(Modifier.size(Size.dot).clip(CircleShape).background(color))
}
