package top.wcpe.beacon.agent.bungee

import net.md_5.bungee.api.ProxyServer
import taboolib.common.platform.Plugin
import taboolib.common.platform.function.info
import taboolib.common.platform.function.warning
import taboolib.module.configuration.Config
import taboolib.module.configuration.Configuration
import top.wcpe.beacon.agent.core.identity.AgentCredentialsStore
import top.wcpe.beacon.agent.core.identity.ProxyListenerEndpoint
import top.wcpe.beacon.agent.core.lifecycle.RegistrationPreflightRunner
import top.wcpe.beacon.agent.proxy.ProxyHost
import top.wcpe.beacon.agent.proxy.ProxyRuntime
import top.wcpe.beacon.agent.proxy.ProxySession

/** 只把 BungeeCord 公开能力交给共享代理运行时。 */
internal object BeaconAgentBungee : Plugin(), ProxyHost<BungeeServerDirectory> {
    @Config("config.yml")
    lateinit var config: Configuration

    private val proxy get() = ProxyServer.getInstance()
    private var runtime: ProxyRuntime<BungeeServerDirectory>? = null
    override val platformName = "BungeeCord"

    override fun onEnable() {
        val agent = ProxyRuntime(this, config)
        runtime = agent
        agent.enable()
    }

    override fun onDisable() {
        runtime?.disable()
        runtime = null
    }

    override fun listeners() =
        proxy.config.listeners.mapIndexed { index, listener ->
            ProxyListenerEndpoint(listener.host.hostString, listener.host.port, index)
        }

    override fun newDirectory() = BungeeServerDirectory()

    override fun onlineCount() = proxy.onlineCount

    override fun backendAddresses() = proxy.servers.values.map { it.socketAddress }

    override fun dispatch(command: String) {
        proxy.pluginManager.dispatchCommand(proxy.console, command)
    }

    override fun shutdown() = proxy.stop()

    override fun registerJoin(
        credentials: AgentCredentialsStore,
        onJoined: () -> Unit,
        preflight: RegistrationPreflightRunner,
    ) {
        BeaconJoinCommand.register(
            credentials,
            onJoined,
            BeaconJoinCommand.JoinLogger(info = ::info, warning = ::warning),
            preflight,
        )
    }

    override fun start(session: ProxySession<BungeeServerDirectory>) {
        with(session.commands) { BeaconAgentCommand.register(lifecycle, adapter, snapshot, reload::run) }
        BungeeInitialLobbyListener.start(session.initial, session.directory)
        BungeeReconnectListener.start(session.reconnect, session.directory)
        BungeeConnectionListener.tracker = session.tracker
    }

    override fun stop() {
        BungeeInitialLobbyListener.stop()
        BungeeReconnectListener.stop()
        BungeeConnectionListener.tracker = null
    }
}
