package ai.bench.app.data.lab

import ai.bench.app.data.Defaults
import ai.bench.app.data.LabEvent
import ai.bench.app.data.LabLinkRef
import ai.bench.app.data.LabLinks
import ai.bench.app.data.LabPart
import ai.bench.app.data.LabPartState
import ai.bench.app.data.LabPause
import ai.bench.app.data.LabPromise
import ai.bench.app.data.LabPromiseState
import ai.bench.app.data.LabPulse
import ai.bench.app.data.LabResult
import ai.bench.app.data.LabUnit
import ai.bench.app.data.LabWaitRef
import ai.bench.app.data.ModelInfo
import ai.bench.app.data.ProviderInfo
import ai.bench.app.data.Session
import ai.bench.app.data.UnitContextSummary
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import java.time.Instant
import java.time.ZoneId

// The state domain the spec tests walk. Each axis lists every value the brief names; the
// fixtures carry raw API values (paths, commits, check summaries, ids) on purpose, so a spec
// that leaks one fails R2.

/** Waiting: its own checks pass, but an automation it uses (Vault) is failing (the server's "degraded"). */
enum class HealthAxis { Ok, Failing, Unknown, Waiting }
enum class ConvAxis { None, Running, Waiting, Done, Closed }
enum class ProviderAxis { Ready, Fallback, None }

object Fx {
    val zone: ZoneId = ZoneId.of("UTC")
    val now: Long = Instant.parse("2026-12-13T09:41:00Z").toEpochMilli()
    fun iso(minutesAgo: Long): String = Instant.ofEpochMilli(now - minutesAgo * 60_000).toString()

    const val PATH = ".bench/units/meme-hunter.yaml"
    const val COMMIT = "c27c0002600fbaa675e3b202b0b8daf7b7ae4df4"
    const val HASH = "d9c6c2b57e1c6e8b00f13486d07e43125fb44424"
    const val SUMMARY = "trading/logs/meme-stream.log last changed 13.2d ago; the promise allows 15m."
    const val OK_SUMMARY = "trading/meme/state/last_scan.json changed 3.2m ago."
    const val MANIFEST = "schema: bench/unit@1\nkind: system\n"
    const val VAULT_ID = "01M9NF69KSVAULTKEEPERXXXX"

    /** Raw values no screen may show. */
    fun raw(u: LabUnit): Set<String> = setOf(PATH, COMMIT, HASH, SUMMARY, OK_SUMMARY, MANIFEST.trim(), u.id, u.key, "780", "meme.cli")

    private fun promise(name: String, says: String, state: String, summary: String, since: Long) = LabPromise(
        name = name, says = says, severity = "high",
        state = LabPromiseState(state = state, since = iso(since), checked_at = iso(1), passes = 780, failures = if (state == "broken") 3 else 0,
            result = LabResult(status = if (state == "broken") "fail" else "ok", summary = summary, facts = buildJsonObject { put("file", JsonPrimitive(PATH)) })),
    )

    private fun part(name: String, title: String?, status: String, every: String? = "2m", kind: String = "observed", spends: String? = null) =
        LabPart(name = name, kind = kind, says = "The $name pass.", every = every, spends = spends, title = title,
            state = LabPartState(status = status, detail = "Cron has the line \"meme.cli $name\"", pid = 4242, since = iso(60 * 30)))

    /**
     * A System on the axes. `full` gives it three checks and five jobs; empty gives it none.
     */
    fun system(
        name: String = "Meme hunter",
        slug: String = "meme-hunter",
        area: String = "Money",
        health: HealthAxis = HealthAxis.Ok,
        live: Boolean = true,
        paused: Boolean = false,
        full: Boolean = true,
        apps: List<String> = emptyList(),
        uses: List<String> = emptyList(),
    ): LabUnit {
        val failing = health == HealthAxis.Failing && live && !paused
        val unknown = health == HealthAxis.Unknown
        // The server marks only a live, unpaused automation as waiting.
        val waiting = health == HealthAxis.Waiting && live && !paused
        val checkState = when { unknown -> "unknown"; health == HealthAxis.Failing -> "broken"; else -> "kept" }
        val promises = if (!full) emptyList() else listOf(
            promise("stream-alive", "The launch stream wrote to its log in the last 15 minutes", checkState, if (checkState == "broken") SUMMARY else OK_SUMMARY, 60 * 24 * 13),
            promise("scanning", "The scanner ran in the last 10 minutes", if (unknown) "unknown" else "kept", OK_SUMMARY, 60 * 16),
            promise("caller", "The caller watcher is running", if (unknown) "unknown" else "kept", OK_SUMMARY, 60 * 16),
        )
        val parts = if (!full) emptyList() else listOf(
            part("tick", "Scanner", "up"),
            part("trade", "Trader", "up", spends = "money"),
            part("multichain", null, "up"),
            part("callers", "Caller watch", "up", every = null, kind = "service"),
            part("stream", null, if (health == HealthAxis.Failing) "down" else "up", every = null),
        )
        val pulse = when {
            !live || paused -> null
            waiting -> LabPulse("failing", "Waiting on Vault", since = iso(60 * 5))
            failing && full -> LabPulse("failing", "Nothing new", at = iso(60 * 24 * 13), promise = promises[0].says)
            (health == HealthAxis.Ok) && full -> LabPulse("ok", "Scanner ran", at = iso(3))
            else -> null
        }
        return LabUnit(
            id = "01M9NF69KS" + slug.uppercase().replace("-", "").take(14).padEnd(14, 'X'), slug = slug,
            key = "3c2a2af7-b2e1-48e9-9431-ca78034a7d08\u001f$PATH", kind = "system",
            stage = if (live) "live" else "draft", name = name,
            purpose = "Scans meme launches, grades public callers and trades small under written rules.",
            area = area, root = "trading", path = PATH, commit = COMMIT, git_hash = HASH, manifest = MANIFEST,
            state = when { paused -> "paused"; !live -> "unknown"; waiting -> "degraded"; else -> checkState },
            waiting_on = if (waiting) listOf(LabWaitRef(id = VAULT_ID, slug = "vault-keeper", name = "Vault")) else emptyList(),
            parts = parts, promises = promises,
            paused = if (paused) LabPause(at = iso(90), by = "person", reason = "Moving it to the new box.") else null,
            pulse = pulse,
            links = LabLinks(uses = uses.map { LabLinkRef(ref = it, found = true, slug = it, name = it) }, apps = apps.map { LabLinkRef(ref = it, found = true, slug = it, id = it, name = it) }),
        )
    }

    fun app(name: String, slug: String, owner: String = "") = LabUnit(id = slug, slug = slug, kind = "app", stage = "live", name = name, owner = owner, state = "kept", path = PATH, commit = COMMIT)
    /** An App left open while its System is paused: it names the System (the server's system_paused). */
    fun keptOpen(a: LabUnit, sys: LabUnit) = a.copy(system_paused = ai.bench.app.data.LabSystemPaused(id = sys.id, slug = sys.slug, name = sys.name, at = iso(90), reason = "Moving it to the new box."))
    /** An App paused together with its System (the server's paused.with). */
    fun pausedWith(a: LabUnit, sys: LabUnit) = a.copy(state = "paused", paused = LabPause(at = iso(90), by = "person", reason = "Paused with ${sys.name}.",
        with = ai.bench.app.data.LabPauseWith(id = sys.id, slug = sys.slug, name = sys.name)))
    fun knowledge(name: String, slug: String) = LabUnit(id = slug, slug = slug, kind = "resource", stage = "live", name = name, path = PATH)

    fun session(c: ConvAxis, id: String = "s-${c.name.lowercase()}", minutesAgo: Long = 20): Session? = when (c) {
        ConvAxis.None -> null
        else -> Session(
            id = id, title = when (c) { ConvAxis.Waiting -> "Why is the launch stream silent?"; ConvAxis.Running -> "Check the trader's book"; ConvAxis.Done -> "What did it do this week?"; else -> "Change the max position to \$20" },
            status = when (c) { ConvAxis.Waiting -> "waiting"; ConvAxis.Running -> "running"; else -> "idle" },
            archived_at = if (c == ConvAxis.Closed) iso(60 * 24 * 10) else null,
            created_at = iso(minutesAgo + 30), updated_at = iso(minutesAgo),
            last_said = if (c == ConvAxis.Waiting) "I can make it retry and restart. May I?" else "Done. Nothing else to change.",
            unit_context = UnitContextSummary(notes = true, checks = 3, events = 20),
        )
    }

    fun providers(p: ProviderAxis): List<ProviderInfo> {
        val claude = ProviderInfo("claude", "Claude", enabled = true, ready = p == ProviderAxis.Ready, reason = if (p == ProviderAxis.Ready) null else "not signed in",
            models = listOf(ModelInfo("opus", "Opus 5.5"), ModelInfo("sonnet", "Sonnet 5.5")))
        val deepseek = ProviderInfo("deepseek", "DeepSeek", enabled = true, ready = p != ProviderAxis.None, reason = if (p == ProviderAxis.None) "no key" else null,
            models = listOf(ModelInfo("v4", "DeepSeek V4")))
        val openai = ProviderInfo("openai", "OpenAI", enabled = true, ready = false, reason = "no key", models = listOf(ModelInfo("gpt", "GPT")))
        return listOf(claude, deepseek, openai)
    }

    val defaults = Defaults(providerId = "claude", modelId = "opus")

    /** A job of each kind in one of its states, as the server draws it. */
    fun agent(status: String, result: String? = null, ran: Long? = 3, every: String? = "15m", cron: String? = null, wake: String? = null) = LabPart(
        name = "review", kind = "agent", title = "Morning review", every = every, cron = cron, wake = wake, prompt = "Look over the book.", model = "sonnet",
        state = LabPartState(status = status, detail = "Last ran at 09:38; it ended well. Next run at 09:53.", last_run = ran?.let { iso(it) },
            last_result = result, ended_at = ran?.let { iso(it - 1) }, next_run = iso(-12)))

    fun oneOff(status: String, exit: Int? = null) = LabPart(
        name = "backfill", kind = "job", title = "Backfill prices",
        state = LabPartState(status = status, detail = "Failed.", last_exit = exit, tail = if (status == "failed") "Error: $PATH\nGave up" else null,
            started_at = iso(46), ended_at = if (status == "up") null else iso(40)))

    fun event() = LabEvent(id = 9, at = iso(15), unit_id = "x", kind = "resumed", actor_kind = "person", summary = "resumed by the person")
}
