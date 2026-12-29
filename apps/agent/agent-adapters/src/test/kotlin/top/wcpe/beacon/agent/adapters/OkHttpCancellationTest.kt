package top.wcpe.beacon.agent.adapters

import com.sun.net.httpserver.HttpServer
import top.wcpe.beacon.agent.core.transport.HttpCancellation
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.HttpResponse
import top.wcpe.beacon.agent.core.transport.StreamEvent
import top.wcpe.beacon.agent.core.transport.StreamListener
import top.wcpe.beacon.agent.core.transport.StreamRequest
import java.io.IOException
import java.net.InetSocketAddress
import java.util.concurrent.CountDownLatch
import java.util.concurrent.ExecutionException
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertIs
import kotlin.test.assertTrue

class OkHttpCancellationTest {
    private val server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
    private val executor = Executors.newFixedThreadPool(3)
    private val transport = OkHttpTransport()
    private val releasePoll = CountDownLatch(1)
    private val received = AtomicInteger()

    init {
        server.executor = executor
        server.createContext("/ready") { exchange ->
            received.incrementAndGet()
            val bytes = "ok".toByteArray()
            exchange.sendResponseHeaders(200, bytes.size.toLong())
            exchange.responseBody.use { it.write(bytes) }
        }
        server.start()
    }

    @AfterTest
    fun cleanup() {
        releasePoll.countDown()
        server.stop(0)
        executor.shutdownNow()
    }

    @Test
    fun `长轮询在服务端挂起后可立即取消且独立请求仍能完成`() {
        val started = CountDownLatch(1)
        server.createContext("/poll") { exchange ->
            try {
                started.countDown()
                releasePoll.await(30, TimeUnit.SECONDS)
            } finally {
                exchange.close()
            }
        }
        val cancellation = HttpCancellation()
        val poll = executor.submit<HttpResponse> { transport.execute(request("/poll", cancellation)) }
        assertTrue(started.await(10, TimeUnit.SECONDS), "长轮询未到达本机服务器")

        // 保持原请求挂起，确认客户端能在读超时之前自行退出，且复用同一传输实例不受影响。
        executor.submit { cancellation.cancel() }.get(3, TimeUnit.SECONDS)
        val failure = assertFailsWith<ExecutionException> { poll.get(3, TimeUnit.SECONDS) }
        assertIs<IOException>(failure.cause)
        val independent = transport.execute(request("/ready"))
        assertEquals(200, independent.statusCode)
        assertEquals("ok", independent.body)
        assertEquals(1, received.get())
    }

    @Test
    fun `执行前已取消的请求不能发到服务器`() {
        val cancellation = HttpCancellation()
        cancellation.cancel()
        assertFailsWith<IOException> { transport.execute(request("/ready", cancellation)) }
        assertEquals(0, received.get())
    }

    @Test
    fun `推送流保活期间取消应结束在途读取`() {
        val opened = CountDownLatch(1)
        val cancelled = HttpCancellation()
        val closed = CountDownLatch(1)
        server.createContext("/stream") { exchange ->
            exchange.responseHeaders.add("Content-Type", "text/event-stream")
            exchange.sendResponseHeaders(200, 0)
            exchange.responseBody.use { stream ->
                stream.write(": alive\n\n".toByteArray())
                stream.flush()
                releasePoll.await(20, TimeUnit.SECONDS)
            }
        }
        val listener =
            object : StreamListener {
                override fun onOpen() = opened.countDown()

                override fun onEvent(event: StreamEvent) = Unit

                override fun onClosed(error: Throwable?) = closed.countDown()
            }
        val request = StreamRequest(request("/stream").url, emptyMap(), 30000, cancelled)
        val job = executor.submit { OkHttpStreamTransport().open(request, listener) }
        assertTrue(opened.await(10, TimeUnit.SECONDS))
        cancelled.cancel()
        assertTrue(closed.await(3, TimeUnit.SECONDS))
        job.get(3, TimeUnit.SECONDS)
        assertEquals(1L, releasePoll.count)
    }

    private fun request(
        path: String,
        cancellation: HttpCancellation? = null,
    ) = HttpRequest(
        method = "GET",
        url = "http://127.0.0.1:${server.address.port}$path",
        headers = emptyMap(),
        body = null,
        readTimeoutMs = 30_000L,
        cancellation = cancellation,
    )
}
