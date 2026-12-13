package ai.bench.app.ui.lab

import ai.bench.app.data.LabEvent
import ai.bench.app.data.LabLinkRef
import ai.bench.app.data.LabLinks
import ai.bench.app.data.LabPause
import ai.bench.app.data.LabPauseWith
import ai.bench.app.data.LabSystemPaused
import ai.bench.app.data.LabPart
import ai.bench.app.data.LabPartState
import ai.bench.app.data.LabPulse
import ai.bench.app.data.Pin
import ai.bench.app.data.lab.HomeProject
import ai.bench.app.data.LabStore
import ai.bench.app.data.LabUnit
import ai.bench.app.data.LabWaitRef
import ai.bench.app.data.ServerClock
import ai.bench.app.data.Session
import ai.bench.app.data.SessionEvent
import ai.bench.app.data.Approval
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import ai.bench.app.data.UnitContextSummary
import android.content.Context
import android.content.pm.ApplicationInfo
import java.time.Instant

// Debug builds only: conversations shown on a System and its Conversations screen without
// starting any, so the open-conversation states can be seen and photographed on a device
// whose server has no provider signed in. Started with
//   adb shell am start -n ai.bench.app/.MainActivity --ez lab_preview true
// and ended with --ez lab_preview false. A release build ignores it.

object LabPreview {
    @Volatile var on: Boolean = false
    fun active(context: Context) = on && (context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0
    fun isPreview(id: String) = id.startsWith(PREFIX)
    const val PREFIX = "preview-"
    /** How many of the made-up Apps a pause reaches (2, 1 or 0), for photographing Home's Apps: `--ei lab_preview_paused 1`. */
    @Volatile var appsPaused: Int = 2

    /** Lays the made-up states over the lab while preview is on (and only in a debug build). */
    fun install(context: Context) {
        val on = active(context)
        LabStore.preview = if (on) ::previewUnit else null
        LabStore.previewEvents = if (on) ::previewEvents else null
        LabStore.previewLab = if (on) ::previewLab else null
        LabStore.previewPins = if (on) ::previewPins else null
    }
}

/** The automation the preview turns into one that waits: it uses the really failing Meme hunter. */
const val PREVIEW_WAITER = "hyperliquid-trader"

/**
 * The same made-up states as the Mac's (DevPreview.swift): Hyperliquid trader waits on Meme
 * hunter, and has an agent that runs every 15 minutes, one that runs when something it uses
 * fails, and a one-off that failed with exit code 3.
 */
fun previewUnit(u: LabUnit): LabUnit {
    if (u.slug != PREVIEW_WAITER || u.isPaused || u.isDraft) return u
    val tail = listOf(
        "Backfilling prices from 2026-11-01",
        "Fetched 2,880 candles for BTC",
        "Fetched 2,880 candles for ETH",
        "Fetching candles for SOL",
        "Error: the exchange answered 429 Too Many Requests",
        "Gave up after 5 tries",
    ).joinToString("\n")
    val made = listOf(
        LabPart(name = "review", kind = "agent", title = "Morning review", every = "15m", prompt = "Look over the book and say what changed.",
            state = LabPartState(status = "idle", detail = "", last_run = ago(3), last_result = "ok", ended_at = ago(1), next_run = ago(-12))),
        LabPart(name = "fixer", kind = "agent", title = "Fixer", wake = "dependency_broken", prompt = "Find out what broke and say what to do.",
            state = LabPartState(status = "idle", detail = "")),
        LabPart(name = "backfill", kind = "job", title = "Backfill prices",
            state = LabPartState(status = "failed", detail = "", last_exit = 3, tail = tail, started_at = ago(46), ended_at = ago(40))),
    )
    return u.copy(
        state = "degraded", attention = 2,
        waiting_on = listOf(LabWaitRef(slug = "meme-hunter", name = "Meme hunter")),
        pulse = LabPulse("failing", "Waiting on Meme hunter", since = ago(60 * 24 * 13)),
        parts = u.parts.filter { p -> made.none { it.name == p.name } } + made,
    )
}

/** A whole made-up lab, shaped like the test server's, for a device that cannot reach it. */
fun previewLab(): List<LabUnit> = previewLabAll().let { all ->
    // Fewer paused: Textile Stitch bot (and Stitch board) stays paused at 1; nothing is at 0.
    val unpause = when (LabPreview.appsPaused) { 0 -> setOf("hyperfx-simplex-node", "hyperfx-portal", "textile-stitch-bot", "stitch-board"); 1 -> setOf("hyperfx-simplex-node", "hyperfx-portal"); else -> emptySet() }
    all.map { u -> if (u.slug !in unpause) u else u.copy(paused = null, system_paused = null, state = "kept") }
}

private fun previewLabAll(): List<LabUnit> {
    fun check(name: String, says: String, state: String, since: Long) = ai.bench.app.data.LabPromise(name = name, says = says, severity = "high",
        state = ai.bench.app.data.LabPromiseState(state = state, since = ago(since), checked_at = ago(1)))
    fun part(name: String, title: String?, status: String, every: String? = null, kind: String = "observed") =
        LabPart(name = name, kind = kind, title = title, every = every, state = LabPartState(status = status, since = ago(60 * 30)))
    fun sys(slug: String, name: String, area: String, purpose: String, pulse: LabPulse?, state: String, promises: List<ai.bench.app.data.LabPromise>, parts: List<LabPart>, stage: String = "live") =
        LabUnit(id = slug, slug = slug, kind = "system", stage = stage, name = name, area = area, purpose = purpose, state = state, pulse = pulse, promises = promises, parts = parts)
    fun link(slug: String, name: String) = LabLinkRef(ref = slug, found = true, id = slug, slug = slug, name = name, kind = "app", stage = "live")
    val stream = "The launch stream wrote to its log in the last 15 minutes"
    return listOf(
        sys("meme-hunter", "Meme hunter", "Money", "Scans meme launches, grades public callers and trades small under written rules.",
            LabPulse("failing", "Nothing new", at = ago(60 * 24 * 13), promise = stream), "broken",
            listOf(check("stream-alive", stream, "broken", 60 * 24 * 13), check("scanning", "The scanner ran in the last 10 minutes", "kept", 60 * 16)),
            listOf(part("tick", "Scanner", "up", "2m"), part("stream", null, "down"))).copy(links = LabLinks(apps = listOf(link("meme-dashboard", "Meme dashboard")))),
        sys("hyperliquid-trader", "Hyperliquid trader", "Money", "Trades the Hyperliquid book under written limits and reconciles it every few minutes.",
            LabPulse("ok", "Book reconciled", at = ago(2)), "kept",
            listOf(check("book", "The book was reconciled in the last 15 minutes", "kept", 60 * 20)), listOf(part("trader", "Trader", "up", "5m"))),
        sys("research-manager", "Research manager", "Work", "Keeps the research goals moving.", LabPulse("ok", "Goals checked", at = ago(8)), "kept",
            listOf(check("goals", "The goals were checked in the last hour", "kept", 60 * 5)), listOf(part("goals", "Goals", "up", "1h"))),
        sys("melee-farm", "Melee farm", "Work", "Runs the melee rounds.", LabPulse("ok", "Round ran", at = ago(50)), "kept",
            listOf(check("round", "A round ran in the last 2 hours", "kept", 60 * 9)), listOf(part("round", "Round", "up", "1h"))),
        sys("weekly-report", "Weekly report", "Work", "Writes the Monday summary.", LabPulse("ok", "Report sent", at = ago(60 * 30)), "kept",
            listOf(check("sent", "The report went out this week", "kept", 60 * 30)), listOf(part("report", "Report", "up", "1d"))),
        sys("price-feed", "Price feed", "Money", "Keeps the price tables fresh.", LabPulse("ok", "Prices updated", at = ago(1)), "kept",
            listOf(check("fresh", "Prices are under 5 minutes old", "kept", 60 * 3)), listOf(part("feed", "Feed", "up", "1m"))),
        sys("backup-runner", "Backup runner", "Lab", "Copies the lab's data off this machine each night.",
            LabPulse("failing", "Last backup failed", at = ago(60 * 6)), "broken",
            listOf(check("nightly", "A backup finished in the last 26 hours", "broken", 60 * 6)), listOf(part("backup", "Backup", "up", "1d"))),
        sys("log-pruner", "Log pruner", "Lab", "Clears old logs so the disk stays free.", LabPulse("ok", "Logs pruned", at = ago(25)), "kept",
            listOf(check("disk", "The disk has room", "kept", 60 * 12)), listOf(part("prune", "Prune", "up", "1h"))),
        sys("paper-archive", "Paper archive", "Lab", "Files the papers the research manager finds.", LabPulse("ok", "Papers filed", at = ago(95)), "kept",
            listOf(check("filed", "New papers were filed today", "kept", 60 * 12)), listOf(part("file", "Filing", "up", "6h"))),
        sys("delphi-agent", "Delphi agent", "Work", "Answers forecasting questions.", null, "unknown",
            listOf(check("answers", "A question was answered this week", "kept", 60)), listOf(part("answer", "Answering", "up", "1h")), stage = "draft"),
        sys("digest-writer", "Digest writer", "Work", "Writes a short daily digest.", null, "unknown",
            listOf(check("digest", "A digest went out today", "kept", 60)), listOf(part("write", "Writing", "up", "1d")), stage = "draft"),
        sys("calendar-sync", "Calendar sync", "Work", "Keeps the calendars in step.", null, "unknown", emptyList(), emptyList(), stage = "draft"),
        sys("receipt-scanner", "Receipt scanner", "Money", "Reads the receipts in the inbox.", null, "unknown", emptyList(), listOf(part("scan", "Scan", "up", "1h")), stage = "draft"),
        // A pause that reaches Apps (the Mac's LabPreviewStates has the same): HyperFX Simplex node
        // is paused with its App kept open; Textile Stitch bot is paused with its App stopped too.
        sys("hyperfx-simplex-node", "HyperFX Simplex node", "Money", "Prices FX quotes and keeps its inventory in its band.", null, "paused",
            listOf(check("quotes", "Quotes were priced in the last 5 minutes", "kept", 60 * 30)), listOf(part("quoter", "Quoter", "down", "1m", kind = "schedule")))
            .copy(paused = LabPause(at = ago(120), by = "person", reason = "Moving it to the new box."), links = LabLinks(apps = listOf(link("hyperfx-portal", "HyperFX portal")))),
        sys("textile-stitch-bot", "Textile Stitch bot", "Money", "Makes a market for cNGN on Textile.", null, "paused",
            listOf(check("band", "Inventory stayed in its band", "kept", 60 * 30)), listOf(part("maker", "Market maker", "down", kind = "service")))
            .copy(paused = LabPause(at = ago(45), by = "person", reason = ""), links = LabLinks(apps = listOf(link("stitch-board", "Stitch board")))),
        LabUnit(id = "hyperfx-portal", slug = "hyperfx-portal", kind = "app", stage = "live", name = "HyperFX portal", owner = "hyperfx-simplex-node", state = "kept",
            system_paused = LabSystemPaused(id = "hyperfx-simplex-node", slug = "hyperfx-simplex-node", name = "HyperFX Simplex node", at = ago(120), reason = "Moving it to the new box.")),
        LabUnit(id = "stitch-board", slug = "stitch-board", kind = "app", stage = "live", name = "Stitch board", owner = "textile-stitch-bot", state = "paused",
            paused = LabPause(at = ago(45), by = "person", reason = "Paused with Textile Stitch bot.", with = LabPauseWith(id = "textile-stitch-bot", slug = "textile-stitch-bot", name = "Textile Stitch bot"))),
        LabUnit(id = "vault", slug = "vault", kind = "app", stage = "live", name = "Vault", state = "kept"),
        *listOf("Atlas", "Charts", "Journal", "Mailroom", "Research notes and reading list", "Photos", "Recipes", "Tickets").map { n ->
            val slug = n.lowercase().substringBefore(' ')
            LabUnit(id = slug, slug = slug, kind = "app", stage = "live", name = n, state = "kept")
        }.toTypedArray(),
        LabUnit(id = "meme-dashboard", slug = "meme-dashboard", kind = "app", stage = "live", name = "Meme dashboard", owner = "meme-hunter", state = "kept"),
        LabUnit(id = "trading-kb", slug = "trading-kb", kind = "resource", stage = "live", name = "Trading knowledge base", state = "unknown"),
    )
}

/** Made-up pins: the Vault App, the Research manager automation and the josh-portfolio project. */
fun previewPins(): List<Pin> = listOf(
    Pin("unit", "vault", ago(60 * 48)),
    Pin("unit", "research-manager", ago(60 * 24)),
    Pin("project", "pv-josh-portfolio", ago(60 * 12)),
)

/**
 * The same made-up code as the Mac's preview: twelve projects, three busy (meme-hunter has a change
 * that fails its checks, bench-ai one that waits for review, kron one in progress).
 */
fun previewProjects(): List<HomeProject> {
    val quiet = listOf("amebo-archive", "azza-whatsapp-bot", "josh-portfolio", "js-runner", "moments", "novara-mobileapp", "postcard-gallery", "research", "throwaway")
    return quiet.map { HomeProject("pv-$it", it) } + listOf(
        HomeProject("pv-meme-hunter", "meme-hunter", active = 1, failed = 1, lastAt = ago(20)),
        HomeProject("pv-bench-ai", "bench-ai", active = 1, review = 1, lastAt = ago(5)),
        HomeProject("pv-kron", "kron", active = 1, lastAt = ago(90)),
    ).sortedBy { it.name }
}

/** Made-up history for the waiting automation: a skipped run, the wait, a failed one-off, a quiet day. */
fun previewEvents(ref: String, list: List<LabEvent>): List<LabEvent> {
    if (ref != PREVIEW_WAITER && list.none { it.unit_id.contains(PREVIEW_WAITER) }) return list
    fun ev(id: Long, min: Long, kind: String, part: String = "", actor: String = "supervisor", data: Map<String, Any> = emptyMap()) = LabEvent(
        id = -id, at = ago(min), kind = kind, part = part, actor_kind = actor,
        data = buildJsonObject {
            data.forEach { (k, v) ->
                when (v) {
                    is Number -> put(k, JsonPrimitive(v))
                    is String -> put(k, JsonPrimitive(v))
                    is List<*> -> put(k, JsonArray(v.map { n -> buildJsonObject { put("name", JsonPrimitive(n.toString())) } }))
                    is Map<*, *> -> put(k, buildJsonObject { v.forEach { (a, b) -> put(a.toString(), JsonPrimitive(b as Number)) } })
                }
            }
        })
    val made = listOf(
        ev(1, 3, "part.done", "review", "schedule"),
        ev(2, 18, "part.skipped", "review", "schedule", mapOf("reason" to "Hyperliquid trader has spent \$5 of its \$5 daily cap today.")),
        ev(3, 40, "part.failed", "backfill", data = mapOf("exit_code" to 3)),
        ev(4, 60 * 5, "unit.degraded", data = mapOf("waiting_on" to listOf("Meme hunter"))),
        ev(5, 60 * 24 * 190, "events.summary", data = mapOf("total" to 12, "counts" to mapOf("part.started" to 8, "promise.kept" to 4))),
        ev(6, 60 * 24 * 191, "events.summary", data = mapOf("total" to 40, "counts" to mapOf("part.started" to 30, "promise.broken" to 2, "promise.kept" to 8))),
    )
    return (made + list).sortedByDescending { it.at }
}

private fun ago(min: Long) = Instant.ofEpochMilli(ServerClock.now() - min * 60_000).toString()

/** The real list with five made-up conversations added: one working, one waiting, one answered, two closed. */
fun withPreview(context: Context, list: List<Session>, unitId: String? = null): List<Session> {
    if (!LabPreview.active(context)) return list
    // The same made-up conversations as the Mac's (FakeConversations in ConversationsView.swift).
    val made = listOf(
        Session(id = LabPreview.PREFIX + "run", title = "Why was the proposal made three times?", status = "running", created_at = ago(4), updated_at = ago(1),
            unit_context = UnitContextSummary(true, 3, 20)),
        Session(id = LabPreview.PREFIX + "waiting", title = "Why is the launch stream silent?", status = "waiting", created_at = ago(38), updated_at = ago(30),
            last_said = "I can make the stream retry on that error and start it again. May I?",
            unit_context = UnitContextSummary(true, 3, 20)),
        Session(id = LabPreview.PREFIX + "done", title = "How did it do this week?", status = "idle", created_at = ago(60 * 14), updated_at = ago(60 * 13),
            last_said = "A quiet week: 41 signals, 6 paper trades, up a little.",
            unit_context = UnitContextSummary(true, 3, 20)),
        Session(id = LabPreview.PREFIX + "closed", title = "Change the max position to \$20", status = "idle", created_at = ago(60 * 24 * 10), updated_at = ago(60 * 24 * 10),
            archived_at = ago(60 * 24 * 10)),
        Session(id = LabPreview.PREFIX + "closed-2", title = "Set up the multichain recorder", status = "idle", created_at = ago(60 * 24 * 15), updated_at = ago(60 * 24 * 15),
            archived_at = ago(60 * 24 * 15)),
    ).map { it.copy(unit_id = unitId, model_id = "claude-opus-5-5") }
    made.forEach { previewSessions[it.id] = it }
    return made + list
}

/** The made-up conversations the list last showed, so one opens as a session without the server. */
private val previewSessions = java.util.concurrent.ConcurrentHashMap<String, Session>()

/**
 * A made-up conversation opened as any session is: the session, its transcript and any request
 * for a yes, the same as the Mac's (FakeConversations.events). Null for a real session.
 */
fun previewConversation(id: String): Triple<Session, List<SessionEvent>, List<Approval>>? {
    if (!LabPreview.on || !LabPreview.isPreview(id)) return null
    val s = previewSessions[id] ?: return null
    fun ev(n: Long, kind: String, data: JsonObject) = SessionEvent(n, id, kind, data, created_at = s.created_at)
    fun user(n: Long, text: String) = ev(n, "user", buildJsonObject { put("text", text) })
    fun tool(n: Long, tid: String, name: String, input: JsonObject) = ev(n, "assistant", buildJsonObject {
        put("content", JsonArray(listOf(buildJsonObject { put("type", "tool_use"); put("id", tid); put("name", name); put("input", input) })))
    })
    fun done(n: Long, tid: String) = ev(n, "tool_result", buildJsonObject { put("results", JsonArray(listOf(buildJsonObject { put("tool_use_id", tid); put("content", "ok") }))) })
    fun said(n: Long, lines: List<String>) = ev(n, "assistant", buildJsonObject {
        put("content", JsonArray(lines.map { buildJsonObject { put("type", "text"); put("text", it) } }))
    })
    fun result(n: Long) = ev(n, "result", buildJsonObject { put("is_error", false); put("duration_ms", 42000) })
    val read = buildJsonObject { put("file_path", "the stream log") }
    val events = when (id.removePrefix(LabPreview.PREFIX)) {
        "run" -> listOf(user(1, s.title), tool(2, "t1", "Read", buildJsonObject { put("file_path", "the proposals log") }), done(3, "t1"),
            tool(4, "t2", "Grep", buildJsonObject { put("pattern", "repost") }))
        "waiting" -> listOf(user(1, s.title), tool(2, "t1", "Read", read), done(3, "t1"), said(4, listOf(
            "The stream job stopped on 30 November at 02:14, after the websocket closed with a 1008 policy error. The job exits on that code instead of retrying, so it never came back.",
            "The scanner and the trader still run on their 2-minute schedule. Only the live launch feed is missing.",
            "I can make the stream retry on that code and start it again. That changes a job, so I need your approval.")))
        "done" -> listOf(user(1, s.title), tool(2, "t1", "Read", read), done(3, "t1"),
            said(4, listOf("A quiet week: 41 signals, 6 paper trades, up a little. The stream gap is the only problem.")), result(5))
        else -> listOf(user(1, s.title), tool(2, "t1", "Read", read), done(3, "t1"),
            said(4, listOf("Done. The trader now caps each position at \$20. I wrote the rule into the notes so the next conversation starts from it.")), result(5))
    }
    val approvals = if (id == LabPreview.PREFIX + "waiting") listOf(Approval(id = LabPreview.PREFIX + "approval", session_id = id, tool = "Bash",
        input = buildJsonObject { put("command", "bench part restart launch-stream") },
        title = "Meme hunter asks to change the Launch stream job",
        reason = "Retry when the websocket closes with 1008, then start the stream. Restarts and changes ask you first.")) else emptyList()
    return Triple(s, events, approvals)
}
