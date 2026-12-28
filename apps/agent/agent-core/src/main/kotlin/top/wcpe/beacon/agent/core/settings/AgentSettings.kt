package top.wcpe.beacon.agent.core.settings

import top.wcpe.beacon.agent.core.messaging.MessagingSettings

/** 接入令牌最终来源，只用于安全的诊断提示。 */
enum class CredentialSource(
    val label: String,
) {
    PERSISTED_CREDENTIALS("持久化凭据文件"),
    ENVIRONMENT("环境变量"),
    CONFIG_FILE("config.yml"),
    COMMAND_ARGUMENTS("命令参数"),
    NONE("未发现"),
    UNKNOWN("未知"),
}

/**
 * agent 运行参数（由壳层读 config.yml 构造）。不含身份（身份见 AgentIdentity）。
 *
 * @param endpoints          控制面地址列表（MVP 取首个；多个用于容灾轮询）
 * @param bootstrapToken     共享令牌，置于请求头 X-Beacon-Token（仅防误连，非安全边界）
 * @param pollTimeoutMs      长轮询客户端期望挂起上限（毫秒）
 * @param requestTimeoutMs   注册/心跳/上报普通请求的读超时（毫秒）
 * @param heartbeatFallbackMs 心跳周期兜底值（毫秒），拿到注册响应前过渡用
 * @param backoff            退避参数
 * @param snapshotEnabled    是否启用本地快照 fail-static
 * @param snapshotFileName   快照文件名（落数据目录）
 * @param fileTree           文件树托管（通道B）同步参数
 * @param override           三方插件文件覆盖兼容（FR-15）本地参数（含本地命令白名单）
 * @param offlineProbeIntervalMs 被主动下线（FR-49）后降频探测重注册的间隔（毫秒），远大于退避上限以"不刷屏"；
 *                           取消下线后下一次探测即可恢复（运维亦可经 reconnect 立即拉起）
 * @param messaging          跨服消息中间件（FR-26）本地行为参数（Redis 连接由控制面下发，不在此）
 * @param proxy              BC 代理本地路由参数（FR-48 home-zone）；bukkit 不用，默认空
 * @param assets             文件资产索引（FR-163）本地参数（周期扫描间隔来自本地 config.yml）
 * @param configReloadTimeoutMs 单个业务插件的配置重载超时（毫秒，FR-274）；0=不设超时
 * @param configReloadPoolSize  并发重载的插件数上限（FR-280）；须覆盖单服插件规模
 */
data class AgentSettings(
    val endpoints: List<String>,
    val bootstrapToken: String,
    val pollTimeoutMs: Long,
    val requestTimeoutMs: Long,
    val heartbeatFallbackMs: Long,
    val backoff: BackoffSettings,
    val snapshotEnabled: Boolean,
    val snapshotFileName: String,
    val fileTree: FileTreeSettings,
    val override: OverrideSettings,
    // 被主动下线后降频探测间隔（FR-49）；默认 5 分钟，足够大以不刷屏，又能在取消下线后较快自动恢复。
    val offlineProbeIntervalMs: Long = 300_000,
    // 默认关闭的消息参数：让既有测试与不关心消息的调用方无需显式构造（FR-26 增量字段）。
    val messaging: MessagingSettings =
        MessagingSettings(
            enabled = false,
            rpcTimeoutMs = 5000,
        ),
    // BC 代理路由参数（FR-48）：默认空（未配 → 默认服走兜底首个在线子服）；让既有测试 / bukkit 无需显式构造。
    val proxy: ProxySettings = ProxySettings(homeGroup = "", homeZone = ""),
    // 文件资产索引（FR-163）：默认启用；有默认值让既有测试 / 不关心资产的调用方无需显式构造。
    val assets: AssetIndexSettings =
        AssetIndexSettings(
            enabled = true,
            scanIntervalSec = 1800,
            manifestFileName = "asset-manifest.json",
        ),
    // 单个业务插件的配置重载超时（毫秒，FR-274）。
    // **默认 30000**：默认 0 意味着开箱即用时没有任何超时保护——一个卡死插件会永久卡住
    // 交付命令链，只能等控制面 activate_timeout_sec 整体超时，而回执里看不出是哪个插件。
    // 必须**小于控制面的 activate_timeout_sec**，否则控制面先判整体超时。
    val configReloadTimeoutMs: Long = 30_000,
    // 并发重载的插件数上限（FR-280）。默认 64：单服装 60+ 插件是常见形态（大厅服），
    // 并发位小于插件数时多出来的会排队，总耗时退化成「批次 × 最慢插件」。
    val configReloadPoolSize: Int = 64,
    // 接入令牌来源仅用于诊断，默认 UNKNOWN 兼容直接构造 AgentSettings 的调用方。
    val credentialSource: CredentialSource = CredentialSource.UNKNOWN,
) {
    /** 当前选用的控制面基址（MVP：首个 endpoint）。 */
    fun primaryEndpoint(): String = endpoints.first().trimEnd('/')
}

/**
 * 文件资产索引（FR-163）本地参数。周期扫描间隔来自本地 config.yml——
 * agent 无设置轮询通道，控制面对该间隔的热更下发不在本期范围（见规格 §4.2，YAGNI）。
 *
 * @param enabled          是否启用文件资产索引（关则不扫描、不上报清单）
 * @param scanIntervalSec  周期扫描间隔（秒），下限 300（AgentBootstrap 读取时兜底收口）
 * @param manifestFileName 本地清单缓存文件名（落 agent 数据目录）
 */
data class AssetIndexSettings(
    val enabled: Boolean,
    val scanIntervalSec: Long,
    val manifestFileName: String,
)

/**
 * BC 代理本地路由参数（FR-48）。它是数据面路由配置（「本代理服务哪个小区的玩家」），
 * 不是 serverId→zone 的权威归属声明（不违反 ADR-0004 / zone 禁 BC）。
 *
 * @param homeGroup BC 服务的大区（空串=未配，默认服走兜底首个在线子服）
 * @param homeZone  BC 服务的小区（空串=未配）
 */
data class ProxySettings(
    val homeGroup: String,
    val homeZone: String,
)

/**
 * 文件树托管（通道B）同步参数。
 *
 * @param enabled              是否启用文件树同步循环（关则不拉、不落盘，纯配置中心行为）
 * @param targetSubDir         镜像目标子目录（相对插件 plugins 基目录；空串=直接落 plugins 根）
 * @param appliedManifestFileName 本地已落盘清单文件名（落 agent 数据目录）
 */
data class FileTreeSettings(
    val enabled: Boolean,
    val targetSubDir: String,
    val appliedManifestFileName: String,
)

/**
 * 三方插件文件覆盖兼容（FR-15）本地参数（ADR-0011）。
 *
 * 命令白名单**放本地、不由控制面下发**（反向制衡）：控制面被攻破也无法越白名单提权。**默认空**。
 *
 * @param commandWhitelist 重载命令首 token 白名单（默认空 = 命令派发能力实质关闭）
 * @param backupDirName    覆盖前备份区目录名（落 agent 数据目录下，与镜像目标分离）
 */
data class OverrideSettings(
    val commandWhitelist: Set<String>,
    val backupDirName: String,
)

/**
 * 指数退避参数。
 *
 * @param initialMs   初始等待（毫秒）
 * @param maxMs       等待上限（毫秒）
 * @param multiplier  每次倍率
 * @param jitterRatio 抖动比例（±）
 */
data class BackoffSettings(
    val initialMs: Long,
    val maxMs: Long,
    val multiplier: Double,
    val jitterRatio: Double,
)
