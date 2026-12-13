import CryptoKit
import Darwin
import XCTest
@testable import Bench

/// The App frame's gateway carries a WebSocket: the handshake reaches the App proxy with the
/// token and the ticket, text and binary messages go both ways through it unchanged, a close
/// ends both sides, and nothing gets through without the gateway's nonce or cookie.
final class AppGatewaySocketTests: XCTestCase {
    private func socket(_ gateway: AppGateway, _ url: URL, cookie: String? = nil,
                        extra: [String: String] = [:]) -> URLSessionWebSocketTask {
        var r = URLRequest(url: url)
        if let cookie { r.setValue(cookie, forHTTPHeaderField: "Cookie") }
        for (k, v) in extra { r.setValue(v, forHTTPHeaderField: k) }
        let config = URLSessionConfiguration.ephemeral
        config.httpShouldSetCookies = false
        let task = URLSession(configuration: config).webSocketTask(with: r)
        task.resume()
        return task
    }

    private func ws(_ url: URL) -> URL {
        URL(string: url.absoluteString.replacingOccurrences(of: "http://", with: "ws://"))!
    }

    func testCarriesTextAndBinaryBothWaysAndClosesCleanly() async throws {
        guard let fake = FakeSocketProxy() else { return XCTFail("could not bind a socket") }
        fake.start()
        defer { fake.stop() }
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "unit 1", ticket: "tkt-1") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }

        let task = socket(gateway, ws(gateway.url("/live?x=1")), cookie: "theme=dark",
                          extra: ["Authorization": "Bearer page", "Origin": "http://127.0.0.1:\(gateway.port)"])
        try await task.send(.string("hello through the gateway"))
        guard case .string(let echoed) = try await task.receive() else { return XCTFail("expected text") }
        XCTAssertEqual(echoed, "hello through the gateway")

        // Every byte value, long enough to need the 16-bit length form.
        let bytes = Data((0..<70_000).map { UInt8($0 % 256) })
        try await task.send(.data(bytes))
        guard case .data(let back) = try await task.receive() else { return XCTFail("expected binary") }
        XCTAssertEqual(back, bytes)

        try await task.send(.string("second"))
        guard case .string(let second) = try await task.receive() else { return XCTFail("expected text") }
        XCTAssertEqual(second, "second")

        task.cancel(with: .normalClosure, reason: Data("bye".utf8))
        let answered = await fake.waitForClose(seconds: 5)
        XCTAssertEqual(answered, 1000, "the App proxy got the page's close with its code")

        let seen = fake.handshakes().first
        XCTAssertEqual(fake.handshakes().count, 1)
        XCTAssertEqual(seen?.path, "/api/v1/units/unit%201/app/live?x=1")
        XCTAssertEqual(seen?.headers["authorization"], "Bearer tok", "the page cannot replace Bench's token")
        XCTAssertEqual(seen?.headers["x-bench-app-ticket"], "tkt-1")
        XCTAssertEqual(seen?.headers["cookie"], "theme=dark")
        XCTAssertNil(seen?.headers["origin"], "the loopback origin is not sent on")
    }

    func testAnAbsolutePathNeedsTheGatewayCookie() async throws {
        guard let fake = FakeSocketProxy() else { return XCTFail("could not bind a socket") }
        fake.start()
        defer { fake.stop() }
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "u", ticket: "t") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }
        let bare = URL(string: "ws://127.0.0.1:\(gateway.port)/live")!

        let refused = socket(gateway, bare)
        do {
            _ = try await refused.receive()
            XCTFail("a socket without the cookie must not open")
        } catch {}
        XCTAssertEqual((refused.response as? HTTPURLResponse)?.statusCode, 404)

        let guessed = socket(gateway, bare, cookie: "\(AppGateway.cookieName)=guess")
        do {
            _ = try await guessed.receive()
            XCTFail("a guessed cookie must not open a socket")
        } catch {}
        XCTAssertTrue(fake.handshakes().isEmpty, "the App proxy is never reached without the cookie")

        let admitted = socket(gateway, bare, cookie: "a=1; \(AppGateway.cookieName)=\(gateway.nonce)")
        try await admitted.send(.string("ok"))
        guard case .string(let echoed) = try await admitted.receive() else { return XCTFail("expected text") }
        XCTAssertEqual(echoed, "ok")
        admitted.cancel(with: .normalClosure, reason: nil)
        XCTAssertEqual(fake.handshakes().first?.path, "/api/v1/units/u/app/live")
        XCTAssertEqual(fake.handshakes().first?.headers["cookie"], "a=1", "the gateway's cookie never reaches the App")
    }

    func testARefusedHandshakeComesBackAsARefusal() async throws {
        guard let fake = FakeSocketProxy(refuse: 403) else { return XCTFail("could not bind a socket") }
        fake.start()
        defer { fake.stop() }
        let api = BenchAPI(config: ServerConfig(baseURL: "http://127.0.0.1:\(fake.port)", token: "tok"))
        guard let gateway = AppGateway(api: api, ref: "u", ticket: "t") else { return XCTFail("no gateway") }
        gateway.start()
        defer { gateway.close() }
        let task = socket(gateway, ws(gateway.url("/live")))
        do {
            _ = try await task.receive()
            XCTFail("a refused handshake must not open")
        } catch {}
        XCTAssertEqual((task.response as? HTTPURLResponse)?.statusCode, 403)
        XCTAssertEqual(fake.handshakes().count, 1)
    }
}

/// A stand-in for Bench's App proxy that speaks WebSocket on a raw socket: it answers the
/// handshake with 101 (or refuses), echoes text and binary messages, and answers a close.
private final class FakeSocketProxy: @unchecked Sendable {
    let fd: Int32
    let port: UInt16
    private let refuse: Int
    private let lock = NSLock()
    private var seen: [(path: String, headers: [String: String])] = []
    private var closeCode: Int?

    init?(refuse: Int = 0) {
        self.refuse = refuse
        let fd = Darwin.socket(AF_INET, SOCK_STREAM, 0)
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
        guard bound == 0, listen(fd, 10) == 0 else { close(fd); return nil }
        var actual = sockaddr_in()
        var size = socklen_t(MemoryLayout<sockaddr_in>.size)
        let named = withUnsafeMutablePointer(to: &actual) { p in
            p.withMemoryRebound(to: sockaddr.self, capacity: 1) { getsockname(fd, $0, &size) }
        }
        guard named == 0 else { close(fd); return nil }
        port = UInt16(bigEndian: actual.sin_port)
    }

    func handshakes() -> [(path: String, headers: [String: String])] {
        lock.lock(); defer { lock.unlock() }
        return seen
    }

    /// The close code the proxy received, once it has answered the close.
    func waitForClose(seconds: Double) async -> Int? {
        let until = Date().addingTimeInterval(seconds)
        while Date() < until {
            lock.lock()
            let code = closeCode
            lock.unlock()
            if let code { return code }
            try? await Task.sleep(nanoseconds: 20_000_000)
        }
        return nil
    }

    func start() {
        Thread.detachNewThread {
            while true {
                let client = accept(self.fd, nil, nil)
                if client < 0 { return }
                var one: Int32 = 1
                setsockopt(client, SOL_SOCKET, SO_NOSIGPIPE, &one, socklen_t(MemoryLayout<Int32>.size))
                Thread.detachNewThread { self.serve(client) }
            }
        }
    }

    /// Stops taking connections; the accept loop ends when the socket is closed.
    func stop() {
        shutdown(fd, SHUT_RDWR)
        close(fd)
    }

    private func serve(_ client: Int32) {
        defer { close(client) }
        var buf = Data()
        var tmp = [UInt8](repeating: 0, count: 65536)
        func fill() -> Bool {
            let n = recv(client, &tmp, tmp.count, 0)
            if n <= 0 { return false }
            buf.append(contentsOf: tmp[0..<n])
            return true
        }
        func take(_ n: Int) -> Data? {
            while buf.count < n { if !fill() { return nil } }
            let d = Data(buf.prefix(n))
            buf.removeFirst(n)
            return d
        }
        func put(_ d: Data) {
            d.withUnsafeBytes { raw in
                guard let base = raw.baseAddress else { return }
                var sent = 0
                while sent < raw.count {
                    let n = send(client, base.advanced(by: sent), raw.count - sent, 0)
                    if n <= 0 { return }
                    sent += n
                }
            }
        }

        let end = Data("\r\n\r\n".utf8)
        while buf.range(of: end) == nil { if !fill() { return } }
        let r = buf.range(of: end)!
        let text = String(decoding: buf[buf.startIndex..<r.lowerBound], as: UTF8.self)
        buf.removeSubrange(buf.startIndex..<r.upperBound)
        let lines = text.components(separatedBy: "\r\n")
        let parts = lines.first?.split(separator: " ") ?? []
        var headers: [String: String] = [:]
        for line in lines.dropFirst() {
            if let c = line.firstIndex(of: ":") {
                headers[line[line.startIndex..<c].lowercased()] = line[line.index(after: c)...].trimmingCharacters(in: .whitespaces)
            }
        }
        lock.lock()
        seen.append((parts.count > 1 ? String(parts[1]) : "", headers))
        lock.unlock()

        if refuse != 0 {
            put(Data("HTTP/1.1 \(refuse) Refused\r\nContent-Length: 2\r\nConnection: close\r\n\r\nno".utf8))
            return
        }
        guard headers["upgrade"]?.lowercased() == "websocket", let key = headers["sec-websocket-key"] else { return }
        let digest = Insecure.SHA1.hash(data: Data((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").utf8))
        let accept = Data(digest).base64EncodedString()
        put(Data("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: \(accept)\r\n\r\n".utf8))

        while true {
            guard let h = take(2) else { return }
            let b0 = h[h.startIndex], b1 = h[h.startIndex + 1]
            let opcode = b0 & 0x0f
            var len = Int(b1 & 0x7f)
            if len == 126 {
                guard let e = take(2) else { return }
                len = Int(e[e.startIndex]) << 8 | Int(e[e.startIndex + 1])
            } else if len == 127 {
                guard let e = take(8) else { return }
                len = e.reduce(0) { $0 << 8 | Int($1) }
            }
            let masked = b1 & 0x80 != 0
            let mask = masked ? (take(4) ?? Data()) : Data()
            guard var payload = take(len) else { return }
            if masked {
                payload = Data(payload.enumerated().map { $0.element ^ mask[mask.startIndex + $0.offset % 4] })
            }
            // A server's frames go out unmasked with the same opcode: an echo.
            var frame = Data([0x80 | opcode])
            if payload.count < 126 {
                frame.append(UInt8(payload.count))
            } else if payload.count < 65536 {
                frame.append(contentsOf: [126, UInt8(payload.count >> 8), UInt8(payload.count & 0xff)])
            } else {
                frame.append(127)
                frame.append(contentsOf: (0..<8).reversed().map { UInt8((payload.count >> ($0 * 8)) & 0xff) })
            }
            frame.append(payload)
            put(frame)
            if opcode == 8 {
                let code = payload.count >= 2 ? Int(payload[payload.startIndex]) << 8 | Int(payload[payload.startIndex + 1]) : 0
                lock.lock()
                closeCode = code
                lock.unlock()
                return
            }
        }
    }
}
