package top.wcpe.beacon.agent.core.messaging

import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.client.MessageSendOutcome
import top.wcpe.beacon.agent.core.client.OutboundMessage
import top.wcpe.beacon.agent.core.client.prepareIdempotentSend
import top.wcpe.beacon.agent.core.client.sendMessage
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.transport.JsonCodec
import java.util.concurrent.atomic.AtomicReference

/**
 * 跨服消息 HTTP 中转传输（ADR-0063）：
 * 把 [MessageBus] 的出站原语映射为控制面 REST 上行。
 *
 * - 上行：sendToServer / sendReply / publishTopic → 解信封 → [BeaconApiClient.sendMessage]
 *   （据信封 targetKind 建 server / player / broadcast wire 目标，广播见 FR-180 / ADR-0065）。
 * - 入站不经此：HTTP 单通道由 [MessagePollCoordinator] 长轮询取回后直调 [MessageBus.deliverInbound]，
 *   故 subscribeServerInbox / subscribeReplyInbox 只满足接口、不驱动。
 * - subscribeTopic / unsubscribeTopic 底层 no-op：topic 订阅是 [MessageBus] 本地分发表，
 *   广播经长轮询取回后按信封广播标记路由，transport 侧无订阅状态。
 *
 * 守 ADR-0005：不 import okhttp / kotlinx，只依赖 [BeaconApiClient]（其 HTTP/JSON 在适配器）与 [JsonCodec] 接口。
 *
 * @param apiClient 控制面 REST 客户端
 * @param identity  本机身份（鉴权头）
 * @param codec     信封编解码（解出站 rawJson 取结构字段）
 * @param warn      WARN 日志（发送被拒 / 失败）
 */
class HttpMessageTransport(
    private val apiClient: BeaconApiClient,
    private val identity: AgentIdentity,
    private val codec: JsonCodec,
    private val warn: (String) -> Unit = {},
) : MessageTransport {
    // 每次启动分配新标识。旧 HTTP 响应不能重开已关闭的连接，也不能把新连接置为失联。
    private val connection = AtomicReference<Any?>()

    private val sendMessage: (OutboundMessage, String, Any) -> MessageSendOutcome = { outbound, messageType, session ->
        try {
            apiClient.sendMessage(identity, outbound)
        } catch (t: Throwable) {
            connection.compareAndSet(session, null)
            val reason = "跨服消息发送失败：${t.message ?: "无错误信息"}，type=$messageType（实时消息不本地缓冲重发）"
            warn(reason)
            throw IllegalStateException(reason, t)
        }
    }

    internal fun prepareIdempotent(
        message: OutboundMessage,
        deadline: Long,
    ): () -> Int? =
        apiClient.prepareIdempotentSend(
            identity,
            message,
            deadline,
        )

    override fun start() {
        connection.set(Any())
    }

    override fun close() {
        connection.set(null)
    }

    override fun isConnected(): Boolean = connection.get() != null

    /**
     * 上行发送：解信封 → 组 wire → [BeaconApiClient.sendMessage]。解码失败关闭通道并抛错，缺 messageId 丢弃。
     * 控制面失联时标记不可用并抛错，不本地缓冲重发（ADR-0063 §8）；请求被拒亦抛错但不误判连接失效。
     * 目标从信封 targetKind/targetId 取（serverId 参数在 HTTP 下不用）。
     */
    override fun sendToServer(
        serverId: String,
        rawJson: String,
    ) {
        val session = checkNotNull(connection.get()) { "跨服消息控制面通道不可用" }
        val message =
            try {
                Message.fromMap(codec.decode(rawJson)) ?: throw IllegalArgumentException("出站信封结构非法")
            } catch (t: Throwable) {
                connection.compareAndSet(session, null)
                val reason = "出站信封解码失败：${t.message ?: "无错误信息"}"
                warn(reason)
                throw IllegalStateException(reason, t)
            }
        val messageId = message.messageId
        if (messageId == null) {
            warn("出站消息缺 messageId，丢弃 type=${message.type}")
            return
        }
        val kind = message.targetKind ?: Message.TARGET_SERVER
        val outbound =
            OutboundMessage(
                messageId = messageId,
                msgType = message.type,
                targetKind = kind,
                targetServerId = if (kind == Message.TARGET_SERVER) message.targetId else null,
                targetPlayerUuid = if (kind == Message.TARGET_PLAYER) message.targetId else null,
                correlationId = message.correlationId,
                payload = message.payload,
                sentAtMs = message.sentAt ?: System.currentTimeMillis(),
                // 广播 zone 级定向：信封 targetId 兼载可选 zone 名（FR-180）。
                targetZone = if (kind == Message.TARGET_BROADCAST) message.targetId else null,
            )
        check(connection.get() === session) { "跨服消息控制面通道已切换" }
        when (val outcome = sendMessage(outbound, message.type, session)) {
            is MessageSendOutcome.Ok -> Unit
            is MessageSendOutcome.Forbidden -> {
                val reason = "跨服消息被拒：跨 namespace 无信任，type=${message.type} target=${message.targetId}"
                warn(reason)
                throw IllegalStateException(reason)
            }

            is MessageSendOutcome.Rejected -> {
                val reason = "跨服消息被拒：${outcome.reason}，type=${message.type}"
                warn(reason)
                throw IllegalStateException(reason)
            }

            is MessageSendOutcome.Failed -> {
                connection.compareAndSet(session, null)
                val reason = "跨服消息发送失败：${outcome.reason}，type=${message.type}（实时消息不本地缓冲重发）"
                warn(reason)
                throw IllegalStateException(reason)
            }
        }
    }

    /** HTTP 回信亦是一条定向消息（目标在信封 targetId），与 sendToServer 同路；实际 reply 走 source 定向、通常不经此。 */
    override fun sendReply(
        replyChannel: String,
        rawJson: String,
    ) = sendToServer(replyChannel, rawJson)

    /** 广播上行（FR-180）：信封已带 targetKind=broadcast（可选 zone 落 targetId），与定向同路经 send 端点上行。 */
    override fun publishTopic(
        topic: String,
        rawJson: String,
    ) = sendToServer(topic, rawJson)

    override fun subscribeServerInbox(onMessage: (String) -> Unit) = Unit

    override fun subscribeReplyInbox(
        replyChannel: String,
        onMessage: (String) -> Unit,
    ) = Unit

    override fun subscribeTopic(
        topic: String,
        onMessage: (String) -> Unit,
    ) = Unit

    override fun unsubscribeTopic(topic: String) = Unit
}
