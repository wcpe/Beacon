package top.wcpe.beacon.agent.core.messaging

import org.junit.jupiter.api.io.TempDir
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
import java.io.File
import java.io.IOException
import java.util.Base64
import java.util.concurrent.TimeUnit
import javax.crypto.spec.SecretKeySpec
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** 三个真实消息运行时共享测试载体。控制面只由内存 HTTP 替身提供，不访问运行中的集群。 */
class PluginMessageRelayTest {
    private val peers = mutableMapOf<String, Link>()
    private var time = 0L
    private val codec = FakeJsonCodec()
    private val types = setOf("switch", "admit", "result")
    private val proxy = node("proxy", mapOf("a" to 1, "b" to 2))
    private val a = node("a", mapOf("proxy" to 1))
    private val b = node("b", mapOf("proxy" to 2))
    private val all = listOf(a, proxy, b)

    private inner class Link(private val id: String) : PluginMessageLink {
        var online = true
        var last: ByteArray? = null
        var receiver: ((String, ByteArray) -> Unit)? = null
        var opens = 0

        override fun open(receive: (String, ByteArray) -> Unit) {
            receiver = receive
            opens++
        }

        override fun reachable(peer: String): Boolean = online && peers[peer]?.online == true

        override fun send(
            peer: String,
            bytes: ByteArray,
        ): Boolean {
            if (!reachable(peer)) return false
            last = bytes
            peers.getValue(peer).receiver?.invoke(if (peer == "proxy") id else "", bytes) ?: return false
            return true
        }

        override fun close() {
            receiver = null
        }
    }

    private class Tasks : PlatformAdapter by ManualAsyncAdapter() {
        val queue = ArrayDeque<() -> Unit>()

        override fun runAsync(task: () -> Unit) {
            queue.addLast(task)
        }

        override fun runAsyncDelayed(
            delayMs: Long,
            task: () -> Unit,
        ) {
            queue.addLast(task)
        }
    }

    private inner class Node(
        val identity: AgentIdentity,
        val policy: PluginMessagePolicy,
        val link: Link,
    ) : HttpTransport {
        var status = 204
        val tasks = Tasks()
        val client = BeaconApiClient(this, codec, agentSettings())
        val holder = MessagingHolder()
        val bus = MessageBus(HttpMessageTransport(client, identity, codec), codec, identity.serverId, MessagingSettings(true, 3000))
        val relay = PluginMessageRelay(policy, link, bus) { time }
        val coordinator = MessagePollCoordinator(client, identity, tasks, bus)
        val runtime = MessagingRuntime(bus.settings, holder, bus, coordinator)

        init {
            bus.relay = relay
            runtime.start()
        }

        override fun execute(request: HttpRequest): HttpResponse {
            if (status == 0) throw IOException("control plane offline")
            return HttpResponse(status, "")
        }

        fun poll(response: Int) {
            status = response
            tasks.queue.removeFirst().invoke()
        }
    }

    private fun node(
        id: String,
        keys: Map<String, Int>,
    ): Node {
        val gateway = id == "proxy"
        val identity =
            AgentIdentity(
                namespace = "test",
                serverId = id,
                role = if (gateway) "bungee" else "bukkit",
                groupHint = "",
                address = "",
                version = "1",
                capacity = 10,
                weight = 1,
                metadata = emptyMap(),
                identityId = "node-$id",
                bootId = "boot",
            )
        val policy = PluginMessagePolicy("test", id, gateway, types, keys.mapValues { (_, n) -> key(n) })
        val link = Link(id)
        peers[id] = link
        return Node(identity, policy, link)
    }

    private fun key(n: Int): SecretKeySpec = SecretKeySpec(ByteArray(32) { n.toByte() }, "HmacSHA256")

    private fun disconnect() {
        all.forEach { it.poll(204) }
        all.forEach { it.poll(0) }
        all.forEach { assertTrue(it.holder.get().isAvailable) }
    }

    @Test
    fun `控制面断开时代理转发定向消息与双向 RPC 恢复后只走 HTTP`() {
        val seen = mutableListOf<String>()
        all.forEach { it.poll(204) }
        a.bus.on("switch") { seen.add(it.payload().toString()) }
        proxy.bus.on("switch") { seen.add(it.payload().toString()) }
        b.bus.on("admit") { it.reply("ok") }
        repeat(2) {
            all.forEach { it.poll(0) }
            a.bus.send("proxy", "switch", "to-velocity")
            proxy.bus.send("a", "switch", "to-backend")
            assertEquals("ok", a.bus.call("b", "admit", "from-a").get(1, TimeUnit.SECONDS))
            assertEquals("ok", proxy.bus.call("b", "admit", "from-proxy").get(1, TimeUnit.SECONDS))
            all.forEach { it.poll(204) }
            assertFalse(a.relay.discoveryAllowed())
            val before = a.link.last
            a.bus.send("proxy", "switch", "http-only")
            assertTrue(before === a.link.last)
        }
        assertEquals(listOf("to-velocity", "to-backend", "to-velocity", "to-backend"), seen)
        all.forEach { assertEquals(1, it.link.opens) }
    }

    @Test
    fun `控制面重启时补拉晚注册的后端且旧代复核不会在再次断网后执行`() {
        val tasks = ArrayDeque<() -> Unit>()
        val bus =
            MessageBus(
                HttpMessageTransport(proxy.client, proxy.identity, codec),
                codec,
                "proxy",
                MessagingSettings(true, 1000),
                scheduleTimeout = { _, run -> tasks.addLast(run) },
            )
        var reads = 0
        val relay =
            PluginMessageRelay(proxy.policy, proxy.link, bus, refreshDirectory = {
                if (++reads == 2) a.link.online = true
                true
            })
        relay.ready()
        assertTrue(relay.offline())
        a.link.online = false
        relay.ready()
        tasks.removeFirst().invoke()
        assertFalse(a.link.online)
        tasks.removeFirst().invoke()
        assertTrue(a.link.online)
        assertTrue(tasks.isEmpty())
        assertTrue(relay.offline())
        relay.ready()
        assertTrue(relay.offline())
        tasks.removeFirst().invoke()
        assertEquals(2, reads)
    }

    @Test
    fun `广播只向本地已授权玩家链路投递一次且不会扩大分区范围`() {
        disconnect()
        val seen = mutableListOf<String>()
        for (n in all) n.bus.subscribe("result") { seen.add(n.identity.serverId) }
        a.bus.publish("result", "event")
        assertEquals(setOf("proxy", "b"), seen.toSet())
        assertEquals(2, seen.size)
        assertFailsWith<IllegalStateException> { a.bus.publish("result", "event", zone = "map-east") }
        assertFailsWith<IllegalStateException> { a.bus.send("proxy", "unlisted", "deny") }
        assertFailsWith<IllegalStateException> { a.bus.sendIdempotent("proxy", "switch", "deny", 1000) }
        assertFalse(a.bus.sendToPlayer("player", "switch", "deny"))
    }

    @Test
    fun `冷启动与拒绝和禁用不得使用备用通信`() {
        proxy.poll(0)
        assertFalse(proxy.bus.isAvailable())
        proxy.poll(204)
        proxy.poll(0)
        assertTrue(proxy.bus.isAvailable())
        proxy.poll(403)
        assertFalse(proxy.bus.isAvailable())
        proxy.poll(0)
        assertFalse(proxy.bus.isAvailable())
        proxy.poll(204)
        proxy.poll(0)
        assertTrue(proxy.runtime.setEnabled(false))
        assertFalse(proxy.bus.isAvailable())
        assertFalse(proxy.relay.discoveryAllowed())
        proxy.runtime.stop()
        assertNull(proxy.link.receiver)
    }

    @Test
    fun `玩家连接丢失和离线窗口过期都不假报健康`() {
        disconnect()
        a.link.online = false
        assertFalse(a.bus.isAvailable())
        assertFailsWith<IllegalStateException> { proxy.bus.send("a", "switch", 0) }
        assertTrue(proxy.bus.call("a", "admit", "no player").isCompletedExceptionally)
        a.link.online = true
        assertTrue(a.bus.isAvailable())
        time += TimeUnit.MINUTES.toNanos(16)
        a.poll(0)
        assertFalse(a.relay.discoveryAllowed())
        assertFalse(a.bus.isAvailable())
        a.poll(204)
        assertTrue(a.bus.isAvailable())
    }

    @Test
    fun `不接收改写或过期信封不重复派发`() {
        disconnect()
        var calls = 0
        proxy.bus.on("switch") { calls++ }
        a.bus.send("proxy", "switch", "legitimate")
        val frame = requireNotNull(a.link.last)
        val accept = requireNotNull(proxy.link.receiver)
        accept("a", frame)
        accept("a", frame.copyOf().also { it[0] = (it[0].toInt() xor 1).toByte() })
        accept("b", frame)
        accept("unknown", frame)
        val encoder = PluginMessageFrames(a.policy, codec)
        val old = Message("switch", 1, source = "a", messageId = "old", sentAt = 1, targetKind = "server", targetId = "proxy")
        accept("a", encoder.seal("proxy", old))
        accept("a", encoder.seal("proxy", old.copy(source = "b", sentAt = System.currentTimeMillis())))
        val other = PluginMessagePolicy("dev", "a", false, types, a.policy.keys)
        accept("a", PluginMessageFrames(other, codec).seal("proxy", old.copy(sentAt = System.currentTimeMillis())))
        assertEquals(1, calls)
    }

    @Test
    fun `本地配置必须匹配身份和逐对密钥`(
        @TempDir folder: File,
    ) {
        val name = "BEACON_PM_TEST_A"
        val secret = Base64.getEncoder().encodeToString(ByteArray(32) { 1 })
        val file = folder.resolve("plugin-message.properties")
        assertNull(PluginMessagePolicy.load(folder, proxy.identity))
        file.writeText("enabled=true\nnamespace=test\nserver-id=proxy\ntypes=switch,admit\npeer.a=$name\n")
        assertNotNull(PluginMessagePolicy.load(folder, proxy.identity) { if (it == name) secret else null })
        assertFailsWith<IllegalArgumentException> { PluginMessagePolicy.load(folder, a.identity) { secret } }
        assertFailsWith<IllegalArgumentException> { PluginMessagePolicy.load(folder, proxy.identity) { null } }
        file.appendText("peer.b=BEACON_PM_TEST_B\n")
        assertFailsWith<IllegalArgumentException> { PluginMessagePolicy.load(folder, proxy.identity) { secret } }
    }

    private fun agentSettings(): AgentSettings =
        AgentSettings(
            endpoints = listOf("http://127.0.0.1:1"),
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
