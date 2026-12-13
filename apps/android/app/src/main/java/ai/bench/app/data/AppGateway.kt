package ai.bench.app.data

import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.Closeable
import java.io.IOException
import java.io.InputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.security.SecureRandom
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

/**
 * The App frame's origin on the phone (docs/SYSTEMS.md section 10, Design-brief.md, App frame).
 *
 * A WebView cannot resolve <slug>.apps.<host> over Tailscale, and it cannot put Bench's token
 * on its subresource requests. So the App is loaded from a loopback origin this gateway owns:
 * the WebView sends ordinary HTTP to 127.0.0.1:<random>, and each request is carried to the
 * Bench server's native App route with the person's token and the App's own ticket. That is
 * what makes POST bodies, cookies, redirects and streamed answers work; a scheme handler
 * would see the method and path but not the body. A WebSocket the App opens is carried too:
 * its handshake goes the same way, and after it the gateway copies the bytes both ways.
 *
 * The origin is loopback only, the port is random, and every path starts with a random nonce,
 * so another app on the phone cannot use the gateway without knowing the URL. The Bench token
 * and the ticket stay inside this process: the App never sees either, and its cookies are its
 * own.
 */
class AppGateway(
    private val api: BenchApi,
    private val ref: String,
    private val slug: String,
    private val ticket: String,
) : Closeable {
    private val listener: ServerSocket = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
    private val nonce = ByteArray(16).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
    private val pool = Executors.newCachedThreadPool()
    private val open = AtomicBoolean(true)

    val port: Int get() = listener.localPort

    /** Where the WebView starts. Every request under it is this App's. */
    fun url(path: String): String {
        val p = if (path.startsWith("/")) path else "/$path"
        return "http://127.0.0.1:$port/$nonce$p"
    }

    fun start() {
        pool.execute {
            while (open.get()) {
                val socket = try {
                    listener.accept()
                } catch (e: IOException) {
                    if (open.get()) continue else return@execute
                }
                pool.execute { handle(socket) }
            }
        }
    }

    override fun close() {
        open.set(false)
        runCatching { listener.close() }
        pool.shutdownNow()
    }

    private fun handle(socket: Socket) {
        socket.use { s ->
            s.soTimeout = 60_000
            val input = BufferedInputStream(s.getInputStream())
            val out = BufferedOutputStream(s.getOutputStream())
            try {
                val start = readLine(input) ?: return
                val parts = start.split(' ')
                if (parts.size < 3) return
                val method = parts[0].uppercase()
                val target = parts[1]

                var contentLength = 0L
                var chunked = false
                var contentType: String? = null
                var upgrade: String? = null
                var gatewayCookie: String? = null
                val headers = ArrayList<Pair<String, String>>()
                while (true) {
                    val line = readLine(input) ?: break
                    if (line.isEmpty()) break
                    val at = line.indexOf(':')
                    if (at <= 0) continue
                    val name = line.substring(0, at).trim()
                    val value = line.substring(at + 1).trim()
                    when (name.lowercase()) {
                        "content-length" -> contentLength = value.toLongOrNull() ?: 0
                        "transfer-encoding" -> chunked = value.contains("chunked", true)
                        "content-type" -> contentType = value
                        "upgrade" -> upgrade = value
                        // The gateway sets the token and the ticket itself; a page never replaces them.
                        "host", "connection", "accept-encoding", "authorization", "x-bench-app-ticket" -> Unit
                        "cookie" -> {
                            if (cookieNonce(value) != null) gatewayCookie = cookieNonce(value)
                            // The App's own cookies go on; the gateway's does not.
                            val kept = withoutGatewayCookie(value)
                            if (kept.isNotEmpty()) headers += name to kept
                        }
                        else -> headers += name to value
                    }
                }
                val webSocket = upgrade?.contains("websocket", true) == true

                val body: ByteArray = when {
                    webSocket -> ByteArray(0)
                    method == "GET" || method == "HEAD" -> ByteArray(0)
                    chunked -> readChunked(input)
                    contentLength > 0 -> readExactly(input, contentLength)
                    else -> ByteArray(0)
                }

                // Two ways in: the nonce in the path (the first page), or the cookie that page's
                // answer set, so the App's own absolute links (`/app.css`) work after it.
                val prefix = "/$nonce"
                val rest = when {
                    target == prefix || target.startsWith("$prefix/") || target.startsWith("$prefix?") ->
                        target.removePrefix(prefix).ifEmpty { "/" }.let { if (it.startsWith("?")) "/$it" else it }
                    gatewayCookie == nonce && target.startsWith("/") -> target
                    else -> {
                        writeError(out, 404, "Not found")
                        return
                    }
                }
                val path = "/api/v1/units/" + BenchApi.enc(ref) + "/app" + rest

                if (webSocket) {
                    carryWebSocket(s, input, out, method, path, headers)
                    return
                }

                val builder = api.request(path).header("X-Bench-App-Ticket", ticket)
                headers.forEach { (n, v) -> builder.header(n, v) }
                builder.method(
                    method,
                    if (method == "GET" || method == "HEAD") null else body.toRequestBody(contentType?.toMediaTypeOrNull()),
                )

                val res = try {
                    api.http.newCall(builder.build()).execute()
                } catch (e: IOException) {
                    writeError(out, 502, "The App did not answer: ${e.message ?: "network error"}")
                    return
                }

                res.use { r ->
                    out.write("HTTP/1.1 ${r.code} ${reason(r.code)}\r\n".toByteArray())
                    out.write("Set-Cookie: $COOKIE=$nonce; Path=/; HttpOnly; SameSite=Strict\r\n".toByteArray())
                    for ((name, values) in r.headers.toMultimap()) {
                        when (name.lowercase()) {
                            "transfer-encoding", "content-length", "connection" -> continue
                            else -> values.forEach { out.write("$name: $it\r\n".toByteArray()) }
                        }
                    }
                    out.write("Transfer-Encoding: chunked\r\nConnection: close\r\n\r\n".toByteArray())
                    if (method != "HEAD") {
                        val stream: InputStream? = r.body?.byteStream()
                        stream?.use { ins ->
                            val buf = ByteArray(16 * 1024)
                            while (true) {
                                val n = ins.read(buf)
                                if (n < 0) break
                                if (n == 0) continue
                                out.write("${n.toString(16)}\r\n".toByteArray())
                                out.write(buf, 0, n)
                                out.write("\r\n".toByteArray())
                                out.flush()
                            }
                        }
                    }
                    out.write("0\r\n\r\n".toByteArray())
                    out.flush()
                }
            } catch (e: IOException) {
                runCatching { writeError(out, 502, e.message ?: "The App did not answer") }
            } finally {
                runCatching { out.flush() }
            }
        }
    }

    /**
     * A WebSocket the App's page opens. The handshake goes to the App proxy with the same
     * headers an ordinary request gets (the Bench token and the ticket, never the gateway's
     * cookie), and once the proxy answers 101 the gateway hands the proxy's head to the page
     * and copies bytes both ways until either side closes. The frames themselves are not read
     * or changed: the page and the App speak WebSocket to each other through this pipe.
     */
    private fun carryWebSocket(
        client: Socket,
        input: InputStream,
        out: BufferedOutputStream,
        method: String,
        path: String,
        headers: List<Pair<String, String>>,
    ) {
        val base = java.net.URI(api.config.baseUrl)
        val secure = base.scheme.equals("https", true) || base.scheme.equals("wss", true)
        val host = base.host ?: run { writeError(out, 502, "The Bench address has no host"); return }
        val port = if (base.port > 0) base.port else if (secure) 443 else 80
        val target = (base.rawPath ?: "").trimEnd('/') + path

        val upstream: Socket = try {
            if (secure) {
                val tls = javax.net.ssl.SSLSocketFactory.getDefault().createSocket() as javax.net.ssl.SSLSocket
                // A plain SSLSocket checks the certificate chain but not the name on it.
                tls.sslParameters = tls.sslParameters.apply { endpointIdentificationAlgorithm = "HTTPS" }
                tls.connect(java.net.InetSocketAddress(host, port), 15_000)
                tls.startHandshake()
                tls
            } else {
                Socket().apply { connect(java.net.InetSocketAddress(host, port), 15_000) }
            }
        } catch (e: IOException) {
            writeError(out, 502, "The App did not answer: ${e.message ?: "network error"}")
            return
        }

        upstream.use { up ->
            up.soTimeout = 15_000
            val upIn = BufferedInputStream(up.getInputStream())
            val upOut = BufferedOutputStream(up.getOutputStream())
            val head = StringBuilder()
            head.append("$method $target HTTP/1.1\r\n")
            head.append("Host: ").append(if (base.port > 0) "$host:${base.port}" else host).append("\r\n")
            api.config.token?.let { head.append("Authorization: Bearer ").append(it).append("\r\n") }
            head.append("X-Bench-App-Ticket: ").append(ticket).append("\r\n")
            head.append("Connection: Upgrade\r\nUpgrade: websocket\r\n")
            for ((n, v) in headers) {
                when (n.lowercase()) {
                    // The gateway speaks for the page here: Bench's own credentials are set above
                    // and cannot be replaced by the page. The loopback Origin names this gateway,
                    // not a site, so it is not sent on.
                    "authorization", "x-bench-app-ticket", "origin", "content-length", "transfer-encoding",
                    "expect", "keep-alive", "proxy-connection" -> continue
                    else -> head.append(n).append(": ").append(v).append("\r\n")
                }
            }
            head.append("\r\n")
            upOut.write(head.toString().toByteArray())
            upOut.flush()

            // The proxy's answer head, line by line, so no frame bytes after it are lost.
            val status = readLine(upIn) ?: run { writeError(out, 502, "The App closed the connection"); return }
            val answer = ArrayList<String>()
            while (true) {
                val line = readLine(upIn) ?: break
                if (line.isEmpty()) break
                answer += line
            }
            val code = status.split(' ').getOrNull(1)?.toIntOrNull() ?: 0
            if (code != 101) {
                writeError(out, if (code in 400..599) code else 502, "The App did not take the live connection (it answered $status).")
                return
            }
            out.write("$status\r\n".toByteArray())
            answer.forEach { out.write("$it\r\n".toByteArray()) }
            out.write("\r\n".toByteArray())
            out.flush()

            // A live socket may be quiet for a long time; only a close ends it.
            client.soTimeout = 0
            up.soTimeout = 0
            val done = java.util.concurrent.CountDownLatch(1)
            pool.execute {
                try {
                    pump(upIn, out)
                } finally {
                    // The App side ended: end the page's side too.
                    runCatching { client.shutdownOutput() }
                    runCatching { client.close() }
                    done.countDown()
                }
            }
            try {
                pump(input, upOut)
            } finally {
                runCatching { up.close() }
                done.await(5, java.util.concurrent.TimeUnit.SECONDS)
            }
        }
    }

    /** Copies bytes as they arrive until the source ends or either socket fails. */
    private fun pump(from: InputStream, to: java.io.OutputStream) {
        val buf = ByteArray(16 * 1024)
        try {
            while (true) {
                val n = from.read(buf)
                if (n < 0) break
                if (n == 0) continue
                to.write(buf, 0, n)
                to.flush()
            }
        } catch (_: IOException) {
            // A closed socket on either side is the normal end of a live connection.
        }
    }

    companion object {
        const val COOKIE = "__bench_gateway"

        /** The gateway's nonce from a Cookie header, if the request carries it. */
        fun cookieNonce(header: String?): String? = header?.split(';')
            ?.map { it.trim() }
            ?.firstOrNull { it.startsWith("$COOKIE=") }
            ?.removePrefix("$COOKIE=")

        /** A Cookie header with the gateway's own cookie taken out. */
        fun withoutGatewayCookie(header: String): String = header.split(';')
            .map { it.trim() }
            .filter { it.isNotEmpty() && !it.startsWith("$COOKIE=") }
            .joinToString("; ")
    }

    /** The nonce, for tests that knock with the cookie. */
    internal val secret: String get() = nonce

    private fun writeError(out: BufferedOutputStream, code: Int, message: String) {
        val body = message.toByteArray()
        out.write("HTTP/1.1 $code ${reason(code)}\r\n".toByteArray())
        out.write("Content-Type: text/plain; charset=utf-8\r\n".toByteArray())
        out.write("Content-Length: ${body.size}\r\nConnection: close\r\n\r\n".toByteArray())
        out.write(body)
        out.flush()
    }

    private fun reason(code: Int): String = when (code) {
        200 -> "OK"
        204 -> "No Content"
        301 -> "Moved Permanently"
        302 -> "Found"
        304 -> "Not Modified"
        400 -> "Bad Request"
        401 -> "Unauthorized"
        403 -> "Forbidden"
        404 -> "Not Found"
        409 -> "Conflict"
        500 -> "Internal Server Error"
        501 -> "Not Implemented"
        101 -> "Switching Protocols"
        502 -> "Bad Gateway"
        else -> "Answer"
    }

    private fun readLine(input: InputStream): String? {
        val sb = StringBuilder()
        while (true) {
            val b = input.read()
            if (b < 0) return if (sb.isEmpty()) null else sb.toString()
            if (b == '\n'.code) return sb.toString().trimEnd('\r')
            sb.append(b.toChar())
            if (sb.length > 16 * 1024) throw IOException("Header line too long")
        }
    }

    private fun readExactly(input: InputStream, n: Long): ByteArray {
        if (n > 64L * 1024 * 1024) throw IOException("Body too large")
        val out = ByteArray(n.toInt())
        var at = 0
        while (at < out.size) {
            val got = input.read(out, at, out.size - at)
            if (got < 0) throw IOException("Request ended early")
            at += got
        }
        return out
    }

    private fun readChunked(input: InputStream): ByteArray {
        val out = java.io.ByteArrayOutputStream()
        while (true) {
            val sizeLine = readLine(input) ?: break
            val size = sizeLine.substringBefore(';').trim().toLongOrNull(16) ?: break
            if (size == 0L) {
                // Trailers, then the blank line.
                while (true) {
                    val l = readLine(input) ?: break
                    if (l.isEmpty()) break
                }
                break
            }
            out.write(readExactly(input, size))
            readLine(input)
        }
        return out.toByteArray()
    }
}
