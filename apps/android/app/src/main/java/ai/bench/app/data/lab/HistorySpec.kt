package ai.bench.app.data.lab

import ai.bench.app.data.LabEvent
import ai.bench.app.data.LabUnit
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

// History in the person's words. The server's event summaries are written for the log
// ("Broken: …", "Kept again: …", a job's key), so the screen says each kind of event itself,
// from its kind, its job's title and its check's sentence (docs/UI-RULES.md R1, R2).

private fun afterColon(s: String) = s.substringAfter(": ", "").trim().trimEnd('.')

private fun str(o: JsonObject?, k: String) = (o?.get(k) as? JsonPrimitive)?.takeIf { it.isString || it.content != "null" }?.content?.trim().orEmpty()

/** Names in a list of `{name}` objects or of plain strings: who an automation waits on. */
private fun names(o: JsonObject?, k: String): List<String> = (o?.get(k) as? JsonArray).orEmpty().mapNotNull { e ->
    when (e) {
        is JsonObject -> str(e, "name").ifBlank { str(e, "slug") }
        is JsonPrimitive -> e.content
        else -> null
    }?.trim()?.takeIf { it.isNotBlank() }
}

/** The kinds a day's summary counts as trouble. */
private val troubleKinds = setOf("promise.broken", "promise.at_risk", "part.crashed", "part.failed", "unit.takeover_failed", "unit.degraded", "unit.spend_denied")

/**
 * A day folded into one line after 180 days: "Quiet day: 12 events", "Day with 2 problems: 40
 * events". The Mac says the same (SystemSpec.eventWords).
 */
fun summaryWords(ev: LabEvent): String {
    val counts = ev.data?.get("counts") as? JsonObject
    val total = (ev.data?.get("total") as? JsonPrimitive)?.content?.toDoubleOrNull()?.toInt()
        ?: counts?.values?.sumOf { (it as? JsonPrimitive)?.content?.toDoubleOrNull()?.toInt() ?: 0 } ?: 0
    val trouble = counts?.entries?.filter { it.key in troubleKinds }?.sumOf { (it.value as? JsonPrimitive)?.content?.toDoubleOrNull()?.toInt() ?: 0 } ?: 0
    val events = "$total ${if (total == 1) "event" else "events"}"
    return if (trouble == 0) "Quiet day: $events" else "Day with $trouble ${if (trouble == 1) "problem" else "problems"}: $events"
}

/** A reason after a colon: its first word lowercased only when it is a plain word, never a name ("Its budget …", "Meme hunter has …"). */
fun reasonTail(r: String): String {
    val first = r.substringBefore(' ')
    return if (first in setOf("Its", "It", "The", "A", "An", "No", "There", "This", "That", "Nothing", "Not")) r.replaceFirstChar { it.lowercase() } else r
}

/** "$0.42". */
private fun dollars(o: JsonObject?, k: String): String = (o?.get(k) as? JsonPrimitive)?.content?.toDoubleOrNull()?.let { moneyWords(it) }.orEmpty()

/** One event as a line a newcomer reads. */
fun eventWords(ev: LabEvent, unit: LabUnit?): String {
    val job = unit?.parts?.firstOrNull { it.name == ev.part }?.label
        ?: ev.part.takeIf { it.isNotBlank() }?.replace('-', ' ')?.replace('_', ' ')?.replaceFirstChar { it.uppercase() }
    val sentence = afterColon(ev.summary)
    val reason = (ev.data?.get("reason") as? JsonPrimitive)?.content?.trim()?.trimEnd('.').orEmpty()
    val part = unit?.parts?.firstOrNull { it.name == ev.part }
    val exit = (ev.data?.get("exit_code") as? JsonPrimitive)?.content?.toDoubleOrNull()?.toInt()
    val aJob = job ?: "A job"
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
        "part.failed" -> when {
            exit != null -> "$aJob failed (exit $exit)"
            part?.isAgent == true || part?.isOneOff == true || ev.actor_kind == "schedule" -> "$aJob failed"
            else -> "$aJob could not start"
        }
        "part.done" -> if (part?.isAgent == true || ev.actor_kind == "schedule") "$aJob ran and ended well" else "$aJob finished"
        "part.skipped" -> plainOrEmpty(reason).let { r -> if (r.isEmpty()) "$aJob did not run" else "$aJob did not run: ${reasonTail(r)}" }
        "part.placed" -> "Bench chose a machine for ${job?.replaceFirstChar { it.lowercase() } ?: "a job"}"
        "part.moved" -> "Bench moved ${job?.replaceFirstChar { it.lowercase() } ?: "a job"} to another machine"
        "part.takeover_undone" -> "Bench gave ${job?.replaceFirstChar { it.lowercase() } ?: "a job"} back to how it ran before"
        "promise.recovered" -> if (sentence.isEmpty()) "A check is passing again" else "Check passing again: $sentence"
        "unit.degraded" -> names(ev.data, "waiting_on").let { n ->
            if (n.isEmpty()) "Started waiting on something it uses" else "Waiting on ${plainList(n)}, which ${if (n.size == 1) "is" else "are"} failing"
        }
        "unit.recovered" -> names(ev.data, "waited_on").let { n -> if (n.isEmpty()) "No longer waiting" else "No longer waiting on ${plainList(n)}" }
        "unit.spent" -> dollars(ev.data, "amount").let { if (it.isEmpty()) "Spent money" else "Spent $it" }
        "unit.spend_denied" -> dollars(ev.data, "amount").let { if (it.isEmpty()) "Bench refused a spend over its limit" else "Bench refused to spend $it: over its limit" }
        "unit.created" -> "Created"
        "operator.woke" -> "Its manager started looking into it"
        "operator.skipped" -> plainOrEmpty(reason).let { r -> if (r.isEmpty()) "Its manager did not start" else "Its manager did not start: ${reasonTail(r)}" }
        "operator.noted" -> "Its manager wrote in its notes"
        "operator.acted" -> "Its manager took an action"
        "operator.unrecorded" -> "Its manager ended without writing down what it did"
        "events.summary" -> summaryWords(ev)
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
    val who = when (ev.actor_kind) { "person" -> "You"; "agent" -> "An agent"; "worker" -> "A worker"; "operator" -> "Its manager"; else -> "Bench" }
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
    "operator" -> "its manager"
    "agent" -> "an agent"
    "worker" -> "a worker"
    else -> "Bench"
}
