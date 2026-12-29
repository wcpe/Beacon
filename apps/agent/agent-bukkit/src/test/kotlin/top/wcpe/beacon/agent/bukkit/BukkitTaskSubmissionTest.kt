package top.wcpe.beacon.agent.bukkit

import org.bukkit.plugin.IllegalPluginAccessException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class BukkitTaskSubmissionTest {
    @Test
    fun `正常只排一次卸载后不再提交`() {
        var submissions = 0
        submitIfEnabled({ true }) { submissions++ }
        submitIfEnabled({ false }) { submissions++ }
        assertEquals(1, submissions)
    }

    @Test
    fun `检查后插件被禁用时安全退出不再重试`() {
        var enabled = true
        var submissions = 0
        submitIfEnabled({ enabled }) {
            submissions++
            enabled = false
            throw IllegalPluginAccessException("disabled")
        }
        assertEquals(1, submissions)
    }

    @Test
    fun `插件仍启用或出现其他异常时不隐藏错误`() {
        assertFailsWith<IllegalPluginAccessException> {
            submitIfEnabled({ true }) { throw IllegalPluginAccessException("rejected") }
        }
        var enabled = true
        assertFailsWith<IllegalStateException> {
            submitIfEnabled({ enabled }) {
                enabled = false
                error("unrelated")
            }
        }
    }
}
