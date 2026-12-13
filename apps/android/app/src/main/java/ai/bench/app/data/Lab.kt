package ai.bench.app.data

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

// The Lab's wire shapes (GET /api/v1/units, /api/v1/units/:id, /api/v1/events) and the
// reading every Lab screen shares. The words and the ordering mirror web/lab.mjs, so the
// same promise cannot be "Broken" on the phone and "Not working" in the browser.

@Serializable
data class LabCounts(
    val parts: Int = 0,
    val parts_up: Int = 0,
    val promises: Int = 0,
    val kept: Int = 0,
    val at_risk: Int = 0,
    val broken: Int = 0,
    val recovering: Int = 0,
    val unknown: Int = 0,
)

@Serializable
data class LabProjectRef(val id: String = "", val name: String = "")

/** A manifest problem: a path in the file, what is wrong, and how bad it is. */
@Serializable
data class LabProblem(val level: String = "error", val path: String = "", val message: String = "")

@Serializable
data class LabPartState(
    val status: String = "unknown",
    val detail: String = "",
    val pid: Long? = null,
    val since: String? = null,
    val checked_at: String? = null,
    /** A job's last run: its exit code, the end of its output when it failed, when it began and ended. */
    val last_exit: Int? = null,
    val tail: String? = null,
    val started_at: String? = null,
    val ended_at: String? = null,
    /** An agent's runs: when the last began, how it ended ("ok" or "failed"), when the next is due. */
    val last_run: String? = null,
    val last_result: String? = null,
    val next_run: String? = null,
)

@Serializable
data class LabPart(
    val name: String = "",
    val kind: String = "",
    val says: String = "",
    val every: String? = null,
    val cron: String? = null,
    val listen: String? = null,
    val port: Int? = null,
    val spends: String? = null,
    val state: LabPartState? = null,
    /** A human name for the job, from its file; the key is the fallback. */
    val title: String? = null,
    /** An agent's: what it is asked each run, the event that starts it, the model it names. */
    val prompt: String? = null,
    val wake: String? = null,
    val model: String? = null,
) {
    /** The job's name on screen: its title, else its key with a capital. */
    val label get() = title?.trim()?.takeIf { it.isNotEmpty() } ?: name.replace('-', ' ').replace('_', ' ').replaceFirstChar { it.uppercase() }
    val isUp get() = state?.status == "up"
    /** A job that should run and does not. An agent that is down is held, which is not a fault. */
    val isDown get() = state?.status == "down" && !isAgent
    /** A Claude run the automation owns, on a schedule or an event. */
    val isAgent get() = kind == "agent"
    /** A one-off command that ends on its own: done or failed. */
    val isOneOff get() = kind == "job"
    /** An agent held by the person or by a pause: no new run starts. */
    val isHeld get() = isAgent && state?.status == "down"
    /** A one-off that ended with an error, or an agent whose last run failed. */
    val isFailed get() = state?.status == "failed" || (isAgent && state?.status == "idle" && state.last_result == "failed")
    /** Bench only watches it: it runs outside Bench and Bench cannot restart it. */
    val isWatched get() = kind == "observed"
    val spendsMoney get() = spends == "money"
}

@Serializable
data class LabResult(
    val status: String = "",
    val summary: String = "",
    val action: String = "",
    val facts: JsonObject? = null,
)

@Serializable
data class LabPromiseState(
    val state: String = "unknown",
    val since: String? = null,
    val checked_at: String? = null,
    val passes: Long = 0,
    val failures: Long = 0,
    val result: LabResult? = null,
)

@Serializable
data class LabPromise(
    val name: String = "",
    val says: String = "",
    val severity: String = "",
    val state: LabPromiseState? = null,
)

/** A Unit a manifest names: found or not, with enough to address it when it is. */
@Serializable
data class LabLinkRef(
    val ref: String = "",
    val found: Boolean = false,
    val id: String? = null,
    val slug: String? = null,
    val name: String? = null,
    val kind: String? = null,
    val stage: String? = null,
    val project: LabProjectRef? = null,
)

@Serializable
data class LabLinks(
    val uses: List<LabLinkRef> = emptyList(),
    val apps: List<LabLinkRef> = emptyList(),
    val owner: LabLinkRef? = null,
)

/** One Unit as the API draws it. The list and the detail differ only by which fields are filled. */
@Serializable
data class LabUnit(
    val id: String = "",
    val slug: String = "",
    val key: String = "",
    val kind: String = "system",
    val stage: String = "live",
    val name: String = "",
    val purpose: String = "",
    val type: String = "",
    val area: String = "",
    val owner: String = "",
    val root: String = "",
    val project: LabProjectRef? = null,
    val path: String = "",
    val commit: String = "",
    val git_hash: String = "",
    val indexed_at: String = "",
    val state: String = "unknown",
    val valid: Boolean = true,
    val attention: Int = 0,
    val problems: List<LabProblem> = emptyList(),
    val counts: LabCounts = LabCounts(),
    val declared: JsonObject? = null,
    val manifest: String? = null,
    val parts: List<LabPart> = emptyList(),
    val promises: List<LabPromise> = emptyList(),
    val links: LabLinks? = null,
    /** Set while the person has paused it: when, by whom, and why. */
    val paused: LabPause? = null,
    /** On an App left open while its System is paused: that System. */
    val system_paused: LabSystemPaused? = null,
    /** One line beside the name, made by the server: the latest sign of work, or what is wrong. */
    val pulse: LabPulse? = null,
    /** Set while it is fine itself but something it uses is failing: who it waits on. */
    val waiting_on: List<LabWaitRef> = emptyList(),
) {
    /** The exact address the API takes: the id when it has one, else the slug. */
    val ref get() = id.ifBlank { slug }
    val isApp get() = kind == "app"
    val isDraft get() = stage == "draft"
    val isPaused get() = paused != null
    /** An App paused together with its System: that System. */
    val pausedWith get() = paused?.with?.takeIf { it.name.isNotBlank() || it.ref.isNotBlank() }
    val isArchived get() = stage == "archived"
    val isResource get() = kind == "resource"
    val isSystem get() = kind == "system"
    /** Fine itself, but a live automation it uses is failing (the server's "degraded"). */
    val isWaiting get() = state == "degraded" && !isPaused && !isDraft && !isArchived
}

/** An automation another one waits on while it is failing. */
@Serializable
data class LabWaitRef(val id: String = "", val slug: String = "", val name: String = "") {
    val ref get() = id.ifBlank { slug }
}

/** GET /api/v1/units: "Book reconciled" at a time, or "Nothing new" since a time, with the
 *  failing check's sentence. Null for drafts, paused, archived and apps. */
@Serializable
data class LabPulse(
    val state: String = "",
    val text: String = "",
    val at: String? = null,
    val since: String? = null,
    val promise: String? = null,
) {
    val failing get() = state == "failing"
}

@Serializable
data class LabEvent(
    val id: Long = 0,
    val at: String = "",
    val unit_id: String = "",
    val part: String = "",
    val kind: String = "",
    val actor_kind: String = "",
    val actor_id: String = "",
    val summary: String = "",
    val data: JsonObject? = null,
    val caused_by: Long? = null,
)

/** The index's own reading: when it was taken, on which machine. */
@Serializable
data class LabIndex(val at: String = "", val machine: String = "", val error: String = "")

@Serializable
data class LabUnits(val units: List<LabUnit> = emptyList(), val index: LabIndex? = null, val spend: LabSpend? = null)
@Serializable
data class LabEvents(val events: List<LabEvent> = emptyList(), val next_before: Long? = null)

/** POST /api/v1/units/:id/open: an App's origin and the ticket that opens it. */
@Serializable
data class LabOpenUnit(val id: String = "", val slug: String = "", val name: String = "", val key: String = "")

@Serializable
data class LabOpen(
    val unit: LabOpenUnit? = null,
    val mode: String = "",
    val origin: String = "",
    val url: String = "",
    val ticket: String = "",
    val expires_at: String = "",
    val isolate: String = "",
)

// -- Reading a Unit -------------------------------------------------------------------------

/** A promise's or a Unit's health in words, worst first for sorting. */
enum class Health(val label: String, val rank: Int) {
    Broken("Broken", 0),
    AtRisk("At risk", 1),
    Unknown("Not checked yet", 2),
    Recovering("Recovering", 3),
    Kept("Kept", 4),
    Paused("Paused", 5),
}

fun healthOf(state: String?): Health = when (state) {
    "broken" -> Health.Broken
    "at_risk" -> Health.AtRisk
    "recovering" -> Health.Recovering
    "kept" -> Health.Kept
    "paused" -> Health.Paused
    else -> Health.Unknown
}

fun LabUnit.needsAttention(): Boolean =
    !isPaused && !isArchived && (state == "broken" || state == "at_risk" || problems.any { it.level != "warning" })

fun kindLabel(kind: String): String = when (kind) {
    "system" -> "System"
    "app" -> "App"
    "resource" -> "Resource"
    else -> "Unit"
}

/** The promise whose failure matters most: broken before at risk before unknown. */
fun worstPromise(u: LabUnit): LabPromise? {
    var worst: LabPromise? = null
    for (p in u.promises) {
        if (worst == null || healthOf(p.state?.state).rank < healthOf(worst.state?.state).rank) worst = p
    }
    return worst
}

/** That promise's own result, in the words the check wrote, or its sentence when it has none. */
fun promiseFact(p: LabPromise?): String {
    val said = p?.state?.result?.summary?.trim().orEmpty()
    if (said.isNotEmpty()) return said.trimEnd('.')
    return p?.says?.takeIf { it.isNotBlank() } ?: p?.name?.takeIf { it.isNotBlank() } ?: "No result yet"
}

private fun count(n: Int, one: String, many: String) = "$n ${if (n == 1) one else many}"

/**
 * One line about a Unit, for a tile or a row: the worst promise in words when it is not
 * kept, else what its parts are doing. A draft with neither says so rather than "0 parts".
 */
fun unitFact(u: LabUnit): String {
    val problems = u.problems.filter { it.level != "warning" }
    if (problems.isNotEmpty()) return "Manifest has ${count(problems.size, "problem", "problems")}"
    val w = worstPromise(u)
    val state = w?.state?.state ?: "unknown"
    if (w != null && state != "kept") {
        val prefix = when (state) {
            "broken" -> "Broken: "
            "at_risk" -> "At risk: "
            "recovering" -> "Recovering: "
            else -> ""
        }
        return prefix + promiseFact(w)
    }
    val parts = u.counts.parts
    if (parts == 0) return if (w != null) "All promises kept" else "No parts or promises yet"
    val up = u.counts.parts_up
    return if (up >= parts) "${count(parts, "part", "parts")}, all running" else "$up of ${count(parts, "part", "parts")} running"
}

/** How old something is, in seconds to days, for a row that says "since". */
fun sinceWords(iso: String?, now: Long = System.currentTimeMillis()): String {
    val t = runCatching { Instant.parse(iso.orEmpty()).toEpochMilli() }.getOrNull() ?: return ""
    val s = ((now - t) / 1000).coerceAtLeast(0)
    return when {
        s < 60 -> "" // under a minute, or a clock ahead of this phone: no number is honest
        s < 3600 -> "${s / 60}m"
        s < 3600 * 48 -> "${s / 3600}h"
        else -> "${s / 86400} days"
    }
}

/** "since 12 days" when a promise or a part stopped being kept, or nothing when it is fine. */
fun sinceSuffix(state: String?, since: String?, now: Long = System.currentTimeMillis()): String =
    sinceWords(since, now).let { w -> if (w.isNotBlank() && !state.isNullOrBlank() && state != "kept" && state != "up") "since $w" else "" }

fun partStateLabel(status: String?): String = when (status) {
    "up" -> "Running"
    "down" -> "Stopped"
    "unknown", null, "" -> "Unknown"
    else -> status
}

private fun LabPart.stateOf() = state?.status ?: "unknown"

/** The run facts a part row shows in mono that the row does not already say: pid, cron, address, port.
 *  The uptime is the row's status and the schedule is beside its name. */
fun partFacts(p: LabPart): String {
    val out = mutableListOf<String>()
    val st = p.state
    if (st?.pid != null) out += "pid ${st.pid}"
    p.cron?.takeIf { it.isNotBlank() }?.let { out += it }
    p.listen?.takeIf { it.isNotBlank() }?.let { out += "on $it" }
    p.port?.let { out += "port $it" }
    return out.joinToString(", ")
}

/** Who did an event: Bench itself, the person, or the agent in a named session. */
fun actorLabel(ev: LabEvent, sessions: List<Session> = emptyList()): String = when (ev.actor_kind) {
    "person" -> "you"
    "agent" -> sessions.firstOrNull { it.id == ev.actor_id }?.let { "agent in ${it.title}" } ?: "an agent"
    "worker" -> "a worker"
    else -> "Bench"
}

/** Events newest first, grouped under the day they happened. */
data class LabDay(val day: String, val events: List<LabEvent>)

fun groupEvents(events: List<LabEvent>, now: Long = System.currentTimeMillis()): List<LabDay> {
    val groups = LinkedHashMap<String, MutableList<LabEvent>>()
    for (ev in events) groups.getOrPut(dayKey(ev.at, now)) { mutableListOf() }.add(ev)
    return groups.map { (k, v) -> LabDay(k, v) }
}

fun dayKey(iso: String, now: Long = System.currentTimeMillis()): String = dayLabel(iso, now)

fun dayLabel(iso: String, now: Long = System.currentTimeMillis()): String {
    val t = runCatching { Instant.parse(iso).toEpochMilli() }.getOrNull() ?: return ""
    val zone = ZoneId.systemDefault()
    val day = Instant.ofEpochMilli(t).atZone(zone).toLocalDate()
    val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
    return when (day) {
        today -> "Today"
        today.minusDays(1) -> "Yesterday"
        else -> day.format(DateTimeFormatter.ofPattern("EEE d MMM"))
    }
}

fun clock(iso: String): String {
    val t = runCatching { Instant.parse(iso).toEpochMilli() }.getOrNull() ?: return ""
    return Instant.ofEpochMilli(t).atZone(ZoneId.systemDefault()).format(DateTimeFormatter.ofPattern("HH:mm"))
}

/** The greeting the Lab opens with. Bench has no owner name, so there is none here either. */
fun greeting(now: java.time.LocalTime = java.time.LocalTime.now()): String = when (now.hour) {
    in 0..11 -> "Morning"
    in 12..17 -> "Afternoon"
    else -> "Evening"
}
