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

    @Test fun saysPlainlyThatAWebSocketIsNotCarried() {
        val fake = FakeServer()
        val api = BenchApi(ServerConfig("http://127.0.0.1:${fake.port}", "tok"))
        val gateway = AppGateway(api, "u1", "vault", "t0k")
        try {
            gateway.start()
            Socket(InetAddress.getByName("127.0.0.1"), gateway.port).use { s ->
                s.getOutputStream().write(
                    ("GET ${gateway.url("/ws")} HTTP/1.1\r\nHost: 127.0.0.1\r\n" +
                        "Upgrade: websocket\r\nConnection: Upgrade\r\n\r\n").toByteArray(),
                )
                val reader = BufferedReader(InputStreamReader(s.getInputStream()))
                assertEquals("HTTP/1.1 501 Not Implemented", reader.readLine())
                val headers = generateSequence { reader.readLine() }.takeWhile { it.isNotEmpty() }.toList()
                assertTrue(headers.any { it.startsWith("Content-Length:") })
                assertTrue(reader.readLine().orEmpty().contains("WebSocket"))
                assertTrue(fake.seen.isEmpty())
            }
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
