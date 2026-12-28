package top.wcpe.beacon.agent.core.lifecycle

import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.settings.AgentSettings

internal const val REGISTRATION_AUTH_401_CODE = "BEACON_AUTH_401"
internal const val REGISTRATION_RECOVERED_CODE = "BEACON_AUTH_RECOVERED"
internal const val REGISTRATION_FAILED_CODE = "BEACON_REGISTER_FAILED"

/** 构造脱敏的 401 指引，只展示来源类型，不回显令牌、请求头或配置原文。 */
internal fun registrationUnauthorizedMessage(
    settings: AgentSettings,
    identity: AgentIdentity,
): String {
    val namespace = identity.namespace.ifBlank { "待控制面确认" }
    return "[$REGISTRATION_AUTH_401_CODE] v2 注册未通过鉴权；凭据来源=${settings.credentialSource.label}，目标命名空间=$namespace。" +
        "请核对控制面地址、目标命名空间和当前生效的 namespace access token。" +
        "旧版共享 agent-token 说明不适用于当前 v2 注册；若近期轮换过令牌，请同步更新各节点。" +
        "迁移指引见 docs/OPERATIONS.md §2；不会输出令牌、请求头或配置原文。"
}
