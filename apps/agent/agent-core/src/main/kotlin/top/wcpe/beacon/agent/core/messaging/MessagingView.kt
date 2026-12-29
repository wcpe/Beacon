package top.wcpe.beacon.agent.core.messaging

import top.wcpe.beacon.agent.api.IncomingMessage
import top.wcpe.beacon.agent.api.ListenerHandle
import top.wcpe.beacon.agent.api.MessageHandler
import top.wcpe.beacon.agent.api.Messaging
import top.wcpe.beacon.agent.api.TopicHandler
import java.util.concurrent.CompletableFuture

/**
 * [Messaging] Java 门面的 core 实现：把对外调用委托给 [MessageBus]。
 *
 * 把 Kotlin 侧的 MessageContext / Message 适配为 Java API 的 IncomingMessage，
 * 业务插件无需感知 core 内部类型。
 */
class MessagingView(private val bus: MessageBus) : Messaging {
    override fun isAvailable(): Boolean = bus.isAvailable()

    override fun send(
        targetServerId: String,
        type: String,
        payload: Any?,
    ) {
        bus.send(targetServerId, type, payload)
    }

    override fun sendIdempotent(
        targetServerId: String,
        type: String,
        payload: Any?,
        ttlMillis: Long,
    ) = bus.sendIdempotent(targetServerId, type, payload, ttlMillis)

    override fun call(
        targetServerId: String,
        type: String,
        payload: Any?,
    ): CompletableFuture<Any?> {
        return bus.call(targetServerId, type, payload)
    }

    override fun publish(
        topic: String,
        payload: Any?,
    ) {
        bus.publish(topic, payload)
    }

    /** zone 级定向广播（FR-180 重载）：覆盖接口默认实现，把 zone 透传给 [MessageBus.publish] 做 zone 过滤。 */
    override fun publish(
        topic: String,
        payload: Any?,
        zone: String?,
    ) {
        bus.publish(topic, payload, zone)
    }

    override fun subscribe(
        topic: String,
        handler: TopicHandler,
    ): ListenerHandle {
        val registered: (Message) -> Unit = { message -> handler.handle(topic, message.payload) }
        bus.subscribe(topic, registered)
        return ListenerHandle {
            // 按本次注册的回调注销，避免旧句柄在新订阅生效后撤掉传输层的同名主题。
            bus.topicHandlers.computeIfPresent(topic) { _, current ->
                if (current !== registered) return@computeIfPresent current
                bus.transport.unsubscribeTopic(topic)
                null
            }
        }
    }

    override fun sendToPlayer(
        playerName: String,
        type: String,
        payload: Any?,
    ): Boolean {
        return bus.sendToPlayer(playerName, type, payload)
    }

    override fun on(
        type: String,
        handler: MessageHandler,
    ): ListenerHandle {
        val registered: (MessageContext) -> Unit = { context -> handler.handle(ContextIncomingMessage(context)) }
        bus.on(type, registered)
        return ListenerHandle { bus.typeHandlers.remove(type, registered) }
    }

    /** 把 MessageContext 适配为 Java API 的 IncomingMessage。 */
    private class ContextIncomingMessage(private val context: MessageContext) : IncomingMessage {
        override fun type(): String = context.message.type

        override fun payload(): Any? = context.payload()

        override fun source(): String? = context.message.source

        override fun isRequest(): Boolean = context.isRequest()

        override fun reply(payload: Any?) = context.reply(payload)
    }
}
