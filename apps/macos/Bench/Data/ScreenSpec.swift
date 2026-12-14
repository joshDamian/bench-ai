import Foundation

// The screen specs (docs/UI-RULES.md §5): Home, a System and Conversations, each a pure
// function from what is known to an ordered list of elements. A view draws its spec; it does
// not decide content on its own. The exhaustive tests walk every state of each screen's
// domain and hold the spec to R1, R2, R3, R5, R6 and R7.

enum SpecRole: String, Hashable {
    case date, header, search, settings, composer, suggestion, section, needs, primaryAction, action,
         tile, row, card, stateLine, name, purpose, menuItem, strip, notice, list, pane, meta, figure, step, back, menu
}

enum SpecPlace: String, Hashable {
    case firstScreen = "first-screen", deeper, menu
}

enum SpecTone: String, Hashable { case plain, bad, good, muted, accent, warn }

enum SpecGlyph: String, Hashable {
    /// `linked`: waiting on an automation it uses that is failing.
    case ok, failing, unknown, notLive, paused, waiting, running, done, closed, app, code, knowledge, person, bench, agent, linked
}

struct SpecElement: Hashable, Identifiable {
    /// Unique within its spec: "need:meme-hunter", "check:scanning".
    var id: String
    /// The layout check's id (`.uiCheck`), for the essentials: "home.needs".
    var ui: String?
    var role: SpecRole
    var text: String
    /// Lines under the text.
    var secondary: [String] = []
    /// The one fact it carries (R3): "problem:meme-hunter", "pulse:meme-hunter", "state-line".
    var fact: String?
    var place: SpecPlace = .firstScreen
    /// Where a click goes: "unit:<ref>", "app:<ref>", "ask:<ref>", "session:<id>", "action:<name>".
    var target: String?
    var tone: SpecTone = .plain
    var glyph: SpecGlyph?
    /// A quiet word on the right: an area, a status, a time.
    var trailing: String?
    /// The section it belongs to: "needs", "apps", "automations", "checks".
    var group: String?
    /// A badge beside the title: "Spends money".
    var badge: String?
    /// An App's slug, for its tint.
    var slug: String?
    /// Pinned to Home: an App's card carries the pin mark (a mark, not words).
    var pinned = false

    /// Every word the element puts on screen.
    var words: [String] { [text] + secondary + [trailing, badge].compactMap { $0 } }

    /// How its text is set (docs/UI-RULES.md R15). Its secondary lines, trailing word and
    /// badge are always `.sentence`, `.meta` or `.value`: regular.
    var type: SpecType {
        switch role {
        case .header, .name: .title
        case .section: .label
        case .needs, .tile, .strip, .step: .name
        case .primaryAction, .action, .menuItem, .back, .menu, .settings: .action
        case .stateLine: .state
        case .purpose, .notice, .composer, .suggestion: .sentence
        case .figure: .value
        case .date, .search, .meta, .list, .pane: .meta
        case .row:
            // A check is a sentence, a history line is what happened, About is a value;
            // everything else in a list is a thing with a name.
            switch group {
            case "checks", "history": .sentence
            case "about": .value
            default: .name
            }
        case .card:
            // The pause reason and the cause are sentences; notes and approvals have a name.
            id == "pause-card" || id == "cause" ? .sentence : .name
        }
    }
}

/// A text element's type role: the weight follows from it. Bold is the page title only.
enum SpecType: String, Hashable, CaseIterable {
    /// The page title: 2xl, bold, the theme's title face. Once per screen.
    case title
    /// An item's name: a card, a row, an App, a list title.
    case name
    /// A small muted section label: "Needs you", "Checks".
    case label
    /// A button's label.
    case action
    /// Running text: a purpose, a cause, a check, a suggestion.
    case sentence
    /// A state: shown by colour and icon, never weight.
    case state
    /// A value: a figure, a time, an About fact.
    case value
    /// Quiet small text: a date, an empty list's line.
    case meta

    var weight: TypeWeight {
        switch self {
        case .title: .title
        case .name, .label, .action: .medium
        case .sentence, .state, .value, .meta: .regular
        }
    }
}

struct ScreenSpec: Hashable {
    var screen: String
    var elements: [SpecElement]

    func items(_ group: String) -> [SpecElement] { elements.filter { $0.group == group } }
    func first(_ role: SpecRole) -> SpecElement? { elements.first { $0.role == role } }
    func all(_ role: SpecRole) -> [SpecElement] { elements.filter { $0.role == role } }
    func element(_ id: String) -> SpecElement? { elements.first { $0.id == id } }
    var primary: [SpecElement] { all(.primaryAction) }
}

// MARK: - An App whose automation is paused (Design-brief.md, 2026-12-13)

/// How a pause reaches an App: open while its System is paused, stopped with it, paused on its
/// own, or not at all. The phone has the same (AppPause).
enum AppPause: CaseIterable { case none, systemPaused, stoppedWith, paused }

func appPause(_ a: LabUnit) -> AppPause {
    if a.pausedWith != nil { return .stoppedWith }
    if a.isPaused { return .paused }
    if a.systemPaused != nil { return .systemPaused }
    return .none
}

/// The System's name as the App shows it.
func appPauseSystem(_ a: LabUnit) -> String {
    if let w = a.pausedWith { return w.name.isEmpty ? w.slug : w.name }
    if let s = a.systemPaused { return s.name.isEmpty ? s.slug : s.name }
    return ""
}

/// The tile's line (the phone says the same): "Meme hunter is paused", "Paused with Meme hunter", "Paused", or nil.
func appPauseLine(_ a: LabUnit) -> String? {
    switch appPause(a) {
    case .systemPaused: "\(appPauseSystem(a)) is paused"
    case .stoppedWith: "Paused with \(appPauseSystem(a))"
    case .paused: "Paused"
    case .none: nil
    }
}

/// The All Apps entry's second line (the phone says the same): "Meme dashboard is paused",
/// "Meme dashboard and Stitch board are paused", "4 Apps are paused", or nil when none is.
func pausedAppsLine(_ apps: [LabUnit]) -> String? {
    let names = apps.filter { appPause($0) != .none }.map(\.name).sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
    switch names.count {
    case 0: return nil
    case 1: return "\(names[0]) is paused"
    case 2: return "\(names[0]) and \(names[1]) are paused"
    default: return "\(names.count) Apps are paused"
    }
}

/// The App frame (Design-brief.md, "View: an App", "Its automation paused"): kept open, the App
/// opens with a slim note; stopped with its automation (or paused on its own), the frame shows a
/// calm paused state whose one action resumes it, never the down page.
enum AppFrameSpec {
    /// True when the frame opens the App: it is not paused itself.
    static func opens(_ a: LabUnit?) -> Bool {
        guard let a else { return true }
        let p = appPause(a)
        return p == .none || p == .systemPaused
    }

    static func of(_ a: LabUnit?) -> ScreenSpec {
        var out: [SpecElement] = []
        guard let a else { return ScreenSpec(screen: "app", elements: out) }
        let system = appPauseSystem(a)
        switch appPause(a) {
        case .none: break
        case .systemPaused:
            out.append(SpecElement(id: "system-paused", role: .notice, text: "\(system) is paused", fact: "system-paused", tone: .muted, glyph: .paused))
        case .stoppedWith:
            let ref = a.pausedWith.map { $0.ref.isEmpty ? a.ref : $0.ref } ?? a.ref
            out.append(SpecElement(id: "state", role: .stateLine, text: "Paused with \(system)", fact: "state-line", tone: .muted, glyph: .paused))
            out.append(SpecElement(id: "why", role: .purpose, text: "It stopped when you paused \(system). It opens again when you resume it.", fact: "cause"))
            out.append(SpecElement(id: "resume", role: .primaryAction, text: "Resume \(system)", target: "resume:\(ref)"))
        case .paused:
            out.append(SpecElement(id: "state", role: .stateLine, text: "\(a.name) is paused", fact: "state-line", tone: .muted, glyph: .paused))
            let reason = trimDot(a.paused?.reason.trimmingCharacters(in: .whitespacesAndNewlines) ?? "")
            out.append(reason.isEmpty
                ? SpecElement(id: "why", role: .purpose, text: "It opens again when you resume it.", fact: "cause")
                : SpecElement(id: "pause-card", role: .card, text: "“\(reason)”", fact: "pause-reason", tone: .muted))
            out.append(SpecElement(id: "resume", role: .primaryAction, text: "Resume \(a.name)", target: "resume:\(a.ref)"))
        }
        return ScreenSpec(screen: "app", elements: out)
    }
}

// MARK: - Home

/// A conversation waiting for the person, for Home's Needs you.
struct HomeAsk: Hashable {
    var id: String
    var title: String
    /// The automation it is about, or nil for one started from Home.
    var unitName: String?
    var unitRef: String?
    var at: String?
}

/// A codebase for Code and knowledge, with what is going on in it (the phone has the same).
struct HomeProject: Hashable {
    var id: String
    var name: String
    /// Open changes (active tasks), and of those: failing their checks, waiting for review.
    var active = 0
    var review = 0
    var failed = 0
    /// Conversations working in it now.
    var running = 0
    /// The newest change to any of its conversations or tasks (their `updated_at`).
    var lastAt: String? = nil
    /// The automations and Apps that run from it, by name.
    var runs: [String] = []
}

/// Home's code list (Design-brief.md, "Code and knowledge", 2026-12-13): only the projects
/// doing something, busiest first, then "All code · N". The phone has the same words.
enum HomeCode {
    /// At most this many code and knowledge cards on Home, the phone's limit too.
    static let limit = 5
    /// Worked on within this long counts as doing something.
    static let recent: TimeInterval = 7 * 24 * 3600

    /// "1 change fails its checks", "Bench is changing it now", "Worked on 3h ago", or nil when quiet.
    static func activity(_ p: HomeProject, now: Date) -> String? {
        if p.failed > 0 { return p.failed == 1 ? "1 change fails its checks" : "\(p.failed) changes fail their checks" }
        if p.review > 0 { return p.review == 1 ? "1 change waits for your review" : "\(p.review) changes wait for your review" }
        if p.running > 0 { return "Bench is changing it now" }
        if p.active > 0 { return p.active == 1 ? "1 change in progress" : "\(p.active) changes in progress" }
        if let t = LabDate.parse(p.lastAt), now.timeIntervalSince(t) < recent {
            return now.timeIntervalSince(t) < 60 ? "Worked on a minute ago" : "Worked on \(sinceWords(p.lastAt, now: now)) ago"
        }
        return nil
    }

    /// Busiest first: failing, waiting for review, being changed, open changes, then worked on lately.
    static func rank(_ p: HomeProject) -> Int {
        p.failed > 0 ? 0 : p.review > 0 ? 1 : p.running > 0 ? 2 : p.active > 0 ? 3 : 4
    }

    /// The busy projects, busiest first, then the newest, then by name; at most `limit`.
    static func busy(_ ps: [HomeProject], now: Date, limit: Int = HomeCode.limit) -> [HomeProject] {
        let on = ps.filter { activity($0, now: now) != nil }.sorted { a, b in
            if rank(a) != rank(b) { return rank(a) < rank(b) }
            let ta = LabDate.parse(a.lastAt) ?? .distantPast, tb = LabDate.parse(b.lastAt) ?? .distantPast
            if ta != tb { return ta > tb }
            return a.name.localizedCompare(b.name) == .orderedAscending
        }
        return Array(on.prefix(limit))
    }

    /// "Runs Meme hunter", "Runs Meme hunter and Meme dashboard", "Runs Meme hunter, Vault and 2 more", or nil.
    static func runs(_ names: [String]) -> String? {
        switch names.count {
        case 0: return nil
        case 1: return "Runs \(names[0])"
        case 2: return "Runs \(names[0]) and \(names[1])"
        default: return "Runs \(names[0]), \(names[1]) and \(names.count - 2) more"
        }
    }

    static func allLabel(_ count: Int) -> String { "All code · \(count)" }
}

struct HomeInput {
    var units: [LabUnit]
    var gate: [LabApproval] = []
    var asks: [HomeAsk] = []
    var projects: [HomeProject] = []
    var choice: StartChoice
    var loaded = true
    var failed: String?
    var now: Date
    /// Pinned to Home, oldest pin first: "unit:<id>" (an App or an automation), "project:<id>".
    var pins: [String] = []
    /// When this device last opened each App, by the App's id (seconds since 1970).
    var appOpened: [String: Double] = [:]
}

/// What the composer can be set to.
enum ComposerTarget: Hashable {
    /// Home: a conversation with Bench about anything.
    case home
    /// A System: a conversation with it.
    case unit(ref: String, name: String, health: AutoHealth)
    /// Code: a task in a project, on its own branch.
    case code(projectId: String, name: String)
}

enum HomeSpec {
    /// Home's limits (Design-brief.md, "One rule for every section"), the same on the phone:
    /// pinned items come first and count against them; each section then ends with its
    /// "All … · N" entry. Code and knowledge share HomeCode.limit.
    /// What an empty lab puts in the composer and offers first.
    static let emptyFill = "Find what already runs on this machine and add it"
    static let needsLimit = 3
    static let appsLimit = 4
    static let automationsLimit = 5

    /// An automation that is not live yet and waits only for the person's approval: it needs them.
    static func readyToGoLive(_ u: LabUnit) -> Bool { u.isDraft && u.kind != "app" && draftLine(u) == "Waiting for your approval" }

    /// `full`: no limits, for the full views (Needs you, Apps).
    static func of(_ s: HomeInput, full: Bool = false) -> ScreenSpec {
        var out: [SpecElement] = []
        let live = s.units.filter { !$0.isArchived }
        let automations = live.filter { $0.kind == "system" && !$0.isDraft }
        let ready = live.filter(readyToGoLive).sorted { $0.name.localizedCompare($1.name) == .orderedAscending }
        // Every automation not live yet, as the list the line opens shows them; one that waits
        // only for the person's approval is also in Needs you, where they act on it.
        let notLive = live.filter { $0.isDraft && $0.kind != "app" }
        let pinOrder = Dictionary(s.pins.enumerated().map { ($1, $0) }, uniquingKeysWith: { a, _ in a })
        func pin(_ u: LabUnit) -> Int? { pinOrder["unit:\(u.id)"] }
        let apps = live.filter { $0.isApp && !$0.isDraft }
        let knowledge = live.filter { $0.kind == "resource" }
        let empty = s.loaded && live.isEmpty

        out.append(SpecElement(id: "date", role: .date, text: homeDate(s.now), fact: "date"))
        out.append(SpecElement(id: "greeting", ui: "home.header", role: .header, text: greetingWords(s.now), fact: "greeting"))
        out.append(SpecElement(id: "search", ui: "home.search", role: .search, text: "Search", target: "action:search", trailing: "⌘K"))
        out.append(SpecElement(id: "settings", ui: "home.settings", role: .settings, text: "Settings", target: "action:settings"))
        out.append(SpecElement(id: "composer", ui: "home.composer", role: .composer, text: "Tell Bench what you need",
                               secondary: empty ? ["Find what already runs on this machine and add it"] : [], fact: "composer"))
        out.append(SpecElement(id: "start", role: .primaryAction, text: "Start", target: "action:start", tone: s.choice.blocked == nil ? .plain : .muted, trailing: "⌘↵"))
        if let line = s.choice.blocked ?? s.choice.note {
            // Not at rest: the chip says it; the line shows once the person writes or presses Start.
            out.append(SpecElement(id: "model-line", role: .notice, text: line, fact: "model-line", place: .deeper, tone: s.choice.blocked == nil ? .muted : .bad))
        }

        // Three suggestions from the lab's state: the problem first when there is one.
        let problems = automations.compactMap { u in problemOf(u, now: s.now).map { (u, $0) } }
        var ideas: [(String, String)] = []
        if empty {
            ideas = [("Find what already runs on this machine and add it", "fill"), ("What can Bench run for me?", "fill")]
        } else {
            if let (u, p) = problems.first { ideas.append((p.homeQuestion, "ask:\(u.ref)")) }
            if let well = automations.first(where: { autoHealth($0) == .ok }) {
                ideas.append(("How did \(well.name) do this week?", "ask:\(well.ref)"))
            }
            if problems.isEmpty { ideas.append(("What happened today?", "fill")) }
            ideas.append(("Find what already runs on this machine and add it", "fill"))
        }
        ideas = Array(ideas.prefix(2)) + [("Set up something new", "fill:new")]
        for (i, idea) in ideas.prefix(3).enumerated() {
            out.append(SpecElement(id: "suggestion:\(i)", role: .suggestion, text: idea.0, target: idea.1))
        }

        if let failed = s.failed {
            out.append(SpecElement(id: "failed", role: .notice, text: "Bench could not read the latest. What you see may be out of date.",
                                   secondary: [failed], fact: "failed", tone: .bad))
        }
        if !s.loaded {
            out.append(SpecElement(id: "loading", role: .notice, text: "Reading what runs…", fact: "loading", tone: .muted))
        }

        // Needs you: one card per problem (one System, one card), then questions, then waits,
        // then what is ready to go live. Each card is followed by its actions.
        var needs: [SpecElement] = []
        for (u, p) in problems {
            var lines: [String] = []
            // What was seen, not the check's own sentence (that belongs on the System page).
            if let seen = pulseWords(u.pulse, now: s.now) { lines.append(seen + ".") }
            if let cause = p.cause { lines.append(cause) }
            let since = whenWords(p.since, now: s.now)
            needs.append(SpecElement(id: "need:\(u.ref)", ui: "home.needs", role: .needs, text: p.headline,
                                     secondary: [since.isEmpty ? u.name : "\(u.name) · since \(since)"] + lines,
                                     fact: "problem:\(u.ref)", target: "unit:\(u.ref)", tone: .bad, glyph: .failing, group: "needs"))
            needs.append(SpecElement(id: "need:\(u.ref):ask", role: .action, text: "Ask \(u.name)", target: "ask:\(u.ref)", tone: .accent, group: "needs:need:\(u.ref)"))
            needs.append(SpecElement(id: "need:\(u.ref):details", role: .action, text: "Details", target: "unit:\(u.ref)", group: "needs:need:\(u.ref)"))
        }
        for a in s.gate {
            let unit = live.first { $0.id == a.unitId || $0.ref == a.unitId }
            let name = unit?.name ?? a.unitName
            needs.append(SpecElement(id: "gate:\(a.id)", ui: "home.needs", role: .needs, text: gateHeadline(a, unitName: name),
                                     secondary: [[name, shortWhen(a.at, now: s.now)].filter { !$0.isEmpty }.joined(separator: " · ")]
                                        + (a.reason.isEmpty ? [] : [a.reason]),
                                     fact: "gate:\(a.id)", target: unit.map { "unit:\($0.ref)" }, tone: .warn, glyph: .waiting, group: "needs"))
            needs.append(SpecElement(id: "gate:\(a.id):allow", role: .action, text: "Allow", target: "allow:\(a.id)", tone: .accent, group: "needs:gate:\(a.id)"))
            needs.append(SpecElement(id: "gate:\(a.id):deny", role: .action, text: "Deny", target: "deny:\(a.id)", group: "needs:gate:\(a.id)"))
        }
        for a in s.asks {
            needs.append(SpecElement(id: "wait:\(a.id)", ui: "home.needs", role: .needs, text: a.title,
                                     secondary: [[a.unitName ?? "From Home", "Waiting for you", shortWhen(a.at, now: s.now)].filter { !$0.isEmpty }.joined(separator: " · ")],
                                     fact: "conversation:\(a.id)", target: "session:\(a.id)", tone: .accent, glyph: .waiting, group: "needs"))
            needs.append(SpecElement(id: "wait:\(a.id):open", role: .action, text: "Open", target: "session:\(a.id)", tone: .accent, group: "needs:wait:\(a.id)"))
        }
        for u in ready {
            needs.append(SpecElement(id: "ready:\(u.ref)", ui: "home.needs", role: .needs, text: "\(u.name) is ready to go live",
                                     secondary: ["Waiting for your approval"], fact: "ready:\(u.ref)", target: "unit:\(u.ref)",
                                     tone: .accent, glyph: .notLive, group: "needs"))
            needs.append(SpecElement(id: "ready:\(u.ref):setup", role: .action, text: "Set it up", target: "unit:\(u.ref)", tone: .accent, group: "needs:ready:\(u.ref)"))
        }
        let cards = needs.filter { $0.role == .needs }
        if !cards.isEmpty {
            out.append(SpecElement(id: "section:needs", role: .section, text: "Needs you"))
            let shown = Set(cards.prefix(full ? cards.count : needsLimit).map(\.id))
            out += needs.filter { e in e.role == .needs ? shown.contains(e.id) : shown.contains(String((e.group ?? "").dropFirst("needs:".count))) }
            let more = cards.count - shown.count
            if more > 0 {
                out.append(SpecElement(id: "needs:more", role: .action, text: more == 1 ? "1 more needs you" : "\(more) more need you",
                                       fact: "needs:more", target: "all:needs", group: "needs-more"))
            }
        }

        // Apps.
        out.append(SpecElement(id: "section:apps", ui: "home.apps", role: .section, text: "Apps"))
        if apps.isEmpty {
            out.append(SpecElement(id: "apps:none", role: .meta, text: "No apps yet. An automation that has a page shows it here.", group: "apps"))
        }
        // Pinned first, then the most recently opened here, then by name; paused ones last.
        let orderedApps = apps.sorted { a, b in
            let pa = pin(a), pb = pin(b)
            if (pa != nil) != (pb != nil) { return pa != nil }
            if let pa, let pb, pa != pb { return pa < pb }
            let qa = appPause(a) != .none, qb = appPause(b) != .none
            if qa != qb { return !qa }
            let ta = s.appOpened[a.id] ?? 0, tb = s.appOpened[b.id] ?? 0
            if ta != tb { return ta > tb }
            return a.name.localizedCompare(b.name) == .orderedAscending
        }
        // On Home a paused App is said once, in the All Apps entry: it is left out unless it is
        // pinned, and its card has no pause line and is not faded (it keeps the pause mark).
        let shownApps = full ? orderedApps : Array(orderedApps.filter { pin($0) != nil || appPause($0) == .none }.prefix(appsLimit))
        for a in shownApps {
            // No owner is no owner: an empty one must not match a Unit whose key is empty too.
            let owner = a.owner.isEmpty ? nil : live.first { $0.slug == a.owner || $0.id == a.owner || $0.key == a.owner }
            // In the Apps view an App whose automation is paused says so, in place of what it
            // belongs to; one stopped with it is quieter (tone muted).
            let pause = appPause(a)
            out.append(SpecElement(id: "app:\(a.ref)", role: .tile, text: a.name,
                                   secondary: [(full ? appPauseLine(a) : nil) ?? appBelongs(a, owner: owner)],
                                   fact: "app:\(a.ref)", target: "app:\(a.ref)",
                                   tone: full && (pause == .stoppedWith || pause == .paused) ? .muted : .plain,
                                   glyph: pause == .none ? .app : .paused, group: "apps", slug: a.slug, pinned: !full && pin(a) != nil))
        }
        if !apps.isEmpty && !full {
            out.append(SpecElement(id: "apps:all", role: .action, text: "All Apps · \(apps.count)", secondary: pausedAppsLine(apps).map { [$0] } ?? [],
                                   fact: "apps:all", target: "all:apps", glyph: .app, group: "apps"))
        }

        // Automations: one grid, worst first.
        out.append(SpecElement(id: "section:automations", ui: "home.automations", role: .section, text: "Automations"))
        // Pinned first, then failing, then waiting on something that fails, then the most
        // recently active, then paused.
        let order: [AutoHealth: Int] = [.failing: 0, .waiting: 1, .unknown: 2, .ok: 2, .notLive: 2, .paused: 3]
        let ordered = automations.sorted { a, b in
            let pa = pin(a), pb = pin(b)
            if (pa != nil) != (pb != nil) { return pa != nil }
            if let pa, let pb, pa != pb { return pa < pb }
            let ha = order[autoHealth(a)] ?? 2, hb = order[autoHealth(b)] ?? 2
            if ha != hb { return ha < hb }
            let ta = activeAt(a) ?? .distantPast, tb = activeAt(b) ?? .distantPast
            if ta != tb { return ta > tb }
            return a.name.localizedCompare(b.name) == .orderedAscending
        }
        let sorted = full ? ordered : Array(ordered.prefix(automationsLimit))
        if sorted.isEmpty {
            out.append(SpecElement(id: "automations:none", role: .meta,
                                   text: empty ? "Nothing runs here yet. Tell Bench what you want, or ask it to find what already runs."
                                               : "Nothing is live yet.", group: "automations"))
        }
        for u in sorted { out.append(autoRow(u, now: s.now)) }
        if !automations.isEmpty && !full {
            out.append(SpecElement(id: "autos:all", role: .action, text: "All automations · \(automations.count)", fact: "autos:all",
                                   target: "all:automations", group: "automations"))
        }

        // Not live yet: one quiet line that opens them in Automations.
        if !notLive.isEmpty {
            out.append(SpecElement(id: "notlive:line", role: .action, text: "\(notLive.count) not live yet", fact: "notlive", place: .deeper,
                                   target: "all:automations?state=notlive", tone: .muted, glyph: .notLive, group: "notlive"))
        }

        // Code and knowledge.
        out.append(SpecElement(id: "section:code", role: .section, text: "Code and knowledge", place: .deeper))
        if s.projects.isEmpty && knowledge.isEmpty {
            out.append(SpecElement(id: "code:none", role: .meta, text: "No code or knowledge yet.", place: .deeper, group: "code"))
        }
        // Only the code doing something, busiest first; the rest is one tap away in All code.
        // At most HomeCode.limit cards in all: the pinned code, the busy code, then the knowledge.
        let pinnedCode = s.projects.filter { pinOrder["project:\($0.id)"] != nil }.sorted { pinOrder["project:\($0.id)"]! < pinOrder["project:\($1.id)"]! }
        let shownCode = Array((pinnedCode + HomeCode.busy(s.projects.filter { pinOrder["project:\($0.id)"] == nil }, now: s.now)).prefix(HomeCode.limit))
        for p in shownCode {
            out.append(SpecElement(id: "project:\(p.id)", role: .row, text: p.name, secondary: HomeCode.runs(p.runs).map { [$0] } ?? [],
                                   fact: "code:\(p.id)", place: .deeper, target: "project:\(p.id)", glyph: .code, group: "code",
                                   badge: HomeCode.activity(p, now: s.now)))
        }
        for k in knowledge.prefix(max(0, HomeCode.limit - shownCode.count)) {
            // The same words as the phone (knowledgeLine): the one user by name, else how many.
            let usedBy = live.filter { u in u.ref != k.ref && u.links?.uses.contains { $0.found && ($0.id == k.id || $0.slug == k.slug) } == true }
            let users = usedBy.count
            out.append(SpecElement(id: "knowledge:\(k.ref)", role: .row, text: k.name, secondary: k.purpose.isEmpty ? [] : [k.purpose],
                                   fact: "knowledge:\(k.ref)", place: .deeper, target: "unit:\(k.ref)", glyph: .knowledge, group: "code",
                                   badge: users == 0 ? "Not used yet" : users == 1 ? "Used by \(usedBy[0].name)" : "Used by \(users) of your automations"))
        }
        if !s.projects.isEmpty {
            out.append(SpecElement(id: "code:all", role: .row, text: HomeCode.allLabel(s.projects.count), fact: "code:all", place: .deeper,
                                   target: "projects", glyph: .code, group: "code"))
        }
        return ScreenSpec(screen: "home", elements: out)
    }

    /// When an automation last did something: its pulse's time.
    static func activeAt(_ u: LabUnit) -> Date? { LabDate.parse(u.pulse?.at) ?? LabDate.parse(u.pulse?.since) }

    /// An automation's card or row: its name, purpose, pulse and area (Home and Automations).
    static func autoRow(_ u: LabUnit, now: Date) -> SpecElement {
        let h = autoHealth(u)
        let pulse: String
        switch h {
        case .paused: pulse = u.paused?.reason.isEmpty == false ? "Paused: \(trimDot(u.paused!.reason))" : "Paused"
        case .waiting: pulse = waitingWords(u)
        default:
            // A waiting automation with a fault of its own says that fault, as the phone does.
            let own = u.isWaiting ? u.parts.first(where: \.isStopped).map { "\(jobTitle($0)) stopped" } : nil
            pulse = own ?? pulseWords(u.pulse, now: now) ?? (h == .failing ? "Failing" : "Not checked yet")
        }
        return SpecElement(id: "auto:\(u.ref)", role: .row, text: u.name,
                           secondary: u.purpose.isEmpty ? [] : [u.purpose],
                           fact: "pulse:\(u.ref)", target: "unit:\(u.ref)",
                           tone: h == .failing ? .bad : h == .waiting ? .warn : h == .paused ? .muted : .plain,
                           glyph: glyph(h), trailing: u.area.isEmpty ? nil : u.area, group: "automations", badge: pulse)
    }

    /// A not-live automation's card (Automations, under Not live yet).
    static func draftRow(_ u: LabUnit) -> SpecElement {
        SpecElement(id: "draft:\(u.ref)", role: .row, text: u.name, secondary: u.purpose.isEmpty ? [] : [u.purpose],
                    fact: "notlive:\(u.ref)", place: .deeper, target: "unit:\(u.ref)", tone: .muted, glyph: .notLive,
                    trailing: u.area.isEmpty ? nil : u.area, group: "notlive", badge: draftLine(u))
    }

    static func glyph(_ h: AutoHealth) -> SpecGlyph {
        switch h {
        case .failing: .failing
        case .waiting: .linked
        case .ok: .ok
        case .unknown: .unknown
        case .paused: .paused
        case .notLive: .notLive
        }
    }

    /// A Not-live-yet card's footer: its pulse when it has one, else what it lacks.
    static func draftLine(_ u: LabUnit) -> String {
        if u.parts.isEmpty { return "Nothing runs yet" }
        if u.promises.isEmpty { return "No check yet" }
        return "Waiting for your approval"
    }

    static func gateHeadline(_ a: LabApproval, unitName: String) -> String {
        let action = a.action.replacingOccurrences(of: "_", with: " ")
        let who = unitName.isEmpty ? "Bench" : unitName
        let what = a.part.isEmpty ? "" : " a job"
        return "\(who) asks to \(action)\(what)"
    }
}

// MARK: - Automations, the full view (Design-brief.md, "One rule for every section")

/// The state filter of Automations.
enum AutoFilter: String, CaseIterable {
    case any, failing, waiting, passing, paused, notLive = "notlive"
    var label: String {
        switch self {
        case .any: "Any state"
        case .failing: "Failing"
        case .waiting: "Waiting"
        case .passing: "Passing"
        case .paused: "Paused"
        case .notLive: "Not live yet"
        }
    }
    func holds(_ u: LabUnit) -> Bool {
        if u.isDraft { return self == .any || self == .notLive }
        switch self {
        case .any: return true
        case .failing: return autoHealth(u) == .failing
        case .waiting: return autoHealth(u) == .waiting
        case .passing: return autoHealth(u) == .ok
        case .paused: return autoHealth(u) == .paused
        case .notLive: return false
        }
    }
}

/// Every automation, live and not, grouped by area, with chips for the area and the state.
enum AutomationsSpec {
    static let allAreas = "All areas"

    static func of(units: [LabUnit], area: String?, state: AutoFilter, now: Date) -> ScreenSpec {
        let all = units.filter { !$0.isArchived && $0.kind == "system" }
        var out: [SpecElement] = [SpecElement(id: "title", role: .header, text: "Automations", fact: "title")]
        let areas = Array(Set(all.map { $0.area.isEmpty ? "Other" : $0.area })).sorted()
        out.append(SpecElement(id: "chip:area:all", role: .menuItem, text: allAreas, target: "area:", tone: area == nil ? .accent : .plain, group: "chips:area"))
        for a in areas {
            out.append(SpecElement(id: "chip:area:\(a)", role: .menuItem, text: a, target: "area:\(a)", tone: area == a ? .accent : .plain, group: "chips:area"))
        }
        for f in AutoFilter.allCases {
            out.append(SpecElement(id: "chip:state:\(f.rawValue)", role: .menuItem, text: f.label, target: "state:\(f.rawValue)",
                                   tone: state == f ? .accent : .plain, group: "chips:state"))
        }
        let shown = all.filter { u in (area == nil || (u.area.isEmpty ? "Other" : u.area) == area) && state.holds(u) }
        if shown.isEmpty {
            out.append(SpecElement(id: "none", role: .meta, text: "Nothing matches these filters.", fact: "none", group: "list"))
        }
        for a in areas {
            let here = shown.filter { ($0.area.isEmpty ? "Other" : $0.area) == a }
            guard !here.isEmpty else { continue }
            out.append(SpecElement(id: "area:\(a)", role: .section, text: a, group: "list"))
            let live = here.filter { !$0.isDraft }.sorted { $0.name.localizedCompare($1.name) == .orderedAscending }
            let drafts = here.filter(\.isDraft).sorted { $0.name.localizedCompare($1.name) == .orderedAscending }
            // The area is the heading: the cards under it do not say it again (R3).
            for u in live { var e = HomeSpec.autoRow(u, now: now); e.group = "area:\(a)"; e.trailing = nil; out.append(e) }
            for u in drafts { var e = HomeSpec.draftRow(u); e.group = "area:\(a)"; e.trailing = nil; out.append(e) }
        }
        return ScreenSpec(screen: "automations", elements: out)
    }
}

func lowerFirst(_ s: String) -> String { s.isEmpty ? s : s.prefix(1).lowercased() + s.dropFirst() }
func trimDot(_ s: String) -> String {
    let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
    return t.hasSuffix(".") ? String(t.dropLast()) : t
}

// MARK: - A System

/// Something a System uses, for "It uses".
struct SystemUse: Hashable {
    var ref: String
    var slug: String? = nil
    var name: String
    var line: String
    var app: Bool
}

struct SystemInput {
    var unit: LabUnit
    var events: [LabEvent] = []
    var sessions: [Session] = []
    var approvals: [Approval] = []
    var notes: LabRunbook?
    var budget: LabBudget?
    /// The App it owns, for "Open <App>".
    var app: LabUnit?
    var uses: [SystemUse] = []
    var projectName: String?
    var choice: StartChoice
    var now: Date
}

enum SystemSpec {
    static func of(_ s: SystemInput) -> ScreenSpec {
        let u = s.unit
        let h = autoHealth(u)
        let problem = problemOf(u, now: s.now)
        let states = s.sessions.map { ($0, conversationState($0, approvals: s.approvals)) }
        let open = states.filter { $0.1.isOpen }.sorted { ($0.0.updated_at ?? "") > ($1.0.updated_at ?? "") }.first
        var out: [SpecElement] = []

        out.append(SpecElement(id: "back", ui: "system.back", role: .back, text: "Back", target: "action:back"))

        // The header: the state line, the name, the purpose; Open <App>, the primary, "…".
        let state: (String, SpecTone, SpecGlyph)
        switch h {
        case .failing: state = (problem?.stateLine ?? "Failing", .bad, .failing)
        case .waiting: state = (waitingWords(u), .warn, .linked)
        case .paused:
            let when = whenWords(u.paused?.at, now: s.now)
            state = (when.isEmpty ? "Paused" : "Paused since \(when)", .muted, .paused)
        case .notLive: state = ("Not live yet", .muted, .notLive)
        case .ok: state = (u.promises.isEmpty ? "Running" : "All checks passing", .good, .ok)
        case .unknown: state = (u.promises.isEmpty ? "No checks yet" : "Not checked yet", .muted, .unknown)
        }
        out.append(SpecElement(id: "state", ui: "system.state", role: .stateLine, text: state.0, fact: "state-line", tone: state.1, glyph: state.2))
        out.append(SpecElement(id: "name", role: .name, text: u.name, fact: "name"))
        if !u.purpose.isEmpty { out.append(SpecElement(id: "purpose", role: .purpose, text: u.purpose, fact: "purpose")) }
        if let app = s.app {
            out.append(SpecElement(id: "open-app", role: .action, text: "Open \(app.name)", target: "app:\(app.ref)", glyph: .app, slug: app.slug))
        }
        if h == .paused {
            out.append(SpecElement(id: "primary", ui: "system.primary", role: .primaryAction, text: "Resume", target: "action:resume"))
        } else if open == nil {
            if h == .notLive {
                out.append(SpecElement(id: "primary", ui: "system.primary", role: .primaryAction, text: "Set it up", target: "action:setup"))
            }
            // A live System: the composer set to it is the action; its Start is the primary.
        }
        let startIsPrimary = h != .paused && open == nil && h != .notLive
        out.append(SpecElement(id: "menu", ui: "system.menu", role: .menu, text: "More", target: "action:menu"))
        if u.isArchived {
            out.append(SpecElement(id: "menu:restore", role: .menuItem, text: "Restore", place: .menu, target: "action:restore"))
        } else {
            out.append(u.isPaused
                ? SpecElement(id: "menu:resume", role: .menuItem, text: "Resume", place: .menu, target: "action:resume")
                : SpecElement(id: "menu:pause", role: .menuItem, text: "Pause…", place: .menu, target: "action:pause"))
        }
        out.append(SpecElement(id: "menu:file", role: .menuItem, text: "Show its file", place: .menu, target: "action:file"))
        if !u.isArchived {
            out.append(SpecElement(id: "menu:archive", role: .menuItem, text: "Archive…", place: .menu, target: "action:archive", tone: .bad))
        }

        // The open conversation, first.
        if let (c, st) = open {
            out.append(SpecElement(id: "conversation:\(c.id)", ui: "system.conversation", role: .strip, text: conversationTitle(c),
                                   secondary: lastWords(c).map { [$0] } ?? [], fact: "conversation:\(c.id)", target: "session:\(c.id)",
                                   tone: .accent, glyph: st == .waiting ? .waiting : .running, trailing: st.label))
            out.append(SpecElement(id: "conversation-open", ui: h == .paused ? nil : "system.primary", role: h == .paused ? .action : .primaryAction, text: "Open",
                                   target: "session:\(c.id)", group: "conversation"))
        }

        // The composer, set to it, and three suggestions.
        let placeholder: String
        if h == .notLive { placeholder = "Tell Bench how \(u.name) should work" }
        else if open != nil { placeholder = "Start another conversation with \(u.name)" }
        else { placeholder = "Ask \(u.name)…" }
        out.append(SpecElement(id: "composer", ui: "system.composer", role: .composer, text: placeholder, fact: "composer"))
        out.append(SpecElement(id: "start", ui: startIsPrimary ? "system.primary" : nil, role: startIsPrimary ? .primaryAction : .action,
                               text: "Start", target: "action:start", trailing: "⌘↵"))
        if let line = s.choice.blocked ?? s.choice.note {
            // Not at rest: the chip says it; the line shows once the person writes or presses Start.
            out.append(SpecElement(id: "model-line", role: .notice, text: line, fact: "model-line", place: .deeper, tone: s.choice.blocked == nil ? .muted : .bad))
        }
        var ideas: [String]
        switch h {
        case .failing: ideas = [problem?.question ?? "What is wrong, and what should we do?", "How did it do this week?", "Change a rule"]
        case .waiting: ideas = [waitingQuestion(u), "How did it do this week?", "Change a rule"]
        case .paused: ideas = ["What should happen before it resumes?", "How did it do this week?", "Change a rule"]
        case .notLive: ideas = ["Set it up from its notes", "What would it need to run?", "Archive the idea"]
        default: ideas = ["How did it do this week?", "What happened today?", "Change a rule"]
        }
        for (i, t) in ideas.enumerated() { out.append(SpecElement(id: "suggestion:\(i)", role: .suggestion, text: t, target: "fill")) }

        // Main column.
        if h == .paused {
            let reason = trimDot(u.paused?.reason ?? "")
            out.append(SpecElement(id: "pause-card", role: .card,
                                   text: reason.isEmpty ? "You paused it without a reason." : "\u{201C}\(reason).\u{201D}",
                                   secondary: [pauseLine(u)], fact: "pause-reason", group: "main"))
        } else if h == .failing, let cause = problem?.cause {
            out.append(SpecElement(id: "cause", role: .card, text: cause, fact: "cause", tone: .bad, group: "main"))
        } else if h == .waiting {
            // The fix is over there: the cause names it and links to its page.
            let first = u.waitingOn.first
            out.append(SpecElement(id: "cause", role: .card, text: waitingCause(u), fact: "cause",
                                   target: (first?.ref.isEmpty == false) ? "unit:\(first!.ref)" : nil, tone: .warn, glyph: .linked, group: "main"))
        }
        if h == .notLive {
            out.append(SpecElement(id: "steps", role: .section, text: "To go live, it needs", group: "main"))
            let steps = [("Something to run", "A job: a script, a schedule or an agent run", !u.parts.isEmpty),
                         ("A check that it works", "So Bench can tell you when it stops", !u.promises.isEmpty),
                         ("Your approval", "Bench asks before anything goes live", false)]
            for (i, st) in steps.enumerated() {
                out.append(SpecElement(id: "step:\(i)", role: .step, text: st.0, secondary: [st.1], fact: "step:\(i)",
                                       tone: st.2 ? .good : .plain, glyph: st.2 ? .ok : nil, trailing: "\(i + 1)", group: "steps"))
            }
            out.append(SpecElement(id: "steps-note", role: .meta,
                                   text: "\u{201C}Set it up\u{201D} opens a conversation with Bench. Bench writes the job and the check from what you tell it, then asks you before anything goes live.",
                                   fact: "steps-note", group: "steps"))
        }

        if !(h == .notLive && u.promises.isEmpty) {
            out.append(SpecElement(id: "section:checks", ui: "system.health", role: .section, text: "Checks", place: .firstScreen, group: "main"))
            if u.promises.isEmpty {
                out.append(SpecElement(id: "checks:none", role: .meta, text: "No checks yet. Ask \(u.name) to add one, so Bench can tell you when it stops.", group: "checks"))
            }
            let paused = u.isPaused
            for p in u.promises.sorted(by: { (checkFailing($0) ? 0 : 1) < (checkFailing($1) ? 0 : 1) }) {
                let failing = checkFailing(p) && !paused
                var sub: [String] = []
                var trailing: String? = checkStatus(p, paused: paused, now: s.now)
                if failing {
                    // The evidence lives here, once; the state line already says since when.
                    if let words = pulseWords(u.pulse, now: s.now), u.pulse?.promise == nil || u.pulse?.promise == p.says { sub = [words] }
                    trailing = sub.isEmpty ? trailing : nil
                }
                out.append(SpecElement(id: "check:\(p.name)", role: .row, text: p.says.isEmpty ? "A check" : p.says, secondary: sub,
                                       fact: "check:\(p.name)", place: .deeper, tone: failing ? .bad : .plain,
                                       glyph: paused ? .paused : failing ? .failing : p.state?.state == "kept" ? .ok : .unknown,
                                       trailing: trailing, group: "checks"))
            }
        }

        if !u.parts.isEmpty || h != .notLive {
            let observed = !u.parts.isEmpty && u.parts.allSatisfy(runsOutside)
            out.append(SpecElement(id: "section:jobs", role: .section, text: "Jobs",
                                   secondary: observed ? ["Run outside Bench. Bench watches them and tells you when one stops."] : [],
                                   place: .deeper, group: "main"))
            if u.parts.isEmpty {
                out.append(SpecElement(id: "jobs:none", role: .meta, text: "No jobs yet.", place: .deeper, group: "jobs"))
            }
            for p in u.parts {
                let (tone, glyph) = partLooks(p)
                // A failed one-off opens a popover with how its run ended; the output is never in the row.
                out.append(SpecElement(id: "job:\(p.name)", role: .row, text: jobTitle(p),
                                       secondary: [partRhythm(p) + (runsOutside(p) && !observed ? ". Runs outside Bench" : "")],
                                       fact: "job:\(p.name)", place: .deeper, target: jobTail(p) == nil ? nil : "job:\(p.name)", tone: tone,
                                       glyph: glyph, trailing: partStatus(p, now: s.now), group: "jobs", badge: p.spends == nil ? nil : "Spends money"))
            }
        }

        out.append(SpecElement(id: "section:history", role: .section, text: "History", place: .deeper, group: "main"))
        if s.events.isEmpty {
            out.append(SpecElement(id: "history:none", role: .meta, text: "Nothing has happened yet.", place: .deeper, group: "history"))
        }
        var lastDay = ""
        for e in s.events.prefix(12) {
            let day = dayLabel(e.at, now: s.now)
            if day != lastDay {
                lastDay = day
                out.append(SpecElement(id: "day:\(e.id)", role: .meta, text: day, place: .deeper, group: "history"))
            }
            let who: SpecGlyph = e.actorKind == "person" ? .person : e.actorKind == "agent" ? .agent : .bench
            out.append(SpecElement(id: "event:\(e.id)", role: .row, text: eventWords(e, unit: u), secondary: eventDetail(e).map { [$0] } ?? [],
                                   fact: "event:\(e.id)", place: .deeper,
                                   target: e.actorKind == "agent" && !e.actorId.isEmpty ? "session:\(e.actorId)" : nil,
                                   tone: ["broken", "stopped", "failed", "crashed"].contains(where: { e.kind.hasSuffix($0) }) ? .bad : e.kind == "unit.degraded" ? .warn : .plain,
                                   glyph: who, trailing: clock(e.at), group: "history"))
        }

        // Side column.
        out.append(SpecElement(id: "section:conversations", role: .section, text: "Conversations", place: .deeper, target: "conversations", group: "side"))
        let listed = states.filter { $0.1 != .closed && $0.0.id != open?.0.id }.sorted { ($0.0.updated_at ?? "") > ($1.0.updated_at ?? "") }
        let closed = states.filter { $0.1 == .closed }.count
        if listed.isEmpty && closed == 0 && open == nil {
            out.append(SpecElement(id: "conversations:none", role: .meta, text: h == .notLive ? "None yet." : "None yet. What you ask \(u.name) is saved here.", place: .deeper, group: "conversations"))
        }
        for (c, st) in listed.prefix(4) {
            out.append(SpecElement(id: "conv:\(c.id)", role: .row, text: conversationTitle(c),
                                   secondary: [[st.label, shortWhen(c.updated_at, now: s.now)].filter { !$0.isEmpty }.joined(separator: " · ")],
                                   fact: "conversation:\(c.id)", place: .deeper, target: "session:\(c.id)",
                                   glyph: st == .waiting ? .waiting : st == .running ? .running : .done, group: "conversations"))
        }
        if closed > 0 {
            out.append(SpecElement(id: "conversations:closed", role: .meta, text: closed == 1 ? "1 closed" : "\(closed) closed",
                                   fact: "closed-count", place: .deeper, target: "conversations", tone: .muted, group: "conversations"))
        }

        out.append(SpecElement(id: "section:notes", role: .section, text: "Notes", place: .deeper, target: "action:notes", group: "side"))
        if let n = s.notes, n.found, !n.text.isEmpty {
            let (title, excerpt) = noteGist(n.text)
            out.append(SpecElement(id: "notes", role: .card, text: title ?? "Its notes", secondary: excerpt.map { [$0] } ?? [], fact: "notes", place: .deeper, trailing: LabDate.parse(n.modifiedAt).map { _ in "Written \(whenWords(n.modifiedAt, now: s.now))" }, group: "notes"))
        } else {
            out.append(SpecElement(id: "notes:none", role: .meta, text: "No notes yet. \(u.name) writes them the first time it fixes something.", place: .deeper, group: "notes"))
        }

        out.append(SpecElement(id: "section:cost", role: .section, text: "Cost", place: .deeper, group: "side"))
        let b = s.budget ?? LabBudget()
        out.append(SpecElement(id: "cost:today", role: .figure, text: money(b.today.cost), secondary: ["Today"], fact: "cost-today", place: .deeper, group: "cost"))
        out.append(SpecElement(id: "cost:week", role: .figure, text: money(b.week.cost), secondary: ["This week"], fact: "cost-week", place: .deeper, group: "cost"))
        out.append(SpecElement(id: "cost:limit", role: .figure, text: b.moneyPerDay.map { money($0) + " a day" } ?? "None", secondary: ["Limit"], fact: "cost-limit", place: .deeper, group: "cost"))

        if !s.uses.isEmpty {
            out.append(SpecElement(id: "section:uses", role: .section, text: "It uses", place: .deeper, group: "side"))
            for x in s.uses {
                out.append(SpecElement(id: "uses:\(x.ref)", role: .row, text: x.name, secondary: x.line.isEmpty ? [] : [x.line], fact: "uses:\(x.ref)",
                                       place: .deeper, target: x.app ? "app:\(x.ref)" : "unit:\(x.ref)", glyph: x.app ? .app : .knowledge, group: "uses", slug: x.slug))
            }
        }

        out.append(SpecElement(id: "section:about", role: .section, text: "About", place: .deeper, group: "side"))
        var about: [(String, String, String)] = []
        if !u.area.isEmpty { about.append(("area", "Area", u.area)) }
        if let p = s.projectName, !p.isEmpty { about.append(("code", "Code", u.root.isEmpty ? p : "\(p), in the \(u.root) folder")) }
        if h == .notLive, !u.createdAt.isEmpty { about.append(("created", "Created", whenWords(u.createdAt, now: s.now))) }
        if h != .notLive {
            about.append(("restarts", "Restarts", policyWords(u, "restart")))
            about.append(("changes", "Changes", policyWords(u, "manifest_change")))
        }
        for a in about {
            out.append(SpecElement(id: "about:\(a.0)", role: .row, text: a.2, fact: "about-\(a.0)", place: .deeper, trailing: a.1, group: "about"))
        }
        if !u.isArchived {
            out.append(u.isPaused
                ? SpecElement(id: "about:resume", role: .action, text: "Resume", place: .deeper, target: "action:resume", group: "about-actions")
                : SpecElement(id: "about:pause", role: .action, text: "Pause…", place: .deeper, target: "action:pause", group: "about-actions"))
        }
        out.append(SpecElement(id: "about:file", role: .action, text: "Show its file", place: .deeper, target: "action:file", group: "about-actions"))
        out.append(u.isArchived
            ? SpecElement(id: "about:restore", role: .action, text: "Restore", place: .deeper, target: "action:restore", group: "about-actions")
            : SpecElement(id: "about:archive", role: .action, text: "Archive…", place: .deeper, target: "action:archive", tone: .bad, group: "about-actions"))

        return ScreenSpec(screen: "system", elements: out)
    }

    /// The Apps a pause can stop with this System: its `apps:` that are live, not archived and
    /// not paused already. The phone reads them the same way (pausableApps).
    static func pausableApps(_ u: LabUnit, units: [LabUnit]) -> [String] {
        var seen = Set<String>()
        return (u.links?.apps ?? []).filter(\.found).compactMap { l -> String? in
            let a = units.first { x in x.isApp && ((l.id != nil && x.id == l.id) || (l.slug != nil && x.slug == l.slug)) }
            guard let a else { return l.name.flatMap { $0.isEmpty ? nil : $0 } ?? l.slug }
            return a.isArchived || a.isPaused ? nil : a.name
        }.filter { seen.insert($0).inserted }
    }

    /// The pause sheet as data (Design-brief.md, "The pause sheet"): its title, what a pause
    /// does, the reason field, and, when the System has Apps, the person's choice for them
    /// ("Keep open" or "Stop it too") with what the chosen one does. The phone's sheet says the
    /// same words (pauseSheetSpec).
    static func pauseSheet(_ u: LabUnit, apps: [String], stop: Bool) -> ScreenSpec {
        var out: [SpecElement] = []
        out.append(SpecElement(id: "title", role: .name, text: "Pause \(u.name)", fact: "title"))
        out.append(SpecElement(id: "effect", role: .purpose, text: pauseLine(u), fact: "effect"))
        out.append(SpecElement(id: "reason", role: .composer, text: "Why, for its history (you can leave it empty)", fact: "reason"))
        if !apps.isEmpty {
            let one = apps.count == 1
            out.append(SpecElement(id: "apps-label", role: .section, text: one ? "Its App" : "Its Apps", group: "apps"))
            out.append(SpecElement(id: "apps-names", role: .meta, text: plainList(apps), fact: "apps-names", group: "apps"))
            out.append(SpecElement(id: "apps:keep", role: .action, text: "Keep open", fact: "apps:keep", target: "apps:keep",
                                   tone: stop ? .plain : .accent, group: "apps"))
            out.append(SpecElement(id: "apps:stop", role: .action, text: one ? "Stop it too" : "Stop them too", fact: "apps:stop", target: "apps:stop",
                                   tone: stop ? .accent : .plain, group: "apps"))
            out.append(SpecElement(id: "apps-effect", role: .notice, text: pauseAppsEffect(apps, system: u.name, stop: stop), fact: "apps-effect",
                                   tone: .muted, group: "apps"))
        }
        out.append(SpecElement(id: "pause", role: .primaryAction, text: "Pause", target: "action:pause"))
        out.append(SpecElement(id: "cancel", role: .action, text: "Cancel", target: "action:cancel"))
        return ScreenSpec(screen: "pause", elements: out)
    }

    /// "Meme dashboard stays open and says Meme hunter is paused." / "… stops too, and starts again when you resume Meme hunter."
    static func pauseAppsEffect(_ apps: [String], system: String, stop: Bool) -> String {
        let one = apps.count == 1
        let names = plainList(apps)
        return stop ? "\(names) \(one ? "stops" : "stop") too, and \(one ? "starts" : "start") again when you resume \(system)."
                    : "\(names) \(one ? "stays open and says" : "stay open and say") \(system) is paused."
    }

    /// What a pause does to it, in one line.
    static func pauseLine(_ u: LabUnit) -> String {
        // The phone says the same (pauseWords).
        let outside = u.parts.filter(runsOutside).count
        if u.parts.isEmpty { return "Bench does not check it until you resume it." }
        if outside == u.parts.count { return "Bench does not check it while it is paused. Its jobs keep running outside Bench." }
        if outside == 0 { return "Bench holds its jobs and does not check it until you resume it." }
        return "Bench holds the jobs it runs and does not check it until you resume it. The jobs that run outside Bench keep running."
    }

    /// The notes' title and an excerpt: the first clean prose paragraph from the start of the
    /// document, its lines joined, cut only at a sentence end (two sentences, about 220
    /// characters). Headings, tables, code, lists and lines of figures are skipped; a sentence
    /// with a raw value ends the excerpt. Nil when nothing clean remains.
    static func noteGist(_ text: String) -> (String?, String?) {
        var title: String?
        var paragraphs: [[String]] = []
        var current: [String] = []
        var fenced = false
        func close() { if !current.isEmpty { paragraphs.append(current); current = [] } }
        for raw in text.components(separatedBy: "\n") {
            let l = raw.trimmingCharacters(in: .whitespaces)
            if l.hasPrefix("```") { fenced.toggle(); close(); continue }
            if fenced { continue }
            if l.isEmpty { close(); continue }
            if l.hasPrefix("#") {
                close()
                if title == nil { title = l.trimmingCharacters(in: CharacterSet(charactersIn: "# ")) }
                continue
            }
            if l.hasPrefix("|") || l.hasPrefix("-") || l.hasPrefix("*") || l.hasPrefix("+") || l.hasPrefix(">")
                || l.range(of: "^\\d+[.)] ", options: .regularExpression) != nil {
                close(); continue
            }
            current.append(l)
        }
        close()
        for para in paragraphs {
            let joined = para.joined(separator: " ")
                .replacingOccurrences(of: "**", with: "").replacingOccurrences(of: "__", with: "")
            guard let first = joined.first, first.isUppercase else { continue }
            var taken: [String] = []
            for sentence in sentences(joined) {
                if !clean(sentence) { break }
                if (taken + [sentence]).joined(separator: " ").count > 220 { break }
                taken.append(sentence)
                if taken.count == 2 { break }
            }
            let out = taken.joined(separator: " ")
            if out.count >= 24 { return (title, out) }
        }
        return (title, nil)
    }

    /// Sentences ending in ". ", "! " or "? ", each kept with its end mark.
    static func sentences(_ text: String) -> [String] {
        var out: [String] = []
        var cur = ""
        let chars = Array(text)
        for (i, c) in chars.enumerated() {
            cur.append(c)
            if ".!?".contains(c), i + 1 == chars.count || chars[i + 1] == " " {
                let t = cur.trimmingCharacters(in: .whitespaces)
                if !t.isEmpty { out.append(t) }
                cur = ""
            }
        }
        return out   // an unfinished sentence at the end is dropped, never cut
    }

    /// A sentence fit to show: no code, no raw value, no address, no figures-only line.
    static func clean(_ s: String) -> Bool {
        if s.contains("`") || s.contains("=") || s.contains("@") || s.contains("(") && !s.contains(")") { return false }
        if s.range(of: "0x[0-9a-fA-F]{6,}", options: .regularExpression) != nil { return false }
        if s.range(of: "\\d{4}-\\d{2}-\\d{2}", options: .regularExpression) != nil { return false }
        if s.range(of: ":\\s*\\d", options: .regularExpression) != nil { return false }
        if SpecRules.r2(s) != nil || SpecRules.r1(s) != nil { return false }
        return !SpecRules.runtimeForms.contains { s.contains($0) }
    }

    /// What happened, in words: the event's own summary, else its kind said plainly.
    static func eventWords(_ e: LabEvent, unit: LabUnit) -> String {
        let who = e.actorKind == "person" ? "You" : e.actorKind == "agent" ? "\(unit.name)'s agent" : "Bench"
        switch e.kind {
        case "unit.paused": return "\(who) paused it"
        case "unit.resumed": return "\(who) resumed it"
        case "unit.archived": return "\(who) archived it"
        case "unit.restored": return "\(who) restored it"
        case "unit.indexed", "unit.added": return "Bench started watching it"
        case "promise.broken", "promise.at_risk", "promise.failed": return "A check started failing"
        case "promise.kept", "promise.recovered", "promise.recovering": return "A check is passing again"
        case "part.stopped", "part.down": return "A job stopped"
        case "part.started", "part.up": return "A job started"
        // The newer kinds, in the words the phone uses (HistorySpec.kt).
        case "part.done", "part.failed", "part.skipped", "part.placed", "part.moved", "part.takeover_undone",
             "unit.degraded", "unit.recovered", "unit.spent", "unit.spend_denied", "unit.created",
             "operator.woke", "operator.skipped", "operator.noted", "operator.acted", "operator.unrecorded", "events.summary":
            return newEventWords(e, unit: unit)
        default:
            // The server's own summary, unless it speaks Bench's words (R1) or the API's (R2).
            let said = trimDot(e.summary)
            if !said.isEmpty && SpecRules.r1(said) == nil && SpecRules.r2(said) == nil { return said }
            if e.kind.hasPrefix("promise.") { return "A check changed" }
            if e.kind.hasPrefix("part.") { return "A job changed" }
            return "Something changed"
        }
    }

    /// The kinds of event agents, one-offs, waiting and daily summaries brought. The phone says
    /// each the same way (HistorySpec.kt, eventWords), so a fact reads alike on both (R14).
    static func newEventWords(_ e: LabEvent, unit: LabUnit) -> String {
        let part = unit.parts.first { $0.name == e.part }
        let job = part.map(jobTitle) ?? (e.part.isEmpty ? "A job" : jobTitle(LabPart(name: e.part)))
        let low = lowerFirst(job == "A job" ? "a job" : job)
        let reason = plainOrEmpty(e.data?["reason"]?.string)
        let money = e.data?["amount"]?.number.map { $0 < 0.005 ? "$0" : String(format: "$%.2f", $0) } ?? ""
        func names(_ k: String) -> [String] {
            (e.data?[k]?.array ?? []).compactMap { v in v.string ?? v["name"]?.string ?? v["slug"]?.string }.filter { !$0.isEmpty }
        }
        switch e.kind {
        case "part.done": return part?.isAgent == true || e.actorKind == "schedule" ? "\(job) ran and ended well" : "\(job) finished"
        case "part.failed":
            if let code = e.data?["exit_code"]?.int { return "\(job) failed (exit \(code))" }
            if part?.isAgent == true || part?.isOneOff == true || e.actorKind == "schedule" { return "\(job) failed" }
            return "\(job) could not start"
        case "part.skipped": return reason.isEmpty ? "\(job) did not run" : "\(job) did not run: \(reasonTail(reason))"
        case "part.placed": return "Bench chose a machine for \(low)"
        case "part.moved": return "Bench moved \(low) to another machine"
        case "part.takeover_undone": return "Bench gave \(low) back to how it ran before"
        case "unit.degraded":
            let n = names("waiting_on")
            return n.isEmpty ? "Started waiting on something it uses" : "Waiting on \(plainList(n)), which \(n.count == 1 ? "is" : "are") failing"
        case "unit.recovered":
            let n = names("waited_on")
            return n.isEmpty ? "No longer waiting" : "No longer waiting on \(plainList(n))"
        case "unit.spent": return money.isEmpty ? "Spent money" : "Spent \(money)"
        case "unit.spend_denied": return money.isEmpty ? "Bench refused a spend over its limit" : "Bench refused to spend \(money): over its limit"
        case "unit.created": return "Created"
        case "operator.woke": return "Its manager started looking into it"
        case "operator.skipped": return reason.isEmpty ? "Its manager did not start" : "Its manager did not start: \(reasonTail(reason))"
        case "operator.noted": return "Its manager wrote in its notes"
        case "operator.acted": return "Its manager took an action"
        case "operator.unrecorded": return "Its manager ended without writing down what it did"
        case "events.summary": return summaryWords(e)
        default: return "Something changed"
        }
    }

    /// A day folded into one line after 180 days: "Quiet day: 12 events", "Day with 2 problems: 40 events".
    static func summaryWords(_ e: LabEvent) -> String {
        let trouble: Set<String> = ["promise.broken", "promise.at_risk", "part.crashed", "part.failed", "unit.takeover_failed", "unit.degraded", "unit.spend_denied"]
        var counts: [String: Int] = [:]
        if case .object(let o)? = e.data?["counts"] { for (k, v) in o { counts[k] = v.int ?? 0 } }
        let total = e.data?["total"]?.int ?? counts.values.reduce(0, +)
        let bad = counts.filter { trouble.contains($0.key) }.values.reduce(0, +)
        let events = "\(total) \(total == 1 ? "event" : "events")"
        return bad == 0 ? "Quiet day: \(events)" : "Day with \(bad) \(bad == 1 ? "problem" : "problems"): \(events)"
    }

    /// Server text a person may read as it is: no Bench term, no path, no command; else "".
    static func plainOrEmpty(_ text: String?) -> String {
        let t = trimDot(text ?? "")
        if t.isEmpty || SpecRules.r1(t) != nil || SpecRules.r2(t) != nil { return "" }
        if SpecRules.runtimeForms.contains(where: { t.contains($0) }) || t.contains("/") || t.contains("=") || t.contains("`") { return "" }
        let low = t.lowercased()
        let words = Set(low.split(whereSeparator: { !$0.isLetter && $0 != "'" }).map { String($0).replacingOccurrences(of: "'s", with: "") })
        if !words.isDisjoint(with: ["unit", "units", "degraded", "operator", "promise", "part", "parts"]) { return "" }
        return t
    }

    static func eventDetail(_ e: LabEvent) -> String? {
        if e.kind.hasPrefix("unit.paused"), let r = e.data?["reason"]?.string, !r.isEmpty { return trimDot(r) }
        if e.kind.hasPrefix("unit.paused"), !e.summary.isEmpty, let colon = e.summary.firstIndex(of: ":") {
            let r = trimDot(String(e.summary[e.summary.index(after: colon)...]))
            return r.isEmpty ? nil : r
        }
        return nil
    }
}

// MARK: - Conversations

struct ConversationsInput {
    var unitName: String
    var sessions: [Session]
    var approvals: [Approval] = []
    var selected: String?
    var query = ""
    var now: Date
}

enum ConversationsSpec {
    static func of(_ s: ConversationsInput) -> ScreenSpec {
        var out: [SpecElement] = []
        out.append(SpecElement(id: "search", ui: "conversations.search", role: .search, text: "Search conversations"))
        out.append(SpecElement(id: "list", ui: "conversations.list", role: .list, text: "Conversations"))
        let q = s.query.trimmingCharacters(in: .whitespaces).lowercased()
        let all = s.sessions
            .filter { q.isEmpty || $0.title.lowercased().contains(q) || ($0.last_said ?? "").lowercased().contains(q) }
            .map { ($0, conversationState($0, approvals: s.approvals)) }
            .sorted { ($0.0.updated_at ?? $0.0.created_at ?? "") > ($1.0.updated_at ?? $1.0.created_at ?? "") }
        if all.isEmpty {
            out.append(SpecElement(id: "list:none", role: .meta,
                                   text: q.isEmpty ? "No conversations yet. Ask \(s.unitName) something from its page." : "No conversation matches.",
                                   group: "list"))
        }
        for g in ["Open", "Done", "Closed"] {
            let rows = all.filter { $0.1.group == g }
            if rows.isEmpty { continue }
            out.append(SpecElement(id: "group:\(g)", role: .section, text: g, group: "list"))
            for (c, st) in rows {
                let when = shortWhen(c.updated_at ?? c.created_at, now: s.now)
                let sub = st == .closed ? (when.isEmpty ? "Closed" : when) : [st.label, when].filter { !$0.isEmpty }.joined(separator: " · ")
                out.append(SpecElement(id: "row:\(c.id)", role: .row, text: conversationTitle(c), secondary: [sub],
                                       fact: "row:\(c.id)", target: "select:\(c.id)", tone: st == .closed ? .muted : .plain,
                                       glyph: glyph(st), group: "list:\(g)"))
                out.append(SpecElement(id: "row:\(c.id):act", role: .action, text: st == .closed ? "Reopen" : "Close",
                                       place: .deeper, target: st == .closed ? "reopen:\(c.id)" : "close:\(c.id)", group: "hover:\(c.id)"))
            }
        }

        // The reading pane.
        let chosen = all.first { $0.0.id == s.selected } ?? all.first
        out.append(SpecElement(id: "pane", ui: "conversations.pane", role: .pane, text: chosen.map { conversationTitle($0.0) } ?? "No conversation open"))
        guard let (c, st) = chosen else {
            out.append(SpecElement(id: "pane:none", role: .meta, text: "Pick a conversation on the left.", group: "pane"))
            return ScreenSpec(screen: "conversations", elements: out)
        }
        let started = whenWords(c.created_at, now: s.now)
        let closedWhen = whenWords(c.archived_at, now: s.now)
        // The model and effort are the composer's, as in any session: not repeated here.
        let meta = st == .closed || started.isEmpty ? [] : ["Started \(started)"]
        out.append(SpecElement(id: "pane:state", role: .stateLine, text: st == .closed && !closedWhen.isEmpty ? "Closed \(closedWhen)" : st.label, secondary: meta,
                               fact: "pane-state", tone: st == .waiting ? .accent : st == .failed ? .bad : .muted, glyph: glyph(st), group: "pane"))
        out.append(SpecElement(id: "pane:title", role: .name, text: conversationTitle(c), fact: "pane-title", group: "pane"))
        let approvals = s.approvals.filter { $0.session_id == c.id }
        if st == .closed {
            out.append(SpecElement(id: "pane:reopen", role: .primaryAction, text: "Reopen", target: "reopen:\(c.id)", group: "pane"))
        } else if approvals.isEmpty {
            out.append(SpecElement(id: "pane:close", role: .primaryAction, text: "Close conversation", target: "close:\(c.id)", group: "pane"))
        } else {
            out.append(SpecElement(id: "pane:close", role: .action, text: "Close conversation", target: "close:\(c.id)", group: "pane"))
        }
        if let ctx = unitContextWords(c.unit_context) {
            out.append(SpecElement(id: "pane:context", role: .meta, text: ctx, fact: "unit-context", place: .deeper, group: "pane"))
        }
        // The conversation is a session, drawn by the session view: a request for the person's
        // yes is the session's own card (ApprovalCard), first one only, in place of the composer.
        if let a = approvals.first {
            out.append(SpecElement(id: "approval:\(a.id)", role: .card, text: ApprovalCard.ask(a),
                                   secondary: (a.reason ?? "").isEmpty ? [] : [a.reason!], fact: "approval:\(a.id)", place: .deeper,
                                   tone: .accent, group: "approvals"))
            out.append(SpecElement(id: "approval:\(a.id):deny", role: .action, text: "Deny", place: .deeper, group: "approval:\(a.id)"))
            out.append(SpecElement(id: "approval:\(a.id):always", role: .action, text: ApprovalCard.always(a), place: .deeper, group: "approval:\(a.id)"))
            out.append(SpecElement(id: "approval:\(a.id):allow", role: .primaryAction, text: "Allow", place: .deeper, group: "approval:\(a.id)"))
        }
        if st == .closed {
            out.append(SpecElement(id: "pane:closed", role: .notice, text: "This conversation is closed. Reopen it to continue, or start a new one from \(s.unitName)'s page.",
                                   fact: "closed-note", group: "pane"))
        } else if approvals.isEmpty {
            // The session's own composer: attach, @ files, / commands, model and effort, Stop while it works.
            out.append(SpecElement(id: "pane:reply", role: .composer, text: "Reply to \(s.unitName)", fact: "reply", group: "pane"))
        }
        return ScreenSpec(screen: "conversations", elements: out)
    }

    static func glyph(_ st: ConversationState) -> SpecGlyph {
        switch st {
        case .running: .running
        case .waiting: .waiting
        case .done: .done
        case .failed: .failing
        case .closed: .closed
        }
    }
}

// MARK: - The rules a spec is held to

enum SpecRules {
    /// R1: Bench's words that never reach the screen (docs/UI-RULES.md, the R1 table).
    static let banned = ["lab", "system", "systems", "unit", "units", "resource", "resources", "promise", "promises", "kept",
                         "broken", "at risk", "part", "parts", "observed", "operator", "draft", "drafts", "project", "projects",
                         "ships", "runbook", "manifest", "inbox"]

    /// Raw server text no spec may show in any state (`.bench/ui-terms.json` r2_runtime.forms;
    /// keep in sync, the spec tests check the repo copy matches when it is present).
    static let runtimeForms = ["CLAUDE_CONFIG_DIR", "/login", "run claude", "~/", ".json", ".log", ".yaml", "changed ",
                               "answered 200", "http://", "https://", "state/", "undefined", "null", "NaN", "Optional("]

    // The patterns are compiled once, and each distinct text is checked once: the exhaustive
    // state walks check the same few hundred texts in thousands of states, and compiling a
    // pattern per term per text made the Mac tests take minutes (2026-12-14).
    private static let r1Patterns: [(String, NSRegularExpression)] = banned.map { term in
        (term, try! NSRegularExpression(pattern: "\\b" + NSRegularExpression.escapedPattern(for: term) + "\\b"))
    }
    private static let r2Patterns: [(NSRegularExpression, String)] = [
        ("[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/", "path"),
        ("\\b[\\w-]+\\.(log|json|yaml|yml|md|py|txt|sh|swift|go)\\b", "file"),
        ("\\b[a-z]+_[a-z_]+\\b", "key"),
        ("\\b\\d+ of \\d+\\b", "raw count"),
        ("\\b[0-9a-f]{12,40}\\b", "id"),
        ("[{}]", "json"),
        ("\\bpid\\b", "pid"),
    ].map { (try! NSRegularExpression(pattern: $0.0), $0.1) }
    private static let memoLock = NSLock()
    private static var r1Memo: [String: String?] = [:]
    private static var r2Memo: [String: String?] = [:]

    private static func found(_ re: NSRegularExpression, in text: String) -> Bool {
        re.firstMatch(in: text, range: NSRange(text.startIndex..., in: text)) != nil
    }

    static func r1(_ text: String) -> String? {
        memoLock.lock(); if let hit = r1Memo[text] { memoLock.unlock(); return hit }; memoLock.unlock()
        let lower = text.lowercased()
        let result = r1Patterns.first { found($0.1, in: lower) }?.0
        memoLock.lock(); if r1Memo.count > 20_000 { r1Memo.removeAll() }; r1Memo[text] = .some(result); memoLock.unlock()
        return result
    }

    /// R2: raw fields: paths, file names, keys, counts "N of M", ids, JSON.
    static func r2(_ text: String) -> String? {
        memoLock.lock(); if let hit = r2Memo[text] { memoLock.unlock(); return hit }; memoLock.unlock()
        let result = r2Patterns.first { found($0.0, in: text) }?.1
        memoLock.lock(); if r2Memo.count > 20_000 { r2Memo.removeAll() }; r2Memo[text] = .some(result); memoLock.unlock()
        return result
    }

    private static let stop: Set<String> = ["the", "a", "an", "it", "its", "is", "are", "was", "of", "to", "in", "on", "and", "for", "with", "at", "by", "you", "your"]

    static func words(_ s: String) -> Set<String> {
        Set(s.lowercased().split { !$0.isLetter && !$0.isNumber }.map(String.init).filter { !stop.contains($0) })
    }

    /// R3: a secondary line that adds nothing to its title: every word it has is the title's.
    static func repeats(title: String, line: String) -> Bool {
        let t = words(title), l = words(line)
        guard !l.isEmpty else { return false }
        return l.isSubset(of: t) || line.lowercased().contains(title.lowercased()) && title.count > 3
    }

    /// Every defect a spec has against R1, R2 and R3, in words a test can print.
    static func defects(_ spec: ScreenSpec, allowData: Set<String> = []) -> [String] {
        var out: [String] = []
        var facts: [String: String] = [:]
        for e in spec.elements {
            for w in e.words where !allowData.contains(w) {
                if let t = r1(w) { out.append("R1 \(spec.screen) \(e.id): '\(t)' in \"\(w)\"") }
                if let t = r2(w) { out.append("R2 \(spec.screen) \(e.id): \(t) in \"\(w)\"") }
                for f in runtimeForms where w.contains(f) { out.append("R2 \(spec.screen) \(e.id): raw '\(f)' in \"\(w)\"") }
            }
            if let f = e.fact {
                if let other = facts[f] { out.append("R3 \(spec.screen): fact \(f) in \(other) and \(e.id)") }
                facts[f] = e.id
            }
            for l in e.secondary where repeats(title: e.text, line: l) {
                out.append("R3 \(spec.screen) \(e.id): \"\(l)\" repeats \"\(e.text)\"")
            }
        }
        out += typeDefects(spec)
        return out
    }

    /// The facts that are a sentence, a state or a value: never set heavier than regular.
    static func plainFact(_ f: String) -> Bool {
        ["state-line", "pane-state", "cause", "pause-reason", "purpose", "model-line", "steps-note", "unit-context",
         "closed-note", "closed-count", "cost-today", "cost-week", "cost-limit", "date"].contains(f)
            || f.hasPrefix("check:") || f.hasPrefix("event:") || f.hasPrefix("about-")
    }

    /// R15: at most one bold element (the page title), and no sentence, state or value set
    /// heavier than regular.
    static func typeDefects(_ spec: ScreenSpec) -> [String] {
        var out: [String] = []
        let bold = spec.elements.filter { $0.type.weight == .title }
        if bold.count > 1 { out.append("R15 \(spec.screen): \(bold.count) bold elements (\(bold.map(\.id).joined(separator: ", ")))") }
        for e in bold where e.type != .title { out.append("R15 \(spec.screen) \(e.id): bold but not the page title") }
        for e in spec.elements {
            let plain: Set<SpecType> = [.sentence, .state, .value, .meta]
            if plain.contains(e.type), e.type.weight != .regular { out.append("R15 \(spec.screen) \(e.id): a \(e.type.rawValue) set heavier than regular") }
            if let f = e.fact, plainFact(f), e.type.weight != .regular {
                out.append("R15 \(spec.screen) \(e.id): \(f) is a sentence, state or value but is \(e.type.rawValue)")
            }
        }
        return out
    }
}
