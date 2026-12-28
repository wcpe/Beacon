package top.wcpe.beacon.agent.core.command

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ReceiptRetryTest {
    @Test
    fun retriesOnlyTransientReceiptsWithinDeadline() {
        val tasks = ArrayDeque<() -> Unit>()
        var now = 10L
        val retry = ReceiptRetry<Long>({ _, task -> tasks.addLast(task) }, { now })
        var calls = 0
        val results = mutableListOf<Boolean>()
        retry.submit(
            1,
            5000,
            {
                calls++
                if (calls == 1) null else 200
            },
            results::add,
        )
        assertEquals(1, calls)
        tasks.removeFirst()()
        assertEquals(listOf(true), results)
        retry.submit(2, 5000, { 403 }, results::add)
        assertTrue(tasks.isEmpty())
        retry.submit(3, 5000, { 429 }, results::add)
        now = 5001
        tasks.removeFirst()()
        assertEquals(listOf(true, false, false), results)
        retry.submit(4, 10000, { 503 }, results::add)
        retry.close()
        tasks.removeFirst()()
        assertTrue(tasks.isEmpty())
    }
}
