package top.wcpe.beacon.agent.core.messaging

import top.wcpe.beacon.agent.core.transport.JsonCodec
import java.nio.charset.StandardCharsets.UTF_8
import java.security.MessageDigest
import javax.crypto.Mac

/** 连接一跳一签，签名覆盖协议、命名空间、方向与原始 JSON。先验证来源与帧，再解析业务数据。 */
internal class PluginMessageFrames(
    private val policy: PluginMessagePolicy,
    private val codec: JsonCodec,
    private val now: () -> Long = System::currentTimeMillis,
) {
    private val recent = LinkedHashMap<Pair<String, String>, Long>()

    fun seal(
        peer: String,
        message: Message,
    ): ByteArray {
        val raw = codec.encode(message.toMap()).toByteArray(UTF_8)
        require(raw.size <= PluginMessageLink.MAX_FRAME_BYTES - TAG_SIZE) { "Plugin Message 超出单帧上限" }
        return tag(peer, policy.self, peer, raw) + raw
    }

    fun read(
        peer: String,
        bytes: ByteArray,
    ): Message? {
        val content = authenticatedBody(peer, bytes) ?: return null
        // 只允许沿认证后的发送方回信，忽略信封中的自定义频道。
        return Message.fromMap(codec.decode(String(content, UTF_8)))
            ?.takeIf { authorized(peer, it) && fresh(it) }
            ?.copy(replyTo = null)
    }

    private fun authenticatedBody(
        peer: String,
        bytes: ByteArray,
    ): ByteArray? {
        if (bytes.size !in (TAG_SIZE + 1)..PluginMessageLink.MAX_FRAME_BYTES || peer !in policy.keys) return null
        val raw = bytes.copyOfRange(TAG_SIZE, bytes.size)
        val expected = tag(peer, peer, policy.self, raw)
        return raw.takeIf { MessageDigest.isEqual(expected, bytes.copyOf(TAG_SIZE)) }
    }

    private fun authorized(
        peer: String,
        message: Message,
    ): Boolean {
        val sender = message.source
        val validSender = !sender.isNullOrBlank() && sender != policy.self && (!policy.proxy || sender == peer)
        return validSender && message.version == Message.CURRENT_VERSION && message.type in policy.types
    }

    private fun fresh(message: Message): Boolean {
        val id = message.messageId
        return !id.isNullOrBlank() && message.sentAt != null && accept(requireNotNull(message.source) to id, message.sentAt)
    }

    @Synchronized
    private fun accept(
        key: Pair<String, String>,
        sentAt: Long,
    ): Boolean {
        val time = now()
        if (sentAt !in (time - MAX_AGE_MS)..(time + CLOCK_SKEW_MS)) return false
        val iterator = recent.entries.iterator()
        while (iterator.hasNext() && iterator.next().value < time) iterator.remove()
        val accepted = key !in recent && recent.size < REPLAY_LIMIT
        if (accepted) recent[key] = time + MAX_AGE_MS + CLOCK_SKEW_MS
        return accepted
    }

    private fun tag(
        peer: String,
        from: String,
        to: String,
        body: ByteArray,
    ): ByteArray {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(policy.keys.getValue(peer))
        mac.update(listOf(PluginMessageLink.CHANNEL, policy.namespace, from, to, "").joinToString("\n").toByteArray(UTF_8))
        return mac.doFinal(body)
    }

    private companion object {
        const val TAG_SIZE = 32
        const val MAX_AGE_MS = 30_000L
        const val CLOCK_SKEW_MS = 5_000L
        const val REPLAY_LIMIT = 8192
    }
}
