package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.event.EventHandler
import com.velocitypowered.api.event.PostOrder
import com.velocitypowered.api.event.connection.PluginMessageEvent
import com.velocitypowered.api.proxy.ProxyServer
import com.velocitypowered.api.proxy.ServerConnection
import com.velocitypowered.api.proxy.messages.MinecraftChannelIdentifier
import com.velocitypowered.api.proxy.server.RegisteredServer
import top.wcpe.beacon.agent.core.messaging.PluginMessageLink

/** 只使用本次 Beacon 授权的目录。留在 Velocity 手工目录中的同名服务器无权收发。 */
internal class VelocityPluginMessageLink(
    private val proxy: ProxyServer,
    private val owner: Any,
    private val directory: VelocityServerDirectory,
) : PluginMessageLink {
    private val channel = MinecraftChannelIdentifier.from(PluginMessageLink.CHANNEL)

    @Volatile
    private var listener: Listener? = null

    @Synchronized
    override fun open(receive: (peer: String, bytes: ByteArray) -> Unit) {
        if (listener != null) return
        val next = Listener(receive)
        proxy.eventManager.register(owner, PluginMessageEvent::class.java, PostOrder.FIRST, next)
        try {
            proxy.channelRegistrar.register(channel)
            listener = next
        } catch (failure: RuntimeException) {
            proxy.eventManager.unregister(owner, next)
            throw failure
        }
    }

    @Synchronized
    override fun close() {
        val previous = listener ?: return
        listener = null
        try {
            proxy.channelRegistrar.unregister(channel)
        } finally {
            proxy.eventManager.unregister(owner, previous)
        }
    }

    override fun reachable(peer: String): Boolean = carrier(peer) != null

    @Synchronized
    override fun send(
        peer: String,
        bytes: ByteArray,
    ): Boolean {
        if (bytes.size !in 1..PluginMessageLink.MAX_FRAME_BYTES) return false
        val server = carrier(peer) ?: return false
        return try {
            // Velocity 再次核对连接归属，只通过一个仍挂载在此服的玩家发送。
            server.sendPluginMessage(channel, bytes.copyOf())
        } catch (_: IllegalStateException) {
            // 玩家可能在检查与提交之间断开。
            false
        }
    }

    private fun carrier(peer: String): RegisteredServer? {
        if (listener == null) return null
        val server = directory.managed(peer) ?: return null
        return server.takeIf {
            it.playersConnected.any { player -> player.isActive && player.currentServer.orElse(null)?.server === server }
        }
    }

    private inner class Listener(private val receive: (String, ByteArray) -> Unit) : EventHandler<PluginMessageEvent> {
        override fun execute(event: PluginMessageEvent) {
            if (event.identifier != channel) return
            // 无论报文来源都在此终止转发，避免客户端发向后端或后端数据泄露给客户端。
            event.result = PluginMessageEvent.ForwardResult.handled()
            if (listener !== this || event.data.size !in 1..PluginMessageLink.MAX_FRAME_BYTES) return
            val source = event.source as? ServerConnection ?: return
            val player = source.player
            val current = event.target === player && player.isActive && player.currentServer.orElse(null) === source
            val server = source.server
            val peer = server.serverInfo.name
            if (current && directory.managed(peer) === server) receive(peer, event.data.copyOf())
        }
    }
}
