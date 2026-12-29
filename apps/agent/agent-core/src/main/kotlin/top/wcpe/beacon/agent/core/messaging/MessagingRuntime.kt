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
    private val refreshDirectory: (() -> Boolean)? = null,
) {
    // 整个 Agent 身份生命周期内复用总线和门面。HTTP 主题、消息和 RPC 处理器均保存在总线中，
    // 暂停只关闭传输与挂起请求，恢复时无需业务插件重复注册。
    private val view = MessagingView(bus)
    private var desiredEnabled = settings.enabled
    private var registered = false
    private var stopped = false

    init {
        poll.connectionStateListener = ::onConnectionStateChanged
    }

    private var recovering = false

    /** 消息通道单独报告可用性，注册成功不代表可以处理跨服请求。 */
    fun statusLine(): String =
        synchronized(poll.lifecycleLock) {
            val state =
                when {
                    stopped || !desiredEnabled -> "停用"
                    recovering -> "等待 Beacon 重连"
                    !bus.isAvailable() -> "等待 Beacon 消息通道"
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
        if (!connected) {
            recovering = unavailable
            deactivate("跨服消息通道失联清理异常")
            return
        }
        try {
            if (!bus.isAvailable()) bus.start()
            if (recovering) {
                recovering = false
                recoverDirectory(bus.outboundGeneration.get())
            }
            holder.set(view)
        } catch (t: Throwable) {
            deactivate("跨服消息通道恢复回滚异常")
            throw t
        }
    }

    /** 重连时后端可能尚未注册完。仅重读权威目录，不自动重发任何业务消息。 */
    private fun recoverDirectory(generation: Long) {
        val refresh = refreshDirectory ?: return
        for (delay in DIRECTORY_CHECKS_MS) {
            runCatching {
                bus.scheduleTimeout(delay) {
                    if (generation == bus.outboundGeneration.get() && bus.isAvailable()) refresh()
                }
            }.onFailure { error("代理目录等待下一轮同步", it) }
        }
    }

    private fun shutdownChannel(errorMessage: String) {
        recovering = false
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

    private companion object {
        val DIRECTORY_CHECKS_MS = longArrayOf(100L, 1500L, 5000L)
    }
}
