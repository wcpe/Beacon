package top.wcpe.beacon.agent.core.lifecycle

import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.config.ConfigApplier
import top.wcpe.beacon.agent.core.config.EffectiveConfigStore
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import top.wcpe.beacon.agent.core.settings.AgentSettings
import top.wcpe.beacon.agent.core.settings.BackoffSettings
import top.wcpe.beacon.agent.core.settings.FileTreeSettings
import top.wcpe.beacon.agent.core.settings.OverrideSettings
import top.wcpe.beacon.agent.core.testsupport.ManualAsyncAdapter
import top.wcpe.beacon.agent.core.testutil.CannedJsonCodec
import top.wcpe.beacon.agent.core.testutil.FakeBeaconBackend
import top.wcpe.beacon.agent.core.testutil.ThreadPoolPlatformAdapter
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.HttpResponse
import top.wcpe.beacon.agent.core.transport.HttpTransport
import top.wcpe.beacon.agent.core.transport.JsonCodec
import java.util.concurrent.TimeUnit
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

/** 验证周期心跳和指标上报遇到单次运行时异常后仍能继续续杯。 */
class AgentLifecyclePeriodicResilienceTest {
    private val backend = FakeBeaconBackend()
    private val adapter = ThreadPoolPlatformAdapter()

    private fun identity() =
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
        )

    private fun settings() =
        AgentSettings(
            endpoints = listOf("http://localhost:8848"),
            bootstrapToken = "tk",
            pollTimeoutMs = 20,
            requestTimeoutMs = 100,
            heartbeatFallbackMs = 25,
            backoff = BackoffSettings(initialMs = 25, maxMs = 25, multiplier = 1.0, jitterRatio = 0.0),
            snapshotEnabled = false,
            snapshotFileName = "snapshot.json",
            fileTree = FileTreeSettings(enabled = false, targetSubDir = "", appliedManifestFileName = "file-tree.applied.json"),
            override = OverrideSettings(commandWhitelist = emptySet(), backupDirName = "override-backup"),
        )

    private fun newLifecycle(
        platform: PlatformAdapter = adapter,
        transport: HttpTransport = backend,
    ): AgentLifecycle {
        val codec = FastRegisterCodec()
        val apiClient = BeaconApiClient(transport, codec, settings())
        val store = EffectiveConfigStore()
        val applier = ConfigApplier(store, null, platform)
        return AgentLifecycle(identity(), settings(), platform, apiClient, store, applier, null)
    }

    @AfterTest
    fun tearDown() {
        adapter.shutdown()
    }

    @Test
    fun `心跳定时回调不直接发请求且已排队的过期心跳不重发`() {
        val timer = ManualAsyncAdapter()
        val workers = ArrayDeque<() -> Unit>()
        val platform =
            object : PlatformAdapter by timer {
                override fun runAsync(task: () -> Unit) {
                    workers.addLast(task)
                }
            }
        val lifecycle = newLifecycle(platform)
        lifecycle.running.set(true)
        lifecycle.startHeartbeatLoop()
        timer.drainOne()
        assertEquals(0, backend.heartbeatCalls.get())
        workers.removeFirst().invoke()
        assertEquals(1, backend.heartbeatCalls.get())

        timer.drainOne()
        lifecycle.running.set(false)
        workers.removeFirst().invoke()
        assertEquals(1, backend.heartbeatCalls.get())
        assertEquals(0, timer.delayedCount())
    }

    @Test
    fun `心跳首次异常后仍继续发送后续心跳`() {
        backend.heartbeatFailuresRemaining.set(1)
        val lifecycle = newLifecycle()
        lifecycle.bootstrapWithSnapshotThenConnect()

        waitUntil(2000) { backend.heartbeatCalls.get() >= 2 }

        assertTrue(
            backend.heartbeatCalls.get() >= 2,
            "首次心跳异常后仍应按周期重试，实际调用 ${backend.heartbeatCalls.get()} 次",
        )
        lifecycle.shutdown()
    }

    @Test
    fun `指标上报首次异常后仍继续发送后续指标`() {
        backend.reportFailuresRemaining.set(1)
        val lifecycle = newLifecycle()
        lifecycle.bootstrapWithSnapshotThenConnect()

        waitUntil(2000) { backend.reportCalls.get() >= 2 }

        assertTrue(
            backend.reportCalls.get() >= 2,
            "首次指标上报异常后仍应按周期重试，实际调用 ${backend.reportCalls.get()} 次",
        )
        lifecycle.shutdown()
    }

    @Test
    fun `平台拒绝排队不应被当作心跳异常而二次提交`() {
        val manual = ManualAsyncAdapter()
        var submissions = 0
        val rejecting =
            object : PlatformAdapter by manual {
                override fun runAsyncDelayed(
                    delayMs: Long,
                    task: () -> Unit,
                ) {
                    submissions++
                    error("scheduler stopped")
                }
            }
        val lifecycle = newLifecycle(rejecting)
        lifecycle.running.set(true)
        assertFailsWith<IllegalStateException> { lifecycle.heartbeatTick(lifecycle.heartbeatGen.get()) }
        assertEquals(1, submissions)
        assertTrue(manual.warns.isEmpty())
        lifecycle.shutdown()
    }

    @Test
    fun `重连换代时旧心跳应答不能继续排队`() {
        val manual = ManualAsyncAdapter()
        lateinit var lifecycle: AgentLifecycle
        val transport =
            object : HttpTransport {
                override fun execute(request: HttpRequest): HttpResponse {
                    lifecycle.heartbeatGen.updateAndGet { it + 1 }
                    return backend.execute(request)
                }
            }
        lifecycle = newLifecycle(manual, transport)
        lifecycle.running.set(true)
        lifecycle.heartbeatTick(lifecycle.heartbeatGen.get())
        assertEquals(1, backend.heartbeatCalls.get())
        assertEquals(0, manual.delayedCount())
        lifecycle.shutdown()
    }

    @Test
    fun `心跳在停机后收到未注册响应不能触发重注册`() {
        val manual = ManualAsyncAdapter()
        lateinit var lifecycle: AgentLifecycle
        val transport =
            object : HttpTransport {
                override fun execute(request: HttpRequest): HttpResponse {
                    lifecycle.shutdown()
                    return HttpResponse(404, "")
                }
            }
        lifecycle = newLifecycle(manual, transport)
        lifecycle.running.set(true)
        lifecycle.heartbeatTick(lifecycle.heartbeatGen.get())
        assertTrue(manual.warns.isEmpty())
        assertEquals(0, manual.delayedCount())
    }

    private fun waitUntil(
        timeoutMs: Long,
        condition: () -> Boolean,
    ) {
        val deadline = System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(timeoutMs)
        while (System.nanoTime() < deadline) {
            if (condition()) return
            Thread.sleep(10)
        }
    }
}

/** 把注册回包心跳周期改为 0，使生命周期使用测试配置里的短兜底周期。 */
private class FastRegisterCodec : JsonCodec {
    private val delegate = CannedJsonCodec()

    override fun encode(value: Any?): String = delegate.encode(value)

    @Suppress("UNCHECKED_CAST")
    override fun decode(json: String): Any? {
        val decoded = delegate.decode(json)
        if (json != FakeBeaconBackend.BODY_REGISTER || decoded !is Map<*, *>) return decoded
        return (decoded as Map<String, Any?>).toMutableMap().apply {
            put("heartbeatIntervalSec", 0)
        }
    }
}
