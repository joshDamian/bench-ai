package ai.bench.app.data.lab

import ai.bench.app.data.Defaults
import ai.bench.app.data.LabUnit
import ai.bench.app.data.ProviderInfo
import ai.bench.app.data.StartChoice
import ai.bench.app.data.startChoice

// The composer (Design-brief.md, "The composer"): the text, files, the tools (+, /, Talk), the
// model chip and send. Set to a System, its name is a chip and three suggestions sit under the
// text. Which model runs is the startChoice rule (data/LabShell.kt); this file only words it.

data class ComposerFile(val name: String, val size: Long, val image: Boolean)

data class ComposerState(
    /** The System it is set to, or null on Home. */
    val target: LabUnit? = null,
    /** Set when it replies to an open conversation. */
    val replying: Boolean = false,
    val text: String = "",
    val files: List<ComposerFile> = emptyList(),
    /** Null until read. */
    val providers: List<ProviderInfo>? = null,
    val defaults: Defaults = Defaults(),
    val picked: Pair<String, String?>? = null,
    val busy: Boolean = false,
    /** The person pressed send while it could not start. */
    val attempted: Boolean = false,
)

/** Why a provider cannot run, in a few plain words: the server's reason without its commands
 *  and paths ("Not logged in: run CLAUDE_CONFIG_DIR=… claude" is "Not signed in"). */
fun reasonWords(reason: String?): String {
    val head = reason?.substringBefore(":")?.substringBefore(" (")?.trim()?.trimEnd('.').orEmpty()
    val low = head.lowercase()
    return when {
        "logged in" in low || "signed in" in low || "login" in low -> "Not signed in"
        "key" in low -> "No key yet"
        "off" in low || "disabled" in low -> "Turned off"
        else -> "Not ready"
    }
}

fun choiceOf(s: ComposerState): StartChoice? = s.providers?.takeIf { it.isNotEmpty() }?.let { startChoice(it, s.defaults, s.picked) }
    ?: s.providers?.let { StartChoice(label = "No model", blocked = "No provider is ready. Set one up in Settings, Providers.") }

/** The line under the box when the default cannot run, or when nothing can. */
fun modelLine(s: ComposerState): Pair<String, Tone>? {
    val ch = choiceOf(s) ?: return null
    val providers = s.providers.orEmpty()
    if (ch.blocked != null) {
        val pickedOne = s.picked?.let { p -> providers.firstOrNull { it.id == p.first } }
        return if (pickedOne != null) "${pickedOne.name} is not ready, so this cannot start. Pick another model." to Tone.Bad
        else "No model is ready. Sign in to a provider or add a key to send this." to Tone.Bad
    }
    if (ch.note != null) {
        val def = providers.firstOrNull { it.id == s.defaults.providerId }
        val next = providers.firstOrNull { it.id == ch.providerId }
        val why = def?.let { if (!it.enabled) "is turned off" else "is not ready (${reasonWords(it.reason).lowercase()})" } ?: "is gone"
        return "${def?.name ?: "The default"} $why, so this runs on ${next?.name ?: ch.label}." to Tone.Muted
    }
    return null
}

fun chipLabel(s: ComposerState): Pair<String, Tone> {
    val ch = choiceOf(s) ?: return "Model" to Tone.Plain
    return when {
        ch.blocked != null && s.picked == null -> "No model" to Tone.Bad
        ch.blocked != null -> ch.label to Tone.Bad
        ch.note != null -> ch.label to Tone.Accent
        else -> ch.label to Tone.Plain
    }
}

fun composerPlaceholder(s: ComposerState): String = when {
    s.replying && s.target != null -> "Reply to ${s.target.name}…"
    s.target?.isDraft == true -> "Tell Bench how it should work…"
    s.target != null -> "Ask ${s.target.name}…"
    else -> "Tell Bench what you need…"
}

fun composerSpec(s: ComposerState): Spec {
    val out = mutableListOf<SpecElement>()
    s.target?.let { out += SpecElement(Role.TargetChip, text = it.name, fact = "target", tone = unitTone(it), target = it.ref) }
    out += SpecElement(Role.Composer, text = composerPlaceholder(s), fact = "text")
    if (s.target != null && !s.replying && s.text.isBlank()) {
        systemSuggestions(s.target).forEachIndexed { i, t -> out += SpecElement(Role.Suggestion, text = t, fact = "suggestion:$i", act = Act.Suggest, group = "suggestions") }
    }
    // At rest the chip alone says it (warning colour and icon); the line shows once there is
    // something to send, or after a send that could not start.
    if (s.text.isNotBlank() || s.attempted) modelLine(s)?.let { (t, tone) -> out += SpecElement(Role.ModelLine, text = t, fact = "model-line", tone = tone) }
    out += SpecElement(Role.Tool, text = "Add files", fact = "tool:attach", act = Act.Attach, group = "tools")
    out += SpecElement(Role.Tool, text = "Commands", fact = "tool:commands", act = Act.Commands, group = "tools")
    out += SpecElement(Role.Tool, text = "Talk", fact = "tool:talk", act = Act.Talk, group = "tools")
    val (chip, tone) = chipLabel(s)
    out += SpecElement(Role.ModelChip, text = chip, fact = "model", tone = tone, act = Act.PickModel, group = "tools")
    val blocked = choiceOf(s)?.blocked != null
    out += SpecElement(Role.Send, text = "Send", fact = "send", act = Act.Send, primary = true, group = "tools",
        enabled = s.text.isNotBlank() && !blocked && !s.busy && s.providers != null)
    return Spec("composer", out)
}

// -- commands -------------------------------------------------------------------------------

/** A command in the "/" list, in plain words. */
data class Command(val name: String, val title: String, val detail: String, val enabled: Boolean = true)

fun commands(units: List<LabUnit>): List<Command> {
    val failing = needsUnits(units).firstOrNull()
    val fixLine = failing?.let { u -> pulseOf(u)?.takeIf { it.failing }?.let { problemPhrase(it, u.name) } ?: "${u.name} has a stopped job" }
    val apps = units.filter { it.isApp && !it.isDraft && !it.isArchived }.map { it.name }
    val live = automations(units).filter { !it.isPaused }
    return listOf(
        Command("/ask", "Ask an automation", if (live.isEmpty()) "Nothing runs on its own yet" else "Talk to one of your automations", live.isNotEmpty()),
        Command("/fix", "Fix something", fixLine ?: "Nothing is failing now", failing != null),
        Command("/new", "Set up something new", "A bot, a scanner, a report that runs on its own"),
        Command("/code", "Change code", "Work in a code folder, on its own branch"),
        Command("/pause", "Pause or resume", "Stop checks while you work on something"),
        Command("/open", "Open an app", if (apps.isEmpty()) "No apps yet" else apps.take(4).joinToString(", "), apps.isNotEmpty()),
        Command("/search", "Search", "Find an automation, an app or a conversation"),
    )
}

/** The commands that match what is typed after "/". */
fun matchCommands(all: List<Command>, typed: String): List<Command> {
    val q = typed.trim().removePrefix("/").lowercase()
    if (q.isEmpty()) return all
    return all.filter { it.name.removePrefix("/").startsWith(q) || it.title.lowercase().contains(q) }
}

// -- the model sheet ------------------------------------------------------------------------

data class ModelOption(val providerId: String, val modelId: String?, val label: String, val selected: Boolean)

/** One provider in the model sheet. One that is not ready stays listed with why and its fix. */
data class ModelGroup(val providerId: String, val title: String, val ready: Boolean, val why: String, val models: List<ModelOption>)

fun modelGroups(providers: List<ProviderInfo>, defaults: Defaults, picked: Pair<String, String?>?): List<ModelGroup> {
    val choice = if (providers.isEmpty()) null else startChoice(providers, defaults, picked)
    val runningProvider = choice?.providerId ?: defaults.providerId
    val runningModel = if (choice?.providerId == null) defaults.modelId else choice.modelId
    return providers.sortedBy { if (it.id == defaults.providerId) 0 else 1 }.map { p ->
        val ready = p.enabled && p.ready
        val isDefault = p.id == defaults.providerId
        val title = if (isDefault) "${p.name} · Default" else p.name
        val why = when {
            ready -> ""
            !p.enabled -> "Turned off"
            else -> reasonWords(p.reason)
        }
        val models = if (!ready) emptyList() else p.models.filter { it.enabled }.map { m ->
            ModelOption(p.id, m.id, m.label, selected = p.id == runningProvider && (m.id == runningModel || (runningModel == null && m == p.models.firstOrNull { it.enabled })))
        }.ifEmpty { listOf(ModelOption(p.id, null, "${p.name} default", selected = p.id == runningProvider)) }
        ModelGroup(p.id, title, ready, why, models)
    }
}
