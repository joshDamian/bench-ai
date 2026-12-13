package ai.bench.app.data.lab

import ai.bench.app.data.Health
import ai.bench.app.data.LabEvent
import ai.bench.app.data.LabPart
import ai.bench.app.data.LabPromise
import ai.bench.app.data.LabUnit
import ai.bench.app.data.Session
import ai.bench.app.data.healthOf
import java.time.ZoneId

// A System on the phone, round 2 (Design-brief.md, "View: a System"): one screen. Back and the
// "…" menu, the name, the state line, the cause, the primary, the open conversation, one health
// card, four tiles, and the pill. The problem is said once: the state line says what and since
// when, the failing check holds the evidence, the cause card the cause.

data class SystemState(
    val unit: LabUnit,
    /** Null until read. */
    val conversations: List<Session>? = null,
    /** The App it owns, when it owns one. */
    val app: LabUnit? = null,
    val lastEvent: LabEvent? = null,
    /** The first heading of its notes; "" when it has none; null until read. */
    val notesTitle: String? = null,
    val costToday: Double? = null,
    val now: Long,
    /** Every App's slug in the lab, for its App's colour (appTintIndex). */
    val appSlugs: List<String> = emptyList(),
    val zone: ZoneId = ZoneId.systemDefault(),
    /** Pinned to Home. */
    val pinned: Boolean = false,
)

/** The check's own sentence, without the full stop. */
fun checkText(p: LabPromise): String = p.says.trim().trimEnd('.').replaceFirstChar { it.uppercase() }
    .ifBlank { p.name.replace('-', ' ').replaceFirstChar { it.uppercase() } }

fun checkTone(p: LabPromise, paused: Boolean): Tone = if (paused) Tone.Muted else when (healthOf(p.state?.state)) {
    Health.Broken, Health.AtRisk -> Tone.Bad
    Health.Kept, Health.Recovering -> Tone.Good
    else -> Tone.Muted
}

/** What was seen, for a check's sheet: "No new activity for 13 days", "Passing for 16 hours". */
fun checkSeen(p: LabPromise, u: LabUnit, now: Long): String {
    if (u.isPaused) return "Not checked while paused"
    val st = p.state
    return when (healthOf(st?.state)) {
        Health.Broken, Health.AtRisk -> {
            val pulse = u.pulse?.takeIf { it.promise == p.says }
            val d = durationWords(pulse?.at ?: st?.since, now)
            when {
                pulse?.text == "Nothing new" && d.isNotEmpty() -> "Failing: no new activity for $d"
                d.isNotEmpty() -> "Failing for $d"
                else -> "Failing"
            }
        }
        Health.Kept, Health.Recovering -> durationWords(st?.since, now).let { if (it.isEmpty()) "Passing" else "Passing for $it" }
        else -> "Not checked yet"
    }
}

/** "Every 2 minutes", "Always on", "Daily at 06:07"; an agent's "Runs every 15 minutes", a one-off's "Runs once". */
fun jobRhythm(p: LabPart): String = partRhythm(p)

/** The three suggestions under the composer set to this System. Each fills the text; none sends. */
fun systemSuggestions(u: LabUnit): List<String> {
    val p = pulseOf(u)
    return when {
        u.isDraft -> listOf("What does it need to go live?", "Add a check that it works", "What will it cost?")
        u.isPaused -> listOf("What should happen before it resumes?", "How did it do this week?", "Change a rule")
        u.isWaiting && u.parts.none { it.isDown } -> listOf("What does it do while ${plainList(u.waiting_on.map { it.name.ifBlank { it.slug } }.filter { it.isNotBlank() }).ifBlank { "the other automation" }} is failing?", "How did it do this week?", "Change a rule")
        p?.failing == true -> listOf(problemQuestion(p, u.name), "How did it do this week?", "Change a rule")
        else -> listOf("How is it doing?", "What did it do this week?", "Change a rule")
    }
}

/** The menu's words for pinning: the same for an App, an automation and a code project. */
fun pinWords(pinned: Boolean) = if (pinned) "Unpin from Home" else "Pin to Home"

/** What "Set it up" fills in. The person still sends it. */
fun setUpText(u: LabUnit): String = "Help me set up ${u.name} so it can go live."

fun systemSpec(s: SystemState): Spec {
    val u = s.unit
    val out = mutableListOf<SpecElement>()
    out += SpecElement(Role.Back, text = "Home", fact = "back", act = Act.Back)
    out += SpecElement(Role.Menu, text = "More", fact = "menu")
    if (u.isArchived) out += SpecElement(Role.MenuItem, text = "Restore", fact = "menu:restore", place = Place.Menu, act = Act.Restore, group = "menu")
    else {
        if (u.isPaused) out += SpecElement(Role.MenuItem, text = "Resume", fact = "menu:resume", place = Place.Menu, act = Act.Resume, group = "menu")
        else if (!u.isDraft) out += SpecElement(Role.MenuItem, text = "Pause…", fact = "menu:pause", place = Place.Menu, act = Act.Pause, group = "menu")
    }
    if (!u.isArchived) out += SpecElement(Role.MenuItem, text = pinWords(s.pinned), fact = "menu:pin", place = Place.Menu, act = Act.Pin, group = "menu")
    out += SpecElement(Role.MenuItem, text = "Show its file", fact = "menu:file", place = Place.Menu, act = Act.ShowFile, group = "menu")
    if (!u.isArchived) out += SpecElement(Role.MenuItem, text = "Archive…", fact = "menu:archive", place = Place.Menu, act = Act.Archive, group = "menu", tone = Tone.Bad)

    out += SpecElement(Role.Name, text = u.name, fact = "name")

    val stopped = u.parts.filter { it.isDown }
    // Waiting on a failing automation it uses: calm, its own words, and the fix is over there.
    val waiting = u.isWaiting && stopped.isEmpty()
    val pulse = pulseOf(u)?.takeIf { !waiting && !u.isWaiting }
    val failing = !u.isPaused && !u.isDraft && !u.isArchived && (pulse?.failing == true || stopped.isNotEmpty())
    val open = s.conversations?.let { openConversation(it) }
    val live = !u.isDraft && !u.isArchived

    // The state line, in the problem's colour.
    val (stateLine, stateTone) = when {
        u.isArchived -> "Archived" to Tone.Muted
        u.isDraft -> "Not live yet" to Tone.NotLive
        u.isPaused -> (whenWords(u.paused?.at, s.now, s.zone).let { if (it.isEmpty()) "Paused" else "Paused since $it" }) to Tone.Paused
        waiting -> waitingWords(u) to Tone.WaitingOn
        pulse?.failing == true -> problemStateLine(pulse, s.now, s.zone) to Tone.Bad
        stopped.isNotEmpty() -> (whenWords(stopped[0].state?.since, s.now, s.zone).let { w -> "${stopped[0].label} stopped" + if (w.isEmpty()) "" else " since $w" }) to Tone.Bad
        else -> pulseLine(u, s.now).let { (t, tone) -> t to (if (tone == Tone.Good) Tone.Good else Tone.Muted) }
    }
    out += SpecElement(Role.StateLine, text = stateLine, fact = "state-line", tone = stateTone)

    // The cause, or what it is for; the person's reason when paused.
    when {
        u.isPaused -> u.paused?.reason?.trim()?.takeIf { it.isNotEmpty() }?.let {
            out += SpecElement(Role.Quote, text = "“${it.trimEnd('.')}”", fact = "reason", tone = Tone.Muted)
        }
        failing && stopped.isNotEmpty() && pulse?.failing == true -> out += SpecElement(Role.Cause, text = stoppedWords(stopped, withReach = true), fact = "cause")
        failing && stopped.isNotEmpty() && stopped.all { it.isWatched } -> out += SpecElement(Role.Cause,
            text = if (stopped.size == 1) "The job runs outside Bench, so Bench cannot restart it." else "They run outside Bench, so Bench cannot restart them.", fact = "cause")
        failing -> {}
        waiting -> out += SpecElement(Role.Cause, text = waitingCause(u), fact = "cause", tone = Tone.WaitingOn,
            act = if (u.waiting_on.firstOrNull()?.ref.isNullOrBlank()) Act.None else Act.OpenUnit, target = u.waiting_on.firstOrNull()?.ref.orEmpty())
        u.purpose.isNotBlank() -> out += SpecElement(Role.Cause, text = u.purpose.trim(), fact = "purpose")
    }

    // The one primary action.
    val conversationIsPrimary = open != null && live && !u.isPaused
    when {
        u.isArchived -> out += SpecElement(Role.Primary, text = "Restore", fact = "primary", act = Act.Restore, primary = true)
        u.isPaused -> out += SpecElement(Role.Primary, text = "Resume", fact = "primary", act = Act.Resume, primary = true)
        u.isDraft -> {}
        conversationIsPrimary -> {}
        failing -> out += SpecElement(Role.Primary, text = "Ask about this", fact = "primary", act = Act.AskAbout, primary = true, target = u.ref)
        else -> out += SpecElement(Role.Primary, text = "Ask ${u.name}", fact = "primary", act = Act.AskUnit, primary = true, target = u.ref)
    }
    s.app?.let { a -> out += SpecElement(Role.AppButton, text = a.name, fact = "app", act = Act.OpenApp, target = a.ref, tint = appTintIndex(a.slug.ifBlank { a.name }, s.appSlugs)) }

    // The open conversation: its state, its title, the agent's last words.
    if (open != null) {
        val st = convState(open)
        val started = dayTimeWords(open.created_at, s.now, s.zone)
        out += SpecElement(Role.Conversation, text = open.title.ifBlank { "Conversation" }, fact = "conversation", detail = lastWords(open),
            caption = convLabel(st) + if (started.isEmpty()) "" else "|Started $started", tone = convTone(st), target = open.id,
            act = Act.OpenSession, primary = conversationIsPrimary)
    }

    if (u.isDraft) {
        out += SpecElement(Role.Setup, text = "To go live, it needs", fact = "setup")
        out += SpecElement(Role.SetupStep, text = "Something to run", fact = "step:run", detail = "A job: a script, a schedule or an agent run", group = "setup",
            tone = if (u.parts.isNotEmpty()) Tone.Good else Tone.Plain)
        out += SpecElement(Role.SetupStep, text = "A check that it works", fact = "step:check", detail = "So Bench can tell you when it stops", group = "setup",
            tone = if (u.promises.isNotEmpty()) Tone.Good else Tone.Plain)
        out += SpecElement(Role.SetupStep, text = "Your approval", fact = "step:yes", detail = "Bench asks before anything goes live", group = "setup")
        if (!u.isPaused && !u.isArchived) out += SpecElement(Role.Primary, text = "Set it up", fact = "primary", act = Act.SetUp, primary = true, target = u.ref, group = "setup")
    } else {
        // One health card: the checks as lines, the jobs as chips.
        val checks = u.promises.sortedBy { healthOf(it.state?.state).rank }
        checks.forEach { p ->
            out += SpecElement(Role.Check, text = checkText(p), fact = "check:${p.name}", tone = checkTone(p, u.isPaused), group = "health",
                detail = if (u.isPaused) "Not checked while paused" else "", target = p.name, act = Act.OpenCheck)
        }
        if (checks.isEmpty()) out += SpecElement(Role.Empty, text = "No checks yet", fact = "checks:none", group = "health", tone = Tone.Muted)
        // A job's chip says its name; where it stands ("Last ran 3m ago, ended well", "Failed
        // (exit 3)") is its detail, read in its sheet and by a screen reader.
        u.parts.sortedBy { if (partTone(it) == Tone.Bad) 0 else 1 }.forEach { p ->
            out += SpecElement(Role.Job, text = p.label, fact = "job:${p.name}", detail = if (u.isPaused) "" else partStatus(p, s.now),
                tone = if (u.isPaused) Tone.Muted else partTone(p), group = "health", target = p.name, act = Act.OpenJob)
        }

        // Four tiles, each its own screen.
        val list = s.conversations
        val openCount = list?.count { convState(it).isOpen } ?: 0
        val convLine = when {
            list == null -> ""
            list.isEmpty() -> "None yet."
            openCount == 0 -> "${list.size}, none open"
            else -> "${list.size} in all"
        }
        out += SpecElement(Role.Tile, text = "Conversations", fact = "tile:conversations", detail = convLine, badge = openCount, act = Act.OpenConversations, group = "tiles")
        val ev = s.lastEvent
        val histLine = ev?.let { e -> eventSentence(e, u, s.now, s.zone) }.orEmpty()
        out += SpecElement(Role.Tile, text = "History", fact = "tile:history", detail = histLine, act = Act.OpenHistory, group = "tiles")
        out += SpecElement(Role.Tile, text = "Notes", fact = "tile:notes", detail = when (s.notesTitle) { null -> ""; "" -> "None yet."; else -> s.notesTitle }, act = Act.OpenNotes, group = "tiles")
        out += SpecElement(Role.Tile, text = "Cost and details", fact = "tile:cost", detail = s.costToday?.let { "${moneyWords(it)} today" }.orEmpty(), act = Act.OpenCost, group = "tiles")
    }

    val composer = when {
        u.isDraft -> SpecElement(Role.Composer, text = "Tell Bench how it should work…", fact = "composer", act = Act.Compose)
        open != null && !u.isArchived -> SpecElement(Role.Composer, text = "Reply to ${u.name}…", fact = "composer", act = Act.Reply, target = open.id)
        else -> SpecElement(Role.Composer, text = "Ask ${u.name}…", fact = "composer", act = Act.Compose)
    }
    out += composer
    return Spec("system", out)
}

// -- the pause sheet (Design-brief.md, "The pause sheet") ---------------------------------------

/** The Apps a pause can stop with this System: its `apps:` that are live, not archived and not paused already. */
fun pausableApps(u: LabUnit, units: List<LabUnit>): List<String> =
    u.links?.apps.orEmpty().filter { it.found }.mapNotNull { l ->
        val a = units.firstOrNull { x -> x.isApp && ((l.id != null && x.id == l.id) || (l.slug != null && x.slug == l.slug)) }
        when {
            a == null -> l.name?.takeIf { it.isNotBlank() } ?: l.slug
            a.isArchived || a.isPaused -> null
            else -> a.name
        }
    }.distinct()

/**
 * The pause sheet as data: its title, what a pause does, the reason field, and, when the System
 * has Apps, the person's choice for them ("Keep open" or "Stop it too") with what the chosen one
 * does. `stop` is the current choice. The Mac's sheet says the same words (SystemSpec.pauseSheet).
 */
fun pauseSheetSpec(u: LabUnit, apps: List<String>, stop: Boolean): Spec {
    val out = mutableListOf<SpecElement>()
    out += SpecElement(Role.Name, text = "Pause ${u.name}", fact = "title")
    out += SpecElement(Role.Cause, text = pauseWords(u), fact = "effect")
    out += SpecElement(Role.Field, text = "Why, for its history (you can leave it empty)", fact = "reason")
    if (apps.isNotEmpty()) {
        val one = apps.size == 1
        val names = plainList(apps)
        out += SpecElement(Role.Setup, text = if (one) "Its App" else "Its Apps", fact = "apps-label", group = "apps")
        out += SpecElement(Role.Footnote, text = names, fact = "apps-names", group = "apps")
        out += SpecElement(Role.Choice, text = "Keep open", fact = "apps:keep", target = "keep", selected = !stop, group = "apps")
        out += SpecElement(Role.Choice, text = if (one) "Stop it too" else "Stop them too", fact = "apps:stop", target = "stop", selected = stop, group = "apps")
        out += SpecElement(Role.Footnote, text = pauseAppsEffect(apps, u.name, stop), fact = "apps-effect", tone = Tone.Muted, group = "apps")
    }
    out += SpecElement(Role.Primary, text = "Pause", fact = "pause", act = Act.Pause, primary = true)
    out += SpecElement(Role.Secondary, text = "Cancel", fact = "cancel", act = Act.Back)
    return Spec("pause", out)
}

/** "Meme dashboard stays open and says Meme hunter is paused." / "… stops too, and starts again when you resume Meme hunter." */
fun pauseAppsEffect(apps: List<String>, system: String, stop: Boolean): String {
    val one = apps.size == 1
    val names = plainList(apps)
    return if (stop) "$names ${if (one) "stops" else "stop"} too, and ${if (one) "starts" else "start"} again when you resume $system."
    else "$names ${if (one) "stays open and says" else "stay open and say"} $system is paused."
}

/** What pausing does to this System, true for its jobs. */
fun pauseWords(u: LabUnit): String {
    // The Mac says the same (SystemSpec.pauseLine).
    val outside = u.parts.count { it.isWatched }
    return when {
        u.parts.isEmpty() -> "Bench does not check it until you resume it."
        outside == u.parts.size -> "Bench does not check it while it is paused. Its jobs keep running outside Bench."
        outside == 0 -> "Bench holds its jobs and does not check it until you resume it."
        else -> "Bench holds the jobs it runs and does not check it until you resume it. The jobs that run outside Bench keep running."
    }
}

const val ARCHIVE_WORDS = "Bench stops its jobs and its checks. Its history, notes and conversations stay, and Restore brings it back. Its file is changed to say archived."

/** The check a job answers to, when its sentence names the job. */
fun checkFor(job: LabPart, u: LabUnit): LabPromise? {
    val names = listOf(job.label.lowercase(), job.name.lowercase().replace('-', ' ')).filter { it.length >= 3 }
    return u.promises.firstOrNull { p -> names.any { n -> p.says.lowercase().contains(n) } }
}

/** A job's sheet, as rows of a label and a value. */
fun jobFacts(job: LabPart, u: LabUnit, now: Long, zone: ZoneId = ZoneId.systemDefault()): List<Pair<String, String>> = buildList {
    checkFor(job, u)?.let { add("Its check" to checkSeen(it, u, now)) }
    val st = job.state
    when {
        job.isAgent -> {
            add("Run by" to "Bench, as a conversation")
            if (job.wake.isNullOrBlank() && !job.isHeld && !u.isPaused) st?.next_run?.let { dayTimeWords(it, now, zone) }?.takeIf { it.isNotBlank() }?.let { add("Next run" to it.replaceFirstChar { c -> c.uppercase() }) }
        }
        job.isOneOff -> {
            add("Run by" to "Bench")
            (st?.ended_at ?: st?.started_at)?.let { dayTimeWords(it, now, zone) }?.takeIf { it.isNotBlank() }?.let {
                add((if (st?.ended_at != null) "Ended" else "Started") to it.replaceFirstChar { c -> c.uppercase() })
            }
        }
        else -> {
            add("Run by" to if (job.isWatched) "Something outside Bench" else "Bench")
            add("Restart" to if (job.isWatched) "Not from Bench yet" else "Bench restarts it")
        }
    }
    if (job.spendsMoney) add("Money" to "Spends money")
}

fun jobNote(job: LabPart): String = when {
    job.isAgent -> "Bench starts each run as a conversation, from its notes, checks and recent history, and never starts one while the last is still going."
    job.isOneOff -> "Bench runs this job once, to the end. It runs again when its file changes or you ask."
    job.isWatched -> "Bench watches this job and tells you when it stops. It can run the job itself once you move it into Bench; then it restarts it when it stops."
    else -> "Bench runs this job and restarts it when it stops."
}

/** The end of a failed one-off's output, for its sheet: behind a tap, the only place it is shown. */
fun jobTail(job: LabPart): String? = job.state?.tail?.trimEnd()?.takeIf { job.isFailed && it.isNotBlank() }

/** A check's sheet. */
fun checkFacts(p: LabPromise, u: LabUnit, now: Long): List<Pair<String, String>> = buildList {
    add("Now" to checkSeen(p, u, now))
    p.state?.checked_at?.let { agoWords(it, now) }?.takeIf { it.isNotBlank() }?.let { add("Last looked" to it.replaceFirstChar { c -> c.uppercase() }) }
    p.severity.takeIf { it.isNotBlank() }?.let { add("Matters" to it.replaceFirstChar { c -> c.uppercase() }) }
}


/**
 * The first prose of a notes file, for its tile: the first paragraph that is a sentence (not a
 * heading, a table, a list or a line of figures), cut at a sentence end, never mid-sentence.
 * "" when the notes have no prose.
 */
fun notesExcerpt(text: String, max: Int = 90): String {
    val paragraphs = text.split(Regex("\\n\\s*\\n")).map { it.trim() }.filter { it.isNotEmpty() }
    for (p in paragraphs) {
        val lines = p.lines().map { it.trim() }
        if (lines.any { it.startsWith("#") || it.startsWith("|") || it.startsWith("```") || it.matches(Regex("^([-*+]|\\d+[.)])\\s.*")) }) continue
        val prose = lines.joinToString(" ").replace(Regex("[*_`]"), "").replace(Regex("\\s+"), " ").trim()
        val words = prose.split(' ').count { w -> w.any { it.isLetter() } }
        if (words < 4) continue
        val sentences = Regex("[^.!?]+[.!?](?=\\s|$)").findAll(prose).map { it.value.trim() }.toList()
        if (sentences.isEmpty()) continue
        var out = ""
        for (sn in sentences) {
            val next = if (out.isEmpty()) sn else "$out $sn"
            if (next.length > max && out.isNotEmpty()) break
            out = next
            if (out.length >= max) break
        }
        return out
    }
    return ""
}

/**
 * The notes' title, for their tile: the first heading, as the Mac takes it (ScreenSpec.noteGist),
 * outside code fences, without its marks. Null when the notes have no heading.
 */
fun notesTitle(text: String): String? {
    var fenced = false
    for (raw in text.lines()) {
        val l = raw.trim()
        if (l.startsWith("```")) { fenced = !fenced; continue }
        if (fenced || !l.startsWith("#")) continue
        return l.trim('#', ' ').replace(Regex("[*_`]"), "").trim().ifEmpty { null } ?: continue
    }
    return null
}
