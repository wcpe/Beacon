package top.wcpe.beacon.agent.core.messaging

import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger

/** 处理经过认证的单跳和中转帧。仅允许匹配本地请求的对端返回 RPC 响应。 */
internal class PluginMessageRouter(
    private val policy: PluginMessagePolicy,
    private val link: PluginMessageLink,
    private val bus: MessageBus,
    private val relay: PluginMessageRelay,
) {
    private val frames = PluginMessageFrames(policy, bus.codec)
    private val requests = ConcurrentHashMap<String, Pair<String, String>>()
    private val queued = AtomicInteger()

    fun reset() = requests.clear()

    fun checkRoute(
        type: String,
        target: String?,
    ) {
        check(relay.discoveryAllowed() && type in policy.types) { "当前消息未获本地降级许可或已超时" }
        check(target != policy.self && !target.isNullOrBlank()) { "本地消息需要有效目标" }
        val next = policy.hub ?: target
        check(next in policy.keys && link.reachable(next)) { "目标没有可用的 Plugin Message 玩家连接" }
    }

    fun checkBroadcast(
        topic: String,
        zone: String?,
    ) {
        check(relay.available() && topic in policy.types && zone == null) { "本地广播范围未获许可" }
    }

    fun send(message: Message) {
        check(message.source == policy.self && message.type in policy.types)
        if (message.broadcast) {
            check(message.targetId == null) { "离线时不能确定分区广播范围" }
            check(fanout(message)) { "广播没有可用的玩家连接" }
            return
        }
        checkRoute(message.type, message.targetId)
        val target = requireNotNull(message.targetId)
        check(message.targetKind == Message.TARGET_SERVER)
        val id = message.messageId
        if (id != null && message.correlationId == id) {
            val pending = requireNotNull(bus.pending[id])
            requests[id] = target to message.type
            pending.whenComplete { _, _ -> requests.remove(id) }
            if (pending.isDone) return
        }
        check(forward(policy.hub ?: target, message)) { "Plugin Message 连接已断开" }
    }

    private fun forward(
        peer: String,
        message: Message,
    ): Boolean {
        if (!relay.discoveryAllowed() || peer !in policy.keys || !link.reachable(peer)) return false
        return link.send(peer, frames.seal(peer, message))
    }

    private fun fanout(message: Message): Boolean {
        var delivered = false
        for (peer in policy.keys.keys) {
            if (peer != message.source && forward(peer, message)) delivered = true
        }
        return delivered
    }

    fun receive(
        incoming: String,
        bytes: ByteArray,
    ) {
        val generation = relay.outage ?: return
        val peer = policy.hub ?: incoming
        if (peer !in policy.keys || bytes.size !in 1..PluginMessageLink.MAX_FRAME_BYTES || !relay.discoveryAllowed()) return
        if (queued.incrementAndGet() > MAX_QUEUED) {
            queued.decrementAndGet()
            return
        }
        val copy = bytes.copyOf()
        try {
            bus.outboundExecutor {
                try {
                    val message = frames.read(peer, copy)
                    if (message != null && generation === relay.outage && relay.discoveryAllowed()) accept(message)
                } catch (_: Exception) {
                    bus.warn("本地跨服消息无法处理，已丢弃")
                } finally {
                    queued.decrementAndGet()
                }
            }
        } catch (_: Exception) {
            queued.decrementAndGet()
        }
    }

    private fun accept(message: Message) {
        if (message.broadcast) {
            val valid = message.targetKind == Message.TARGET_BROADCAST && message.targetId == null && message.correlationId == null
            if (valid) {
                if (policy.proxy) fanout(message)
                bus.deliverInbound(message)
            }
        } else {
            acceptDirect(message)
        }
    }

    private fun acceptDirect(message: Message) {
        val target = message.targetId ?: return
        if (message.targetKind != Message.TARGET_SERVER || target == message.source) return
        if (target == policy.self) {
            val id = message.correlationId
            val expected = id == null || id == message.messageId || requests[id] == (message.source to message.type)
            if (expected) bus.deliverInbound(message)
        } else if (policy.proxy && !forward(target, message)) {
            bus.warn("Plugin Message 目标不可达")
        }
    }

    private companion object {
        const val MAX_QUEUED = 128
    }
}
