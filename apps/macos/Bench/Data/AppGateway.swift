import Darwin
import Foundation

/// The App frame's bridge. A WKWebView can carry POST bodies and its own cookies only to an
/// ordinary HTTP origin, so the frame loads `http://127.0.0.1:<port>/<nonce>/...` and this
/// gateway forwards each request to the Bench native App route with the Bench token and the
/// App's ticket. The random nonce keeps anything else on this Mac from finding the route.
///
/// It is the same shape as the Android gateway (apps/android .../AppGateway.kt): the App sees
/// its own origin, its cookies land on the loopback origin, and Bench's token never reaches
/// the page. WebSockets are not carried; the frame says so plainly instead of hanging.
final class AppGateway: @unchecked Sendable {
    let api: BenchAPI
    let ref: String
    let ticket: String
    let port: UInt16
    let nonce: String

    private let listener: Int32
    private let lock = NSLock()
    private var closed = false
    private let queue = DispatchQueue(label: "ai.bench.app-gateway", attributes: .concurrent)

    init?(api: BenchAPI, ref: String, ticket: String) {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { return nil }
        var yes: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &yes, socklen_t(MemoryLayout<Int32>.size))

        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = 0
        addr.sin_addr = in_addr(s_addr: inet_addr("127.0.0.1"))
        let bound = withUnsafePointer(to: &addr) { p in
            p.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        guard bound == 0, listen(fd, 50) == 0 else {
            Darwin.close(fd)
            return nil
        }
        var actual = sockaddr_in()
        var size = socklen_t(MemoryLayout<sockaddr_in>.size)
        let named = withUnsafeMutablePointer(to: &actual) { p in
            p.withMemoryRebound(to: sockaddr.self, capacity: 1) { getsockname(fd, $0, &size) }
        }
        guard named == 0 else {
            Darwin.close(fd)
            return nil
        }

        self.api = api
        self.ref = ref
        self.ticket = ticket
        listener = fd
        port = UInt16(bigEndian: actual.sin_port)
        nonce = (0..<16).map { _ in String(format: "%02x", UInt8.random(in: 0...255)) }.joined()
    }

    deinit { closeNow() }

    /// The URL the WebView loads for an App path ("/" for the App's own start).
    func url(_ path: String) -> URL {
        URL(string: "http://127.0.0.1:\(port)/\(nonce)\(path.hasPrefix("/") ? path : "/" + path)")!
    }

    func start() {
        queue.async { [weak self] in self?.acceptLoop() }
    }

    func close() { closeNow() }

    private func closeNow() {
        lock.lock()
        let already = closed
        closed = true
        lock.unlock()
        if !already { closeListener() }
    }

    private func closeListener() {
        shutdown(listener, SHUT_RDWR)
        Darwin.close(listener)
    }

    private var isClosed: Bool {
        lock.lock()
        defer { lock.unlock() }
        return closed
    }

    private func acceptLoop() {
        while !isClosed {
            let client = accept(listener, nil, nil)
            if client < 0 {
                if isClosed { return }
                if errno == EINTR { continue }
                return
            }
            queue.async { [weak self] in self?.handle(client) }
        }
    }

    // MARK: one connection

    private func handle(_ fd: Int32) {
        var timeout = timeval(tv_sec: 60, tv_usec: 0)
        setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, socklen_t(MemoryLayout<timeval>.size))
        let conn = Conn(fd: fd)
        guard let start = conn.line() else {
            Darwin.close(fd)
            return
        }
        let parts = start.split(separator: " ")
        guard parts.count >= 2 else {
            plain(fd, 400, "Bad Request")
            return
        }
        let method = String(parts[0])
        let target = String(parts[1])

        var headers: [(name: String, value: String)] = []
        while let line = conn.line(), !line.isEmpty {
            guard let c = line.firstIndex(of: ":") else { continue }
            let name = line[line.startIndex..<c].trimmingCharacters(in: .whitespaces).lowercased()
            let value = line[line.index(after: c)...].trimmingCharacters(in: .whitespaces)
            headers.append((name, value))
        }
        func header(_ name: String) -> String? { headers.first { $0.name == name }?.value }

        // A socket the App wants to keep open: say so at once rather than pretend.
        if header("upgrade")?.lowercased() == "websocket" {
            plain(fd, 501, "WebSocket", "Live updates are not carried by this App frame. The App's page and its requests work; only its live socket does not.")
            return
        }

        // Two ways in. The first page carries the nonce in its path; its answer sets a cookie
        // holding the nonce, so the App's own absolute links (`/app.css`, `/api/...`) work
        // after it. Anything with neither is not ours to serve. The cookie lives only in the
        // frame's own non-persistent store, and is taken off before the request goes on.
        let prefix = "/" + nonce
        var rest: String
        if target == prefix || target.hasPrefix(prefix + "/") || target.hasPrefix(prefix + "?") {
            rest = String(target.dropFirst(prefix.count))
            if rest.isEmpty { rest = "/" }
            if rest.hasPrefix("?") { rest = "/" + rest }
        } else if Self.cookieNonce(header("cookie")) == nonce, target.hasPrefix("/") {
            rest = target
        } else {
            plain(fd, 404, "Not Found", "Nothing is served here.")
            return
        }

        // A WebView can send `Expect: 100-continue`; answering it before reading lets the
        // body follow instead of both sides waiting.
        if header("expect")?.lowercased() == "100-continue" {
            writeAll(fd, Data("HTTP/1.1 100 Continue\r\n\r\n".utf8))
        }

        var body = Data()
        if let te = header("transfer-encoding")?.lowercased(), te.contains("chunked") {
            guard let d = conn.chunked() else {
                plain(fd, 400, "Bad Request", "The request body was not readable.")
                return
            }
            body = d
        } else if let len = header("content-length"), let n = Int(len), n > 0 {
            guard let d = conn.exactly(n) else {
                plain(fd, 400, "Bad Request", "The request body was not readable.")
                return
            }
            body = d
        }

        var r = api.request("/api/v1/units/\(BenchAPI.enc(ref))/app\(rest)", method: method)
        r.setValue(ticket, forHTTPHeaderField: "X-Bench-App-Ticket")
        for (name, value) in headers {
            switch name {
            case "host", "connection", "content-length", "transfer-encoding", "upgrade",
                 "accept-encoding", "expect", "keep-alive", "proxy-connection":
                continue
            case "cookie":
                // The App's own cookies go on; the gateway's does not.
                let kept = Self.withoutGatewayCookie(value)
                if !kept.isEmpty { r.setValue(kept, forHTTPHeaderField: name) }
            default:
                r.setValue(value, forHTTPHeaderField: name)
            }
        }
        if !body.isEmpty || ["POST", "PUT", "PATCH", "DELETE"].contains(method) { r.httpBody = body }

        let relay = Relay(fd: fd, headOnly: method == "HEAD",
                          extraHeader: "Set-Cookie: \(Self.cookieName)=\(nonce); Path=/; HttpOnly; SameSite=Strict")
        let config = URLSessionConfiguration.ephemeral
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.httpCookieAcceptPolicy = .never
        config.timeoutIntervalForRequest = 120
        config.waitsForConnectivity = false
        let session = URLSession(configuration: config, delegate: relay, delegateQueue: nil)
        relay.session = session
        session.dataTask(with: r).resume()
    }

    static let cookieName = "__bench_gateway"

    /// The gateway's nonce from a Cookie header, if the request carries it.
    static func cookieNonce(_ header: String?) -> String? {
        guard let header else { return nil }
        for part in header.split(separator: ";") {
            let kv = part.trimmingCharacters(in: .whitespaces)
            if kv.hasPrefix(cookieName + "=") { return String(kv.dropFirst(cookieName.count + 1)) }
        }
        return nil
    }

    /// A Cookie header with the gateway's own cookie taken out.
    static func withoutGatewayCookie(_ header: String) -> String {
        header.split(separator: ";")
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty && !$0.hasPrefix(cookieName + "=") }
            .joined(separator: "; ")
    }

    /// A short answer this gateway writes itself.
    private func plain(_ fd: Int32, _ status: Int, _ reason: String, _ text: String = "") {
        let body = Data(text.utf8)
        var head = "HTTP/1.1 \(status) \(reason)\r\nContent-Type: text/plain; charset=utf-8\r\n"
        head += "Content-Length: \(body.count)\r\nConnection: close\r\n\r\n"
        writeAll(fd, Data(head.utf8) + body)
        Darwin.close(fd)
    }

    private func writeAll(_ fd: Int32, _ data: Data) {
        data.withUnsafeBytes { raw in
            guard let base = raw.baseAddress else { return }
            var sent = 0
            while sent < raw.count {
                let n = send(fd, base.advanced(by: sent), raw.count - sent, 0)
                if n <= 0 { return }
                sent += n
            }
        }
    }

    // MARK: reading a request

    private final class Conn {
        let fd: Int32
        private var buf = Data()
        private static let crlf = Data([13, 10])

        init(fd: Int32) { self.fd = fd }

        private func fill() -> Bool {
            var tmp = [UInt8](repeating: 0, count: 16384)
            let n = recv(fd, &tmp, tmp.count, 0)
            if n <= 0 { return false }
            buf.append(contentsOf: tmp[0..<n])
            return true
        }

        func line() -> String? {
            while true {
                if let r = buf.range(of: Self.crlf) {
                    let text = String(decoding: buf[buf.startIndex..<r.lowerBound], as: UTF8.self)
                    buf.removeSubrange(buf.startIndex..<r.upperBound)
                    return text
                }
                if !fill() { return nil }
            }
        }

        func exactly(_ n: Int) -> Data? {
            while buf.count < n { if !fill() { return nil } }
            let d = Data(buf.prefix(n))
            buf.removeFirst(n)
            return d
        }

        func chunked() -> Data? {
            var out = Data()
            while true {
                guard let sizeLine = line() else { return nil }
                let hex = sizeLine.split(separator: ";").first.map(String.init) ?? ""
                guard let size = Int(hex.trimmingCharacters(in: .whitespaces), radix: 16) else { return nil }
                if size == 0 {
                    // Trailer lines, then the blank line that ends the body.
                    while let l = line(), !l.isEmpty {}
                    return out
                }
                guard let chunk = exactly(size) else { return nil }
                out.append(chunk)
                _ = line()
            }
        }
    }
}

/// One request's answer, streamed back to the WebView as it arrives so an App that writes
/// slowly still renders: the head first, then a chunk per piece.
private final class Relay: NSObject, URLSessionDataDelegate, @unchecked Sendable {
    private let headOnly: Bool
    /// A header the gateway adds to the App's answer: its own admission cookie.
    private let extraHeader: String
    weak var session: URLSession?
    private let handle: FileHandle
    private let lock = NSLock()
    private var headSent = false
    private var noBody = false
    private var done = false

    init(fd: Int32, headOnly: Bool, extraHeader: String) {
        self.headOnly = headOnly
        self.extraHeader = extraHeader
        handle = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
        super.init()
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive response: URLResponse,
                    completionHandler: @escaping (URLSession.ResponseDisposition) -> Void) {
        guard let http = response as? HTTPURLResponse else {
            completionHandler(.cancel)
            return
        }
        var head = "HTTP/1.1 \(http.statusCode) \(Self.reason(http.statusCode))\r\n"
        for (rawName, rawValue) in http.allHeaderFields {
            let name = "\(rawName)"
            let lower = name.lowercased()
            // Hop-by-hop headers belong to this hop, not to the one beyond it.
            if ["content-length", "transfer-encoding", "connection", "keep-alive", "trailer", "upgrade"].contains(lower) { continue }
            head += "\(name): \(rawValue)\r\n"
        }
        head += extraHeader + "\r\n"
        noBody = headOnly || http.statusCode == 204 || http.statusCode == 304 || (100..<200).contains(http.statusCode)
        head += noBody ? "Connection: close\r\n\r\n" : "Transfer-Encoding: chunked\r\nConnection: close\r\n\r\n"
        write(Data(head.utf8))
        headSent = true
        completionHandler(.allow)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        guard !noBody, !data.isEmpty else { return }
        var chunk = Data(String(data.count, radix: 16).utf8)
        chunk.append(contentsOf: [13, 10])
        chunk.append(data)
        chunk.append(contentsOf: [13, 10])
        write(chunk)
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        if let error, !headSent {
            let body = Data("The App did not answer: \(error.localizedDescription)".utf8)
            var head = "HTTP/1.1 502 Bad Gateway\r\nContent-Type: text/plain; charset=utf-8\r\n"
            head += "Content-Length: \(body.count)\r\nConnection: close\r\n\r\n"
            write(Data(head.utf8) + body)
        } else if !noBody {
            write(Data("0\r\n\r\n".utf8))
        }
        finish()
    }

    private func finish() {
        lock.lock()
        if done { lock.unlock(); return }
        done = true
        lock.unlock()
        try? handle.close()
        session?.finishTasksAndInvalidate()
    }

    private func write(_ data: Data) {
        do { try handle.write(contentsOf: data) } catch { finish() }
    }

    static func reason(_ code: Int) -> String {
        switch code {
        case 200: "OK"
        case 201: "Created"
        case 202: "Accepted"
        case 204: "No Content"
        case 206: "Partial Content"
        case 301: "Moved Permanently"
        case 302: "Found"
        case 303: "See Other"
        case 304: "Not Modified"
        case 307: "Temporary Redirect"
        case 308: "Permanent Redirect"
        case 400: "Bad Request"
        case 401: "Unauthorized"
        case 403: "Forbidden"
        case 404: "Not Found"
        case 405: "Method Not Allowed"
        case 409: "Conflict"
        case 413: "Payload Too Large"
        case 422: "Unprocessable Content"
        case 429: "Too Many Requests"
        case 500: "Internal Server Error"
        case 501: "Not Implemented"
        case 502: "Bad Gateway"
        case 503: "Service Unavailable"
        default: code < 400 ? "OK" : "Error"
        }
    }
}
