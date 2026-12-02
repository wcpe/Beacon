package top.wcpe.beacon.agent.core.config

import top.wcpe.beacon.agent.core.api.ConfigReloadReport
import top.wcpe.beacon.agent.core.api.PluginReloadOutcome
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/**
 * [ConfigApplier] 周期同步路径的契约测试（守 `docs/specs/delivery-reload-ack.md` §3.3）。
 *
 * 规格要求：周期同步路径必须「记录 adapter.error 明细后仍返回 true」——
 * 前者保证插件重载失败可观测（否则就是规格要堵的「假成功」），
 * 后者保证单个插件失败不得中断周期同步循环。
 */
class ConfigApplierReloadReportTest {
    @Test
    fun `派发存在失败时记录 error 明细但仍返回 true`() {
        val store = EffectiveConfigStore()
        val adapter = RecordingAdapter()
        // 上报一个失败 outcome：模拟某插件 reload 抛异常。
        adapter.report =
            ConfigReloadReport(
                changedDataIds = setOf("plugins/Foo/config.yml"),
                newMd5 = "md5-new",
                outcomes = listOf(PluginReloadOutcome.failed("plugins/Foo", "配置解析失败")),
            )
        val applier = ConfigApplier(store, null, adapter)

        val applied = applier.apply(result(md5 = "md5-new"))

        assertTrue(applied, "周期同步路径不得因插件失败返回 false（那会中断同步循环）")
        val errors = adapter.logs.filter { it.first == "error" }
        assertTrue(
            errors.isNotEmpty(),
            "插件重载失败必须记录 error 明细，否则该路径上失败完全不可见（规格 §3.3）",
        )
        assertTrue(
            errors.any { it.second.contains("plugins/Foo") },
            "失败明细应包含失败插件标识，便于定位：${errors.map { it.second }}",
        )
    }

    @Test
    fun `派发无失败时不记录 error`() {
        val store = EffectiveConfigStore()
        val adapter = RecordingAdapter()
        adapter.report =
            ConfigReloadReport(
                changedDataIds = setOf("plugins/Foo/config.yml"),
                newMd5 = "md5-ok",
                outcomes = listOf(PluginReloadOutcome.ok("plugins/Foo")),
            )
        val applier = ConfigApplier(store, null, adapter)

        val applied = applier.apply(result(md5 = "md5-ok"))

        assertTrue(applied)
        assertEquals(
            0,
            adapter.logs.count { it.first == "error" },
            "无失败时不应产生 error 日志（避免噪音）",
        )
    }

    @Test
    fun `md5 未变时跳过广播`() {
        val store = EffectiveConfigStore()
        store.replace(result(md5 = "md5-same"))
        val adapter = RecordingAdapter()
        val applier = ConfigApplier(store, null, adapter)

        val applied = applier.apply(result(md5 = "md5-same"))

        assertEquals(false, applied, "md5 相同应幂等跳过")
        assertEquals(0, adapter.publishCount, "跳过时不应派发配置变更")
    }

    private fun result(md5: String) =
        EffectiveResult(
            namespace = "prod",
            serverId = "lobby-1",
            group = null,
            zone = null,
            md5 = md5,
            items = emptyList(),
        )

    /** 记录日志与派发次数的假适配器；report 可注入以模拟不同的派发结果。 */
    private class RecordingAdapter : PlatformAdapter {
        val logs = mutableListOf<Pair<String, String>>()
        var publishCount = 0
        var report: ConfigReloadReport? = null

        override fun dataFolder(): File = File(".")

        override fun runAsync(task: () -> Unit) {
            task()
        }

        override fun runAsyncDelayed(
            delayMillis: Long,
            task: () -> Unit,
        ) {
            task()
        }

        override fun runSync(task: () -> Unit) {
            task()
        }

        override fun info(msg: String) {
            logs += "info" to msg
        }

        override fun warn(msg: String) {
            logs += "warn" to msg
        }

        override fun error(
            msg: String,
            cause: Throwable?,
        ) {
            logs += "error" to msg
        }

        override fun publishConfigChanged(
            changed: Set<String>,
            newMd5: String,
        ): ConfigReloadReport {
            publishCount++
            return report ?: ConfigReloadReport(changed, newMd5, emptyList())
        }
    }
}
