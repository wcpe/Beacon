package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.proxy.ProxyServer
import com.velocitypowered.api.proxy.server.RegisteredServer
import com.velocitypowered.api.proxy.server.ServerInfo
import top.wcpe.beacon.agent.api.ServiceInstance
import top.wcpe.beacon.agent.core.proxy.ProxyServerDirectory
import java.net.InetSocketAddress
import java.util.concurrent.ConcurrentHashMap

/** 目录修改只发生在发现线程；选服事件只读，不等待网络和目录锁。 */
internal class VelocityServerDirectory(private val proxy: ProxyServer) : ProxyServerDirectory {
    private data class Entry(val server: RegisteredServer, val original: ServerInfo?)

    private val entries = ConcurrentHashMap<String, Entry>()
    private var closed = false
    private val links = ConcurrentHashMap<String, RegisteredServer>()

    override fun ownsLink(alias: String): Boolean {
        return links[alias]?.let { it === proxy.getServer(alias).orElse(null) } == true
    }

    @Synchronized
    override fun installLink(
        alias: String,
        address: String,
    ): Boolean {
        if (closed || hasServer(alias)) return false
        val server = proxy.registerServer(ServerInfo(alias, address(address)))
        links[alias] = server
        return true
    }

    @Synchronized
    override fun removeLink(alias: String) {
        val server = links[alias] ?: return
        if (ownsLink(alias)) proxy.unregisterServer(server.serverInfo)
        links.remove(alias)
    }

    override fun hasServer(serverId: String) = proxy.getServer(serverId).isPresent

    override fun isManaged(serverId: String) = managed(serverId) != null

    fun managed(id: String): RegisteredServer? = entries[id]?.server?.takeIf { it === proxy.getServer(id).orElse(null) }

    override fun backendServerIds() = proxy.allServers.map { it.serverInfo.name }.filterNotTo(linkedSetOf(), ::ownsLink)

    @Synchronized
    override fun upsertManaged(instance: ServiceInstance): Boolean {
        if (closed) return false
        val id = instance.serverId()
        val next = ServerInfo(id, address(instance.address()))
        val previous = proxy.getServer(id).orElse(null)
        val entry = entries[id]?.takeIf { it.server === previous }
        // 配置里的地址可能已被解析，而发现结果刻意不做域名解析；不能靠 InetSocketAddress.equals 判断。
        val sameAddress =
            previous?.serverInfo?.let {
                it.name == id && it.address.hostString == next.address.hostString && it.address.port == next.address.port
            } == true
        if (entry != null && sameAddress) return false
        // 改址不能把上一轮 Beacon 注入的条目当成手工服备份；同址接管保留在线玩家所在的服务器对象。
        val original = if (entry != null) entry.original else previous?.serverInfo
        val registered = if (sameAddress && previous != null) previous else replace(previous, next)
        entries[id] = Entry(registered, original)
        return true
    }

    private fun replace(
        previous: RegisteredServer?,
        next: ServerInfo,
    ): RegisteredServer {
        previous?.let { proxy.unregisterServer(it.serverInfo) }
        return try {
            proxy.registerServer(next)
        } catch (error: RuntimeException) {
            // 另一插件已接管时保留对方目录，否则恢复本次操作前的目标并让同步失败可见。
            if (previous != null && !hasServer(next.name)) {
                val restored = proxy.registerServer(previous.serverInfo)
                entries.computeIfPresent(next.name) { _, old -> old.copy(server = restored) }
            }
            throw error
        }
    }

    @Synchronized
    override fun removeManaged(serverId: String) {
        val entry = entries[serverId] ?: return
        if (managed(serverId) != null && entry.original != entry.server.serverInfo) {
            if (entry.original == null) proxy.unregisterServer(entry.server.serverInfo) else replace(entry.server, entry.original)
        }
        entries.remove(serverId)
    }

    @Synchronized
    override fun resetManaged() {
        // 关闭后忽略已经在途的发现请求，避免旧身份停用后重新写回目录。
        closed = true
        links.keys.toList().forEach(::removeLink)
        entries.keys.toList().forEach(::removeManaged)
    }

    private fun address(raw: String): InetSocketAddress {
        val host = raw.substringBeforeLast(':', "").removeSurrounding("[", "]")
        val port = raw.substringAfterLast(':').toIntOrNull()
        require(host.isNotBlank() && port != null && port in 1..65535) { "Beacon 子服地址无效" }
        return InetSocketAddress.createUnresolved(host, port)
    }
}
