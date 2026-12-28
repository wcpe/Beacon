package top.wcpe.beacon.agent.core.messaging

import kotlin.test.Test
import kotlin.test.assertEquals

class IdempotentInboxTest {
    @Test
    fun duplicatePollReturnsOriginalOutcomeWithoutReplaying() {
        val inbox = IdempotentInbox()
        var calls = 0
        repeat(2) {
            val outcome =
                inbox.receive("source", "message", 1000, 100) {
                    calls++
                    InboundOutcome.delivered(10)
                }
            assertEquals(InboundOutcome.STATUS_DELIVERED, outcome.status)
        }
        val expired =
            inbox.receive("source", "message", 1000, 1000) {
                calls++
                InboundOutcome.delivered(10)
            }
        assertEquals(InboundOutcome.STATUS_FAILED, expired.status)
        assertEquals(1, calls)
    }
}
