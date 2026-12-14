package ai.bench.app.data

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.util.concurrent.ConcurrentHashMap

/** The lists the app is drawn from, kept current by one socket (as web/api.mjs's store is). */
data class BenchState(
    val ready: Boolean = false,
    val connected: Boolean = false,
    /** The socket was open and has gone, as opposed to still being dialled. */
    val dropped: Boolean = false,
    val unauthorized: Boolean = false,
    val error: String? = null,
    val projects: List<Project> = emptyList(),
    val tasks: List<BenchTask> = emptyList(),
    val sessions: List<Session> = emptyList(),
    val approvals: List<Approval> = emptyList(),
    val defaults: Defaults = Defaults(),
    val me: Me? = null,
    val version: String? = null,
)

class BenchStore(val api: BenchApi, private val scope: CoroutineScope) {
    private val _state = MutableStateFlow(BenchState())
    val state: StateFlow<BenchState> = _state.asStateFlow()

    /** Session-scoped traffic - events, deltas, suggestions - for whichever panes are open. */
    private val _session = MutableSharedFlow<ServerMessage>(extraBufferCapacity = 256)
    val sessionTraffic: SharedFlow<ServerMessage> = _session.asSharedFlow()

    /** What sessions made for the person (reports, pages, drafts), and the schedules, for Home. */
    private val _reports = MutableStateFlow<List<Report>>(emptyList())
    val reports: StateFlow<List<Report>> = _reports.asStateFlow()
    private val _schedules = MutableStateFlow<List<Schedule>>(emptyList())
    val schedules: StateFlow<List<Schedule>> = _schedules.asStateFlow()
    /** Caps for unattended runs, and whether they are paused. */
    private val _spending = MutableStateFlow<Spending?>(null)
    val spending: StateFlow<Spending?> = _spending.asStateFlow()
    fun setSpending(s: Spending) { _spending.value = s }
    /** Runs that happened on their own since the person last looked at Activity, for Home's line. */
    private val _activityUnseen = MutableStateFlow(0)
    val activityUnseen: StateFlow<Int> = _activityUnseen.asStateFlow()
    fun clearActivityUnseen() { _activityUnseen.value = 0 }
    /** Saved prompts with blanks, for New. */
    private val _recipes = MutableStateFlow<List<Recipe>>(emptyList())
    val recipes: StateFlow<List<Recipe>> = _recipes.asStateFlow()
    fun setRecipes(list: List<Recipe>) { _recipes.value = list }
    /** The call a session is in, if any. */
    private val _meeting = MutableStateFlow<MeetingState?>(null)
    val meeting: StateFlow<MeetingState?> = _meeting.asStateFlow()
    fun loadMeeting() { scope.launch { runCatching { api.meeting() }.onSuccess { _meeting.value = it } } }
    fun setMeeting(m: MeetingState) { _meeting.value = m }
    /** Devices that share part of themselves (the Mac), with what waits on them. */
    private val _devices = MutableStateFlow<List<LinkedDevice>>(emptyList())
    val devices: StateFlow<List<LinkedDevice>> = _devices.asStateFlow()
    fun loadDevices() { scope.launch { runCatching { api.linkedDevices() }.onSuccess { _devices.value = it } } }
    /** A new schedule's starting fields, set by Keep watching and taken once by the form. */
    var schedulePrefill: SchedulePrefill? = null
    private var extrasJob: Job? = null

    /** Reloads reports and schedules; a burst of calls makes one request. */
    fun loadExtras() {
        extrasJob?.cancel()
        extrasJob = scope.launch {
            delay(300)
            runCatching { api.reports() }.onSuccess { _reports.value = it }
            runCatching { api.schedules() }.onSuccess { _schedules.value = it }
            runCatching { api.spending() }.onSuccess { _spending.value = it }
            runCatching { api.recipes() }.onSuccess { _recipes.value = it }
            runCatching { api.linkedDevices() }.onSuccess { _devices.value = it }
            runCatching { api.meeting() }.onSuccess { _meeting.value = it }
            runCatching { api.activity() }.onSuccess { _activityUnseen.value = it.unseen }
        }
    }

    /** Sessions the person looked at, newest first: the Recent sheet. Kept for this run of the app. */
    private val _recent = MutableStateFlow<List<String>>(emptyList())
    val recent: StateFlow<List<String>> = _recent.asStateFlow()

    /** The person looked at a session: Home stops listing it as new. Applied here at once. */
    fun markSeen(id: String) {
        _recent.update { (listOf(id) + it.filter { x -> x != id }).take(20) }
        val at = java.time.Instant.now().toString()
        _state.update { st -> st.copy(sessions = st.sessions.map { if (it.id == id) it.copy(seen_at = maxOf(at, it.updated_at)) else it }) }
        _reports.update { list -> list.map { if (it.session_id == id) it.copy(seen = true) else it } }
        scope.launch { api.seen(id) }
    }

    /** Keeps a session on Home (or lets it go back to its project). Applied here at once. */
    fun setPinned(id: String, on: Boolean) {
        _state.update { st -> st.copy(sessions = st.sessions.map { if (it.id == id) it.copy(pinned = on) else it }) }
        scope.launch { runCatching { api.pin(id, on) } }
    }

    /** Each watched session's latest step in plain words ("Running tests"), for Home's rows. */
    private val _steps = MutableStateFlow<Map<String, String>>(emptyMap())
    val steps: StateFlow<Map<String, String>> = _steps.asStateFlow()

    private fun noteStep(e: SessionEvent) {
        if (e.kind != "assistant") return
        val d = e.data
        val use = d["content"].arr().orEmpty().lastOrNull { it["type"].str() == "tool_use" } ?: return
        val cwd = _state.value.sessions.firstOrNull { it.id == e.session_id }?.cwd.orEmpty()
        val label = Transcript.plain(use["name"].str() ?: "", use["input"].obj() ?: kotlinx.serialization.json.JsonObject(emptyMap()), cwd)
        _steps.update { it + (e.session_id to label) }
    }

    /** Fires when the socket comes back, so open panes read what they missed. */
    private val _reconnected = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val reconnected: SharedFlow<Unit> = _reconnected.asSharedFlow()

    /** New approvals as they arrive, for notifications while the app is in the background. */
    private val _newApprovals = MutableSharedFlow<Approval>(extraBufferCapacity = 16)
    val newApprovals: SharedFlow<Approval> = _newApprovals.asSharedFlow()

    private val watched = ConcurrentHashMap<String, Int>()
    private var socket: WebSocket? = null
    private var retry = 0
    private var reconnectJob: Job? = null
    private var probeJob: Job? = null
    private var started = false

    fun start() {
        if (started) return
        started = true
        scope.launch { refresh() }
        connect()
    }

    fun stop() {
        started = false
        reconnectJob?.cancel()
        socket?.close(1000, null)
        socket = null
    }

    suspend fun refresh() {
        try {
            val s = api.state()
            loadExtras()
            _state.update {
                it.copy(
                    ready = true, unauthorized = false, error = null,
                    projects = s.projects, tasks = s.tasks, sessions = s.sessions,
                    approvals = s.approvals, defaults = s.defaults, me = s.me, version = s.version,
                )
            }
        } catch (e: BenchError) {
            _state.update { it.copy(ready = true, unauthorized = e.unauthorized, error = if (e.unauthorized) null else e.message) }
        }
    }

    // -- the socket -----------------------------------------------------------------------

    private fun connect() {
        if (!started) return
        val req = api.request("/api/ws").url(api.socketUrl()).build()
        val ws = api.http.newWebSocket(req, Listener())
        socket = ws
    }

    private inner class Listener : WebSocketListener() {
        override fun onOpen(webSocket: WebSocket, response: Response) {
            if (socket !== webSocket) return
            retry = 0
            _state.update { it.copy(connected = true, dropped = false) }
            sendWatch()
            scope.launch {
                refresh()
                _reconnected.emit(Unit)
            }
        }

        override fun onMessage(webSocket: WebSocket, text: String) {
            if (socket !== webSocket) return
            probeJob?.cancel()
            parseServerMessage(text)?.let(::onServerMessage)
        }

        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) = dropped(webSocket, null)
        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) = dropped(webSocket, response)
    }

    private fun dropped(ws: WebSocket, response: Response?) {
        if (socket !== ws) return
        socket = null
        val unauthorized = response?.code == 401
        _state.update { it.copy(connected = false, dropped = true, unauthorized = it.unauthorized || unauthorized) }
        if (unauthorized || !started) return
        retry = (retry + 1).coerceAtMost(5)
        reconnectJob?.cancel()
        reconnectJob = scope.launch {
            delay(500L shl retry)
            connect()
        }
    }

    /** Reconnects now: the app came to the foreground, or the network changed. */
    fun reconnectNow() {
        if (!started) return
        val ws = socket
        if (ws == null) {
            reconnectJob?.cancel()
            retry = 0
            connect()
            return
        }
        // A socket that looks open after a sleep may be dead; ask, and replace it if silent.
        if (!ws.send("""{"type":"ping"}""")) return replace()
        probeJob?.cancel()
        probeJob = scope.launch {
            delay(4000)
            replace()
        }
    }

    private fun replace() {
        socket?.cancel()
        socket = null
        retry = 0
        connect()
    }

    private fun sendWatch() {
        val msg = buildJsonObject {
            put("type", "watch")
            putJsonArray("ids") { watched.keys.forEach { add(kotlinx.serialization.json.JsonPrimitive(it)) } }
        }
        socket?.send(msg.toString())
    }

    /** The server sends a session's transcript traffic only while someone watches it. */
    fun watch(sessionId: String) {
        watched.merge(sessionId, 1, Int::plus)
        sendWatch()
    }

    fun unwatch(sessionId: String) {
        watched.computeIfPresent(sessionId) { _, n -> if (n <= 1) null else n - 1 }
        sendWatch()
    }

    private fun onServerMessage(m: ServerMessage) {
        when (m) {
            is ServerMessage.Hello -> _state.update { it.copy(sessions = m.sessions, approvals = m.approvals) }
            is ServerMessage.SessionChanged -> {
                val was = _state.value.sessions.firstOrNull { it.id == m.session.id }?.status
                _state.update { it.copy(sessions = it.sessions.upsert(m.session) { s -> s.id }) }
                // A turn ended or a session started: it may have written a report, or come from a schedule.
                if (was != m.session.status || was == null) loadExtras()
            }
            is ServerMessage.SessionRemoved -> _state.update { it.copy(sessions = it.sessions.filterNot { s -> s.id == m.id }) }
            is ServerMessage.TaskChanged -> _state.update { it.copy(tasks = it.tasks.upsert(m.task) { t -> t.id }) }
            is ServerMessage.ApprovalAdded -> {
                val isNew = _state.value.approvals.none { it.id == m.approval.id }
                _state.update { it.copy(approvals = it.approvals.filterNot { a -> a.id == m.approval.id } + m.approval) }
                if (isNew) _newApprovals.tryEmit(m.approval)
            }
            is ServerMessage.ApprovalDone -> {
                _state.update { it.copy(approvals = it.approvals.filterNot { a -> a.id == m.id }) }
                _session.tryEmit(m)
            }
            is ServerMessage.Event -> { noteStep(m.event); _session.tryEmit(m) }
            is ServerMessage.Delta, is ServerMessage.Suggestion, is ServerMessage.Commands -> _session.tryEmit(m)
            is ServerMessage.Git, ServerMessage.Pong -> Unit
            ServerMessage.DevicesChanged -> loadDevices()
            ServerMessage.ProjectsChanged -> scope.launch { runCatching { api.state() }.onSuccess { s -> _state.update { it.copy(projects = s.projects) } } }
            ServerMessage.MeetingChanged -> loadMeeting()
        }
    }

    // -- writes that change shared lists --------------------------------------------------

    /** Applied locally at once; the socket's echo is idempotent. */
    fun applySession(s: Session) = _state.update { it.copy(sessions = it.sessions.upsert(s) { x -> x.id }) }
    /** Debug preview only: a made-up request for a made-up conversation (ui/lab/Preview.kt). */
    fun addApproval(a: ai.bench.app.data.Approval) = _state.update { it.copy(approvals = it.approvals.filterNot { x -> x.id == a.id } + a) }
    fun dropApproval(id: String) = _state.update { it.copy(approvals = it.approvals.filterNot { a -> a.id == id }) }
}

private inline fun <T> List<T>.upsert(item: T, id: (T) -> String): List<T> {
    val i = indexOfFirst { id(it) == id(item) }
    return if (i < 0) listOf(item) + this else toMutableList().also { it[i] = item }
}
