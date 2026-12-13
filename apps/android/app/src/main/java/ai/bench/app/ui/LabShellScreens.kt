package ai.bench.app.ui

import ai.bench.app.ui.theme.Leading
import ai.bench.app.ui.theme.Weight
import androidx.compose.ui.unit.dp
import ai.bench.app.ui.theme.Size
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Bench
import ai.bench.app.data.BenchStore
import ai.bench.app.data.LabStore
import ai.bench.app.data.ServerClock
import ai.bench.app.data.archivedUnits
import ai.bench.app.data.live
import ai.bench.app.data.lab.HomeProject
import ai.bench.app.data.lab.Tone
import ai.bench.app.data.lab.draftLine
import ai.bench.app.data.lab.projectLine
import ai.bench.app.data.lab.pulseLine
import ai.bench.app.data.lab.unitTone
import ai.bench.app.ui.lab.BackLink
import ai.bench.app.ui.lab.DisplayName
import ai.bench.app.ui.lab.Glyph
import ai.bench.app.ui.lab.InsetGroup
import ai.bench.app.ui.lab.LabRow
import ai.bench.app.ui.lab.Notice
import ai.bench.app.ui.lab.RowDivider
import ai.bench.app.ui.lab.TonalButton
import ai.bench.app.ui.lab.labSurface
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Code
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.outlined.MenuBook
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import kotlinx.coroutines.launch

// Search, the way to everything that has no button of its own (Design-brief.md, "The lab
// shell"), and the archived automations. The old Inbox is gone: Home's Needs you holds what
// needs the person.

private data class Hit(val title: String, val line: String, val lead: @Composable () -> Unit, val go: () -> Unit, val bad: Boolean = false)

@Composable
fun SearchScreen(store: BenchStore, lab: LabStore, initial: String = "", onBack: () -> Unit, onUnit: (String) -> Unit, onApp: (String) -> Unit, onProject: (String) -> Unit,
                 onOpen: (String) -> Unit, onPlace: (String) -> Unit) {
    val c = Bench.colors
    val units by lab.units.collectAsState()
    val state by store.state.collectAsState()
    var q by remember { mutableStateOf(initial) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    val now = ServerClock.now()
    val needle = q.trim().lowercase()
    fun hit(vararg s: String) = needle.isEmpty() || s.any { it.lowercase().contains(needle) }
    val all = units.orEmpty().live
    val icon: (ImageVector) -> @Composable () -> Unit = { v -> { Icon(v, null, tint = c.text, modifier = Modifier.size(Size.icon)) } }

    val groups = listOf(
        "Automations" to all.filter { it.isSystem && !it.isDraft && hit(it.name, it.area, it.purpose) }.take(if (needle.isEmpty()) 5 else 12).map { u ->
            val (line, tone) = pulseLine(u, now)
            Hit(u.name, line, { Glyph(unitTone(u)) }, { onUnit(u.ref) }, bad = tone == Tone.Bad)
        },
        "Not live yet" to all.filter { it.isDraft && !it.isApp && hit(it.name, it.purpose) }.take(6).map { u -> Hit(u.name, draftLine(u), { Glyph(Tone.NotLive) }, { onUnit(u.ref) }) },
        "Apps" to all.filter { it.isApp && hit(it.name) }.take(6).map { u -> Hit(u.name, "", icon(Icons.Outlined.GridView), { onApp(u.ref) }) },
        "Code" to state.projects.filter { hit(it.name) }.take(if (needle.isEmpty()) 3 else 8).map { p ->
            val tasks = state.tasks.filter { it.project_id == p.id && it.state == "active" }
            Hit(p.name, projectLine(HomeProject(p.id, p.name, tasks.size, tasks.count { it.check_status == "passed" }, tasks.count { it.check_status == "failed" })), icon(Icons.Outlined.Code), { onProject(p.id) })
        },
        "Knowledge" to all.filter { it.isResource && hit(it.name, it.purpose) }.take(6).map { u -> Hit(u.name, "", icon(Icons.Outlined.MenuBook), { onUnit(u.ref) }) },
        "Conversations" to state.sessions.filter { it.archived_at == null && it.task_id == null && hit(it.title) }.sortedByDescending { it.updated_at }.take(6).map { s ->
            val place = s.unit_id?.let { lab.find(it)?.name } ?: state.projects.firstOrNull { it.id == s.project_id }?.name ?: "Home"
            Hit(s.title, place, icon(Icons.Outlined.ChatBubbleOutline), { onOpen(s.id) })
        },
        "Archived" to (if (needle.isEmpty()) emptyList() else units.orEmpty().archivedUnits.filter { hit(it.name) }.map { u -> Hit(u.name, "Archived", icon(Icons.Outlined.Archive), { onUnit(u.ref) }) }),
        "Go to" to listOf("projects" to "All code", "sessions" to "All conversations", "research" to "Research", "schedules" to "Schedules", "activity" to "Activity", "archived" to "Archived automations")
            .filter { needle.isNotEmpty() && hit(it.second) }.map { (id, label) -> Hit(label, "", icon(Icons.AutoMirrored.Outlined.ArrowForward), { onPlace(id) }) },
    ).filter { it.second.isNotEmpty() }

    Column(Modifier.fillMaxSize().background(c.bg).statusBarsPadding().imePadding()) {
        Row(Modifier.padding(start = Space.s10, top = Space.xs)) { BackLink("Home", onClick = onBack) }
        Row(
            Modifier.padding(start = Space.lg, end = Space.lg, top = Space.sm).fillMaxWidth().labSurface(RoundedCornerShape(Bench.spec.radius.dp))
                .padding(horizontal = Space.s14, vertical = Space.md),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(Icons.Outlined.Search, null, tint = c.muted, modifier = Modifier.size(Size.icon))
            Spacer(Modifier.width(Space.s10))
            BasicTextField(
                q, { q = it }, singleLine = true, textStyle = TextStyle(fontSize = Type.lg, color = c.text), cursorBrush = SolidColor(c.accent),
                modifier = Modifier.weight(1f).focusRequester(focus).testTag("search.field"),
                decorationBox = { inner -> Box { if (q.isEmpty()) Text("Automations, apps, code, conversations", fontSize = Type.lg, color = c.dotIdle); inner() } },
            )
        }
        Column(Modifier.verticalScroll(rememberScrollState()).padding(top = Space.xs)) {
            groups.forEach { (title, hits) ->
                Text(title, fontSize = Type.sm, fontWeight = Weight.medium, color = c.muted,
                    modifier = Modifier.padding(start = Space.s20, end = Space.s20, top = Space.s22, bottom = Space.sm))
                InsetGroup {
                    hits.forEachIndexed { i, h ->
                        if (i > 0) RowDivider()
                        LabRow(h.title, h.line, if (h.bad) Tone.Bad else Tone.Plain, minHeight = Size.rowDense, leading = h.lead, onClick = h.go)
                    }
                }
            }
            if (needle.isNotEmpty() && groups.isEmpty()) Text("Nothing matches “${q.trim()}”.", fontSize = Type.md, color = c.muted, modifier = Modifier.padding(Space.s20))
            Spacer(Modifier.height(Space.xxl))
            Spacer(Modifier.navigationBarsPadding())
        }
    }
}

/** Archived automations: out of the way, their history kept, one tap from live. */
@Composable
fun ArchivedScreen(lab: LabStore, onBack: () -> Unit, onUnit: (String) -> Unit) {
    val c = Bench.colors
    val units by lab.units.collectAsState()
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf<String?>(null) }
    var failed by remember { mutableStateOf<String?>(null) }
    val list = units.orEmpty().archivedUnits
    Column(Modifier.fillMaxSize().background(c.bg).statusBarsPadding().verticalScroll(rememberScrollState())) {
        Row(Modifier.padding(start = Space.s10, top = Space.xs)) { BackLink("Back", onClick = onBack) }
        DisplayName("Archived", Modifier.padding(start = Space.s20, end = Space.s20, top = Space.s6))
        Text("Stopped and no longer checked. Their history, notes and conversations stay; Restore brings one back.", fontSize = Type.md, lineHeight = Leading.md,
            color = c.muted, modifier = Modifier.padding(start = Space.s20, end = Space.s20, top = Space.xs, bottom = Space.lg))
        failed?.let { Notice(it) }
        if (list.isEmpty()) Text("Nothing is archived.", fontSize = Type.md, color = c.muted, modifier = Modifier.padding(horizontal = Space.s20))
        else InsetGroup {
            list.forEachIndexed { i, u ->
                if (i > 0) RowDivider()
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.weight(1f)) {
                        LabRow(u.name, u.purpose, chevron = false, leading = { Icon(Icons.Outlined.Archive, null, tint = c.muted, modifier = Modifier.size(Size.icon)) }) { onUnit(u.ref) }
                    }
                    TonalButton(if (busy == u.ref) "Restoring…" else "Restore", Modifier.padding(end = Space.md)) {
                        if (busy == null) {
                            busy = u.ref
                            scope.launch { runCatching { lab.lifecycle(u.ref, "restore") }.onFailure { failed = it.message }; busy = null }
                        }
                    }
                }
            }
        }
        Spacer(Modifier.height(Space.xxl))
    }
}
