package top.wcpe.beacon.agent.core.messaging

import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import top.wcpe.beacon.agent.core.settings.AgentSettings
import top.wcpe.beacon.agent.core.settings.BackoffSettings
import top.wcpe.beacon.agent.core.settings.FileTreeSettings
import top.wcpe.beacon.agent.core.settings.OverrideSettings
import top.wcpe.beacon.agent.core.testsupport.ManualAsyncAdapter
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.HttpResponse
import top.wcpe.beacon.agent.core.transport.HttpTransport
import top.wcpe.beacon.agent.core.transport.JsonCodec
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * 跨服消息长轮询协调器 [MessagePollCoordinator] 单测（FR-149 §4.2）。
 *
 * 覆盖：取回消息 → 分发到 on(type) 处理器 → 回执 delivered；无 handler 回执 failed；
 * 连接失败指数退避（下一轮入延迟队列，不刷屏）。用同步 runAsync 使首帧确定性发生，第二次 poll 置 down 令循环停在延迟队列。
 */
class MessagePollCoordinatorTest {
    private val adapter = ManualAsyncAdapter()

    /** 前两轮在响应解析时抛异常，第三轮恢复，第四轮再次抛异常以验证成功后退避复位。 */
    private class EscapingPollTransport : HttpTransport {
        val pollCalls = AtomicInteger(0)

        override fun execute(request: HttpRequest): HttpResponse =
            when {
                request.url.endsWith("/messages/poll") ->
                    when (pollCalls.incrementAndGet()) {
                        1, 2, 4 -> HttpResponse(200, "poll-throws")
                        3 -> HttpResponse(204, "")
                        else -> error("测试不应继续轮询")
                    }

                else -> HttpResponse(200, "ack-ok")
            }
    }

    private class ThrowingPollCodec : JsonCodec {
        override fun encode(value: Any?): String = "enc"

        override fun decode(json: String): Any? {
            if (json == "poll-throws") error("模拟响应解析异常")
            return emptyMap<String, Any?>()
        }
    }

    /** 假控制面：poll 首次返消息、之后 down（停循环）；ack 恒 200 并捕获回执报文。 */
    private class MsgFakeTransport : HttpTransport {
        val pollCalls = AtomicInteger(0)
        val ackCalls = AtomicInteger(0)

        override fun execute(request: HttpRequest): HttpResponse =
            when {
                request.url.endsWith("/messages/poll") -> {
                    if (pollCalls.incrementAndGet() == 1) {
                        HttpResponse(200, "poll-msgs")
                    } else {
                        throw RuntimeException("模拟控制面不可达") // exec 吞为 null → Failed，循环退避入延迟队列
                    }
                }

                request.url.endsWith("/messages/ack") -> {
                    ackCalls.incrementAndGet()
                    HttpResponse(200, "ack-ok")
                }

                else -> HttpResponse(404, "")
            }
    }

    /** 阻塞首轮 poll，供测试在线程已进入请求后再 stop。 */
    private class BlockingPollTransport : HttpTransport {
        val pollStarted = CountDownLatch(1)
        val releasePoll = CountDownLatch(1)
        val ackCalls = AtomicInteger(0)

        override fun execute(request: HttpRequest): HttpResponse =
            when {
                request.url.endsWith("/messages/poll") -> {
                    request.cancellation?.bind(releasePoll::countDown)
                    pollStarted.countDown()
                    check(releasePoll.await(2, TimeUnit.SECONDS)) { "测试未及时释放 poll" }
                    HttpResponse(200, "poll-msgs")
                }

                request.url.endsWith("/messages/ack") -> {
                    ackCalls.incrementAndGet()
                    HttpResponse(200, "ack-ok")
                }

                else -> HttpResponse(404, "")
            }
    }

    /** 仅把立即异步任务放到独立线程，便于主测试线程控制在途 poll。 */
    private class ThreadedAdapter(
        private val delegate: ManualAsyncAdapter = ManualAsyncAdapter(),
    ) : PlatformAdapter by delegate {
        private val threads = mutableListOf<Thread>()

        override fun runAsync(task: () -> Unit) {
            Thread(task, "消息轮询停止测试").also { thread ->
                threads.add(thread)
                thread.start()
            }
        }

        fun awaitTasks() {
            threads.toList().forEach { it.join(2_000L) }
        }
    }

    /** 捕获 ack 报文、按 body 返回预置树的 codec；broadcast=true 时 poll 消息携带广播标记（FR-180）。 */
    private class MsgCodec(
        private val msgType: String,
        private val correlationId: String?,
        private val broadcast: Boolean = false,
    ) : JsonCodec {
        val lastAck = AtomicReference<Map<String, Any?>>(null)

        @Suppress("UNCHECKED_CAST")
        override fun encode(value: Any?): String {
            val map = value as? Map<String, Any?>
            if (map != null && map.containsKey("results")) lastAck.set(map)
            return "enc"
        }

        override fun decode(json: String): Any? =
            when (json) {
                "poll-msgs" -> {
                    val msg =
                        linkedMapOf<String, Any?>(
                            "messageId" to "m1",
                            "msgType" to msgType,
                            "sourceServerId" to "game-7",
                            "correlationId" to correlationId,
                            "payload" to mapOf("k" to "v"),
                            "createdAt" to "1970-01-01T00:00:00.001Z",
                        )
                    // 广播条携带 additive broadcast 标记（定向条不带，缺省 false）。
                    if (broadcast) msg["broadcast"] = true
                    mapOf("messages" to listOf(msg))
                }

                "ack-ok" -> mapOf("applied" to 1, "ignored" to 0)
                else -> emptyMap<String, Any?>()
            }
    }

    private fun bus(codec: JsonCodec): MessageBus =
        MessageBus(
            transport = NoopMessageTransport(),
            codec = codec,
            selfServerId = "lobby-1",
            settings = MessagingSettings(enabled = true, rpcTimeoutMs = 1000),
        ).also { it.start() }

    @Test
    fun `取回消息分发到 handler 并回执 delivered`() {
        val transport = MsgFakeTransport()
        // 单向消息（correlationId=null）：应路由到 on 处理器。
        val codec = MsgCodec(msgType = "evt", correlationId = null)
        val bus = bus(codec)
        var received: Any? = null
        bus.on("evt") { ctx -> received = ctx.payload() }

        val coord = MessagePollCoordinator(BeaconApiClient(transport, codec, settings()), identity(), adapter, bus)
        coord.configure(waitSec = 1, maxMessages = 10, retryDelayMs = 5000)
        coord.start()

        assertEquals(mapOf("k" to "v"), received, "消息应分发到 on(type) 处理器")
        assertEquals(1, transport.ackCalls.get(), "应回执一次")
        @Suppress("UNCHECKED_CAST")
        val results = transport.let { codec.lastAck.get()!!["results"] as List<Map<String, Any?>> }
        assertEquals("m1", results[0]["messageId"])
        assertEquals("delivered", results[0]["status"])
        // 第二次 poll down → 循环退避入延迟队列（不再同步递归）。
        assertTrue(adapter.delayedCount() >= 1, "连接失败后下一轮应入延迟队列")
    }

    @Test
    fun `广播标记消息经协调器传递并分发到 subscribe 处理器不入 on`() {
        val transport = MsgFakeTransport()
        // 广播消息（broadcast=true、correlationId=null）：协调器须把标记传入信封，deliverInbound 分流到 subscribe(topic) 表。
        val codec = MsgCodec(msgType = "chat.global", correlationId = null, broadcast = true)
        val bus = bus(codec)
        var onHit: Any? = null
        var topicHit: Any? = null
        bus.on("chat.global") { ctx -> onHit = ctx.payload() } // 定向表：不应命中
        bus.subscribe("chat.global") { message -> topicHit = message.payload } // 订阅表：应命中

        val coord = MessagePollCoordinator(BeaconApiClient(transport, codec, settings()), identity(), adapter, bus)
        coord.configure(waitSec = 1, maxMessages = 10, retryDelayMs = 5000)
        coord.start()

        assertEquals(mapOf("k" to "v"), topicHit, "广播应经协调器传递 broadcast 标记、分发到 subscribe 处理器")
        assertNull(onHit, "广播绝不应误入 on(type) 定向处理器")
        @Suppress("UNCHECKED_CAST")
        val results = codec.lastAck.get()!!["results"] as List<Map<String, Any?>>
        assertEquals("delivered", results[0]["status"], "命中订阅的广播应回执 delivered")
    }

    @Test
    fun `无 handler 的消息回执 failed`() {
        val transport = MsgFakeTransport()
        val codec = MsgCodec(msgType = "unknown", correlationId = null)
        val bus = bus(codec)

        val coord = MessagePollCoordinator(BeaconApiClient(transport, codec, settings()), identity(), adapter, bus)
        coord.configure(waitSec = 1, maxMessages = 10, retryDelayMs = 5000)
        coord.start()

        @Suppress("UNCHECKED_CAST")
        val results = codec.lastAck.get()!!["results"] as List<Map<String, Any?>>
        assertEquals("failed", results[0]["status"])
        assertEquals("no_handler_for_type", results[0]["reason"])
    }

    @Test
    fun `stop 后在途 poll 响应不得投递或回执`() {
        val transport = BlockingPollTransport()
        val codec = MsgCodec(msgType = "evt", correlationId = null)
        val bus = bus(codec)
        val threadedAdapter = ThreadedAdapter()
        val handled = AtomicInteger(0)
        bus.on("evt") { handled.incrementAndGet() }
        val coord = MessagePollCoordinator(BeaconApiClient(transport, codec, settings()), identity(), threadedAdapter, bus)

        coord.start()
        assertTrue(transport.pollStarted.await(2, TimeUnit.SECONDS), "首轮 poll 应已进入在途状态")
        coord.stop()
        assertEquals(0L, transport.releasePoll.count, "stop 应主动中止旧 HTTP 请求")
        threadedAdapter.awaitTasks()

        assertEquals(0, handled.get(), "stop 后返回的在途响应不得执行 handler")
        assertEquals(0, transport.ackCalls.get(), "stop 后返回的在途响应不得 ack")
    }

    @Test
    fun `轮询任务逃逸异常后保留轮询代并指数退避恢复`() {
        val transport = EscapingPollTransport()
        val codec = ThrowingPollCodec()
        val bus = bus(codec)
        val coord = MessagePollCoordinator(BeaconApiClient(transport, codec, settings()), identity(), adapter, bus)
        coord.configure(waitSec = 1, maxMessages = 10, retryDelayMs = 100)

        coord.start()

        assertEquals(1, transport.pollCalls.get())
        assertEquals(listOf(100L), adapter.delayedDelays, "逃逸异常后应按初始退避重试")
        assertTrue(adapter.errors.any { it.contains("自动恢复") }, "逃逸异常应记录自动恢复告警")

        adapter.drainOne()

        assertEquals(2, transport.pollCalls.get())
        assertEquals(listOf(100L, 200L), adapter.delayedDelays, "连续逃逸异常应指数退避")

        adapter.drainOne()

        assertEquals(4, transport.pollCalls.get(), "成功恢复后应继续续杯，且下一次异常仍能重新排队")
        assertEquals(listOf(100L, 200L, 100L), adapter.delayedDelays, "成功完成一轮后应重置退避")
    }

    @Test
    fun `停止后已排队的异常恢复任务不得重新启动轮询`() {
        val transport = EscapingPollTransport()
        val codec = ThrowingPollCodec()
        val bus = bus(codec)
        val coord = MessagePollCoordinator(BeaconApiClient(transport, codec, settings()), identity(), adapter, bus)
        coord.configure(waitSec = 1, maxMessages = 10, retryDelayMs = 100)

        coord.start()
        coord.stop()
        adapter.drainOne()

        assertEquals(1, transport.pollCalls.get(), "停止后不应执行已排队的恢复轮询")
        assertEquals(listOf(100L), adapter.delayedDelays)
    }

    private fun identity(): AgentIdentity =
        AgentIdentity(
            namespace = "prod",
            serverId = "lobby-1",
            role = "bukkit",
            groupHint = "area1",
            address = "127.0.0.1:25565",
            version = "1.0",
            capacity = 100,
            weight = 1,
            metadata = emptyMap(),
            identityId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
            bootId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
        )

    private fun settings(): AgentSettings =
        AgentSettings(
            endpoints = listOf("http://localhost:8848"),
            bootstrapToken = "tk",
            pollTimeoutMs = 50,
            requestTimeoutMs = 200,
            heartbeatFallbackMs = 100_000,
            backoff = BackoffSettings(initialMs = 1000, maxMs = 1000, multiplier = 1.0, jitterRatio = 0.0),
            snapshotEnabled = false,
            snapshotFileName = "snapshot.json",
            fileTree = FileTreeSettings(enabled = false, targetSubDir = "", appliedManifestFileName = "file-tree.applied.json"),
            override = OverrideSettings(commandWhitelist = emptySet(), backupDirName = "override-backup"),
        )
}

/** 测试用 no-op 传输：连接态恒真，出站与订阅均不动作（poll 协调器不经此出站）。 */
private class NoopMessageTransport : MessageTransport {
    override fun start() = Unit

    override fun close() = Unit

    override fun isConnected(): Boolean = true

    override fun sendToServer(
        serverId: String,
        rawJson: String,
    ) = Unit

    override fun publishTopic(
        topic: String,
        rawJson: String,
    ) = Unit

    override fun sendReply(
        replyChannel: String,
        rawJson: String,
    ) = Unit

    override fun subscribeServerInbox(onMessage: (String) -> Unit) = Unit

    override fun subscribeReplyInbox(
        replyChannel: String,
        onMessage: (String) -> Unit,
    ) = Unit

    override fun subscribeTopic(
        topic: String,
        onMessage: (String) -> Unit,
    ) = Unit

    override fun unsubscribeTopic(topic: String) = Unit
}
