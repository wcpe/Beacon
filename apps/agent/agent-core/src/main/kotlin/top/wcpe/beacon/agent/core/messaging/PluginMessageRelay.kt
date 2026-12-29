package top.wcpe.beacon.agent.core.messaging

import java.util.concurrent.TimeUnit

/**
 * 经一台受信 Velocity 转发。后端只有一条上行链路，代理只投递至明确许可、存在实际载体的后端。
 * 完整的 HTTP 探测是开启降级能力的前提。离线不会续期，明确拒绝和停用会立即撤销。
 */
internal class PluginMessageRelay(
    private val policy: PluginMessagePolicy,
    private val link: PluginMessageLink,
    private val bus: MessageBus,
    private val bindingValid: () -> Boolean = { true },
    private val refreshDirectory: (() -> Boolean)? = null,
    private val nanoTime: () -> Long = System::nanoTime,
) {
    val router = PluginMessageRouter(policy, link, bus, this)
    private var primed = false

    @Volatile
    private var lastSuccess: Long? = null

    @Volatile
    var outage: Set<String>? = null
        private set

    /** 先登记频道，Velocity 才能在后端握手时宣告。业务仍须等待授权探测和断线判定。 */
    fun prepare() {
        if (primed) return
        link.open(router::receive)
        primed = true
    }

    fun ready() {
        prepare()
        lastSuccess = nanoTime()
        val previous = outage
        outage = null
        if (previous != null && policy.proxy && refreshDirectory != null) {
            recoverPeers(previous, bus.outboundGeneration.get(), 0)
        }
    }

    fun offline(): Boolean {
        if (!recent()) return false
        if (outage == null) outage = policy.keys.keys.filterTo(linkedSetOf(), link::reachable)
        return true
    }

    /**
     * 重启后的第一次发现可能只有较早注册的后端。立即重新读取权威目录，若原有玩家连接仍缺失，
     * 在下一次常规轮询前有限重试。旧名单仅决定是否重试，不能据此重新授权或补回服务器。
     */
    private fun recoverPeers(
        previous: Set<String>,
        generation: Long,
        attempt: Int,
    ) {
        val refresh = refreshDirectory ?: return
        if (attempt >= RECOVERY_DELAYS.size) return
        runCatching {
            bus.scheduleTimeout(RECOVERY_DELAYS[attempt]) {
                if (generation != bus.outboundGeneration.get() || selected() || !bindingValid()) return@scheduleTimeout
                val complete = runCatching { refresh() && previous.all(link::reachable) }.getOrDefault(false)
                if (!complete) recoverPeers(previous, generation, attempt + 1)
            }
        }.onFailure { bus.warn("代理恢复后无法安排目录复核，等待下一轮常规同步") }
    }

    fun reset() {
        outage = null
        lastSuccess = null
        router.reset()
    }

    fun close() {
        reset()
        if (primed) link.close()
        primed = false
    }

    fun selected(): Boolean = outage != null

    fun discoveryAllowed(): Boolean = selected() && recent()

    fun available(): Boolean = discoveryAllowed() && policy.keys.keys.any(link::reachable)

    private fun recent(): Boolean {
        val seen = lastSuccess ?: return false
        return bindingValid() && nanoTime() - seen in 0 until OFFLINE_LIMIT_NANOS
    }

    private companion object {
        val RECOVERY_DELAYS = longArrayOf(50L, 500L, 1000L, 2000L, 4000L)
        val OFFLINE_LIMIT_NANOS = TimeUnit.MINUTES.toNanos(15)
    }
}
