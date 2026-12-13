import Darwin
import XCTest
@testable import Bench

/// The Lab's wire reading and its words, and the App frame's bridge, checked end to end.
final class LabWireTests: XCTestCase {
    private func json(_ s: String) throws -> Data { Data(s.utf8) }

    private let unitsJSON = #"""
    {
      "units": [
        {
          "id": "u_rates", "slug": "rates", "key": "rates", "kind": "system", "stage": "live",
          "name": "Rates", "purpose": "Keeps rates fresh", "area": "Money", "state": "at_risk",
          "attention": 1, "commit": "abcdef1234567890", "root": "/srv", "path": "ops/rates.yaml",
          "problems": [{"level": "warning", "path": "manifest.parts.web", "message": "port missing"}],
          "counts": {"parts": 1, "parts_up": 0, "promises": 2, "kept": 1, "broken": 0, "at_risk": 1, "unknown": 0},
          "promises": [
            {"name": "fresh", "says": "Rates are less than 10 minutes old", "severity": "high",
             "state": {"state": "at_risk", "since": "2026-12-12T10:00:00Z",
                       "result": {"status": "fail", "summary": "Rates are 31 minutes old."}}},
            {"name": "posted", "says": "Rates are posted", "severity": "medium",
             "state": {"state": "kept", "since": "2026-12-12T11:59:00Z"}}
          ],
          "parts": [
            {"name": "web", "kind": "process", "says": "Serves the page", "port": 8080,
             "state": {"status": "down", "detail": "not running", "since": "2026-12-12T10:00:00Z"}}
          ],
          "links": {
            "uses": [{"ref": "db", "found": true, "id": "u_db", "slug": "db", "name": "Database"}],
            "owner": {"ref": "money", "found": true, "slug": "money", "name": "Money"},
            "apps": [{"ref": "rates-app", "found": true, "slug": "rates-app", "name": "Rates", "kind": "app"}]
          }
        },
        {
          "id": "u_dash", "slug": "dash", "key": "dash", "kind": "app", "stage": "live",
          "name": "Dashboard", "state": "kept",
          "counts": {"parts": 1, "parts_up": 1, "promises": 1, "kept": 1}
        },
        {"id": "u_draft", "slug": "later", "key": "later", "kind": "system", "stage": "draft", "name": "Later"}
      ],
      "counts": {"units": 3},
      "index": {"at": "2026-12-12T12:00:00Z", "machine": "mac", "error": ""}
    }
    """#

    func testReadsTheListAndItsCounts() throws {
        let list = try JSONDecoder().decode(LabUnits.self, from: json(unitsJSON))
        XCTAssertEqual(list.units.count, 3)
        XCTAssertEqual(list.index?.machine, "mac")
        let rates = list.units[0]
        XCTAssertEqual(rates.ref, "u_rates")
        XCTAssertEqual(rates.counts.partsUp, 0)
        XCTAssertEqual(rates.counts.atRisk, 1)
        XCTAssertTrue(rates.isApp == false)
        XCTAssertTrue(list.units[1].isApp)
        XCTAssertEqual(list.units[2].stage, "draft")
        XCTAssertEqual(rates.problems.first?.level, "warning")
        XCTAssertEqual(rates.links?.uses.first?.name, "Database")
        XCTAssertEqual(rates.links?.owner?.slug, "money")
        XCTAssertEqual(rates.promises.count, 2)
        XCTAssertEqual(rates.parts.first?.port, 8080)
    }

    func testReadsTheWholeUnitAndItsManifest() throws {
        let unitJSON = #"""
        {"id": "u_rates", "slug": "rates", "kind": "app", "name": "Rates", "stage": "live",
         "declared": {"open": {"path": "/"}}, "manifest": "kind: app\nname: Rates\n"}
        """#
        let u = try JSONDecoder().decode(LabUnit.self, from: json(unitJSON))
        XCTAssertEqual(u.manifest, "kind: app\nname: Rates\n")
        XCTAssertEqual(u.declared?["open"]?["path"].string, "/")
        XCTAssertEqual(u.ref, "u_rates")
    }

    func testReadsEventsAndTheOlderCursor() throws {
        let eventsJSON = #"""
        {"events": [
          {"id": 9, "at": "2026-12-12T10:00:00Z", "unit_id": "u_rates", "part": "web",
           "kind": "promise.broken", "actor_kind": "system", "summary": "Rates went stale",
           "caused_by": 8},
          {"id": 8, "at": "2026-12-12T09:00:00Z", "unit_id": "u_rates",
           "kind": "part.stopped", "actor_kind": "worker", "summary": "web stopped"}
        ], "next_before": 8}
        """#
        let r = try JSONDecoder().decode(LabEvents.self, from: json(eventsJSON))
        XCTAssertEqual(r.events.count, 2)
        XCTAssertEqual(r.nextBefore, 8)
        XCTAssertEqual(r.events[0].unitId, "u_rates")
        XCTAssertEqual(r.events[0].causedBy, 8)
        XCTAssertEqual(r.events[1].actorKind, "worker")
    }

    func testReadsAnOpen() throws {
        let openJSON = #"""
        {"unit": {"id": "u_dash", "slug": "dash", "name": "Dashboard", "key": "dash"},
         "mode": "native", "origin": "http://127.0.0.1:8787",
         "url": "http://127.0.0.1:8787/app/?bench_app_ticket=tkt&window=1", "ticket": "tkt",
         "expires_at": "2026-12-12T13:00:00Z", "isolate": "none"}
        """#
        let o = try JSONDecoder().decode(LabOpen.self, from: json(openJSON))
        XCTAssertEqual(o.unit?.name, "Dashboard")
        XCTAssertEqual(o.ticket, "tkt")
        XCTAssertEqual(appStartPath(o), "/app/?window=1")
    }

    func testTheStartPathKeepsOnlyTheAppsOwnQuery() throws {
        let o = try JSONDecoder().decode(LabOpen.self, from: json(#"""
        {"url": "http://127.0.0.1:9/?bench_app_ticket=abc&x=1&y=2"}
        """#))
        XCTAssertEqual(appStartPath(o), "/?x=1&y=2")
        let bare = try JSONDecoder().decode(LabOpen.self, from: json(#"{"url": "http://127.0.0.1:9"}"#))
        XCTAssertEqual(appStartPath(bare), "/")
    }
}

final class LabWordsTests: XCTestCase {
    private func unit(_ promises: [LabPromise], state: String = "unknown", parts: [LabPart] = [],
                      problems: [LabProblem] = [], counts: LabCounts = LabCounts()) -> LabUnit {
        var u = LabUnit()
        u.id = "u"; u.slug = "u"; u.key = "u"; u.name = "Rates"; u.kind = "system"
        u.state = state; u.promises = promises; u.parts = parts; u.problems = problems; u.counts = counts
        return u
    }

    private func promise(_ name: String, _ state: String, severity: String = "high", since: String? = nil) -> LabPromise {
        LabPromise(name: name, says: "Says \(name)", severity: severity,
                   state: LabPromiseState(state: state, since: since))
    }

    func testHealthOrderIsWorstFirst() {
        XCTAssertEqual(Health.allCases.sorted { $0.rank < $1.rank }.map(\.label),
                       ["Broken", "At risk", "Not checked yet", "Recovering", "Kept", "Paused"])
        XCTAssertEqual(healthOf("paused"), .paused)
        XCTAssertEqual(healthOf("broken"), .broken)
        XCTAssertEqual(healthOf("at_risk"), .atRisk)
        XCTAssertEqual(healthOf("nonsense"), .unknown)
        XCTAssertEqual(healthOf(nil), .unknown)
    }

    func testWorstPromiseIsBrokenBeforeAtRisk() {
        let u = unit([promise("a", "kept"), promise("b", "at_risk"), promise("c", "broken")], state: "broken")
        XCTAssertEqual(worstPromise(u)?.name, "c")
        XCTAssertEqual(worstPromise(unit([promise("a", "kept")], state: "kept"))?.name, "a")
        XCTAssertNil(worstPromise(unit([], state: "kept")))
    }

    func testUnitFactSaysWhatIsWrongBeforeWhatRuns() {
        var broken = unit([promise("fresh", "broken")], state: "broken")
        broken.promises[0].state?.result = LabResult(status: "fail", summary: "Rates are 31 minutes old.")
        XCTAssertEqual(unitFact(broken), "Broken: Rates are 31 minutes old")

        let atRisk = unit([promise("fresh", "at_risk")], state: "at_risk")
        XCTAssertEqual(unitFact(atRisk), "At risk: Says fresh")

        let fine = unit([promise("fresh", "kept")], state: "kept", counts: LabCounts(parts: 2, partsUp: 2))
        XCTAssertEqual(unitFact(fine), "2 parts, all running")

        let half = unit([promise("fresh", "kept")], state: "at_risk", counts: LabCounts(parts: 2, partsUp: 1))
        XCTAssertEqual(unitFact(half), "1 of 2 parts running")

        let badManifest = unit([], problems: [LabProblem(level: "error", path: "parts", message: "missing")])
        XCTAssertEqual(unitFact(badManifest), "Manifest has 1 problem")
        XCTAssertEqual(unitFact(unit([])), "No parts or promises yet")
    }

    func testSinceWordsInItsUnits() {
        let now = ISO8601DateFormatter().date(from: "2026-12-12T12:00:00Z")!
        XCTAssertEqual(sinceWords("2026-12-12T11:59:30Z", now: now), "30s")
        XCTAssertEqual(sinceWords("2026-12-12T11:55:00Z", now: now), "5m")
        XCTAssertEqual(sinceWords("2026-12-12T09:00:00Z", now: now), "3h")
        XCTAssertEqual(sinceWords("2026-12-10T12:00:00Z", now: now), "2 days")
        XCTAssertEqual(sinceSuffix("broken", "2026-12-12T09:00:00Z", now: now), "since 3h")
        XCTAssertEqual(sinceSuffix("kept", "2026-12-12T09:00:00Z", now: now), "")
        XCTAssertEqual(sinceSuffix("up", "2026-12-12T09:00:00Z", now: now), "")
    }

    func testPartFactsAndLabels() {
        var p = LabPart(name: "web", kind: "process", says: "Serves", every: "5m", cron: nil, listen: "0.0.0.0:8080", port: 8080, spends: nil)
        p.state = LabPartState(status: "up", detail: "", pid: 42, since: "2026-12-12T09:00:00Z")
        let now = ISO8601DateFormatter().date(from: "2026-12-12T12:00:00Z")!
        XCTAssertEqual(partFacts(p, now: now), "pid 42, up 3h, every 5m, on 0.0.0.0:8080, port 8080")
        XCTAssertEqual(partStateLabel("up"), "Running")
        XCTAssertEqual(partStateLabel("down"), "Stopped")
        XCTAssertEqual(partStateLabel(nil), "Unknown")
    }

    func testEventWords() {
        XCTAssertEqual(eventKindWords("promise.broken"), "Promise broken")
        XCTAssertEqual(eventKindWords("part.started"), "Part started")
        XCTAssertEqual(eventKindWords("unit"), "Unit")
        XCTAssertEqual(eventKindWords("note.changed"), "note changed")
        let ev = LabEvent(id: 1, at: "", unitId: "u", part: "", kind: "promise.broken",
                          actorKind: "person", actorId: "", summary: "")
        XCTAssertEqual(actorLabel(ev), "you")
        var worker = ev
        worker.actorKind = "worker"
        XCTAssertEqual(actorLabel(worker), "a worker")
    }

    func testDaysGroupInOrder() {
        // Midday, so an hour ago and yesterday are never the same day whatever time zone.
        let cal = Calendar.current
        let now = cal.date(byAdding: .hour, value: 12, to: cal.startOfDay(for: Date()))!
        let iso = ISO8601DateFormatter()
        let yesterday = cal.date(byAdding: .day, value: -1, to: now)!
        let events = [
            LabEvent(id: 3, at: iso.string(from: now), unitId: "u", kind: "a", summary: "newest"),
            LabEvent(id: 2, at: iso.string(from: now.addingTimeInterval(-3600)), unitId: "u", kind: "a", summary: "older"),
            LabEvent(id: 1, at: iso.string(from: yesterday), unitId: "u", kind: "a", summary: "yesterday"),
        ]
        let days = groupEvents(events)
        XCTAssertEqual(days.count, 2)
        XCTAssertEqual(days[0].events.map(\.id), [3, 2])
        XCTAssertEqual(days[1].events.map(\.id), [1])
        XCTAssertEqual(days[1].key, dayLabel(iso.string(from: yesterday)))
        XCTAssertFalse(clock(iso.string(from: now)).isEmpty)
    }

    func testNeedsOrdersBrokenBeforePartsBeforeApprovals() {
        let critical = promise("money", "broken", severity: "critical")
        let medium = promise("fresh", "broken", severity: "medium")
        let kept = promise("posted", "kept")
        var rates = unit([kept, medium, critical], state: "broken")
        var p = LabPart(name: "web", kind: "process", says: "Serves")
        p.state = LabPartState(status: "down", detail: "not running")
        rates.parts = [p]
        let approval = Approval(id: "a1", session_id: "s1", tool: "Bash", input: nil, title: "Run tests", reason: nil, created_at: nil)
        let needs = labNeeds([rates], approvals: [approval])
        guard needs.count == 4 else { return XCTFail("expected 4 rows, got \(needs.count)") }
        XCTAssertEqual(needs[0].id, "p-u-money")
        XCTAssertEqual(needs[1].id, "p-u-fresh")
        if case .part = needs[2] {} else { XCTFail("part should come after broken promises") }
        if case .approval = needs[3] {} else { XCTFail("approval should come last") }
    }

    func testPromptsTellTheLabItself() {
        let u = unit([promise("fresh", "broken")], state: "broken")
        let said = labPrompt("Add a dashboard.", units: [u])
        XCTAssertTrue(said.contains("Add a dashboard."))
        XCTAssertTrue(said.contains("Rates"))
        XCTAssertTrue(said.contains("broken"))
        // A System's own context is the server's now (POST /api/sessions with unitId): the
        // client sends the person's words only, so there is no unit prompt to check here.
    }

    func testNeedsAttentionOnlyForRealTrouble() {
        XCTAssertTrue(unit([], state: "broken").needsAttention())
        XCTAssertTrue(unit([], state: "at_risk").needsAttention())
        XCTAssertFalse(unit([], state: "kept").needsAttention())
        XCTAssertFalse(unit([], problems: [LabProblem(level: "warning", path: "x", message: "soft")]).needsAttention())
        XCTAssertTrue(unit([], problems: [LabProblem(level: "error", path: "x", message: "hard")]).needsAttention())
    }
}

/// The gateway, against a fake Bench server on loopback: the path, the ticket and the token
/// arrive where the native App route expects them, and the App's answer comes back whole.
final class AppGatewayTests: XCTestCase {
    func testForwardsWithTicketAndTokenAndReturnsTheAppsAnswer() async throws {
        guard let fake = FakeBench() else { return XCTFail("could not bind a socket") }
        fake.answer = { (200, ["Content-Type": "text/plain"], Data("hello from the App".utf8)) }
        fake.start()
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "unit 1", ticket: "tkt-1") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }

        var r = URLRequest(url: gateway.url("/rates?window=7"))
        r.setValue("app-cookie=1", forHTTPHeaderField: "Cookie")
        let (data, res) = try await URLSession.shared.data(for: r)
        XCTAssertEqual((res as? HTTPURLResponse)?.statusCode, 200)
        XCTAssertEqual(String(decoding: data, as: UTF8.self), "hello from the App")

        let seen = fake.requests().last
        XCTAssertEqual(seen?.path, "/api/v1/units/unit%201/app/rates?window=7")
        XCTAssertEqual(seen?.headers["x-bench-app-ticket"], "tkt-1")
        XCTAssertEqual(seen?.headers["authorization"], "Bearer tok")
        XCTAssertEqual(seen?.headers["cookie"], "app-cookie=1")
    }

    func testAnythingWithoutTheNonceIsNotFound() async throws {
        guard let fake = FakeBench() else { return XCTFail("could not bind a socket") }
        fake.start()
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "u", ticket: "t") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }
        let (data, res) = try await URLSession.shared.data(from: URL(string: "http://127.0.0.1:\(gateway.port)/not-the-nonce/x")!)
        XCTAssertEqual((res as? HTTPURLResponse)?.statusCode, 404)
        XCTAssertTrue(String(decoding: data, as: UTF8.self).contains("Nothing is served here."))
        XCTAssertTrue(fake.requests().isEmpty, "the fake Bench server must not be reached")
    }

    func testTheAppsOwnAbsolutePathsWorkBehindTheGatewayCookie() async throws {
        guard let fake = FakeBench() else { return XCTFail("could not bind a socket") }
        fake.answer = { (200, ["Content-Type": "text/css"], Data("body{}".utf8)) }
        fake.start()
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "vault", ticket: "t") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }

        var r = URLRequest(url: URL(string: "http://127.0.0.1:\(gateway.port)/app.css?v=2")!)
        r.setValue("theme=dark; \(AppGateway.cookieName)=\(gateway.nonce); other=1", forHTTPHeaderField: "Cookie")
        let session = URLSession(configuration: .ephemeral)
        let (data, res) = try await session.data(for: r)
        XCTAssertEqual((res as? HTTPURLResponse)?.statusCode, 200)
        XCTAssertEqual(String(decoding: data, as: UTF8.self), "body{}")
        let seen = fake.requests().last
        XCTAssertEqual(seen?.path, "/api/v1/units/vault/app/app.css?v=2")
        XCTAssertEqual(seen?.headers["cookie"], "theme=dark; other=1", "the gateway's own cookie never reaches the App")
    }

    func testAWrongGatewayCookieIsNotEnough() async throws {
        guard let fake = FakeBench() else { return XCTFail("could not bind a socket") }
        fake.start()
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "u", ticket: "t") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }
        var r = URLRequest(url: URL(string: "http://127.0.0.1:\(gateway.port)/app.css")!)
        r.setValue("\(AppGateway.cookieName)=guess", forHTTPHeaderField: "Cookie")
        let (_, res) = try await URLSession(configuration: .ephemeral).data(for: r)
        XCTAssertEqual((res as? HTTPURLResponse)?.statusCode, 404)
        XCTAssertTrue(fake.requests().isEmpty)
    }

    func testTheFirstPageSetsTheGatewayCookie() async throws {
        guard let fake = FakeBench() else { return XCTFail("could not bind a socket") }
        fake.start()
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "u", ticket: "t") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }
        let (_, res) = try await URLSession(configuration: .ephemeral).data(from: gateway.url("/"))
        let set = (res as? HTTPURLResponse)?.value(forHTTPHeaderField: "Set-Cookie") ?? ""
        XCTAssertTrue(set.contains("\(AppGateway.cookieName)=\(gateway.nonce)"))
        XCTAssertTrue(set.contains("HttpOnly"))
    }

    func testAWebSocketIsToldItIsNotCarried() throws {
        guard let fake = FakeBench() else { return XCTFail("could not bind a socket") }
        fake.start()
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "u", ticket: "t") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }

        let fd = socket(AF_INET, SOCK_STREAM, 0)
        XCTAssertGreaterThanOrEqual(fd, 0)
        defer { close(fd) }
        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = UInt16(gateway.port).bigEndian
        addr.sin_addr = in_addr(s_addr: inet_addr("127.0.0.1"))
        let connected = withUnsafePointer(to: &addr) { p in
            p.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        }
        XCTAssertEqual(connected, 0)
        let ask = "GET /\(gateway.nonce)/live HTTP/1.1\r\nHost: 127.0.0.1\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"
        _ = ask.withCString { send(fd, $0, strlen($0), 0) }
        var buf = [UInt8](repeating: 0, count: 1024)
        let n = recv(fd, &buf, buf.count, 0)
        XCTAssertGreaterThan(n, 0)
        XCTAssertTrue(String(decoding: buf[0..<max(0, n)], as: UTF8.self).hasPrefix("HTTP/1.1 501"))
    }
}

/// A one-shot HTTP server that records what Bench would have been asked and answers with
/// whatever the test sets.
private final class FakeBench: @unchecked Sendable {
    let fd: Int32
    let port: UInt16
    var answer: () -> (Int, [String: String], Data) = { (200, ["Content-Type": "text/plain"], Data("ok".utf8)) }
    private let queue = DispatchQueue(label: "fake-bench")
    private let lock = NSLock()
    private var seen: [(path: String, headers: [String: String])] = []

    init?() {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { return nil }
        self.fd = fd
        var yes: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &yes, socklen_t(MemoryLayout<Int32>.size))
        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = 0
        addr.sin_addr = in_addr(s_addr: inet_addr("127.0.0.1"))
        let bound = withUnsafePointer(to: &addr) { p in
            p.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        }
        guard bound == 0, listen(fd, 8) == 0 else { close(fd); return nil }
        var actual = sockaddr_in()
        var size = socklen_t(MemoryLayout<sockaddr_in>.size)
        let named = withUnsafeMutablePointer(to: &actual) { p in
            p.withMemoryRebound(to: sockaddr.self, capacity: 1) { getsockname(fd, $0, &size) }
        }
        guard named == 0 else { close(fd); return nil }
        port = UInt16(bigEndian: actual.sin_port)
    }

    deinit { close(fd) }

    func requests() -> [(path: String, headers: [String: String])] {
        lock.lock(); defer { lock.unlock() }
        return seen
    }

    func start() {
        queue.async { [weak self] in self?.acceptOne() }
    }

    private func acceptOne() {
        let client = accept(fd, nil, nil)
        guard client >= 0 else { return }
        defer { close(client) }
        var buf = Data()
        var tmp = [UInt8](repeating: 0, count: 4096)
        while !buf.contains(Data("\r\n\r\n".utf8)) {
            let n = recv(client, &tmp, tmp.count, 0)
            if n <= 0 { return }
            buf.append(contentsOf: tmp[0..<n])
        }
        let text = String(decoding: buf, as: UTF8.self)
        let lines = text.components(separatedBy: "\r\n")
        let requestLine = lines.first?.split(separator: " ") ?? []
        let path = requestLine.count > 1 ? String(requestLine[1]) : ""
        var headers: [String: String] = [:]
        for line in lines.dropFirst() {
            if line.isEmpty { break }
            if let c = line.firstIndex(of: ":") {
                headers[line[line.startIndex..<c].lowercased()] = line[line.index(after: c)...].trimmingCharacters(in: .whitespaces)
            }
        }
        lock.lock()
        seen.append((path, headers))
        lock.unlock()

        let (code, answerHeaders, body) = answer()
        var head = "HTTP/1.1 \(code) OK\r\n"
        for (k, v) in answerHeaders { head += "\(k): \(v)\r\n" }
        head += "Content-Length: \(body.count)\r\nConnection: close\r\n\r\n"
        let out = Data(head.utf8) + body
        out.withUnsafeBytes { raw in
            guard let base = raw.baseAddress else { return }
            var sent = 0
            while sent < raw.count {
                let n = send(client, base.advanced(by: sent), raw.count - sent, 0)
                if n <= 0 { return }
                sent += n
            }
        }
    }
}

/// The lab shell's wire reading: work sessions, runbook, budget, the gate's questions,
/// machines and spend.
final class LabShellWireTests: XCTestCase {
    private func decode<T: Decodable>(_ t: T.Type, _ s: String) throws -> T {
        try JSONDecoder().decode(t, from: Data(s.utf8))
    }

    func testReadsWorkSessionsWithTheirUnit() throws {
        let r = try decode(LabUnitSessions.self, #"""
        {"unit": {"id": "u_rates"}, "sessions": [
          {"id": "s1", "title": "Why is it slow?", "status": "idle", "unit_id": "u_rates", "cost": 0.42},
          {"broken": true}
        ]}
        """#)
        XCTAssertEqual(r.sessions.count, 1, "a record this client cannot read is skipped, not fatal")
        XCTAssertEqual(r.sessions[0].unit_id, "u_rates")
        XCTAssertEqual(r.sessions[0].cost, 0.42)
    }

    func testReadsARunbookAndItsAbsence() throws {
        let found = try decode(LabRunbook.self, ##"{"path": "ops/r.md", "found": true, "text": "# Runbook", "modified_at": "2026-12-12T10:00:00Z"}"##)
        XCTAssertTrue(found.found)
        XCTAssertEqual(found.text, "# Runbook")
        XCTAssertEqual(found.modifiedAt, "2026-12-12T10:00:00Z")
        let none = try decode(LabRunbook.self, #"{"path": "", "found": false, "text": ""}"#)
        XCTAssertFalse(none.found)
        XCTAssertEqual(none.path, "")
    }

    func testReadsABudgetWithAndWithoutLimits() throws {
        let b = try decode(LabBudget.self, #"""
        {"declared": {"money_per_day": 2, "tokens_per_day": 50000},
         "spent": {"today": {"cost": 0.75, "tokens": 3500, "sessions": 2}, "week": {"cost": 4.1, "tokens": 90000, "sessions": 9}}}
        """#)
        XCTAssertEqual(b.moneyPerDay, 2)
        XCTAssertEqual(b.tokensPerDay, 50000)
        XCTAssertEqual(b.today.cost, 0.75)
        XCTAssertEqual(b.week.sessions, 9)
        let open = try decode(LabBudget.self, #"{"declared": null, "spent": {"today": {"cost": 0}, "week": {"cost": 0}}}"#)
        XCTAssertNil(open.moneyPerDay)
        XCTAssertNil(open.tokensPerDay)
    }

    func testAGateQuestionReadsAsASentence() throws {
        let r = try decode(LabApprovals.self, #"""
        {"approvals": [{"id": 7, "at": "2026-12-12T10:00:00Z", "unit_id": "u", "unit_name": "Meme hunter",
          "part": "stream", "action": "restart", "actor_kind": "operator", "reason": "Promise broken twice."}], "pending": 1}
        """#)
        XCTAssertEqual(r.approvals.first?.id, 7)
        XCTAssertEqual(r.approvals.first?.sentence, "The operator wants to restart stream in Meme hunter")
        var agent = r.approvals[0]
        agent.actorKind = "agent"; agent.part = ""; agent.action = "set_config"
        XCTAssertEqual(agent.sentence, "An agent wants to set config in Meme hunter")
    }

    func testReadsMachinesAndTheLabsSpend() throws {
        let w = try decode(Lossy<LabWorker>.self, #"[{"id": "w1", "name": "macbook", "platform": "darwin", "online": true}, 3]"#)
        XCTAssertEqual(w.items.map(\.name), ["macbook"])
        XCTAssertTrue(w.items[0].online)
        let list = try decode(LabUnits.self, #"{"units": [], "spend": {"today": 3.1, "sessions": 4}}"#)
        XCTAssertEqual(list.spend?.today, 3.1)
    }

    func testControlSaysWhenTheGateAsks() throws {
        XCTAssertTrue(try decode(LabControlResult.self, #"{"decision": "ask", "reason": "Money moves"}"#).asked)
        XCTAssertFalse(try decode(LabControlResult.self, #"{"decision": "allow"}"#).asked)
    }

    func testMoneyAndAgoWords() {
        XCTAssertEqual(money(0), "$0")
        XCTAssertEqual(money(3.104), "$3.10")
        XCTAssertEqual(ago(nil), "")
        XCTAssertTrue(ago(LabDate.iso(Date().addingTimeInterval(-300))).hasSuffix(" ago"))
    }
}

/// Back and Forward replace tabs: every move is one step on a path.
@MainActor
final class LabShellNavigationTests: XCTestCase {
    func testBackAndForwardWalkThePath() {
        let m = AppModel(core: AppCore())
        m.selection = "place:lab"
        m.selection = "unit:u1"
        m.selection = "s1"
        XCTAssertEqual(m.back, ["place:lab", "unit:u1"])
        m.goBack()
        XCTAssertEqual(m.selection, "unit:u1")
        XCTAssertEqual(m.forward, ["s1"])
        m.goBack()
        XCTAssertEqual(m.selection, "place:lab")
        m.goForward()
        XCTAssertEqual(m.selection, "unit:u1")
        // A new step drops what was ahead.
        m.selection = "project:p"
        XCTAssertTrue(m.forward.isEmpty)
        XCTAssertEqual(m.back, ["place:lab", "unit:u1"])
        // Back past the start does nothing.
        m.goBack(); m.goBack(); m.goBack()
        XCTAssertEqual(m.selection, "place:lab")
    }

    func testGoingSomewhereNeverOpensATab() {
        let m = AppModel(core: AppCore())
        m.go("place:lab")
        m.openNew("unit:u1")
        m.goLab("app:a1")
        XCTAssertEqual(m.selection, "app:a1")
        XCTAssertLessThanOrEqual(m.tabs.count, 1)
    }
}

final class RunbookSplitTests: XCTestCase {
    func testAShortRunbookIsDrawnWhole() {
        let (head, rest) = UnitRunbookSection.split("# Runbook\n\nRestart it.")
        XCTAssertEqual(head, "# Runbook\n\nRestart it.")
        XCTAssertEqual(rest, "")
    }

    func testALongRunbookIsCutAtALine() {
        let line = String(repeating: "x", count: 99) + "\n"
        let text = String(repeating: line, count: 300)  // 30,000 characters
        let (head, rest) = UnitRunbookSection.split(text)
        XCTAssertLessThanOrEqual(head.count, 12_000)
        XCTAssertTrue(head.hasSuffix("x"), "the cut falls at the end of a line")
        // Nothing is lost: the two parts and the line break between them are the whole text.
        XCTAssertEqual(head + "\n" + rest, String(text.dropLast()))
    }
}

/// What the Home input's model chip says is what the server will do (CreateSession).
final class StartChoiceTests: XCTestCase {
    private func provider(_ id: String, _ name: String, enabled: Bool = true, ready: Bool = true, reason: String? = nil,
                          models: [String] = []) -> ProviderInfo {
        ProviderInfo(id: id, name: name, enabled: enabled, ready: ready, reason: reason,
                     models: models.map { ModelInfo(id: $0, name: $0, display_name: nil, enabled: true) })
    }

    func testTheReadyDefaultIsLeftToTheServer() {
        let ps = [provider("a", "Anthropic", models: ["opus"]), provider("d", "DeepSeek")]
        let c = startChoice(providers: ps, defaults: Defaults(providerId: "a", modelId: "opus"), picked: nil)
        XCTAssertNil(c.providerId, "a ready default is not named, so a change in Settings applies at once")
        XCTAssertEqual(c.label, "opus")
        XCTAssertNil(c.note)
        XCTAssertNil(c.blocked)
    }

    func testANotReadyDefaultMovesToTheNextReadyAndSaysWhy() {
        let ps = [provider("a", "Anthropic", ready: false, reason: "Not logged in"), provider("x", "Off", enabled: false), provider("d", "DeepSeek")]
        let c = startChoice(providers: ps, defaults: Defaults(providerId: "a"), picked: nil)
        XCTAssertEqual(c.providerId, "d")
        XCTAssertEqual(c.label, "DeepSeek default")
        XCTAssertEqual(c.note, "Anthropic is not signed in on this server, so this runs on DeepSeek.")
        XCTAssertNil(c.blocked)
    }

    func testAPickIsNeverSwapped() {
        let ps = [provider("a", "Anthropic", ready: false, reason: "Not logged in", models: ["opus"]), provider("d", "DeepSeek")]
        let c = startChoice(providers: ps, defaults: Defaults(providerId: "d"), picked: (provider: "a", model: "opus"))
        XCTAssertEqual(c.providerId, "a")
        XCTAssertNotNil(c.blocked, "a model the person chose that is not ready blocks Start rather than changing")
    }

    func testAReadyPickIsUsedAsIs() {
        let ps = [provider("a", "Anthropic", models: ["opus", "sonnet"]), provider("d", "DeepSeek")]
        let c = startChoice(providers: ps, defaults: Defaults(providerId: "d"), picked: (provider: "a", model: "sonnet"))
        XCTAssertEqual(c.providerId, "a")
        XCTAssertEqual(c.modelId, "sonnet")
        XCTAssertEqual(c.label, "sonnet")
        XCTAssertNil(c.blocked)
    }

    func testNothingReadyBlocksStartAndSaysWhere() {
        let ps = [provider("a", "Anthropic", ready: false, reason: "Not logged in"), provider("d", "DeepSeek", enabled: false)]
        let c = startChoice(providers: ps, defaults: Defaults(providerId: "a"), picked: nil)
        XCTAssertEqual(c.blocked, "No model is ready. Sign in or add a key in Settings, then press Start. Your words stay here.")
    }
}


/// What the agent is told stays out of what the person sees, and Paused is never trouble.
final class LabContextAndPauseTests: XCTestCase {
    private func unit(_ name: String, state: String, paused: LabPause? = nil, promises: [LabPromise] = [], parts: [LabPart] = []) -> LabUnit {
        var u = LabUnit()
        u.id = name; u.slug = name; u.key = name; u.name = name; u.kind = "system"; u.stage = "live"
        u.state = state; u.paused = paused; u.promises = promises; u.parts = parts
        return u
    }

    func testTheContextHoldsTheLabAndNotThePersonsWords() {
        let ctx = labContext(units: [unit("Meme hunter", state: "broken"), unit("Farm", state: "paused", paused: LabPause(reason: "Moving boxes"))])
        XCTAssertTrue(ctx.hasPrefix("The lab as Bench knows it now (2 Units):"))
        XCTAssertTrue(ctx.contains("Meme hunter (system, live, broken"))
        XCTAssertTrue(ctx.contains("Farm (system, paused by the person: Moving boxes)"))
        XCTAssertFalse(ctx.contains("The person asks"), "the person's words are the message, not part of the context")
        XCTAssertEqual(labContext(units: []), "")
    }

    func testAPausedSystemNeedsNothing() {
        let broken = LabPromise(name: "fresh", says: "Fresh", severity: "high", state: LabPromiseState(state: "broken"))
        var down = LabPart(name: "worker", kind: "service", says: "")
        down.state = LabPartState(status: "down", detail: "Stopped by the person.")
        let paused = unit("Farm", state: "paused", paused: LabPause(reason: "x"), promises: [broken], parts: [down])
        XCTAssertTrue(labNeeds([paused], approvals: []).isEmpty, "a pause is on purpose: no broken promise, no stopped part")
        XCTAssertFalse(paused.needsAttention())
        let live = unit("Meme", state: "broken", promises: [broken], parts: [down])
        XCTAssertEqual(labNeeds([live], approvals: []).count, 2)
    }

    func testReadsAPausedUnit() throws {
        let u = try JSONDecoder().decode(LabUnit.self, from: Data(#"""
        {"id": "u", "slug": "farm", "kind": "system", "stage": "live", "name": "Farm", "state": "paused",
         "paused": {"at": "2026-12-13T01:00:00Z", "by": "person", "reason": "Moving boxes"}}
        """#.utf8))
        XCTAssertTrue(u.isPaused)
        XCTAssertEqual(u.paused?.reason, "Moving boxes")
        XCTAssertEqual(healthOf(u.state), .paused)
        let live = try JSONDecoder().decode(LabUnit.self, from: Data(#"{"id": "u", "name": "Farm", "paused": null}"#.utf8))
        XCTAssertFalse(live.isPaused)
    }
}

final class PauseWordsTests: XCTestCase {
    private func unit(_ kinds: [String], reason: String = "") -> LabUnit {
        var u = LabUnit()
        u.name = "Farm"; u.parts = kinds.enumerated().map { LabPart(name: "p\($0.offset)", kind: $0.element, says: "") }
        u.paused = LabPause(at: LabDate.iso(Date()), by: "person", reason: reason)
        return u
    }

    func testThePauseSaysWhatHappensToItsJobs() {
        // The old pauseEffect said "promises" and "parts" (R1); the System page's pause line replaces it.
        XCTAssertEqual(SystemSpec.pauseLine(unit([])), "Bench does not check it until you resume it.")
        XCTAssertTrue(SystemSpec.pauseLine(unit(["observed"])).contains("Its jobs keep running outside Bench"))
        XCTAssertEqual(SystemSpec.pauseLine(unit(["service", "schedule"])), "Bench holds its jobs and does not check it until you resume it.")
    }

    func testThePausedLineReadsOnce() {
        XCTAssertEqual(pausedLine(unit([], reason: "Moving it.")), "Paused just now: Moving it")
        XCTAssertEqual(pausedLine(unit([])), "Paused just now")
    }
}
