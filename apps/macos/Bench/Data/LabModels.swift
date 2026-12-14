import Foundation

// The Lab's wire shapes (GET /api/v1/units, /api/v1/units/:id, /api/v1/events) and the
// reading every Lab view shares. The words and the ordering mirror web/lab.mjs, so the
// same promise cannot be "Broken" on the Mac and "Not working" in the browser.

struct LabCounts: Decodable, Hashable {
    var parts = 0
    var partsUp = 0
    var promises = 0
    var kept = 0
    var atRisk = 0
    var broken = 0
    var recovering = 0
    var unknown = 0

    enum CodingKeys: String, CodingKey {
        case parts
        case partsUp = "parts_up"
        case promises, kept
        case atRisk = "at_risk"
        case broken, recovering, unknown
    }

    init() {}

    init(parts: Int = 0, partsUp: Int = 0, promises: Int = 0, kept: Int = 0,
         atRisk: Int = 0, broken: Int = 0, recovering: Int = 0, unknown: Int = 0) {
        self.parts = parts
        self.partsUp = partsUp
        self.promises = promises
        self.kept = kept
        self.atRisk = atRisk
        self.broken = broken
        self.recovering = recovering
        self.unknown = unknown
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        parts = c.value(.parts, 0)
        partsUp = c.value(.partsUp, 0)
        promises = c.value(.promises, 0)
        kept = c.value(.kept, 0)
        atRisk = c.value(.atRisk, 0)
        broken = c.value(.broken, 0)
        recovering = c.value(.recovering, 0)
        unknown = c.value(.unknown, 0)
    }
}

/// A manifest problem: a path in the file, what is wrong, and how bad it is.
struct LabProblem: Decodable, Hashable, Identifiable {
    var level = "error"
    var path = ""
    var message = ""
    var id: String { "\(path)|\(message)" }

    init(level: String = "error", path: String = "", message: String = "") {
        self.level = level
        self.path = path
        self.message = message
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        level = c.value(.level, "error")
        path = c.value(.path, "")
        message = c.value(.message, "")
    }
    enum CodingKeys: String, CodingKey { case level, path, message }
}

struct LabPartState: Decodable, Hashable {
    var status = "unknown"
    var detail = ""
    var pid: Int64?
    var since: String?
    var checkedAt: String?
    /// A one-off's last run: its exit code, the end of its output when it failed, when it began and ended.
    var lastExit: Int?
    var tail: String?
    var startedAt: String?
    var endedAt: String?
    /// An agent's runs: when the last began, how it ended ("ok" or "failed"), when the next is due.
    var lastRun: String?
    var lastResult: String?
    var nextRun: String?

    init(status: String = "unknown", detail: String = "", pid: Int64? = nil, since: String? = nil, checkedAt: String? = nil,
         lastExit: Int? = nil, tail: String? = nil, startedAt: String? = nil, endedAt: String? = nil,
         lastRun: String? = nil, lastResult: String? = nil, nextRun: String? = nil) {
        self.status = status
        self.detail = detail
        self.pid = pid
        self.since = since
        self.checkedAt = checkedAt
        self.lastExit = lastExit; self.tail = tail; self.startedAt = startedAt; self.endedAt = endedAt
        self.lastRun = lastRun; self.lastResult = lastResult; self.nextRun = nextRun
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        status = c.value(.status, "unknown")
        detail = c.value(.detail, "")
        pid = try? c.decodeIfPresent(Int64.self, forKey: .pid)
        since = try? c.decodeIfPresent(String.self, forKey: .since)
        checkedAt = try? c.decodeIfPresent(String.self, forKey: .checkedAt)
        lastExit = (try? c.decodeIfPresent(Double.self, forKey: .lastExit)).map { Int($0) }
        tail = try? c.decodeIfPresent(String.self, forKey: .tail)
        startedAt = try? c.decodeIfPresent(String.self, forKey: .startedAt)
        endedAt = try? c.decodeIfPresent(String.self, forKey: .endedAt)
        lastRun = try? c.decodeIfPresent(String.self, forKey: .lastRun)
        lastResult = try? c.decodeIfPresent(String.self, forKey: .lastResult)
        nextRun = try? c.decodeIfPresent(String.self, forKey: .nextRun)
    }
    enum CodingKeys: String, CodingKey {
        case status, detail, pid, since, tail, checkedAt = "checked_at", lastExit = "last_exit", startedAt = "started_at", endedAt = "ended_at"
        case lastRun = "last_run", lastResult = "last_result", nextRun = "next_run"
    }
}

struct LabPart: Decodable, Hashable, Identifiable {
    var name = ""
    var kind = ""
    var says = ""
    var every: String?
    var cron: String?
    var listen: String?
    var port: Int?
    var spends: String?
    var state: LabPartState?
    /// A human job name from the manifest, when it has one.
    var title: String?
    /// An agent's: what it is asked each run, the event that starts it, the model it names.
    var prompt: String?
    var wake: String?
    var model: String?
    var id: String { name }

    init(name: String = "", kind: String = "", says: String = "", every: String? = nil, cron: String? = nil,
         listen: String? = nil, port: Int? = nil, spends: String? = nil, state: LabPartState? = nil, title: String? = nil,
         prompt: String? = nil, wake: String? = nil, model: String? = nil) {
        self.title = title
        self.prompt = prompt; self.wake = wake; self.model = model
        self.name = name
        self.kind = kind
        self.says = says
        self.every = every
        self.cron = cron
        self.listen = listen
        self.port = port
        self.spends = spends
        self.state = state
    }

    enum CodingKeys: String, CodingKey { case name, kind, says, every, cron, listen, port, spends, state, title, prompt, wake, model }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        name = c.value(.name, "")
        kind = c.value(.kind, "")
        says = c.value(.says, "")
        every = try? c.decodeIfPresent(String.self, forKey: .every)
        cron = try? c.decodeIfPresent(String.self, forKey: .cron)
        listen = try? c.decodeIfPresent(String.self, forKey: .listen)
        port = try? c.decodeIfPresent(Int.self, forKey: .port)
        spends = try? c.decodeIfPresent(String.self, forKey: .spends)
        state = try? c.decodeIfPresent(LabPartState.self, forKey: .state)
        title = try? c.decodeIfPresent(String.self, forKey: .title)
        prompt = try? c.decodeIfPresent(String.self, forKey: .prompt)
        wake = try? c.decodeIfPresent(String.self, forKey: .wake)
        model = try? c.decodeIfPresent(String.self, forKey: .model)
    }

    /// A Claude run the automation owns, on a schedule or an event.
    var isAgent: Bool { kind == "agent" }
    /// A one-off command that ends on its own: done or failed.
    var isOneOff: Bool { kind == "job" }
    /// An agent held by the person or by a pause: no new run starts. Not a fault.
    var isHeld: Bool { isAgent && state?.status == "down" }
    /// A job that should run and does not. A held agent is not one.
    var isStopped: Bool { state?.status == "down" && !isAgent }
    /// A one-off that ended with an error, or an agent whose last run failed.
    var isFailed: Bool { state?.status == "failed" || (isAgent && state?.status == "idle" && state?.lastResult == "failed") }
}

/// An automation another waits on while it is failing (`waiting_on`).
struct LabWaitRef: Decodable, Hashable {
    var id = ""
    var slug = ""
    var name = ""
    var ref: String { id.isEmpty ? slug : id }
    init(id: String = "", slug: String = "", name: String = "") { self.id = id; self.slug = slug; self.name = name }
    enum CodingKeys: String, CodingKey { case id, slug, name }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = c.value(.id, ""); slug = c.value(.slug, ""); name = c.value(.name, "")
    }
}

/// A Unit's pulse (GET /api/v1/units): one true, short line about it, from the server.
/// `ok`: "Book reconciled" at a time. `failing`: "Nothing new" since a time, with the
/// sentence of the check that fails. Nil for drafts, paused, archived Units and Apps.
struct LabPulse: Decodable, Hashable {
    var state = ""
    var text = ""
    var at: String?
    var since: String?
    var promise: String?

    init(state: String, text: String, at: String? = nil, since: String? = nil, promise: String? = nil) {
        self.state = state; self.text = text; self.at = at; self.since = since; self.promise = promise
    }
    enum CodingKeys: String, CodingKey { case state, text, at, since, promise }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        state = c.value(.state, "")
        text = c.value(.text, "")
        at = try? c.decodeIfPresent(String.self, forKey: .at)
        since = try? c.decodeIfPresent(String.self, forKey: .since)
        promise = try? c.decodeIfPresent(String.self, forKey: .promise)
    }
    var failing: Bool { state == "failing" }
}

struct LabResult: Decodable, Hashable {
    var status = ""
    var summary = ""
    var action = ""
    var facts: JSONValue?

    init(status: String = "", summary: String = "", action: String = "", facts: JSONValue? = nil) {
        self.status = status
        self.summary = summary
        self.action = action
        self.facts = facts
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        status = c.value(.status, "")
        summary = c.value(.summary, "")
        action = c.value(.action, "")
        facts = try? c.decodeIfPresent(JSONValue.self, forKey: .facts)
    }
    enum CodingKeys: String, CodingKey { case status, summary, action, facts }
}

struct LabPromiseState: Decodable, Hashable {
    var state = "unknown"
    var since: String?
    var checkedAt: String?
    var passes: Int64 = 0
    var failures: Int64 = 0
    var result: LabResult?

    init(state: String = "unknown", since: String? = nil, checkedAt: String? = nil,
         passes: Int64 = 0, failures: Int64 = 0, result: LabResult? = nil) {
        self.state = state
        self.since = since
        self.checkedAt = checkedAt
        self.passes = passes
        self.failures = failures
        self.result = result
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        state = c.value(.state, "unknown")
        since = try? c.decodeIfPresent(String.self, forKey: .since)
        checkedAt = try? c.decodeIfPresent(String.self, forKey: .checkedAt)
        passes = c.value(.passes, 0)
        failures = c.value(.failures, 0)
        result = try? c.decodeIfPresent(LabResult.self, forKey: .result)
    }
    enum CodingKeys: String, CodingKey { case state, since, checkedAt = "checked_at", passes, failures, result }
}

struct LabPromise: Decodable, Hashable, Identifiable {
    var name = ""
    var says = ""
    var severity = ""
    var state: LabPromiseState?
    var id: String { name }

    init(name: String = "", says: String = "", severity: String = "", state: LabPromiseState? = nil) {
        self.name = name
        self.says = says
        self.severity = severity
        self.state = state
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        name = c.value(.name, "")
        says = c.value(.says, "")
        severity = c.value(.severity, "")
        state = try? c.decodeIfPresent(LabPromiseState.self, forKey: .state)
    }
    enum CodingKeys: String, CodingKey { case name, says, severity, state }
}

struct LabProjectRef: Decodable, Hashable {
    var id = ""
    var name = ""
    init(id: String = "", name: String = "") { self.id = id; self.name = name }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = c.value(.id, "")
        name = c.value(.name, "")
    }
    enum CodingKeys: String, CodingKey { case id, name }
}

/// A pause the person put on a System. On an App paused together with its System, `with`
/// names that System.
struct LabPause: Decodable, Hashable {
    var at = ""
    var by = ""
    var reason = ""
    var with: LabPauseRef?
    init(at: String = "", by: String = "", reason: String = "", with: LabPauseRef? = nil) { self.at = at; self.by = by; self.reason = reason; self.with = with }
    enum CodingKeys: String, CodingKey { case at, by, reason, with }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        at = c.value(.at, "")
        by = c.value(.by, "")
        reason = c.value(.reason, "")
        with = try? c.decodeIfPresent(LabPauseRef.self, forKey: .with)
    }
}

/// A paused System as an App names it: the one it was paused with (`paused.with`), or the one
/// paused while the App stays open (`system_paused`, which adds when and why).
struct LabPauseRef: Decodable, Hashable {
    var id = ""
    var slug = ""
    var name = ""
    var at = ""
    var reason = ""
    var ref: String { id.isEmpty ? slug : id }
    init(id: String = "", slug: String = "", name: String = "", at: String = "", reason: String = "") {
        self.id = id; self.slug = slug; self.name = name; self.at = at; self.reason = reason
    }
    enum CodingKeys: String, CodingKey { case id, slug, name, at, reason }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = c.value(.id, "")
        slug = c.value(.slug, "")
        name = c.value(.name, "")
        at = c.value(.at, "")
        reason = c.value(.reason, "")
    }
}

/// A Unit a manifest names: found or not, with enough to address it when it is.
struct LabLinkRef: Decodable, Hashable, Identifiable {
    var ref = ""
    var found = false
    var id: String?
    var slug: String?
    var name: String?
    var kind: String?
    var stage: String?
    var project: LabProjectRef?
    var identifier: String { id ?? slug ?? ref }

    enum CodingKeys: String, CodingKey { case ref, found, id, slug, name, kind, stage, project }

    init(ref: String = "", found: Bool = false, id: String? = nil, slug: String? = nil, name: String? = nil, kind: String? = nil, stage: String? = nil) {
        self.ref = ref; self.found = found; self.id = id; self.slug = slug; self.name = name; self.kind = kind; self.stage = stage
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        ref = c.value(.ref, "")
        found = c.value(.found, false)
        id = try? c.decodeIfPresent(String.self, forKey: .id)
        slug = try? c.decodeIfPresent(String.self, forKey: .slug)
        name = try? c.decodeIfPresent(String.self, forKey: .name)
        kind = try? c.decodeIfPresent(String.self, forKey: .kind)
        stage = try? c.decodeIfPresent(String.self, forKey: .stage)
        project = try? c.decodeIfPresent(LabProjectRef.self, forKey: .project)
    }
}

struct LabLinks: Decodable, Hashable {
    var uses: [LabLinkRef] = []
    var apps: [LabLinkRef] = []
    var owner: LabLinkRef?

    init(uses: [LabLinkRef] = [], apps: [LabLinkRef] = [], owner: LabLinkRef? = nil) { self.uses = uses; self.apps = apps; self.owner = owner }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        uses = c.value(.uses, [])
        apps = c.value(.apps, [])
        owner = try? c.decodeIfPresent(LabLinkRef.self, forKey: .owner)
    }
    enum CodingKeys: String, CodingKey { case uses, apps, owner }
}

/// One Unit as the API draws it. The list and the detail differ only by which fields are filled.
struct LabUnit: Decodable, Hashable, Identifiable {
    var id = ""
    var slug = ""
    var key = ""
    var kind = "system"
    var stage = "live"
    var name = ""
    var purpose = ""
    var type = ""
    var area = ""
    var owner = ""
    var root = ""
    var project: LabProjectRef?
    var path = ""
    var commit = ""
    var gitHash = ""
    var indexedAt = ""
    var state = "unknown"
    var valid = true
    var attention = 0
    var problems: [LabProblem] = []
    var counts = LabCounts()
    var declared: JSONValue?
    var manifest: String?
    var parts: [LabPart] = []
    var promises: [LabPromise] = []
    var links: LabLinks?
    /// Set while the person has paused it: when, by whom, and why.
    var paused: LabPause?
    /// On an App left open while its System is paused: that System.
    var systemPaused: LabPauseRef?
    /// The latest sign that it works, or what fails, in the server's words.
    var pulse: LabPulse?
    /// When the manifest was first indexed, for "Created" on a page.
    var createdAt = ""
    /// Set while it is fine itself but something it uses is failing: who it waits on.
    var waitingOn: [LabWaitRef] = []

    /// The exact address the API takes: the id when it has one, else the slug.
    var ref: String { id.isEmpty ? slug : id }
    var isApp: Bool { kind == "app" }
    var isDraft: Bool { stage == "draft" }

    enum CodingKeys: String, CodingKey {
        case id, slug, key, kind, stage, name, purpose, type, area, owner, root, project, path,
             commit, state, valid, attention, problems, counts, declared, manifest, parts, promises, links, paused, pulse
        case gitHash = "git_hash"
        case waitingOn = "waiting_on"
        case systemPaused = "system_paused"
        case createdAt = "created_at"
        case indexedAt = "indexed_at"
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = c.value(.id, "")
        slug = c.value(.slug, "")
        key = c.value(.key, "")
        kind = c.value(.kind, "system")
        stage = c.value(.stage, "live")
        name = c.value(.name, "")
        purpose = c.value(.purpose, "")
        type = c.value(.type, "")
        area = c.value(.area, "")
        owner = c.value(.owner, "")
        root = c.value(.root, "")
        project = try? c.decodeIfPresent(LabProjectRef.self, forKey: .project)
        path = c.value(.path, "")
        commit = c.value(.commit, "")
        gitHash = c.value(.gitHash, "")
        indexedAt = c.value(.indexedAt, "")
        state = c.value(.state, "unknown")
        valid = c.value(.valid, true)
        attention = c.value(.attention, 0)
        problems = c.value(.problems, [])
        counts = c.value(.counts, LabCounts())
        declared = try? c.decodeIfPresent(JSONValue.self, forKey: .declared)
        manifest = try? c.decodeIfPresent(String.self, forKey: .manifest)
        parts = c.value(.parts, [])
        promises = c.value(.promises, [])
        links = try? c.decodeIfPresent(LabLinks.self, forKey: .links)
        paused = try? c.decodeIfPresent(LabPause.self, forKey: .paused)
        systemPaused = try? c.decodeIfPresent(LabPauseRef.self, forKey: .systemPaused)
        pulse = try? c.decodeIfPresent(LabPulse.self, forKey: .pulse)
        createdAt = c.value(.createdAt, "")
        waitingOn = c.value(.waitingOn, [])
    }

    var isPaused: Bool { paused != nil }
    /// An App paused together with its System: that System.
    var pausedWith: LabPauseRef? { paused?.with.flatMap { $0.name.isEmpty && $0.ref.isEmpty ? nil : $0 } }
    /// Fine itself, but a live automation it uses is failing (the server's "degraded").
    var isWaiting: Bool { state == "degraded" && !isPaused && !isDraft && !isArchived }
    var isArchived: Bool { stage == "archived" }

    /// A list entry has no manifest; the detail does. Used to paint a page before the read.
    init(from other: LabUnit) { self = other }

    init() {}
}

struct LabEvent: Decodable, Hashable, Identifiable {
    var id: Int64 = 0
    var at = ""
    var unitId = ""
    var part = ""
    var kind = ""
    var actorKind = ""
    var actorId = ""
    var summary = ""
    var data: JSONValue?
    var causedBy: Int64?

    init(id: Int64 = 0, at: String = "", unitId: String = "", part: String = "", kind: String = "",
         actorKind: String = "", actorId: String = "", summary: String = "", data: JSONValue? = nil,
         causedBy: Int64? = nil) {
        self.id = id
        self.at = at
        self.unitId = unitId
        self.part = part
        self.kind = kind
        self.actorKind = actorKind
        self.actorId = actorId
        self.summary = summary
        self.data = data
        self.causedBy = causedBy
    }

    enum CodingKeys: String, CodingKey {
        case id, at, part, kind, summary, data
        case unitId = "unit_id"
        case actorKind = "actor_kind"
        case actorId = "actor_id"
        case causedBy = "caused_by"
    }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = c.value(.id, 0)
        at = c.value(.at, "")
        unitId = c.value(.unitId, "")
        part = c.value(.part, "")
        kind = c.value(.kind, "")
        actorKind = c.value(.actorKind, "")
        actorId = c.value(.actorId, "")
        summary = c.value(.summary, "")
        data = try? c.decodeIfPresent(JSONValue.self, forKey: .data)
        causedBy = try? c.decodeIfPresent(Int64.self, forKey: .causedBy)
    }
}

/// The index's own reading: when it was taken, on which machine.
struct LabIndex: Decodable, Hashable {
    var at = ""
    var machine = ""
    var error = ""

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        at = c.value(.at, "")
        machine = c.value(.machine, "")
        error = c.value(.error, "")
    }
    enum CodingKeys: String, CodingKey { case at, machine, error }
}

struct LabUnits: Decodable {
    var units: [LabUnit] = []
    var index: LabIndex?
    var counts: JSONValue?
    var spend: LabSpend?

    enum CodingKeys: String, CodingKey { case units, index, counts, spend }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        units = c.value(.units, [])
        index = try? c.decodeIfPresent(LabIndex.self, forKey: .index)
        counts = try? c.decodeIfPresent(JSONValue.self, forKey: .counts)
        spend = try? c.decodeIfPresent(LabSpend.self, forKey: .spend)
    }
}

struct LabEvents: Decodable {
    var events: [LabEvent] = []
    var nextBefore: Int64?

    enum CodingKeys: String, CodingKey { case events, nextBefore = "next_before" }

    init(events: [LabEvent] = [], nextBefore: Int64? = nil) { self.events = events; self.nextBefore = nextBefore }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        events = c.value(.events, [])
        nextBefore = try? c.decodeIfPresent(Int64.self, forKey: .nextBefore)
    }
}

/// POST /api/v1/units/:id/open: an App's origin and the ticket that opens it.
struct LabOpenUnit: Decodable, Hashable {
    var id = ""
    var slug = ""
    var name = ""
    var key = ""

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = c.value(.id, "")
        slug = c.value(.slug, "")
        name = c.value(.name, "")
        key = c.value(.key, "")
    }
    enum CodingKeys: String, CodingKey { case id, slug, name, key }
}

struct LabOpen: Decodable, Hashable {
    var unit: LabOpenUnit?
    var mode = ""
    var origin = ""
    var url = ""
    var ticket = ""
    var expiresAt = ""
    var isolate = ""

    enum CodingKeys: String, CodingKey { case unit, mode, origin, url, ticket, isolate, expiresAt = "expires_at" }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        unit = try? c.decodeIfPresent(LabOpenUnit.self, forKey: .unit)
        mode = c.value(.mode, "")
        origin = c.value(.origin, "")
        url = c.value(.url, "")
        ticket = c.value(.ticket, "")
        expiresAt = c.value(.expiresAt, "")
        isolate = c.value(.isolate, "")
    }
}

/// GET /api/v1/units/:id/sessions: the work sessions on one Unit, newest first.
struct LabUnitSessions: Decodable {
    var sessions: [Session] = []
    enum CodingKeys: String, CodingKey { case sessions }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        sessions = (try? c.decodeIfPresent(Lossy<Session>.self, forKey: .sessions))?.items ?? []
    }
}

/// GET /api/v1/units/:id/runbook: the file the manifest names, as written.
struct LabRunbook: Decodable, Hashable {
    var path = ""
    var found = false
    var text = ""
    var truncated = false
    var modifiedAt: String?
    var error: String?

    enum CodingKeys: String, CodingKey { case path, found, text, truncated, error, modifiedAt = "modified_at" }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        path = c.value(.path, "")
        found = c.value(.found, false)
        text = c.value(.text, "")
        truncated = c.value(.truncated, false)
        modifiedAt = try? c.decodeIfPresent(String.self, forKey: .modifiedAt)
        error = try? c.decodeIfPresent(String.self, forKey: .error)
    }
}

/// What a Unit's sessions cost in one window.
struct LabSpendWindow: Decodable, Hashable {
    var cost = 0.0
    var tokens = 0.0
    var sessions = 0.0
    init() {}
    init(cost: Double, tokens: Double, sessions: Double) { self.cost = cost; self.tokens = tokens; self.sessions = sessions }
    enum CodingKeys: String, CodingKey { case cost, tokens, sessions }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        cost = c.value(.cost, 0.0)
        tokens = c.value(.tokens, 0.0)
        sessions = c.value(.sessions, 0.0)
    }
}

/// GET /api/v1/units/:id/budget: the declared limits beside what was spent.
struct LabBudget: Decodable, Hashable {
    var moneyPerDay: Double?
    var tokensPerDay: Double?
    var today = LabSpendWindow()
    var week = LabSpendWindow()

    enum CodingKeys: String, CodingKey { case declared, spent }
    enum Declared: String, CodingKey { case moneyPerDay = "money_per_day", tokensPerDay = "tokens_per_day" }
    enum Spent: String, CodingKey { case today, week }
    init() {}
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        if let dc = try? c.nestedContainer(keyedBy: Declared.self, forKey: .declared) {
            moneyPerDay = try? dc.decodeIfPresent(Double.self, forKey: .moneyPerDay)
            tokensPerDay = try? dc.decodeIfPresent(Double.self, forKey: .tokensPerDay)
        }
        if let sc = try? c.nestedContainer(keyedBy: Spent.self, forKey: .spent) {
            today = sc.value(.today, LabSpendWindow())
            week = sc.value(.week, LabSpendWindow())
        }
    }
}

/// What a start, restart or stop came back with: done, or waiting on the person.
struct LabControlResult: Decodable, Hashable {
    var decision = ""
    var reason = ""
    enum CodingKeys: String, CodingKey { case decision, reason }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        decision = c.value(.decision, "")
        reason = c.value(.reason, "")
    }
    var asked: Bool { decision == "ask" }
}

/// A question the gate holds for the person: an agent or an operator wants to act.
struct LabApproval: Decodable, Hashable, Identifiable {
    var id: Int64 = 0
    var at = ""
    var unitId = ""
    var unitName = ""
    var part = ""
    var action = ""
    var actorKind = ""
    var reason = ""

    enum CodingKeys: String, CodingKey {
        case id, at, part, action, reason
        case unitId = "unit_id", unitName = "unit_name", actorKind = "actor_kind"
    }
    init() {}
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = c.value(.id, Int64(0))
        at = c.value(.at, "")
        unitId = c.value(.unitId, "")
        unitName = c.value(.unitName, "")
        part = c.value(.part, "")
        action = c.value(.action, "")
        actorKind = c.value(.actorKind, "")
        reason = c.value(.reason, "")
    }

    /// The question in a sentence: "The operator wants to restart Stream in Meme hunter."
    var sentence: String {
        let who = actorKind == "agent" ? "An agent" : actorKind == "operator" ? "The operator" : actorKind == "worker" ? "A worker" : "Bench"
        var s = "\(who) wants to \(action.replacingOccurrences(of: "_", with: " "))"
        if !part.isEmpty { s += " \(part)" }
        if !unitName.isEmpty { s += " in \(unitName)" }
        return s
    }
}

struct LabApprovals: Decodable {
    var approvals: [LabApproval] = []
    enum CodingKeys: String, CodingKey { case approvals }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        approvals = c.value(.approvals, [])
    }
}

/// A machine in the lab: a worker the server knows.
struct LabWorker: Decodable, Hashable, Identifiable {
    var id = ""
    var name = ""
    var platform = ""
    var online = false
    var lastSeen = ""
    enum CodingKeys: String, CodingKey { case id, name, platform, online, lastSeen = "last_seen" }
    init(id: String = "", name: String = "", platform: String = "", online: Bool = false) {
        self.id = id; self.name = name; self.platform = platform; self.online = online
    }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        id = c.value(.id, "")
        name = c.value(.name, "")
        platform = c.value(.platform, "")
        online = c.value(.online, false)
        lastSeen = c.value(.lastSeen, "")
    }
}

/// What the whole lab cost today: the Home sentence's last clause.
struct LabSpend: Decodable, Hashable {
    var today = 0.0
    var sessions = 0.0
    enum CodingKeys: String, CodingKey { case today, sessions }
    init() {}
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        today = c.value(.today, 0.0)
        sessions = c.value(.sessions, 0.0)
    }
}

private extension KeyedDecodingContainer {
    /// A field the server may leave out in this version: its default, not a failed read.
    func value<T: Decodable>(_ key: Key, _ fallback: T) -> T {
        (try? decodeIfPresent(T.self, forKey: key)) ?? fallback
    }
}

// MARK: - Reading a Unit

/// A promise's or a Unit's health in words, worst first for sorting.
enum Health: Int, CaseIterable {
    case broken = 0, atRisk, unknown, recovering, kept, paused

    var label: String {
        switch self {
        case .broken: "Broken"
        case .atRisk: "At risk"
        case .unknown: "Not checked yet"
        case .recovering: "Recovering"
        case .kept: "Kept"
        case .paused: "Paused"
        }
    }
    var rank: Int { rawValue }
}

func healthOf(_ state: String?) -> Health {
    switch state {
    case "broken": .broken
    case "at_risk": .atRisk
    case "recovering": .recovering
    case "kept": .kept
    case "paused": .paused
    default: .unknown
    }
}

extension LabUnit {
    /// Broken, at risk, or a manifest error: a warning alone is not something to interrupt for.
    func needsAttention() -> Bool {
        if isPaused || isArchived { return false }
        return state == "broken" || state == "at_risk" || problems.contains { $0.level != "warning" }
    }
}

func kindLabel(_ kind: String) -> String {
    switch kind {
    case "system": "System"
    case "app": "App"
    case "resource": "Resource"
    default: "Unit"
    }
}

/// The promise whose failure matters most: broken before at risk before unknown.
func worstPromise(_ u: LabUnit) -> LabPromise? {
    var worst: LabPromise?
    for p in u.promises where worst == nil || healthOf(p.state?.state).rank < healthOf(worst?.state?.state).rank {
        worst = p
    }
    return worst
}

/// That promise's own result, in the words the check wrote, or its sentence when it has none.
func promiseFact(_ p: LabPromise?) -> String {
    guard let p else { return "No result yet" }
    let said = (p.state?.result?.summary ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    if !said.isEmpty {
        return said.hasSuffix(".") ? String(said.dropLast()) : said
    }
    if !p.says.isEmpty { return p.says }
    if !p.name.isEmpty { return p.name }
    return "No result yet"
}

private func count(_ n: Int, _ one: String, _ many: String) -> String { "\(n) \(n == 1 ? one : many)" }

/// One line about a Unit, for a tile or a row: the worst promise in words when it is not
/// kept, else what its parts are doing. A draft with neither says so rather than "0 parts".
func unitFact(_ u: LabUnit) -> String {
    let errors = u.problems.filter { $0.level != "warning" }
    if !errors.isEmpty { return "Manifest has \(count(errors.count, "problem", "problems"))" }
    let w = worstPromise(u)
    let state = w?.state?.state ?? "unknown"
    if let w, state != "kept" {
        let prefix: String
        switch state {
        case "broken": prefix = "Broken: "
        case "at_risk": prefix = "At risk: "
        case "recovering": prefix = "Recovering: "
        default: prefix = ""
        }
        return prefix + promiseFact(w)
    }
    let parts = u.counts.parts
    if parts == 0 { return w != nil ? "All promises kept" : "No parts or promises yet" }
    let up = u.counts.partsUp
    return up >= parts ? "\(count(parts, "part", "parts")), all running" : "\(up) of \(count(parts, "part", "parts")) running"
}

/// How old something is, in seconds to days, for a row that says "since".
func sinceWords(_ iso: String?, now: Date = Date()) -> String {
    guard let t = LabDate.parse(iso) else { return "" }
    let s = max(0, Int(now.timeIntervalSince(t)))
    if s < 60 { return "\(s)s" }
    if s < 3600 { return "\(s / 60)m" }
    if s < 3600 * 48 { return "\(s / 3600)h" }
    return "\(s / 86400) days"
}

/// "since 12 days" when a promise or a part stopped being kept, or nothing when it is fine.
func sinceSuffix(_ state: String?, _ since: String?, now: Date = Date()) -> String {
    guard let since, !since.isEmpty, let state, !state.isEmpty, state != "kept", state != "up" else { return "" }
    return "since \(sinceWords(since, now: now))"
}

func partStateLabel(_ status: String?) -> String {
    switch status {
    case "up": "Running"
    case "down": "Stopped"
    case "unknown", nil, "": "Unknown"
    default: status ?? "Unknown"
    }
}

/// The run facts a part row shows in mono: pid and uptime, a schedule, a port.
func partFacts(_ p: LabPart, now: Date = Date()) -> String {
    var out: [String] = []
    if let pid = p.state?.pid { out.append("pid \(pid)") }
    if let since = p.state?.since, p.state?.status == "up" { out.append("up \(sinceWords(since, now: now))") }
    if let every = p.every, !every.isEmpty { out.append("every \(every)") }
    if let cron = p.cron, !cron.isEmpty { out.append(cron) }
    if let listen = p.listen, !listen.isEmpty { out.append("on \(listen)") }
    if let port = p.port { out.append("port \(port)") }
    return out.joined(separator: ", ")
}

/// Who did an event: Bench itself, the person, or the agent in a named session.
func actorLabel(_ ev: LabEvent, sessions: [Session] = []) -> String {
    switch ev.actorKind {
    case "person": "you"
    case "agent": sessions.first { $0.id == ev.actorId }.map { "agent in \($0.title)" } ?? "an agent"
    case "worker": "a worker"
    default: "Bench"
    }
}

/// "Promise broken", "Part started": what an event's kind says in words.
func eventKindWords(_ kind: String) -> String {
    let parts = kind.split(separator: ".", maxSplits: 1, omittingEmptySubsequences: false)
    let family = parts.first.map(String.init) ?? kind
    let what = parts.count > 1 ? String(parts[1]) : ""
    let word = ["promise": "Promise", "part": "Part", "unit": "Unit", "approval": "Approval"][family] ?? family
    return "\(word) \(what.replacingOccurrences(of: "_", with: " "))".trimmingCharacters(in: .whitespaces)
}

/// Events newest first, grouped under the day they happened.
struct LabDay: Identifiable {
    var key: String
    var events: [LabEvent]
    var id: String { key }
}

func groupEvents(_ events: [LabEvent], now: Date = Date()) -> [LabDay] {
    var order: [String] = []
    var groups: [String: [LabEvent]] = [:]
    for ev in events {
        let k = dayLabel(ev.at, now: now)
        if groups[k] == nil { order.append(k) }
        groups[k, default: []].append(ev)
    }
    return order.map { LabDay(key: $0, events: groups[$0] ?? []) }
}

func dayLabel(_ iso: String, now: Date = Date()) -> String {
    guard let t = LabDate.parse(iso) else { return "" }
    let cal = Calendar.current
    let day = cal.startOfDay(for: t)
    let today = cal.startOfDay(for: now)
    if day == today { return "Today" }
    if let yesterday = cal.date(byAdding: .day, value: -1, to: today), day == yesterday { return "Yesterday" }
    return LabDate.weekdayDayMonth.string(from: t)
}

func clock(_ iso: String) -> String {
    guard let t = LabDate.parse(iso) else { return "" }
    return LabDate.clock.string(from: t)
}

/// The greeting the Lab opens with. Bench has no owner name, so there is none here either.
func greeting(now: Date = Date()) -> String {
    let h = Calendar.current.component(.hour, from: now)
    if h < 12 { return "Morning" }
    if h < 18 { return "Afternoon" }
    return "Evening"
}

/// The lab as Bench knows it, for the agent a session from Home starts. It goes to the agent
/// as hidden context (the server's `context`), never as the person's own words.
func labContext(units: [LabUnit]) -> String {
    let live = units.filter { $0.stage != "archived" }
    if live.isEmpty { return "" }
    let lines = live.prefix(60).map { u -> String in
        if u.paused != nil {
            return "- \(u.name) (\(kindLabel(u.kind).lowercased()), paused by the person\(u.paused?.reason.isEmpty == false ? ": \(u.paused!.reason)" : ""))"
        }
        let w = worstPromise(u)
        let state = w?.state?.state ?? u.state
        let fact = (!state.isEmpty && state != "kept") ? ": \(promiseFact(w))" : ""
        return "- \(u.name) (\(kindLabel(u.kind).lowercased()), \(u.stage), \(healthOf(u.state).label.lowercased())\(fact))"
    }
    return "The lab as Bench knows it now (\(live.count) Units):\n\(lines.joined(separator: "\n"))"
}

/// The context and the person's words together, for a reader that wants one text.
func labPrompt(_ said: String, units: [LabUnit]) -> String {
    let ctx = labContext(units: units)
    return ctx.isEmpty ? said : ctx + "\n\nThe person asks: \(said)"
}

/// What the Home page lists under "Needs you", in the web client's order: broken promises
/// by severity, then stopped parts, then approvals not already answered.
enum LabNeed: Identifiable {
    case promise(LabUnit, LabPromise)
    case part(LabUnit, LabPart)
    case approval(Approval)

    var id: String {
        switch self {
        case .promise(let u, let p): "p-\(u.key)-\(p.name)"
        case .part(let u, let p): "part-\(u.key)-\(p.name)"
        case .approval(let a): "a-\(a.id)"
        }
    }
}

func labNeeds(_ systems: [LabUnit], approvals: [Approval]) -> [LabNeed] {
    var rows: [LabNeed] = []
    var broken: [(LabUnit, LabPromise)] = []
    // A paused System is stopped on purpose: nothing about it needs the person.
    let systems = systems.filter { !$0.isPaused && !$0.isArchived }
    for u in systems {
        for p in u.promises where p.state?.state == "broken" { broken.append((u, p)) }
    }
    let sev = { (p: LabPromise) -> Int in
        switch p.severity {
        case "critical": 0
        case "high": 1
        case "medium": 2
        default: 3
        }
    }
    broken.sort { sev($0.1) < sev($1.1) }
    for row in broken { rows.append(.promise(row.0, row.1)) }
    for u in systems {
        for p in u.parts where p.state?.status == "down" { rows.append(.part(u, p)) }
    }
    for a in approvals { rows.append(.approval(a)) }
    return rows
}

/// The start path an App frame asks for: the open URL's path and query, without the ticket
/// the native route rejects.
func appStartPath(_ open: LabOpen) -> String {
    guard let c = URLComponents(string: open.url) else { return "/" }
    var path = c.percentEncodedPath.isEmpty ? "/" : c.percentEncodedPath
    if let q = c.percentEncodedQuery {
        let kept = q.split(separator: "&").filter { !$0.hasPrefix("bench_app_ticket=") }
        if !kept.isEmpty { path += "?" + kept.joined(separator: "&") }
    }
    return path
}

enum LabDate {
    private static let plain: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()
    private static let fractional: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()

    static func iso(_ date: Date) -> String { plain.string(from: date) }

    // Parsing goes through ICU and is slow; the same timestamps are read again and again (every
    // render, every state a spec test walks), so each distinct string is parsed once.
    private static let parsedLock = NSLock()
    private static var parsed: [String: Date?] = [:]

    static func parse(_ iso: String?) -> Date? {
        guard let iso, !iso.isEmpty else { return nil }
        parsedLock.lock()
        if let hit = parsed[iso] { parsedLock.unlock(); return hit }
        parsedLock.unlock()
        let d = fractional.date(from: iso) ?? plain.date(from: iso)
        parsedLock.lock()
        if parsed.count > 20_000 { parsed.removeAll() }
        parsed[iso] = .some(d)
        parsedLock.unlock()
        return d
    }

    static let weekdayDayMonth: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "EEE d MMM"
        return f
    }()

    static let clock: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "HH:mm"
        return f
    }()
}
