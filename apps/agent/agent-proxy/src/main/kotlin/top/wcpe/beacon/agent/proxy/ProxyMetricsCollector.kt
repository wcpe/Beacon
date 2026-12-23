package top.wcpe.beacon.agent.proxy

import taboolib.common.platform.function.warning
import top.wcpe.beacon.agent.core.metrics.BackendReachability
import top.wcpe.beacon.agent.core.metrics.JvmRuntimeMetrics
import top.wcpe.beacon.agent.core.metrics.RuntimeMetrics
import top.wcpe.beacon.agent.core.metrics.TcpBackendProbe

/** 代理无游戏主循环，运行指标的 TPS 恒为零；TCP 探测只供异步慢刷新调用。 */
internal class ProxyMetricsCollector(private val host: ProxyHost<*>) {
    private var lastProbeNote: String? = null

    fun sample(): RuntimeMetrics = JvmRuntimeMetrics.sampleMemoryAndCpu().withPlayerCountAndTps(onlineCount(), tps = 0.0)

    fun onlineCount(): Int = runCatching { host.onlineCount() }.getOrDefault(0)

    fun probeReachability(): BackendReachability.Reachability {
        return try {
            val addresses = host.backendAddresses()
            if (addresses.isEmpty()) {
                note("代理后端目录为空，本轮可达性按无后端计")
                return BackendReachability.summarize(emptyList())
            }
            val reach = BackendReachability.summarize(TcpBackendProbe.probe(addresses, CONNECT_TIMEOUT_MS))
            lastProbeNote = null
            reach
        } catch (e: Exception) {
            note("后端可达性采集异常，本轮按无后端回退：${e::class.java.simpleName}: ${e.message}")
            BackendReachability.summarize(emptyList())
        }
    }

    private fun note(msg: String) {
        if (msg != lastProbeNote) {
            lastProbeNote = msg
            warning("[${host.platformName} 可达性] $msg")
        }
    }

    private companion object {
        const val CONNECT_TIMEOUT_MS = 3_000L
    }
}
