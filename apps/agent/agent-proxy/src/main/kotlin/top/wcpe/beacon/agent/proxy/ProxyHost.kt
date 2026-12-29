package top.wcpe.beacon.agent.proxy

import top.wcpe.beacon.agent.core.connection.ProxyConnectionTracker
import top.wcpe.beacon.agent.core.identity.AgentCredentialsStore
import top.wcpe.beacon.agent.core.identity.ProxyListenerEndpoint
import top.wcpe.beacon.agent.core.lifecycle.AgentLifecycle
import top.wcpe.beacon.agent.core.lifecycle.RegistrationPreflightRunner
import top.wcpe.beacon.agent.core.messaging.PluginMessageLink
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import top.wcpe.beacon.agent.core.proxy.InitialLobbyRouter
import top.wcpe.beacon.agent.core.proxy.ManagedDirectorySnapshot
import top.wcpe.beacon.agent.core.proxy.ProxyServerDirectory
import top.wcpe.beacon.agent.core.proxy.ReconnectRouter
import java.net.SocketAddress

/** 代理的原生能力。每个制品只编入一个实现；平台名和通信角色严格分离。 */
internal interface ProxyHost<D : ProxyServerDirectory> {
    val platformName: String

    fun listeners(): List<ProxyListenerEndpoint>

    fun newDirectory(): D

    fun pluginMessageLink(directory: D): PluginMessageLink? = null

    fun onlineCount(): Int

    fun backendAddresses(): List<SocketAddress>

    fun dispatch(command: String)

    fun shutdown()

    fun registerJoin(
        credentials: AgentCredentialsStore,
        onJoined: () -> Unit,
        preflight: RegistrationPreflightRunner,
    )

    fun start(session: ProxySession<D>)

    fun stop()
}

/** 已获授权的一轮代理运行时，路由、命令、连接均指向同一份数据库身份与目录快照。 */
internal class ProxySession<D : ProxyServerDirectory>(
    val directory: D,
    val initial: InitialLobbyRouter,
    val reconnect: ReconnectRouter,
    val tracker: ProxyConnectionTracker,
    val commands: ProxyOperations,
)

internal class ProxyOperations(
    val lifecycle: AgentLifecycle,
    val adapter: PlatformAdapter,
    val snapshot: () -> ManagedDirectorySnapshot,
    val reload: ProxyReload,
    val messagingStatus: () -> String,
)
