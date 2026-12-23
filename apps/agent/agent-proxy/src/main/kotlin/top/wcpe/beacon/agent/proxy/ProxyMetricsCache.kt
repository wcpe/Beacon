package top.wcpe.beacon.agent.proxy

import top.wcpe.beacon.agent.core.metrics.BackendReachability
import top.wcpe.beacon.agent.core.metrics.JvmRuntimeMetrics
import top.wcpe.beacon.agent.core.metrics.ProxyMetrics
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import java.util.concurrent.atomic.AtomicBoolean

/** 刷新有界 TCP 探测缓存，使每秒采样只需读取连接数、线程数和缓存，绝不等待探测。 */
internal class ProxyMetricsCache(
    private val adapter: PlatformAdapter,
    private val collector: ProxyMetricsCollector,
) {
    private val running = AtomicBoolean(false)

    @Volatile
    private var cachedReach = BackendReachability.summarize(emptyList())

    fun start() {
        if (running.compareAndSet(false, true)) adapter.runAsync(::refresh)
    }

    fun stop() {
        running.set(false)
    }

    fun current(): ProxyMetrics {
        val reach = cachedReach
        return ProxyMetrics(
            onlineConnections = collector.onlineCount(),
            threadCount = JvmRuntimeMetrics.threadCount(),
            uptimeMs = JvmRuntimeMetrics.uptimeMs(),
            backendUp = reach.up,
            backendTotal = reach.total,
            backendAvgLatencyMs = reach.avgLatencyMs,
        )
    }

    private fun refresh() {
        if (!running.get()) return
        cachedReach = collector.probeReachability()
        if (running.get()) adapter.runAsyncDelayed(REFRESH_INTERVAL_MS, ::refresh)
    }

    private companion object {
        const val REFRESH_INTERVAL_MS = 5_000L
    }
}
