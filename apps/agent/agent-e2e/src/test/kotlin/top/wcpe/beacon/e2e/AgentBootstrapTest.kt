package top.wcpe.beacon.e2e

import java.io.File
import java.net.URI
import java.net.URLClassLoader
import java.util.Properties
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class AgentBootstrapTest {
    @Test
    fun `两端模板都从定制仓库解析 TabooLib 和 Reflex`() {
        val repository = URI("https://repo.wcpe.top/repository/maven-public/")
        for (node in listOf("backend", "proxy")) {
            val env = Properties()
            requireNotNull(javaClass.getResourceAsStream("/$node/env.properties")).use(env::load)
            for (key in listOf("repo-taboolib", "repo-reflex")) {
                val value = requireNotNull(env.getProperty(key)) { "$node 缺少 $key" }
                assertEquals(repository, URI(value), "$node 的 $key")
            }
        }
    }

    @Test
    fun `两端插件可加载 HTTP 消息运行时且无法加载旧引导`() {
        for (platform in listOf("Bukkit", "Bungee")) {
            val role = platform.lowercase()
            val jar = File(checkNotNull(System.getProperty("beacon.$role.jar")))
            // 独立加载每个成品，不让测试进程或另一端的类路径掩盖缺失的类。
            URLClassLoader(arrayOf(jar.toURI().toURL()), null).use { loader ->
                val root = "top.wcpe.beacon.agent"
                loader.loadClass("$root.$role.BeaconAgent$platform")
                loader.loadClass("$root.core.messaging.MessagingRuntime")
                loader.loadClass("$root.core.messaging.HttpMessageTransport")
                assertFailsWith<ClassNotFoundException>(platform) {
                    loader.loadClass("$root.$role.${platform}MessagingBootstrap")
                }
            }
        }
    }
}
