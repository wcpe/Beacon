package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.command.CommandMeta
import com.velocitypowered.api.event.connection.DisconnectEvent
import com.velocitypowered.api.event.connection.PostLoginEvent
import com.velocitypowered.api.event.player.KickedFromServerEvent
import com.velocitypowered.api.event.player.PlayerChooseInitialServerEvent
import com.velocitypowered.api.event.player.ServerPostConnectEvent
import com.velocitypowered.api.proxy.ProxyServer
import taboolib.common.platform.Plugin
import taboolib.common.platform.event.PostOrder
import taboolib.common.platform.event.SubscribeEvent
import taboolib.common.platform.function.server
import taboolib.common.platform.function.warning
import taboolib.module.configuration.Config
import taboolib.module.configuration.Configuration
import taboolib.platform.VelocityPlugin
import top.wcpe.beacon.agent.core.identity.AgentCredentialsStore
import top.wcpe.beacon.agent.core.identity.ProxyListenerEndpoint
import top.wcpe.beacon.agent.core.lifecycle.RegistrationPreflightRunner
import top.wcpe.beacon.agent.core.messaging.PluginMessageLink
import top.wcpe.beacon.agent.proxy.ProxyHost
import top.wcpe.beacon.agent.proxy.ProxyRuntime
import top.wcpe.beacon.agent.proxy.ProxySession
import java.net.InetSocketAddress

/** 由 TabooLib 在 Velocity 初始化事件中完成配置注入后启动；不在构造器中请求平台代理。 */
internal object BeaconAgentVelocity : Plugin(), ProxyHost<VelocityServerDirectory> {
    @Config("config.yml")
    lateinit var config: Configuration

    override val platformName = "Velocity"
    private val proxy get() = server<ProxyServer>()
    private var runtime: ProxyRuntime<VelocityServerDirectory>? = null
    private var command: VelocityCommand? = null
    private var meta: CommandMeta? = null

    @Volatile
    private var events: VelocityEvents? = null

    override fun onEnable() {
        val agent = ProxyRuntime(this, config)
        runtime = agent
        agent.enable()
    }

    override fun onDisable() {
        runtime?.disable()
        runtime = null
        meta?.let { proxy.commandManager.unregister(it) }
        meta = null
        command = null
    }

    override fun listeners() = proxy.boundAddress.let { listOf(ProxyListenerEndpoint(it.hostString, it.port, 0)) }

    override fun newDirectory() = VelocityServerDirectory(proxy)

    override fun pluginMessageLink(directory: VelocityServerDirectory): PluginMessageLink =
        VelocityPluginMessageLink(proxy, VelocityPlugin.getInstance(), directory)

    override fun onlineCount() = proxy.playerCount

    override fun backendAddresses() =
        proxy.allServers.map {
            // Velocity 允许未解析地址；只有慢刷线程需要把域名转为 Socket 可直接连接的地址。
            val address = it.serverInfo.address
            if (address.isUnresolved) InetSocketAddress(address.hostString, address.port) else address
        }

    override fun dispatch(command: String) {
        proxy.commandManager.executeAsync(proxy.consoleCommandSource, command).whenComplete { handled, failure ->
            if (failure != null || handled != true) warning("Velocity 控制台命令执行失败：${failure?.javaClass?.simpleName ?: "未匹配命令"}")
        }
    }

    override fun shutdown() = proxy.shutdown()

    override fun registerJoin(
        credentials: AgentCredentialsStore,
        onJoined: () -> Unit,
        preflight: RegistrationPreflightRunner,
    ) {
        val descriptor = proxy.commandManager.metaBuilder("beacon").plugin(VelocityPlugin.getInstance()).build()
        val handler = VelocityCommand(credentials, onJoined).also { it.preflightRunner = preflight }
        proxy.commandManager.register(descriptor, handler)
        meta = descriptor
        command = handler
    }

    override fun start(session: ProxySession<VelocityServerDirectory>) {
        events = VelocityEvents(session.directory::managed, session.initial::route, { session.reconnect.route(it) }, session.tracker)
        command?.operations = session.commands
    }

    override fun stop() {
        command?.operations = null
        events = null
    }

    @SubscribeEvent(postOrder = PostOrder.EARLY)
    fun choose(event: PlayerChooseInitialServerEvent) {
        events?.choose(event)
    }

    @SubscribeEvent
    fun kick(event: KickedFromServerEvent) {
        events?.kick(event)
    }

    @SubscribeEvent
    fun login(event: PostLoginEvent) {
        events?.login(event)
    }

    @SubscribeEvent
    fun connected(event: ServerPostConnectEvent) {
        events?.connected(event)
    }

    @SubscribeEvent
    fun disconnect(event: DisconnectEvent) {
        events?.disconnect(event)
    }
}
