package top.wcpe.beacon.agent.bungee

import net.md_5.bungee.api.ProxyServer
import net.md_5.bungee.api.config.ServerInfo
import top.wcpe.beacon.agent.api.ServiceInstance
import top.wcpe.beacon.agent.core.proxy.ProxyServerDirectory
import java.net.InetSocketAddress
import java.util.concurrent.ConcurrentHashMap

/**
 * 「受管子服 → 平台 [ServerInfo]」的最小查询契约。
 *
 * 单独抽成函数式接口，是为了让消费方（[BungeeReconnectListener]）不直接依赖
 * [BungeeServerDirectory] 这个会去摸 `ProxyServer` 单例的实现，从而能在单测里替换掉。
 */
fun interface ManagedServerLookup {
    /** 仅当该 serverId 由 Beacon 接管时返回对应 [ServerInfo]，否则返回 null。 */
    fun managedServerInfo(serverId: String): ServerInfo?
}

/** BungeeCord ServerInfo 目录实现，只管理 Beacon 创建过的条目。 */
class BungeeServerDirectory : ProxyServerDirectory, ManagedServerLookup {
    private val managed: MutableSet<String> = ConcurrentHashMap.newKeySet()
    private val replaced: MutableMap<String, ServerInfo> = ConcurrentHashMap()
    private val links = ConcurrentHashMap<String, ServerInfo>()

    override fun ownsLink(alias: String): Boolean {
        return links[alias]?.let { it === ProxyServer.getInstance().servers[alias] } == true
    }

    @Synchronized
    override fun installLink(
        alias: String,
        address: String,
    ): Boolean {
        val endpoint = parseAddress(address)
        val proxy = ProxyServer.getInstance()
        if (endpoint == null || proxy.servers.keys.any { it.equals(alias, ignoreCase = true) }) return false
        val info = proxy.constructServerInfo(alias, endpoint, "Beacon 下游代理 $alias", false)
        val installed = proxy.servers.putIfAbsent(alias, info) == null
        if (installed) links[alias] = info
        return installed
    }

    @Synchronized
    override fun removeLink(alias: String) {
        val info = links[alias] ?: return
        if (ownsLink(alias)) ProxyServer.getInstance().servers.remove(alias, info)
        links.remove(alias)
    }

    override fun hasServer(serverId: String): Boolean {
        return ProxyServer.getInstance().servers.containsKey(serverId)
    }

    override fun isManaged(serverId: String): Boolean = managed.contains(serverId)

    override fun upsertManaged(instance: ServiceInstance): Boolean {
        // 同名手工服也允许接管：覆盖 ServerInfo 地址并记入 managed（启动占位项可被 discovery 接管）
        val address = parseAddress(instance.address()) ?: return false
        val id = instance.serverId()
        // 已受管且地址未变：幂等，不重写、不刷 INFO
        if (isManaged(id)) {
            val existing = ProxyServer.getInstance().servers[id]?.socketAddress
            if (existing is InetSocketAddress &&
                existing.hostString == address.hostString &&
                existing.port == address.port
            ) {
                return false
            }
        }
        val info =
            ProxyServer.getInstance().constructServerInfo(
                id,
                address,
                "Beacon 管理子服 $id",
                false,
            )
        ProxyServer.getInstance().servers[id]?.let { replaced.putIfAbsent(id, it) }
        ProxyServer.getInstance().servers[id] = info
        managed.add(id)
        return true
    }

    override fun removeManaged(serverId: String) {
        if (!managed.remove(serverId)) return
        restoreServer(serverId)
    }

    override fun resetManaged() {
        links.keys.toList().forEach(::removeLink)
        managed.toList().forEach(::restoreServer)
        managed.clear()
    }

    /** 仅返回本轮 Beacon 接管的后端，避免首次大厅路由落到同名手工配置。 */
    override fun managedServerInfo(serverId: String): ServerInfo? {
        if (!managed.contains(serverId)) return null
        return ProxyServer.getInstance().servers[serverId]
    }

    /**
     * 当前代理已知的全部后端子服 serverId 集合（FR-36）：取 BungeeCord 服务器目录 keys，
     * 含 Beacon 注入与手工配置的子服——即本代理「实际能转发到」的后端事实，供拓扑连线消费。
     * 返回防御性副本，避免外部修改代理目录视图。
     */
    override fun backendServerIds(): Set<String> {
        return ProxyServer.getInstance().servers.keys.filterNotTo(linkedSetOf(), ::ownsLink)
    }

    private fun restoreServer(serverId: String) {
        val original = replaced.remove(serverId)
        if (original == null) {
            ProxyServer.getInstance().servers.remove(serverId)
        } else {
            ProxyServer.getInstance().servers[serverId] = original
        }
    }

    private fun parseAddress(raw: String): InetSocketAddress? {
        val idx = raw.lastIndexOf(':')
        if (idx <= 0 || idx == raw.length - 1) return null
        val host = raw.substring(0, idx)
        // 合并 null 与越界端口校验为单条链式表达式，避免多出口（detekt ReturnCount 放行顶部卫语句）。
        return raw.substring(idx + 1).toIntOrNull()?.takeIf { it in 1..65535 }?.let { InetSocketAddress(host, it) }
    }
}
