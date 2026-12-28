package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.command.SimpleCommand
import net.kyori.adventure.text.Component
import taboolib.common.platform.function.submitAsync
import taboolib.common.platform.function.warning
import top.wcpe.beacon.agent.core.identity.AgentCredentialsStore
import top.wcpe.beacon.agent.core.identity.JoinDecision
import top.wcpe.beacon.agent.core.lifecycle.BcDirectoryCommandText
import top.wcpe.beacon.agent.core.lifecycle.OpsCommandText
import top.wcpe.beacon.agent.core.lifecycle.RegistrationPreflightRequest
import top.wcpe.beacon.agent.core.lifecycle.RegistrationPreflightRunner
import top.wcpe.beacon.agent.core.lifecycle.forcePollNow
import top.wcpe.beacon.agent.core.lifecycle.forceSyncFileTreeNow
import top.wcpe.beacon.agent.proxy.ProxyOperations

/** 只注册一次根命令；接入成功后开放运维动作，撤销后仍可自助接入。 */
internal class VelocityCommand(
    private val credentials: AgentCredentialsStore,
    private val onJoined: () -> Unit,
) : SimpleCommand {
    internal var preflightRunner: RegistrationPreflightRunner = { _ -> listOf(RegistrationPreflightRequest.USAGE) }

    @Volatile
    var operations: ProxyOperations? = null

    override fun hasPermission(invocation: SimpleCommand.Invocation) = invocation.source().hasPermission("beacon.admin")

    override fun suggest(invocation: SimpleCommand.Invocation): List<String> {
        val args = invocation.arguments()
        if (args.size > 1 || !hasPermission(invocation)) return emptyList()
        return (OpsCommandText.SUBCOMMANDS.map { it.name } + listOf("join", "servers", "server"))
            .filter { it.startsWith(args.firstOrNull().orEmpty(), ignoreCase = true) }
    }

    override fun execute(invocation: SimpleCommand.Invocation) {
        if (!hasPermission(invocation)) return
        val args = invocation.arguments().toList()
        submitAsync {
            val result =
                runCatching { handle(args) }.getOrElse {
                    val message = "Beacon 命令未完成：${it.javaClass.simpleName}"
                    warning(message)
                    listOf(message)
                }
            result.forEach { invocation.source().sendMessage(Component.text(it)) }
        }
    }

    internal fun handle(args: List<String>): List<String> {
        val action = args.firstOrNull()?.lowercase()
        val ops = operations
        return when {
            action == "join" -> listOf(join(args.drop(1)))
            action == "preflight" -> preflight(args.drop(1))
            action == "help" -> BcDirectoryCommandText.HELP_LINES + JoinDecision.USAGE
            action == null -> BcDirectoryCommandText.USAGE_LINES + JoinDecision.USAGE
            ops == null -> listOf("Beacon 尚未接入或正在等待审批", JoinDecision.USAGE)
            action == "servers" && args.size <= 2 -> BcDirectoryCommandText.serversLines(ops.snapshot(), args.getOrNull(1))
            action == "server" && args.size <= 2 -> BcDirectoryCommandText.serverLines(ops.snapshot(), args.getOrNull(1))
            args.size != 1 -> BcDirectoryCommandText.USAGE_LINES
            else -> operate(ops, action)
        }
    }

    private fun operate(
        ops: ProxyOperations,
        action: String,
    ): List<String> =
        when (action) {
            "status" -> OpsCommandText.statusLines(ops.lifecycle.snapshot()) + BcDirectoryCommandText.statusLines(ops.snapshot())
            "reload" -> {
                ops.lifecycle.forcePollNow()
                listOf(OpsCommandText.RELOAD_TRIGGERED)
            }
            "reconnect" -> {
                ops.lifecycle.reconnectNow()
                listOf(OpsCommandText.RECONNECT_TRIGGERED)
            }
            "resync" -> listOf(OpsCommandText.resyncReply(ops.lifecycle.forceSyncFileTreeNow()))
            else -> BcDirectoryCommandText.USAGE_LINES
        }

    @Synchronized
    private fun join(args: List<String>): String {
        if (args.size != JoinDecision.REQUIRED_ARG_COUNT) return JoinDecision.USAGE
        return when (val decision = JoinDecision.decide(credentials.load(), args, credentials::newIdentityId)) {
            is JoinDecision.AlreadyBound -> JoinDecision.alreadyBoundMessage(decision.namespace, decision.serverId)
            is JoinDecision.InvalidEndpoint -> JoinDecision.invalidEndpointMessage()
            JoinDecision.MissingArgs -> JoinDecision.USAGE
            is JoinDecision.Proceed -> {
                check(operations == null) { "本机已接入" }
                credentials.save(decision.credentials)
                onJoined()
                "已保存接入凭据，正在连接；若需要审批，请联系管理员。"
            }
        }
    }

    private fun preflight(args: List<String>): List<String> {
        if (args.isNotEmpty() && args.size != 2) return listOf(RegistrationPreflightRequest.USAGE)
        val request = if (args.isEmpty()) RegistrationPreflightRequest() else RegistrationPreflightRequest(args[0], args[1])
        return preflightRunner(request)
    }
}
