package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.event.EventHandler
import com.velocitypowered.api.event.EventManager
import com.velocitypowered.api.event.connection.PluginMessageEvent
import com.velocitypowered.api.proxy.Player
import com.velocitypowered.api.proxy.ProxyServer
import com.velocitypowered.api.proxy.ServerConnection
import com.velocitypowered.api.proxy.messages.ChannelRegistrar
import com.velocitypowered.api.proxy.messages.MinecraftChannelIdentifier
import com.velocitypowered.api.proxy.server.RegisteredServer
import com.velocitypowered.api.proxy.server.ServerInfo
import top.wcpe.beacon.agent.api.ServiceInstance
import top.wcpe.beacon.agent.core.messaging.PluginMessageLink
import java.lang.reflect.Proxy
import java.net.InetSocketAddress
import java.util.Optional
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class VelocityPluginMessageLinkTest {
    private val platform = MessagePlatform()
    private val directory = VelocityServerDirectory(platform.proxy)
    private val link = VelocityPluginMessageLink(platform.proxy, this, directory)
    private val received = mutableListOf<Pair<String, ByteArray>>()
    private val bytes = byteArrayOf(1, 2, 3)
    private val channel = MinecraftChannelIdentifier.from(PluginMessageLink.CHANNEL)

    private fun open() = link.open { peer, frame -> received += peer to frame }

    private fun manage() {
        directory.upsertManaged(ServiceInstance("game", "bukkit", "", "", "127.0.0.1:25001", "", "online", 0, 1, 1))
    }

    private fun inbound(data: ByteArray = bytes) = PluginMessageEvent(platform.source, platform.player, channel, data)

    @Test
    fun `仅通过仍在受管连接上的玩家双向传递帧并隔离缓冲区`() {
        manage()
        assertFalse(link.reachable("game"))
        open()
        assertTrue(link.reachable("game"))
        assertTrue(link.send("game", bytes))
        val event = inbound()
        platform.fire(event)
        assertFalse(event.result.isAllowed)
        bytes.fill(0)
        assertContentEquals(byteArrayOf(1, 2, 3), platform.sent)
        assertEquals("game", received.single().first)
        assertContentEquals(byteArrayOf(1, 2, 3), received.single().second)
    }

    @Test
    fun `截断客户端发来的专用频道并保持其他频道原有转发行为`() {
        manage()
        open()
        val client = PluginMessageEvent(platform.player, platform.source, channel, bytes)
        platform.fire(client)
        assertFalse(client.result.isAllowed)
        assertTrue(received.isEmpty())
        val other = MinecraftChannelIdentifier.from("other:control")
        val unrelated = PluginMessageEvent(platform.player, platform.source, other, bytes)
        platform.fire(unrelated)
        assertTrue(unrelated.result.isAllowed)
    }

    @Test
    fun `手工服与同名替换后的旧连接都不得传递消息`() {
        open()
        platform.fire(inbound())
        assertFalse(link.send("game", bytes))
        manage()
        assertTrue(link.reachable("game"))
        platform.replace()
        assertFalse(link.reachable("game"))
        platform.fire(inbound())
        assertFalse(link.send("game", bytes))
        assertTrue(received.isEmpty())
        assertNull(platform.sent)
    }

    @Test
    fun `无挂载玩家或过期连接时拒绝收发`() {
        manage()
        open()
        platform.current = null
        assertFalse(link.reachable("game"))
        assertFalse(link.send("game", bytes))
        platform.fire(inbound())
        platform.current = platform.source
        platform.active = false
        assertFalse(link.reachable("game"))
        platform.fire(inbound())
        assertTrue(received.isEmpty())
    }

    @Test
    fun `通道开关幂等且重新开启后忽略迟到的旧事件`() {
        manage()
        open()
        val stale = checkNotNull(platform.listener)
        open()
        link.close()
        link.close()
        assertFalse(platform.registered)
        assertNull(platform.listener)
        assertFalse(link.send("game", bytes))
        open()
        val event = inbound()
        stale.execute(event)
        assertFalse(event.result.isAllowed)
        assertTrue(received.isEmpty())
        platform.fire(inbound())
        assertEquals(1, received.size)
    }

    @Test
    fun `注册失败撤销监听且超长帧和空帧不得进入通道`() {
        manage()
        platform.reject = true
        assertFailsWith<IllegalStateException> { open() }
        assertNull(platform.listener)
        platform.reject = false
        open()
        for (data in listOf(ByteArray(0), ByteArray(PluginMessageLink.MAX_FRAME_BYTES + 1))) {
            val event = inbound(data)
            platform.fire(event)
            assertFalse(event.result.isAllowed)
            assertFalse(link.send("game", data))
        }
        assertTrue(received.isEmpty())
        assertNull(platform.sent)
    }
}

private class MessagePlatform {
    private val info = ServerInfo("game", InetSocketAddress("127.0.0.1", 25001))
    var listener: EventHandler<PluginMessageEvent>? = null
    var registered = false
    var reject = false
    var active = true
    var sent: ByteArray? = null
    var current: ServerConnection? = null
    val player =
        stub<Player> { name, _ ->
            when (name) {
                "isActive" -> active
                "getCurrentServer" -> Optional.ofNullable(current)
                else -> error(name)
            }
        }

    private val backend =
        stub<RegisteredServer> { name, args ->
            when (name) {
                "getServerInfo" -> info
                "getPlayersConnected" -> listOf(player)
                "sendPluginMessage" -> {
                    check(args.first() == MinecraftChannelIdentifier.from(PluginMessageLink.CHANNEL))
                    sent = args.last() as ByteArray
                    true
                }
                else -> error(name)
            }
        }
    private var visible = backend
    val source =
        stub<ServerConnection> { name, _ ->
            when (name) {
                "getPlayer" -> player
                "getServer" -> backend
                else -> error(name)
            }
        }.also { current = it }
    private val channels =
        stub<ChannelRegistrar> { name, _ ->
            val opening = name == "register"
            check(!reject && registered != opening)
            registered = opening
            Unit
        }
    private val events =
        stub<EventManager> { name, args ->
            when (name) {
                "register" -> {
                    check(listener == null)
                    @Suppress("UNCHECKED_CAST")
                    listener = args.last() as EventHandler<PluginMessageEvent>
                    Unit
                }
                "unregister" -> {
                    check(listener === args.last())
                    listener = null
                    Unit
                }
                else -> error(name)
            }
        }
    val proxy =
        stub<ProxyServer> { name, args ->
            when (name) {
                "getServer" -> Optional.ofNullable(visible.takeIf { args.first() == info.name })
                "getChannelRegistrar" -> channels
                "getEventManager" -> events
                else -> error(name)
            }
        }

    fun replace() {
        visible = stub { _, _ -> info }
    }

    fun fire(event: PluginMessageEvent) = checkNotNull(listener).execute(event)

    private inline fun <reified T> stub(crossinline call: (String, Array<out Any>) -> Any?): T =
        Proxy.newProxyInstance(T::class.java.classLoader, arrayOf(T::class.java)) { obj, method, args ->
            when (method.name) {
                "hashCode" -> System.identityHashCode(obj)
                "equals" -> obj === args!![0]
                "toString" -> T::class.java.simpleName
                else -> call(method.name, args ?: emptyArray())
            }
        } as T
}
