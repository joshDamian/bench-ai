package ai.bench.app.data.lab

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.fail
import java.io.File

// The rules every screen spec is held to (docs/UI-RULES.md), as assertions. R1 and the R2
// text patterns come from .bench/ui-terms.json, the file ui-lint reads too, so the two checks
// cannot drift apart. When that file is missing, the R1 table from the rules is used.

object SpecRules {
    /** kind: "word" (any case), "cased-word" (as written), "exact" (the whole text). */
    data class Banned(val term: String, val kind: String, val forms: List<String>)

    private val terms: JsonObject? by lazy {
        generateSequence(File(System.getProperty("user.dir") ?: ".").absoluteFile) { it.parentFile }
            .map { File(it, ".bench/ui-terms.json") }.firstOrNull { it.exists() }
            ?.let { Json.parseToJsonElement(it.readText()).jsonObject }
    }

    val banned: List<Banned> by lazy {
        terms?.get("r1")?.jsonArray?.map { e ->
            val o = e.jsonObject
            Banned(o["term"]!!.jsonPrimitive.content, o["kind"]!!.jsonPrimitive.content, o["forms"]!!.jsonArray.map { it.jsonPrimitive.content })
        } ?: listOf(
            Banned("Lab", "cased-word", listOf("Lab", "Labs")), Banned("System", "cased-word", listOf("System", "Systems")),
            Banned("Unit", "cased-word", listOf("Unit", "Units")), Banned("Resource", "word", listOf("Resource", "Resources")),
            Banned("Promise", "word", listOf("Promise", "Promises")), Banned("kept", "word", listOf("kept")),
            Banned("broken", "word", listOf("broken")), Banned("at risk", "word", listOf("at risk")),
            Banned("Part", "word", listOf("Part", "Parts")), Banned("observed", "word", listOf("observed")),
            Banned("Operator", "word", listOf("Operator", "Operators")), Banned("Draft", "word", listOf("Draft", "Drafts")),
            Banned("Project", "exact", listOf("Project", "Projects")), Banned("Ships", "word", listOf("Ships")),
            Banned("Runbook", "word", listOf("Runbook", "Runbooks")), Banned("Manifest", "word", listOf("Manifest", "Manifests")),
            Banned("Inbox", "word", listOf("Inbox")),
        )
    }

    val textPatterns: List<Pair<String, Regex>> by lazy {
        (terms?.get("r2")?.jsonObject?.get("text") as? JsonArray)?.map { e ->
            val o = e.jsonObject
            val flags = o["flags"]?.jsonPrimitive?.content.orEmpty()
            o["id"]!!.jsonPrimitive.content to Regex(o["pattern"]!!.jsonPrimitive.content, if ("i" in flags) setOf(RegexOption.IGNORE_CASE) else emptySet())
        } ?: listOf(
            "raw-count" to Regex("\\b\\d+ of \\d+\\b"),
            "file-path" to Regex("(?:^|\\s)(?:~/|/)[\\w.-]+/[\\w./-]*|\\b[\\w-]+/[\\w./-]*\\.(?:json|md|kt|swift|mjs|go|sh|yml|yaml)\\b"),
            "commit-hash" to Regex("\\b(?=[0-9a-f]*\\d)(?=[0-9a-f]*[a-f])[0-9a-f]{7,40}\\b"),
            "pid" to Regex("\\bpid\\b", RegexOption.IGNORE_CASE),
        )
    }

    /** True when the terms came from .bench/ui-terms.json, not the copy below. */
    val fromFile: Boolean get() = terms != null

    private fun wordRegex(form: String, cased: Boolean) =
        Regex("(?<![A-Za-z0-9_])" + Regex.escape(form) + "(?![A-Za-z0-9_])", if (cased) emptySet() else setOf(RegexOption.IGNORE_CASE))

    /** API words the terms file does not list yet but the brief keeps off screen: the server's "degraded" and the kinds of job. */
    val apiWords = listOf("degraded", "agent part", "job part", "events.summary", "part.", "unit.")

    /** R1: no Bench term on screen. */
    fun r1(spec: Spec, where: String) {
        for (w in spec.words) for (a in apiWords) if (w.contains(a, ignoreCase = true)) fail("$where: R1 \"$a\" in \"$w\"")
        for (w in spec.words) for (b in banned) for (f in b.forms) {
            val hit = when (b.kind) {
                "exact" -> w.trim().equals(f, ignoreCase = true)
                "cased-word" -> wordRegex(f, cased = true).containsMatchIn(w)
                else -> wordRegex(f, cased = false).containsMatchIn(w)
            }
            if (hit) fail("$where: R1 \"${b.term}\" in \"$w\"")
        }
    }

    /** R2: no raw API field in screen text: the given raw values, and the patterns. */
    fun r2(spec: Spec, raw: Collection<String>, where: String) {
        for (w in spec.words) {
            for (r in raw) if (r.isNotBlank() && w.contains(r)) fail("$where: R2 raw value \"$r\" in \"$w\"")
            for ((id, re) in textPatterns) if (re.containsMatchIn(w)) fail("$where: R2 $id in \"$w\"")
            for (f in runtimeForms) if (w.contains(f)) fail("$where: R2 runtime \"$f\" in \"$w\"")
        }
    }

    /** Substrings no screen text may contain, in any state (ui-terms.json r2_runtime). */
    val runtimeForms: List<String> by lazy {
        (terms?.get("r2_runtime")?.jsonObject?.get("forms") as? JsonArray)?.map { it.jsonPrimitive.content }
            ?: listOf("CLAUDE_CONFIG_DIR", "/login", "run claude", "~/", ".json", ".log", ".yaml", "http://", "https://", "undefined", "null", "NaN")
    }

    private val stop = setOf("the", "and", "for", "its", "with", "you", "your", "now", "since", "this", "that", "are", "was", "has", "not", "ago", "yet", "all", "one")
    private fun sig(s: String) = Regex("[A-Za-z]+").findAll(s.lowercase()).map { it.value }.filter { it.length >= 3 && it !in stop }.toSet()

    /** R3: each fact once; no secondary line that only repeats its title; no problem said twice. */
    fun r3(spec: Spec, where: String) {
        val facts = spec.elements.map { it.fact }.filter { it.isNotBlank() }
        val dup = facts.groupBy { it }.filter { it.value.size > 1 }.keys
        if (dup.isNotEmpty()) fail("$where: R3 fact twice: $dup")
        for (e in spec.elements) {
            if (e.detail.isBlank()) continue
            val d = sig(e.detail)
            if (d.isNotEmpty() && sig(e.text).containsAll(d)) fail("$where: R3 \"${e.detail}\" repeats \"${e.text}\"")
        }
        val says = setOf(Role.Needs, Role.NeedLine, Role.StateLine, Role.Cause, Role.Check, Role.Quote, Role.Conversation)
        val texts = spec.elements.filter { it.role in says }.map { it.text }
        val twice = texts.groupBy { it }.filter { it.value.size > 1 }.keys
        if (twice.isNotEmpty()) fail("$where: R3 said twice: $twice")
    }

    /** Roles that say a sentence, a state, a value or a chip: never heavier than regular (R15). */
    val regularRoles = setOf(Role.Header, Role.Notice, Role.NeedLine, Role.Empty, Role.StateLine, Role.Cause, Role.Quote,
        Role.Check, Role.Job, Role.Footnote, Role.TargetChip, Role.Suggestion, Role.ModelChip, Role.ModelLine, Role.Composer, Role.Search)

    /**
     * R15: at most one bold (the page title) on a screen; no sentence, state, value or chip set
     * heavier than regular; at most two weights in one group (a card or a row: its elements and
     * their quieter lines, which are regular).
     */
    fun r15(spec: Spec, where: String) {
        val bold = spec.elements.filter { it.type.weight > 600 }
        if (bold.size > 1) fail("$where: R15 ${bold.size} bold elements: ${bold.map { it.text }}")
        if (bold.any { it.type != TypeRole.Title }) fail("$where: R15 bold that is not the title: ${bold.map { it.text }}")
        for (e in spec.elements) if (e.role in regularRoles && e.type.weight > 400) fail("$where: R15 ${e.role} \"${e.text}\" set at ${e.type.weight}")
        for ((g, els) in spec.elements.filter { it.group.isNotBlank() }.groupBy { it.group }) {
            val weights = els.flatMap { e -> listOfNotNull(e.type.weight, if (e.detail.isNotBlank() || e.caption.isNotBlank()) 400 else null) }.toSet()
            if (weights.size > 2) fail("$where: R15 group $g has ${weights.size} weights $weights")
        }
    }

    fun require(spec: Spec, where: String, what: String, ok: Boolean) {
        if (!ok) fail("$where: R5 missing $what\n${dump(spec)}")
    }

    fun dump(spec: Spec) = spec.elements.joinToString("\n") { "  ${it.role} [${it.fact}] ${it.text}" + (if (it.detail.isNotBlank()) " / ${it.detail}" else "") + (if (it.primary) " (primary)" else "") }
}
