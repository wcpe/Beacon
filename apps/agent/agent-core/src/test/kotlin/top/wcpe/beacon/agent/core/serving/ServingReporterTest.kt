package top.wcpe.beacon.agent.core.serving

import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.config.ConfigApplier
import top.wcpe.beacon.agent.core.config.EffectiveConfigStore
import top.wcpe.beacon.agent.core.lifecycle.AgentLifecycle
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import top.wcpe.beacon.agent.core.testutil.ThreadPoolPlatformAdapter
import top.wcpe.beacon.agent.core.testutil.declarationIdentity
import top.wcpe.beacon.agent.core.testutil.declarationSettings
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.HttpResponse
import top.wcpe.beacon.agent.core.transport.HttpTransport
import top.wcpe.beacon.agent.core.transport.JsonCodec
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ServingReporterTest {
    private val identity = declarationIdentity()
    private val settings = declarationSettings()
    private val async = ThreadPoolPlatformAdapter()
    private val tasks = ArrayDeque<() -> Unit>()
    private val warnings = mutableListOf<String>()
    private val adapter =
        object : PlatformAdapter by async {
            override fun runAsync(task: () -> Unit) {
                tasks.addLast(task)
            }

            override fun runAsyncDelayed(
                delayMs: Long,
                task: () -> Unit,
            ) {
                tasks.addLast(task)
            }

            override fun warn(msg: String) {
                warnings.add(msg)
            }
        }
    private val store = EffectiveConfigStore()
    private val sent = mutableListOf<Map<*, *>>()
    private var instruction = ""
    private var stale = false
    private var status = 200
    private var duringRequest: (HttpRequest) -> Unit = {}
    private val codec =
        object : JsonCodec {
            override fun encode(value: Any?): String {
                sent.add(value as Map<*, *>)
                return "report"
            }

            override fun decode(json: String): Any =
                mapOf(
                    "runId" to sent.last()["runId"],
                    "sequence" to if (stale) 0L else sent.last()["sequence"],
                    "draining" to instruction.isNotEmpty(),
                    "operationId" to instruction,
                )
        }
    private val transport =
        object : HttpTransport {
            override fun execute(request: HttpRequest): HttpResponse {
                assertTrue(request.url.endsWith("/beacon/v2/agent/serving/report"))
                assertEquals(identity.identityId, request.headers["X-Beacon-Identity"])
                assertEquals(identity.bootId, request.headers["X-Beacon-Boot"])
                assertEquals(settings.bootstrapToken, request.headers["X-Beacon-Token"])
                duringRequest(request)
                return HttpResponse(status, "receipt")
            }
        }
    private val client = BeaconApiClient(transport, codec, settings)
    private val lifecycle = AgentLifecycle(identity, settings, adapter, client, store, ConfigApplier(store, null, adapter))
    private val processId = UUID.randomUUID().toString()
    private val reporter = ServingReporter(lifecycle, processId)
    private val received = mutableListOf<String?>()
    private val probe =
        ServingProvider { id ->
            received.add(id)
            mapOf(
                "ready" to true,
                "admissionsClosed" to !id.isNullOrEmpty(),
                "players" to 0,
                "reservations" to 0,
                "activeRooms" to 0,
                "pendingWrites" to 2,
                "safeToStop" to true,
            )
        }

    @AfterTest
    fun shutdown() {
        lifecycle.shutdown()
        async.shutdown()
    }

    private fun register() = lifecycle.registeredListeners.forEach { it() }

    private fun tick() = tasks.removeFirst().invoke()

    @Test
    fun `旧业务无额外请求且首次未确认时不放行`() {
        register()
        assertTrue(tasks.isEmpty())
        reporter.bind(probe)
        assertFailsWith<IllegalStateException> { reporter.bind(probe) }
        assertTrue(sent.isEmpty())
        tick()
        assertNull(received.single())
        assertEquals(false, sent.single()["ready"])
        tick()
        assertEquals("", received.last())
        assertEquals(true, sent.last()["ready"])
        assertEquals(2, sent.last()["pendingWrites"])
        assertFalse(sent.last().containsKey("safeToStop"))
        assertNotEquals(identity.bootId, sent.last()["runId"])
        assertEquals(processId, sent.last()["runId"])
    }

    @Test
    fun `独立进程不能复用无效代次`() {
        for (invalid in listOf(null, "", "not-an-id", UUID(0, 0).toString())) {
            val first = servingRunId(invalid)
            assertNotEquals(invalid, first)
            assertNotEquals(first, servingRunId(invalid))
        }
    }

    @Test
    fun `排空跨重连保持且陈旧响应和断线不能开门`() {
        reporter.bind(probe)
        assertTrue(tasks.isEmpty())
        register()
        val operation = UUID.randomUUID().toString()
        instruction = operation
        tick()
        stale = true
        instruction = ""
        tick()
        stale = false
        status = 503
        tick()
        register()
        tick()
        tick()
        assertEquals(4, sent.size)
        assertEquals(1, sent.map { it["runId"] }.distinct().size)
        assertEquals(listOf(1L, 2L, 3L, 4L), sent.map { it["sequence"] })
        assertTrue(sent.drop(1).all { it["operationId"] == operation && it["admissionsClosed"] == true })
        status = 200
        tick()
        tick()
        assertEquals("", received.last())
        assertEquals(false, sent.last()["admissionsClosed"])
    }

    @Test
    fun `采样不完整或抛异常时不能回报可停且不会泄漏业务值`() {
        register()
        var broken = true
        reporter.bind {
            if (broken) error("untrusted-value")
            mapOf("ready" to true, "admissionsClosed" to true)
        }
        tick()
        broken = false
        tick()
        assertEquals(2, sent.size)
        assertTrue(sent.all { it["ready"] == false && it["players"] == -1 && it["pendingWrites"] == -1 })
        assertTrue(warnings.isNotEmpty() && warnings.none { it.contains("untrusted-value") })
    }

    @Test
    fun `重新绑定后首帧失联不能复用旧的开门许可`() {
        register()
        val previous = reporter.bind(probe)
        tick()
        tick()
        assertEquals("", received.last())
        previous.close()
        status = 503
        reporter.bind(probe)
        tick()
        tick()
        tick()
        assertNull(received.last())
        assertEquals(false, sent.last()["ready"])
        assertEquals(listOf(null, null), received.takeLast(2))
    }

    @Test
    fun `注销换绑和停机均失效旧任务`() {
        val old = reporter.bind(probe)
        register()
        old.close()
        reporter.bind(probe)
        old.close()
        tick()
        tick()
        assertEquals(1, received.size)
        identity.bind("other", "other-node")
        register()
        tick()
        assertTrue(tasks.isEmpty())
        reporter.bind(probe)
        tick()
        assertNotEquals(sent.first()["runId"], sent.last()["runId"])
        assertNull(received.last())
        lifecycle.shutdown()
        tick()
        assertEquals(2, sent.size)
        assertFailsWith<IllegalStateException> { reporter.bind(probe) }
    }

    @Test
    fun `请求在途时重注册取消旧请求且不会并行采样`() {
        val started = CountDownLatch(1)
        val released = CountDownLatch(1)
        var cancelled = false
        duringRequest = {
            it.cancellation?.bind { cancelled = true }
            started.countDown()
            released.await(5, TimeUnit.SECONDS)
        }
        instruction = UUID.randomUUID().toString()
        reporter.bind(probe)
        register()
        val job = thread { tick() }
        try {
            assertTrue(started.await(3, TimeUnit.SECONDS))
            register()
            assertTrue(cancelled)
            assertTrue(tasks.isEmpty())
        } finally {
            released.countDown()
            job.join(3000)
        }
        assertEquals(1, tasks.size)
        tick()
        assertNull(received.last())
    }

    @Test
    fun `非法应答和伪造计数不会被当作正常状态`() {
        val run = UUID.randomUUID().toString()
        val fields = mapOf("runId" to run, "sequence" to 3L, "draining" to true, "operationId" to "")
        assertEquals(UUID(0, 0).toString(), ServingDirective.parse(fields, run, 3L).localValue())
        for (bad in listOf(fields - "draining", fields + ("sequence" to 3.1), fields + ("operationId" to "bad"))) {
            assertFailsWith<IllegalArgumentException> { ServingDirective.parse(bad, run, 3L) }
        }
        assertFailsWith<IllegalArgumentException> { ServingDirective.parse(fields, "wrong", 3L) }
        for (invalid in listOf<Any>(0.2, -2, Long.MAX_VALUE, "0", false)) {
            assertFailsWith<IllegalArgumentException> { ServingFacts.read(probe.apply("") + ("players" to invalid)) }
        }
    }
}
