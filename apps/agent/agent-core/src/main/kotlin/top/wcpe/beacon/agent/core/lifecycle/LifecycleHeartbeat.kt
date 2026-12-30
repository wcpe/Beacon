package top.wcpe.beacon.agent.core.lifecycle

import top.wcpe.beacon.agent.core.client.HeartbeatOutcome
import top.wcpe.beacon.agent.core.client.heartbeat
import top.wcpe.beacon.agent.core.platform.runDelayedOnWorker

// ---- 心跳循环 ----

internal fun AgentLifecycle.startHeartbeatLoop() {
    val gen = heartbeatGen.get() + 1
    heartbeatGen.set(gen)
    scheduleHeartbeat(gen, heartbeatIntervalMs)
}

internal fun AgentLifecycle.scheduleHeartbeat(
    gen: Int,
    delayMs: Long,
) {
    if (!running.get() || gen != heartbeatGen.get()) return
    adapter.runDelayedOnWorker(delayMs, { running.get() && gen == heartbeatGen.get() }) { heartbeatTick(gen) }
}

internal fun AgentLifecycle.heartbeatTick(gen: Int) {
    // 代标识不符（已重启循环或已 shutdown）→ 当前跳作废。
    if (!running.get() || gen != heartbeatGen.get()) return
    // 仅重试本次心跳的请求与解析异常，不能把平台拒绝提交当作 HTTP 失败再提交一次。
    val outcome =
        try {
            apiClient.heartbeat(identity)
        } catch (t: Exception) {
            if (running.get() && gen == heartbeatGen.get()) {
                adapter.warn("心跳任务异常（${t.message ?: t.javaClass.simpleName}），按周期重试")
            }
            null
        }
    // 网络请求返回时可能已经停机或重新注册，旧结果不能触发新一轮注册。
    if (!running.get() || gen != heartbeatGen.get()) return
    when (outcome) {
        null, is HeartbeatOutcome.Ok, is HeartbeatOutcome.Failed -> scheduleHeartbeat(gen, heartbeatIntervalMs)
        is HeartbeatOutcome.NotRegistered -> {
            adapter.warn("心跳返回未注册，触发重新注册")
            triggerReregister()
        }

        is HeartbeatOutcome.AuthorityRefreshRequired -> {
            adapter.warn("心跳被控制面拒绝，回查 v2 权威身份状态")
            triggerReregister()
        }
    }
}
