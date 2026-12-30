package top.wcpe.beacon.agent.core.serving

import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.lifecycle.AgentLifecycle
import top.wcpe.beacon.agent.core.transport.HttpCancellation
import java.util.UUID
import java.util.concurrent.TimeUnit
import java.util.function.Function

internal typealias ServingProvider = Function<String?, Map<String, Any>>

/**
 * 一份运行时只允许一个准入控制方。回调与请求由平台异步调度，锁内只做代次和引用交接。
 * 重连可打断过期请求，不能复用旧响应开门，也不能让慢回调和下一次排空并行执行。
 */
internal class ServingReporter(
    private val lifecycle: AgentLifecycle,
    processId: String? = System.getenv("JM_GAME_RUN_ID"),
) {
    private val gate = Any()
    private var binding: Binding? = null
    private var owner: AgentIdentity? = null
    private var directive: ServingDirective? = null
    private var runId = servingRunId(processId)
    private var sequence = 0L
    private var generation = 0L
    private var busy: HttpCancellation? = null
    private var stopped = false
    private var failing = false
    private var samplingFailed = false

    private class Binding(val sample: ServingProvider)

    init {
        lifecycle.onRegistered { registered(lifecycle.identity.copy()) }
        lifecycle.shutdownListeners.add { stop() }
    }

    fun bind(provider: ServingProvider): AutoCloseable {
        val slot = Binding(provider)
        val next =
            synchronized(gate) {
                check(!stopped && binding == null) { "当前运行时已停止或已有业务提供方" }
                check(lifecycle.identity.role == "bukkit" && lifecycle.identity.hasV2Identity()) { "仅支持已配置身份的后端" }
                binding = slot
                renewLocked()
            }
        refresh(next)
        return AutoCloseable {
            val removed =
                synchronized(gate) {
                    if (binding !== slot) return@AutoCloseable
                    binding = null
                    generation++
                    busy
                }
            removed?.cancel()
        }
    }

    private fun registered(identity: AgentIdentity) {
        val next =
            synchronized(gate) {
                if (stopped) return
                val previous = owner
                if (previous != null && !sameOwner(previous, identity)) {
                    binding = null
                    directive = null
                    sequence = 0
                    runId = UUID.randomUUID().toString()
                }
                owner = identity
                renewLocked()
            }
        refresh(next)
    }

    private fun stop() {
        val cancel =
            synchronized(gate) {
                stopped = true
                generation++
                binding = null
                owner = null
                directive = null
                busy
            }
        cancel?.cancel()
    }

    /** 更换提供者或重注册时，指令与代次必须同时更新。保留排空，重新核实放行。 */
    private fun renewLocked(): Pair<Long, HttpCancellation?> {
        if (directive?.draining == false) directive = null
        generation++
        return generation to busy
    }

    private fun refresh(next: Pair<Long, HttpCancellation?>) {
        val (epoch, pending) = next
        if (pending != null) pending.cancel() else schedule(epoch, 0L)
    }

    private fun schedule(
        epoch: Long,
        delay: Long,
    ) {
        synchronized(gate) {
            if (binding == null || owner == null || generation != epoch) return
        }
        if (delay > 0) {
            lifecycle.adapter.runAsyncDelayed(delay) { tick(epoch) }
        } else {
            lifecycle.adapter.runAsync { tick(epoch) }
        }
    }

    private fun tick(epoch: Long) {
        val (slot, request) =
            synchronized(gate) {
                if (generation != epoch || busy != null || stopped) return
                val slot = binding
                val identity = owner
                if (slot == null || identity == null) return
                val cancellation = HttpCancellation()
                busy = cancellation
                slot to ServingRequest(identity, runId, ++sequence, directive, cancellation)
            }
        var reply: ServingDirective? = null
        try {
            val facts = sample(slot, request.directive)
            val active = synchronized(gate) { generation == epoch && slot === binding }
            if (active) reply = lifecycle.apiClient.reportServing(request, facts)
        } catch (failure: Exception) {
            // 旧版本、请求超时和无效指令都保持原状态。仅记录错误类型，避免回显请求与响应。
            if (!failing) lifecycle.adapter.warn("业务状态上报未确认（${failure.javaClass.simpleName}）")
            failing = true
        } finally {
            complete(epoch, reply)
        }
    }

    private fun sample(
        slot: Binding,
        command: ServingDirective?,
    ): ServingFacts =
        try {
            val started = System.nanoTime()
            val values = slot.sample.apply(command?.localValue())
            check(System.nanoTime() - started <= TimeUnit.MILLISECONDS.toNanos(PERIOD_MS))
            ServingFacts.read(values).also { samplingFailed = false }
        } catch (failure: Throwable) {
            if (!samplingFailed) lifecycle.adapter.warn("业务状态采样失败，按未知处理（${failure.javaClass.simpleName}）")
            samplingFailed = true
            ServingFacts.UNKNOWN
        }

    private fun complete(
        epoch: Long,
        reply: ServingDirective?,
    ) {
        val (next, changed) =
            synchronized(gate) {
                busy = null
                val update = epoch == generation && reply != null && reply != directive
                if (update) directive = reply
                if (reply != null) failing = false
                generation to update
            }
        // 变更后尽快回传新状态。即使对端连续改变指令，也不允许无间隔重试。
        val delay =
            when {
                next != epoch -> 0L
                changed -> 100L
                else -> PERIOD_MS
            }
        schedule(next, delay)
    }

    private companion object {
        const val PERIOD_MS = 2000L

        fun sameOwner(
            previous: AgentIdentity,
            current: AgentIdentity,
        ): Boolean =
            previous.namespace == current.namespace && previous.serverId == current.serverId &&
                previous.bootId == current.bootId && previous.identityId == current.identityId
    }
}

/**
 * 受管节点使用守护进程注入的本次业务进程号。缺少有效代次的独立进程仍可报告状态，
 * 随机值不能匹配管理侧进程凭据。它不是凭据，身份校验仍使用已绑定的三项请求头。
 */
internal fun servingRunId(value: String?): String {
    val parsed = value?.let { runCatching { UUID.fromString(it) }.getOrNull() }
    return if (parsed != null && parsed != UUID(0, 0) && parsed.toString() == value) parsed.toString() else UUID.randomUUID().toString()
}
