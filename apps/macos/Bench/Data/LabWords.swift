import Foundation

// The Lab's words (docs/UI-RULES.md R1, R2): what the screen says about a Unit, a check, a
// job or a conversation, built from the API's facts and never showing them raw. Pure
// functions of their inputs and `now`, so the screen specs and their tests can walk them.

// MARK: - Time

enum LabWhen {
    private static func formatter(_ f: String) -> DateFormatter {
        let d = DateFormatter()
        d.locale = Locale(identifier: "en_GB")
        d.dateFormat = f
        return d
    }
    static let dayMonth = formatter("d MMMM")
    static let dayShortMonth = formatter("d MMM")
    static let weekdayDayMonth = formatter("EEEE, d MMMM")
    static let clock = formatter("HH:mm")
}

/// "Sunday, 13 December": Home's date line.
func homeDate(_ now: Date) -> String { LabWhen.weekdayDayMonth.string(from: now) }

/// "Good morning", "Good afternoon", "Good evening".
func greetingWords(_ now: Date) -> String {
    let h = Calendar.current.component(.hour, from: now)
    return h < 12 ? "Good morning" : h < 18 ? "Good afternoon" : "Good evening"
}

/// "today 10:02", "yesterday 18:46", "3 December": when something happened, for "since …"
/// and "Started …".
func whenWords(_ iso: String?, now: Date) -> String {
    guard let t = LabDate.parse(iso) else { return "" }
    let cal = Calendar.current
    let day = cal.startOfDay(for: t), today = cal.startOfDay(for: now)
    if day == today { return "today \(LabWhen.clock.string(from: t))" }
    if let y = cal.date(byAdding: .day, value: -1, to: today), day == y { return "yesterday \(LabWhen.clock.string(from: t))" }
    return LabWhen.dayMonth.string(from: t)
}

/// "today 10:02", "yesterday 01:47", "3 Dec": a list row's time.
func shortWhen(_ iso: String?, now: Date) -> String {
    guard let t = LabDate.parse(iso) else { return "" }
    let cal = Calendar.current
    let day = cal.startOfDay(for: t), today = cal.startOfDay(for: now)
    // Always the day: "today 13:25", "yesterday 01:47", "3 Dec" (the phone says the same).
    if day == today { return "today \(LabWhen.clock.string(from: t))" }
    if let y = cal.date(byAdding: .day, value: -1, to: today), day == y { return "yesterday \(LabWhen.clock.string(from: t))" }
    return LabWhen.dayShortMonth.string(from: t)
}

/// "5 minutes", "3 hours", "13 days": how long since a time.
func spanWords(_ iso: String?, now: Date) -> String {
    guard let t = LabDate.parse(iso) else { return "" }
    let s = max(0, Int(now.timeIntervalSince(t)))
    func n(_ v: Int, _ one: String) -> String { "\(v) \(one)\(v == 1 ? "" : "s")" }
    if s < 60 { return "less than a minute" }
    if s < 3600 { return n(s / 60, "minute") }
    if s < 86400 * 2 { return n(s / 3600, "hour") }
    return n(s / 86400, "day")
}

/// "3m ago", "2h ago", "just now": a pulse's age, short, as the cards show it.
func agoShort(_ iso: String?, now: Date) -> String {
    guard let t = LabDate.parse(iso) else { return "" }
    let s = max(0, Int(now.timeIntervalSince(t)))
    if s < 60 { return "just now" }
    if s < 3600 { return "\(s / 60)m ago" }
    if s < 86400 * 2 { return "\(s / 3600)h ago" }
    return "\(s / 86400) days ago"
}

// MARK: - Health

/// How an automation is doing, as its glyph says it.
enum AutoHealth: String, CaseIterable {
    /// `waiting`: fine itself, but an automation it uses is failing (the server's "degraded").
    case failing, waiting, ok, unknown, paused, notLive

    var label: String {
        switch self {
        case .failing: "Failing"
        case .waiting: "Waiting on something it uses"
        case .ok: "Working"
        case .unknown: "Not checked yet"
        case .paused: "Paused"
        case .notLive: "Not live yet"
        }
    }
}

func autoHealth(_ u: LabUnit) -> AutoHealth {
    if u.isPaused { return .paused }
    if u.isDraft { return .notLive }
    // Waiting on a failing automation it uses, unless it has a fault of its own to show first.
    if u.isWaiting && !u.parts.contains(where: \.isStopped) && !u.problems.contains(where: { $0.level != "warning" }) { return .waiting }
    if u.parts.contains(where: \.isStopped) || u.pulse?.failing == true || u.state == "broken" || u.state == "at_risk" || u.problems.contains(where: { $0.level != "warning" }) { return .failing }
    if u.pulse?.state == "ok" || u.state == "kept" { return .ok }
    return .unknown
}

/// The pulse in words: "Book reconciled 3m ago", "Nothing new for 13 days", "Not running".
func pulseWords(_ p: LabPulse?, now: Date) -> String? {
    guard let p, !p.text.isEmpty else { return nil }
    if p.failing {
        if let at = p.at, LabDate.parse(at) != nil { return "\(p.text) for \(spanWords(at, now: now))" }
        if let since = p.since, LabDate.parse(since) != nil { return "\(p.text) since \(whenWords(since, now: now))" }
        return p.text
    }
    if let at = p.at, LabDate.parse(at) != nil { return "\(p.text) \(agoShort(at, now: now))" }
    return p.text
}

// MARK: - Waiting on something it uses

/// "Vault", "Vault and Feed", "Vault, Feed and Mail".
func plainList(_ names: [String]) -> String {
    switch names.count {
    case 0: return ""
    case 1: return names[0]
    default: return names.dropLast().joined(separator: ", ") + " and " + names.last!
    }
}

private func waitNames(_ u: LabUnit) -> [String] {
    u.waitingOn.map { $0.name.isEmpty ? $0.slug : $0.name }.filter { !$0.isEmpty }
}

/// "Waiting on Vault": the state line and the row's pulse. The phone says the same (Spec.kt).
func waitingWords(_ u: LabUnit) -> String {
    let n = waitNames(u)
    return n.isEmpty ? "Waiting on something it uses" : "Waiting on \(plainList(n))"
}

/// "Vault, which it uses, is failing.": the cause on its page.
func waitingCause(_ u: LabUnit) -> String {
    let n = waitNames(u)
    switch n.count {
    case 0: return "Something it uses is failing."
    case 1: return "\(n[0]), which it uses, is failing."
    default: return "\(plainList(n)), which it uses, are failing."
    }
}

/// The first suggestion on a waiting automation's page.
func waitingQuestion(_ u: LabUnit) -> String {
    let n = plainList(waitNames(u))
    return "What does it do while \(n.isEmpty ? "the other automation" : n) is failing?"
}

// MARK: - A problem, said once

/// What is wrong with a System, in the words each place needs: the Needs-you headline, the
/// System page's state line, the question a suggestion asks, the cause.
struct SystemProblem: Hashable {
    /// "Launch stream is silent"
    var headline: String
    /// "Launch stream silent since yesterday 18:46"
    var stateLine: String
    /// "Why is the launch stream silent?"
    var question: String
    /// "Why is Meme hunter's launch stream silent?"
    var homeQuestion: String
    /// "Find out why the launch stream is silent and fix it."
    var fix: String
    /// The check that fails, in its own sentence.
    var check: String?
    /// "Its stream job has stopped. The job runs outside Bench, so Bench cannot restart it."
    var cause: String?
    /// When it started failing.
    var since: String?
}

private let verbs: Set<String> = ["wrote", "ran", "was", "were", "is", "are", "grew", "opens", "open", "has", "have", "had",
                                  "runs", "writes", "answers", "answered", "logged", "checked", "collected", "priced", "sampled",
                                  "reconciled", "responds", "responded", "returns", "returned", "posted", "updated", "changed", "did"]

/// The thing a check is about: "The launch stream wrote to its log…" → "launch stream".
func checkSubject(_ says: String) -> String? {
    var words = says.split(separator: " ").map(String.init)
    if let f = words.first?.lowercased(), ["the", "a", "an", "its"].contains(f) { words.removeFirst() }
    var subject: [String] = []
    for w in words {
        let bare = w.lowercased().trimmingCharacters(in: .punctuationCharacters)
        if verbs.contains(bare) { break }
        subject.append(w)
        if subject.count > 4 { return nil }
    }
    guard !subject.isEmpty, subject.count < words.count else { return nil }
    return subject.joined(separator: " ").lowercased()
}

private func plural(_ s: String) -> Bool { s.hasSuffix("s") && !s.hasSuffix("ss") }

/// The problem with a System, or nil when nothing fails (or it is paused or not live).
func problemOf(_ u: LabUnit, now: Date) -> SystemProblem? {
    guard autoHealth(u) == .failing else { return nil }
    // A waiting automation's pulse speaks of the one it waits on; its own fault is what to say here.
    let pulse = u.isWaiting ? nil : u.pulse
    let failing = u.promises.first { ["broken", "at_risk"].contains($0.state?.state ?? "") }
    let says = pulse?.promise ?? failing?.says
    // When it went silent (the pulse's `at`), not when Bench first saw it fail (the check's `since`).
    let since: String? = (pulse?.failing == true ? pulse?.at : nil) ?? failing?.state?.since ?? pulse?.since
    let subject = says.flatMap(checkSubject)
    let predicate: String
    switch pulse?.text {
    case "Nothing new": predicate = "silent"
    case "Not running": predicate = "not running"
    case "Not answering": predicate = "not answering"
    default: predicate = "failing"
    }
    let down = u.parts.filter(\.isStopped)
    var cause: String?
    if let d = down.first {
        let name = jobTitle(d).lowercased()
        let outside = d.kind == "observed" || d.kind.isEmpty
        cause = "Its \(name) job has stopped. " + (outside ? "The job runs outside Bench, so Bench cannot restart it." : "Bench can start it again when you say so.")
    }
    let when = whenWords(since, now: now)
    if let subject {
        let cap = subject.prefix(1).uppercased() + subject.dropFirst()
        let be = plural(subject) ? "are" : "is"
        return SystemProblem(
            headline: "\(cap) \(be) \(predicate)",
            stateLine: when.isEmpty ? "\(cap) \(predicate)" : "\(cap) \(predicate) since \(when)",
            question: "Why \(be) the \(subject) \(predicate)?",
            homeQuestion: "Why \(be) \(u.name)'s \(subject) \(predicate)?",
            fix: "Find out why the \(subject) \(be) \(predicate) and fix it.",
            check: says, cause: cause, since: since)
    }
    return SystemProblem(
        headline: "A check is failing",
        stateLine: when.isEmpty ? "A check is failing" : "Failing since \(when)",
        question: "What is wrong, and what should we do?",
        homeQuestion: "What is wrong with \(u.name)?",
        fix: "Find out what is wrong with \(u.name) and fix it.",
        check: says, cause: cause, since: since)
}

// MARK: - Jobs

/// A job's name: its manifest title, else its key capitalised.
func jobTitle(_ p: LabPart) -> String {
    if let t = p.title?.trimmingCharacters(in: .whitespacesAndNewlines), !t.isEmpty { return t }
    let k = p.name.replacingOccurrences(of: "-", with: " ").replacingOccurrences(of: "_", with: " ")
    return k.prefix(1).uppercased() + k.dropFirst()
}

/// "Every 2 minutes", "Every 3 hours", "Daily at 06:07", "Mondays at 06:40", "Always on".
func jobCadence(_ p: LabPart) -> String {
    if let e = p.every?.trimmingCharacters(in: .whitespaces), !e.isEmpty { return everyWords(e) }
    if let c = p.cron?.trimmingCharacters(in: .whitespaces), !c.isEmpty { return cronWords(c) }
    return "Always on"
}

func everyWords(_ e: String) -> String {
    let digits = e.prefix { $0.isNumber }
    guard let n = Int(digits) else { return "Every \(e)" }
    let unit = e.dropFirst(digits.count)
    let name: String
    switch unit {
    case "s": name = "second"
    case "m", "min": name = "minute"
    case "h": name = "hour"
    case "d": name = "day"
    default: return "Every \(e)"
    }
    return n == 1 ? "Every \(name)" : "Every \(n) \(name)s"
}

func cronWords(_ c: String) -> String {
    let f = c.split(separator: " ").map(String.init)
    guard f.count == 5 else { return "On a schedule" }
    let (min, hour, dom, mon, dow) = (f[0], f[1], f[2], f[3], f[4])
    let days = ["0": "Sundays", "1": "Mondays", "2": "Tuesdays", "3": "Wednesdays", "4": "Thursdays", "5": "Fridays", "6": "Saturdays", "7": "Sundays"]
    func two(_ s: String) -> String { s.count == 1 ? "0" + s : s }
    if hour == "*" && dom == "*" && mon == "*" && dow == "*" {
        if min.hasPrefix("*/"), let n = Int(min.dropFirst(2)) { return n == 1 ? "Every minute" : "Every \(n) minutes" }
        if min.contains(",") {
            let k = min.split(separator: ",").count
            return 60 % k == 0 ? "Every \(60 / k) minutes" : "\(k) times an hour"
        }
        return "Every hour"
    }
    if hour.hasPrefix("*/"), let n = Int(hour.dropFirst(2)), dom == "*", mon == "*", dow == "*" { return "Every \(n) hours" }
    if Int(hour) != nil, Int(min) != nil, dom == "*", mon == "*" {
        let at = "\(two(hour)):\(two(min))"
        if dow == "*" { return "Daily at \(at)" }
        if let d = days[dow] { return "\(d) at \(at)" }
    }
    return "On a schedule"
}

/// "Running", "Stopped", or "Not known yet"; a held agent is "Held".
func jobState(_ p: LabPart) -> String {
    switch p.state?.status {
    case "up": "Running"
    case "down": p.isAgent ? "Held" : "Stopped"
    default: "Not known yet"
    }
}

/// What starts an agent's run, as the end of "Runs when …".
func wakeWords(_ w: String) -> String {
    switch w {
    case "promise_broken": "a check fails"
    case "promise_at_risk": "a check is close to failing"
    case "part_crashed": "a job stops"
    case "part_failed": "a job fails"
    case "takeover_failed": "Bench cannot take over a job"
    case "dependency_broken": "something it uses fails"
    default: "something happens"
    }
}

/// How a job runs: "Every 2 minutes", "Always on"; an agent's "Runs every 15 minutes", "Runs
/// daily at 06:00", "Runs when a check fails"; a one-off's "Runs once". The phone says the same.
func partRhythm(_ p: LabPart) -> String {
    if p.isAgent, let w = p.wake, !w.isEmpty { return "Runs when \(wakeWords(w))" }
    if p.isAgent { return "Runs " + lowerFirst(jobCadence(p)) }
    if p.isOneOff { return "Runs once" }
    return jobCadence(p)
}

/// Where a job stands. An agent: "Running now", "Held", "Last ran 3m ago, ended well", "Last
/// ran 3m ago, failed", "Not run yet". A one-off: "Running", "Done", "Failed (exit 3)". Any
/// other job: "Running", "Stopped", "Not seen yet".
func partStatus(_ p: LabPart, now: Date) -> String {
    let st = p.state
    if p.isAgent {
        switch st?.status {
        case "up": return "Running now"
        case "down": return "Held"
        case "idle":
            let ago = agoShort(st?.lastRun, now: now)
            let end = st?.lastResult == "ok" ? ", ended well" : st?.lastResult == "failed" ? ", failed" : ""
            return ago.isEmpty ? "Not run yet" : "Last ran \(ago)\(end)"
        default: return "Not seen yet"
        }
    }
    if p.isOneOff {
        switch st?.status {
        case "up", "running": return "Running"
        case "done": return "Done"
        case "failed": return st?.lastExit.map { "Failed (exit \($0))" } ?? "Failed"
        default: return "Not run yet"
        }
    }
    switch st?.status {
    case "up": return "Running"
    case "down": return "Stopped"
    default: return "Not seen yet"
    }
}

/// A job's state as a glyph and tone: red when it stopped or failed, green while it runs or
/// after it ended well, quiet otherwise.
func partLooks(_ p: LabPart) -> (SpecTone, SpecGlyph) {
    if p.isStopped || p.isFailed { return (.bad, .failing) }
    if p.isHeld { return (.muted, .paused) }
    let s = p.state?.status ?? ""
    if s == "up" || s == "running" { return (.plain, p.isAgent || p.isOneOff ? .running : .ok) }
    if s == "done" || (p.isAgent && p.state?.lastResult == "ok") { return (.plain, .ok) }
    return (.plain, .unknown)
}

/// The end of a failed one-off's output: behind a click, the only place it is shown.
func jobTail(_ p: LabPart) -> String? {
    guard p.isFailed, let t = p.state?.tail?.trimmingCharacters(in: .whitespacesAndNewlines), !t.isEmpty else { return nil }
    return t
}

/// A reason after a colon: its first word lowercased only when it is a plain word, never a name.
func reasonTail(_ r: String) -> String {
    let first = r.split(separator: " ").first.map(String.init) ?? ""
    return ["Its", "It", "The", "A", "An", "No", "There", "This", "That", "Nothing", "Not"].contains(first) ? lowerFirst(r) : r
}

/// Whether a job runs outside Bench (Bench only watches it).
func runsOutside(_ p: LabPart) -> Bool { p.kind == "observed" }

// MARK: - Checks

/// What a check says beside its sentence: "Passing for 16 hours", "Not checked while paused".
func checkStatus(_ p: LabPromise, paused: Bool, now: Date) -> String {
    if paused { return "Not checked while paused" }
    switch p.state?.state {
    case "kept":
        let span = spanWords(p.state?.since, now: now)
        return span.isEmpty ? "Passing" : "Passing for \(span)"
    case "broken", "at_risk":
        let when = whenWords(p.state?.since, now: now)
        return when.isEmpty ? "Failing" : "Failing since \(when)"
    case "recovering": return "Passing again"
    default: return "Not checked yet"
    }
}

func checkFailing(_ p: LabPromise) -> Bool { ["broken", "at_risk"].contains(p.state?.state ?? "") }

// MARK: - Conversations

/// Where a conversation stands, for its row and its pane.
enum ConversationState: String, CaseIterable {
    case running, waiting, done, failed, closed

    var label: String {
        switch self {
        case .running: "Working"
        case .waiting: "Waiting for you"
        case .done: "Answered"
        case .failed: "Stopped with an error"
        case .closed: "Closed"
        }
    }
    /// Open conversations lead their System's page; done ones are kept; closed ones are quiet.
    var group: String {
        switch self {
        case .running, .waiting: "Open"
        case .done, .failed: "Done"
        case .closed: "Closed"
        }
    }
    var isOpen: Bool { self == .running || self == .waiting }
}

func conversationState(_ s: Session, approvals: [Approval] = []) -> ConversationState {
    if s.archived_at != nil { return .closed }
    if s.status == "waiting" || approvals.contains(where: { $0.session_id == s.id }) { return .waiting }
    switch s.status {
    case "running": return .running
    case "error": return .failed
    default: return .done
    }
}

/// Conversations as their System's list read them, with each one's state as the store has
/// it now: a reply sent from the pane turns it to Working at once, in the header and the list.
func withLiveState(_ listed: [Session], _ now: (String) -> Session?) -> [Session] {
    listed.map { s in
        guard let l = now(s.id) else { return s }
        var m = s
        m.status = l.status
        m.archived_at = l.archived_at
        m.title = l.title
        m.updated_at = l.updated_at ?? s.updated_at
        return m
    }
}

/// "Started from its notes, 3 checks and 20 events": what the server gave the session.
func unitContextWords(_ c: UnitContext?) -> String? {
    guard let c else { return nil }
    var parts: [String] = []
    if c.notes == true { parts.append("its notes") }
    if let n = c.checks, n > 0 { parts.append(n == 1 ? "1 check" : "\(n) checks") }
    if let n = c.events, n > 0 { parts.append(n == 1 ? "the last event" : "the last \(n) events") }
    guard !parts.isEmpty else { return nil }
    let list = parts.count == 1 ? parts[0] : parts.dropLast().joined(separator: ", ") + " and " + parts.last!
    return "Started from \(list)"
}

/// The agent's last words, quoted and on one line.
func lastWords(_ s: Session) -> String? {
    guard let t = s.last_said?.trimmingCharacters(in: .whitespacesAndNewlines), !t.isEmpty else { return nil }
    return "\u{201C}" + t.replacingOccurrences(of: "\n", with: " ") + "\u{201D}"
}

/// A conversation's title, short.
func conversationTitle(_ s: Session) -> String {
    let t = s.title.trimmingCharacters(in: .whitespacesAndNewlines)
    return t.isEmpty ? "A conversation" : t
}

// MARK: - Policy

/// "Ask you first" or "Bench does it": what the manifest says about restarts or changes.
func policyWords(_ u: LabUnit, _ key: String) -> String {
    let v = u.declared?["policy"]?[key]?.string ?? u.declared?["policy"]?[key + "s"]?.string
    switch v {
    case "allow", "auto", "yes": return "Bench does it"
    case "deny", "never", "no": return "Never"
    default: return "Ask you first"
    }
}

/// What an App belongs to, for its card: the System that owns it, else its area.
func appBelongs(_ app: LabUnit, owner: LabUnit?) -> String {
    if let owner { return owner.name }
    if !app.area.isEmpty { return app.area }
    return "On its own"
}

/// A title for a session from the person's words.
func titleFrom(_ text: String) -> String {
    let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
    return t.count > 60 ? String(t.prefix(57)) + "…" : t
}
