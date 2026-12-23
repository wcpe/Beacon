package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.event.connection.DisconnectEvent
import com.velocitypowered.api.event.connection.PostLoginEvent
import com.velocitypowered.api.event.player.KickedFromServerEvent
import com.velocitypowered.api.event.player.PlayerChooseInitialServerEvent
import com.velocitypowered.api.event.player.ServerPostConnectEvent
import com.velocitypowered.api.proxy.Player
import com.velocitypowered.api.proxy.server.RegisteredServer
import net.kyori.adventure.text.Component
import top.wcpe.beacon.agent.core.connection.ProxyConnectionTracker
import top.wcpe.beacon.agent.core.proxy.InitialLobbyRoute
import top.wcpe.beacon.agent.core.proxy.ReconnectRoute
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.logging.Logger

/** 一次有效身份独占一组路由及会话，事件只消费内存快照。 */
internal class VelocityEvents(
    private val managed: (String) -> RegisteredServer?,
    private val initial: () -> InitialLobbyRoute,
    private val reconnect: (String) -> ReconnectRoute,
    private val tracker: ProxyConnectionTracker,
) {
    private val sessions = ConcurrentHashMap<UUID, Player>()
    private val log = Logger.getLogger(javaClass.name)

    fun choose(event: PlayerChooseInitialServerEvent) {
        if (event.player.currentServer.isPresent) return
        val route = initial()
        val target = (route as? InitialLobbyRoute.Selected)?.let { managed(it.serverId) }
        event.setInitialServer(target)
        if (target == null) {
            log.warning("首次大厅落脚被拒绝：$route")
            event.player.disconnect(Component.text("当前没有可用大厅，请稍后重试"))
        }
    }

    fun kick(event: KickedFromServerEvent) {
        // 切服被拒、首次连接失败及失败回退重试绝不能继续改写目标，否则可能形成循环。
        if (event.kickedDuringServerConnect()) return
        val current = event.player.currentServer.orElse(null) ?: return
        if (current.server !== event.server) return
        val from = event.server.serverInfo.name
        val route = reconnect(from) as? ReconnectRoute.Selected ?: return
        val target = managed(route.serverId) ?: return
        if (target.serverInfo.name != from) {
            event.result = KickedFromServerEvent.RedirectPlayer.create(target)
            log.info("回退路由命中层级=${route.reason}，原服=$from，目标=${route.serverId}")
        }
    }

    fun login(event: PostLoginEvent) {
        val player = event.player
        sessions.compute(player.uniqueId) { id, previous ->
            if (previous != null && previous !== player) tracker.onDisconnect(id.toString(), "quit", null)
            if (previous !== player) {
                tracker.onConnect(
                    id.toString(),
                    player.username,
                    player.remoteAddress.address?.hostAddress,
                    player.protocolVersion.protocol,
                )
            }
            player
        }
    }

    fun connected(event: ServerPostConnectEvent) {
        sessions.computeIfPresent(event.player.uniqueId) { id, player ->
            if (player === event.player) {
                player.currentServer.ifPresent { tracker.onBackend(id.toString(), it.serverInfo.name) }
            }
            player
        }
    }

    fun disconnect(event: DisconnectEvent) {
        // 旧会话的 DisconnectEvent 可能比同 UUID 的新 PostLogin 更晚到达。
        sessions.computeIfPresent(event.player.uniqueId) { id, player ->
            if (player === event.player) {
                tracker.onDisconnect(id.toString(), "quit", null)
                null
            } else {
                player
            }
        }
    }
}
