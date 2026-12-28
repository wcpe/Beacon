package top.wcpe.beacon.agent.core.lifecycle

import top.wcpe.beacon.agent.core.client.RegisterOutcome
import top.wcpe.beacon.agent.core.client.RegistrationPollResult
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.settings.AgentSettings

internal const val REGISTRATION_AUTH_401_CODE = "BEACON_AUTH_401"
internal const val REGISTRATION_RECOVERED_CODE = "BEACON_AUTH_RECOVERED"
internal const val REGISTRATION_FAILED_CODE = "BEACON_REGISTER_FAILED"
internal const val REGISTRATION_PENDING_CODE = "BEACON_REGISTER_PENDING"
internal const val REGISTRATION_CONFLICT_CODE = "BEACON_IDENTITY_CONFLICT"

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

internal fun registrationPendingMessage(outcome: RegisterOutcome.PendingApproval): String {
    val identity = listOf(outcome.namespace, outcome.serverId).map(::safeRegistrationLabel).filter { it.isNotBlank() }.joinToString("/")
    val suffix = if (identity.isBlank()) "" else "（$identity）"
    return "[$REGISTRATION_PENDING_CODE] 身份申请已收到$suffix，正在等待管理员确认。请在 Beacon 后台处理该申请，agent 会自动查询进度，无需反复 join 或重启。"
}

internal fun registrationTerminalMessage(outcome: RegisterOutcome): String =
    when (outcome) {
        RegisterOutcome.IdentityConflict ->
            "[$REGISTRATION_CONFLICT_CODE] 身份冲突：请先确认旧实例是否仍在线，再保留原绑定或发起迁移审批，处理完成后再重试。"
        RegisterOutcome.Rejected -> "身份申请已被拒绝：请管理员查看审批记录和拒绝原因，修正后再发起接入。"
        RegisterOutcome.Disabled -> "身份已被禁用：请管理员启用该身份，启用后再重连 agent。"
        RegisterOutcome.Unbound -> "身份已被解绑：请管理员确认新的归属，再重新发起接入。"
        else -> "控制面未授予 active 身份"
    }

internal fun registrationPollTerminalMessage(result: RegistrationPollResult): String =
    when (result) {
        RegistrationPollResult.Conflict ->
            "[$REGISTRATION_CONFLICT_CODE] 身份冲突：请先确认旧实例是否仍在线，再保留原绑定或发起迁移审批，处理完成后再重试。"
        RegistrationPollResult.Rejected -> "身份申请已被拒绝：请管理员查看审批记录和拒绝原因，修正后再发起接入。"
        RegistrationPollResult.Disabled -> "身份已被禁用：请管理员启用该身份，启用后再重连 agent。"
        RegistrationPollResult.Unbound -> "身份已被解绑：请管理员确认新的归属，再重新发起接入。"
        else -> "控制面否决或解除身份绑定"
    }

private fun safeRegistrationLabel(raw: String): String = raw.replace(Regex("[\\r\\n]"), " ").take(128)
