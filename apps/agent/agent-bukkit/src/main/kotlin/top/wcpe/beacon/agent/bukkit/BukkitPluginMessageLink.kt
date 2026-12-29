package top.wcpe.beacon.agent.bukkit

import top.wcpe.beacon.agent.core.messaging.PluginMessageLink
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap

/** Bukkit 只有通往代理的一跳。载体玩家不代表消息发件人，身份及路由由核心校验。 */
internal class BukkitPluginMessageLink<P : Any>(
    private val platform: ChannelPlatform<P>,
) : PluginMessageLink {
    @Volatile
    private var current: Session<P>? = null
    private var installed: Session<P>? = null

    @Synchronized
    override fun open(receive: (String, ByteArray) -> Unit) {
        if (current != null) return
        current = Session(receive)
        platform.global(::reconcile)
    }

    @Synchronized
    override fun close() {
        val previous = current ?: return
        current = null
        previous.clear()
        platform.global(::reconcile)
    }

    /** 异步接入和撤销可能先后排队。只安装最后一次请求的通道，不让旧关闭任务注销新通道。 */
    @Synchronized
    private fun reconcile() {
        val next = current
        if (installed === next) return
        if (installed != null) {
            installed = null
            platform.unregister()
        }
        if (next != null) {
            platform.register(next)
            installed = next
        }
    }

    override fun reachable(peer: String): Boolean = current?.carrier() != null

    override fun send(
        peer: String,
        bytes: ByteArray,
    ): Boolean {
        if (bytes.size !in 1..PluginMessageLink.MAX_FRAME_BYTES) return false
        val session = current ?: return false
        val carrier = session.carrier() ?: return false
        return platform.enqueue(carrier.value, bytes.copyOf()) {
            current === session && session.owns(carrier.key, carrier.value)
        }
    }

    /** 每次注册独享一份载体集合，读写不需要在异步线程访问 Bukkit 玩家 API。 */
    internal class Session<P : Any>(
        @Volatile private var receive: ((String, ByteArray) -> Unit)?,
    ) {
        private val players = ConcurrentHashMap<UUID, P>()

        fun register(
            id: UUID,
            player: P,
        ) {
            if (receive != null) players[id] = player
        }

        fun unregister(
            id: UUID,
            player: P,
        ) {
            // 旧连接退出时，同一 UUID 可能已由新连接接管。
            players.computeIfPresent(id) { _, active -> if (active === player) null else active }
        }

        fun carrier(): Map.Entry<UUID, P>? = players.entries.firstOrNull()

        fun owns(
            id: UUID,
            player: P,
        ): Boolean = players[id] === player

        fun incoming(
            channel: String,
            bytes: ByteArray,
        ) {
            if (channel == PluginMessageLink.CHANNEL && bytes.size in 1..PluginMessageLink.MAX_FRAME_BYTES) {
                receive?.invoke("", bytes)
            }
        }

        fun clear() {
            receive = null
            players.clear()
        }
    }
}

internal interface ChannelPlatform<P : Any> {
    fun global(action: () -> Unit)

    fun register(session: BukkitPluginMessageLink.Session<P>)

    fun unregister()

    fun enqueue(
        player: P,
        bytes: ByteArray,
        active: () -> Boolean,
    ): Boolean
}
