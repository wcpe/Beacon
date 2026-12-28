package top.wcpe.beacon.agent.proxy

import taboolib.common.env.RuntimeDependencies
import taboolib.common.env.RuntimeDependency
import taboolib.common.platform.function.getDataFolder
import taboolib.common.platform.function.info
import taboolib.common.platform.function.pluginVersion
import taboolib.common.platform.function.severe
import taboolib.common.platform.function.submitAsync
import taboolib.common.platform.function.warning
import taboolib.module.configuration.Configuration
import top.wcpe.beacon.agent.adapters.KotlinxJsonCodec
import top.wcpe.beacon.agent.adapters.OkHttpTransport
import top.wcpe.beacon.agent.core.ConfigContext
import top.wcpe.beacon.agent.core.api.EffectiveConfigView
import top.wcpe.beacon.agent.core.client.ActiveBinding
import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.config.EffectiveConfigStore
import top.wcpe.beacon.agent.core.identity.AgentCredentialsStore
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.identity.AgentIdentityStore
import top.wcpe.beacon.agent.core.identity.EndpointReport
import top.wcpe.beacon.agent.core.identity.IdentityBindingSnapshotStore
import top.wcpe.beacon.agent.core.identity.toCredentialsBinding
import top.wcpe.beacon.agent.core.lifecycle.BootstrapRuntime
import top.wcpe.beacon.agent.core.lifecycle.RegistrationPreflightRequest
import top.wcpe.beacon.agent.core.lifecycle.runRegistrationPreflight
import top.wcpe.beacon.agent.core.lifecycle.toConfig
import top.wcpe.beacon.agent.core.proxy.ProxyServerDirectory
import top.wcpe.beacon.agent.core.settings.AgentBootstrap
import top.wcpe.beacon.agent.core.settings.AgentSettings
import top.wcpe.beacon.agent.core.settings.EffectiveSettingsResolver
import top.wcpe.beacon.agent.core.settings.EnvOverridingConfigReader
import top.wcpe.beacon.agent.core.settings.PushedConfigStore
import java.io.File
import java.util.UUID

/**
 * 两种代理壳共用同一条身份引导链。运行期下载的库与构建时重定位规则一致；不重定位公开 API 或 kit。
 * 每次接入只有一份凭据存储、一个启动标识；授权成功直接移交运行时，不递归重跑插件初始化。
 */
@RuntimeDependencies(
    RuntimeDependency(
        "!com.squareup.okhttp3:okhttp:4.12.1",
        test = "!top.wcpe.beacon.agent.lib.okhttp3.OkHttpClient",
        relocate = ["!okhttp3", "!top.wcpe.beacon.agent.lib.okhttp3", "!okio", "!top.wcpe.beacon.agent.lib.okio", "!kotlin", "!kotlin1922"],
        transitive = false,
    ),
    RuntimeDependency(
        "!com.squareup.okio:okio-jvm:3.6.0",
        test = "!top.wcpe.beacon.agent.lib.okio.Buffer",
        relocate = ["!okio", "!top.wcpe.beacon.agent.lib.okio", "!kotlin", "!kotlin1922"],
        transitive = false,
    ),
    RuntimeDependency(
        "!org.jetbrains.kotlinx:kotlinx-serialization-json-jvm:1.6.3",
        test = "!top.wcpe.beacon.agent.lib.kotlinx.serialization.json.Json",
        relocate = ["!kotlinx.serialization", "!top.wcpe.beacon.agent.lib.kotlinx.serialization", "!kotlin", "!kotlin1922"],
        transitive = false,
    ),
    RuntimeDependency(
        "!org.jetbrains.kotlinx:kotlinx-serialization-core-jvm:1.6.3",
        test = "!top.wcpe.beacon.agent.lib.kotlinx.serialization.KSerializer",
        relocate = ["!kotlinx.serialization", "!top.wcpe.beacon.agent.lib.kotlinx.serialization", "!kotlin", "!kotlin1922"],
        transitive = false,
    ),
)
internal class ProxyRuntime<D : ProxyServerDirectory>(private val host: ProxyHost<D>, config: Configuration) {
    private val folder = getDataFolder().absoluteFile
    private val codec = KotlinxJsonCodec()
    private val credentials = AgentCredentialsStore(folder.toPath(), codec, warn = ::warning, error = { severe(it) })
    private val resolver =
        EffectiveSettingsResolver(
            EnvOverridingConfigReader(TabooLibConfigReader(config), System::getenv),
            PushedConfigStore(folder.toPath(), codec),
            credentials,
            warn = ::warning,
            info = ::info,
        )
    private var closed = false
    private var pending: BootstrapRuntime? = null
    private var active: ActiveProxy<D>? = null
    private var context: ProxyContext? = null

    fun enable() {
        info("Beacon 代理平台 ${host.platformName}，通信角色 bungee")
        host.registerJoin(credentials, ::connect) { request: RegistrationPreflightRequest ->
            val settings = resolver.resolve()
            val identityId =
                credentials.load()?.identityId
                    ?: AgentIdentityStore(folder.toPath()).loadExisting().takeIf { it.isValid }?.identityId
            runRegistrationPreflight(
                request.toConfig(settings, identityId),
                OkHttpTransport(connectTimeoutMs = settings.requestTimeoutMs),
                codec,
            )
        }
        connect()
    }

    private fun connect() {
        submitAsync {
            runCatching { begin() }.onFailure { severe("${host.platformName} 引导失败：${it.javaClass.simpleName}") }
        }
    }

    @Synchronized
    private fun begin() {
        if (closed || active != null) return
        stop()
        val settings = resolver.resolve()
        val identity = identity(settings) ?: return
        if (!resolver.hasConnectionConfig(settings)) return
        if (settings.proxy.homeGroup.isNotBlank() || settings.proxy.homeZone.isNotBlank()) {
            warning("proxy.home-group/home-zone 已废弃并被忽略；首次入服由控制面大厅集群决定")
        }
        val ctx = ProxyContext(host, settings, codec, folder)
        context = ctx
        val runtime =
            BootstrapRuntime(
                identity = identity,
                settings = settings,
                adapter = ctx.adapter,
                apiClient = BeaconApiClient(OkHttpTransport(connectTimeoutMs = settings.requestTimeoutMs), codec, settings),
                snapshots = ctx.snapshots,
                onActive = { bound, binding -> activate(ctx, bound, binding) },
                onTerminal = { revoke(ctx) },
            )
        pending = runtime
        runtime.start()
    }

    private fun identity(settings: AgentSettings): AgentIdentity? {
        val store = AgentIdentityStore(folder.toPath())
        val stored = store.loadExisting()
        if (stored.fileExists && !stored.isValid) {
            severe("身份文件损坏：${stored.error}，Beacon agent 不接入控制面")
            return null
        }
        val (endpoint, token) = EffectiveSettingsResolver.connectionSeed(settings.endpoints, settings.bootstrapToken)
        val id = credentials.resolveIdentityId(stored, seedEndpoint = endpoint, seedToken = token)
        store.alignTo(id)
        // 通信角色决定 v2 的 kind、监听端点与发现筛选，不可替换成平台名。
        return AgentBootstrap.readIdentity(role = "bungee", agentVersion = pluginVersion, serverWorkDir = folder.parentFile.parent)
            .copy(
                identityId = id,
                bootId = UUID.randomUUID().toString(),
                endpointReport = EndpointReport(proxyListeners = host.listeners()),
            )
    }

    @Synchronized
    private fun activate(
        ctx: ProxyContext,
        identity: AgentIdentity,
        binding: ActiveBinding,
    ) {
        if (context !== ctx || closed || active != null) return
        runCatching { credentials.setBinding(binding.toCredentialsBinding(identity.role)) }
            .onFailure { warning("无法写入本地绑定记录：${it.javaClass.simpleName}") }
        try {
            val proxy = ActiveProxy(host, ctx, identity, binding) { revoke(ctx) }
            active = proxy
            proxy.start()
        } catch (e: Exception) {
            severe("${host.platformName} 代理装配失败：${e.javaClass.simpleName}")
            stop()
        }
    }

    @Synchronized
    private fun revoke(ctx: ProxyContext) {
        // 停止后的过期授权或拒绝回包不能影响下一轮运行时。
        if (context !== ctx) return
        ctx.snapshots.invalidate()
        runCatching { credentials.setBinding(null) }.onFailure { warning("无法清除本地绑定记录：${it.javaClass.simpleName}") }
        stop()
    }

    @Synchronized
    fun disable() {
        closed = true
        stop()
    }

    private fun stop() {
        pending?.shutdown()
        pending = null
        val last = context
        context = null
        // 已激活时由核心 shutdown 关闭视图；引导阶段则由这里释放。
        if (active != null) active?.stop() else last?.config?.effectiveConfigView?.close()
        active = null
    }
}

internal class ProxyContext(host: ProxyHost<*>, val settings: AgentSettings, val codec: KotlinxJsonCodec, folder: File) {
    private val store = EffectiveConfigStore()
    private val view = EffectiveConfigView(store, settings.configReloadTimeoutMs, reloadPoolSize = settings.configReloadPoolSize)
    val config = ConfigContext(store, view)
    val adapter = ProxyPlatformAdapter(host, view)
    val snapshots = IdentityBindingSnapshotStore(File(folder, "identity-binding.snapshot.json"), codec)
}
