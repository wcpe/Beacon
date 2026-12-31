package top.wcpe.beacon.agent.bukkit

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class OnlineCountSampleTest {
    @Test
    fun `未采样和读数过期时不能补报零在线`() {
        val sample = OnlineCountSample()
        assertNull(sample.read(0))
        sample.refresh(0) { 0 }
        assertEquals(0, sample.read(1_000_000_000L))
        assertNull(sample.read(3_000_000_000L))
    }

    @Test
    fun `读取异常立即撤销旧零值且可恢复`() {
        val sample = OnlineCountSample()
        sample.refresh(0) { 0 }
        sample.refresh(1) { error("no reading") }
        assertNull(sample.read(2))
        sample.refresh(3) { 5 }
        assertEquals(5, sample.read(4))
        sample.clear()
        assertNull(sample.read(5))
    }
}
