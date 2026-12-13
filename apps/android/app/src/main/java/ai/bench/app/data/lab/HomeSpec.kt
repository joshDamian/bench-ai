package ai.bench.app.data.lab

import ai.bench.app.data.LabApproval
import ai.bench.app.data.LabUnit
import java.time.ZoneId

// Home on the phone, option A "Pulse" (Design-brief.md, "View: Home"): the header with Search
// and Settings, what needs the person, the Apps, every live automation by area, Not live yet,
// Code and knowledge, and the composer.

/** A session's question for the person, already joined to where it runs. */
data class HomeAsk(
    val id: String,
    val sessionId: String,
    /** What it asks, in its own words: "Run the tests", "Edit Main.kt". */
    val asks: String,
    /** The conversation's title. */
    val title: String,
    val at: String = "",
    /** A plain yes or no. A question or a plan has its own answers, in the conversation. */
    val simple: Boolean = true,
)

/** A code folder and what is in flight in it. */
data class HomeProject(val id: String, val name: String, val active: Int = 0, val review: Int = 0, val failed: Int = 0, val running: Int = 0)

data class HomeState(
    /** Null until the first read. */
    val units: List<LabUnit>?,
    val gate: List<LabApproval> = emptyList(),
    val asks: List<HomeAsk> = emptyList(),
    val projects: List<HomeProject> = emptyList(),
    val now: Long,
    val zone: ZoneId = ZoneId.systemDefault(),
    val error: String? = null,
)

/** The automations Home lists by area: live Systems, paused ones included, worst first. */
fun automations(units: List<LabUnit>): List<LabUnit> =
    units.filter { it.isSystem && !it.isDraft && !it.isArchived }
        .sortedWith(compareBy({ toneRank(unitTone(it)) }, { it.name.lowercase() }))

/** Home's attention order, as the server's: failing, then waiting on something that fails, then the rest. */
private fun toneRank(t: Tone) = when (t) { Tone.Bad -> 0; Tone.WaitingOn -> 1; Tone.Muted -> 2; Tone.Good -> 3; Tone.Paused -> 4; else -> 5 }

/**
 * Systems that need the person: a failing check or a stopped job, live and not paused. One that
 * only waits on a failing automation has no card of its own: the failing one has it, and its row
 * says what it waits on.
 */
fun needsUnits(units: List<LabUnit>): List<LabUnit> = automations(units).filter { !it.isPaused && unitTone(it) == Tone.Bad }

/** "No changes in progress", "1 waits for your review", "2 changes in progress". */
fun projectLine(p: HomeProject): String = when {
    p.failed > 0 -> "${p.failed} ${if (p.failed == 1) "change fails" else "changes fail"} its checks"
    p.review > 0 -> "${p.review} ${if (p.review == 1) "change waits" else "changes wait"} for your review"
    p.running > 0 -> "Bench is changing it now"
    p.active > 0 -> "${p.active} ${if (p.active == 1) "change" else "changes"} in progress"
    else -> "No changes in progress"
}

/** "Used by Meme hunter", "Used by 4 of your automations", "Not used yet". */
fun knowledgeLine(k: LabUnit, units: List<LabUnit>): String {
    val users = units.filter { u -> !u.isArchived && u.ref != k.ref && u.links?.uses.orEmpty().any { l -> l.found && (l.id == k.id || l.slug == k.slug) } }
    return when (users.size) {
        0 -> "Not used yet"
        1 -> "Used by ${users[0].name}"
        else -> "Used by ${users.size} of your automations"
    }
}

/** Who asks, in plain words. */
private fun asker(kind: String) = when (kind) {
    "agent" -> "An agent"
    "operator" -> "Its manager"
    "worker" -> "A worker"
    else -> "Bench"
}

fun homeSpec(s: HomeState): Spec {
    val out = mutableListOf<SpecElement>()
    out += SpecElement(Role.Header, text = dateLine(s.now, s.zone), fact = "date")
    out += SpecElement(Role.Greeting, text = greetingWords(s.now, s.zone), fact = "greeting")
    out += SpecElement(Role.Search, text = "Search", fact = "search", act = Act.Search)
    out += SpecElement(Role.Settings, text = "Settings", fact = "settings", act = Act.Settings)
    s.error?.let { out += SpecElement(Role.Notice, text = "Could not refresh. This is what Bench saw last.", fact = "notice", tone = Tone.Bad) }

    val units = s.units
    if (units == null) {
        out += SpecElement(Role.Empty, text = "Reading what runs…", fact = "loading", tone = Tone.Muted)
        out += SpecElement(Role.Composer, text = "Tell Bench what you need…", fact = "composer", act = Act.Compose, primary = true)
        return Spec("home", out)
    }

    // Needs you: the gate's questions, each failing System (its checks and stopped jobs are one
    // card), then the conversations that wait for an answer.
    for (a in s.gate) {
        val g = "gate:${a.id}"
        val unit = units.firstOrNull { it.id == a.unit_id || it.ref == a.unit_id }
        val job = unit?.parts?.firstOrNull { it.name == a.part }?.label ?: a.part.replace('_', ' ')
        val headline = buildString {
            append(asker(a.actor_kind)).append(" wants to ").append(a.action.replace('_', ' '))
            if (job.isNotBlank()) append(" its ").append(job.lowercase()).append(" job")
        }
        val where = listOf(a.unit_name, agoWords(a.at, s.now)).filter { it.isNotBlank() }.joinToString(" · ")
        out += SpecElement(Role.Needs, text = headline, fact = "need:$g", detail = where, tone = Tone.Waiting, group = g, target = a.id.toString())
        if (a.reason.isNotBlank()) out += SpecElement(Role.NeedLine, text = a.reason.trim(), fact = "need-why:$g", group = g)
        out += SpecElement(Role.Primary, text = "Allow", fact = "allow:$g", group = g, target = a.id.toString(), act = Act.Allow, primary = true)
        out += SpecElement(Role.Secondary, text = "Deny", fact = "deny:$g", group = g, target = a.id.toString(), act = Act.Deny)
    }
    for (u in needsUnits(units)) {
        val g = "unit:${u.ref}"
        val p = pulseOf(u)
        val stopped = u.parts.filter { it.isDown }
        val headline = when {
            p?.failing == true -> problemHeadline(p, u.name)
            stopped.isNotEmpty() -> "${stopped[0].label} has stopped"
            else -> "${u.name} needs a look"
        }
        val since = whenWords(p?.at ?: p?.since ?: stopped.firstOrNull()?.state?.since, s.now, s.zone)
        out += SpecElement(Role.Needs, text = headline, fact = "problem:${u.ref}", detail = if (since.isBlank()) u.name else "${u.name} · since $since",
            tone = Tone.Bad, group = g, target = u.ref)
        // The evidence, in its pulse's words ("Nothing new for 13 days."), not the check's own sentence.
        if (p?.failing == true) out += SpecElement(Role.NeedLine, text = pulseLine(u, s.now).first.trimEnd('.') + ".", fact = "evidence:${u.ref}", group = g)
        val others = u.promises.count { pr -> pr.state?.state == "broken" || pr.state?.state == "at_risk" } - (if (p?.failing == true) 1 else 0)
        if (others > 0) out += SpecElement(Role.NeedLine, text = if (others == 1) "Another check is failing too." else "$others other checks are failing too.", fact = "others:${u.ref}", group = g)
        if (stopped.isNotEmpty() && p?.failing == true) out += SpecElement(Role.NeedLine, text = stoppedWords(stopped, withReach = false), fact = "cause:${u.ref}", group = g)
        else if (stopped.isNotEmpty() && stopped.all { it.isWatched }) out += SpecElement(Role.NeedLine, text = if (stopped.size == 1) "It runs outside Bench, so Bench cannot restart it." else "They run outside Bench, so Bench cannot restart them.", fact = "reach:${u.ref}", group = g)
        out += SpecElement(Role.Primary, text = "Ask ${u.name}", fact = "ask:${u.ref}", group = g, target = u.ref, act = Act.AskAbout, primary = true)
        out += SpecElement(Role.Secondary, text = "Details", fact = "details:${u.ref}", group = g, target = u.ref, act = Act.OpenUnit)
    }
    for (a in s.asks) {
        val g = "ask:${a.id}"
        val where = listOf(a.title, agoWords(a.at, s.now)).filter { it.isNotBlank() }.joinToString(" · ")
        out += SpecElement(Role.Needs, text = a.asks, fact = "need:$g", detail = where, tone = Tone.Waiting, group = g, target = a.sessionId)
        if (a.simple) {
            out += SpecElement(Role.Primary, text = "Allow", fact = "allow:$g", group = g, target = a.id, act = Act.Allow, primary = true)
            out += SpecElement(Role.Secondary, text = "Deny", fact = "deny:$g", group = g, target = a.id, act = Act.Deny)
        } else {
            out += SpecElement(Role.Primary, text = "Answer", fact = "answer:$g", group = g, target = a.sessionId, act = Act.OpenSession, primary = true)
        }
    }

    // Apps: every live App, the ones a System owns too.
    val apps = units.filter { it.isApp && !it.isDraft && !it.isArchived }.sortedBy { it.name.lowercase() }
    out += SpecElement(Role.Section, text = "Apps", fact = "section:apps")
    if (apps.isEmpty()) out += SpecElement(Role.Empty, text = "No apps yet", fact = "apps:none", group = "apps", tone = Tone.Muted)
    // An App whose automation is paused carries the pause mark and says so; one stopped with it is quieter.
    apps.forEach {
        val pause = appPause(it)
        out += SpecElement(Role.App, text = it.name, fact = "app:${it.ref}", group = "apps", target = it.ref, act = Act.OpenApp,
            tint = appTintIndex(it.slug.ifBlank { it.name }, appSlugs(units)), detail = appPauseLine(it),
            tone = if (pause == AppPause.None) Tone.Plain else Tone.Paused, quiet = pause == AppPause.StoppedWith || pause == AppPause.Paused)
    }

    // Every live automation, by area, the worst area first.
    val live = automations(units)
    if (live.isEmpty()) {
        out += SpecElement(Role.Section, text = "Automations", fact = "section:automations", place = Place.Deeper)
        out += SpecElement(Role.Empty, text = "Nothing runs on its own yet", fact = "automations:none", place = Place.Deeper, group = "automations", tone = Tone.Muted)
    } else {
        val areas = live.groupBy { it.area.trim().ifBlank { "Other" } }.entries
            .sortedWith(compareBy({ e -> e.value.minOf { toneRank(unitTone(it)) } }, { it.key.lowercase() }))
        areas.forEach { (area, list) ->
            out += SpecElement(Role.Section, text = area, fact = "area:$area", place = Place.Deeper)
            list.forEach { u ->
                val (line, tone) = pulseLine(u, s.now)
                out += SpecElement(Role.Row, text = u.name, fact = "pulse:${u.ref}", place = Place.Deeper, detail = line, tone = if (tone == Tone.Good || tone == Tone.Muted) Tone.Plain else tone,
                    caption = unitTone(u).name, group = "area:$area", target = u.ref, act = Act.OpenUnit)
            }
        }
    }

    // Not live yet.
    val drafts = units.filter { it.isDraft && !it.isApp && !it.isArchived }.sortedBy { it.name.lowercase() }
    out += SpecElement(Role.Section, text = "Not live yet", fact = "section:not-live", place = Place.Deeper)
    if (drafts.isEmpty()) out += SpecElement(Role.Empty, text = "Nothing is waiting to go live", fact = "not-live:none", place = Place.Deeper, group = "not-live", tone = Tone.Muted)
    drafts.forEach { u ->
        out += SpecElement(Role.Row, text = u.name, fact = "draft:${u.ref}", place = Place.Deeper, detail = draftLine(u), caption = Tone.NotLive.name,
            group = "not-live", target = u.ref, act = Act.OpenUnit)
    }

    // Code and knowledge.
    val knowledge = units.filter { it.isResource && !it.isArchived }.sortedBy { it.name.lowercase() }
    out += SpecElement(Role.Section, text = "Code and knowledge", fact = "section:code", place = Place.Deeper)
    if (s.projects.isEmpty() && knowledge.isEmpty()) out += SpecElement(Role.Empty, text = "No code or knowledge yet", fact = "code:none", place = Place.Deeper, group = "code", tone = Tone.Muted)
    s.projects.sortedBy { it.name.lowercase() }.forEach { p ->
        out += SpecElement(Role.Row, text = p.name, fact = "project:${p.id}", place = Place.Deeper, detail = projectLine(p), caption = "Code",
            group = "code", target = p.id, act = Act.OpenProject)
    }
    knowledge.forEach { k ->
        out += SpecElement(Role.Row, text = k.name, fact = "knowledge:${k.ref}", place = Place.Deeper, detail = knowledgeLine(k, units), caption = "Knowledge",
            group = "code", target = k.ref, act = Act.OpenUnit)
    }

    out += SpecElement(Role.Composer, text = "Tell Bench what you need…", fact = "composer", act = Act.Compose, primary = true,
        detail = if (live.isEmpty() && drafts.isEmpty()) "Find what already runs on this machine and add it" else "")
    return Spec("home", out)
}
