package top.wcpe.beacon.agent.bungee

import net.md_5.bungee.api.event.ServerConnectEvent
import taboolib.common.platform.event.SubscribeEvent
import top.wcpe.beacon.agent.core.proxy.InitialLobbyRoute
import top.wcpe.beacon.agent.core.proxy.InitialLobbyRouter

/** 仅接管玩家首次连入代理时的大厅落脚，不干预任何后续业务转服。 */
object BungeeInitialLobbyListener {
    @Volatile
    private var router: InitialLobbyRouter? = null

    @Volatile
    private var lookup: ManagedServerLookup? = null

    fun start(
        router: InitialLobbyRouter,
        directory: ManagedServerLookup,
    ) {
        this.lookup = directory
        this.router = router
    }

    fun stop() {
        router = null
        lookup = null
    }

    @SubscribeEvent
    fun onServerConnect(event: ServerConnectEvent) {
        if (event.reason != ServerConnectEvent.Reason.JOIN_PROXY || event.player.server != null) return
        when (val route = router?.route() ?: return) {
            is InitialLobbyRoute.Selected -> routeToManagedLobby(event, route.serverId)
            is InitialLobbyRoute.Rejected -> rejectFirstEntry(event, route.reason)
        }
    }

    private fun routeToManagedLobby(
        event: ServerConnectEvent,
        serverId: String,
    ) {
        val target = lookup?.managedServerInfo(serverId)
        if (target == null) {
            rejectFirstEntry(event, "selected_server_not_in_directory:$serverId")
            return
        }
        event.target = target
    }

    /**
     * 拒绝首次落脚。
     *
     * reason 必须打进日志：路由层有 no_snapshot / no_candidate / not_ready /
     * managed_directory_mismatch / lobby_member_mismatch 五种拒绝，对玩家都表现为同一句
     * 「当前没有可用大厅」。此前 reason 被直接丢弃，线上只能看到玩家被踢，
     * 无法判断是 Beacon 没给快照、快照未就绪，还是受管目录与大厅成员对不上。
     */
    private fun rejectFirstEntry(
        event: ServerConnectEvent,
        reason: String,
    ) {
        logger.warning(
            "首次大厅落脚被拒绝：玩家=${event.player.name} 原因=$reason " +
                "（no_snapshot=Beacon 未下发快照；no_candidate=候选为空；not_ready=快照未就绪；" +
                "managed_directory_mismatch=候选不在受管目录；lobby_member_mismatch=候选不是大厅成员）",
        )
        event.isCancelled = true
        event.player.disconnect("当前没有可用大厅，请稍后重试")
    }

    private val logger = java.util.logging.Logger.getLogger(BungeeInitialLobbyListener::class.java.name)
}
