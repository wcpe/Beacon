package top.wcpe.beacon.agent.bukkit

import top.wcpe.beacon.agent.core.messaging.PluginMessageLink
import java.util.UUID
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotSame
import kotlin.test.assertSame
import kotlin.test.assertTrue

class BukkitPluginMessageLinkTest {
    private val platform = TestPlatform()
    private val link = BukkitPluginMessageLink(platform)
    private val inbound = mutableListOf<Pair<String, ByteArray>>()
    private val packet = byteArrayOf(7, 8)

    private fun open() {
        link.open { peer, bytes -> inbound.add(peer to bytes) }
    }

    @Test
    fun `载体上线前和退出后不可达且有多名玩家时只发送一份`() {
        open()
        open()
        assertFalse(link.reachable("proxy"))
        platform.tick()
        assertEquals(1, platform.installs)
        assertFalse(link.send("proxy", packet))
        val a = PlayerRef()
        val b = PlayerRef()
        val session = platform.session
        session.register(a.id, a)
        session.register(b.id, b)
        assertTrue(link.reachable("proxy"))
        assertTrue(link.send("proxy", packet))
        packet[0] = 9
        assertTrue(platform.sent.isEmpty())
        platform.tick()
        assertContentEquals(byteArrayOf(7, 8), platform.sent.single().second)
        session.unregister(a.id, a)
        session.unregister(b.id, b)
        assertFalse(link.reachable("proxy"))
        assertFalse(link.send("proxy", packet))
    }

    @Test
    fun `同名重连的旧退出和旧排队消息不影响新玩家`() {
        open()
        platform.tick()
        val player = PlayerRef()
        val newer = player.copy()
        val session = platform.session
        session.register(player.id, player)
        assertTrue(link.send("proxy", packet))
        session.register(newer.id, newer)
        session.unregister(player.id, player)
        assertTrue(link.send("proxy", packet))
        platform.tick()
        assertSame(newer, platform.sent.single().first)
    }

    @Test
    fun `关闭立即撤销双向流量且重复开关和延迟任务不影响下一代`() {
        open()
        platform.tick()
        val old = platform.session
        val player = PlayerRef()
        old.register(player.id, player)
        assertTrue(link.send("proxy", packet))
        link.close()
        link.close()
        assertFalse(link.reachable("proxy"))
        old.incoming(PluginMessageLink.CHANNEL, packet)
        open()
        platform.tick()
        assertNotSame(old, platform.session)
        assertEquals(2, platform.installs)
        assertEquals(1, platform.removals)
        assertTrue(platform.sent.isEmpty())
        assertTrue(inbound.isEmpty())
        link.close()
        platform.tick()
        assertEquals(2, platform.removals)
    }

    @Test
    fun `关闭发生在首次注册任务之前时不留下监听器`() {
        open()
        link.close()
        platform.tick()
        assertEquals(0, platform.installs)
        assertEquals(0, platform.removals)
    }

    @Test
    fun `仅接受指定频道和有效帧长且不以玩家冒充代理身份`() {
        open()
        platform.tick()
        val session = platform.session
        val player = PlayerRef()
        session.register(player.id, player)
        session.incoming("other:channel", packet)
        for (payload in listOf(byteArrayOf(), ByteArray(PluginMessageLink.MAX_FRAME_BYTES + 1))) {
            session.incoming(PluginMessageLink.CHANNEL, payload)
            assertFalse(link.send("proxy", payload))
        }
        session.incoming(PluginMessageLink.CHANNEL, packet)
        assertEquals("", inbound.single().first)
        assertContentEquals(packet, inbound.single().second)
        assertTrue(link.send("proxy", ByteArray(PluginMessageLink.MAX_FRAME_BYTES)))
        platform.tick()
        assertEquals(PluginMessageLink.MAX_FRAME_BYTES, platform.sent.single().second.size)
    }

    private data class PlayerRef(val id: UUID = UUID.randomUUID())

    private class TestPlatform : ChannelPlatform<PlayerRef> {
        val sent = mutableListOf<Pair<PlayerRef, ByteArray>>()
        private val queue = ArrayDeque<() -> Unit>()
        var installs = 0
        var removals = 0
        lateinit var session: BukkitPluginMessageLink.Session<PlayerRef>

        override fun global(action: () -> Unit) {
            queue.addLast(action)
        }

        override fun register(session: BukkitPluginMessageLink.Session<PlayerRef>) {
            installs++
            this.session = session
        }

        override fun unregister() {
            removals++
        }

        override fun enqueue(
            player: PlayerRef,
            bytes: ByteArray,
            active: () -> Boolean,
        ): Boolean {
            queue.addLast { if (active()) sent.add(player to bytes) }
            return true
        }

        fun tick() {
            while (queue.isNotEmpty()) queue.removeFirst()()
        }
    }
}
