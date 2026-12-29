package top.wcpe.beacon.agent.core.messaging

/**
 * 跨服消息模块运行时（HTTP 中转，ADR-0063）：随注册成功启动、停机停止，把活跃门面注入 [MessagingHolder]。
 *
 * 与配置同步 / 心跳故障域隔离：启动失败仅降级（holder 保持 Disabled），不抛到接入流程。未启用
 * （messaging.enabled=false）时保持降级——由 [top.wcpe.beacon.agent.core.settings.AgentSettings] 门控，
 * 真机由运维在 config.yml 打开。取代 Legacy 的 [MessagingModule] + Redis 引导（后者在 v2 无 Redis 配置下发时本就 inert）。
 *
 * @param settings 消息运行参数（含 enabled 开关与 RPC 超时）
 * @param holder   对外门面持有者（启动成功后置活跃 [MessagingView]）
 * @param bus      消息总线（HTTP transport 注入）
 * @param poll     下行长轮询协调器
 * @param info     INFO 日志
 * @param error    ERROR 日志
 */
class MessagingRuntime(
    settings: MessagingSettings,
    private val holder: MessagingHolder,
    private val bus: MessageBus,
    private val poll: MessagePollCoordinator,
    private val info: (String) -> Unit = {},
    private val error: (String, Throwable?) -> Unit = { _, _ -> },
) {
    // 整个 Agent 身份生命周期内复用总线和门面。HTTP 主题、消息和 RPC 处理器均保存在总线中，
    // 暂停只关闭传输与挂起请求，恢复时无需业务插件重复注册。
    private val view = MessagingView(bus)
    private var desiredEnabled = settings.enabled
    private var registered = false
    private var stopped = false

    init {
        poll.connectionStateListener = ::onConnectionStateChanged
        try {
            bus.relay?.prepare()
        } catch (e: Exception) {
            bus.relay = null
            error("注册 Plugin Message 频道失败，保留 HTTP 消息", e)
        }
    }

    /** 区分接入和消息状态。已注册的插件不代表有可承载消息的在线玩家。 */
    fun statusLine(): String =
        synchronized(poll.lifecycleLock) {
            val fallback = bus.offlineRelay()
            val state =
                when {
                    stopped || !desiredEnabled -> "停用"
                    fallback != null && !fallback.discoveryAllowed() -> "Plugin Message 离线授权已过期"
                    fallback != null && !fallback.available() -> "Plugin Message 无可用玩家连接"
                    fallback != null -> "Plugin Message 降级运行"
                    !bus.isAvailable() -> "等待 Beacon 消息通道"
                    bus.relay != null -> "HTTP 已就绪，Plugin Message 已配置"
                    else -> "HTTP 已就绪"
                }
            "跨服消息通道=$state"
        }

    /** 注册成功信号。重复注册只重试已停止的轮询，不能覆盖注册前收到的开关。 */
    fun start() {
        synchronized(poll.lifecycleLock) {
            if (stopped) return
            registered = true
            if (desiredEnabled) {
                activate()
            } else {
                info("跨服消息模块未启用（messaging.enabled=false），保持降级")
            }
        }
    }

    /**
     * 热切换消息模块。注册前只记住最新意图，注册后按需启停。
     * 返回 true 表示已接受（包括幂等请求），是否已通过探测仍以 Messaging.isAvailable() 为准。
     * 已最终停机或启动调度失败时返回 false。
     */
    fun setEnabled(enabled: Boolean): Boolean =
        synchronized(poll.lifecycleLock) {
            if (stopped) return@synchronized false
            val changed = desiredEnabled != enabled
            desiredEnabled = enabled
            when {
                !registered -> true
                enabled -> activate()
                changed -> {
                    shutdownChannel("禁用跨服消息模块异常")
                    true
                }
                else -> true
            }
        }

    /** 最终停机不可逆。注销后到达的注册通知、热重载和旧轮询回调均不得重新激活。 */
    fun stop() {
        synchronized(poll.lifecycleLock) {
            if (stopped) return
            stopped = true
            shutdownChannel("停止跨服消息模块异常")
            runCatching { bus.relay?.close() }.onFailure { error("释放 Plugin Message 监听失败", it) }
        }
    }

    private fun activate(): Boolean {
        if (poll.isRunning) return true
        return try {
            holder.set(view)
            poll.start()
            info("跨服消息模块轮询已启动（HTTP 中转，首轮探测通过后开放门面）")
            true
        } catch (t: Throwable) {
            shutdownChannel("跨服消息模块启动回滚异常")
            error("跨服消息模块启动失败，降级（不影响配置同步与玩家游玩）", t)
            false
        }
    }

    private fun onConnectionStateChanged(
        connected: Boolean,
        unavailable: Boolean,
    ) {
        if (stopped || !registered || !desiredEnabled) return
        val relay = bus.relay
        if (!connected) {
            if (unavailable && bus.started && relay?.offline() == true) {
                bus.invalidatePending()
                bus.transport.close()
                info("Beacon 无法连接，跨服消息切换至已授权的 Plugin Message 通道")
            } else {
                deactivate("跨服消息通道失联清理异常")
            }
            return
        }
        try {
            val recovering = relay?.selected() == true
            if (recovering) bus.invalidatePending()
            if (recovering || !bus.isAvailable()) bus.start()
            relay?.ready()
            if (recovering) info("Beacon 恢复，跨服消息已切回 HTTP")
            holder.set(view)
        } catch (t: Throwable) {
            deactivate("跨服消息通道恢复回滚异常")
            throw t
        }
    }

    private fun shutdownChannel(errorMessage: String) {
        poll.stop()
        deactivate(errorMessage)
    }

    private fun deactivate(errorMessage: String) {
        holder.reset()
        try {
            bus.close()
        } catch (t: Throwable) {
            error(errorMessage, t)
        }
    }
}
