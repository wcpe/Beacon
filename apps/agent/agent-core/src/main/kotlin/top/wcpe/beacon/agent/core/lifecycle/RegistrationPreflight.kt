package top.wcpe.beacon.agent.core.lifecycle

import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.identity.JoinDecision
import top.wcpe.beacon.agent.core.settings.AgentSettings
import top.wcpe.beacon.agent.core.settings.CredentialSource
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.HttpTransport
import top.wcpe.beacon.agent.core.transport.JsonCodec

/** 只读预检命令的可选参数。参数只在内存中使用，不会写入凭据文件。 */
data class RegistrationPreflightRequest(
    val endpoint: String? = null,
    val token: String? = null,
) {
    companion object {
        const val USAGE = "用法：/beacon preflight [控制面地址 令牌]（只读检查，不会提交注册或写入凭据）"
    }

    override fun toString(): String = "RegistrationPreflightRequest(endpoint=<redacted>, token=<redacted>)"
}

typealias RegistrationPreflightRunner = (RegistrationPreflightRequest) -> List<String>

/** 预检时使用的生效接入信息。令牌只进入请求头，不进入结果文案。 */
data class RegistrationPreflightConfig(
    val endpoint: String,
    val token: String,
    val identityId: String?,
    val credentialSource: CredentialSource,
    val requestTimeoutMs: Long,
) {
    override fun toString(): String =
        "RegistrationPreflightConfig(endpoint=<redacted>, token=<redacted>, identityId=$identityId, " +
            "credentialSource=$credentialSource, requestTimeoutMs=$requestTimeoutMs)"
}

sealed interface RegistrationPreflightResult {
    data object InvalidConfiguration : RegistrationPreflightResult

    data object NoIdentity : RegistrationPreflightResult

    data object Unauthorized : RegistrationPreflightResult

    data object NotFound : RegistrationPreflightResult

    data object InvalidIdentity : RegistrationPreflightResult

    data object Unreachable : RegistrationPreflightResult

    data class Status(
        val status: String,
        val namespace: String,
        val serverId: String,
    ) : RegistrationPreflightResult

    data class Unexpected(val statusCode: Int) : RegistrationPreflightResult
}

/** 从生效设置和可选命令参数构造预检配置，不触发身份创建或凭据保存。 */
fun RegistrationPreflightRequest.toConfig(
    settings: AgentSettings,
    identityId: String?,
): RegistrationPreflightConfig {
    val hasOverrides = endpoint != null || token != null
    return RegistrationPreflightConfig(
        endpoint = (endpoint ?: settings.endpoints.firstOrNull().orEmpty()).trim(),
        token = token ?: settings.bootstrapToken,
        identityId = identityId?.takeIf { it.isNotBlank() },
        credentialSource = if (hasOverrides) CredentialSource.COMMAND_ARGUMENTS else settings.credentialSource,
        requestTimeoutMs = settings.requestTimeoutMs,
    )
}

/** 执行只读身份状态查询。只允许 GET registration，不会调用注册接口。 */
internal fun probeRegistrationPreflight(
    config: RegistrationPreflightConfig,
    transport: HttpTransport,
    codec: JsonCodec,
): RegistrationPreflightResult {
    if (!JoinDecision.looksLikeEndpoint(config.endpoint) || isPlaceholder(config.endpoint)) {
        return RegistrationPreflightResult.InvalidConfiguration
    }
    if (config.token.isBlank() || isPlaceholder(config.token)) {
        return RegistrationPreflightResult.InvalidConfiguration
    }
    val identityId = config.identityId ?: return RegistrationPreflightResult.NoIdentity
    val response =
        runCatching {
            transport.execute(
                HttpRequest(
                    method = "GET",
                    url = "${config.endpoint.trimEnd('/')}/beacon/v2/agent/registration?identityId=$identityId",
                    headers = mapOf(BeaconApiClient.HEADER_TOKEN to config.token),
                    body = null,
                    readTimeoutMs = config.requestTimeoutMs,
                ),
            )
        }.getOrNull() ?: return RegistrationPreflightResult.Unreachable
    return when (response.statusCode) {
        200 -> parseStatus(response.body, codec)
        400 -> RegistrationPreflightResult.InvalidIdentity
        401 -> RegistrationPreflightResult.Unauthorized
        404 -> RegistrationPreflightResult.NotFound
        else -> RegistrationPreflightResult.Unexpected(response.statusCode)
    }
}

/** 执行预检并生成可脱敏复制的中文结果。 */
fun runRegistrationPreflight(
    config: RegistrationPreflightConfig,
    transport: HttpTransport,
    codec: JsonCodec,
): List<String> {
    val result = probeRegistrationPreflight(config, transport, codec)
    return registrationPreflightLines(config, result)
}

internal fun registrationPreflightLines(
    config: RegistrationPreflightConfig,
    result: RegistrationPreflightResult,
): List<String> {
    val tokenLine =
        if (config.token.isNotBlank() && !isPlaceholder(config.token)) {
            "namespace access token：已配置（来源=${config.credentialSource.label}，内容已隐藏）"
        } else {
            "namespace access token：未配置或仍是模板占位符"
        }
    val lines =
        mutableListOf(
            "[BEACON_PREFLIGHT] Beacon 只读预检",
            "控制面地址格式：${if (JoinDecision.looksLikeEndpoint(config.endpoint) && !isPlaceholder(config.endpoint)) "通过" else "未通过"}",
            tokenLine,
        )
    when (result) {
        RegistrationPreflightResult.InvalidConfiguration ->
            lines += "预检未执行：请先填入真实控制面地址和 namespace access token，不能使用模板占位符。"
        RegistrationPreflightResult.NoIdentity ->
            lines += "身份状态：未检查（本机尚无已保存 identityId；预检不会创建身份或提交注册申请）。实际接入请通过当前配置启动 agent 或执行 /beacon join。"
        RegistrationPreflightResult.Unauthorized ->
            lines += "身份状态：鉴权失败（401）。请核对 namespace access token 与目标控制面，预检未提交注册申请。"
        RegistrationPreflightResult.NotFound ->
            lines += "身份状态：未找到该身份（404）。请确认控制面地址和 namespace，必要时使用 /beacon join 重新接入。"
        RegistrationPreflightResult.InvalidIdentity ->
            lines += "身份状态：identityId 无效（400）。请保留本机身份文件并检查 agent 版本，预检未改写本地文件。"
        RegistrationPreflightResult.Unreachable ->
            lines += "连通性：未通过。控制面不可达或地址格式无效，请核对地址和网络后重试。"
        is RegistrationPreflightResult.Status ->
            lines += registrationStatusLine(result)
        is RegistrationPreflightResult.Unexpected ->
            lines += "身份状态：控制面返回未预期的 HTTP ${result.statusCode}，请查看控制面日志后再重试。"
    }
    lines += "预检保证只读：不会提交注册申请、轮换凭据或改写本地文件。"
    return lines
}

private fun registrationStatusLine(result: RegistrationPreflightResult.Status): String {
    val identity =
        listOf(result.namespace, result.serverId)
            .map(::safePreflightLabel)
            .filter { it.isNotBlank() }
            .joinToString("/")
            .ifBlank { "未分配" }
    val status = safePreflightLabel(result.status)
    return when (status.lowercase()) {
        "active" -> "身份状态：active（$identity）。下一步：保持当前配置，启动或重连 agent 即可进入数据面。"
        "pending" -> "身份状态：pending（$identity），等待管理员确认。下一步：请管理员在 Beacon 后台处理该身份，agent 会自动查询进度，无需反复 join 或重启。"
        "conflict" -> "身份状态：身份冲突（$identity）。下一步：先确认旧实例是否仍在线，再保留原绑定或发起迁移审批，处理完成后再重试。"
        "rejected" -> "身份状态：申请已拒绝（$identity）。下一步：请管理员查看审批记录和拒绝原因，修正后再发起接入。"
        "disabled" -> "身份状态：已禁用（$identity）。下一步：请管理员启用该身份，启用后 agent 会继续查询。"
        "unbound" -> "身份状态：已解绑（$identity）。下一步：请管理员确认新的归属，再重新发起接入。"
        else -> "身份状态：控制面返回未知状态“$status”，请查看控制面日志后再处理。"
    }
}

private fun parseStatus(
    body: String,
    codec: JsonCodec,
): RegistrationPreflightResult {
    val obj = runCatching { codec.decode(body) as? Map<*, *> }.getOrNull() ?: return RegistrationPreflightResult.Unexpected(200)
    return RegistrationPreflightResult.Status(
        status = obj["status"] as? String ?: return RegistrationPreflightResult.Unexpected(200),
        namespace = obj["namespace"] as? String ?: "",
        serverId = obj["serverId"] as? String ?: "",
    )
}

private fun isPlaceholder(raw: String): Boolean {
    val text = raw.trim()
    if (text.length < 3) return false
    return (text.startsWith("<") && text.endsWith(">")) ||
        (text.startsWith("\${") && text.endsWith("}"))
}

private fun safePreflightLabel(raw: String): String = raw.replace(Regex("[\\r\\n]"), " ").take(128)
