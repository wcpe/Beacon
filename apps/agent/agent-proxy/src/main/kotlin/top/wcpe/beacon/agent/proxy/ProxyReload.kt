package top.wcpe.beacon.agent.proxy

import top.wcpe.beacon.agent.core.lifecycle.OpsCommandText
import top.wcpe.beacon.agent.core.settings.PushedConfigPolicy

/** 仅刷新消息开关，不重建代理、玩家会话、身份或目录。调用者负责切到异步线程。 */
internal class ProxyReload(
    private val poll: () -> Unit,
    private val local: () -> Boolean,
    private val pushed: () -> Map<String, String>,
    private val apply: (Boolean) -> Boolean,
    private val available: () -> Boolean,
    private val env: (String) -> String? = System::getenv,
) {
    /** 同一代代理串行读盘和应用，避免旧请求覆盖新配置。 */
    @Synchronized
    fun run(): List<String> {
        poll()
        return listOf(OpsCommandText.RELOAD_TRIGGERED, reloadMessaging())
    }

    private fun reloadMessaging(): String {
        val selection =
            try {
                resolve()
            } catch (_: Exception) {
                // YAML 异常可能包含配置原文，禁止把异常消息带入命令或日志。
                return "消息开关未更新，保留原状态。请检查 config.yml 的 messaging.enabled 和下发缓存"
            }
        val (enabled, source) = selection
        return if (apply(enabled)) describe(enabled, source) else "消息开关更新失败，请检查当前代理的注册状态和任务调度"
    }

    private fun describe(
        enabled: Boolean,
        source: String,
    ): String {
        val state =
            when {
                !enabled -> "已停用"
                available() -> "已就绪"
                else -> "已启用，等待注册或通道探测"
            }
        return "messaging.enabled=$enabled（来源 $source），跨服消息$state"
    }

    private fun resolve(): Pair<Boolean, String> {
        // 与 EffectiveSettingsResolver 的优先级一致。先校验文件，解析失败不修改运行态。
        val fileValue = local()
        val overrides = PushedConfigPolicy.partition(pushed()).first
        val remote = overrides["messaging.enabled"].asBoolean()
        val environment = env("BEACON_AGENT_MESSAGING_ENABLED").asBoolean()
        return when {
            remote != null -> remote to "下发缓存"
            environment != null -> environment to "环境变量"
            else -> fileValue to "config.yml"
        }
    }

    private fun String?.asBoolean(): Boolean? = this?.trim()?.lowercase()?.toBooleanStrictOrNull()
}
