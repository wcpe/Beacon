package top.wcpe.beacon.agent.core.messaging

/** 原生游戏连接上的一跳载体。代理用受管连接确定来源，后端只信任配置的代理和验证后的信封。 */
interface PluginMessageLink {
    fun open(receive: (peer: String, bytes: ByteArray) -> Unit)

    fun send(
        peer: String,
        bytes: ByteArray,
    ): Boolean

    fun reachable(peer: String): Boolean

    fun close()

    companion object {
        const val CHANNEL = "beacon:relay_v1"
        const val MAX_FRAME_BYTES = 30 * 1024
    }
}
