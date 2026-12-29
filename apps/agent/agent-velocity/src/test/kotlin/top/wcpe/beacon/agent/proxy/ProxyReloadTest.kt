package top.wcpe.beacon.agent.proxy

import top.wcpe.beacon.agent.core.lifecycle.OpsCommandText
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ProxyReloadTest {
    @Test
    fun `重新读取磁盘保留远端轮询且无效配置不关闭正在运行的消息`() {
        val dir = Files.createTempDirectory("beacon-proxy-reload").toFile()
        try {
            val config = dir.resolve("config.yml")
            var polls = 0
            val changes = mutableListOf<Boolean>()
            val command =
                ProxyReload(
                    poll = { polls++ },
                    local = { LocalMessagingConfig.readEnabled(dir) },
                    pushed = { emptyMap() },
                    apply = { changes.add(it) },
                    available = { false },
                    env = { null },
                )
            config.writeText("messaging:\n  enabled: \"true\"\n")
            val result = command.run()
            assertEquals(OpsCommandText.RELOAD_TRIGGERED, result.first())
            assertTrue(result.last().contains("等待"))
            config.writeText("messaging: {enabled: invalid-private-value}")
            val failed = command.run()
            assertTrue(failed.last().contains("保留原状态"))
            assertFalse(failed.toString().contains("invalid-private-value"))
            assertEquals(listOf(true), changes)
            config.writeText("messaging: {enabled: false}")
            assertTrue(command.run().last().contains("已停用"))
            assertEquals(listOf(true, false), changes)
            assertEquals(3, polls)
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test
    fun `下发大于环境变量大于文件且失效代理不能报告成功`() {
        var remote = "TRUE"
        var active = true
        val changes = mutableListOf<Boolean>()
        val command =
            ProxyReload(
                poll = {},
                local = { true },
                pushed = { mapOf("messaging.enabled" to remote) },
                apply = { active && changes.add(it) },
                available = { active },
                env = { if (it == "BEACON_AGENT_MESSAGING_ENABLED") "false" else null },
            )
        assertTrue(command.run().last().contains("已就绪"))
        remote = ""
        assertTrue(command.run().last().contains("环境变量"))
        active = false
        assertTrue(command.run().last().contains("更新失败"))
        assertEquals(listOf(true, false), changes)
    }
}
