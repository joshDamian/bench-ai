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
    Back, Menu, MenuItem, Name, StateLine, Cause, Quote, AppButton,
    Conversation, Check, Job, Tile, Setup, SetupStep, Footnote,
    TargetChip, Suggestion, Tool, ModelChip, Send, ModelLine,
    Composer,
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
    Role.Primary, Role.Secondary, Role.Back, Role.MenuItem, Role.AppButton -> TypeRole.Label
    Role.Section, Role.Setup -> TypeRole.Section
    Role.Header, Role.Search, Role.Settings, Role.Notice, Role.NeedLine, Role.Empty, Role.Menu,
    Role.StateLine, Role.Cause, Role.Quote, Role.Check, Role.Job, Role.Footnote,
    Role.TargetChip, Role.Suggestion, Role.Tool, Role.ModelChip, Role.Send, Role.ModelLine, Role.Composer -> TypeRole.Body
}

/** Where it sits: on the first screen, one scroll or tap deeper, or in the "…" menu. */
enum class Place { FirstScreen, Deeper, Menu }

/** How it reads: its colour and glyph come from this, never from the view's own guess. */
enum class Tone { Plain, Good, Bad, Muted, NotLive, Paused, Accent, Waiting, Done, Closed }

/** What tapping it does. The view maps each to a navigation or a call. */
enum class Act {
    None, OpenUnit, OpenApp, OpenSession, OpenProject, AskUnit, AskAbout, SetUp,
    Resume, Pause, ShowFile, Archive, Restore, Search, Settings, Compose, Reply, NewConversation,
    Allow, Deny, OpenConversations, OpenHistory, OpenNotes, OpenCost, OpenJob, OpenCheck, Back,
    Close, Reopen, Suggest, Attach, Commands, Talk, PickModel, Send,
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

// -- words about time -------------------------------------------------------------------------

private fun millis(iso: String?): Long? = runCatching { Instant.parse(iso.orEmpty()).toEpochMilli() }.getOrNull()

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

/** A row's pulse: "Book reconciled 3m ago", "Nothing new for 13 days", or what Bench knows instead. */
fun pulseLine(u: LabUnit, now: Long): Pair<String, Tone> {
    if (u.isPaused) {
        val r = u.paused?.reason?.trim()?.trimEnd('.').orEmpty()
        return (if (r.isEmpty()) "Paused" else "Paused: $r") to Tone.Paused
    }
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
    pulseOf(u)?.failing == true || u.parts.any { it.isDown } -> Tone.Bad
    u.pulse?.state == "ok" || healthOf(u.state) == Health.Kept -> Tone.Good
    else -> Tone.Muted
}
