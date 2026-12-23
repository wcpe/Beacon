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
import top.wcpe.beacon.agent.core.connection.ConnectionEventBuffer
import top.wcpe.beacon.agent.core.connection.ConnectionReportCoordinator
import top.wcpe.beacon.agent.core.connection.ProxyConnectionTracker
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.proxy.DirectorySyncLoopGate
import top.wcpe.beacon.agent.core.proxy.InitialLobbyRouter
import top.wcpe.beacon.agent.core.proxy.ProxyServerDirectory
import top.wcpe.beacon.agent.core.proxy.ProxyServerDirectorySyncer
import top.wcpe.beacon.agent.core.proxy.ReconnectRouter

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
    private val syncer = createSyncer()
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
                    metricsProvider = collector::sample,
                    backendsProvider = { directory.backendServerIds().toList() },
                    proxyMetricsProvider = cache::current,
                    selfPluginDirNames = setOf("BeaconAgentProxy", adapter.dataFolder().name),
                    onBcDirectoryResync = { syncer.syncOnce() },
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

    fun start() {
        val session =
            ProxySession(
                directory = directory,
                initial = InitialLobbyRouter(syncer::snapshot, assembled.lobbySnapshotProvider),
                reconnect = ReconnectRouter(syncer::snapshot, assembled.lobbySnapshotProvider),
                tracker = ProxyConnectionTracker(sink = { if (buffer.add(it)) reporter.flushNow() }),
                commands = ProxyOperations(assembled.lifecycle, adapter, syncer::snapshot),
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
        gate.start { generation -> adapter.runAsync { syncDirectory(generation) } }
    }

    private fun syncDirectory(generation: DirectorySyncLoopGate.Generation) {
        if (!gate.isCurrent(generation)) return
        try {
            syncer.syncOnce()
        } catch (e: Exception) {
            adapter.warn("同步 Beacon 子服目录失败：${e.javaClass.simpleName}")
        }
        if (gate.isCurrent(generation)) {
            adapter.runAsyncDelayed(DIRECTORY_SYNC_INTERVAL_MS) { syncDirectory(generation) }
        }
    }

    @Synchronized
    fun stop() {
        if (stopped) return
        stopped = true
        BeaconAgentProvider.unregister()
        host.stop()
        gate.stop()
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
