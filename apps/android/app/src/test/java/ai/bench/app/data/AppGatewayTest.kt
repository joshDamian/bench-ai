package ai.bench.app.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.BufferedReader
import java.io.Closeable
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.URL
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.concurrent.thread

/**
 * The App frame's gateway, end to end over real sockets: an ordinary HTTP request from the
 * WebView arrives at the Bench native App route with the token and the ticket, and its
 * answer comes back with the App's own headers and cookies.
 */
class AppGatewayTest {
    /** What Bench's native App route looked like on this request. */
    data class Seen(val method: String, val path: String, val authorization: String, val ticket: String, val body: String, val cookie: String = "")

    /** A stand-in for the Bench server, on a raw socket (the Android test jar has no HttpServer). */
    private class FakeServer : Closeable {
        val seen = CopyOnWriteArrayList<Seen>()
        private val listener = ServerSocket(0, 20, InetAddress.getByName("127.0.0.1"))
        private val worker = thread(isDaemon = true) {
            while (!listener.isClosed) {
                val s = runCatching { listener.accept() }.getOrNull() ?: continue
                runCatching { handle(s) }
                runCatching { s.close() }
            }
        }

        val port: Int get() = listener.localPort

        private fun handle(s: Socket) {
            val input = s.getInputStream().bufferedReader()
            val start = input.readLine() ?: return
            val method = start.substringBefore(' ')
            val path = start.split(' ')[1]
            var length = 0
            var auth = ""
            var ticket = ""
            var cookie = ""
            while (true) {
                val line = input.readLine() ?: break
                if (line.isEmpty()) break
                val name = line.substringBefore(':').lowercase()
                val value = line.substringAfter(':', "").trim()
                when (name) {
                    "content-length" -> length = value.toIntOrNull() ?: 0
                    "authorization" -> auth = value
                    "x-bench-app-ticket" -> ticket = value
                    "cookie" -> cookie = value
                }
            }
            val body = CharArray(length).also { var at = 0; while (at < length) { val n = input.read(it, at, length - at); if (n < 0) break; at += n } }.concatToString()
            seen += Seen(method, path, auth, ticket, body, cookie)
            s.getOutputStream().write(
                ("HTTP/1.1 201 Created\r\nContent-Type: text/plain\r\nSet-Cookie: app_session=abc; Path=/\r\n" +
                    "X-App: azza\r\nContent-Length: 4\r\nConnection: close\r\n\r\npong").toByteArray(),
            )
            s.getOutputStream().flush()
        }

        override fun close() {
            runCatching { listener.close() }
            worker.join(2000)
        }
    }

    @Test fun carriesARequestToTheNativeRoute() {
        val fake = FakeServer()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            val conn = URL(gateway.url("/echo?x=1")).openConnection() as HttpURLConnection
            conn.requestMethod = "POST"
            conn.doOutput = true
            conn.setRequestProperty("Content-Type", "text/plain")
            conn.outputStream.use { it.write("hello".toByteArray()) }
            assertEquals(201, conn.responseCode)
            assertEquals("pong", conn.inputStream.bufferedReader().readText())
            assertEquals("azza", conn.getHeaderField("X-App"))
            assertEquals("app_session=abc; Path=/", conn.getHeaderField("Set-Cookie"))

            assertEquals(1, fake.seen.size)
            val req = fake.seen[0]
            assertEquals("POST", req.method)
            assertEquals("/api/v1/units/u1/app/echo?x=1", req.path)
            assertEquals("Bearer tok", req.authorization)
            assertEquals("t0k", req.ticket)
            assertEquals("hello", req.body)
            // HttpURLConnection shows only the last Set-Cookie, so read the gateway's own
            // admission cookie off a raw socket.
            Socket("127.0.0.1", gateway.port).use { raw ->
                val path = gateway.url("/").removePrefix("http://127.0.0.1:${gateway.port}")
                raw.getOutputStream().write("GET $path HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n".toByteArray())
                val head = BufferedReader(InputStreamReader(raw.getInputStream())).lineSequence().takeWhile { it.isNotEmpty() }.toList()
                assertTrue("the gateway sets its admission cookie: $head",
                    head.any { it.startsWith("Set-Cookie: ${AppGateway.COOKIE}=${gateway.secret};") && "HttpOnly" in it })
            }
        } finally {
            gateway.close()
            fake.close()
        }
    }

    @Test fun aPageCannotReplaceTheTokenOrTheTicket() {
        val fake = FakeServer()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            val conn = URL(gateway.url("/echo")).openConnection() as HttpURLConnection
            conn.setRequestProperty("Authorization", "Bearer page")
            conn.setRequestProperty("X-Bench-App-Ticket", "forged")
            assertEquals(201, conn.responseCode)
            val req = fake.seen.single()
            assertEquals("Bearer tok", req.authorization)
            assertEquals("t0k", req.ticket)
        } finally {
            gateway.close()
            fake.close()
        }
    }

    @Test fun refusesAPathOutsideItsNonce() {
        val fake = FakeServer()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            val conn = URL("http://127.0.0.1:${gateway.port}/somewhere/else").openConnection() as HttpURLConnection
            assertEquals(404, conn.responseCode)
            assertTrue(fake.seen.isEmpty())
        } finally {
            gateway.close()
            fake.close()
        }
    }

    @Test fun servesTheAppsAbsolutePathsBehindItsCookie() {
        val fake = FakeServer()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            val conn = URL("http://127.0.0.1:${gateway.port}/app.css?v=2").openConnection() as HttpURLConnection
            conn.setRequestProperty("Cookie", "theme=dark; ${AppGateway.COOKIE}=${gateway.secret}; other=1")
            assertEquals(201, conn.responseCode)
            val req = fake.seen.single()
            assertEquals("/api/v1/units/u1/app/app.css?v=2", req.path)
            assertEquals("the gateway's cookie never reaches the App", "theme=dark; other=1", req.cookie)
        } finally {
            gateway.close()
            fake.close()
        }
    }

    @Test fun aGuessedCookieIsNotEnough() {
        val fake = FakeServer()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            val conn = URL("http://127.0.0.1:${gateway.port}/app.css").openConnection() as HttpURLConnection
            conn.setRequestProperty("Cookie", "${AppGateway.COOKIE}=guess")
            assertEquals(404, conn.responseCode)
            assertTrue(fake.seen.isEmpty())
        } finally {
            gateway.close()
            fake.close()
        }
    }

    /** What the App proxy saw on a WebSocket handshake. */
    data class Handshake(val path: String, val authorization: String, val ticket: String, val cookie: String, val origin: String)

    /**
     * A stand-in for Bench's App proxy that speaks WebSocket on a raw socket: it answers the
     * handshake with 101 (or refuses with [refuse]) and echoes every text and binary message,
     * and answers a close with a close.
     */
    private class FakeSocketProxy(private val refuse: Int = 0) : Closeable {
        val seen = CopyOnWriteArrayList<Handshake>()
        /** Set when the proxy has answered the page's close, so the pipe ran to the end. */
        val closedCleanly = java.util.concurrent.CountDownLatch(1)
        private val listener = ServerSocket(0, 20, InetAddress.getByName("127.0.0.1"))
        private val acceptor = thread(isDaemon = true) {
            while (!listener.isClosed) {
                val s = runCatching { listener.accept() }.getOrNull() ?: continue
                thread(isDaemon = true) { s.use { runCatching { handle(it) } } }
            }
        }

        val port: Int get() = listener.localPort

        private fun line(input: java.io.InputStream): String? {
            val sb = StringBuilder()
            while (true) {
                val b = input.read()
                if (b < 0) return null
                if (b == '\n'.code) return sb.toString().trimEnd('\r')
                sb.append(b.toChar())
            }
        }

        private fun handle(s: Socket) {
            val input = java.io.BufferedInputStream(s.getInputStream())
            val out = s.getOutputStream()
            val start = line(input) ?: return
            val headers = HashMap<String, String>()
            while (true) {
                val l = line(input) ?: return
                if (l.isEmpty()) break
                headers[l.substringBefore(':').trim().lowercase()] = l.substringAfter(':', "").trim()
            }
            seen += Handshake(start.split(' ')[1], headers["authorization"].orEmpty(), headers["x-bench-app-ticket"].orEmpty(),
                headers["cookie"].orEmpty(), headers["origin"].orEmpty())
            if (refuse != 0) {
                out.write("HTTP/1.1 $refuse Refused\r\nContent-Length: 2\r\nConnection: close\r\n\r\nno".toByteArray())
                return
            }
            assertEquals("websocket", headers["upgrade"]?.lowercase())
            val key = headers["sec-websocket-key"] ?: return
            val accept = java.util.Base64.getEncoder().encodeToString(
                java.security.MessageDigest.getInstance("SHA-1").digest((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").toByteArray()),
            )
            out.write("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: $accept\r\n\r\n".toByteArray())
            out.flush()
            val data = java.io.DataInputStream(input)
            while (true) {
                val b0 = data.read()
                if (b0 < 0) return
                val b1 = data.readUnsignedByte()
                val opcode = b0 and 0x0f
                var len = (b1 and 0x7f).toLong()
                if (len == 126L) len = data.readUnsignedShort().toLong() else if (len == 127L) len = data.readLong()
                val mask = ByteArray(4).also { if (b1 and 0x80 != 0) data.readFully(it) }
                val payload = ByteArray(len.toInt()).also { data.readFully(it) }
                if (b1 and 0x80 != 0) for (i in payload.indices) payload[i] = (payload[i].toInt() xor mask[i % 4].toInt()).toByte()
                // A server's frames go out unmasked, with the same opcode: an echo.
                val frame = java.io.ByteArrayOutputStream()
                frame.write(0x80 or opcode)
                when {
                    payload.size < 126 -> frame.write(payload.size)
                    payload.size < 65536 -> { frame.write(126); frame.write(payload.size shr 8); frame.write(payload.size and 0xff) }
                    else -> { frame.write(127); frame.write(java.nio.ByteBuffer.allocate(8).putLong(payload.size.toLong()).array()) }
                }
                frame.write(payload)
                out.write(frame.toByteArray())
                out.flush()
                if (opcode == 8) {
                    closedCleanly.countDown()
                    return
                }
            }
        }

        override fun close() {
            runCatching { listener.close() }
            acceptor.join(2000)
        }
    }

    /** Everything an OkHttp WebSocket reports, in order, for a test to wait on. */
    private class Events : okhttp3.WebSocketListener() {
        val queue = java.util.concurrent.LinkedBlockingQueue<Any>()
        override fun onOpen(webSocket: okhttp3.WebSocket, response: okhttp3.Response) { queue += "open ${response.code}" }
        override fun onMessage(webSocket: okhttp3.WebSocket, text: String) { queue += "text $text" }
        override fun onMessage(webSocket: okhttp3.WebSocket, bytes: okio.ByteString) { queue += bytes }
        override fun onClosing(webSocket: okhttp3.WebSocket, code: Int, reason: String) { queue += "closing $code $reason" }
        override fun onClosed(webSocket: okhttp3.WebSocket, code: Int, reason: String) { queue += "closed $code $reason" }
        override fun onFailure(webSocket: okhttp3.WebSocket, t: Throwable, response: okhttp3.Response?) { queue += "failed ${response?.code ?: 0}" }
        fun next(): Any = queue.poll(10, java.util.concurrent.TimeUnit.SECONDS) ?: "nothing within 10 seconds"
    }

    private val client = okhttp3.OkHttpClient()

    @Test fun carriesAWebSocketBothWaysAndClosesCleanly() {
        val fake = FakeSocketProxy()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            val events = Events()
            val ws = client.newWebSocket(
                okhttp3.Request.Builder().url(gateway.url("/live?x=1"))
                    .header("Cookie", "theme=dark")
                    .header("Origin", "http://127.0.0.1:${gateway.port}")
                    // A page cannot put its own Authorization in place of Bench's token.
                    .header("Authorization", "Bearer page")
                    .build(),
                events,
            )
            assertEquals("open 101", events.next())

            ws.send("hello through the gateway")
            assertEquals("text hello through the gateway", events.next())

            // Binary, every byte value, long enough to need the 16-bit length form.
            val bytes = ByteArray(70_000) { (it % 256).toByte() }
            ws.send(okio.ByteString.of(*bytes))
            assertEquals(okio.ByteString.of(*bytes), events.next())

            // And again after the big one, so the pipe is still in step.
            ws.send("second")
            assertEquals("text second", events.next())

            ws.close(1000, "bye")
            assertEquals("closing 1000 bye", events.next())
            assertEquals("closed 1000 bye", events.next())
            assertTrue("the App proxy answered the close", fake.closedCleanly.await(5, java.util.concurrent.TimeUnit.SECONDS))

            val hs = fake.seen.single()
            assertEquals("/api/v1/units/u1/app/live?x=1", hs.path)
            assertEquals("Bearer tok", hs.authorization)
            assertEquals("t0k", hs.ticket)
            assertEquals("theme=dark", hs.cookie)
            assertEquals("the loopback origin is not sent on", "", hs.origin)
        } finally {
            gateway.close()
            fake.close()
        }
    }

    @Test fun aWebSocketOnAnAbsolutePathNeedsTheGatewayCookie() {
        val fake = FakeSocketProxy()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            val bare = Events()
            client.newWebSocket(okhttp3.Request.Builder().url("http://127.0.0.1:${gateway.port}/live").build(), bare)
            assertEquals("failed 404", bare.next())

            val guessed = Events()
            client.newWebSocket(
                okhttp3.Request.Builder().url("http://127.0.0.1:${gateway.port}/live")
                    .header("Cookie", "${AppGateway.COOKIE}=guess").build(),
                guessed,
            )
            assertEquals("failed 404", guessed.next())
            assertTrue("the App proxy is never reached without the cookie", fake.seen.isEmpty())

            val admitted = Events()
            val ws = client.newWebSocket(
                okhttp3.Request.Builder().url("http://127.0.0.1:${gateway.port}/live")
                    .header("Cookie", "a=1; ${AppGateway.COOKIE}=${gateway.secret}").build(),
                admitted,
            )
            assertEquals("open 101", admitted.next())
            ws.send("ok")
            assertEquals("text ok", admitted.next())
            ws.close(1000, "")
            val hs = fake.seen.single()
            assertEquals("/api/v1/units/u1/app/live", hs.path)
            assertEquals("the gateway's cookie never reaches the App", "a=1", hs.cookie)
        } finally {
            gateway.close()
            fake.close()
        }
    }

    @Test fun aRefusedHandshakeComesBackAsARefusal() {
        val fake = FakeSocketProxy(refuse = 403)
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            val events = Events()
            client.newWebSocket(okhttp3.Request.Builder().url(gateway.url("/live")).build(), events)
            assertEquals("failed 403", events.next())
            assertEquals(1, fake.seen.size)
        } finally {
            gateway.close()
            fake.close()
        }
    }

    @Test fun aPortOfItsOwnPerGateway() {
        val fake = FakeServer()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val a = AppGateway(api, "u1", "vault", "t1")
        val b = AppGateway(api, "u1", "vault", "t2")
        try {
            assertTrue(a.port > 0)
            assertTrue(a.port != b.port)
            assertTrue(a.url("/").startsWith("http://127.0.0.1:${a.port}/"))
        } finally {
            a.close(); b.close(); fake.close()
        }
    }
}
