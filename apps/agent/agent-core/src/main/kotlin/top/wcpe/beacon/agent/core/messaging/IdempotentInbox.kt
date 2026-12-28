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
        val key = source to id
        val valid = expiresAt > now && expiresAt <= now + 31000L
        val cached = delivered[key]
        val outcome =
            when {
                !valid -> InboundOutcome.failed("ttl_expired")
                cached != null -> cached.outcome
                delivered.size >= 4096 -> InboundOutcome.failed("queue_overflow")
                else -> runCatching(deliver).getOrElse { InboundOutcome.failed("handler_error") }
            }
        if (valid && cached == null && delivered.size < 4096) delivered[key] = Receipt(expiresAt, outcome)
        return outcome
    }
}
