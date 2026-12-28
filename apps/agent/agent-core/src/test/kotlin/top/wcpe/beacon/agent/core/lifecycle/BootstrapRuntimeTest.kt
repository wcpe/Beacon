package top.wcpe.beacon.agent.core.lifecycle

import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.identity.IdentityBindingSnapshotStore
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import top.wcpe.beacon.agent.core.settings.AgentSettings
import top.wcpe.beacon.agent.core.settings.BackoffSettings
import top.wcpe.beacon.agent.core.settings.CredentialSource
import top.wcpe.beacon.agent.core.settings.FileTreeSettings
import top.wcpe.beacon.agent.core.settings.OverrideSettings
import top.wcpe.beacon.agent.core.testsupport.ManualAsyncAdapter
import top.wcpe.beacon.agent.core.testutil.ThreadPoolPlatformAdapter
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.HttpResponse
import top.wcpe.beacon.agent.core.transport.HttpTransport
import top.wcpe.beacon.agent.core.transport.JsonCodec
import java.nio.file.Files
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class BootstrapRuntimeTest {
    private val adapter = ThreadPoolPlatformAdapter()

    @AfterTest
    fun tearDown() = adapter.shutdown()

    @Test
    fun `pending 时不构造 active runtime`() {
        val activeCalls = AtomicInteger()
        val runtime = runtime(HttpResponse(202, "pending"), activeCalls, CountDownLatch(1))

        runtime.start()
        Thread.sleep(100)

        assertEquals(0, activeCalls.get())
    }

    @Test
    fun `202 pending 明示等待审批且无需重启`() {
        val manual = ManualAsyncAdapter()
        val activeCalls = AtomicInteger()
        val runtime =
            runtime(
                responseProvider = { HttpResponse(202, "pending") },
                activeCalls = activeCalls,
                terminated = CountDownLatch(1),
                snapshot = emptyMap(),
                adapterOverride = manual,
            )

        runtime.start()

        assertTrue(manual.infos.any { it.contains(REGISTRATION_PENDING_CODE) })
        assertTrue(manual.infos.any { it.contains("等待管理员确认") })
        assertTrue(manual.infos.any { it.contains("无需反复 join 或重启") })
        assertEquals(0, activeCalls.get())
    }

    @Test
    fun `身份冲突提示旧实例和迁移审批下一步`() {
        val manual = ManualAsyncAdapter()
        val activeCalls = AtomicInteger()
        val terminated = CountDownLatch(1)
        val runtime =
            runtime(
                responseProvider = { HttpResponse(409, "conflict") },
                activeCalls = activeCalls,
                terminated = terminated,
                snapshot = emptyMap(),
                adapterOverride = manual,
            )

        runtime.start()

        assertTrue(terminated.await(2, TimeUnit.SECONDS))
        assertTrue(manual.warns.any { it.contains(REGISTRATION_CONFLICT_CODE) })
        assertTrue(manual.warns.any { it.contains("旧实例") && it.contains("迁移审批") })
        assertEquals(0, activeCalls.get())
    }

    @Test
    fun `401 首次限频提示凭据来源并在恢复后提示成功`() {
        val manual = ManualAsyncAdapter()
        val activeCalls = AtomicInteger()
        val calls = AtomicInteger()
        val settings = settings().copy(bootstrapToken = "do-not-log-this", credentialSource = CredentialSource.PERSISTED_CREDENTIALS)
        val runtime =
            runtime(
                responseProvider = {
                    when (calls.getAndIncrement()) {
                        0, 1 -> HttpResponse(401, "unauthorized")
                        else -> HttpResponse(200, "active-address-changed")
                    }
                },
                activeCalls = activeCalls,
                terminated = CountDownLatch(1),
                snapshot = emptyMap(),
                adapterOverride = manual,
                settingsOverride = settings,
            )

        runtime.start()
        assertEquals(1, manual.errors.count { it.contains(REGISTRATION_AUTH_401_CODE) })
        assertTrue(manual.errors.single().contains(CredentialSource.PERSISTED_CREDENTIALS.label))
        assertTrue(manual.errors.single().contains("agent-token"))
        assertTrue(manual.errors.single().contains("docs/OPERATIONS.md"))
        assertTrue(!manual.errors.single().contains(settings.bootstrapToken))

        manual.drainOne()
        assertEquals(1, manual.errors.count { it.contains(REGISTRATION_AUTH_401_CODE) }, "相同 401 不应刷屏")
        manual.drainOne()

        assertEquals(1, activeCalls.get())
        assertTrue(manual.infos.any { it.contains(REGISTRATION_RECOVERED_CODE) }, "鉴权恢复后应提示一次成功")
    }

    @Test
    fun `控制面解绑时终止且不构造 active runtime`() {
        val activeCalls = AtomicInteger()
        val terminated = CountDownLatch(1)
        val runtime = runtime(HttpResponse(200, "unbound"), activeCalls, terminated)

        runtime.start()

        assertTrue(terminated.await(2, TimeUnit.SECONDS))
        assertEquals(0, activeCalls.get())
    }

    @Test
    fun `有效绑定快照在控制面不可用时受限启动且只启动一次`() {
        val activeCalls = AtomicInteger()
        val active = CountDownLatch(1)
        val runtime =
            runtime(
                response = HttpResponse(503, "unavailable"),
                activeCalls = activeCalls,
                terminated = CountDownLatch(1),
                snapshot = validSnapshot(),
                onActive = { active.countDown() },
            )

        runtime.start()

        assertTrue(active.await(2, TimeUnit.SECONDS))
        Thread.sleep(50)
        assertEquals(1, activeCalls.get())
    }

    @Test
    fun `空或无效快照在控制面不可用时不得启动 active runtime`() {
        val activeCalls = AtomicInteger()
        val runtime =
            runtime(
                response = HttpResponse(503, "unavailable"),
                activeCalls = activeCalls,
                terminated = CountDownLatch(1),
                snapshot = invalidSnapshot(),
            )

        runtime.start()
        Thread.sleep(100)

        assertEquals(0, activeCalls.get())
    }

    @Test
    fun `离线快照启动后控制面解除绑定时立即终止并失效快照`() {
        val activeCalls = AtomicInteger()
        val terminated = CountDownLatch(1)
        val calls = AtomicInteger()
        val file = Files.createTempFile("binding", ".json").toFile()
        val runtime =
            runtime(
                responseProvider = {
                    if (calls.getAndIncrement() == 0) HttpResponse(503, "unavailable") else HttpResponse(200, "unbound")
                },
                activeCalls = activeCalls,
                terminated = terminated,
                snapshot = validSnapshot(),
                snapshotFile = file,
            )

        runtime.start()

        assertTrue(terminated.await(2, TimeUnit.SECONDS))
        assertEquals(1, activeCalls.get())
        assertTrue(!file.exists())
    }

    @Test
    fun `离线快照启动后控制面绑定不一致时立即终止并失效快照`() {
        val activeCalls = AtomicInteger()
        val terminated = CountDownLatch(1)
        val calls = AtomicInteger()
        val file = Files.createTempFile("binding", ".json").toFile()
        val runtime =
            runtime(
                responseProvider = {
                    if (calls.getAndIncrement() == 0) HttpResponse(503, "unavailable") else HttpResponse(200, "active-mismatch")
                },
                activeCalls = activeCalls,
                terminated = terminated,
                snapshot = validSnapshot(),
                snapshotFile = file,
            )

        runtime.start()

        assertTrue(terminated.await(2, TimeUnit.SECONDS))
        assertEquals(1, activeCalls.get())
        assertTrue(!file.exists())
    }

    @Test
    fun `控制面兼容地址变化不使同一绑定快照失效`() {
        val activeCalls = AtomicInteger()
        val terminated = CountDownLatch(1)
        val active = CountDownLatch(1)
        val file = Files.createTempFile("binding", ".json").toFile()
        val runtime =
            runtime(
                response = HttpResponse(200, "active-address-changed"),
                activeCalls = activeCalls,
                terminated = terminated,
                snapshot = validSnapshot(),
                snapshotFile = file,
                onActive = { active.countDown() },
            )

        runtime.start()

        // 注册走 adapter 线程池异步执行，固定 sleep 在负载高的 runner（尤其 Windows）上
        // 可能先于线程调度返回，导致误判「未启动」；改为等待 onActive 这一确定信号。
        assertTrue(active.await(5, TimeUnit.SECONDS), "兼容地址变化时仍应构造 active runtime")
        assertEquals(1, activeCalls.get())
        assertEquals(1L, terminated.count)
        // 地址不在同一权威绑定的比较范围内，因此快照必须仍然有效（未被 invalidate 删除）。
        assertTrue(file.exists(), "兼容地址变化不应使既有绑定快照失效")
    }

    private fun runtime(
        response: HttpResponse,
        activeCalls: AtomicInteger,
        terminated: CountDownLatch,
        snapshot: Map<String, Any?> = emptyMap(),
        snapshotFile: java.io.File = Files.createTempFile("binding", ".json").toFile(),
        onActive: () -> Unit = {},
    ): BootstrapRuntime =
        runtime(
            responseProvider = { response },
            activeCalls = activeCalls,
            terminated = terminated,
            snapshot = snapshot,
            snapshotFile = snapshotFile,
            onActive = onActive,
        )

    private fun runtime(
        responseProvider: () -> HttpResponse,
        activeCalls: AtomicInteger,
        terminated: CountDownLatch,
        snapshot: Map<String, Any?>,
        snapshotFile: java.io.File = Files.createTempFile("binding", ".json").toFile(),
        onActive: () -> Unit = {},
        adapterOverride: PlatformAdapter = adapter,
        settingsOverride: AgentSettings = settings(),
    ): BootstrapRuntime {
        val codec =
            object : JsonCodec {
                override fun encode(value: Any?): String = "{}"

                override fun decode(json: String): Any? =
                    when (json) {
                        "snapshot" -> snapshot
                        "active-mismatch" ->
                            validSnapshot().toMutableMap().apply {
                                put("status", "active")
                                put("serverId", "other-server")
                            }
                        "active-address-changed" ->
                            validSnapshot().toMutableMap().apply {
                                put("status", "active")
                                put("address", "203.0.113.8:25565")
                            }
                        else -> mapOf("status" to json)
                    }
            }
        val transport =
            object : HttpTransport {
                override fun execute(request: HttpRequest): HttpResponse = responseProvider()
            }
        val identity =
            AgentIdentity(
                namespace = "",
                serverId = "",
                role = "bukkit",
                groupHint = "",
                address = "",
                version = "",
                capacity = 0,
                weight = 0,
                metadata = emptyMap(),
                identityId = "identity",
                bootId = "boot",
            )
        return BootstrapRuntime(
            identity = identity,
            settings = settingsOverride,
            adapter = adapterOverride,
            apiClient = BeaconApiClient(transport, codec, settingsOverride),
            snapshots = IdentityBindingSnapshotStore(snapshotFile.apply { writeText("snapshot") }, codec),
            onActive = { _, _ ->
                activeCalls.incrementAndGet()
                onActive()
            },
            onTerminal = { terminated.countDown() },
        )
    }

    private fun settings() =
        AgentSettings(
            endpoints = listOf("http://localhost:8848"),
            bootstrapToken = "tk",
            pollTimeoutMs = 50,
            requestTimeoutMs = 10,
            heartbeatFallbackMs = 10_000,
            backoff = BackoffSettings(1000, 1000, 1.0, 0.0),
            snapshotEnabled = false,
            snapshotFileName = "snapshot.json",
            fileTree = FileTreeSettings(false, "", "files.json"),
            override = OverrideSettings(emptySet(), "backup"),
        )

    private fun validSnapshot() =
        mapOf(
            "formatVersion" to 1,
            "identityId" to "identity",
            "kind" to "bukkit",
            "namespace" to "prod",
            "serverId" to "lobby-1",
            "boundAt" to "2026-07-28T12:00:00Z",
            "bindingFingerprint" to "a".repeat(64),
            "address" to "203.0.113.10:25565",
        )

    private fun invalidSnapshot() = mapOf("formatVersion" to 1)
}
