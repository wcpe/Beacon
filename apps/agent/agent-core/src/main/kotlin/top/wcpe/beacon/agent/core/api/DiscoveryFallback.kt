package top.wcpe.beacon.agent.core.api

import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.client.DiscoveryFetchResult
import top.wcpe.beacon.agent.core.client.DiscoveryFilters
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import java.util.concurrent.TimeUnit

private typealias DirectoryRows = List<Map<String, Any?>>

/**
 * 只保存本次身份绑定下 HTTP 发现成功的目录。失联时不续期，也不接受插件消息提供的路由。
 * 存原始行以保留 namespace，并且每次由 DiscoveryView 生成独立的 API 列表。
 */
internal class DiscoveryFallback(
    private val identity: AgentIdentity,
    private val allowed: () -> Boolean,
    private val nanoTime: () -> Long = System::nanoTime,
) {
    private data class Snapshot(val rows: DirectoryRows, val created: Long)

    private class Request(val filters: DiscoveryFilters)

    private val snapshots = LinkedHashMap<DiscoveryFilters, Snapshot>()
    private val pending = mutableSetOf<Request>()
    private var binding = identity.namespace to identity.serverId

    fun query(
        filters: DiscoveryFilters,
        fetch: () -> DiscoveryFetchResult<Map<String, Any?>>,
    ): DirectoryRows {
        val request = Request(filters)
        synchronized(this) {
            checkBinding()
            pending.add(request)
        }
        return try {
            // 网络调用和运行时状态检查均不持有目录锁。
            val result = fetch()
            val disconnected = result is DiscoveryFetchResult.Failed && result.reason == BeaconApiClient.DISCOVERY_REQUEST_FAILED
            val canRead = disconnected && allowed()
            synchronized(this) {
                checkBinding()
                when {
                    !disconnected && result is DiscoveryFetchResult.Failed -> {
                        // 非 200（尤其 401/403）、损坏的响应都不是断线，不得继续信任旧授权。
                        invalidate()
                        emptyList()
                    }
                    request !in pending -> emptyList()
                    result is DiscoveryFetchResult.Success -> remember(filters, result.instances)
                    canRead -> recent(filters)
                    else -> emptyList()
                }
            }
        } finally {
            synchronized(this) { pending.remove(request) }
        }
    }

    private fun checkBinding() {
        val current = identity.namespace to identity.serverId
        if (current != binding) {
            invalidate()
            binding = current
        }
    }

    private fun invalidate() {
        pending.clear()
        snapshots.clear()
    }

    private fun eligible(filters: DiscoveryFilters): Boolean {
        if (!identity.hasV2Identity() || !identity.isValid() || filters.namespace != identity.namespace) return false
        if (filters.role !in ROLES || identity.role !in ROLES) return false
        val dimensions = listOfNotNull(filters.namespace, filters.group, filters.zone) + filters.tags.keys + filters.tags.values
        return dimensions.none { it.isBlank() || '*' in it || '?' in it }
    }

    private fun remember(
        filters: DiscoveryFilters,
        rows: DirectoryRows,
    ): DirectoryRows {
        if (!eligible(filters)) return rows
        if (rows.isEmpty() || !rows.all { it.matches(filters) }) {
            // 权威空目录必须使旧快照及迟到响应失效。完整角色目录也覆盖其带标签的子查询。
            val full = filters.group == null && filters.zone == null && filters.tags.isEmpty()
            snapshots.keys.removeAll { it == filters || (full && it.role == filters.role) }
            pending.removeAll { it.filters == filters || (full && it.filters.role == filters.role) }
            return rows
        }
        snapshots.remove(filters)
        snapshots[filters] = Snapshot(rows, nanoTime())
        if (snapshots.size > MAX_QUERIES) snapshots.remove(snapshots.keys.first())
        return rows
    }

    private fun Map<String, Any?>.matches(filters: DiscoveryFilters): Boolean =
        this["namespace"] == filters.namespace && this["role"] == filters.role &&
            (this["serverId"] as? String)?.isNotBlank() == true &&
            (this["status"] == "online" || this["status"] == "degraded") &&
            (filters.group == null || this["group"] == filters.group) &&
            (filters.zone == null || this["zone"] == filters.zone)

    private fun recent(filters: DiscoveryFilters): DirectoryRows {
        val snapshot = snapshots[filters] ?: return emptyList()
        if (nanoTime() - snapshot.created in 0L until MAX_AGE_NANOS) return snapshot.rows
        snapshots.remove(filters)
        return emptyList()
    }

    private companion object {
        val ROLES = setOf("bukkit", "bungee")

        // 最后一次权威响应起最多保留 15 分钟，覆盖控制面短时维护。读取不刷新有效期。
        val MAX_AGE_NANOS = TimeUnit.MINUTES.toNanos(15)
        const val MAX_QUERIES = 64
    }
}
