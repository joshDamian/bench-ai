package ai.bench.app.data.lab

import ai.bench.app.data.LabApproval
import ai.bench.app.data.LabUnit
import ai.bench.app.data.Pin
import ai.bench.app.data.ofKind
import java.time.ZoneId

// Home on the phone, option A "Pulse" (Design-brief.md, "View: Home"): the header with Search
// and Settings, what needs the person, the Apps, the automations, Not live yet, Code and
// knowledge, and the composer. One rule for every section (Design-brief.md, 2026-12-13): what
// needs the person, then a short busiest-first selection of each kind, then an entry that opens
// the full view of that kind. The full views (Needs you, Apps, Automations) are specs here too.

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
data class HomeProject(
    val id: String, val name: String, val active: Int = 0, val review: Int = 0, val failed: Int = 0, val running: Int = 0,
    /** The newest change to its active tasks or its conversations outside any automation (their `updated_at`). */
    val lastAt: String? = null,
)

/**
 * How much Home shows of each kind, the same on the Mac (Design-brief.md, "One rule for every
 * section"). Pinned items come first and count against the limit; each section then ends with its
 * "All … · N" entry. `code` counts code and knowledge together.
 */
object HomeLimits {
    const val needs = 3
    const val apps = 4
    const val automations = 5
    const val code = 5
}

data class HomeState(
    /** Null until the first read. */
    val units: List<LabUnit>?,
    val gate: List<LabApproval> = emptyList(),
    val asks: List<HomeAsk> = emptyList(),
    val projects: List<HomeProject> = emptyList(),
    /** What is pinned to Home (kept on the server). */
    val pins: List<Pin> = emptyList(),
    /** When each App was last opened on this device, by its ref, in milliseconds. */
    val opened: Map<String, Long> = emptyMap(),
    val now: Long,
    val zone: ZoneId = ZoneId.systemDefault(),
    val error: String? = null,
)

/** Every live automation: live Systems, paused ones included, worst first. */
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

/** An automation that is not live yet and waits for the person's approval: it goes to Needs you. */
fun readyToGoLive(units: List<LabUnit>): List<LabUnit> =
    units.filter { it.isSystem && it.isDraft && !it.isArchived && draftLine(it) == "Waiting for your approval" }.sortedBy { it.name.lowercase() }

/**
 * Every automation not live yet: the quiet "3 not live yet" line counts the same ones the list
 * it opens shows. One that waits only for the person's approval is also in Needs you.
 */
fun notLiveUnits(units: List<LabUnit>): List<LabUnit> =
    units.filter { it.isSystem && it.isDraft && !it.isArchived }.sortedBy { it.name.lowercase() }

/** "No changes in progress", "1 waits for your review", "2 changes in progress": a project's line for Search, in Home's words. */
fun projectLine(p: HomeProject): String = HomeCode.changes(p) ?: "No changes in progress"

/** Home's code (Design-brief.md, "Code and knowledge"): the pinned projects, then only the ones doing something, busiest first. */
object HomeCode {
    /** Worked on within this long counts as doing something. */
    const val recent = 7L * 24 * 3600 * 1000

    /** "1 change fails its checks", "N changes wait for your review", "Bench is changing it now", "1 change in progress", or null. */
    fun changes(p: HomeProject): String? = when {
        p.failed > 0 -> if (p.failed == 1) "1 change fails its checks" else "${p.failed} changes fail their checks"
        p.review > 0 -> if (p.review == 1) "1 change waits for your review" else "${p.review} changes wait for your review"
        p.running > 0 -> "Bench is changing it now"
        p.active > 0 -> if (p.active == 1) "1 change in progress" else "${p.active} changes in progress"
        else -> null
    }

    /** What it is doing, or "Worked on 3h ago" for the last week, or null when quiet. */
    fun activity(p: HomeProject, now: Long): String? {
        changes(p)?.let { return it }
        val t = millis(p.lastAt) ?: return null
        if (now - t >= recent) return null
        return if (now - t < 60_000) "Worked on a minute ago" else "Worked on " + agoWords(p.lastAt, now)
    }

    /** Busiest first: failing, waiting for review, being changed, open changes, then worked on lately. */
    fun rank(p: HomeProject) = when { p.failed > 0 -> 0; p.review > 0 -> 1; p.running > 0 -> 2; p.active > 0 -> 3; else -> 4 }

    /** The projects doing something, busiest first, then the newest, then by name. */
    fun busy(ps: List<HomeProject>, now: Long): List<HomeProject> =
        ps.filter { activity(it, now) != null }
            .sortedWith(compareBy<HomeProject> { rank(it) }.thenByDescending { millis(it.lastAt) ?: 0L }.thenBy { it.name.lowercase() })

    /** What Home lists: the pinned projects in pin order, then the busy ones that are not pinned, at most `limit` in all. */
    fun shown(ps: List<HomeProject>, pins: List<Pin>, now: Long, limit: Int = HomeLimits.code): List<HomeProject> {
        val pinned = pins.ofKind("project").distinct().mapNotNull { id -> ps.firstOrNull { it.id == id } }
        return (pinned + busy(ps, now).filter { b -> pinned.none { it.id == b.id } }).take(limit)
    }

    fun allLabel(count: Int) = "All code · $count"
}

/** The pin of a unit: its id (its ref when it has none). */
private fun pinId(u: LabUnit) = u.id.ifBlank { u.ref }

/** Every App, in Home's order: pinned first (oldest pin first), then the most recently opened on this device, then by name; paused ones last. */
fun orderedApps(units: List<LabUnit>, pins: List<Pin>, opened: Map<String, Long>): List<LabUnit> {
    val apps = units.filter { it.isApp && !it.isDraft && !it.isArchived }
    val pinned = pins.ofKind("unit").distinct().mapNotNull { id -> apps.firstOrNull { pinId(it) == id } }
    val rest = apps.filter { a -> pinned.none { it.ref == a.ref } }.sortedWith(
        compareBy<LabUnit> { if (appPause(it) == AppPause.None) 0 else 1 }.thenByDescending { opened[it.ref] ?: 0L }.thenBy { it.name.lowercase() })
    return pinned + rest
}

/** Whether a pause reaches an App: kept open while its automation is paused, stopped with it, or paused on its own. */
fun isPausedApp(a: LabUnit) = appPause(a) != AppPause.None

/**
 * The Apps Home shows (Design-brief.md, "Apps", option D): `orderedApps` without the paused ones
 * that are not pinned (the All Apps entry says those once), at most HomeLimits.apps, pins included.
 */
fun shownApps(units: List<LabUnit>, pins: List<Pin>, opened: Map<String, Long>): List<LabUnit> {
    val pinned = pins.ofKind("unit").toSet()
    return orderedApps(units, pins, opened).filter { !isPausedApp(it) || pinId(it) in pinned }.take(HomeLimits.apps)
}

/** What an App belongs to (the Mac says the same): its automation's name, else its area, else "On its own". */
fun appBelongs(a: LabUnit, units: List<LabUnit>): String {
    val owner = if (a.owner.isBlank()) null else units.firstOrNull { !it.isArchived && it.ref != a.ref && (it.slug == a.owner || it.id == a.owner || it.key == a.owner) }
    return owner?.name?.takeIf { it.isNotBlank() } ?: a.area.trim().ifBlank { "On its own" }
}

/**
 * The All Apps entry's second line (the Mac says the same): "Meme dashboard is paused",
 * "Meme dashboard and Stitch board are paused", "4 Apps are paused", or "" when none is.
 */
fun pausedAppsLine(units: List<LabUnit>): String {
    val names = units.filter { it.isApp && !it.isDraft && !it.isArchived && isPausedApp(it) }.map { it.name }.sortedBy { it.lowercase() }
    return when (names.size) {
        0 -> ""
        1 -> "${names[0]} is paused"
        2 -> "${names[0]} and ${names[1]} are paused"
        else -> "${names.size} Apps are paused"
    }
}

/** Every live automation in Home's order: pinned first, then failing, waiting on a failing one, the most recently active, and paused last. */
fun orderedAutomations(units: List<LabUnit>, pins: List<Pin>): List<LabUnit> {
    val live = automations(units)
    val pinned = pins.ofKind("unit").distinct().mapNotNull { id -> live.firstOrNull { pinId(it) == id } }
    fun rank(u: LabUnit) = when (unitTone(u)) { Tone.Bad -> 0; Tone.WaitingOn -> 1; Tone.Paused -> 3; else -> 2 }
    val rest = live.filter { u -> pinned.none { it.ref == u.ref } }.sortedWith(
        compareBy<LabUnit> { rank(it) }.thenByDescending { millis(pulseOf(it)?.at) ?: 0L }.thenBy { it.name.lowercase() })
    return pinned + rest
}

/** The automations Home shows: `orderedAutomations`, at most HomeLimits.automations, pins included. */
fun shownAutomations(units: List<LabUnit>, pins: List<Pin>): List<LabUnit> = orderedAutomations(units, pins).take(HomeLimits.automations)

/** "2 more need you", "1 more needs you". */
fun moreNeedWords(n: Int) = if (n == 1) "1 more needs you" else "$n more need you"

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

/**
 * Everything that needs the person, one card each (its elements, the head first), in this order:
 * problems, the gate's questions, conversations that wait, automations ready to go live.
 */
fun needCards(s: HomeState): List<List<SpecElement>> {
    val units = s.units ?: return emptyList()
    val cards = mutableListOf<List<SpecElement>>()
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
        val c = mutableListOf<SpecElement>()
        c += SpecElement(Role.Needs, text = headline, fact = "problem:${u.ref}", detail = if (since.isBlank()) u.name else "${u.name} · since $since",
            tone = Tone.Bad, group = g, target = u.ref)
        // The evidence, in its pulse's words ("Nothing new for 13 days."), not the check's own sentence.
        if (p?.failing == true) c += SpecElement(Role.NeedLine, text = pulseLine(u, s.now).first.trimEnd('.') + ".", fact = "evidence:${u.ref}", group = g)
        val others = u.promises.count { pr -> pr.state?.state == "broken" || pr.state?.state == "at_risk" } - (if (p?.failing == true) 1 else 0)
        if (others > 0) c += SpecElement(Role.NeedLine, text = if (others == 1) "Another check is failing too." else "$others other checks are failing too.", fact = "others:${u.ref}", group = g)
        if (stopped.isNotEmpty() && p?.failing == true) c += SpecElement(Role.NeedLine, text = stoppedWords(stopped, withReach = false), fact = "cause:${u.ref}", group = g)
        else if (stopped.isNotEmpty() && stopped.all { it.isWatched }) c += SpecElement(Role.NeedLine, text = if (stopped.size == 1) "It runs outside Bench, so Bench cannot restart it." else "They run outside Bench, so Bench cannot restart them.", fact = "reach:${u.ref}", group = g)
        c += SpecElement(Role.Primary, text = "Ask ${u.name}", fact = "ask:${u.ref}", group = g, target = u.ref, act = Act.AskAbout, primary = true)
        c += SpecElement(Role.Secondary, text = "Details", fact = "details:${u.ref}", group = g, target = u.ref, act = Act.OpenUnit)
        cards += c
    }
    for (a in s.gate) {
        val g = "gate:${a.id}"
        val unit = units.firstOrNull { it.id == a.unit_id || it.ref == a.unit_id }
        val job = unit?.parts?.firstOrNull { it.name == a.part }?.label ?: a.part.replace('_', ' ')
        val headline = buildString {
            append(asker(a.actor_kind)).append(" wants to ").append(a.action.replace('_', ' '))
            if (job.isNotBlank()) append(" its ").append(job.lowercase()).append(" job")
        }
        val where = listOf(a.unit_name, agoWords(a.at, s.now)).filter { it.isNotBlank() }.joinToString(" · ")
        val c = mutableListOf<SpecElement>()
        c += SpecElement(Role.Needs, text = headline, fact = "need:$g", detail = where, tone = Tone.Waiting, group = g, target = a.id.toString())
        if (a.reason.isNotBlank()) c += SpecElement(Role.NeedLine, text = a.reason.trim(), fact = "need-why:$g", group = g)
        c += SpecElement(Role.Primary, text = "Allow", fact = "allow:$g", group = g, target = a.id.toString(), act = Act.Allow, primary = true)
        c += SpecElement(Role.Secondary, text = "Deny", fact = "deny:$g", group = g, target = a.id.toString(), act = Act.Deny)
        cards += c
    }
    for (a in s.asks) {
        val g = "ask:${a.id}"
        val where = listOf(a.title, agoWords(a.at, s.now)).filter { it.isNotBlank() }.joinToString(" · ")
        val c = mutableListOf<SpecElement>()
        c += SpecElement(Role.Needs, text = a.asks, fact = "need:$g", detail = where, tone = Tone.Waiting, group = g, target = a.sessionId)
        if (a.simple) {
            c += SpecElement(Role.Primary, text = "Allow", fact = "allow:$g", group = g, target = a.id, act = Act.Allow, primary = true)
            c += SpecElement(Role.Secondary, text = "Deny", fact = "deny:$g", group = g, target = a.id, act = Act.Deny)
        } else {
            c += SpecElement(Role.Primary, text = "Answer", fact = "answer:$g", group = g, target = a.sessionId, act = Act.OpenSession, primary = true)
        }
        cards += c
    }
    for (u in readyToGoLive(units)) {
        val g = "ready:${u.ref}"
        cards += listOf(
            SpecElement(Role.Needs, text = "${u.name} is ready to go live", fact = "ready:${u.ref}", detail = draftLine(u), tone = Tone.Waiting, group = g, target = u.ref),
            SpecElement(Role.Primary, text = "Set it up", fact = "setup:${u.ref}", group = g, target = u.ref, act = Act.OpenUnit, primary = true),
        )
    }
    return cards
}

/**
 * An App's row on Home: its icon (with the pause mark when a pause reaches it), its name, what it
 * belongs to, and the pin mark. A paused App is said once in the All Apps entry, so the row has
 * no pause line and is not faded.
 */
private fun homeAppElement(u: LabUnit, units: List<LabUnit>, pinned: Boolean): SpecElement =
    SpecElement(Role.App, text = u.name, fact = "app:${u.ref}", group = "apps", target = u.ref, act = Act.OpenApp,
        tint = appTintIndex(u.slug.ifBlank { u.name }, appSlugs(units)), detail = appBelongs(u, units),
        tone = if (isPausedApp(u)) Tone.Paused else Tone.Plain, pinned = pinned)

/** An App's tile in the Apps view: its icon, its name, and its pause line. */
private fun appElement(u: LabUnit, units: List<LabUnit>, group: String, fact: String = "app:${u.ref}"): SpecElement {
    val pause = appPause(u)
    return SpecElement(Role.App, text = u.name, fact = fact, group = group, target = u.ref, act = Act.OpenApp,
        tint = appTintIndex(u.slug.ifBlank { u.name }, appSlugs(units)), detail = appPauseLine(u),
        tone = if (pause == AppPause.None) Tone.Plain else Tone.Paused, quiet = pause == AppPause.StoppedWith || pause == AppPause.Paused)
}

private fun entry(text: String, fact: String, group: String, target: String, tone: Tone = Tone.Plain, place: Place = Place.FirstScreen) =
    SpecElement(Role.Entry, text = text, fact = fact, group = group, target = target, act = Act.OpenList, tone = tone, place = place)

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

    // Needs you: everything that needs the person; the first few as cards, the rest one tap away.
    val cards = needCards(s)
    cards.take(HomeLimits.needs).forEach { out += it }
    if (cards.size > HomeLimits.needs) out += entry(moreNeedWords(cards.size - HomeLimits.needs), "needs:more", "needs", "needs")

    // Apps: pinned, then lately opened, then by name; a paused one only when pinned. The entry
    // says once which Apps are paused.
    val allApps = orderedApps(units, s.pins, s.opened)
    val appPins = s.pins.ofKind("unit").toSet()
    out += SpecElement(Role.Section, text = "Apps", fact = "section:apps")
    if (allApps.isEmpty()) out += SpecElement(Role.Empty, text = "No apps yet", fact = "apps:none", group = "apps", tone = Tone.Muted)
    shownApps(units, s.pins, s.opened).forEach { out += homeAppElement(it, units, pinId(it) in appPins) }
    if (allApps.isNotEmpty()) out += entry("All Apps · ${allApps.size}", "apps:all", "apps", "apps").copy(detail = pausedAppsLine(units))

    // Automations: pinned, then failing, waiting, the most recently active, paused last.
    val live = automations(units)
    out += SpecElement(Role.Section, text = "Automations", fact = "section:automations", place = Place.Deeper)
    if (live.isEmpty()) out += SpecElement(Role.Empty, text = "Nothing runs on its own yet", fact = "automations:none", place = Place.Deeper, group = "automations", tone = Tone.Muted)
    shownAutomations(units, s.pins).forEach { u ->
        val (line, tone) = pulseLine(u, s.now)
        out += SpecElement(Role.Row, text = u.name, fact = "pulse:${u.ref}", place = Place.Deeper, detail = line, tone = if (tone == Tone.Good || tone == Tone.Muted) Tone.Plain else tone,
            caption = unitTone(u).name, group = "automations", target = u.ref, act = Act.OpenUnit)
    }
    if (live.isNotEmpty()) out += entry("All automations · ${live.size}", "automations:all", "automations", "automations", place = Place.Deeper)

    // Not live yet: one quiet line.
    val notLive = notLiveUnits(units)
    if (notLive.isNotEmpty()) out += entry("${notLive.size} not live yet", "not-live:line", "not-live", "automations:notlive", tone = Tone.Muted, place = Place.Deeper)

    // Code and knowledge.
    val knowledge = units.filter { it.isResource && !it.isArchived }.sortedBy { it.name.lowercase() }
    out += SpecElement(Role.Section, text = "Code and knowledge", fact = "section:code", place = Place.Deeper)
    if (s.projects.isEmpty() && knowledge.isEmpty()) out += SpecElement(Role.Empty, text = "No code or knowledge yet", fact = "code:none", place = Place.Deeper, group = "code", tone = Tone.Muted)
    // At most HomeLimits.code rows in all: the pinned and busy code first, then the knowledge.
    val code = HomeCode.shown(s.projects, s.pins, s.now)
    code.forEach { p ->
        out += SpecElement(Role.Row, text = p.name, fact = "project:${p.id}", place = Place.Deeper, detail = HomeCode.activity(p, s.now).orEmpty(), caption = "Code",
            group = "code", target = p.id, act = Act.OpenProject)
    }
    knowledge.take((HomeLimits.code - code.size).coerceAtLeast(0)).forEach { k ->
        out += SpecElement(Role.Row, text = k.name, fact = "knowledge:${k.ref}", place = Place.Deeper, detail = knowledgeLine(k, units), caption = "Knowledge",
            group = "code", target = k.ref, act = Act.OpenUnit)
    }
    if (s.projects.isNotEmpty()) out += entry(HomeCode.allLabel(s.projects.size), "code:all", "code", "projects", place = Place.Deeper)

    out += SpecElement(Role.Composer, text = "Tell Bench what you need…", fact = "composer", act = Act.Compose, primary = true,
        detail = if (live.isEmpty() && notLive.isEmpty() && readyToGoLive(units).isEmpty()) "Find what already runs on this machine and add it" else "")
    return Spec("home", out)
}

// -- the full views ---------------------------------------------------------------------------

private fun page(screen: String, title: String, back: String = "Home"): MutableList<SpecElement> = mutableListOf(
    SpecElement(Role.Back, text = back, fact = "back", act = Act.Back),
    SpecElement(Role.Name, text = title, fact = "title"),
)

/** Needs you, in full: every card. */
fun needsSpec(s: HomeState): Spec {
    val out = page("needs", "Needs you")
    val cards = needCards(s)
    if (cards.isEmpty()) out += SpecElement(Role.Empty, text = "Nothing needs you", fact = "needs:none", tone = Tone.Muted)
    cards.forEach { out += it }
    return Spec("needs", out)
}

/** Apps, in full: every App by name. */
fun appsSpec(units: List<LabUnit>): Spec {
    val out = page("apps", "Apps")
    val apps = units.filter { it.isApp && !it.isDraft && !it.isArchived }.sortedBy { it.name.lowercase() }
    if (apps.isEmpty()) out += SpecElement(Role.Empty, text = "No apps yet", fact = "apps:none", tone = Tone.Muted)
    // The same line as Home's rows (what it belongs to); a paused App says its pause there instead.
    apps.forEach { a -> out += appElement(a, units, "apps").let { e -> e.copy(detail = e.detail.ifBlank { appBelongs(a, units) }) } }
    return Spec("apps", out)
}

/** Where an automation stands, for the Automations view's state chips. */
enum class AutoState(val label: String) { Failing("Failing"), Waiting("Waiting"), Passing("Passing"), Paused("Paused"), NotLive("Not live yet") }

fun autoState(u: LabUnit): AutoState = when (unitTone(u)) {
    Tone.NotLive -> AutoState.NotLive
    Tone.Paused -> AutoState.Paused
    Tone.Bad -> AutoState.Failing
    Tone.WaitingOn -> AutoState.Waiting
    else -> AutoState.Passing
}

/** The area an automation is listed under. */
fun areaOf(u: LabUnit) = u.area.trim().ifBlank { "Other" }

/** The Automations view's filters: an area (null is all areas) and a state (null is any state). */
data class AutoFilter(val area: String? = null, val state: AutoState? = null)

/** Automations, in full: every automation by area, live and not live yet, with chips for the area and the state. */
fun automationsSpec(units: List<LabUnit>, filter: AutoFilter, now: Long): Spec {
    val out = page("automations", "Automations")
    val all = units.filter { it.isSystem && !it.isArchived }
    val areas = all.map { areaOf(it) }.distinct().sortedBy { it.lowercase() }
    out += SpecElement(Role.Choice, text = "All areas", fact = "area-chip:", group = "chips-area", target = "", act = Act.Filter, selected = filter.area == null)
    areas.forEach { out += SpecElement(Role.Choice, text = it, fact = "area-chip:$it", group = "chips-area", target = it, act = Act.Filter, selected = filter.area == it) }
    out += SpecElement(Role.Choice, text = "Any state", fact = "state-chip:", group = "chips-state", target = "", act = Act.Filter, selected = filter.state == null)
    AutoState.values().forEach { out += SpecElement(Role.Choice, text = it.label, fact = "state-chip:${it.name}", group = "chips-state", target = it.name, act = Act.Filter, selected = filter.state == it) }

    val shown = all.filter { (filter.area == null || areaOf(it) == filter.area) && (filter.state == null || autoState(it) == filter.state) }
    if (shown.isEmpty()) out += SpecElement(Role.Empty, text = if (all.isEmpty()) "Nothing runs on its own yet" else "No automation matches", fact = "automations:none", tone = Tone.Muted)
    shown.groupBy { areaOf(it) }.entries.sortedBy { it.key.lowercase() }.forEach { (area, list) ->
        out += SpecElement(Role.Section, text = area, fact = "area:$area")
        list.sortedWith(compareBy<LabUnit>({ toneRank(unitTone(it)) }, { it.name.lowercase() })).forEach { u ->
            val (line, tone) = if (u.isDraft) draftLine(u) to Tone.NotLive else pulseLine(u, now)
            out += SpecElement(Role.Row, text = u.name, fact = "auto:${u.ref}", detail = line, tone = if (tone == Tone.Good || tone == Tone.Muted || tone == Tone.NotLive) Tone.Plain else tone,
                caption = unitTone(u).name, group = "area:$area", target = u.ref, act = Act.OpenUnit)
        }
    }
    return Spec("automations", out)
}
