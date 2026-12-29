package top.wcpe.beacon.agent.bukkit

import org.bukkit.Bukkit
import org.bukkit.entity.Player
import org.bukkit.event.EventHandler
import org.bukkit.event.HandlerList
import org.bukkit.event.Listener
import org.bukkit.event.player.PlayerJoinEvent
import org.bukkit.event.player.PlayerQuitEvent
import org.bukkit.event.player.PlayerRegisterChannelEvent
import org.bukkit.event.player.PlayerUnregisterChannelEvent
import org.bukkit.plugin.messaging.PluginMessageListener
import taboolib.platform.BukkitPlugin
import taboolib.platform.util.submit
import top.wcpe.beacon.agent.core.messaging.PluginMessageLink.Companion.CHANNEL

/** 注册操作归全局调度器，玩家读写归实体调度器。原生消息只经过一条玩家连接，不广播。 */
internal class BukkitChannelPlatform(
    private val adapter: BukkitPlatformAdapter,
) : ChannelPlatform<Player> {
    private val plugin get() = BukkitPlugin.getInstance()
    private var listener: ChannelListener? = null

    override fun global(action: () -> Unit) {
        // 插件卸载时 Bukkit 已禁止创建新任务，在卸载回调内直接撤销自己的注册。
        if (plugin.isEnabled) adapter.runSync(action) else action()
    }

    override fun register(session: BukkitPluginMessageLink.Session<Player>) {
        if (!plugin.isEnabled) return
        val messenger = Bukkit.getMessenger()
        val events = ChannelListener(session)
        listener = events
        try {
            messenger.registerOutgoingPluginChannel(plugin, CHANNEL)
            messenger.registerIncomingPluginChannel(plugin, CHANNEL, events)
            Bukkit.getPluginManager().registerEvents(events, plugin)
            // 注册可能晚于首次登录。只在所属区域查询连接实际宣告的频道。
            Bukkit.getOnlinePlayers().forEach { player ->
                onPlayer(player) { events.inspect(player) }
            }
        } catch (e: Exception) {
            unregister()
            session.clear()
            adapter.warn("注册 Beacon 插件消息通道失败（${e.javaClass.simpleName}）")
        }
    }

    override fun unregister() {
        val events = listener ?: return
        listener = null
        HandlerList.unregisterAll(events)
        val messenger = Bukkit.getMessenger()
        messenger.unregisterIncomingPluginChannel(plugin, CHANNEL, events)
        messenger.unregisterOutgoingPluginChannel(plugin, CHANNEL)
    }

    override fun enqueue(
        player: Player,
        bytes: ByteArray,
        active: () -> Boolean,
    ): Boolean =
        onPlayer(player) {
            if (active() && player.isOnline && CHANNEL in player.listeningPluginChannels) {
                player.sendPluginMessage(plugin, CHANNEL, bytes)
            }
        }

    /** 某个已离线实体调度失败时，其他连接仍可以提供通道。 */
    private fun onPlayer(
        player: Player,
        action: () -> Unit,
    ): Boolean =
        try {
            player.submit { action() }
            true
        } catch (e: Exception) {
            adapter.warn("调度 Beacon 插件消息失败（${e.javaClass.simpleName}）")
            false
        }

    private class ChannelListener(
        private val session: BukkitPluginMessageLink.Session<Player>,
    ) : Listener, PluginMessageListener {
        fun inspect(player: Player) {
            if (player.isOnline && CHANNEL in player.listeningPluginChannels) {
                session.register(player.uniqueId, player)
            }
        }

        @EventHandler
        fun onJoin(event: PlayerJoinEvent) = inspect(event.player)

        @EventHandler
        fun onRegister(event: PlayerRegisterChannelEvent) {
            if (event.channel == CHANNEL) inspect(event.player)
        }

        @EventHandler
        fun onUnregister(event: PlayerUnregisterChannelEvent) {
            if (event.channel == CHANNEL) session.unregister(event.player.uniqueId, event.player)
        }

        @EventHandler
        fun onQuit(event: PlayerQuitEvent) = session.unregister(event.player.uniqueId, event.player)

        override fun onPluginMessageReceived(
            channel: String,
            player: Player,
            message: ByteArray,
        ) {
            if (session.owns(player.uniqueId, player)) session.incoming(channel, message)
        }
    }
}
