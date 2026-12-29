package top.wcpe.beacon.agent.core.api

import top.wcpe.beacon.agent.api.DiscoveryQuery
import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.client.DiscoveryFetchResult
import top.wcpe.beacon.agent.core.client.DiscoveryFilters
import top.wcpe.beacon.agent.core.messaging.RosterDirectoryHolder
import top.wcpe.beacon.agent.core.testutil.CapturingCodec
import top.wcpe.beacon.agent.core.testutil.FakeHttpTransport
import top.wcpe.beacon.agent.core.testutil.declarationIdentity
import top.wcpe.beacon.agent.core.testutil.declarationSettings
import java.util.concurrent.TimeUnit
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class DiscoveryFallbackTest {
    private val identity = declarationIdentity().copy(namespace = "dev")
    private val proxy = mapOf("namespace" to "dev", "serverId" to "example-edge", "role" to "bungee", "status" to "online")
    private val server = proxy + mapOf("serverId" to "battle-west", "role" to "bukkit", "zone" to "map-west", "status" to "degraded")
    private val transport = FakeHttpTransport()
    private val codec = CapturingCodec(mapOf("instances" to listOf(proxy)))
    private val client = BeaconApiClient(transport, codec, declarationSettings())
    private var allowed = false
    private val view = DiscoveryView(client, TopologyWatchHub(), RosterDirectoryHolder(), identity) { allowed }
    private val proxyQuery = DiscoveryQuery.builder().namespace("dev").role("bungee").build()
    private val gameQuery = DiscoveryQuery.builder().namespace("dev").role("bukkit").zone("map-west").tag("mode", "game").build()

    @Test
    fun `仅在允许降级且请求无法连接时复用已授权的同环境精确查询`() {
        assertEquals("example-edge", view.query(proxyQuery).single().serverId())
        codec.decodedTree = mapOf("instances" to listOf(server))
        assertEquals("battle-west", view.query(gameQuery).single().serverId())
        transport.down = true
        assertTrue(view.query(proxyQuery).isEmpty())
        allowed = true
        assertEquals("example-edge", view.query(proxyQuery).single().serverId())
        assertEquals("battle-west", view.query(gameQuery).single().serverId())
        assertTrue(view.query(DiscoveryQuery.builder().namespace("dev").role("bukkit").zone("map-west").build()).isEmpty())
        assertTrue(view.query(DiscoveryQuery.builder().namespace("test").role("bungee").build()).isEmpty())
        assertTrue(view.instancesInZone("group", "map-west").isEmpty())
        assertTrue(view.instancesInGroup("group").isEmpty())
        allowed = false
        assertTrue(view.query(gameQuery).isEmpty())
    }

    @Test
    fun `控制面明确拒绝时撤销所有角色的快照`() {
        allowed = true
        for (status in listOf(401, 403, 404, 500)) {
            transport.down = false
            transport.status = 200
            view.query(proxyQuery)
            transport.status = status
            assertTrue(view.query(gameQuery).isEmpty())
            transport.down = true
            assertTrue(view.query(proxyQuery).isEmpty())
        }
    }

    @Test
    fun `权威空目录和无效响应不会在下次断线时复活`() {
        allowed = true
        for (response in listOf(mapOf("instances" to emptyList<Any>()), emptyMap())) {
            transport.down = false
            codec.decodedTree = mapOf("instances" to listOf(proxy))
            view.query(proxyQuery)
            codec.decodedTree = response
            assertTrue(view.query(proxyQuery).isEmpty())
            transport.down = true
            assertTrue(view.query(proxyQuery).isEmpty())
        }
    }

    @Test
    fun `不缓存通配查询或越界结果也不跨越导入的新身份`() {
        allowed = true
        val queries =
            listOf(
                DiscoveryQuery.builder().role("bungee").build(),
                DiscoveryQuery.builder().namespace("dev").build(),
                DiscoveryQuery.builder().namespace("dev").role("*").build(),
                DiscoveryQuery.builder().namespace("dev").role("bungee").tag("tag", "*").build(),
                DiscoveryQuery.builder().namespace("test").role("bungee").build(),
            )
        for (query in queries) {
            transport.down = false
            view.query(query)
            transport.down = true
            assertTrue(view.query(query).isEmpty())
        }
        for (row in listOf(proxy + ("namespace" to "test"), proxy + ("status" to "lost"), server)) {
            transport.down = false
            codec.decodedTree = mapOf("instances" to listOf(row))
            view.query(proxyQuery)
            transport.down = true
            assertTrue(view.query(proxyQuery).isEmpty())
        }
        transport.down = false
        codec.decodedTree = mapOf("instances" to listOf(proxy))
        view.query(proxyQuery)
        identity.bind("dev", "foyer-west")
        transport.down = true
        assertTrue(view.query(proxyQuery).isEmpty())
    }

    @Test
    fun `维护期只读不续期且撤权后的迟到应答不重新写入`() {
        var minutes = 0L
        val cache = DiscoveryFallback(identity, { true }) { TimeUnit.MINUTES.toNanos(minutes) }
        val filters = DiscoveryFilters("dev", null, null, "bungee")
        val success = DiscoveryFetchResult.Success(listOf(proxy))
        val offline = DiscoveryFetchResult.Failed(BeaconApiClient.DISCOVERY_REQUEST_FAILED)
        cache.query(filters) { success }
        minutes = 14
        assertEquals(listOf(proxy), cache.query(filters) { offline })
        minutes = 15
        assertTrue(cache.query(filters) { offline }.isEmpty())
        cache.query(filters) {
            cache.query(filters) { DiscoveryFetchResult.Failed("拒绝") }
            success
        }
        assertTrue(cache.query(filters) { offline }.isEmpty())
    }

    @Test
    fun `代理与子服并行发现时权威空目录仅淘汰对应角色的旧响应`() {
        val cache = DiscoveryFallback(identity, { true })
        val proxies = DiscoveryFilters("dev", null, null, "bungee")
        val backends = DiscoveryFilters("dev", null, null, "bukkit")
        val filtered = backends.copy(zone = "map-west")
        val offline = DiscoveryFetchResult.Failed(BeaconApiClient.DISCOVERY_REQUEST_FAILED)
        cache.query(proxies) {
            cache.query(filtered) {
                cache.query(backends) { DiscoveryFetchResult.Success(emptyList()) }
                DiscoveryFetchResult.Success(listOf(server))
            }
            DiscoveryFetchResult.Success(listOf(proxy))
        }
        assertTrue(cache.query(filtered) { offline }.isEmpty())
        assertEquals(listOf(proxy), cache.query(proxies) { offline })
    }
}
