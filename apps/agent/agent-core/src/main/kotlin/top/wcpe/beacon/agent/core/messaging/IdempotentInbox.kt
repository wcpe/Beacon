package top.wcpe.beacon.agent.core.messaging

internal class IdempotentInbox {
    private data class Receipt(val expiresAt: Long, val outcome: InboundOutcome)

    private val delivered = mutableMapOf<Pair<String, String>, Receipt>()

    @Synchronized
    fun receive(
        source: String,
        id: String,
        expiresAt: Long,
        now: Long,
        deliver: () -> InboundOutcome,
    ): InboundOutcome {
        delivered.entries.removeIf { it.value.expiresAt <= now }
        if (expiresAt <= now || expiresAt > now + 31000L) return InboundOutcome.failed("ttl_expired")
        val key = source to id
        delivered[key]?.let { return it.outcome }
        if (delivered.size >= 4096) return InboundOutcome.failed("queue_overflow")
        val outcome = runCatching(deliver).getOrElse { InboundOutcome.failed("handler_error") }
        delivered[key] = Receipt(expiresAt, outcome)
        return outcome
    }
}
