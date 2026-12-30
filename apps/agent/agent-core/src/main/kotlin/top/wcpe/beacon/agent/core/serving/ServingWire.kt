package top.wcpe.beacon.agent.core.serving

import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.transport.HttpCancellation
import top.wcpe.beacon.agent.core.transport.HttpRequest
import java.util.UUID

/** 受管排空必须回显真实操作号。人工排空只在本机以保留值通知业务关门。 */
internal data class ServingDirective(val draining: Boolean, val operationId: String) {
    fun localValue(): String = if (draining && operationId.isEmpty()) UUID(0, 0).toString() else operationId

    companion object {
        /** 缺字段、错代、错序及无效操作号都不可解释成恢复服务。 */
        fun parse(
            body: Any?,
            runId: String,
            sequence: Long,
        ): ServingDirective {
            require(body is Map<*, *> && body["runId"] == runId)
            val received = body["sequence"]
            require((received is Long || received is Int) && (received as Number).toLong() == sequence)
            val draining = body["draining"]
            val id = body["operationId"]
            require(draining is Boolean && id is String)
            if (id.isNotEmpty()) require(draining && UUID.fromString(id).toString() == id)
            return ServingDirective(draining, id)
        }
    }
}

/** 字段均由业务提供，采样缺失必须保留为未知。严禁透传业务返回的任意键。 */
internal data class ServingFacts(
    val ready: Boolean,
    val admissionsClosed: Boolean,
    val players: Int,
    val activeRooms: Int,
    val reservations: Int,
    val pendingWrites: Int,
) {
    companion object {
        val UNKNOWN = ServingFacts(false, false, -1, -1, -1, -1)

        fun read(values: Map<*, *>): ServingFacts =
            ServingFacts(
                values["ready"] as Boolean,
                values["admissionsClosed"] as Boolean,
                count(values["players"]),
                count(values["activeRooms"]),
                count(values["reservations"]),
                count(values["pendingWrites"]),
            )

        private fun count(value: Any?): Int {
            require(value is Int || value is Long)
            val count = (value as Number).toLong()
            require(count in -1L..Int.MAX_VALUE.toLong())
            return count.toInt()
        }
    }
}

/** 单次请求的身份和序号在发送前冻结。 */
internal data class ServingRequest(
    val identity: AgentIdentity,
    val runId: String,
    val sequence: Long,
    val directive: ServingDirective?,
    val cancellation: HttpCancellation,
)

internal fun BeaconApiClient.reportServing(
    request: ServingRequest,
    facts: ServingFacts,
): ServingDirective {
    val body =
        mapOf(
            "runId" to request.runId,
            "sequence" to request.sequence,
            "operationId" to request.directive?.operationId.orEmpty(),
            "ready" to (facts.ready && request.directive != null),
            "admissionsClosed" to facts.admissionsClosed,
            "players" to facts.players,
            "activeRooms" to facts.activeRooms,
            "reservations" to facts.reservations,
            "pendingWrites" to facts.pendingWrites,
        )
    val response =
        exec(
            HttpRequest(
                method = "POST",
                url = "$base/beacon/v2/agent/serving/report",
                headers = headers(withBody = true, identity = request.identity),
                body = codec.encode(body),
                readTimeoutMs = minOf(3000L, settings.requestTimeoutMs),
                cancellation = request.cancellation,
            ),
        )
    check(response != null && response.statusCode == 200)
    return ServingDirective.parse(codec.decode(response.body), request.runId, request.sequence)
}
