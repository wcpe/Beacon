package top.wcpe.beacon.agent.proxy

import taboolib.common.platform.function.getDataFolder
import taboolib.common.platform.function.severe
import taboolib.common.platform.function.submit
import taboolib.common.platform.function.submitAsync
import taboolib.common.platform.function.warning
import top.wcpe.beacon.agent.core.api.EffectiveConfigView
import top.wcpe.beacon.agent.core.browse.FsBrowseReader
import top.wcpe.beacon.agent.core.command.PluginsTreeReader
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import taboolib.common.platform.function.info as tabooInfo

/** 代理没有游戏主线程。网络、文件和延迟任务仍统一交 TabooLib 异步调度。 */
internal class ProxyPlatformAdapter(
    private val host: ProxyHost<*>,
    private val view: EffectiveConfigView,
) : PlatformAdapter {
    override fun runAsync(task: () -> Unit) {
        submitAsync { task() }
    }

    override fun runAsyncDelayed(
        delayMs: Long,
        task: () -> Unit,
    ) {
        submit(async = true, delay = (delayMs / 50).coerceAtLeast(1)) { task() }
    }

    override fun runSync(task: () -> Unit) {
        submit(async = false) { task() }
    }

    override fun dataFolder() = getDataFolder()

    override fun publishConfigChanged(
        changed: Set<String>,
        newMd5: String,
    ) = view.fireChanged(changed, newMd5)

    override fun dispatchConsoleCommand(command: String) = host.dispatch(command)

    override val gracefulShutdownSupported = true

    override fun gracefulShutdown(reason: String) {
        info("交付 restart 生效：优雅停机 ${host.platformName} 代理，等宿主自启拉起（原因：$reason）")
        host.shutdown()
    }

    override fun info(msg: String) = tabooInfo(msg)

    override fun warn(msg: String) = warning(msg)

    override fun error(
        msg: String,
        t: Throwable?,
    ) = severe(if (t != null) "$msg：${t.message}" else msg)

    // 文件树与浏览统一下沉到核心的路径保护实现，资产预览的根须和扫描根一致。
    override fun readPluginsTree() = PluginsTreeReader.read(pluginsBaseFolder())

    override fun readPluginsTreeMetadata() = PluginsTreeReader.readMetadata(pluginsBaseFolder())

    override fun browseListDir(
        relPath: String,
        offset: Int,
        limit: Int,
    ) = FsBrowseReader.listDir(pluginsBaseFolder(), relPath, offset, limit)

    override fun browseReadTree(
        relPath: String,
        maxDepth: Int,
    ) = FsBrowseReader.readTree(pluginsBaseFolder(), relPath, maxDepth)

    override fun browseReadFile(relPath: String) = FsBrowseReader.readFile(pluginsBaseFolder(), relPath)

    override fun browseReadAsset(
        relPath: String,
        maxBytes: Int,
    ) = FsBrowseReader.readAsset(pluginsBaseFolder().parentFile ?: pluginsBaseFolder(), relPath, maxBytes)
}
