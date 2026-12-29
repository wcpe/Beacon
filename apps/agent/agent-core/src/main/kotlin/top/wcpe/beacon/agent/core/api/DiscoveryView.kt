package top.wcpe.beacon.agent.core.api

import top.wcpe.beacon.agent.api.Discovery
import top.wcpe.beacon.agent.api.DiscoveryQuery
import top.wcpe.beacon.agent.api.ListenerHandle
import top.wcpe.beacon.agent.api.ServiceInstance
import top.wcpe.beacon.agent.api.TopologyListener
import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.client.DiscoveryFetchResult
import top.wcpe.beacon.agent.core.client.DiscoveryFilters
import top.wcpe.beacon.agent.core.client.JsonTree
import top.wcpe.beacon.agent.core.client.discover
import top.wcpe.beacon.agent.core.client.discoverResult
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.messaging.RosterDirectory

/**
 * Discovery 的 core 实现：背后走 BeaconApiClient.discover（同步 HTTP）。
 * 调用方须在异步线程使用（API 文档已注明）。
 *
 * 拓扑 watch（FR-29）复用 agent 既有 server→agent 推送流：watch 注册到 [topologyWatchHub]，
 * AgentLifecycle 收到 topology-changed 事件后扇出回调。未启用推送流（回退态）时 watch 返回不可用 no-op 句柄。
 *
 * 名册只读查询（FR-31）：roster() 全表读 [rosterDirectory]，rosterInZone() 用控制面权威
 * zone→serverId 集 ∩ 名册过滤。名册权威在控制面（ADR-0063 决策 4），实现由壳层在注册成功后
 * 注入（控制面 HTTP 适配器）；未就绪时两条查询返空 Map（降级语义：绝不抛）。
 *
 * @param rosterDirectory 玩家位置名册只读端口（装配期注入持有者；未装配实现时其 snapshot 返空）
 * @param discoveryAllowed 仅在原生消息回退有效时允许使用最近的同环境目录。未接线时保持旧行为。
 */
class DiscoveryView(
    private val apiClient: BeaconApiClient,
    private val topologyWatchHub: TopologyWatchHub,
    private val rosterDirectory: RosterDirectory,
    private val identity: AgentIdentity? = null,
    discoveryAllowed: (() -> Boolean)? = null,
) : Discovery {
    private val fallback =
        if (identity != null && discoveryAllowed != null) DiscoveryFallback(identity, discoveryAllowed) else null

    private fun fetch(filters: DiscoveryFilters): List<ServiceInstance> {
        val rows =
            fallback?.query(filters) { apiClient.discoverResult(filters, identity) }
                ?: apiClient.discover(filters, identity)
        return rows.map(::toInstance)
    }

    override fun query(query: DiscoveryQuery): List<ServiceInstance> {
        return fetch(
            DiscoveryFilters(
                namespace = query.namespace().orElse(null),
                group = query.group().orElse(null),
                zone = query.zone().orElse(null),
                role = query.role().orElse(null),
                tags = query.tags(),
            ),
        )
    }

    override fun instancesInZone(
        group: String,
        zone: String,
    ): List<ServiceInstance> {
        return fetch(DiscoveryFilters(namespace = null, group = group, zone = zone, role = null))
    }

    override fun instancesInGroup(group: String): List<ServiceInstance> {
        return fetch(DiscoveryFilters(namespace = null, group = group, zone = null, role = null))
    }

    override fun watch(listener: TopologyListener): ListenerHandle {
        // 回退态：未注入推送流（控制面不可用 / 迁移期）→ 无拓扑直播通道，返回不可用 no-op 句柄、不注册。
        if (!apiClient.streamingEnabled()) {
            return UNAVAILABLE_HANDLE
        }
        return topologyWatchHub.watch(listener)
    }

    override fun roster(): Map<String, String> {
        // 全量名册即名册端口的快照（不可用时端口已降级返空）。
        return rosterDirectory.snapshot()
    }

    override fun rosterInZone(
        group: String,
        zone: String,
    ): Map<String, String> {
        val full = rosterDirectory.snapshot()
        if (full.isEmpty()) return emptyMap()
        return filterRosterByZone(full, group, zone)
    }

    /** 名册按 zone 内可用 serverId 集过滤；zone 无可用子服时返空（名册不臆造 zone）。 */
    private fun filterRosterByZone(
        full: Map<String, String>,
        group: String,
        zone: String,
    ): Map<String, String> {
        // 控制面权威：解出该 zone 的可用 serverId 集（zone 归属来自控制面 DB，ADR-0004）。
        val zoneServerIds = instancesInZone(group, zone).map { it.serverId() }.toSet()
        if (zoneServerIds.isEmpty()) return emptyMap()
        // 名册不臆造 zone：仅取 value 落在该 zone serverId 集内的条目。
        return full.filterValues { it in zoneServerIds }
    }

    private companion object {
        // 回退态返回的不可用句柄：remove 安全可重复调用、无副作用。
        private val UNAVAILABLE_HANDLE = ListenerHandle { /* 无监听器注册，注销无操作 */ }
    }
}

/** 把显式发现结果映射为 agent-api 值对象，保留成功/失败边界供目录同步器判断。 */
fun mapDiscoveryResult(result: DiscoveryFetchResult<Map<String, Any?>>): DiscoveryFetchResult<ServiceInstance> =
    when (result) {
        is DiscoveryFetchResult.Success -> DiscoveryFetchResult.Success(result.instances.map(::toInstance))
        is DiscoveryFetchResult.Failed -> result
    }

private fun toInstance(obj: Map<String, Any?>): ServiceInstance {
    return ServiceInstance(
        JsonTree.strOr(obj, "serverId", ""),
        JsonTree.strOr(obj, "role", ""),
        JsonTree.strOr(obj, "group", ""),
        JsonTree.strOr(obj, "zone", ""),
        JsonTree.strOr(obj, "address", ""),
        JsonTree.strOr(obj, "version", ""),
        JsonTree.strOr(obj, "status", ""),
        JsonTree.intOr(obj, "playerCount", 0),
        JsonTree.intOr(obj, "capacity", 0),
        JsonTree.intOr(obj, "weight", 0),
        // 小区默认入口标志（FR-48）：旧控制面缺键解析为 false，向后兼容。
        JsonTree.boolOr(obj, "zoneDefaultEntry", false),
        // 全局大厅归属（FR-200）：与健康候选独立，旧控制面缺键解析为 false。
        JsonTree.boolOr(obj, "lobbyClusterMember", false),
        // 节点声明的键值标签（FR-227）：控制面只存；自声明标签仅在准入调度判定处被读（FR-244），
        // 不参与健康打分、候选排序与 `?tag.<key>=<value>` 过滤真源。本层只透传；旧控制面缺键解析为空 map。
        JsonTree.strMap(obj, "metadata"),
    )
}
