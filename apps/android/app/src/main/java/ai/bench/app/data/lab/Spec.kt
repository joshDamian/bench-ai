package ai.bench.app.data.lab

import ai.bench.app.data.LabPart
import ai.bench.app.data.LabPulse
import ai.bench.app.data.LabUnit
import ai.bench.app.data.healthOf
import ai.bench.app.data.Health
import ai.bench.app.data.worstPromise
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

// A screen spec: what a screen says, in order, as data. Home, a System and Conversations are
// each a pure function from their state to a Spec; the views draw the elements and decide
// nothing about content (docs/UI-RULES.md R3, R5, R6, R7). The unit tests walk every state
// and hold each spec to the rules, so the rules are checked without a device.

/** What an element is for. The view picks its look from this. */
enum class Role {
    Header, Greeting, Search, Settings, Notice,
    Needs, NeedLine, Primary, Secondary,
    Section, Empty, App, Row,
    /** The last entry of a section: "All Apps · 12", "2 more need you", "3 not live yet". It opens the full view. */
    Entry,
    Back, Menu, MenuItem, Name, StateLine, Cause, Quote, AppButton,
    Conversation, Check, Job, Tile, Setup, SetupStep, Footnote,
    TargetChip, Suggestion, Tool, ModelChip, Send, ModelLine,
    Composer,
    /** One of a set of capsule options, such as the pause sheet's "Keep open" and "Stop it too". */
    Choice,
    /** A text field the person fills, such as the pause reason; its text is the placeholder. */
    Field,
}

/**
 * How it is set (UI-RULES R15): its weight in the token scale. Title is the page title, bold
 * (650), once per screen; Name an item's name and Label a button's words, medium (600);
 * Section a small muted group label, medium; Body everything else, regular (400): sentences,
 * the state line, a cause, a pulse, a check, times, values and chip text. A state is colour and
 * icon, never weight. The views take the weight from here (ui/lab/LabKit.kt, `weightOf`).
 */
enum class TypeRole(val weight: Int) { Title(650), Name(600), Label(600), Section(600), Body(400) }

/** The type role of each element role. */
fun typeOf(role: Role): TypeRole = when (role) {
    Role.Greeting, Role.Name -> TypeRole.Title
    Role.Needs, Role.App, Role.Row, Role.Tile, Role.Conversation, Role.SetupStep -> TypeRole.Name
    Role.Primary, Role.Secondary, Role.Back, Role.MenuItem, Role.AppButton, Role.Choice -> TypeRole.Label
    Role.Section, Role.Setup -> TypeRole.Section
    Role.Header, Role.Search, Role.Settings, Role.Notice, Role.NeedLine, Role.Empty, Role.Entry, Role.Menu,
    Role.StateLine, Role.Cause, Role.Quote, Role.Check, Role.Job, Role.Footnote,
    Role.TargetChip, Role.Suggestion, Role.Tool, Role.ModelChip, Role.Send, Role.ModelLine, Role.Composer, Role.Field -> TypeRole.Body
}

/** Where it sits: on the first screen, one scroll or tap deeper, or in the "…" menu. */
enum class Place { FirstScreen, Deeper, Menu }

/** How it reads: its colour and glyph come from this, never from the view's own guess. */
enum class Tone {
    Plain, Good, Bad, Muted, NotLive, Paused, Accent, Waiting, Done, Closed,
    /** Fine itself, but something it uses is failing: calm, in the warn colour with a link glyph, never the failing red. */
    WaitingOn,
}

/** What tapping it does. The view maps each to a navigation or a call. */
enum class Act {
    None, OpenUnit, OpenApp, OpenSession, OpenProject, AskUnit, AskAbout, SetUp,
    Resume, Pause, ShowFile, Archive, Restore, Search, Settings, Compose, Reply, NewConversation,
    Allow, Deny, OpenConversations, OpenHistory, OpenNotes, OpenCost, OpenJob, OpenCheck, Back,
    Close, Reopen, Suggest, Attach, Commands, Talk, PickModel, Send,
    /** Opens a full view from Home: the element's `target` says which ("needs", "apps", "automations", "automations:notlive", "projects"). */
    OpenList,
    /** Pins the thing to Home, or takes it off ("Pin to Home", "Unpin from Home"). */
    Pin,
    /** Picks a filter chip on a full view; `target` is the value. */
    Filter,
}

/**
 * One thing on a screen. `text` is what it says; `detail` the quieter line under it; `caption`
 * a small label beside it ("Waiting for you", "Started 10:02"). `fact` names the one fact it
 * carries, so the tests can hold a screen to saying each fact once.
 */
data class SpecElement(
    val role: Role,
    val text: String,
    val fact: String,
    val place: Place = Place.FirstScreen,
    val detail: String = "",
    val caption: String = "",
    val tone: Tone = Tone.Plain,
    val group: String = "",
    val target: String = "",
    val act: Act = Act.None,
    val badge: Int = 0,
    val primary: Boolean = false,
    val enabled: Boolean = true,
    /** Never shown: which of the six App colours it wears (appTintIndex, R14). */
    val tint: Int = 0,
    /** Drawn quieter than its neighbours: an App stopped with its automation. A chosen
     *  Choice is `selected`. */
    val quiet: Boolean = false,
    val selected: Boolean = false,
    /** Pinned to Home: an App's row carries the pin mark. */
    val pinned: Boolean = false,
) {
    /** How its text is set: its weight comes from this (R15). */
    val type: TypeRole get() = typeOf(role)
}

data class Spec(val screen: String, val elements: List<SpecElement>) {
    fun of(role: Role) = elements.filter { it.role == role }
    fun first(role: Role) = elements.firstOrNull { it.role == role }
    fun group(g: String) = elements.filter { it.group == g }
    /** Every string a person reads. */
    val words: List<String> get() = elements.flatMap { listOf(it.text, it.detail, it.caption) }.filter { it.isNotBlank() }
}

// -- an App's colour --------------------------------------------------------------------------

/**
 * Which of the six App colours (appTints) an App wears: its rank in the alphabetical list of
 * every App's slug in the lab, modulo six, so six Apps never share a colour. The Mac does the
 * same (UI-RULES R14). A slug not in the list is ranked as if it were.
 */
fun appTintIndex(slug: String, allSlugs: Collection<String>): Int =
    (allSlugs + slug).filter { it.isNotBlank() }.distinct().sorted().indexOf(slug).coerceAtLeast(0) % 6

/** Every App's slug in the lab, for appTintIndex. */
fun appSlugs(units: List<LabUnit>): List<String> = units.filter { it.isApp }.map { it.slug.ifBlank { it.name } }

// -- an App whose automation is paused (Design-brief.md, 2026-12-13) --------------------------

/** How a pause reaches an App: open while its System is paused, stopped with it, paused on its own, or not at all. */
enum class AppPause { None, SystemPaused, StoppedWith, Paused }

fun appPause(a: LabUnit): AppPause = when {
    a.pausedWith != null -> AppPause.StoppedWith
    a.isPaused -> AppPause.Paused
    a.system_paused != null -> AppPause.SystemPaused
    else -> AppPause.None
}

/** The System's name as the App shows it. */
fun appPauseSystem(a: LabUnit): String = a.pausedWith?.let { it.name.ifBlank { it.slug } } ?: a.system_paused?.let { it.name.ifBlank { it.slug } }.orEmpty()

/** The System to resume for it: the one it was paused with, else the App itself. */
fun appPauseResumeRef(a: LabUnit): String = a.pausedWith?.ref?.takeIf { it.isNotBlank() } ?: a.ref

/** The tile's line (the Mac says the same): "Meme hunter is paused", "Paused with Meme hunter", "Paused", or "". */
fun appPauseLine(a: LabUnit): String = when (appPause(a)) {
    AppPause.SystemPaused -> "${appPauseSystem(a)} is paused"
    AppPause.StoppedWith -> "Paused with ${appPauseSystem(a)}"
    AppPause.Paused -> "Paused"
    AppPause.None -> ""
}

// -- words about time -------------------------------------------------------------------------

internal fun millis(iso: String?): Long? = runCatching { Instant.parse(iso.orEmpty()).toEpochMilli() }.getOrNull()

/** "3 minutes", "5 hours", "13 days", or "" under a minute or in the future: no number is honest then. */
fun durationWords(iso: String?, now: Long): String {
    val t = millis(iso) ?: return ""
    val s = (now - t) / 1000
    fun n(v: Long, one: String) = "$v $one${if (v == 1L) "" else "s"}"
    return when {
        s < 60 -> ""
        s < 3600 -> n(s / 60, "minute")
        s < 3600 * 48 -> n(s / 3600, "hour")
        else -> n(s / 86400, "day")
    }
}

/** "3m ago", "2h ago", "13 days ago", "just now" (also for a time ahead of this clock). */
fun agoWords(iso: String?, now: Long): String {
    val t = millis(iso) ?: return ""
    val s = (now - t) / 1000
    return when {
        s < 60 -> "just now"
        s < 3600 -> "${s / 60}m ago"
        s < 3600 * 48 -> "${s / 3600}h ago"
        else -> "${s / 86400} days ago"
    }
}

/** "today 09:30", "yesterday 18:46", "30 November": when something began, for "since …" (as the Mac says it). */
fun whenWords(iso: String?, now: Long, zone: ZoneId): String {
    val t = millis(iso) ?: return ""
    val at = Instant.ofEpochMilli(t).atZone(zone)
    val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
    val day = at.toLocalDate()
    val clock = at.format(DateTimeFormatter.ofPattern("HH:mm", Locale.UK))
    return when {
        !day.isBefore(today) -> "today $clock"
        day == today.minusDays(1) -> "yesterday $clock"
        else -> at.format(DateTimeFormatter.ofPattern("d MMMM", Locale.UK))
    }
}

/** "13:57": the clock alone, for a list already grouped by day. */
fun clockWords(iso: String?, zone: ZoneId): String {
    val t = millis(iso) ?: return ""
    return Instant.ofEpochMilli(t).atZone(zone).format(DateTimeFormatter.ofPattern("HH:mm", Locale.UK))
}

/** Times that always say the day: "today 13:25", "yesterday 01:47", "3 Dec" (and the year when it differs). */
fun dayTimeWords(iso: String?, now: Long, zone: ZoneId): String {
    val t = millis(iso) ?: return ""
    val at = Instant.ofEpochMilli(t).atZone(zone)
    val today = Instant.ofEpochMilli(now).atZone(zone).toLocalDate()
    val day = at.toLocalDate()
    val clock = at.format(DateTimeFormatter.ofPattern("HH:mm", Locale.UK))
    return when {
        !day.isBefore(today) -> "today $clock"
        day == today.minusDays(1) -> "yesterday $clock"
        day.year == today.year -> at.format(DateTimeFormatter.ofPattern("d MMM", Locale.UK))
        else -> at.format(DateTimeFormatter.ofPattern("d MMM yyyy", Locale.UK))
    }
}

/** "at 13:57", "yesterday at 01:47", "on 3 Dec": a time inside a sentence. */
fun atWords(iso: String?, now: Long, zone: ZoneId): String {
    val w = dayTimeWords(iso, now, zone)
    return when {
        w.isEmpty() -> ""
        w.startsWith("today ") -> "at " + w.removePrefix("today ")
        w.startsWith("yesterday ") -> "yesterday at " + w.removePrefix("yesterday ")
        else -> "on $w"
    }
}

/** "Sunday, 13 December". */
fun dateLine(now: Long, zone: ZoneId): String =
    Instant.ofEpochMilli(now).atZone(zone).format(DateTimeFormatter.ofPattern("EEEE, d MMMM", Locale.UK))

fun greetingWords(now: Long, zone: ZoneId): String = when (Instant.ofEpochMilli(now).atZone(zone).hour) {
    in 4..11 -> "Good morning"
    in 12..17 -> "Good afternoon"
    else -> "Good evening"
}

fun moneyWords(dollars: Double): String = if (dollars < 0.005) "$0" else "$" + String.format(Locale.US, "%.2f", dollars)

// -- words about a check ----------------------------------------------------------------------

private val verbs = setOf(
    "wrote", "writes", "written", "ran", "runs", "run", "is", "are", "was", "were", "has", "have", "had",
    "answers", "answered", "answer", "changed", "changes", "updated", "updates", "grew", "grows", "logged",
    "logs", "reconciled", "collected", "checked", "responds", "responded", "returns", "returned", "sent",
    "sends", "posted", "posts", "got", "gets", "made", "makes", "stays", "stayed", "keeps", "did", "does",
    "exists", "listens", "replies", "replied", "finished", "finishes", "completed", "completes", "started",
    "starts", "produced", "produces", "saved", "saves", "fetched", "fetches", "received", "receives",
    "moved", "moves", "traded", "trades", "scanned", "scans", "stored", "stores", "can", "should", "must",
    "will", "beat", "beats", "heard", "hears", "showed", "shows", "came", "comes", "read", "reads",
)

/** What a check's sentence is about: "The launch stream wrote to its log…" is "Launch stream". */
fun checkSubject(sentence: String?): String? {
    val words = sentence?.trim()?.trimEnd('.')?.split(Regex("\\s+"))?.filter { it.isNotBlank() } ?: return null
    var start = 0
    if (words.isNotEmpty() && words[0].lowercase() in setOf("the", "a", "an", "its", "every")) start = 1
    val subject = mutableListOf<String>()
    for (w in words.drop(start)) {
        if (w.lowercase().trim(',', ';') in verbs) break
        subject += w
    }
    if (subject.isEmpty() || subject.size > 5 || subject.size == words.size - start) return null
    return subject.joinToString(" ").replaceFirstChar { it.uppercase() }
}

private fun plural(subject: String): Boolean {
    val last = subject.substringAfterLast(' ').lowercase()
    return last.endsWith("s") && !last.endsWith("ss") && !last.endsWith("us") && !last.endsWith("is")
}

/** The pulse a failing System has, or one built from its worst check when the server sent none. */
fun pulseOf(u: LabUnit): LabPulse? {
    u.pulse?.let { return it }
    val h = healthOf(u.state)
    if (h != Health.Broken && h != Health.AtRisk) return null
    val w = worstPromise(u) ?: return null
    return LabPulse("failing", "Failing", since = w.state?.since, promise = w.says.ifBlank { null })
}

/** What the failing check means, in the words of its pulse: "silent", "not running". */
private fun problemWord(p: LabPulse): String = when (p.text) {
    "Nothing new" -> "silent"
    "Not running" -> "not running"
    "Not answering" -> "not answering"
    else -> "failing"
}

/** "Launch stream is silent": the headline of a Needs-you card. */
fun problemHeadline(p: LabPulse, name: String): String {
    val subject = checkSubject(p.promise)
    val word = problemWord(p)
    return if (subject != null) "$subject ${if (plural(subject)) "are" else "is"} $word"
    else if (word == "failing") "A check on $name is failing" else "$name is $word"
}

/** "Launch stream silent since yesterday 18:46": the System page's state line. */
fun problemStateLine(p: LabPulse, now: Long, zone: ZoneId): String {
    val subject = checkSubject(p.promise)
    val word = problemWord(p)
    val head = if (subject != null) "$subject $word" else if (word == "failing") "A check is failing" else word.replaceFirstChar { it.uppercase() }
    val at = whenWords(p.at ?: p.since, now, zone)
    return if (at.isBlank()) head else "$head since $at"
}

/** "Meme hunter's launch stream is silent": what /fix names. */
fun problemPhrase(p: LabPulse, name: String): String {
    val subject = checkSubject(p.promise)
    val word = problemWord(p)
    return if (subject != null) "$name's ${subject.replaceFirstChar { it.lowercase() }} ${if (plural(subject)) "are" else "is"} $word"
    else "$name is $word"
}

/** "Why is the launch stream silent?": the question "Ask about this" fills in. */
fun problemQuestion(p: LabPulse, name: String): String {
    val subject = checkSubject(p.promise)
    val word = problemWord(p)
    return if (subject != null) "Why ${if (plural(subject)) "are" else "is"} the ${subject.replaceFirstChar { it.lowercase() }} $word?"
    else "What is wrong with $name?"
}

/** "Its stream job has stopped." with "The job runs outside Bench…" when Bench only watches it. */
fun stoppedWords(stopped: List<LabPart>, withReach: Boolean): String {
    if (stopped.isEmpty()) return ""
    val names = stopped.map { it.label.replaceFirstChar { c -> c.lowercase() } }
    val head = if (names.size == 1) "Its ${names[0]} job has stopped."
    else "Its ${names.dropLast(1).joinToString(", ")} and ${names.last()} jobs have stopped."
    if (!withReach || stopped.any { !it.isWatched }) return head
    return head + if (stopped.size == 1) " The job runs outside Bench, so Bench cannot restart it."
    else " They run outside Bench, so Bench cannot restart them."
}

/** "Vault", "Vault and Feed", "Vault, Feed and Mail". */
fun plainList(names: List<String>): String = when (names.size) {
    0 -> ""
    1 -> names[0]
    else -> names.dropLast(1).joinToString(", ") + " and " + names.last()
}

/** "Waiting on Vault": the state line and the row's pulse of an automation whose dependency fails. */
fun waitingWords(u: LabUnit): String {
    val names = u.waiting_on.map { it.name.ifBlank { it.slug } }.filter { it.isNotBlank() }
    return if (names.isEmpty()) "Waiting on something it uses" else "Waiting on ${plainList(names)}"
}

/** "Vault, which it uses, is failing.": the cause on its page. */
fun waitingCause(u: LabUnit): String {
    val names = u.waiting_on.map { it.name.ifBlank { it.slug } }.filter { it.isNotBlank() }
    return when (names.size) {
        0 -> "Something it uses is failing."
        1 -> "${names[0]}, which it uses, is failing."
        else -> "${plainList(names)}, which it uses, are failing."
    }
}

/** A row's pulse: "Book reconciled 3m ago", "Nothing new for 13 days", or what Bench knows instead. */
fun pulseLine(u: LabUnit, now: Long): Pair<String, Tone> {
    if (u.isPaused) {
        val r = u.paused?.reason?.trim()?.trimEnd('.').orEmpty()
        return (if (r.isEmpty()) "Paused" else "Paused: $r") to Tone.Paused
    }
    // Its own stopped job comes first: that one is its own to fix.
    if (u.isWaiting && u.parts.none { it.isDown }) return waitingWords(u) to Tone.WaitingOn
    val p = pulseOf(u)
    if (p != null) {
        if (p.failing) {
            val d = durationWords(p.at ?: p.since, now)
            return (if (d.isEmpty()) p.text else "${p.text} for $d") to Tone.Bad
        }
        val ago = p.at?.let { agoWords(it, now) }.orEmpty()
        return (if (ago.isEmpty()) p.text else "${p.text} $ago") to Tone.Good
    }
    u.parts.firstOrNull { it.isDown }?.let { return "${it.label} stopped" to Tone.Bad }
    return when {
        u.promises.isEmpty() -> "No checks yet" to Tone.Muted
        healthOf(u.state) == Health.Kept -> "All checks passing" to Tone.Good
        else -> "Not checked yet" to Tone.Muted
    }
}

/** What a draft still needs, as one line: the first of the three steps not done. */
fun draftLine(u: LabUnit): String = when {
    u.parts.isEmpty() -> "Nothing to run yet"
    u.promises.isEmpty() -> "No check that it works yet"
    else -> "Waiting for your approval"
}

/** The glyph tone of a System on a row. */
fun unitTone(u: LabUnit): Tone = when {
    u.isDraft -> Tone.NotLive
    u.isPaused -> Tone.Paused
    u.parts.any { it.isDown } -> Tone.Bad
    u.isWaiting -> Tone.WaitingOn
    pulseOf(u)?.failing == true -> Tone.Bad
    u.pulse?.state == "ok" || healthOf(u.state) == Health.Kept -> Tone.Good
    else -> Tone.Muted
}

// -- words about a job's rhythm and state (the Mac says the same: LabWords.swift) --------------

/** "Every 15 minutes", "Every hour", "Daily at 06:07", "Mondays at 06:40", or "On a schedule". */
fun cronWords(c: String): String {
    val f = c.trim().split(Regex("\\s+"))
    if (f.size != 5) return "On a schedule"
    val (min, hour, dom, mon, dow) = f
    val days = mapOf("0" to "Sundays", "1" to "Mondays", "2" to "Tuesdays", "3" to "Wednesdays", "4" to "Thursdays", "5" to "Fridays", "6" to "Saturdays", "7" to "Sundays")
    fun two(s: String) = if (s.length == 1) "0$s" else s
    if (hour == "*" && dom == "*" && mon == "*" && dow == "*") {
        if (min.startsWith("*/")) min.drop(2).toIntOrNull()?.let { n -> return if (n == 1) "Every minute" else "Every $n minutes" }
        if (min.contains(",")) {
            val k = min.split(",").size
            return if (60 % k == 0) "Every ${60 / k} minutes" else "$k times an hour"
        }
        return "Every hour"
    }
    if (hour.startsWith("*/") && dom == "*" && mon == "*" && dow == "*") hour.drop(2).toIntOrNull()?.let { n -> return "Every $n hours" }
    if (hour.toIntOrNull() != null && min.toIntOrNull() != null && dom == "*" && mon == "*") {
        val at = "${two(hour)}:${two(min)}"
        if (dow == "*") return "Daily at $at"
        days[dow]?.let { return "$it at $at" }
    }
    return "On a schedule"
}

/** What starts an agent's run, as the end of "Runs when …". */
fun wakeWords(wake: String): String = when (wake) {
    "promise_broken" -> "a check fails"
    "promise_at_risk" -> "a check is close to failing"
    "part_crashed" -> "a job stops"
    "part_failed" -> "a job fails"
    "takeover_failed" -> "Bench cannot take over a job"
    "dependency_broken" -> "something it uses fails"
    else -> "something happens"
}

/** "Every 2 minutes", "Daily at 06:07", "Always on". */
private fun cadence(p: LabPart): String {
    val every = p.every?.trim().orEmpty()
    if (every.isNotEmpty()) {
        val m = Regex("^(\\d+)\\s*(s|m|min|h|d)$").find(every) ?: return "Every $every"
        val n = m.groupValues[1].toInt()
        val unit = mapOf("s" to "second", "m" to "minute", "min" to "minute", "h" to "hour", "d" to "day")[m.groupValues[2]]!!
        return if (n == 1) "Every $unit" else "Every $n ${unit}s"
    }
    if (!p.cron.isNullOrBlank()) return cronWords(p.cron)
    return "Always on"
}

/**
 * How a job runs, as one line: "Every 2 minutes", "Always on"; an agent's "Runs every 15 minutes",
 * "Runs daily at 06:00", "Runs when a check fails"; a one-off's "Runs once".
 */
fun partRhythm(p: LabPart): String = when {
    p.isAgent && !p.wake.isNullOrBlank() -> "Runs when ${wakeWords(p.wake)}"
    p.isAgent -> "Runs " + cadence(p).replaceFirstChar { it.lowercase() }
    p.isOneOff -> "Runs once"
    else -> cadence(p)
}

/**
 * Where a job stands, in a few words. An agent: "Running now", "Held", "Last ran 3m ago, ended
 * well", "Last ran 3m ago, failed", "Not run yet". A one-off: "Running", "Done", "Failed (exit 3)".
 * Any other job: "Running", "Stopped", "Not seen yet".
 */
fun partStatus(p: LabPart, now: Long): String {
    val st = p.state
    if (p.isAgent) return when (st?.status) {
        "up" -> "Running now"
        "down" -> "Held"
        "idle" -> {
            val ago = agoWords(st.last_run, now)
            val end = when (st.last_result) { "ok" -> ", ended well"; "failed" -> ", failed"; else -> "" }
            if (ago.isEmpty()) "Not run yet" else "Last ran $ago$end"
        }
        else -> "Not seen yet"
    }
    if (p.isOneOff) return when (st?.status) {
        "up", "running" -> "Running"
        "done" -> "Done"
        "failed" -> st.last_exit?.let { "Failed (exit $it)" } ?: "Failed"
        else -> "Not run yet"
    }
    return when (st?.status) { "up" -> "Running"; "down" -> "Stopped"; else -> "Not seen yet" }
}

/** A job's tone: red when it stopped or failed, green while it runs or after it ended well, quiet otherwise. */
fun partTone(p: LabPart): Tone = when {
    p.isDown || p.isFailed -> Tone.Bad
    p.isHeld -> Tone.Muted
    p.isUp || p.state?.status == "running" || p.state?.status == "done" -> Tone.Good
    p.isAgent && p.state?.last_result == "ok" -> Tone.Good
    else -> Tone.Muted
}

/**
 * Server text a person may read as it is: no Bench term, no path, no command. Anything else
 * gives "" and the caller says it without the reason. The spec tests hold every state to the
 * full rules; this is the same idea for words that come from the server at run time.
 */
fun plainOrEmpty(text: String?): String {
    val t = text?.trim()?.trimEnd('.').orEmpty()
    if (t.isEmpty()) return ""
    val banned = Regex("(?i)(?<![A-Za-z0-9_])(promise|promises|kept|broken|at risk|part|parts|observed|operator|draft|runbook|manifest|degraded|inbox|unit|units)(?![A-Za-z0-9_])")
    val cased = Regex("(?<![A-Za-z0-9_])(Lab|System|Systems|Unit|Units|Resource)(?![A-Za-z0-9_])")
    val raw = listOf("CLAUDE_CONFIG_DIR", "/login", "run claude", "~/", ".json", ".log", ".yaml", "changed ", "http://", "https://", "state/", "null", "NaN", "`", "=", "/")
    if (banned.containsMatchIn(t) || cased.containsMatchIn(t) || raw.any { t.contains(it) }) return ""
    if (Regex("\\b(?=[0-9a-f]*\\d)(?=[0-9a-f]*[a-f])[0-9a-f]{7,40}\\b").containsMatchIn(t)) return ""
    return t
}
