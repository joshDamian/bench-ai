import Foundation
import Observation

/// The Lab's index, kept alive beside BenchStore: the list every Lab view draws, the gate's
/// open questions, the machines and what the lab spent today, and the one place that reads
/// them. A failed read keeps the last one and says what happened, so a page does not go blank
/// because the server blinked (web/api.mjs's `lab`/`labError`).
@MainActor
@Observable
final class LabStore {
    let api: BenchAPI
    var units: [LabUnit] = []
    var index: LabIndex?
    /// What every session in the lab cost today.
    var spend = LabSpend()
    /// The gate's questions for the person, oldest first.
    var approvals: [LabApproval] = []
    /// The machines the server knows, besides itself.
    var workers: [LabWorker] = []
    /// Whether a read has ever finished, so empty means "nothing yet" rather than "not read".
    var loaded = false
    var loading = false
    var error: String?
    var lastLoaded: Date?

    private var inFlight = false

    /// Pinned to Home, oldest pin first: "unit:<id>" and "project:<id>". Kept on the server, so
    /// the phone and the Mac show the same; a server without pins (404) has none.
    var pins: [String] = []

    func isPinned(_ key: String) -> Bool { pins.contains(key) }

    /// "Pin to Home" / "Unpin from Home". `kind` is "unit" or "project".
    func setPinned(kind: String, id: String, _ on: Bool) async throws {
        let key = "\(kind):\(id)"
        #if DEBUG
        if LabPreviewStates.on { pins = on ? pins.filter { $0 != key } + [key] : pins.filter { $0 != key }; LabPreviewStates.pins = pins; return }
        #endif
        let d = try await api.call("/api/v1/pins", method: "POST", body: ["kind": kind, "id": id, "pinned": on])
        pins = Self.pins(from: d)
    }

    /// The pin list in the server's answer, oldest first.
    nonisolated static func pins(from data: Data) -> [String] {
        guard let v = try? JSONDecoder().decode(JSONValue.self, from: data), case .array(let list)? = v["pins"] else { return [] }
        return list.compactMap { p -> (String, String)? in
            guard let kind = p["kind"].string, let id = p["id"].string else { return nil }
            return ("\(kind):\(id)", p["at"].string ?? "")
        }
        .sorted { $0.1 < $1.1 }
        .map(\.0)
    }

    private func readPins() async {
        do { pins = Self.pins(from: try await api.call("/api/v1/pins")) }
        catch let e as BenchError where e.status == 404 { pins = [] }
        catch {}
    }

    init(api: BenchAPI) {
        self.api = api
    }

    var live: [LabUnit] { units.filter { $0.stage != "archived" } }
    var systems: [LabUnit] { live.filter { $0.kind == "system" } }
    var apps: [LabUnit] { live.filter { $0.kind == "app" } }
    var drafts: [LabUnit] { live.filter { $0.stage == "draft" } }

    /// Home's grid: live Systems and every Draft that is not an App, worst first. A Draft is
    /// a System on trial, so it sits in the same grid with its chip rather than a list apart.
    var tiles: [LabUnit] {
        live.filter { !$0.isPaused && ($0.kind == "system" || ($0.stage == "draft" && $0.kind != "app")) }
            .sorted {
                if $0.attention != $1.attention { return $0.attention < $1.attention }
                if $0.isDraft != $1.isDraft { return !$0.isDraft }
                if $0.area != $1.area { return $0.area.localizedCompare($1.area) == .orderedAscending }
                return $0.name.localizedCompare($1.name) == .orderedAscending
            }
    }

    /// Systems the person paused on purpose: shown quietly, never as trouble.
    var paused: [LabUnit] { live.filter(\.isPaused).sorted { ($0.paused?.at ?? "") > ($1.paused?.at ?? "") } }

    /// Units at the end of their life, kept with their history.
    var archived: [LabUnit] { units.filter(\.isArchived).sorted { $0.name.localizedCompare($1.name) == .orderedAscending } }

    /// The Apps Home launches: standalone ones, not the dashboards a System owns.
    var launchers: [LabUnit] { apps.filter { $0.owner.isEmpty && $0.stage != "draft" } }

    func find(_ ref: String?) -> LabUnit? {
        guard let ref, !ref.isEmpty else { return nil }
        return units.first { $0.ref == ref || $0.id == ref || $0.slug == ref || $0.key == ref }
    }

    /// The Units whose manifests live in a project: what that project ships.
    func ships(project id: String) -> [LabUnit] {
        live.filter { $0.project?.id == id }
            .sorted { ($0.kind == "system" ? 0 : 1, $0.name) < ($1.kind == "system" ? 0 : 1, $1.name) }
    }

    /// Reads the list, the gate's questions and the machines. `quiet` is the refresh on a
    /// timer: it changes nothing a person would see, so it does not raise the loading state.
    func load(quiet: Bool = false) async {
        if inFlight { return }
        #if DEBUG
        if LabPreviewStates.on { units = LabPreviewStates.lab(); pins = LabPreviewStates.pins; loaded = true; error = nil; lastLoaded = Date(); return }
        #endif
        inFlight = true
        if !quiet { loading = true }
        defer { inFlight = false; loading = false }
        async let list = api.labUnits()
        async let asked = api.labApprovals()
        async let machines = api.workers()
        do {
            let r = try await list
            units = r.units
            index = r.index
            spend = r.spend ?? LabSpend()
            loaded = true
            error = nil
            lastLoaded = Date()
        } catch {
            guard let shown = error.shown else { return }
            self.error = shown
            loaded = true
        }
        // The questions and the machines are worth showing even when one of them fails; a
        // failure here keeps what was there.
        if let a = try? await asked { approvals = a.sorted { $0.id < $1.id } }
        if let w = try? await machines { workers = w }
        await readPins()
    }

    /// One Unit, whole: the page's read, which carries the manifest the list leaves out.
    func read(_ ref: String) async throws -> LabUnit {
        #if DEBUG
        if LabPreviewStates.on, let u = LabPreviewStates.lab().first(where: { $0.ref == ref || $0.slug == ref }) { return u }
        #endif
        return try await api.labUnit(ref)
    }

    func events(unit: String, limit: Int = 50, before: Int64? = nil) async throws -> LabEvents {
        #if DEBUG
        if LabPreviewStates.on { return LabEvents(events: before == nil ? LabPreviewStates.events(find(unit)?.slug ?? unit) : []) }
        #endif
        return try await api.labEvents(unit: unit, limit: limit, before: before)
    }

    func open(_ ref: String) async throws -> LabOpen {
        try await api.openUnit(ref)
    }

    /// Pause, resume, archive or restore, and put the answer into the list at once.
    @discardableResult
    func lifecycle(_ ref: String, _ action: String, reason: String? = nil, apps: String? = nil) async throws -> LabUnit {
        let u = try await api.lifecycle(ref, action, reason: reason, apps: apps)
        if let i = units.firstIndex(where: { $0.ref == u.ref }) {
            var merged = u
            merged.manifest = nil
            units[i] = merged
        }
        await load(quiet: true)
        return u
    }

    /// Answers one of the gate's questions and takes it off the list at once; the next read
    /// confirms it.
    func answer(_ a: LabApproval, allow: Bool, always: Bool = false) async throws {
        try await api.answerLabApproval(a.id, allow: allow, always: always)
        approvals.removeAll { $0.id == a.id }
        await load(quiet: true)
    }
}
