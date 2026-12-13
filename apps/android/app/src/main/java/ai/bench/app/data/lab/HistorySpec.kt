package ai.bench.app.data.lab

import ai.bench.app.data.LabEvent
import ai.bench.app.data.LabUnit
import kotlinx.serialization.json.JsonPrimitive

// History in the person's words. The server's event summaries are written for the log
// ("Broken: …", "Kept again: …", a job's key), so the screen says each kind of event itself,
// from its kind, its job's title and its check's sentence (docs/UI-RULES.md R1, R2).

private fun afterColon(s: String) = s.substringAfter(": ", "").trim().trimEnd('.')

/** One event as a line a newcomer reads. */
fun eventWords(ev: LabEvent, unit: LabUnit?): String {
    val job = unit?.parts?.firstOrNull { it.name == ev.part }?.label
        ?: ev.part.takeIf { it.isNotBlank() }?.replace('-', ' ')?.replace('_', ' ')?.replaceFirstChar { it.uppercase() }
    val sentence = afterColon(ev.summary)
    val reason = (ev.data?.get("reason") as? JsonPrimitive)?.content?.trim()?.trimEnd('.').orEmpty()
    return when (ev.kind) {
        "promise.broken", "promise.at_risk" -> if (sentence.isEmpty()) "A check started failing" else "Check failing: $sentence"
        "promise.recovering" -> if (sentence.isEmpty()) "A check is recovering" else "Check recovering: $sentence"
        "promise.kept" -> when {
            sentence.isEmpty() -> "A check is passing"
            ev.summary.contains("again", ignoreCase = true) -> "Check passing again: $sentence"
            else -> "Check passing: $sentence"
        }
        "part.started" -> "${job ?: "A job"} started"
        "part.crashed", "part.stopped" -> "${job ?: "A job"} stopped"
        "part.failed" -> "${job ?: "A job"} could not start"
        "part.restarted" -> "Bench restarted ${job?.replaceFirstChar { it.lowercase() } ?: "a job"}"
        "unit.indexed" -> "Bench read its file"
        "unit.changed" -> "Its file changed"
        "unit.applied" -> "A change to its file was made"
        "unit.removed" -> "Its file was removed"
        "unit.paused" -> if (reason.isEmpty()) "Paused" else "Paused: $reason"
        "unit.resumed" -> "Resumed"
        "unit.archived" -> "Archived"
        "unit.restored" -> "Restored"
        "unit.takeover" -> "Bench took over ${job?.replaceFirstChar { it.lowercase() } ?: "a job"}"
        "unit.takeover_failed" -> "Bench could not take over ${job?.replaceFirstChar { it.lowercase() } ?: "a job"}"
        "approval.asked" -> "Asked for your approval"
        "approval.allowed", "approval.allowed_always" -> "You said yes"
        "approval.denied", "approval.denyed" -> "You said no"
        else -> ev.kind.substringAfter('.').replace('_', ' ').replaceFirstChar { it.uppercase() }.ifBlank { "Something happened" }
    }
}

/** One event as a sentence with its time: "You resumed it at 13:57", "Stream stopped yesterday at 01:47". */
fun eventSentence(ev: LabEvent, unit: LabUnit?, now: Long, zone: java.time.ZoneId): String {
    val who = when (ev.actor_kind) { "person" -> "You"; "agent" -> "An agent"; "worker" -> "A worker"; else -> "Bench" }
    val at = atWords(ev.at, now, zone)
    val reason = (ev.data?.get("reason") as? JsonPrimitive)?.content?.trim()?.trimEnd('.').orEmpty()
    val did = when (ev.kind) {
        "unit.paused" -> "$who paused it"
        "unit.resumed" -> "$who resumed it"
        "unit.archived" -> "$who archived it"
        "unit.restored" -> "$who restored it"
        "unit.applied" -> "$who changed its file"
        "approval.allowed", "approval.allowed_always" -> "You said yes"
        "approval.denied", "approval.denyed" -> "You said no"
        "promise.broken", "promise.at_risk" -> "A check started failing"
        "promise.kept" -> if (ev.summary.contains("again", ignoreCase = true)) "A check passed again" else "A check passed"
        "promise.recovering" -> "A check started to recover"
        else -> eventWords(ev, unit)
    }
    return if (at.isEmpty()) did else "$did $at"
}

/** Who did it: Bench, you, or an agent. */
fun eventActor(ev: LabEvent): String = when (ev.actor_kind) {
    "person" -> "you"
    "agent" -> "an agent"
    "worker" -> "a worker"
    else -> "Bench"
}
