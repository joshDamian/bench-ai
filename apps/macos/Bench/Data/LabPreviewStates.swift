import Foundation

#if DEBUG
/// Debug builds only: a made-up lab with the newer states, for screenshots on a machine that
/// cannot reach a server that has them. Turned on with `bench://states?on=1`, off with `on=0`.
/// The phone shows the same made-up states (ui/lab/Preview.kt): Hyperliquid trader waits on
/// Meme hunter, with an agent every 15 minutes, one that runs when something it uses fails,
/// and a one-off that failed with exit code 3.
enum LabPreviewStates {
    static var on = false
    /// Pinned to Home in the made-up lab (the phone's Preview.kt pins the same).
    static var pins = ["unit:melee-farm", "unit:wallet", "project:moments"]
    static let waiter = "hyperliquid-trader"
    /// How many of the made-up Apps a pause reaches (2, 1 or 0), for pictures of Home's Apps:
    /// `bench://states?on=1&paused=1`. At 1 Textile Stitch bot (and Stitch board) stays paused.
    static var appsPaused = 2

    private static func ago(_ minutes: Double) -> String { LabDate.iso(Date().addingTimeInterval(-minutes * 60)) }

    private static func check(_ name: String, _ says: String, _ state: String, _ since: Double) -> LabPromise {
        LabPromise(name: name, says: says, severity: "high", state: LabPromiseState(state: state, since: ago(since)))
    }

    private static func part(_ name: String, _ title: String?, _ status: String, every: String? = nil) -> LabPart {
        LabPart(name: name, kind: "observed", every: every, state: LabPartState(status: status, since: ago(60 * 30)), title: title)
    }

    private static func system(_ slug: String, _ name: String, _ area: String, _ purpose: String, _ state: String,
                               _ pulse: LabPulse?, _ promises: [LabPromise], _ parts: [LabPart], stage: String = "live") -> LabUnit {
        var u = LabUnit()
        u.id = slug; u.slug = slug; u.key = slug; u.name = name; u.kind = "system"; u.stage = stage
        u.area = area; u.purpose = purpose; u.state = state; u.pulse = pulse; u.promises = promises; u.parts = parts
        u.attention = state == "broken" ? 1 : state == "kept" ? 6 : 4
        u.declared = .object(["policy": .object(["restart": .string("ask"), "manifest_change": .string("ask")])])
        return u
    }

    static func lab() -> [LabUnit] {
        let stream = "The launch stream wrote to its log in the last 15 minutes"
        var app = LabUnit(); app.id = "meme-dashboard"; app.slug = app.id; app.name = "Meme dashboard"; app.kind = "app"; app.owner = "meme-hunter"; app.state = "kept"
        var vault = LabUnit(); vault.id = "vault"; vault.slug = "vault"; vault.name = "Vault"; vault.kind = "app"; vault.state = "kept"
        var kb = LabUnit(); kb.id = "trading-kb"; kb.slug = kb.id; kb.name = "Trading knowledge base"; kb.kind = "resource"; kb.purpose = "What is known about markets."
        // A pause that reaches Apps (the phone's Preview.kt has the same): HyperFX Simplex node is
        // paused with its App kept open; Textile Stitch bot is paused with its App stopped too.
        func link(_ slug: String, _ name: String) -> LabLinkRef { LabLinkRef(ref: slug, found: true, id: slug, slug: slug, name: name, kind: "app", stage: "live") }
        var fx = system("hyperfx-simplex-node", "HyperFX Simplex node", "Money", "Prices FX quotes and keeps its inventory in its band.", "paused", nil,
                        [check("quotes", "Quotes were priced in the last 5 minutes", "kept", 60 * 30)], [part("quoter", "Quoter", "down", every: "1m")])
        fx.parts[0].kind = "schedule"
        fx.paused = LabPause(at: ago(120), by: "person", reason: "Moving it to the new box.")
        fx.links = LabLinks(apps: [link("hyperfx-portal", "HyperFX portal")])
        var stitch = system("textile-stitch-bot", "Textile Stitch bot", "Money", "Makes a market for cNGN on Textile.", "paused", nil,
                            [check("band", "Inventory stayed in its band", "kept", 60 * 30)], [part("maker", "Market maker", "down")])
        stitch.parts[0].kind = "service"
        stitch.paused = LabPause(at: ago(45), by: "person", reason: "")
        stitch.links = LabLinks(apps: [link("stitch-board", "Stitch board")])
        var portal = LabUnit(); portal.id = "hyperfx-portal"; portal.slug = portal.id; portal.name = "HyperFX portal"; portal.kind = "app"
        portal.owner = "hyperfx-simplex-node"; portal.state = "kept"
        portal.systemPaused = LabPauseRef(id: "hyperfx-simplex-node", slug: "hyperfx-simplex-node", name: "HyperFX Simplex node", at: ago(120), reason: "Moving it to the new box.")
        var board = LabUnit(); board.id = "stitch-board"; board.slug = board.id; board.name = "Stitch board"; board.kind = "app"
        board.owner = "textile-stitch-bot"; board.state = "paused"
        board.paused = LabPause(at: ago(45), by: "person", reason: "Paused with Textile Stitch bot.",
                                with: LabPauseRef(id: "textile-stitch-bot", slug: "textile-stitch-bot", name: "Textile Stitch bot"))
        var hunter = system("meme-hunter", "Meme hunter", "Money", "Scans meme launches, grades public callers and trades small under written rules.", "broken",
                            LabPulse(state: "failing", text: "Nothing new", at: ago(60 * 24 * 13), promise: stream),
                            [check("stream-alive", stream, "broken", 60 * 24 * 13), check("scanning", "The scanner ran in the last 10 minutes", "kept", 60 * 16)],
                            [part("tick", "Scanner", "up", every: "2m"), part("stream", nil, "down")])
        hunter.links = LabLinks(apps: [link("meme-dashboard", "Meme dashboard")])
        hunter.project = LabProjectRef(id: "meme-hunter", name: "meme-hunter")
        app.project = LabProjectRef(id: "meme-hunter", name: "meme-hunter")
        let list = [
            hunter,
            system(waiter, "Hyperliquid trader", "Money", "Trades the Hyperliquid book under written limits and reconciles it every few minutes.", "kept",
                   LabPulse(state: "ok", text: "Book reconciled", at: ago(2)),
                   [check("book", "The book was reconciled in the last 15 minutes", "kept", 60 * 20)], [part("trader", "Trader", "up", every: "5m")]),
            system("research-manager", "Research manager", "Work", "Keeps the research goals moving.", "kept", LabPulse(state: "ok", text: "Goals checked", at: ago(8)),
                   [check("goals", "The goals were checked in the last hour", "kept", 60 * 5)], [part("goals", "Goals", "up", every: "1h")]),
            system("melee-farm", "Melee farm", "Work", "Runs the melee rounds.", "kept", LabPulse(state: "ok", text: "Round ran", at: ago(50)),
                   [check("round", "A round ran in the last 2 hours", "kept", 60 * 9)], [part("round", "Round", "up", every: "1h")]),
            system("delphi-agent", "Delphi agent", "Work", "Answers forecasting questions.", "unknown", nil, [], [], stage: "draft"),
            fx, stitch, portal, board, app, vault, kb,
        ] + more()
        let unpause: Set<String> = appsPaused <= 0 ? ["hyperfx-simplex-node", "hyperfx-portal", "textile-stitch-bot", "stitch-board"]
            : appsPaused == 1 ? ["hyperfx-simplex-node", "hyperfx-portal"] : []
        return list.map { u in
            guard unpause.contains(u.slug) else { return u }
            var v = u; v.paused = nil; v.systemPaused = nil; v.state = "kept"; return v
        }.map(overlay)
    }

    /// More of everything than Home shows (Design-brief.md, "One rule for every section"):
    /// two more failing automations, one ready to go live, quiet ones and twelve Apps in all.
    private static func more() -> [LabUnit] {
        func ok(_ slug: String, _ name: String, _ area: String, _ purpose: String, _ text: String, _ minutes: Double) -> LabUnit {
            system(slug, name, area, purpose, "kept", LabPulse(state: "ok", text: text, at: ago(minutes)),
                   [check("ran", "\(text) in the last day", "kept", 60)], [part("run", "Run", "up", every: "1h")])
        }
        func bad(_ slug: String, _ name: String, _ area: String, _ purpose: String, _ says: String, _ minutes: Double) -> LabUnit {
            system(slug, name, area, purpose, "broken", LabPulse(state: "failing", text: "Nothing new", at: ago(minutes), promise: says),
                   [check("fresh", says, "broken", minutes)], [part("run", "Run", "down")])
        }
        func app(_ slug: String, _ name: String, owner: String = "") -> LabUnit {
            var a = LabUnit(); a.id = slug; a.slug = slug; a.name = name; a.kind = "app"; a.owner = owner; a.state = "kept"; return a
        }
        let ready = system("gas-station", "Gas station", "Money", "Keeps the trading wallets topped up with gas.", "unknown", nil,
                           [check("gas", "Every wallet holds gas for a day", "unknown", 10)], [part("topup", "Top-up", "down", every: "30m")], stage: "draft")
        let recorder = system("multichain-recorder", "Multichain recorder", "Lab", "Records fills across chains.", "unknown", nil, [], [], stage: "draft")
        return [
            bad("caller-watcher", "Caller watcher", "Lab", "Watches public callers and grades their picks.", "The callers feed wrote in the last hour", 60 * 5),
            bad("price-feed", "Price feed", "Money", "Keeps the reference prices fresh.", "Prices were fetched in the last 10 minutes", 60 * 2),
            ok("job-hunter", "Job hunter", "Work", "Reads the job sources every 3 hours and keeps the best openings.", "Hunter ran", 19),
            ok("night-digest", "Night digest", "Lab", "Writes what happened overnight.", "Digest written", 60 * 9),
            ok("inbox-sorter", "Inbox sorter", "Work", "Sorts the mail into what needs an answer.", "Mail sorted", 40),
            ok("fills-reconciler", "Fills reconciler", "Money", "Matches every fill to its order.", "Fills matched", 6),
            ready, recorder,
            app("job-tracker", "Job tracker", owner: "job-hunter"), app("wallet", "Wallet"), app("fills-viewer", "Fills viewer", owner: "fills-reconciler"),
            app("digest-reader", "Digest reader", owner: "night-digest"), app("postcards", "Postcards"), app("research-notes", "Research notes and reading list"),
            app("price-board", "Price board", owner: "price-feed"), app("caller-board", "Caller board", owner: "caller-watcher"),
        ]
    }

    /// Made-up code, as Joshua's server has it: many projects, a few of them busy (the phone's
    /// Preview.kt has the same). `meme-hunter` runs Meme hunter and Meme dashboard.
    static func projects() -> [Project] {
        ["amebo-archive", "azza-whatsapp-bot", "bench-ai", "josh-portfolio", "js-runner", "kron", "meme-hunter",
         "moments", "novara-mobileapp", "postcard-gallery", "research", "throwaway"].map { Project(id: $0, name: $0) }
    }

    static func tasks() -> [BenchTask] {
        [BenchTask(id: "t1", project_id: "meme-hunter", title: "Retry the launch stream", state: "active", check_status: "failed", updated_at: ago(25)),
         BenchTask(id: "t2", project_id: "bench-ai", title: "Keep composer drafts", state: "active", check_status: "passed", updated_at: ago(12)),
         BenchTask(id: "t3", project_id: "kron", title: "Weekly digest", state: "active", updated_at: ago(60 * 3)),
         BenchTask(id: "t4", project_id: "moments", title: "Old idea", state: "merged", updated_at: ago(60 * 24 * 2))]
    }

    /// Many providers with many models, for the model menu's picture.
    static func providers() -> [ProviderInfo] {
        let models = ["Claude Fable 5.1", "Claude Haiku 4.5", "Claude Opus 4.8", "Claude Opus 5", "Claude Opus 5.5", "Claude Sonnet 4.6", "Claude Sonnet 5", "Claude Sonnet 5.5"]
        func p(_ id: String, _ name: String) -> ProviderInfo {
            ProviderInfo(id: id, name: name, enabled: true, ready: true, reason: nil,
                         models: models.map { ModelInfo(id: "\(id):\($0)", name: $0, display_name: $0, enabled: true) })
        }
        return [p("anthropic", "Anthropic"), p("claude", "Anthropic (Claude login)"), p("sonia", "Claude Login (Sonia)"), p("bedrock", "Bedrock")]
    }

    /// The waiting automation's made-up state.
    static func overlay(_ u: LabUnit) -> LabUnit {
        guard u.slug == waiter, !u.isPaused, !u.isDraft else { return u }
        var v = u
        let tail = ["Backfilling prices from 2026-11-01", "Fetched 2,880 candles for BTC", "Fetched 2,880 candles for ETH",
                    "Fetching candles for SOL", "Error: the exchange answered 429 Too Many Requests", "Gave up after 5 tries"].joined(separator: "\n")
        let made = [
            LabPart(name: "review", kind: "agent", every: "15m",
                    state: LabPartState(status: "idle", endedAt: ago(1), lastRun: ago(3), lastResult: "ok", nextRun: ago(-12)),
                    title: "Morning review", prompt: "Look over the book and say what changed."),
            LabPart(name: "fixer", kind: "agent", state: LabPartState(status: "idle"), title: "Fixer",
                    prompt: "Find out what broke and say what to do.", wake: "dependency_broken"),
            LabPart(name: "backfill", kind: "job",
                    state: LabPartState(status: "failed", lastExit: 3, tail: tail, startedAt: ago(46), endedAt: ago(40)), title: "Backfill prices"),
        ]
        v.state = "degraded"
        v.attention = 2
        v.waitingOn = [LabWaitRef(id: "meme-hunter", slug: "meme-hunter", name: "Meme hunter")]
        v.pulse = LabPulse(state: "failing", text: "Waiting on Meme hunter", since: ago(60 * 24 * 13))
        v.parts = u.parts.filter { p in !made.contains { $0.name == p.name } } + made
        return v
    }

    /// Made-up history for the waiting automation: a skipped run, the wait, a failed one-off, two folded days.
    static func events(_ ref: String) -> [LabEvent] {
        guard ref == waiter else { return [] }
        func ev(_ id: Int64, _ min: Double, _ kind: String, _ part: String = "", _ actor: String = "supervisor", _ data: [String: JSONValue] = [:]) -> LabEvent {
            LabEvent(id: -id, at: ago(min), unitId: waiter, part: part, kind: kind, actorKind: actor, data: .object(data))
        }
        return [
            ev(1, 3, "part.done", "review", "schedule"),
            ev(2, 18, "part.skipped", "review", "schedule", ["reason": .string("Hyperliquid trader has spent $5 of its $5 daily cap today.")]),
            ev(3, 40, "part.failed", "backfill", "supervisor", ["exit_code": .number(3)]),
            ev(4, 60 * 5, "unit.degraded", "", "supervisor", ["waiting_on": .array([.object(["name": .string("Meme hunter")])])]),
            ev(5, 60 * 24 * 190, "events.summary", "", "supervisor", ["total": .number(12), "counts": .object(["part.started": .number(8), "promise.kept": .number(4)])]),
            ev(6, 60 * 24 * 191, "events.summary", "", "supervisor", ["total": .number(40), "counts": .object(["part.started": .number(30), "promise.broken": .number(2), "promise.kept": .number(8)])]),
        ]
    }
}
#endif
