package ai.bench.app.data

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import java.time.Instant

// The lab shell's wire shapes and rules (Design-brief.md, "The lab shell", "View: Home",
// "View: a System"): pauses, the gate's questions, machines, spend, a Unit's runbook, budget
// and work sessions, and the rules for where a session from Home starts. The Mac client has
// the same rules (apps/macos LabModels.swift, HomeComposer.swift), word for word.

/** A pause the person put on a System. On an App paused together with its System, `with`
 *  names that System. */
@Serializable
data class LabPause(val at: String = "", val by: String = "", val reason: String = "", val with: LabPauseWith? = null)

/** The System an App was paused with. */
@Serializable
data class LabPauseWith(val id: String = "", val slug: String = "", val name: String = "") {
    val ref get() = id.ifBlank { slug }
}

/** On an App left open while its System is paused: that System, when and why it was paused. */
@Serializable
data class LabSystemPaused(val id: String = "", val slug: String = "", val name: String = "", val at: String = "", val reason: String = "") {
    val ref get() = id.ifBlank { slug }
}

/** A question the gate holds for the person: an agent or an operator wants to act. */
@Serializable
data class LabApproval(
    val id: Long = 0,
    val at: String = "",
    val unit_id: String = "",
    val unit_name: String = "",
    val part: String = "",
    val action: String = "",
    val actor_kind: String = "",
    val reason: String = "",
) {
    /** "The operator wants to restart stream in Meme hunter" */
    val sentence: String get() {
        val who = when (actor_kind) {
            "agent" -> "An agent"
            "operator" -> "The operator"
            "worker" -> "A worker"
            else -> "Bench"
        }
        var s = "$who wants to ${action.replace("_", " ")}"
        if (part.isNotBlank()) s += " $part"
        if (unit_name.isNotBlank()) s += " in $unit_name"
        return s
    }
}

@Serializable
data class LabApprovals(val approvals: List<LabApproval> = emptyList())

/** A machine in the lab: a worker the server knows. */
@Serializable
data class LabWorker(val id: String = "", val name: String = "", val platform: String = "", val online: Boolean = false)

/** What the whole lab cost today. */
@Serializable
data class LabSpend(val today: Double = 0.0, val sessions: Double = 0.0)

/** GET /api/v1/units/:id/runbook: the file the manifest names, as written. */
@Serializable
data class LabRunbook(
    val path: String = "",
    val found: Boolean = false,
    val text: String = "",
    val truncated: Boolean = false,
    val modified_at: String? = null,
    val error: String? = null,
)

@Serializable
data class LabSpendWindow(val cost: Double = 0.0, val tokens: Double = 0.0, val sessions: Double = 0.0)

@Serializable
data class LabSpent(val today: LabSpendWindow = LabSpendWindow(), val week: LabSpendWindow = LabSpendWindow())

@Serializable
data class LabBudgetDeclared(val money_per_day: Double? = null, val tokens_per_day: Double? = null)

/** GET /api/v1/units/:id/budget: the declared limits beside what was spent. */
@Serializable
data class LabBudget(val declared: LabBudgetDeclared? = null, val spent: LabSpent = LabSpent())

@Serializable
data class LabUnitSessions(val sessions: List<Session> = emptyList())

// -- the rules ------------------------------------------------------------------------------

/** "5m ago", "just now", or nothing when the time is unknown. */
fun ago(iso: String?, now: Long = System.currentTimeMillis()): String {
    val t = runCatching { Instant.parse(iso ?: return "").toEpochMilli() }.getOrNull() ?: return ""
    if (now - t < 60_000) return "just now" // also a clock that runs ahead of this phone
    return sinceWords(iso, now) + " ago"
}

fun money(dollars: Double): String = if (dollars < 0.005) "$0" else "$" + String.format(java.util.Locale.US, "%.2f", dollars)

/** "Paused 3h ago: moving it to the new box" */
fun pausedLine(u: LabUnit, now: Long = System.currentTimeMillis()): String {
    val p = u.paused ?: return ""
    val w = ago(p.at, now)
    var s = if (w.isEmpty()) "Paused" else "Paused $w"
    val r = p.reason.trim().removeSuffix(".")
    if (r.isNotEmpty()) s += ": $r"
    return s
}

/** What a pause does to this System, in words that are true for its parts. */
fun pauseEffect(u: LabUnit): String {
    val runs = u.parts.count { it.kind == "service" || it.kind == "schedule" }
    val watched = u.parts.size - runs
    return when {
        runs == 0 && watched == 0 -> "Its promises are not checked until you resume it."
        runs == 0 -> "Bench only watches its parts, so they keep running where they run; it stops checking its promises."
        watched == 0 -> "Bench holds its parts stopped and stops checking its promises."
        else -> "Bench holds the parts it runs and stops checking its promises; the parts it only watches keep running."
    }
}

/** The lab as Bench knows it, for the agent a session from Home starts. It goes to the agent
 *  as hidden context (the server's `context`), never as the person's words. */
fun labContext(units: List<LabUnit>): String {
    val live = units.filter { it.stage != "archived" }
    if (live.isEmpty()) return ""
    val lines = live.take(60).map { u ->
        if (u.paused != null) {
            val r = u.paused.reason
            "- ${u.name} (${kindLabel(u.kind).lowercase()}, paused by the person${if (r.isNotBlank()) ": $r" else ""})"
        } else {
            val w = worstPromise(u)
            val state = w?.state?.state ?: u.state
            val fact = if (state.isNotBlank() && state != "kept") ": ${promiseFact(w)}" else ""
            "- ${u.name} (${kindLabel(u.kind).lowercase()}, ${u.stage}, ${healthOf(u.state).label.lowercase()}$fact)"
        }
    }
    return "The lab as Bench knows it now (${live.size} Units):\n${lines.joinToString("\n")}"
}

/** One thing that needs the person, in the order Home shows it. */
sealed class Need {
    abstract val key: String
    data class Gate(val a: LabApproval) : Need() { override val key get() = "g-${a.id}" }
    data class Promise(val u: LabUnit, val p: LabPromise) : Need() { override val key get() = "p-${u.key}-${p.name}" }
    data class Part(val u: LabUnit, val p: LabPart) : Need() { override val key get() = "part-${u.key}-${p.name}" }
    data class Ask(val a: Approval) : Need() { override val key get() = "s-${a.id}" }
}

/** The gate's questions, broken promises by severity, stopped parts, then session approvals.
 *  A paused or archived System is stopped on purpose and needs nothing. */
fun needsOf(units: List<LabUnit>, gate: List<LabApproval>, approvals: List<Approval>): List<Need> {
    val systems = units.filter { it.kind == "system" && !it.isPaused && !it.isArchived }
    val sev = mapOf("critical" to 0, "high" to 1, "medium" to 2)
    val broken = systems.flatMap { u -> u.promises.filter { it.state?.state == "broken" }.map { u to it } }
        .sortedBy { sev[it.second.severity] ?: 3 }
    return gate.map { Need.Gate(it) } +
        broken.map { Need.Promise(it.first, it.second) } +
        systems.flatMap { u -> u.parts.filter { it.isDown }.map { Need.Part(u, it) } } +
        approvals.map { Need.Ask(it) }
}

/** Where a session from Home will run, and what to say about it. */
data class StartChoice(
    val providerId: String? = null,
    val modelId: String? = null,
    val label: String,
    val note: String? = null,
    val blocked: String? = null,
)

/** What the person picked if it is ready; else the default when it is ready; else the first
 *  ready provider in Settings' order, saying why. The server applies the same rule. */
fun startChoice(providers: List<ProviderInfo>, defaults: Defaults, picked: Pair<String, String?>?): StartChoice {
    fun ready(p: ProviderInfo) = p.enabled && p.ready
    fun reason(p: ProviderInfo) = if (p.enabled) (p.reason ?: "not ready") else "switched off"
    fun label(p: ProviderInfo, id: String?) = id?.let { m -> p.models.firstOrNull { it.id == m }?.label } ?: "${p.name} default"

    if (picked != null) {
        val p = providers.firstOrNull { it.id == picked.first }
        if (p != null) {
            return if (ready(p)) StartChoice(p.id, picked.second, label(p, picked.second))
            else StartChoice(p.id, picked.second, label(p, picked.second), blocked = "${p.name} is not ready: ${reason(p)}. Pick another model.")
        }
    }
    val def = providers.firstOrNull { it.id == defaults.providerId }
    if (def != null && ready(def)) return StartChoice(null, null, label(def, defaults.modelId))
    val next = providers.firstOrNull { ready(it) }
    if (next != null) {
        val name = def?.name ?: "The default provider"
        val why = def?.let { reason(it) } ?: "it is gone"
        return StartChoice(next.id, null, label(next, null), note = "Using ${next.name}: $name is not ready ($why).")
    }
    return StartChoice(null, null, def?.name ?: "No model", blocked = "No provider is ready. Set one up in Settings, Providers.")
}
