import XCTest
@testable import Bench

// The screen specs, walked over their whole state domain (docs/UI-RULES.md §5). Every state
// is held to R1 (no Bench term), R2 (no raw field), R3 (each fact once, no line repeating its
// title), R5 (the required elements), R6 (exactly one primary action, with the right words)
// and R7 (conversations kept and closed, never lost).

private let now = LabDate.parse("2026-12-13T10:00:00Z")!
private func ago(_ minutes: Double) -> String { LabDate.iso(now.addingTimeInterval(-minutes * 60)) }

enum Fixture {
    /// What the server really says about a provider that is not signed in: never for the screen.
    static let rawReason = "Not logged in: run CLAUDE_CONFIG_DIR=~/.claude claude, then /login"
    /// Raw server text the coordinator's review found, checked in every state of every walk.
    static let leaks = ["CLAUDE_CONFIG_DIR", "/login", "run claude", "=", "~/", "degraded", "Degraded", "agent part", "job part", "events.summary", "part.", "unit."]

    static func leaked(_ spec: ScreenSpec) -> [String] {
        spec.elements.flatMap { e in e.words.flatMap { w in leaks.filter { w.contains($0) }.map { "\(spec.screen) \(e.id): '\($0)' in \"\(w)\"" } } }
    }
    /// `waiting`: its own checks pass, but an automation it uses (Vault) is failing (the server's "degraded").
    enum Health: CaseIterable { case ok, failing, unknown, waiting }
    enum Conversation: CaseIterable { case none, running, waiting, done, closed }
    enum Provider: CaseIterable { case ready, fallback, none }
    /// Home's code: none at all, only quiet projects, a few busy ones among quiet ones, more busy ones than fit.
    enum Code: CaseIterable { case none, quiet, few, many }

    static func code(_ c: Code) -> [HomeProject] {
        let quiet = [HomeProject(id: "q1", name: "amebo-archive", lastAt: ago(60 * 24 * 30)),
                     HomeProject(id: "q2", name: "throwaway"),
                     HomeProject(id: "q3", name: "postcard-gallery", lastAt: ago(60 * 24 * 8))]
        switch c {
        case .none: return []
        case .quiet: return quiet
        case .few:
            return quiet + [HomeProject(id: "p2", name: "kron", lastAt: ago(180)),
                            HomeProject(id: "p1", name: "Research code", active: 1, review: 1, lastAt: ago(20), runs: ["Meme hunter"])]
        case .many:
            return quiet + [
                HomeProject(id: "m1", name: "kron", lastAt: ago(180)),
                HomeProject(id: "m2", name: "moments", lastAt: ago(60 * 24 * 2)),
                HomeProject(id: "m3", name: "js-runner", active: 2, lastAt: ago(60)),
                HomeProject(id: "m4", name: "bench-ai", running: 1, lastAt: ago(1), runs: ["Bench"]),
                HomeProject(id: "m5", name: "trading", active: 1, failed: 1, lastAt: ago(30), runs: ["Meme hunter", "Book keeper", "Trader board"]),
                HomeProject(id: "m6", name: "Research code", active: 1, review: 1, lastAt: ago(20), runs: ["Meme hunter"]),
                HomeProject(id: "m7", name: "novara-mobileapp", lastAt: ago(60 * 24 * 6)),
                HomeProject(id: "m8", name: "josh-portfolio", lastAt: ago(60 * 5)),
                HomeProject(id: "m9", name: "azza-whatsapp-bot", active: 1, lastAt: ago(60 * 24)),
            ]
        }
    }

    static func unit(_ name: String, slug: String, health: Health, live: Bool = true, paused: Bool = false, area: String = "Money") -> LabUnit {
        var u = LabUnit()
        u.id = slug; u.slug = slug; u.key = slug; u.name = name; u.kind = "system"; u.area = area
        u.stage = live ? "live" : "draft"
        u.purpose = "Scans new token launches, grades callers and trades small under written rules."
        u.project = nil
        u.root = "trading"
        var scan = LabPart(name: "scanner", kind: "observed", says: "", every: "2m")
        scan.state = LabPartState(status: "up")
        var trade = LabPart(name: "trade", kind: "observed", says: "", cron: "*/5 * * * *", spends: "money")
        trade.state = LabPartState(status: "up")
        var stream = LabPart(name: "stream", kind: "observed", says: "")
        stream.title = "Launch stream"
        stream.state = LabPartState(status: health == .failing ? "down" : "up")
        u.parts = [scan, trade, stream]
        let st: String
        switch health {
        case .ok, .waiting: st = "kept"
        case .failing: st = "broken"
        case .unknown: st = "unknown"
        }
        u.promises = [
            LabPromise(name: "stream-alive", says: "The launch stream wrote to its log in the last 15 minutes", severity: "high",
                       state: LabPromiseState(state: st, since: ago(60 * 15))),
            LabPromise(name: "scanning", says: "The scanner ran in the last 10 minutes", severity: "high",
                       state: LabPromiseState(state: health == .unknown ? "unknown" : "kept", since: ago(60 * 16))),
        ]
        u.state = st
        switch health {
        case .waiting:
            // The server marks only a live, unpaused automation as waiting.
            if live && !paused {
                u.state = "degraded"
                u.waitingOn = [LabWaitRef(id: "vault-keeper", slug: "vault-keeper", name: "Vault")]
                u.pulse = LabPulse(state: "failing", text: "Waiting on Vault", since: ago(60 * 5))
            }
        case .ok: u.pulse = LabPulse(state: "ok", text: "Scanner ran", at: ago(3))
        case .failing: u.pulse = LabPulse(state: "failing", text: "Nothing new", at: ago(60 * 24 * 13), promise: u.promises[0].says)
        case .unknown: u.pulse = nil
        }
        if !live { u.pulse = nil }
        if paused {
            u.paused = LabPause(at: ago(30), by: "person", reason: "Rebuilding the stream on the new RPC.")
            u.state = "paused"
            u.pulse = nil
        }
        u.declared = .object(["policy": .object(["restart": .string("ask"), "manifest_change": .string("ask")])])
        return u
    }

    static func others() -> [LabUnit] {
        var app = LabUnit()
        app.id = "board"; app.slug = "board"; app.name = "Trader board"; app.kind = "app"; app.owner = "book"; app.state = "kept"
        var vault = LabUnit()
        vault.id = "vault"; vault.slug = "vault"; vault.name = "Vault"; vault.kind = "app"; vault.state = "kept"
        var kb = LabUnit()
        kb.id = "kb"; kb.slug = "kb"; kb.name = "Trading knowledge base"; kb.kind = "resource"; kb.purpose = "What is known about markets."
        var draft = unit("Gap scanner", slug: "gap", health: .unknown, live: false, area: "Work")
        draft.parts = []; draft.promises = []
        return [unit("Book keeper", slug: "book", health: .ok), app, vault, kb, draft]
    }

    /// The automation's App, as a pause of it reaches the App: kept open (system_paused), stopped
    /// with it (paused.with), paused on its own, or not at all.
    static func memeBoard(_ pause: AppPause, system: LabUnit, reason: String = "") -> LabUnit {
        var a = LabUnit()
        a.id = "meme-board"; a.slug = "meme-board"; a.name = "Meme board"; a.kind = "app"; a.owner = system.slug; a.state = "kept"
        switch pause {
        case .none: break
        case .systemPaused:
            a.systemPaused = LabPauseRef(id: system.id, slug: system.slug, name: system.name, at: ago(30), reason: "Rebuilding the stream.")
        case .stoppedWith:
            a.state = "paused"
            a.paused = LabPause(at: ago(30), by: "person", reason: "Paused with \(system.name).", with: LabPauseRef(id: system.id, slug: system.slug, name: system.name))
        case .paused:
            a.state = "paused"
            a.paused = LabPause(at: ago(30), by: "person", reason: reason)
        }
        return a
    }

    static func providers(_ p: Provider) -> ([ProviderInfo], Defaults) {
        let models = [ModelInfo(id: "opus", name: "opus", display_name: "Opus 5.5", enabled: true)]
        switch p {
        case .ready:
            return ([ProviderInfo(id: "claude", name: "Claude", enabled: true, ready: true, reason: nil, models: models)], Defaults(providerId: "claude", modelId: "opus"))
        case .fallback:
            return ([ProviderInfo(id: "claude", name: "Claude", enabled: true, ready: false, reason: Fixture.rawReason, models: models),
                     ProviderInfo(id: "deepseek", name: "DeepSeek", enabled: true, ready: true, reason: nil, models: [])], Defaults(providerId: "claude"))
        case .none:
            return ([ProviderInfo(id: "claude", name: "Claude", enabled: true, ready: false, reason: Fixture.rawReason, models: models)], Defaults(providerId: "claude"))
        }
    }

    static func choice(_ p: Provider) -> StartChoice {
        let (ps, d) = providers(p)
        return startChoice(providers: ps, defaults: d, picked: nil)
    }

    static func session(_ id: String, _ c: Conversation, unit: String, context: Bool = true) -> Session? {
        guard c != .none else { return nil }
        var r: [String: Any] = ["id": id, "project_id": NSNull(), "title": "Why is the launch stream silent?", "unit_id": unit,
                                "created_at": ago(40), "updated_at": ago(30), "model_id": "opus",
                                "last_said": "I can make the stream retry on that error and start it again. May I?"]
        switch c {
        case .running: r["status"] = "running"
        case .waiting: r["status"] = "waiting"
        case .done: r["status"] = "idle"; r["title"] = "How did it do this week?"
        case .closed: r["status"] = "idle"; r["archived_at"] = ago(20); r["title"] = "Change the max position to $20"
        case .none: break
        }
        if context { r["unit_context"] = ["notes": true, "checks": 3, "events": 20] }
        return try? JSONDecoder().decode(Session.self, from: JSONSerialization.data(withJSONObject: r))
    }

    static func approval(_ session: String) -> Approval {
        try! JSONDecoder().decode(Approval.self, from: JSONSerialization.data(withJSONObject: [
            "id": "a1", "session_id": session, "tool": "Bash", "title": "Book keeper asks to change the Launch stream job",
            "reason": "Retry when the socket closes, then start the stream."]))
    }
}

final class HomeSpecTests: XCTestCase {
    func testEveryHomeStateHoldsTheRules() {
        var states = 0
        for health in Fixture.Health.allCases {
            for live in [true, false] {
                for paused in [false, true] {
                    for full in [false, true] {
                        for gate in [false, true] {
                            for ask in [false, true] {
                                for provider in Fixture.Provider.allCases {
                                    for code in Fixture.Code.allCases {
                                        for loaded in [true, false] {
                                            // stop: at the pause, the person chose to stop its App too (else it stayed open).
                                            for stop in [false, true] {
                                                states += 1
                                                check(health: health, live: live, paused: paused, full: full, gate: gate, ask: ask,
                                                      provider: provider, code: code, loaded: loaded, stop: stop)
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
        XCTAssertEqual(states, 4 * 2 * 2 * 2 * 2 * 2 * 3 * 4 * 2 * 2)
    }

    private func check(health: Fixture.Health, live: Bool, paused: Bool, full: Bool, gate: Bool, ask: Bool,
                       provider: Fixture.Provider, code: Fixture.Code, loaded: Bool, stop: Bool) {
        let label = "\(health) live=\(live) paused=\(paused) full=\(full) gate=\(gate) ask=\(ask) \(provider) code=\(code) loaded=\(loaded) stop=\(stop)"
        let subject = Fixture.unit("Meme hunter", slug: "meme", health: health, live: live, paused: paused)
        // Its App: kept open or stopped with it while it is paused.
        let board = Fixture.memeBoard(paused ? (stop ? .stoppedWith : .systemPaused) : AppPause.none, system: subject)
        let units = [subject] + (full ? Fixture.others() + [board] : [])
        var gates: [LabApproval] = []
        if gate {
            var a = LabApproval()
            a.id = 7; a.unitId = subject.id; a.unitName = subject.name; a.action = "restart"; a.part = "stream"; a.actorKind = "agent"; a.at = ago(5)
            gates = [a]
        }
        let asks = ask ? [HomeAsk(id: "s1", title: "Why is the launch stream silent?", unitName: subject.name, unitRef: subject.ref, at: ago(4))] : []
        let ps = Fixture.code(code)
        let spec = HomeSpec.of(HomeInput(units: units, gate: gates, asks: asks, projects: ps, choice: Fixture.choice(provider), loaded: loaded, now: now))

        // R1, R2 (with the server's raw forms), R3.
        let defects = SpecRules.defects(spec) + Fixture.leaked(spec)
        XCTAssertTrue(defects.isEmpty, "\(label): \(defects.joined(separator: "; "))")
        // R15: one page title, bold; every state, sentence and value regular.
        XCTAssertEqual(spec.elements.filter { $0.type == .title }.map(\.id).count, 1, "\(label): one page title")

        // R5: every essential, in every state.
        for id in ["date", "greeting", "search", "settings", "composer", "section:apps", "section:automations", "section:code"] {
            XCTAssertNotNil(spec.element(id), "\(label): no \(id)")
        }
        XCTAssertEqual(spec.element("greeting")?.ui, "home.header")
        XCTAssertEqual(spec.all(.suggestion).count, 3, "\(label): three suggestions")
        let failing = live && !paused && health == .failing
        if failing {
            XCTAssertNotNil(spec.element("need:meme"), "\(label): the problem needs you")
            XCTAssertEqual(spec.element("need:meme")?.text, "Launch stream is silent")
            XCTAssertEqual(spec.element("need:meme")?.secondary.first, "Meme hunter · since \(whenWords(ago(60 * 24 * 13), now: now))",
                           "since the pulse's time, not the check's first failure")
            // What was seen, then the cause; never the check's own sentence.
            XCTAssertEqual(spec.element("need:meme")?.secondary.dropFirst().first, "Nothing new for 13 days.")
            XCTAssertFalse(spec.element("need:meme")!.secondary.contains { $0.hasPrefix("Its check") || $0.contains("wrote to its log") })
            XCTAssertEqual(spec.items("needs:need:meme").first?.text, "Ask Meme hunter")
            XCTAssertEqual(spec.items("needs:need:meme").last?.text, "Details")
            XCTAssertEqual(spec.all(.suggestion).first?.text, "Why is Meme hunter's launch stream silent?")
            XCTAssertEqual(spec.element("auto:meme")?.badge, "Nothing new for 13 days")
            XCTAssertEqual(spec.element("auto:meme")?.tone, .bad)
        } else {
            XCTAssertNil(spec.element("need:meme"), "\(label): nothing about it needs you")
        }
        // Not live, with its jobs and checks written, it waits only for the person: it needs them.
        XCTAssertEqual(spec.element("section:needs") != nil, failing || gate || ask || !live, "\(label): Needs you only when something does")
        XCTAssertEqual(spec.all(.needs).count, (failing ? 1 : 0) + (gate ? 1 : 0) + (ask ? 1 : 0) + (live ? 0 : 1), "\(label): one card per problem")
        if !live {
            XCTAssertEqual(spec.element("ready:meme")?.text, "Meme hunter is ready to go live", label)
            XCTAssertEqual(spec.items("needs:ready:meme").map(\.text), ["Set it up"], label)
        }
        for n in spec.all(.needs) { XCTAssertEqual(n.ui, "home.needs"); XCTAssertFalse(spec.items("needs:\(n.id)").isEmpty, "\(label): \(n.id) has its actions") }
        // Every automation by area; not live ones apart; apps; code and knowledge.
        XCTAssertEqual(spec.element(live ? "auto:meme" : "ready:meme") != nil, true, "\(label): the automation is listed")
        XCTAssertNil(spec.element("draft:meme"), "\(label): no not-live cards on Home")
        if !live { XCTAssertNil(spec.element("auto:meme")) }
        if full {
            for id in ["auto:book", "app:board", "app:vault", "notlive:line", "apps:all"] { XCTAssertNotNil(spec.element(id), "\(label): \(id)") }
            // The line counts every automation not live yet, the ready one included when it is a draft.
            XCTAssertEqual(spec.element("notlive:line")?.text, live ? "1 not live yet" : "2 not live yet", label)
            XCTAssertEqual(spec.element("notlive:line")?.target, "all:automations?state=notlive", label)
            XCTAssertEqual(spec.element("app:board")?.secondary, ["Book keeper"], "an App says what it belongs to")
            XCTAssertEqual(spec.element("auto:book")?.badge, "Scanner ran 3m ago")
        }
        // Code: only the busy projects, busiest first, at most six, then "All code · N" last.
        let codeCards = spec.items("code").filter { $0.id.hasPrefix("project:") }
        let all = spec.element("code:all")
        switch code {
        case .none:
            XCTAssertTrue(codeCards.isEmpty, label); XCTAssertNil(all, label)
        case .quiet:
            XCTAssertTrue(codeCards.isEmpty, "\(label): nothing busy, no project card")
            XCTAssertEqual(all?.text, "All code · 3", label)
        case .few:
            XCTAssertEqual(codeCards.map(\.id), ["project:p1", "project:p2"], "\(label): busiest first")
            XCTAssertEqual(spec.element("project:p1")?.badge, "1 change waits for your review", label)
            XCTAssertEqual(spec.element("project:p1")?.secondary, ["Runs Meme hunter"], label)
            XCTAssertEqual(spec.element("project:p2")?.badge, "Worked on 3h ago", label)
            XCTAssertEqual(spec.element("project:p2")?.secondary, [], "\(label): nothing runs from it, so no line")
            XCTAssertEqual(all?.text, "All code · 5", label)
        case .many:
            XCTAssertEqual(codeCards.map(\.id), ["project:m5", "project:m6", "project:m4", "project:m3", "project:m9"], "\(label): five, busiest first")
            XCTAssertEqual(spec.element("project:m5")?.badge, "1 change fails its checks", label)
            XCTAssertEqual(spec.element("project:m5")?.secondary, ["Runs Meme hunter, Book keeper and 1 more"], label)
            XCTAssertEqual(spec.element("project:m4")?.badge, "Bench is changing it now", label)
            XCTAssertEqual(spec.element("project:m3")?.badge, "2 changes in progress", label)
            XCTAssertEqual(all?.text, "All code · 12", label)
        }
        if let all {
            XCTAssertEqual(spec.items("code").last?.id, "code:all", "\(label): All code is the last entry")
            XCTAssertEqual(all.target, "projects", label)
        }
        // R3: no line is the same on two code cards.
        let lines = codeCards.flatMap(\.secondary)
        XCTAssertEqual(lines.count, Set(lines).count, "\(label): a line repeated across code cards: \(lines)")
        // The knowledge fills what the code leaves of the five cards.
        if full { XCTAssertEqual(spec.items("code").filter { $0.id.hasPrefix("knowledge:") }.count, min(1, HomeCode.limit - codeCards.count), "\(label): knowledge in what is left") }
        XCTAssertLessThanOrEqual(spec.items("code").filter { $0.role == .row && $0.id != "code:all" }.count, 5, label)
        // An App whose automation is paused: on Home, said once in the All Apps entry (no card,
        // no pause line); in the Apps view, the pause mark and its line, and stopped, quieter.
        if full {
            let home = spec.element("app:meme-board")
            if paused {
                XCTAssertNil(home, "\(label): a paused App is not on Home")
                XCTAssertEqual(spec.element("apps:all")?.secondary, ["Meme board is paused"], label)
                XCTAssertFalse(spec.elements.flatMap(\.words).contains { $0 == "Meme hunter is paused" || $0.hasPrefix("Paused with") }, "\(label): no pause line on Home")
            } else {
                XCTAssertEqual(home?.secondary, ["Meme hunter"], "\(label): what it belongs to")
                XCTAssertEqual(home?.tone, .plain, label)
                XCTAssertEqual(spec.element("apps:all")?.secondary, [], "\(label): nothing paused, no line")
            }
            let tile = HomeSpec.of(HomeInput(units: units, choice: Fixture.choice(.ready), now: now), full: true).element("app:meme-board")
            XCTAssertEqual(tile?.target, "app:meme-board", label)
            switch (paused, stop) {
            case (false, _): XCTAssertEqual(tile?.glyph, .app, label); XCTAssertEqual(tile?.tone, .plain, label); XCTAssertEqual(tile?.secondary, ["Meme hunter"], label)
            case (true, false): XCTAssertEqual(tile?.glyph, .paused, label); XCTAssertEqual(tile?.tone, .plain, label); XCTAssertEqual(tile?.secondary, ["Meme hunter is paused"], label)
            case (true, true): XCTAssertEqual(tile?.glyph, .paused, label); XCTAssertEqual(tile?.tone, .muted, label); XCTAssertEqual(tile?.secondary, ["Paused with Meme hunter"], label)
            }
        }
        // Worst first.
        let autos = spec.items("automations").filter { $0.role == .row }
        if full && failing { XCTAssertEqual(autos.first?.id, "auto:meme", "\(label): worst first") }
        if live && paused { XCTAssertEqual(spec.element("auto:meme")?.glyph, .paused) }
        // Waiting: no card of its own (the failing one has it); its row says what it waits on, in attention order.
        if health == .waiting && live && !paused {
            XCTAssertNil(spec.element("need:meme"), label)
            XCTAssertEqual(spec.element("auto:meme")?.badge, "Waiting on Vault", label)
            XCTAssertEqual(spec.element("auto:meme")?.tone, .warn, label)
            XCTAssertEqual(spec.element("auto:meme")?.glyph, .linked, label)
            if full { XCTAssertEqual(autos.first?.id, "auto:meme", "\(label): before the passing ones") }
        } else {
            XCTAssertFalse(spec.elements.contains { $0.glyph == .linked }, label)
        }

        // R6: one primary action, Start; Start is off when nothing can run.
        XCTAssertEqual(spec.primary.map(\.text), ["Start"], label)
        switch provider {
        case .ready: XCTAssertNil(spec.element("model-line"))
        case .fallback: XCTAssertEqual(spec.element("model-line")?.text, "Claude is not signed in on this server, so this runs on DeepSeek.")
        case .none:
            XCTAssertEqual(spec.element("model-line")?.tone, .bad)
            XCTAssertEqual(spec.element("start")?.tone, .muted)
        }
        XCTAssertEqual(spec.element("loading") != nil, !loaded)
    }

    /// Nothing pinned; one of each kind pinned; more of each kind pinned than Home has room for.
    enum Pins: CaseIterable { case none, one, moreThanFit }

    /// The one rule for every section (Design-brief.md): limits, busiest first, pinned first and
    /// inside the limit, "All … · N" last, over health × live × paused × gate × ask × code ×
    /// pins × many × Apps paused (0, 1, 2, 3 or more).
    func testEveryHomeSelectionHoldsTheRule() {
        var states = 0
        for health in Fixture.Health.allCases {
            for live in [true, false] {
                for paused in [false, true] {
                    for gate in [false, true] {
                        for ask in [false, true] {
                            for code in Fixture.Code.allCases {
                                for pins in Pins.allCases {
                                    for many in [false, true] {
                                        for appsPaused in 0...3 {
                                            states += 1
                                            select(health: health, live: live, paused: paused, gate: gate, ask: ask, code: code, pins: pins, many: many, appsPaused: appsPaused)
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
        XCTAssertEqual(states, 4 * 2 * 2 * 2 * 2 * 4 * 3 * 2 * 4)
    }

    private func select(health: Fixture.Health, live: Bool, paused: Bool, gate: Bool, ask: Bool, code: Fixture.Code, pins pinAxis: Pins, many: Bool, appsPaused: Int) {
        let pinned = pinAxis != .none
        let label = "\(health) live=\(live) paused=\(paused) gate=\(gate) ask=\(ask) code=\(code) pins=\(pinAxis) many=\(many) appsPaused=\(appsPaused)"
        let subject = Fixture.unit("Meme hunter", slug: "meme", health: health, live: live, paused: paused)
        var units = [subject] + Fixture.others()
        if many {
            for i in 0..<10 { units.append(Fixture.unit("Quiet \(i)", slug: "quiet\(i)", health: .ok, area: i % 2 == 0 ? "Work" : "Play")) }
            for i in 0..<2 { units.append(Fixture.unit("Stuck \(i)", slug: "stuck\(i)", health: .failing)) }
            for i in 0..<2 { units.append(Fixture.unit("Ready \(i)", slug: "ready\(i)", health: .unknown, live: false, area: "Play")) }
            for i in 0..<3 {
                var d = Fixture.unit("Idea \(i)", slug: "idea\(i)", health: .unknown, live: false, area: "Work")
                d.parts = []
                units.append(d)
            }
            for i in 0..<12 {
                var a = LabUnit(); a.id = "app\(i)"; a.slug = a.id; a.name = "App \(i)"; a.kind = "app"; a.state = "kept"
                units.append(a)
            }
        }
        // The first Apps are reached by a pause, each a different way: kept open, stopped with
        // Book keeper, paused on their own; "3 or more" is four when there are enough.
        let appAt = units.indices.filter { units[$0].isApp }
        for (n, i) in appAt.prefix(appsPaused >= 3 ? 4 : appsPaused).enumerated() {
            let book = units.first { $0.slug == "book" }!
            switch n % 3 {
            case 0: units[i].systemPaused = LabPauseRef(id: book.id, slug: book.slug, name: book.name, at: ago(30), reason: "")
            case 1: units[i].state = "paused"; units[i].paused = LabPause(at: ago(30), by: "person", reason: "Paused with Book keeper.",
                                                                          with: LabPauseRef(id: book.id, slug: book.slug, name: book.name))
            default: units[i].state = "paused"; units[i].paused = LabPause(at: ago(30), by: "person", reason: "")
            }
        }
        let projects = Fixture.code(code)
        let pins: [String]
        switch pinAxis {
        case .none: pins = []
        case .one: pins = ["unit:quiet9", "unit:app11", "unit:book", "project:q2"]
        case .moreThanFit:
            // Six Apps from the last (the first, maybe paused, among them), seven automations
            // from the last, every project: more than each section has room for.
            let a = units.filter(\.isApp)
            let appPins = (Array(a.reversed().prefix(5)) + [a[0]]).map { "unit:\($0.id)" }
            let autoPins = units.filter { $0.kind == "system" && !$0.isDraft }.reversed().prefix(7).map { "unit:\($0.id)" }
            pins = Array(NSOrderedSet(array: appPins + autoPins).array as! [String]) + projects.map { "project:\($0.id)" }
        }
        var gates: [LabApproval] = []
        if gate {
            var a = LabApproval()
            a.id = 7; a.unitId = subject.id; a.unitName = subject.name; a.action = "restart"; a.part = "stream"; a.actorKind = "agent"; a.at = ago(5)
            gates = [a]
        }
        let asks = ask ? [HomeAsk(id: "s1", title: "Why is the launch stream silent?", unitName: subject.name, unitRef: subject.ref, at: ago(4))] : []
        // Book keeper's App was opened here a minute ago: it comes first among the unpinned.
        let spec = HomeSpec.of(HomeInput(units: units, gate: gates, asks: asks, projects: projects, choice: Fixture.choice(.ready),
                                         now: now, pins: pins, appOpened: ["board": now.timeIntervalSince1970 - 60]))
        let defects = SpecRules.defects(spec) + Fixture.leaked(spec)
        XCTAssertTrue(defects.isEmpty, "\(label): \(defects.joined(separator: "; "))")
        XCTAssertEqual(spec.elements.filter { $0.type == .title }.count, 1, label)
        XCTAssertEqual(spec.primary.map(\.text), ["Start"], label)

        let live_ = units.filter { !$0.isArchived }
        let autos = live_.filter { $0.kind == "system" && !$0.isDraft }
        let apps = live_.filter { $0.isApp && !$0.isDraft }

        // Needs you: at most three cards, then "N more need you".
        let cards = spec.all(.needs)
        let total = live_.filter { $0.kind == "system" && !$0.isDraft && !$0.isPaused && autoHealth($0) == .failing }.count
            + (gate ? 1 : 0) + (ask ? 1 : 0) + live_.filter(HomeSpec.readyToGoLive).count
        XCTAssertEqual(cards.count, min(total, 3), label)
        if total > 3 {
            XCTAssertEqual(spec.element("needs:more")?.text, total - 3 == 1 ? "1 more needs you" : "\(total - 3) more need you", label)
            XCTAssertEqual(spec.element("needs:more")?.target, "all:needs", label)
            XCTAssertEqual(HomeSpec.of(HomeInput(units: units, gate: gates, asks: asks, choice: Fixture.choice(.ready), now: now), full: true).all(.needs).count, total,
                           "\(label): the full view has every card")
        } else {
            XCTAssertNil(spec.element("needs:more"), label)
        }
        // Apps: the pinned ones first (in pin order), then the one opened here last, then by
        // name; a paused one only when pinned; at most four in all, then "All Apps · N" last.
        let tiles = spec.items("apps").filter { $0.role == .tile }
        let pinnedApps = pins.compactMap { p in apps.first { "unit:\($0.id)" == p } }
        let opened: (LabUnit) -> Bool = { $0.id == "board" }
        let restApps = apps.filter { a in !pinnedApps.contains { $0.id == a.id } && appPause(a) == .none }.sorted { a, b in
            if opened(a) != opened(b) { return opened(a) }
            return a.name.localizedCompare(b.name) == .orderedAscending
        }
        let expectedApps = Array((pinnedApps + restApps).prefix(4))
        XCTAssertEqual(tiles.map(\.id), expectedApps.map { "app:\($0.ref)" }, label)
        for (t, a) in zip(tiles, expectedApps) {
            let owner = a.owner.isEmpty ? nil : live_.first { $0.slug == a.owner }
            XCTAssertEqual(t.secondary, [appBelongs(a, owner: owner)], "\(label): \(a.name) says what it belongs to")
            XCTAssertEqual(t.pinned, pinnedApps.contains { $0.id == a.id }, "\(label): \(a.name) pin mark")
            XCTAssertEqual(t.tone, .plain, "\(label): \(a.name) is not faded on Home")
            XCTAssertEqual(t.glyph, appPause(a) == .none ? .app : .paused, "\(label): \(a.name) pause mark")
        }
        if pinAxis == .moreThanFit { XCTAssertEqual(tiles.map(\.id), pinnedApps.prefix(4).map { "app:\($0.ref)" }, "\(label): the first four pins") }
        XCTAssertEqual(spec.items("apps").last?.id, "apps:all", label)
        XCTAssertEqual(spec.element("apps:all")?.text, "All Apps · \(apps.count)", label)
        let pausedNames = apps.filter { appPause($0) != .none }.map(\.name).sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
        let pausedWords: [String] = pausedNames.isEmpty ? [] : pausedNames.count == 1 ? ["\(pausedNames[0]) is paused"]
            : pausedNames.count == 2 ? ["\(pausedNames[0]) and \(pausedNames[1]) are paused"] : ["\(pausedNames.count) Apps are paused"]
        XCTAssertEqual(spec.element("apps:all")?.secondary, pausedWords, label)
        XCTAssertEqual(pausedNames.count, min(appAt.count, appsPaused >= 3 ? 4 : appsPaused), label)
        // Automations: pinned first, then failing, waiting, the most recently active; at most five in all.
        let rows = spec.items("automations").filter { $0.role == .row }
        let pinnedAutoList = pins.compactMap { p in autos.first { "unit:\($0.id)" == p } }
        let pinnedAutos = pinnedAutoList.count
        XCTAssertEqual(rows.count, min(autos.count, 5), label)
        XCTAssertEqual(rows.prefix(min(5, pinnedAutos)).map(\.id), pinnedAutoList.prefix(5).map { "auto:\($0.ref)" }, "\(label): the pins first, in pin order")
        if pinAxis == .one {
            XCTAssertEqual(rows.first?.id, many ? "auto:quiet9" : "auto:book", "\(label): the first pin first")
            if many { XCTAssertEqual(rows.dropFirst().first?.id, "auto:book", label) }
        }
        let order = rows.dropFirst(pinnedAutos).compactMap { r in autos.first { "auto:\($0.ref)" == r.id } }
        let rank: (LabUnit) -> Int = { u in switch autoHealth(u) { case .failing: 0; case .waiting: 1; case .paused: 3; default: 2 } }
        XCTAssertEqual(order.map(rank), order.map(rank).sorted(), "\(label): failing, waiting, the rest, paused")
        XCTAssertEqual(spec.items("automations").last?.id, "autos:all", label)
        XCTAssertEqual(spec.element("autos:all")?.text, "All automations · \(autos.count)", label)
        // Not live yet: one line, never cards.
        let quietDrafts = live_.filter { $0.isDraft && $0.kind != "app" }.count
        XCTAssertEqual(spec.element("notlive:line")?.text, quietDrafts == 0 ? nil : "\(quietDrafts) not live yet", label)
        XCTAssertFalse(spec.elements.contains { $0.id.hasPrefix("draft:") }, label)
        // Code and knowledge: the pinned code first, even when it is quiet, then the busy code,
        // then the knowledge; at most five cards in all.
        let code_ = spec.items("code").filter { $0.id.hasPrefix("project:") }
        let pinnedCode = pins.compactMap { p in projects.first { "project:\($0.id)" == p } }
        let expectedCode = Array((pinnedCode + HomeCode.busy(projects.filter { p in !pinnedCode.contains { $0.id == p.id } }, now: now)).prefix(5))
        XCTAssertEqual(code_.map(\.id), expectedCode.map { "project:\($0.id)" }, label)
        if pinAxis == .one && code != .none { XCTAssertEqual(code_.first?.id, "project:q2", "\(label): the pinned project first") }
        if !pinned && code == .quiet { XCTAssertTrue(code_.isEmpty, label) }
        let knowledgeCards = spec.items("code").filter { $0.id.hasPrefix("knowledge:") }
        XCTAssertEqual(knowledgeCards.count, min(live_.filter { $0.kind == "resource" }.count, 5 - code_.count), "\(label): knowledge in what the code leaves")
    }

    /// The All Apps entry says the paused Apps once, in the phone's words.
    func testThePausedAppsAreSaidOnceInTheSameWords() {
        let sys = Fixture.unit("Meme hunter", slug: "meme", health: .ok, paused: true)
        func lab(_ n: Int) -> [LabUnit] {
            ["Stitch board", "Meme dashboard", "Vault", "Atlas"].enumerated().map { i, name in
                var a = LabUnit(); a.id = name.lowercased(); a.slug = a.id; a.name = name; a.kind = "app"; a.state = "kept"
                if i < n { a.systemPaused = LabPauseRef(id: sys.id, slug: sys.slug, name: sys.name, at: ago(5), reason: "") }
                return a
            }
        }
        XCTAssertNil(pausedAppsLine(lab(0)))
        XCTAssertEqual(pausedAppsLine(lab(1)), "Stitch board is paused")
        XCTAssertEqual(pausedAppsLine(lab(2)), "Meme dashboard and Stitch board are paused")
        XCTAssertEqual(pausedAppsLine(lab(3)), "3 Apps are paused")
        XCTAssertEqual(pausedAppsLine(lab(4)), "4 Apps are paused")
    }

    func testAutomationsFiltersByAreaAndState() {
        var units = [Fixture.unit("Meme hunter", slug: "meme", health: .failing), Fixture.unit("Job hunter", slug: "job", health: .ok, area: "Work"),
                     Fixture.unit("Paused one", slug: "p", health: .ok, paused: true)]
        var draft = Fixture.unit("Gap scanner", slug: "gap", health: .unknown, live: false, area: "Work")
        draft.parts = []
        units.append(draft)
        let all = AutomationsSpec.of(units: units, area: nil, state: .any, now: now)
        XCTAssertEqual(all.items("list").filter { $0.role == .section }.map(\.text), ["Money", "Work"])
        XCTAssertEqual(all.items("area:Work").map(\.id), ["auto:job", "draft:gap"])
        XCTAssertEqual(all.items("chips:state").map(\.text), ["Any state", "Failing", "Waiting", "Passing", "Paused", "Not live yet"])
        XCTAssertEqual(all.items("chips:area").map(\.text), ["All areas", "Money", "Work"])
        XCTAssertEqual(AutomationsSpec.of(units: units, area: nil, state: .notLive, now: now).elements.filter { $0.role == .row }.map(\.id), ["draft:gap"])
        XCTAssertEqual(AutomationsSpec.of(units: units, area: nil, state: .failing, now: now).elements.filter { $0.role == .row }.map(\.id), ["auto:meme"])
        XCTAssertEqual(AutomationsSpec.of(units: units, area: "Money", state: .paused, now: now).elements.filter { $0.role == .row }.map(\.id), ["auto:p"])
        XCTAssertNotNil(AutomationsSpec.of(units: units, area: "Work", state: .failing, now: now).element("none"))
        for f in AutoFilter.allCases {
            let s = AutomationsSpec.of(units: units, area: nil, state: f, now: now)
            XCTAssertTrue(SpecRules.defects(s).isEmpty, SpecRules.defects(s).joined(separator: "; "))
        }
    }

    func testPinsReadFromTheServer() {
        let d = #"{"pins":[{"kind":"project","id":"p1","at":"2026-12-13T10:00:00Z"},{"kind":"unit","id":"meme","at":"2026-12-12T10:00:00Z"}]}"#.data(using: .utf8)!
        XCTAssertEqual(LabStore.pins(from: d), ["unit:meme", "project:p1"], "oldest pin first")
        XCTAssertEqual(LabStore.pins(from: Data("not json".utf8)), [])
    }

    func testCodeActivityWords() {
        XCTAssertNil(HomeCode.activity(HomeProject(id: "a", name: "a"), now: now), "never worked on: quiet")
        XCTAssertNil(HomeCode.activity(HomeProject(id: "a", name: "a", lastAt: ago(60 * 24 * 8)), now: now), "older than a week: quiet")
        XCTAssertEqual(HomeCode.activity(HomeProject(id: "a", name: "a", lastAt: ago(0.2)), now: now), "Worked on a minute ago")
        XCTAssertEqual(HomeCode.activity(HomeProject(id: "a", name: "a", lastAt: ago(60 * 24 * 3)), now: now), "Worked on 3 days ago")
        XCTAssertEqual(HomeCode.activity(HomeProject(id: "a", name: "a", active: 3, review: 2), now: now), "2 changes wait for your review")
        XCTAssertEqual(HomeCode.activity(HomeProject(id: "a", name: "a", active: 3, failed: 2), now: now), "2 changes fail their checks")
        XCTAssertEqual(HomeCode.runs([]), nil)
        XCTAssertEqual(HomeCode.runs(["Meme hunter", "Meme dashboard"]), "Runs Meme hunter and Meme dashboard")
    }

    func testAnEmptyLabSaysSoAndFillsTheComposer() {
        let spec = HomeSpec.of(HomeInput(units: [], choice: Fixture.choice(.ready), now: now))
        XCTAssertEqual(spec.element("composer")?.secondary, ["Find what already runs on this machine and add it"])
        XCTAssertEqual(spec.all(.suggestion).first?.text, "Find what already runs on this machine and add it")
        XCTAssertTrue(SpecRules.defects(spec).isEmpty, SpecRules.defects(spec).joined(separator: "; "))
        XCTAssertNotNil(spec.element("automations:none"))
    }
}

final class SystemSpecTests: XCTestCase {
    func testEverySystemStateHoldsTheRules() {
        var states = 0
        for health in Fixture.Health.allCases {
            for live in [true, false] {
                for paused in [false, true] {
                    for convo in Fixture.Conversation.allCases {
                        for full in [false, true] {
                            for provider in Fixture.Provider.allCases {
                                states += 1
                                check(health: health, live: live, paused: paused, convo: convo, full: full, provider: provider)
                            }
                        }
                    }
                }
            }
        }
        XCTAssertEqual(states, 4 * 2 * 2 * 5 * 2 * 3)
    }

    private func check(health: Fixture.Health, live: Bool, paused: Bool, convo: Fixture.Conversation, full: Bool, provider: Fixture.Provider) {
        let label = "\(health) live=\(live) paused=\(paused) \(convo) full=\(full) \(provider)"
        let u = Fixture.unit("Meme hunter", slug: "meme", health: health, live: live, paused: paused)
        var sessions = [Fixture.session("c1", convo, unit: u.id)].compactMap { $0 }
        if full {
            sessions += [Fixture.session("c2", .done, unit: u.id), Fixture.session("c3", .closed, unit: u.id)].compactMap { $0 }
        }
        let events = full ? [
            LabEvent(id: 1, at: ago(30), unitId: u.id, kind: "unit.resumed", actorKind: "person"),
            LabEvent(id: 2, at: ago(40), unitId: u.id, kind: "unit.paused", actorKind: "person", data: .object(["reason": .string("Rebuilding the stream on the new RPC.")])),
            LabEvent(id: 3, at: ago(60 * 20), unitId: u.id, kind: "promise.broken", actorKind: "bench"),
        ] : []
        var notes: LabRunbook?
        if full {
            notes = try? JSONDecoder().decode(LabRunbook.self, from: Data(##"{"found": true, "text": "# Meme scanner report\n- Most launches failed a rule.\n- Signals doubled a fifth of the time.\n- Most rejects lacked a safety check.", "modified_at": "2026-12-13T09:00:00Z"}"##.utf8))
        }
        var app = LabUnit()
        app.id = "dash"; app.slug = "dash"; app.name = "Meme board"; app.kind = "app"
        let input = SystemInput(unit: u, events: events, sessions: sessions, notes: notes, budget: nil, app: full ? app : nil,
                                uses: full ? [SystemUse(ref: "vault", name: "Vault", line: "Wallets", app: true)] : [],
                                projectName: full ? "Research code" : nil, choice: Fixture.choice(provider), now: now)
        let spec = SystemSpec.of(input)
        let h = autoHealth(u)

        // R1, R2 (with the server's raw forms), R3.
        let defects = SpecRules.defects(spec) + Fixture.leaked(spec)
        XCTAssertTrue(defects.isEmpty, "\(label): \(defects.joined(separator: "; "))")
        // R15: one page title, bold; every state, sentence and value regular.
        XCTAssertEqual(spec.elements.filter { $0.type == .title }.map(\.id).count, 1, "\(label): one page title")

        // One way to ask: the composer set to it, and no Ask button beside it.
        XCTAssertEqual(spec.all(.composer).count, 1, label)
        XCTAssertTrue(spec.elements.filter { ($0.role == .primaryAction || $0.role == .action) && $0.text.hasPrefix("Ask ") }.isEmpty, "\(label): an Ask button beside the composer")
        XCTAssertEqual(spec.elements.filter { $0.ui == "system.primary" }.count, 1, "\(label): one system.primary")
        if h == .notLive && convo == .none && !full {
            XCTAssertEqual(spec.element("conversations:none")?.text, "None yet.", "nothing runs to ask yet")
        }

        // R5.
        for id in ["back", "state", "name", "purpose", "menu", "composer", "section:history", "section:conversations", "section:notes", "section:cost", "section:about", "menu:file"] {
            XCTAssertNotNil(spec.element(id), "\(label): no \(id)")
        }
        XCTAssertEqual(spec.element("state")?.ui, "system.state")
        XCTAssertEqual(spec.element("composer")?.ui, "system.composer")
        XCTAssertEqual(spec.all(.suggestion).count, 3)
        XCTAssertNotNil(spec.element(u.isPaused ? "menu:resume" : "menu:pause"))
        XCTAssertNotNil(spec.element("menu:archive"))
        if h == .notLive {
            XCTAssertEqual(spec.element("state")?.text, "Not live yet")
            XCTAssertNotNil(spec.element("steps"), "\(label): the steps to go live")
            XCTAssertEqual(spec.items("steps").filter { $0.role == .step }.map(\.text), ["Something to run", "A check that it works", "Your approval"])
            XCTAssertTrue(spec.element("composer")!.text.hasPrefix("Tell Bench how Meme hunter should work"))
        } else {
            XCTAssertNotNil(spec.element("section:checks"), "\(label): Checks")
            XCTAssertEqual(spec.element("section:checks")?.ui, "system.health")
            XCTAssertNotNil(spec.element("section:jobs"))
            XCTAssertEqual(spec.element("job:stream")?.text, "Launch stream", "a job uses its title")
            XCTAssertEqual(spec.element("job:scanner")?.text, "Scanner", "else its key, capitalised")
            XCTAssertEqual(spec.element("job:scanner")?.secondary.first, "Every 2 minutes")
            XCTAssertEqual(spec.element("job:trade")?.badge, "Spends money")
            XCTAssertEqual(spec.element("section:jobs")?.secondary, ["Run outside Bench. Bench watches them and tells you when one stops."])
        }
        if h == .paused {
            XCTAssertEqual(spec.element("pause-card")?.text, "\u{201C}Rebuilding the stream on the new RPC.\u{201D}", "the reason, quoted")
            for c in spec.items("checks") where c.role == .row { XCTAssertEqual(c.trailing, "Not checked while paused", label) }
        }
        if h == .failing {
            XCTAssertEqual(spec.element("state")?.text, "Launch stream silent since \(whenWords(ago(60 * 24 * 13), now: now))", "since when it went silent, not when Bench first saw it")
            XCTAssertEqual(spec.element("cause")?.text, "Its launch stream job has stopped. The job runs outside Bench, so Bench cannot restart it.")
            XCTAssertEqual(spec.element("check:stream-alive")?.secondary, ["Nothing new for 13 days"], "the evidence, on the check")
            XCTAssertEqual(spec.all(.suggestion).first?.text, "Why is the launch stream silent?")
        } else if h == .waiting {
            // Calm, said once, with the way to the fix.
            XCTAssertEqual(spec.element("state")?.text, "Waiting on Vault", label)
            XCTAssertEqual(spec.element("state")?.tone, .warn, label)
            XCTAssertEqual(spec.element("state")?.glyph, .linked, label)
            XCTAssertEqual(spec.element("cause")?.text, "Vault, which it uses, is failing.", label)
            XCTAssertEqual(spec.element("cause")?.target, "unit:vault-keeper", label)
            XCTAssertEqual(spec.all(.suggestion).first?.text, "What does it do while Vault is failing?", label)
            // The automation itself is not shown red; the composer's model notice and past events are other facts.
            let red = spec.elements.filter { $0.tone == .bad && $0.role != .menuItem && $0.role != .action && $0.id != "model-line" && !$0.id.hasPrefix("event:") }.map { "\($0.id) \($0.text)" }
            XCTAssertTrue(red.isEmpty, "\(label): nothing red, found \(red)")
        } else {
            XCTAssertNil(spec.element("cause"))
        }

        // R6: one primary action with the right words.
        let open = convo == .running || convo == .waiting
        let primary = spec.primary
        XCTAssertEqual(primary.count, 1, "\(label): \(primary.map(\.text))")
        if h == .paused { XCTAssertEqual(primary.first?.text, "Resume", label) }
        else if open { XCTAssertEqual(primary.first?.text, "Open", label) }
        else if h == .notLive { XCTAssertEqual(primary.first?.text, "Set it up", label) }
        else { XCTAssertEqual(primary.first?.text, "Start", "\(label): the composer is the action") }
        for e in spec.elements { XCTAssertFalse(["Fix with Bench", "Ask the operator"].contains(e.text)) }

        // R7: an open conversation leads, with its last words; done and closed are kept.
        let strip = spec.first(.strip)
        if open {
            XCTAssertNotNil(strip, label)
            XCTAssertEqual(strip?.ui, "system.conversation")
            XCTAssertEqual(strip?.trailing, convo == .waiting ? "Waiting for you" : "Working")
            XCTAssertEqual(strip?.secondary.first?.hasPrefix("\u{201C}I can make"), true)
            let si = spec.elements.firstIndex { $0.role == .strip }!, ci = spec.elements.firstIndex { $0.id == "composer" }!
            XCTAssertLessThan(si, ci, "the open conversation comes before the composer")
            if h != .notLive { XCTAssertEqual(spec.element("composer")?.text, "Start another conversation with Meme hunter") }
        } else {
            XCTAssertNil(strip, label)
        }
        if convo == .done { XCTAssertNotNil(spec.element("conv:c1"), "\(label): a done conversation is listed") }
        let closed = (convo == .closed ? 1 : 0) + (full ? 1 : 0)
        XCTAssertEqual(spec.element("conversations:closed")?.text, closed == 0 ? nil : "\(closed) closed", label)
    }
}

final class ConversationsSpecTests: XCTestCase {
    enum State: CaseIterable { case running, waiting, asking, done, failed, closed }

    func testEveryConversationsStateHoldsTheRules() {
        var states = 0
        for st in State.allCases {
            for others in [false, true] {
                for query in ["", "launch", "nothing like it"] {
                    for context in [true, false] {
                        states += 1
                        check(st, others: others, query: query, context: context)
                    }
                }
            }
        }
        XCTAssertEqual(states, State.allCases.count * 2 * 3 * 2)
        // An empty list.
        let empty = ConversationsSpec.of(ConversationsInput(unitName: "Meme hunter", sessions: [], now: now))
        XCTAssertTrue(empty.primary.isEmpty)
        XCTAssertNotNil(empty.element("list:none"))
        XCTAssertTrue(SpecRules.defects(empty).isEmpty)
    }

    private func check(_ st: State, others: Bool, query: String, context: Bool) {
        let label = "\(st) others=\(others) query='\(query)' context=\(context)"
        let c: Fixture.Conversation
        switch st {
        case .running, .failed: c = .running
        case .waiting, .asking: c = .waiting
        case .done: c = .done
        case .closed: c = .closed
        }
        var s = Fixture.session("c1", c, unit: "u", context: context)!
        if st == .failed { s.status = "error" }
        if st == .asking { s.status = "running" }
        s.title = "Why is the launch stream silent?"
        var sessions = [s]
        if others { sessions += [Fixture.session("c2", .done, unit: "u")!, Fixture.session("c3", .closed, unit: "u")!] }
        let approvals = st == .asking ? [Fixture.approval("c1")] : []
        let spec = ConversationsSpec.of(ConversationsInput(unitName: "Meme hunter", sessions: sessions, approvals: approvals,
                                                           selected: "c1", query: query, now: now))
        let defects = SpecRules.defects(spec) + Fixture.leaked(spec)
        XCTAssertTrue(defects.isEmpty, "\(label): \(defects.joined(separator: "; "))")
        // R15: one page title, bold; every state, sentence and value regular.
        XCTAssertEqual(spec.elements.filter { $0.type == .title }.count, spec.element("pane:title") == nil ? 0 : 1, "\(label): one page title")
        XCTAssertNotNil(spec.element("search"))
        XCTAssertEqual(spec.element("list")?.ui, "conversations.list")
        XCTAssertEqual(spec.element("pane")?.ui, "conversations.pane")

        let shown = query == "nothing like it" ? false : true
        guard shown else {
            XCTAssertNotNil(spec.element("list:none"), label)
            XCTAssertTrue(spec.primary.isEmpty)
            return
        }
        // The groups, in order, and every conversation kept.
        let groups = spec.all(.section).map(\.text)
        XCTAssertEqual(groups, ["Open", "Done", "Closed"].filter { groups.contains($0) }, label)
        if query.isEmpty || query == "launch" { XCTAssertNotNil(spec.element("row:c1")) }
        if others && query.isEmpty {
            XCTAssertNotNil(spec.element("row:c3"), "\(label): a closed conversation stays listed")
            XCTAssertEqual(spec.element("row:c3")?.tone, .muted, "quieter")
            XCTAssertEqual(spec.element("row:c3:act")?.text, "Reopen")
            XCTAssertEqual(spec.element("row:c2:act")?.text, "Close")
        }
        // R6.
        let primary = spec.primary.map(\.text)
        switch st {
        case .closed: XCTAssertEqual(primary, ["Reopen"], label)
        case .asking: XCTAssertEqual(primary, ["Allow"], label)
        default: XCTAssertEqual(primary, ["Close conversation"], label)
        }
        // R7: a closed one is read-only; an open one has the session's composer, unless a
        // request for a yes stands in its place, as in any session; what it started from.
        XCTAssertEqual(spec.element("pane:closed") != nil, st == .closed, label)
        XCTAssertEqual(spec.element("pane:reply") != nil, st != .closed && st != .asking, label)
        if st != .closed && st != .asking { XCTAssertEqual(spec.element("pane:reply")?.text, "Reply to Meme hunter", label) }
        // The model is the composer's, not repeated in the header.
        XCTAssertFalse(spec.element("pane:state")?.secondary.joined().contains("Opus") ?? false, label)
        XCTAssertEqual(spec.element("pane:context")?.text, context ? "Started from its notes, 3 checks and the last 20 events" : nil, label)
        if st == .asking {
            // The session's own request card: its words and its buttons.
            XCTAssertEqual(spec.element("approval:a1")?.text, "Run a command", label)
            XCTAssertEqual(spec.items("approval:a1").map(\.text), ["Deny", "Allow for This Session", "Allow"])
        }
        let expected: String
        switch st {
        case .running: expected = "Working"
        case .waiting, .asking: expected = "Waiting for you"
        case .done: expected = "Answered"
        case .failed: expected = "Stopped with an error"
        case .closed: expected = "Closed"
        }
        XCTAssertEqual(spec.element("pane:state")?.text.hasPrefix(expected), true, label)
    }
}

final class GalleryWordsTests: XCTestCase {
    /// R15, by fact: the page title is the only bold element; the state line, a check, a cause,
    /// a figure and an About value are regular; names, section labels and buttons are medium.
    func testTypeRolesByFact() {
        let u = Fixture.unit("Meme hunter", slug: "meme-hunter", health: .failing)
        let spec = SystemSpec.of(SystemInput(unit: u, choice: Fixture.choice(.ready), now: now))
        XCTAssertEqual(spec.element("name")?.type.weight, .title)
        XCTAssertEqual(spec.element("state")?.type.weight, .regular)
        XCTAssertEqual(spec.element("cause")?.type.weight, .regular)
        XCTAssertEqual(spec.element("cost:today")?.type.weight, .regular)
        XCTAssertEqual(spec.element("about:area")?.type.weight, .regular)
        for c in spec.items("checks") { XCTAssertEqual(c.type.weight, .regular, c.id) }
        for j in spec.items("jobs") where j.role == .row { XCTAssertEqual(j.type, .name, j.id) }
        XCTAssertEqual(spec.element("section:checks")?.type, .label)
        XCTAssertEqual(spec.element("start")?.type, .action)
        XCTAssertEqual(spec.elements.filter { $0.type.weight == .title }.map(\.id), ["name"])
        XCTAssertEqual(SpecType.allCases.filter { $0.weight == .title }, [.title])
    }

    /// R14: an App's tint is appTints[rank % 6], its rank the slug's place in the alphabetical
    /// list of every App's slug; the phone's test has the same slugs and the same indexes.
    func testAppTintIndexes() {
        XCTAssertEqual(appTints.count, 6)
        let real = ["vault", "trader-dashboard", "hyperfx-portal", "meme-dashboard"]
        XCTAssertEqual(appTintIndex("hyperfx-portal", among: real), 0)
        XCTAssertEqual(appTintIndex("meme-dashboard", among: real), 1)
        XCTAssertEqual(appTintIndex("trader-dashboard", among: real), 2)
        XCTAssertEqual(appTintIndex("vault", among: real), 3)
        // Any six Apps wear six different colours.
        let six = ["zeta", "alpha", "mid-app", "b", "quote-desk", "a-1"]
        XCTAssertEqual(Set(six.map { appTintIndex($0, among: six) }).count, 6)
        // The seventh wraps round to the first colour.
        let seven = six + ["zz-last"]
        XCTAssertEqual(appTintIndex("zz-last", among: seven), 0)
    }

    func testPulseWords() {
        XCTAssertEqual(pulseWords(LabPulse(state: "ok", text: "Book reconciled", at: ago(3)), now: now), "Book reconciled 3m ago")
        XCTAssertEqual(pulseWords(LabPulse(state: "failing", text: "Nothing new", at: ago(60 * 24 * 13)), now: now), "Nothing new for 13 days")
        XCTAssertEqual(pulseWords(LabPulse(state: "failing", text: "Not running", since: ago(60 * 15)), now: now), "Not running since \(whenWords(ago(60 * 15), now: now))")
        XCTAssertEqual(pulseWords(LabPulse(state: "failing", text: "Failing"), now: now), "Failing")
        XCTAssertNil(pulseWords(nil, now: now))
    }

    func testCadence() {
        XCTAssertEqual(everyWords("2m"), "Every 2 minutes")
        XCTAssertEqual(everyWords("1h"), "Every hour")
        XCTAssertEqual(cronWords("41 */3 * * *"), "Every 3 hours")
        XCTAssertEqual(cronWords("7 6 * * *"), "Daily at 06:07")
        XCTAssertEqual(cronWords("40 6 * * 1"), "Mondays at 06:40")
        XCTAssertEqual(cronWords("5,20,35,50 * * * *"), "Every 15 minutes")
        XCTAssertEqual(jobCadence(LabPart(name: "watch", kind: "observed", says: "")), "Always on")
    }

    func testSubjects() {
        XCTAssertEqual(checkSubject("The launch stream wrote to its log in the last 15 minutes"), "launch stream")
        XCTAssertEqual(checkSubject("The caller watcher is running"), "caller watcher")
        XCTAssertEqual(checkSubject("Quotes were priced in the last 30 minutes"), "quotes")
    }

    func testSinceFallsBackToTheChecksTime() {
        var u = Fixture.unit("Meme hunter", slug: "meme", health: .failing)
        XCTAssertEqual(problemOf(u, now: now)?.since, ago(60 * 24 * 13), "the pulse's at")
        u.pulse = LabPulse(state: "failing", text: "Not running", promise: u.promises[0].says)
        XCTAssertEqual(problemOf(u, now: now)?.since, ago(60 * 15), "no at: the check's since")
    }

    func testContextWords() {
        XCTAssertEqual(unitContextWords(UnitContext(notes: true, checks: 3, events: 20)), "Started from its notes, 3 checks and the last 20 events")
        XCTAssertEqual(unitContextWords(UnitContext(notes: false, checks: 1, events: 0)), "Started from 1 check")
        XCTAssertNil(unitContextWords(UnitContext(notes: false, checks: 0, events: 0)))
        XCTAssertNil(unitContextWords(nil))
    }

    func testReadsThePulseAndAJobTitle() throws {
        let u = try JSONDecoder().decode(LabUnit.self, from: Data(#"""
        {"id": "u", "slug": "m", "name": "Meme hunter", "pulse": {"state": "failing", "text": "Nothing new", "at": "2026-11-30T02:14:00Z", "promise": "The launch stream wrote"},
         "parts": [{"name": "stream", "kind": "observed", "title": "Launch stream"}]}
        """#.utf8))
        XCTAssertEqual(u.pulse?.text, "Nothing new")
        XCTAssertEqual(u.pulse?.promise, "The launch stream wrote")
        XCTAssertEqual(u.parts.first.map(jobTitle), "Launch stream")
        let s = try JSONDecoder().decode(Session.self, from: Data(#"{"id": "s", "project_id": null, "title": "t", "status": "idle", "last_said": "Done.", "unit_context": {"notes": true, "checks": 2, "events": 5}}"#.utf8))
        XCTAssertEqual(s.last_said, "Done.")
        XCTAssertEqual(s.unit_context?.checks, 2)
    }
}

#if DEBUG
final class FakeConversationTests: XCTestCase {
    /// The header follows the session's real state: a reply sent turns an answered
    /// conversation to Working, in the pane and in its row, with the same words.
    func testTheHeaderFollowsTheLiveSession() {
        let listed = Fixture.session("c1", .done, unit: "u")!
        var running = listed
        running.status = "running"
        let sessions = withLiveState([listed]) { $0 == "c1" ? running : nil }
        let spec = ConversationsSpec.of(ConversationsInput(unitName: "Meme hunter", sessions: sessions, selected: "c1", now: now))
        XCTAssertEqual(spec.element("pane:state")?.text, "Working")
        XCTAssertEqual(spec.element("row:c1")?.secondary.first?.hasPrefix("Working"), true)
        XCTAssertEqual(withLiveState([listed]) { _ in nil }.first?.status, listed.status, "not in the store: as listed")
    }

    /// The debug pictures' made-up conversations read as real ones would.
    func testTheFakeConversationsRead() {
        XCTAssertEqual(FakeConversations.sessions(unitId: "u").count, 5)
        XCTAssertEqual(FakeConversations.events("fake-run").count, 4, "a working one: no reply yet")
        XCTAssertEqual(FakeConversations.approvals.count, 1)
        XCTAssertEqual(FakeConversations.events("fake-wait").count, 4)
        XCTAssertFalse(Transcript.blocks(Transcript.rows(FakeConversations.events("fake-done"))).isEmpty)
    }
}
#endif

final class ReviewFixesTests: XCTestCase {
    /// The model menu and the start lines say why a provider cannot run in plain words.
    func testProviderReasonsNeverReachTheScreen() {
        let raw = [Fixture.rawReason, "Not logged in: run claude, then /login", "No API key: set ANTHROPIC_API_KEY=…", "spawn ENOENT"]
        for r in raw {
            let p = ProviderInfo(id: "a", name: "Claude", enabled: true, ready: false, reason: r, models: [])
            let words = providerState(p)
            XCTAssertTrue(["Not signed in", "No key yet", "Not ready"].contains(words), words)
            let groups = modelMenu(providers: [p, ProviderInfo(id: "off", name: "Off", enabled: false, ready: nil, reason: r, models: [])], defaults: Defaults(providerId: "a"))
            XCTAssertEqual(groups.count, 1, "a switched-off provider is not in the menu")
            let ds = ProviderInfo(id: "d", name: "DeepSeek", enabled: true, ready: true, reason: nil, models: [])
            let lines = [startChoice(providers: [p], defaults: Defaults(providerId: "a"), picked: nil).blocked,
                         startChoice(providers: [p, ds], defaults: Defaults(providerId: "a"), picked: nil).note,
                         startChoice(providers: [p, ds], defaults: Defaults(providerId: "d"), picked: (provider: "a", model: nil)).blocked]
            for text in (lines.compactMap { $0 } + groups.compactMap(\.why) + groups.map(\.title)) {
                for leak in Fixture.leaks + SpecRules.runtimeForms { XCTAssertFalse(text.contains(leak), "'\(leak)' in \(text)") }
            }
        }
        XCTAssertEqual(providerState(ProviderInfo(id: "x", name: "X", enabled: false, ready: nil, reason: nil, models: [])), "Turned off")
    }

    /// The notes excerpt is whole sentences from the start of a paragraph, or nothing.
    func testTheNotesExcerptFromTheRealFiles() {
        for (name, text) in [("meme", RunbookFixtures.memeHunter), ("delphi", RunbookFixtures.delphiAgent)] {
            let (title, excerpt) = SystemSpec.noteGist(text)
            XCTAssertNotNil(title, name)
            guard let e = excerpt else { continue }
            XCTAssertLessThanOrEqual(e.count, 220, name)
            XCTAssertTrue(e.first!.isUppercase, "\(name) starts mid-sentence: \(e)")
            XCTAssertTrue(".!?".contains(e.last!), "\(name) is cut mid-sentence: \(e)")
            XCTAssertFalse(e.hasPrefix("("), name)
            let flat = text.replacingOccurrences(of: "\n", with: " ").replacingOccurrences(of: "**", with: "")
            XCTAssertTrue(flat.contains(e), "\(name): not the document's own words: \(e)")
            XCTAssertTrue(SystemSpec.clean(e), "\(name): \(e)")
        }
        XCTAssertEqual(SystemSpec.noteGist(RunbookFixtures.memeHunter).0, "Meme scanner report")
        XCTAssertEqual(SystemSpec.noteGist(RunbookFixtures.delphiAgent).0, "Delphi Agent Arena — agent setup")
        // A plain one is taken whole, two sentences at most, cut at a sentence end.
        let (_, e) = SystemSpec.noteGist("# Notes\n\nThe stream restarts itself. It writes every few minutes.\nIt stopped once in November. More text here.")
        XCTAssertEqual(e, "The stream restarts itself. It writes every few minutes.")
    }

    /// The runtime forms in the app match the repo's list, when the repo's list is beside the tests.
    func testTheRuntimeFormsAreInSync() throws {
        let here = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        let candidates = [here.appendingPathComponent("../../.bench/ui-terms.json"), here.appendingPathComponent("../../../.bench/ui-terms.json")]
        guard let url = candidates.first(where: { FileManager.default.fileExists(atPath: $0.path) }) else {
            throw XCTSkip("ui-terms.json is not beside this checkout")
        }
        let obj = try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any]
        let forms = (obj?["r2_runtime"] as? [String: Any])?["forms"] as? [String] ?? []
        XCTAssertEqual(Set(forms), Set(SpecRules.runtimeForms), "SpecRules.runtimeForms is out of date with .bench/ui-terms.json")
    }
}


final class NewStatesTests: XCTestCase {
    private func agent(_ status: String, _ result: String? = nil, ran: Double? = 3, every: String? = "15m", cron: String? = nil, wake: String? = nil) -> LabPart {
        LabPart(name: "review", kind: "agent", every: every, cron: cron,
                state: LabPartState(status: status, detail: "Last ran at 09:38; it ended well.", lastRun: ran.map { ago($0) }, lastResult: result, nextRun: ago(-12)),
                title: "Morning review", prompt: "Look over the book.", wake: wake, model: "sonnet")
    }
    private func oneOff(_ status: String, _ exit: Int? = nil) -> LabPart {
        LabPart(name: "backfill", kind: "job",
                state: LabPartState(status: status, lastExit: exit, tail: status == "failed" ? "Error: trading/logs/x.log\nGave up" : nil, startedAt: ago(46), endedAt: ago(40)),
                title: "Backfill prices")
    }

    /// Every kind of job in each of its states: the same words as the phone (ScreenSpecTest.kt), the tone, and the rules.
    func testEveryJobKindAndStateIsSaidPlainly() {
        let cases: [(LabPart, String, String, SpecTone, Bool)] = [
            (agent("idle", "ok"), "Runs every 15 minutes", "Last ran 3m ago, ended well", .plain, false),
            (agent("idle", "failed"), "Runs every 15 minutes", "Last ran 3m ago, failed", .bad, false),
            (agent("idle", nil, ran: nil), "Runs every 15 minutes", "Not run yet", .plain, false),
            (agent("up", "ok"), "Runs every 15 minutes", "Running now", .plain, false),
            (agent("down", "ok"), "Runs every 15 minutes", "Held", .muted, false),
            (agent("idle", "ok", every: nil, wake: "promise_broken"), "Runs when a check fails", "Last ran 3m ago, ended well", .plain, false),
            (agent("idle", "ok", every: nil, wake: "dependency_broken"), "Runs when something it uses fails", "Last ran 3m ago, ended well", .plain, false),
            (agent("idle", "ok", every: nil, cron: "0 6 * * *"), "Runs daily at 06:00", "Last ran 3m ago, ended well", .plain, false),
            (agent("idle", "ok", every: "1h"), "Runs every hour", "Last ran 3m ago, ended well", .plain, false),
            (oneOff("up"), "Runs once", "Running", .plain, false),
            (oneOff("done", 0), "Runs once", "Done", .plain, false),
            (oneOff("failed", 3), "Runs once", "Failed (exit 3)", .bad, false),
            (oneOff("failed"), "Runs once", "Failed", .bad, false),
            (LabPart(name: "stream", kind: "service", state: LabPartState(status: "up")), "Always on", "Running", .plain, false),
            (LabPart(name: "stream", kind: "service", state: LabPartState(status: "down")), "Always on", "Stopped", .bad, true),
        ]
        var walked = 0
        for (p, rhythm, status, tone, problem) in cases {
            for paused in [false, true] {
                for health in [Fixture.Health.ok, .waiting] {
                    var u = Fixture.unit("Meme hunter", slug: "meme", health: health, paused: paused)
                    u.parts = u.parts.filter { $0.name != "stream" } + [p]
                    let label = "\(p.kind) \(p.state?.status ?? "") \(status) paused=\(paused) \(health)"
                    XCTAssertEqual(partRhythm(p), rhythm, label)
                    XCTAssertEqual(partStatus(p, now: now), status, label)
                    let spec = SystemSpec.of(SystemInput(unit: u, choice: Fixture.choice(.ready), now: now))
                    let defects = SpecRules.defects(spec) + Fixture.leaked(spec)
                    XCTAssertTrue(defects.isEmpty, "\(label): \(defects.joined(separator: "; "))")
                    let row = spec.element("job:\(p.name)")
                    XCTAssertEqual(row?.text, jobTitle(p), label)
                    XCTAssertEqual(row?.trailing, status, label)
                    XCTAssertEqual(row?.secondary.first, rhythm, label)
                    XCTAssertEqual(row?.tone, tone, label)
                    // Only a failed one-off opens its output, and the output is never in the spec.
                    XCTAssertEqual(row?.target != nil, p.isOneOff && p.state?.status == "failed", label)
                    XCTAssertFalse(spec.elements.flatMap(\.words).contains { $0.contains("Gave up") }, label)
                    // A held agent or a failed run is not the automation failing; a stopped service is.
                    let failingNow = !paused && problem
                    XCTAssertEqual(autoHealth(u) == .failing, failingNow, label)
                    if !paused && health == .waiting && !problem { XCTAssertEqual(spec.element("state")?.text, "Waiting on Vault", label) }
                    walked += 1
                }
            }
        }
        XCTAssertEqual(walked, 15 * 2 * 2)
        XCTAssertEqual(jobTail(oneOff("failed", 3)), "Error: trading/logs/x.log\nGave up")
        XCTAssertNil(jobTail(oneOff("done", 0)))
    }

    func testHomeSortsFailingThenWaitingThenTheRest() {
        let units = [Fixture.unit("Alpha", slug: "alpha", health: .ok), Fixture.unit("Beta", slug: "beta", health: .waiting),
                     Fixture.unit("Gamma", slug: "gamma", health: .failing), Fixture.unit("Delta", slug: "delta", health: .unknown)]
        let spec = HomeSpec.of(HomeInput(units: units, choice: Fixture.choice(.ready), now: now))
        // Failing, waiting, then the most recently active (Alpha's pulse is 3m old, Delta has none).
        XCTAssertEqual(spec.items("automations").filter { $0.role == .row }.map(\.text), ["Gamma", "Beta", "Alpha", "Delta"])
        XCTAssertEqual(spec.all(.needs).map(\.id), ["need:gamma"])
    }

    /// The newer events, in the same words as the phone (ScreenSpecTest.kt, theNewEventsAreSaidInPlainWords).
    func testTheNewEventsAreSaidInPlainWords() {
        var u = Fixture.unit("Meme hunter", slug: "meme", health: .ok)
        u.parts += [agent("idle", "ok"), oneOff("failed", 3)]
        func ev(_ kind: String, _ part: String = "", _ actor: String = "supervisor", _ data: [String: JSONValue] = [:]) -> LabEvent {
            LabEvent(id: 1, at: ago(5), unitId: u.id, part: part, kind: kind, actorKind: actor, data: .object(data))
        }
        func names(_ n: String...) -> JSONValue { .array(n.map { .object(["name": .string($0), "slug": .string($0.lowercased())]) }) }
        let cases: [(LabEvent, String)] = [
            (ev("part.done", "review", "schedule"), "Morning review ran and ended well"),
            (ev("part.done", "backfill", "supervisor", ["exit_code": .number(0)]), "Backfill prices finished"),
            (ev("part.failed", "backfill", "supervisor", ["exit_code": .number(3), "log": .string("Error: trading/logs/x.log")]), "Backfill prices failed (exit 3)"),
            (ev("part.failed", "review", "schedule", ["detail": .string("Its session ended in an error.")]), "Morning review failed"),
            (ev("part.failed", "stream"), "Launch stream could not start"),
            (ev("part.skipped", "review", "schedule", ["reason": .string("Meme hunter has spent $5 of its $5 daily cap today.")]), "Morning review did not run: Meme hunter has spent $5 of its $5 daily cap today"),
            (ev("part.skipped", "review", "schedule", ["reason": .string("Not logged in: run CLAUDE_CONFIG_DIR=~/.claude claude /login")]), "Morning review did not run"),
            (ev("part.skipped", "review", "schedule", ["reason": .string("The unit's budget is spent.")]), "Morning review did not run"),
            (ev("part.skipped", "review", "schedule", ["reason": .string("Its sessions have spent $1.20 today, and its budget is $1.00 a day.")]), "Morning review did not run: its sessions have spent $1.20 today, and its budget is $1.00 a day"),
            (ev("unit.degraded", "", "supervisor", ["waiting_on": names("Vault")]), "Waiting on Vault, which is failing"),
            (ev("unit.degraded", "", "supervisor", ["waiting_on": names("Vault", "Feed")]), "Waiting on Vault and Feed, which are failing"),
            (ev("unit.recovered", "", "supervisor", ["waited_on": .array([.string("Vault")])]), "No longer waiting on Vault"),
            (ev("unit.spent", "", "supervisor", ["amount": .number(0.42)]), "Spent $0.42"),
            (ev("unit.spend_denied", "", "supervisor", ["amount": .number(12)]), "Bench refused to spend $12.00: over its limit"),
            (ev("operator.woke", "", "operator"), "Its manager started looking into it"),
            (ev("operator.noted", "", "operator"), "Its manager wrote in its notes"),
            (ev("events.summary", "", "supervisor", ["total": .number(12), "counts": .object(["part.started": .number(8), "promise.kept": .number(4)])]), "Quiet day: 12 events"),
            (ev("events.summary", "", "supervisor", ["total": .number(40), "counts": .object(["part.started": .number(30), "promise.broken": .number(2), "part.crashed": .number(1)])]), "Day with 3 problems: 40 events"),
            (ev("events.summary", "", "supervisor", ["total": .number(1), "counts": .object(["unit.indexed": .number(1)])]), "Quiet day: 1 event"),
        ]
        for (e, want) in cases { XCTAssertEqual(SystemSpec.eventWords(e, unit: u), want, e.kind) }
        // On the page, held to the rules with the rest of its history.
        let spec = SystemSpec.of(SystemInput(unit: u, events: cases.enumerated().map { i, c in var e = c.0; e.id = Int64(i + 1); return e }, choice: Fixture.choice(.ready), now: now))
        let defects = SpecRules.defects(spec) + Fixture.leaked(spec)
        XCTAssertTrue(defects.isEmpty, defects.joined(separator: "; "))
    }
}

// MARK: - A pause that reaches Apps (Design-brief.md, "The pause sheet", "Its automation paused")

final class PauseAppsTests: XCTestCase {
    /// Every System state that offers Pause…, with no App, one and two, each choice: the sheet keeps the rules.
    func testEveryPauseSheetHoldsTheRules() {
        var states = 0
        for health in Fixture.Health.allCases {
            for apps in [[], ["Meme board"], ["Meme board", "Vault"]] {
                for stop in [false, true] {
                    let u = Fixture.unit("Meme hunter", slug: "meme", health: health)
                    let s = SystemSpec.pauseSheet(u, apps: apps, stop: stop)
                    let label = "\(health) apps=\(apps) stop=\(stop)"
                    let defects = SpecRules.defects(s) + Fixture.leaked(s)
                    XCTAssertTrue(defects.isEmpty, "\(label): \(defects.joined(separator: "; "))")
                    XCTAssertEqual(s.element("title")?.text, "Pause Meme hunter", label)
                    XCTAssertEqual(s.primary.map(\.text), ["Pause"], label)
                    XCTAssertEqual(s.element("reason")?.text, "Why, for its history (you can leave it empty)", label)
                    XCTAssertEqual(s.elements.filter { $0.type == .title }.count, 1, label)
                    let choices = s.items("apps").filter { $0.role == .action }
                    if apps.isEmpty {
                        XCTAssertTrue(s.items("apps").isEmpty, "\(label): no Apps, no choice")
                    } else {
                        let one = apps.count == 1
                        XCTAssertEqual(choices.map(\.text), ["Keep open", one ? "Stop it too" : "Stop them too"], label)
                        XCTAssertEqual(choices.map { $0.tone == .accent }, [!stop, stop], label)
                        XCTAssertEqual(s.element("apps-label")?.text, one ? "Its App" : "Its Apps", label)
                        XCTAssertEqual(s.element("apps-names")?.text, one ? "Meme board" : "Meme board and Vault", label)
                        let effect: String
                        switch (one, stop) {
                        case (true, true): effect = "Meme board stops too, and starts again when you resume Meme hunter."
                        case (true, false): effect = "Meme board stays open and says Meme hunter is paused."
                        case (false, true): effect = "Meme board and Vault stop too, and start again when you resume Meme hunter."
                        case (false, false): effect = "Meme board and Vault stay open and say Meme hunter is paused."
                        }
                        XCTAssertEqual(s.element("apps-effect")?.text, effect, label)
                    }
                    states += 1
                }
            }
        }
        XCTAssertEqual(states, 4 * 3 * 2)
    }

    func testTheSheetNamesOnlyTheAppsAPauseCanStop() {
        var sys = Fixture.unit("Meme hunter", slug: "meme", health: .ok)
        sys.links = LabLinks(apps: ["meme-board", "vault", "old"].map { LabLinkRef(ref: $0, found: true, id: $0, slug: $0, name: $0) })
        var vault = Fixture.memeBoard(.paused, system: sys); vault.id = "vault"; vault.slug = "vault"; vault.name = "Vault"
        var old = Fixture.memeBoard(.none, system: sys); old.id = "old"; old.slug = "old"; old.name = "Old"; old.stage = "archived"
        XCTAssertEqual(SystemSpec.pausableApps(sys, units: [sys, Fixture.memeBoard(.none, system: sys), vault, old]), ["Meme board"])
        XCTAssertEqual(SystemSpec.pausableApps(Fixture.unit("Meme hunter", slug: "meme", health: .ok), units: []), [])
    }

    /// The App frame in each way a pause reaches it, with a reason and without.
    func testEveryAppFrameStateHoldsTheRules() {
        let sys = Fixture.unit("Meme hunter", slug: "meme", health: .ok, paused: true)
        var states = 0
        for pause in AppPause.allCases {
            for reason in ["", "Moving it."] {
                let a = Fixture.memeBoard(pause, system: sys, reason: reason)
                let s = AppFrameSpec.of(a)
                let label = "\(pause) reason=\(reason)"
                let defects = SpecRules.defects(s) + Fixture.leaked(s)
                XCTAssertTrue(defects.isEmpty, "\(label): \(defects.joined(separator: "; "))")
                XCTAssertEqual(appPause(a), pause, label)
                switch pause {
                case .none:
                    XCTAssertTrue(s.elements.isEmpty, label); XCTAssertTrue(AppFrameSpec.opens(a), label)
                case .systemPaused:
                    XCTAssertTrue(AppFrameSpec.opens(a), "\(label): it opens as usual")
                    XCTAssertEqual(s.element("system-paused")?.text, "Meme hunter is paused", label)
                    XCTAssertTrue(s.primary.isEmpty, label)
                case .stoppedWith:
                    XCTAssertFalse(AppFrameSpec.opens(a), label)
                    XCTAssertEqual(s.element("state")?.text, "Paused with Meme hunter", label)
                    XCTAssertEqual(s.element("why")?.text, "It stopped when you paused Meme hunter. It opens again when you resume it.", label)
                    XCTAssertEqual(s.primary.map(\.text), ["Resume Meme hunter"], label)
                    XCTAssertEqual(s.primary.first?.target, "resume:meme", "\(label): resumes the automation, not the App")
                case .paused:
                    XCTAssertFalse(AppFrameSpec.opens(a), label)
                    XCTAssertEqual(s.element("state")?.text, "Meme board is paused", label)
                    XCTAssertEqual(s.primary.map(\.text), ["Resume Meme board"], label)
                    XCTAssertEqual(s.primary.first?.target, "resume:meme-board", label)
                    if reason.isEmpty { XCTAssertEqual(s.element("why")?.text, "It opens again when you resume it.", label) }
                    else { XCTAssertEqual(s.element("pause-card")?.text, "“Moving it”", label) }
                }
                XCTAssertFalse(s.elements.flatMap(\.words).contains { $0.contains("not answering") }, "\(label): never the down page")
                states += 1
            }
        }
        XCTAssertEqual(states, 4 * 2)
        XCTAssertTrue(AppFrameSpec.opens(nil))
    }

    func testTheNewPauseFieldsDecode() throws {
        let kept = #"{"id":"a1","slug":"meme-board","kind":"app","name":"Meme board","paused":null,"system_paused":{"id":"s1","slug":"meme","name":"Meme hunter","at":"2026-12-13T09:00:00Z","reason":"Moving it"}}"#
        let stopped = #"{"id":"a1","slug":"meme-board","kind":"app","name":"Meme board","state":"paused","paused":{"at":"2026-12-13T09:00:00Z","by":"person","reason":"Paused with Meme hunter.","with":{"id":"s1","slug":"meme","name":"Meme hunter"}},"system_paused":null}"#
        let k = try JSONDecoder().decode(LabUnit.self, from: Data(kept.utf8))
        let s = try JSONDecoder().decode(LabUnit.self, from: Data(stopped.utf8))
        XCTAssertEqual(appPauseLine(k), "Meme hunter is paused")
        XCTAssertEqual(appPauseLine(s), "Paused with Meme hunter")
        XCTAssertEqual(s.pausedWith?.ref, "s1")
        XCTAssertFalse(k.isPaused)
    }

    /// The pause effect line says the same on the phone (pauseWords).
    func testThePauseLineForMixedJobs() {
        var u = Fixture.unit("Meme hunter", slug: "meme", health: .ok)
        u.parts[0].kind = "schedule"
        XCTAssertEqual(SystemSpec.pauseLine(u), "Bench holds the jobs it runs and does not check it until you resume it. The jobs that run outside Bench keep running.")
    }
}
