package ai.bench.app.ui.lab

import ai.bench.app.data.AppOpened
import ai.bench.app.data.BenchStore
import ai.bench.app.data.LabStore
import ai.bench.app.data.lab.Act
import ai.bench.app.data.lab.AutoFilter
import ai.bench.app.data.lab.AutoState
import ai.bench.app.data.lab.Role
import ai.bench.app.data.lab.SpecElement
import ai.bench.app.data.lab.Tone
import ai.bench.app.data.lab.appsSpec
import ai.bench.app.data.lab.automationsSpec
import ai.bench.app.data.lab.needsSpec
import ai.bench.app.data.ServerClock
import ai.bench.app.ui.theme.Bench
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Type
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The full views Home opens (Design-brief.md, "One rule for every section"): Needs you, Apps and
// Automations. Each is drawn from a spec in data/lab/HomeSpec.kt; they only draw it.

/** Needs you, in full: every card, as Home draws them. */
@Composable
fun NeedsView(store: BenchStore, lab: LabStore, onBack: () -> Unit, onUnit: (String) -> Unit, onOpen: (String) -> Unit, onCompose: (ComposeTarget, String) -> Unit) {
    val scope = rememberCoroutineScope()
    var failed by remember { mutableStateOf<String?>(null) }
    val spec = needsSpec(rememberHomeState(store, lab))
    fun act(e: SpecElement) {
        when (e.act) {
            Act.OpenUnit -> onUnit(e.target)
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
    DetailPage(spec.first(Role.Back)!!.text, spec.first(Role.Name)!!.text, onBack = onBack) {
        failed?.let { Notice(it) }
        spec.of(Role.Needs).forEach { head -> NeedCard(head, spec.group(head.group), ::act) }
        spec.first(Role.Empty)?.let { Text(it.text, fontSize = Type.md, color = Bench.colors.muted, modifier = Modifier.padding(horizontal = Space.s20, vertical = Space.s20)) }
    }
}

/** Apps, in full: every App by name, as tiles that wrap. */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
fun AppsView(lab: LabStore, onBack: () -> Unit, onApp: (String) -> Unit) {
    val units by lab.units.collectAsState()
    val spec = appsSpec(units.orEmpty())
    DetailPage(spec.first(Role.Back)!!.text, spec.first(Role.Name)!!.text, onBack = onBack) {
        val apps = spec.of(Role.App)
        if (apps.isEmpty()) Text(spec.first(Role.Empty)?.text.orEmpty(), fontSize = Type.md, color = Bench.colors.muted, modifier = Modifier.padding(horizontal = Space.s20, vertical = Space.s20))
        else androidx.compose.foundation.layout.FlowRow(
            Modifier.fillMaxWidth().padding(horizontal = Space.s20, vertical = Space.s20).testTag("apps.all"),
            horizontalArrangement = Arrangement.spacedBy(Space.s14), verticalArrangement = Arrangement.spacedBy(Space.s20),
        ) {
            apps.forEach { a -> AppTile(a) { AppOpened.shared.opened(a.target); onApp(a.target) } }
        }
    }
}

/** Automations, in full: by area, with chips for the area and the state. */
@Composable
fun AutomationsView(lab: LabStore, initialState: String, onBack: () -> Unit, onUnit: (String) -> Unit) {
    val units by lab.units.collectAsState()
    var filter by remember { mutableStateOf(AutoFilter(state = runCatching { AutoState.valueOf(initialState.substringAfter(':')) }.getOrNull())) }
    val spec = automationsSpec(units.orEmpty(), filter, ServerClock.now())
    DetailPage(spec.first(Role.Back)!!.text, spec.first(Role.Name)!!.text, onBack = onBack) {
        fun chips(group: String) = spec.group(group).filter { it.role == Role.Choice }
        listOf("chips-area", "chips-state").forEach { g ->
            val scroll = rememberScrollState()
            // The last state chip ("Not live yet") may start off screen: bring a chosen one into view.
            if (g == "chips-state") LaunchedEffect(filter.state) { if (filter.state == AutoState.NotLive) scroll.animateScrollTo(scroll.maxValue) }
            Row(Modifier.fillMaxWidth().horizontalScroll(scroll).padding(start = Space.s20, end = Space.s20, top = Space.s14),
                horizontalArrangement = Arrangement.spacedBy(Space.sm)) {
                chips(g).forEach { ch ->
                    FilterCapsule(ch.text, ch.selected, Modifier.testTag("automations.chip.${ch.text}")) {
                        filter = if (g == "chips-area") filter.copy(area = ch.target.ifBlank { null }) else filter.copy(state = runCatching { AutoState.valueOf(ch.target) }.getOrNull())
                    }
                }
            }
        }
        val els = spec.elements
        spec.first(Role.Empty)?.let { Text(it.text, fontSize = Type.md, color = Bench.colors.muted, modifier = Modifier.padding(horizontal = Space.s20, vertical = Space.s20)) }
        Column(Modifier.testTag("automations.all")) {
            els.filter { it.role == Role.Section }.forEach { sec ->
                androidx.compose.foundation.layout.Spacer(Modifier.padding(top = Space.s18))
                SectionLabel(sec.text)
                InsetGroup {
                    els.filter { it.role == Role.Row && it.group == "area:${sec.text}" }.forEachIndexed { k, r ->
                        if (k > 0) RowDivider()
                        LabRow(r.text, r.detail, r.tone, leading = { Glyph(runCatching { Tone.valueOf(r.caption) }.getOrDefault(Tone.Muted)) }) { onUnit(r.target) }
                    }
                }
            }
        }
    }
}
