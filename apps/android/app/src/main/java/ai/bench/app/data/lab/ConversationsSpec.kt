package ai.bench.app.data.lab

import ai.bench.app.data.Session
import ai.bench.app.data.UnitContextSummary
import java.time.ZoneId

// Conversations on a System (Design-brief.md, "View: Conversations"; UI-RULES R7): Open, Done
// and Closed, newest first. Closing archives a conversation; nothing is deleted, and Reopen
// brings it back.

enum class ConvState { Waiting, Running, Error, Done, Closed }

/** Where a conversation stands. Open is running, waiting for the person, or stopped with an error. */
fun convState(s: Session): ConvState = when {
    s.archived_at != null -> ConvState.Closed
    s.status == "waiting" -> ConvState.Waiting
    s.status == "running" -> ConvState.Running
    s.status == "error" -> ConvState.Error
    else -> ConvState.Done
}

val ConvState.isOpen get() = this == ConvState.Waiting || this == ConvState.Running || this == ConvState.Error

fun convLabel(st: ConvState): String = when (st) {
    ConvState.Waiting -> "Waiting for you"
    ConvState.Running -> "Working"
    ConvState.Error -> "Stopped with an error"
    ConvState.Done -> "Answered"
    ConvState.Closed -> "Closed"
}

fun convTone(st: ConvState): Tone = when (st) {
    ConvState.Waiting -> Tone.Waiting
    ConvState.Running -> Tone.Accent
    ConvState.Error -> Tone.Bad
    ConvState.Done -> Tone.Done
    ConvState.Closed -> Tone.Closed
}

/** The open conversation a System page leads with: one waiting for the person first, newest first. */
fun openConversation(list: List<Session>): Session? =
    list.filter { convState(it).isOpen }
        .sortedWith(compareBy<Session>({ when (convState(it)) { ConvState.Waiting -> 0; ConvState.Error -> 1; else -> 2 } }).thenByDescending { it.updated_at })
        .firstOrNull()

/** "Started from its notes, 3 checks and 20 events", leaving out what was not there. */
fun startedFrom(c: UnitContextSummary?): String {
    c ?: return ""
    val parts = buildList {
        if (c.notes) add("its notes")
        if (c.checks > 0) add("${c.checks} ${if (c.checks == 1) "check" else "checks"}")
        if (c.events > 0) add("${c.events} ${if (c.events == 1) "event" else "events"}")
    }
    if (parts.isEmpty()) return ""
    return "Started from " + if (parts.size == 1) parts[0] else parts.dropLast(1).joinToString(", ") + " and " + parts.last()
}

/** The agent's last words, quoted, on one or two lines. */
fun lastWords(s: Session): String = s.last_said?.trim()?.replace(Regex("\\s+"), " ")?.takeIf { it.isNotEmpty() }?.let { "“$it”" }.orEmpty()

data class ConversationsState(val name: String, val sessions: List<Session>?, val now: Long, val zone: ZoneId = ZoneId.systemDefault())

/** A conversation's row line: what it waits for, or when it finished or closed. */
fun convRowLine(s: Session, now: Long, zone: ZoneId): String {
    val st = convState(s)
    val said = s.last_said?.trim()?.replace(Regex("\\s+"), " ").orEmpty()
    val at = dayTimeWords(s.updated_at.ifBlank { s.created_at }, now, zone)
    return when (st) {
        ConvState.Waiting -> if (said.isEmpty()) "Waiting for you" else "Waiting for you: $said"
        ConvState.Running -> "Working"
        ConvState.Error -> if (at.isEmpty()) "Stopped with an error" else "Stopped with an error · $at"
        // The group already says Done: the row says when, and what it said last.
        ConvState.Done -> listOf(if (at.isEmpty()) "Answered" else "Answered $at", said).filter { it.isNotEmpty() }.joinToString(" · ")
        ConvState.Closed -> if (at.isEmpty()) "Closed" else "Closed $at"
    }
}

fun conversationsSpec(s: ConversationsState): Spec {
    val out = mutableListOf<SpecElement>()
    out += SpecElement(Role.Back, text = s.name, fact = "back", act = Act.Back)
    out += SpecElement(Role.Name, text = "Conversations", fact = "title")
    val list = s.sessions
    if (list == null) {
        out += SpecElement(Role.Empty, text = "Reading…", fact = "loading", tone = Tone.Muted)
    } else if (list.isEmpty()) {
        out += SpecElement(Role.Empty, text = "No conversations yet. Ask ${s.name} something and one starts.", fact = "empty", tone = Tone.Muted)
    } else {
        val byState = list.sortedByDescending { it.updated_at.ifBlank { it.created_at } }.groupBy { convState(it).let { st -> if (st.isOpen) "Open" else if (st == ConvState.Done) "Done" else "Closed" } }
        for (g in listOf("Open", "Done", "Closed")) {
            val rows = byState[g].orEmpty()
            if (rows.isEmpty()) continue
            out += SpecElement(Role.Section, text = g, fact = "section:$g", place = Place.Deeper)
            rows.forEach { c ->
                val st = convState(c)
                out += SpecElement(Role.Row, text = c.title.ifBlank { "Conversation" }, fact = "conversation:${c.id}", place = Place.Deeper,
                    detail = convRowLine(c, s.now, s.zone), tone = convTone(st), group = g, target = c.id, act = Act.OpenSession,
                    caption = if (st == ConvState.Closed) "Reopen" else "Close")
            }
        }
        out += SpecElement(Role.Footnote, text = "Close a conversation when you are done with it. It stays here, and what it learned is already in ${s.name}'s notes and history, so a new conversation does not need it.",
            fact = "footnote", place = Place.Deeper, tone = Tone.Muted)
    }
    out += SpecElement(Role.Composer, text = "Ask ${s.name}…", fact = "composer", act = Act.NewConversation, primary = true)
    return Spec("conversations", out)
}

/**
 * A System's conversation opened as any session is (SessionScreen: the same thread and the same
 * composer). These are the words that are its own: its state, in the same words as its row and
 * as the Mac's pane; who a reply goes to; Close conversation or Reopen (R7); and, once closed,
 * the note that stands where the composer was.
 */
data class ConversationChrome(val state: String, val tone: Tone, val where: String, val placeholder: String, val action: String, val closedNote: String?)

fun conversationChrome(s: Session, name: String, waiting: Boolean): ConversationChrome {
    val st = if (waiting && s.archived_at == null) ConvState.Waiting else convState(s)
    val closed = st == ConvState.Closed
    return ConversationChrome(
        state = convLabel(st), tone = convTone(st), where = name,
        placeholder = if (st == ConvState.Running) "Queue a message" else "Reply to $name",
        action = if (closed) "Reopen" else "Close conversation",
        closedNote = if (closed) "This conversation is closed. Reopen it to continue, or start a new one from $name's page." else null,
    )
}
