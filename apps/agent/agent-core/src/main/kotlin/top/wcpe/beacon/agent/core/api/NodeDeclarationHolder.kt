package top.wcpe.beacon.agent.core.api

import top.wcpe.beacon.agent.api.DeclarationOutcome
import top.wcpe.beacon.agent.api.NodeDeclaration
import top.wcpe.beacon.agent.api.SelfDeclaration
import top.wcpe.beacon.agent.core.identity.AgentIdentity

/**
 * 声明只在当前节点的这次运行内保留。控制面重启后注册表为空，每次同身份注册成功都要补报。
 * 容量和标签分别刷新，缺省字段沿用，显式的 0 和空标签集也必须重放。
 */
class NodeDeclarationHolder(
    private val warn: (String) -> Unit = {},
) : SelfDeclaration {
    // 只保护注册、停机和启动期交接。注册监听器和停机都不等网络请求。
    private val gate = Any()
    private var startup = DeclarationMemory()

    @Volatile
    private var current: Registration? = null

    private data class Owner(val namespace: String, val serverId: String, val identityId: String, val bootId: String)

    private class Registration(val delegate: SelfDeclaration, val owner: Owner?, val memory: DeclarationMemory) {
        val generation = Any()
    }

    /** 切换到本轮注册。只在同一身份内复用声明，旧轮排队的补报自动失效。 */
    @JvmOverloads
    fun set(
        declaration: SelfDeclaration,
        identity: AgentIdentity? = null,
        dispatch: (() -> Unit) -> Unit = { it() },
        onReplayed: () -> Unit = {},
    ) {
        val registration =
            synchronized(gate) {
                val previous = current
                val owner = identity?.let { Owner(it.namespace, it.serverId, it.identityId, it.bootId) }
                val memory =
                    when {
                        previous == null -> startup
                        previous.owner == owner -> previous.memory
                        else -> DeclarationMemory()
                    }
                startup = DeclarationMemory()
                Registration(declaration, owner, memory).also { current = it }
            }
        if (registration.memory.hasContent) dispatch { replay(registration, onReplayed) }
    }

    /** 解除所有引用。进行中的旧请求只能更新它自己的旧缓存。 */
    fun reset() {
        synchronized(gate) {
            current = null
            startup = DeclarationMemory()
        }
    }

    override fun declare(declaration: NodeDeclaration?): DeclarationOutcome {
        val memory =
            synchronized(gate) {
                val active = current
                val state = active?.memory ?: startup
                // 先登记发送意图，确保连第一条在途声明也不会被并发的重注册漏掉。
                if (declaration != null) state.hasContent = true
                if (active == null) {
                    if (declaration != null) state.remember(declaration, DeclarationOutcome.Status.UNAVAILABLE, null)
                    return DeclarationOutcome.unavailable()
                }
                state
            }
        // 同身份的声明串行发送，排队期间若发生重注册则用新通道。换绑或停机时拒绝旧请求。
        return synchronized(memory) {
            val active = current
            if (active != null && active.memory === memory) {
                send(active, declaration, replay = false)
            } else {
                DeclarationOutcome.unavailable()
            }
        }
    }

    private fun replay(
        registration: Registration,
        onReplayed: () -> Unit,
    ) {
        val result =
            synchronized(registration.memory) {
                if (registration !== current) return
                val patch = registration.memory.missing(registration.generation) ?: return
                send(registration, patch, replay = true)
            }
        if (registration === current && result.status() == DeclarationOutcome.Status.APPLIED) onReplayed()
    }

    private fun send(
        registration: Registration,
        declaration: NodeDeclaration?,
        replay: Boolean,
    ): DeclarationOutcome {
        val result =
            try {
                registration.delegate.declare(declaration)
            } catch (t: Throwable) {
                warn("节点声明调用异常（${t.javaClass.simpleName}）")
                DeclarationOutcome.unavailable()
            }
        if (declaration != null) {
            registration.memory.remember(declaration, result.status(), registration.generation, replay)
        }
        if (replay && result.status() != DeclarationOutcome.Status.APPLIED) {
            warn("注册后补报节点声明未生效（${result.status()}），不影响本次注册")
        }
        return result
    }
}

/** 已确认的值与通道中断时的待提交值分开保留。标签按整组替换，绝不逐键合并。 */
private class DeclarationMemory {
    // 包含正在发送的声明，同身份重注册时也须等它完成后再取值。
    @Volatile
    var hasContent = false

    private val capacity = Field<Int>()
    private val labels = Field<Map<String, String>>()

    fun remember(
        patch: NodeDeclaration,
        status: DeclarationOutcome.Status,
        generation: Any?,
        replay: Boolean = false,
    ) {
        patch.capacity().ifPresent { capacity.record(it, status, generation, replay) }
        if (patch.hasLabels()) labels.record(patch.labels(), status, generation, replay)
    }

    /** 异步任务执行前业务方可能已经刷新了部分字段，只补当前注册还没收到的部分。 */
    fun missing(generation: Any): NodeDeclaration? {
        val size = capacity.missing(generation)
        val tags = labels.missing(generation)
        return when {
            size != null && tags != null -> NodeDeclaration.of(size, tags)
            size != null -> NodeDeclaration.ofCapacity(size)
            tags != null -> NodeDeclaration.ofLabels(tags)
            else -> null
        }
    }

    private class Field<T : Any> {
        private var applied: T? = null
        private var pending: T? = null
        private var delivered: Any? = null

        fun missing(generation: Any): T? = pending ?: applied.takeUnless { delivered === generation }

        fun record(
            value: T,
            status: DeclarationOutcome.Status,
            generation: Any?,
            replay: Boolean,
        ) {
            when (status) {
                DeclarationOutcome.Status.APPLIED -> {
                    applied = value
                    delivered = generation
                    pending = null
                }
                DeclarationOutcome.Status.UNAVAILABLE -> pending = value
                DeclarationOutcome.Status.REJECTED -> if (replay || value == pending) pending = null
            }
        }
    }
}
