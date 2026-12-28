package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.event.connection.DisconnectEvent
import com.velocitypowered.api.event.connection.PostLoginEvent
import com.velocitypowered.api.event.player.KickedFromServerEvent
import com.velocitypowered.api.event.player.PlayerChooseInitialServerEvent
import com.velocitypowered.api.event.player.ServerPostConnectEvent
import com.velocitypowered.api.network.ProtocolVersion
import com.velocitypowered.api.proxy.Player
import com.velocitypowered.api.proxy.ProxyServer
import com.velocitypowered.api.proxy.ServerConnection
import com.velocitypowered.api.proxy.server.RegisteredServer
import com.velocitypowered.api.proxy.server.ServerInfo
import net.kyori.adventure.text.Component
import top.wcpe.beacon.agent.api.ServiceInstance
import top.wcpe.beacon.agent.core.connection.ConnectionEvent
import top.wcpe.beacon.agent.core.connection.ProxyConnectionTracker
import top.wcpe.beacon.agent.core.proxy.InitialLobbyRoute
import top.wcpe.beacon.agent.core.proxy.ReconnectRoute
import java.lang.reflect.Proxy
import java.net.InetSocketAddress
import java.util.Optional
import java.util.UUID
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

class VelocityProxyTest {
    private val fixture = ProxyFixture()
    private val directory = VelocityServerDirectory(fixture.server)
    private val origin = fixture.register("game", 23000)
    private val lobby = fixture.register("login", 23001)
    private var initial: InitialLobbyRoute = InitialLobbyRoute.Selected("login")
    private var fallback: ReconnectRoute = ReconnectRoute.Selected("login", ReconnectRoute.Target.SAME_ZONE_LOBBY)
    private val events = mutableListOf<ConnectionEvent>()
    private val routes =
        VelocityEvents(
            directory::managed,
            { initial },
            { fallback },
            ProxyConnectionTracker(events::add),
        )

    @Test
    fun linksNeverReplaceOrRemoveExternalServers() {
        assertFalse(directory.installLink("login", "127.0.0.1:20090"))
        assertSame(lobby, fixture.servers["login"])
        assertTrue(directory.installLink("downstream", "127.0.0.1:20090"))
        assertTrue(directory.ownsLink("downstream"))
        assertFalse("downstream" in directory.backendServerIds())
        assertNull(directory.managed("downstream"))
        fixture.servers.remove("downstream")
        val external = fixture.register("downstream", 20091)
        directory.removeLink("downstream")
        assertSame(external, fixture.servers["downstream"])
    }

    @Test
    fun `接管相同地址不替换原对象，改址后撤回还原最初地址，停止后迟到刷新无效`() {
        assertTrue(directory.upsertManaged(instance("login", 23001)))
        assertSame(lobby, directory.managed("login"))
        assertFalse(directory.upsertManaged(instance("login", 23001)))
        assertTrue(directory.upsertManaged(instance("login", 23002)))
        assertTrue(directory.upsertManaged(instance("new", 23003)))
        assertEquals(setOf("game", "login", "new"), directory.backendServerIds())
        directory.resetManaged()
        assertFalse(directory.upsertManaged(instance("late", 23004)))
        assertNull(directory.managed("login"))
        assertEquals(23001, fixture.servers.getValue("login").serverInfo.address.port)
        assertEquals(setOf("game", "login"), directory.backendServerIds())
    }

    @Test
    fun `改址注册失败回滚到上个受管对象，外部替换后撤回不误删`() {
        directory.upsertManaged(instance("login", 23002))
        fixture.rejectedPort = 23003
        assertFailsWith<IllegalStateException> { directory.upsertManaged(instance("login", 23003)) }
        assertEquals(23002, directory.managed("login")?.serverInfo?.address?.port)
        fixture.servers.remove("login")
        val external = fixture.register("login", 23004)
        assertNull(directory.managed("login"))
        directory.resetManaged()
        assertSame(external, fixture.servers["login"])
    }

    @Test
    fun `手工服不作首登落点，受管服接管首次路由，无候选明确拒绝`() {
        val choose = PlayerChooseInitialServerEvent(fixture.player(), origin)
        routes.choose(choose)
        assertTrue(choose.initialServer.isEmpty)
        directory.upsertManaged(instance("login", 23001))
        routes.choose(choose)
        assertSame(lobby, choose.initialServer.get())
        initial = InitialLobbyRoute.Rejected("no_candidate")
        routes.choose(choose)
        assertTrue(choose.initialServer.isEmpty)
        val switched = PlayerChooseInitialServerEvent(fixture.player(origin), origin)
        routes.choose(switched)
        assertSame(origin, switched.initialServer.get())
    }

    @Test
    fun `只为当前后端掉线回退，不覆盖连接失败和无候选时的原生决定`() {
        directory.upsertManaged(instance("login", 23001))
        val normal = kick(fixture.player(origin))
        routes.kick(normal)
        assertSame(lobby, (normal.result as KickedFromServerEvent.RedirectPlayer).server)
        for (event in listOf(kick(fixture.player(origin), true), kick(fixture.player()), kick(fixture.player(lobby)))) {
            val decision = event.result
            routes.kick(event)
            assertSame(decision, event.result)
        }
        fallback = ReconnectRoute.Unavailable
        val unavailable = kick(fixture.player(origin))
        val decision = unavailable.result
        routes.kick(unavailable)
        assertSame(decision, unavailable.result)
    }

    @Test
    fun `连接上报只认真实到服，同名旧会话断开不得关闭新会话`() {
        val old = fixture.player()
        val current = fixture.player()
        routes.login(PostLoginEvent(old))
        routes.login(PostLoginEvent(current))
        routes.disconnect(DisconnectEvent(old, DisconnectEvent.LoginStatus.SUCCESSFUL_LOGIN))
        fixture.target = lobby
        routes.connected(ServerPostConnectEvent(current, null))
        fixture.target = origin
        routes.connected(ServerPostConnectEvent(current, lobby))
        routes.disconnect(DisconnectEvent(current, DisconnectEvent.LoginStatus.SUCCESSFUL_LOGIN))
        assertEquals(listOf(null, "login", "game", "game"), events.takeLast(4).map { it.lastBackend })
        assertEquals(1, events.takeLast(4).map { it.connId }.distinct().size)
        assertEquals(1, events.last().backendSwitchCount)
        assertEquals("127.0.0.1", events.last().clientIp)
    }

    private fun kick(
        player: Player,
        connecting: Boolean = false,
    ) = KickedFromServerEvent(player, origin, null, connecting, KickedFromServerEvent.DisconnectPlayer.create(Component.empty()))

    private fun instance(
        id: String,
        port: Int,
    ) = ServiceInstance(id, "bukkit", "", "", "127.0.0.1:$port", "", "online", 0, 1, 1)
}

/** 只替代 Velocity 托管的接口，事件对象和 Beacon 会话跟踪均使用真实实现。 */
private class ProxyFixture {
    val servers = mutableMapOf<String, RegisteredServer>()
    private val uuid = UUID.randomUUID()
    val server =
        stub<ProxyServer> { name, args ->
            when (name) {
                "getAllServers" -> servers.values
                "getServer" -> Optional.ofNullable(servers[args[0]])
                "registerServer" -> register(args[0] as ServerInfo)
                "unregisterServer" -> servers.remove((args[0] as ServerInfo).name)
                else -> error(name)
            }
        }

    fun register(
        name: String,
        port: Int,
    ) = register(ServerInfo(name, InetSocketAddress("127.0.0.1", port)))

    var rejectedPort: Int? = null

    private fun register(info: ServerInfo): RegisteredServer {
        check(info.name !in servers && info.address.port != rejectedPort)
        return stub<RegisteredServer> { name, _ ->
            check(name == "getServerInfo")
            info
        }.also { servers[info.name] = it }
    }

    var target: RegisteredServer? = null

    fun player(current: RegisteredServer? = null): Player {
        fun connection() = (current ?: target)?.let { stub<ServerConnection> { name, _ -> if (name == "getServer") it else it.serverInfo } }
        return stub { name, _ ->
            when (name) {
                "getCurrentServer" -> Optional.ofNullable(connection())
                "getUniqueId" -> uuid
                "getUsername" -> "Sample"
                "getRemoteAddress" -> InetSocketAddress("127.0.0.1", 1234)
                "getProtocolVersion" -> ProtocolVersion.MINECRAFT_1_8
                "disconnect" -> Unit
                else -> error(name)
            }
        }
    }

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
