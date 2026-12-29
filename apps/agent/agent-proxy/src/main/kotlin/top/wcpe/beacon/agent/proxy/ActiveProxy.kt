package top.wcpe.beacon.agent.proxy

import top.wcpe.beacon.agent.adapters.HttpRosterDirectory
import top.wcpe.beacon.agent.adapters.OkHttpBlobStreamTransport
import top.wcpe.beacon.agent.adapters.OkHttpStreamTransport
import top.wcpe.beacon.agent.adapters.OkHttpTransport
import top.wcpe.beacon.agent.api.BeaconAgentProvider
import top.wcpe.beacon.agent.core.AgentAssembly
import top.wcpe.beacon.agent.core.AssembledAgent
import top.wcpe.beacon.agent.core.AssemblyHooks
import top.wcpe.beacon.agent.core.TransportConfig
import top.wcpe.beacon.agent.core.api.mapDiscoveryResult
import top.wcpe.beacon.agent.core.client.ActiveBinding
import top.wcpe.beacon.agent.core.client.DiscoveryFilters
import top.wcpe.beacon.agent.core.client.discoverResult
import top.wcpe.beacon.agent.core.client.proxyLinks
import top.wcpe.beacon.agent.core.connection.ConnectionEventBuffer
import top.wcpe.beacon.agent.core.connection.ConnectionReportCoordinator
import top.wcpe.beacon.agent.core.connection.ProxyConnectionTracker
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.lifecycle.forcePollNow
import top.wcpe.beacon.agent.core.proxy.DirectorySyncLoopGate
import top.wcpe.beacon.agent.core.proxy.InitialLobbyRouter
import top.wcpe.beacon.agent.core.proxy.ProxyLinkCoordinator
import top.wcpe.beacon.agent.core.proxy.ProxyServerDirectory
import top.wcpe.beacon.agent.core.proxy.ProxyServerDirectorySyncer
import top.wcpe.beacon.agent.core.proxy.ReconnectRouter
import top.wcpe.beacon.agent.core.settings.PushedConfigStore
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ThreadLocalRandom
import java.util.concurrent.atomic.AtomicReference

/** 仅在控制面确认身份或校验本地绑定快照后创建；按原代理协议装配 HTTP 消息和名册。 */
internal class ActiveProxy<D : ProxyServerDirectory>(
    private val host: ProxyHost<D>,
    private val ctx: ProxyContext,
    private val identity: AgentIdentity,
    private val binding: ActiveBinding,
    invalidate: () -> Unit,
) {
    private val adapter = ctx.adapter
    private val directory = host.newDirectory()
    private val collector = ProxyMetricsCollector(host)
    private val cache = ProxyMetricsCache(adapter, collector)
    private val gate = DirectorySyncLoopGate()
    private val assembled = assemble(invalidate)
    private val buffer = ConnectionEventBuffer()
    private val reporter = ConnectionReportCoordinator(adapter, assembled.apiClient, identity, buffer, identity.bootId)
    private val links = ProxyLinkCoordinator(directory)
    private val syncer = createSyncer().also { it.links = links }
    private val refreshing = AtomicReference<CompletableFuture<Boolean>?>()
    private var failures = 0
    private var stopped = false

    private fun assemble(invalidate: () -> Unit): AssembledAgent {
        val timeout = ctx.settings.requestTimeoutMs
        return AgentAssembly.assemble(
            identity = identity,
            settings = ctx.settings,
            rawAdapter = adapter,
            transport =
                TransportConfig(
                    transport = OkHttpTransport(connectTimeoutMs = timeout),
                    codec = ctx.codec,
                    streamTransport = OkHttpStreamTransport(connectTimeoutMs = timeout),
                    blobStreamTransport = OkHttpBlobStreamTransport(connectTimeoutMs = timeout),
                ),
            config = ctx.config,
            hooks =
                AssemblyHooks(
                    pluginMessageLink = host.pluginMessageLink(directory),
                    metricsProvider = collector::sample,
                    backendsProvider = { directory.backendServerIds().toList() },
                    proxyMetricsProvider = cache::current,
                    selfPluginDirNames = setOf("BeaconAgentProxy", adapter.dataFolder().name),
                    onBcDirectoryResync = ::refresh,
                    authorityInvalidated = invalidate,
                ),
        )
    }

    private fun createSyncer(): ProxyServerDirectorySyncer =
        ProxyServerDirectorySyncer(
            directory = directory,
            warn = adapter::warn,
            info = adapter::info,
            lobbySnapshot = assembled.lobbySnapshotProvider,
        ) {
            val filters = DiscoveryFilters(namespace = identity.namespace, group = null, zone = null, role = "bukkit")
            mapDiscoveryResult(assembled.apiClient.discoverResult(filters, identity = identity))
        }

    private fun reloadCommand(): ProxyReload {
        val folder = adapter.dataFolder()
        return ProxyReload(
            poll = assembled.lifecycle::forcePollNow,
            local = { LocalMessagingConfig.readEnabled(folder) },
            pushed = {
                val store = PushedConfigStore(folder.toPath(), ctx.codec)
                store.load { error("下发缓存不可用") }.values
            },
            apply = assembled.messaging.messagingRuntime::setEnabled,
            available = { assembled.messaging.messagingHolder.get().isAvailable },
        )
    }

    fun start() {
        val session =
            ProxySession(
                directory = directory,
                initial = InitialLobbyRouter(syncer::snapshot, assembled.lobbySnapshotProvider),
                reconnect = ReconnectRouter(syncer::snapshot, assembled.lobbySnapshotProvider),
                tracker = ProxyConnectionTracker(sink = { if (buffer.add(it)) reporter.flushNow() }),
                commands =
                    ProxyOperations(
                        assembled.lifecycle,
                        adapter,
                        syncer::snapshot,
                        reloadCommand(),
                        assembled.messaging.messagingRuntime::statusLine,
                    ),
            )
        host.start(session)
        assembled.lifecycle.onRegistered(::registered)
        assembled.lifecycle.enableMetricsSampling()
        BeaconAgentProvider.register(assembled.beaconAgent)
        assembled.lifecycle.bootstrapWithSnapshotThenConnect()
    }

    @Synchronized
    private fun registered() {
        if (stopped) return
        ctx.snapshots.write(identity, binding)
        assembled.messaging.rosterDirectoryHolder.set(HttpRosterDirectory(assembled.apiClient, identity))
        reporter.start()
        cache.start()
        gate.start { generation ->
            adapter.runAsync { syncDirectory(generation) }
            adapter.runAsyncDelayed(1000L) { expireLinks(generation) }
        }
    }

    private fun expireLinks(generation: DirectorySyncLoopGate.Generation) {
        if (!gate.isCurrent(generation)) return
        runCatching { links.expire() }.onFailure { adapter.warn("下游引用租约清理失败，将重试") }
        adapter.runAsyncDelayed(1000L) { expireLinks(generation) }
    }

    private fun refresh(): Boolean {
        val pending = CompletableFuture<Boolean>()
        val existing = refreshing.getAndUpdate { it ?: pending }
        if (existing != null) return existing.join()
        try {
            val success = syncer.syncOnce()
            val snapshot = assembled.apiClient.proxyLinks(identity, links.current())
            if (snapshot != null) {
                val local = syncer.snapshot().byServerId.keys.mapTo(linkedSetOf()) { it.lowercase() }
                links.apply(snapshot, local)
            }
            pending.complete(success)
            return success
        } finally {
            pending.complete(false)
            refreshing.compareAndSet(pending, null)
        }
    }

    private fun syncDirectory(generation: DirectorySyncLoopGate.Generation) {
        if (!gate.isCurrent(generation)) return
        try {
            failures = if (refresh()) 0 else minOf(failures + 1, 5)
        } catch (e: Exception) {
            failures = minOf(failures + 1, 5)
            adapter.warn("同步 Beacon 子服目录失败：${e.javaClass.simpleName}")
        }
        if (gate.isCurrent(generation)) {
            val delay =
                if (failures == 0) {
                    DIRECTORY_SYNC_INTERVAL_MS
                } else {
                    minOf(500L shl failures, 10000L) + ThreadLocalRandom.current().nextLong(500L)
                }
            adapter.runAsyncDelayed(delay) { syncDirectory(generation) }
        }
    }

    @Synchronized
    fun stop() {
        if (stopped) return
        stopped = true
        BeaconAgentProvider.unregister()
        host.stop()
        gate.stop()
        links.close()
        reporter.stop()
        cache.stop()
        assembled.messaging.messagingRuntime.stop()
        assembled.messaging.rosterDirectoryHolder.reset()
        assembled.lifecycle.shutdown()
        runCatching { directory.resetManaged() }.onFailure { adapter.warn("撤回受管目录失败：${it.javaClass.simpleName}") }
    }

    private companion object {
        const val DIRECTORY_SYNC_INTERVAL_MS = 10_000L
    }
}
