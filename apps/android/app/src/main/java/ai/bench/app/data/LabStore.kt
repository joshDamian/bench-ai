package ai.bench.app.data

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.sync.Mutex

/**
 * The Lab's snapshot, shared by Home, search and the System page: the Units, the
 * gate's questions, the machines and what the lab spent today. A failed refresh never clears
 * the last good answer; it only says why (Design-brief.md, "View: Home", error).
 */
class LabStore(val api: BenchApi) {
    companion object {
        /** Debug builds only: made-up states laid over what the server says, for screenshots (ui/lab/Preview.kt). */
        @Volatile var preview: ((LabUnit) -> LabUnit)? = null
        /** Debug builds only: made-up events added to an automation's history. */
        @Volatile var previewEvents: ((String, List<LabEvent>) -> List<LabEvent>)? = null
        /** Debug builds only: a whole made-up lab, used when the server cannot be read. */
        @Volatile var previewLab: (() -> List<LabUnit>)? = null
        /** Debug builds only: made-up pins, used when the server has none to give. */
        @Volatile var previewPins: (() -> List<Pin>)? = null
    }
    private fun shown(u: LabUnit) = preview?.invoke(u) ?: u

    private val _units = MutableStateFlow<List<LabUnit>?>(null)
    val units: StateFlow<List<LabUnit>?> = _units

    private val _index = MutableStateFlow<LabIndex?>(null)
    val index: StateFlow<LabIndex?> = _index

    private val _approvals = MutableStateFlow<List<LabApproval>>(emptyList())
    /** The gate's questions for the person, oldest first. */
    val approvals: StateFlow<List<LabApproval>> = _approvals

    private val _workers = MutableStateFlow<List<LabWorker>>(emptyList())
    val workers: StateFlow<List<LabWorker>> = _workers

    private val _spend = MutableStateFlow(LabSpend())
    val spend: StateFlow<LabSpend> = _spend

    private val _pins = MutableStateFlow<List<Pin>>(emptyList())
    /** What is pinned to Home. A server that cannot say (no pins yet) has none. */
    val pins: StateFlow<List<Pin>> = _pins

    private var madePins = false
    private val _loading = MutableStateFlow(false)
    val loading: StateFlow<Boolean> = _loading

    private val _error = MutableStateFlow<String?>(null)
    val error: StateFlow<String?> = _error

    private val mutex = Mutex()

    /** Reads the Lab, the gate's questions and the machines. A failure keeps what was there. */
    suspend fun load(quiet: Boolean = false) {
        if (!mutex.tryLock()) return
        try {
            if (!quiet) _loading.value = true
            runCatching { api.labUnits() }
                .onSuccess { r ->
                    _units.value = r.units.map(::shown)
                    _index.value = r.index
                    _spend.value = r.spend ?: LabSpend()
                    _error.value = null
                }
                .onFailure { e ->
                    val made = previewLab?.invoke()
                    if (made != null) { _units.value = made.map(::shown); _error.value = null }
                    else _error.value = (e as? BenchError)?.message ?: e.message ?: "Can't read the lab"
                }
            runCatching { api.labApprovals() }.onSuccess { list -> _approvals.value = list.sortedBy { it.id } }
            runCatching { api.pins() }
                .onSuccess { _pins.value = it }
                .onFailure { e -> if ((e as? BenchError)?.status == 404) _pins.value = emptyList(); if (!madePins) previewPins?.invoke()?.let { _pins.value = it; madePins = true } }
            runCatching { api.labWorkers() }.onSuccess { _workers.value = it }
        } finally {
            _loading.value = false
            mutex.unlock()
        }
    }

    /** One Unit, with its current parts and promises. */
    suspend fun unit(ref: String): LabUnit = try { shown(api.labUnit(ref)) } catch (e: Exception) {
        previewLab?.invoke()?.firstOrNull { it.ref == ref || it.slug == ref }?.let(::shown) ?: throw e
    }

    fun find(ref: String?): LabUnit? = ref?.takeIf { it.isNotBlank() }?.let { r ->
        _units.value?.firstOrNull { it.ref == r || it.id == r || it.slug == r || it.key == r }
    }

    /** Pause, resume, archive or restore, then read the lab again so every screen agrees. */
    suspend fun lifecycle(ref: String, action: String, reason: String? = null, apps: String? = null): LabUnit {
        val u = api.lifecycle(ref, action, reason, apps)
        _units.value = _units.value?.map { if (it.ref == u.ref) u.copy(manifest = null) else it }
        load(quiet = true)
        return u
    }

    fun isPinned(kind: String, id: String) = _pins.value.any { it.kind == kind && it.id == id }

    /** Pins or unpins one thing and takes the server's list. Made-up pins change here only. */
    suspend fun setPin(kind: String, id: String, pinned: Boolean) {
        runCatching { api.setPin(kind, id, pinned) }
            .onSuccess { _pins.value = it }
            .onFailure { e ->
                if (previewPins == null) throw e
                val rest = _pins.value.filterNot { it.kind == kind && it.id == id }
                _pins.value = if (pinned) rest + Pin(kind, id, java.time.Instant.now().toString()) else rest
            }
    }

    /** Answers one of the gate's questions and takes it off the list at once. */
    suspend fun answer(a: LabApproval, allow: Boolean, always: Boolean = false) {
        api.answerLabApproval(a.id, allow, always)
        _approvals.value = _approvals.value.filterNot { it.id == a.id }
        load(quiet = true)
    }
}

// What each screen draws from the snapshot, in one place.

val List<LabUnit>.live get() = filter { it.stage != "archived" }
/** Home's list of Systems: live Systems and Drafts, not paused, worst first. */
val List<LabUnit>.tiles get() = live.filter { !it.isPaused && (it.kind == "system" || (it.isDraft && it.kind != "app")) }
    .sortedWith(compareBy<LabUnit>({ it.attention }, { it.isDraft }, { it.area.lowercase() }, { it.name.lowercase() }))
val List<LabUnit>.pausedUnits get() = live.filter { it.isPaused }.sortedByDescending { it.paused?.at }
val List<LabUnit>.archivedUnits get() = filter { it.isArchived }.sortedBy { it.name.lowercase() }
/** The Apps Home launches: standalone ones, not the dashboards a System owns. */
val List<LabUnit>.launchers get() = live.filter { it.kind == "app" && it.owner.isBlank() && !it.isDraft }
fun List<LabUnit>.ships(projectId: String) = live.filter { it.project?.id == projectId }
    .sortedWith(compareBy({ if (it.kind == "system") 0 else 1 }, { it.name }))
