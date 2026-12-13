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
 * would see the method and path but not the body.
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
                        "host", "connection", "accept-encoding" -> Unit
                        "cookie" -> {
                            if (cookieNonce(value) != null) gatewayCookie = cookieNonce(value)
                            // The App's own cookies go on; the gateway's does not.
                            val kept = withoutGatewayCookie(value)
                            if (kept.isNotEmpty()) headers += name to kept
                        }
                        else -> headers += name to value
                    }
                }
                if (upgrade?.contains("websocket", true) == true) {
                    // WebSockets are the one thing this frame does not carry; say so plainly.
                    writeError(out, 501, "This App uses a WebSocket, which the native frame does not carry yet. Open it in a browser.")
                    return
                }

                val body: ByteArray = when {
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
