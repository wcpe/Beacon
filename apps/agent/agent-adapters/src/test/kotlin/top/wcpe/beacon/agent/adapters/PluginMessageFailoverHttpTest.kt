package top.wcpe.beacon.agent.adapters

import com.sun.net.httpserver.HttpServer
import org.junit.jupiter.api.io.TempDir
import top.wcpe.beacon.agent.adapters.testutil.RecordingPlatformAdapter
import top.wcpe.beacon.agent.adapters.testutil.TestFixtures
import top.wcpe.beacon.agent.core.AgentAssembly
import top.wcpe.beacon.agent.core.AssemblyHooks
import top.wcpe.beacon.agent.core.ConfigContext
import top.wcpe.beacon.agent.core.TransportConfig
import top.wcpe.beacon.agent.core.api.EffectiveConfigView
import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.client.MessagePollOutcome
import top.wcpe.beacon.agent.core.client.pollMessages
import top.wcpe.beacon.agent.core.config.EffectiveConfigStore
import top.wcpe.beacon.agent.core.messaging.MessagingSettings
import top.wcpe.beacon.agent.core.messaging.PluginMessageLink
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import java.io.File
import java.net.InetSocketAddress
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertTrue

/** 仅使用回环临时端口。真实 OkHttp、编解码器和 Agent 消息运行时之间只替换玩家连接及任务时钟。 */
class PluginMessageFailoverHttpTest {
    @Test
    fun `连接中断与服务端明确应答分开判定且同一客户端可以恢复`() {
        Loopback().use { server ->
            val client = BeaconApiClient(OkHttpTransport(), KotlinxJsonCodec(), server.settings)
            val identity = TestFixtures.identity().copy(namespace = "test", serverId = "sample-green")

            fun poll() = client.pollMessages(identity, waitSec = 0, max = 1)

            assertIs<MessagePollOutcome.Empty>(poll())
            server.disconnect()
            assertTrue(assertIs<MessagePollOutcome.Failed>(poll()).unavailable)
            server.restore()
            for (status in listOf(503, 403)) {
                server.pollStatus.set(status)
                val failure = assertIs<MessagePollOutcome.Failed>(poll())
                assertFalse(failure.unavailable)
                assertTrue(failure.reason.contains(status.toString()))
            }
            server.pollStatus.set(204)
            assertIs<MessagePollOutcome.Empty>(poll())
        }
    }

    @Test
    fun `双端注册后真实断连走玩家通道一次且恢复后返回 HTTP 并遵守拒绝`(
        @TempDir root: File,
    ) {
        Loopback().use { server ->
            val paper = MemoryLink("sample-green")
            val proxy = MemoryLink("test-proxy")
            paper.remote = proxy
            proxy.remote = paper
            Endpoint(server, root, paper, "bukkit").use { backend ->
                Endpoint(server, root, proxy, "bungee").use { gateway ->
                    val received = mutableListOf<Any?>()
                    backend.poll()
                    gateway.poll()
                    gateway.messaging.on("test-route") { received.add(it.payload()) }
                    backend.send("before")
                    assertEquals(1, server.sends.get())
                    assertEquals(0, paper.sent)

                    server.disconnect()
                    backend.poll()
                    gateway.poll()
                    assertTrue(backend.messaging.isAvailable)
                    backend.send("offline")
                    gateway.tasks.message()
                    assertEquals(listOf<Any?>("offline"), received)
                    assertEquals(1, paper.sent)

                    server.restore()
                    backend.poll()
                    gateway.poll()
                    backend.send("after")
                    assertEquals(2, server.sends.get())
                    assertEquals(1, paper.sent)

                    val cached = backend.messaging
                    server.pollStatus.set(403)
                    backend.poll()
                    assertFalse(cached.isAvailable)
                    assertFailsWith<IllegalStateException> { cached.send(proxy.name, "test-route", "denied") }
                    assertEquals(1, paper.sent)
                }
            }
        }
    }

    private class Endpoint(
        server: Loopback,
        root: File,
        private val link: MemoryLink,
        role: String,
    ) : AutoCloseable {
        private val folder = root.resolve("plugins/${link.name}").apply { mkdirs() }
        val tasks = Tasks(folder)
        private val store = EffectiveConfigStore()

        init {
            folder.resolve("plugin-message.properties").writeText(
                """
                enabled=true
                namespace=test
                server-id=${link.name}
                types=test-route
                peer.${link.remote.name}=BEACON_PM_TEST_HTTP_LINK
                """.trimIndent(),
            )
        }

        private val agent =
            AgentAssembly.assemble(
                identity = TestFixtures.identity().copy(namespace = "test", serverId = link.name, role = role),
                settings = server.settings,
                rawAdapter = tasks,
                transport = TransportConfig(OkHttpTransport(), KotlinxJsonCodec()),
                config = ConfigContext(store, EffectiveConfigView(store)),
                hooks = AssemblyHooks(pluginMessageLink = link),
            )
        val messaging get() = agent.beaconAgent.messaging()

        init {
            // 只触发注册成功后的消息组件，不运行文件同步、指标或其他控制面循环。
            agent.messaging.messagingRuntime.start()
        }

        fun poll() = tasks.poll()

        fun send(payload: String) {
            messaging.send(link.remote.name, "test-route", payload)
            tasks.message()
        }

        override fun close() {
            agent.messaging.messagingRuntime.stop()
            agent.lifecycle.shutdown()
        }
    }

    /** 长轮询每轮只安排一次续期，允许测试显式驱动后入队的业务消息，无需 sleep。 */
    private class Tasks(folder: File) : PlatformAdapter by RecordingPlatformAdapter(folder) {
        private val pending = ArrayDeque<() -> Unit>()

        override fun runAsync(task: () -> Unit) {
            pending.addLast(task)
        }

        override fun runAsyncDelayed(
            delayMs: Long,
            task: () -> Unit,
        ) = runAsync(task)

        fun poll() {
            assertEquals(1, pending.size)
            pending.removeFirst().invoke()
        }

        fun message() {
            assertEquals(2, pending.size)
            pending.removeLast().invoke()
        }
    }

    private class MemoryLink(val name: String) : PluginMessageLink {
        lateinit var remote: MemoryLink
        var sent = 0
        private var receiver: ((String, ByteArray) -> Unit)? = null

        override fun open(receive: (String, ByteArray) -> Unit) {
            receiver = receive
        }

        override fun reachable(peer: String) = peer == remote.name && remote.receiver != null

        override fun send(
            peer: String,
            bytes: ByteArray,
        ): Boolean {
            if (!reachable(peer)) return false
            sent++
            checkNotNull(remote.receiver).invoke(name, bytes)
            return true
        }

        override fun close() {
            receiver = null
        }
    }

    private class Loopback : AutoCloseable {
        val pollStatus = AtomicInteger(204)
        val sends = AtomicInteger()
        private var http: HttpServer? = start(0)
        private val port = checkNotNull(http).address.port
        val settings =
            TestFixtures.settings().copy(
                endpoints = listOf("http://127.0.0.1:$port"),
                messaging = MessagingSettings(enabled = true, rpcTimeoutMs = 5000),
            )

        fun disconnect() {
            http?.stop(0)
            http = null
        }

        fun restore() {
            check(http == null)
            http = start(port)
        }

        override fun close() = disconnect()

        private fun start(port: Int): HttpServer =
            HttpServer.create(InetSocketAddress("127.0.0.1", port), 0).apply {
                createContext("/beacon/v2/agent/messages/poll") { exchange ->
                    exchange.requestBody.use { it.readBytes() }
                    exchange.sendResponseHeaders(pollStatus.get(), -1)
                    exchange.close()
                }
                createContext("/beacon/v2/agent/messages/send") { exchange ->
                    exchange.requestBody.use { it.readBytes() }
                    sends.incrementAndGet()
                    val body = """{"status":"accepted"}""".toByteArray()
                    exchange.sendResponseHeaders(200, body.size.toLong())
                    exchange.responseBody.use { it.write(body) }
                }
                start()
            }
    }
}
