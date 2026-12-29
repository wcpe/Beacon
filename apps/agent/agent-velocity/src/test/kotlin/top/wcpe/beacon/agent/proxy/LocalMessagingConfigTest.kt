package top.wcpe.beacon.agent.proxy

import org.junit.jupiter.api.io.TempDir
import java.io.File
import java.util.UUID
import kotlin.test.Test
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class LocalMessagingConfigTest {
    @Test
    fun `每次从磁盘重读并接受布尔值和带引号的开关`(
        @TempDir folder: File,
    ) {
        val config = folder.resolve("config.yml")
        config.writeText("messaging:\n  enabled: true # 开启\n")
        assertTrue(LocalMessagingConfig.readEnabled(folder))
        config.writeText("messaging: {enabled: false}")
        assertFalse(LocalMessagingConfig.readEnabled(folder))
        config.writeText("messaging:\n  enabled: \"true\"\n")
        assertTrue(LocalMessagingConfig.readEnabled(folder))
        config.writeText("messaging: {enabled: 'false'}")
        assertFalse(LocalMessagingConfig.readEnabled(folder))
    }

    @Test
    fun `有效配置缺省时使用启动默认值且忽略其他层级开关`(
        @TempDir folder: File,
    ) {
        val config = folder.resolve("config.yml")
        config.writeText("snapshot: {enabled: true}\n# messaging: {enabled: true}")
        assertFalse(LocalMessagingConfig.readEnabled(folder))
        config.writeText("messaging: {rpc-timeout-ms: 5000}")
        assertFalse(LocalMessagingConfig.readEnabled(folder))
    }

    @Test
    fun `文件缺失或写入中不返回关闭指令`(
        @TempDir folder: File,
    ) {
        assertFailsWith<IllegalArgumentException> { LocalMessagingConfig.readEnabled(folder) }
        for (text in listOf("", "  \n# 等待写入\n", "messaging:", "messaging: {enabled:", "[]")) {
            folder.resolve("config.yml").writeText(text)
            assertFailsWith<IllegalArgumentException> { LocalMessagingConfig.readEnabled(folder) }
        }
    }

    @Test
    fun `拒绝类型错误和多义的开关`(
        @TempDir folder: File,
    ) {
        for (value in listOf("1", "no", "'yes'", "null", "[]", "{}", "''", "true, enabled: false")) {
            folder.resolve("config.yml").writeText("messaging: {enabled: $value}")
            assertFailsWith<IllegalArgumentException> { LocalMessagingConfig.readEnabled(folder) }
        }
        for (separator in listOf("\n", "\n---\n")) {
            folder.resolve("config.yml").writeText("messaging: {enabled: true}${separator}messaging: {enabled: false}")
            assertFailsWith<IllegalArgumentException> { LocalMessagingConfig.readEnabled(folder) }
        }
    }

    @Test
    fun `失败不向命令和日志透传配置原文`(
        @TempDir folder: File,
    ) {
        val marker = UUID.randomUUID().toString()
        folder.resolve("config.yml").writeText("messaging: {enabled: true}\nbeacon: {bootstrap-token: $marker")
        val error = assertFailsWith<IllegalArgumentException> { LocalMessagingConfig.readEnabled(folder) }
        assertFalse(error.stackTraceToString().contains(marker))
        assertNull(error.cause)
    }
}
