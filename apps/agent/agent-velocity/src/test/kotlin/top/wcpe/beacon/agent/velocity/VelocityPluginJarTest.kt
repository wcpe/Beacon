package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.plugin.Plugin
import ninja.leaping.configurate.gson.GsonConfigurationLoader
import ninja.leaping.configurate.yaml.YAMLConfigurationLoader
import java.io.File
import java.net.URLClassLoader
import java.util.Properties
import java.util.jar.JarFile
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull

/** 直接检查 TabooLib 重定位后的成品，而不是只检查编译目录。 */
class VelocityPluginJarTest {
    @Test
    fun `成品插件包含入口描述符资源，原 API 和 kit 唯一且不混入平台类`() {
        val jar = File(checkNotNull(System.getProperty("beacon.velocity.jar")))
        val main = "top.wcpe.beacon.agent.taboolib.platform.VelocityPlugin"
        val annotation =
            URLClassLoader(arrayOf(jar.toURI().toURL()), javaClass.classLoader).use {
                Class.forName(main, false, it).getAnnotation(Plugin::class.java)
            }
        assertNotNull(annotation)
        assertEquals("beaconagentproxy", annotation.id)
        assertEquals("BeaconAgentProxy", annotation.name)
        JarFile(jar).use { z ->
            // 通过 TabooLib 的配置运行时解析成结构化对象，验证成品契约，
            // 不把 JSON/YAML 当源码做文本或正则扫描。
            val descriptor =
                z.getInputStream(requireNotNull(z.getJarEntry("velocity-plugin.json"))).use {
                    GsonConfigurationLoader.builder().setSource { it.bufferedReader() }.build().load()
                }
            assertEquals(annotation.id, descriptor.getNode("id").getString())
            assertEquals(annotation.name, descriptor.getNode("name").getString())
            assertEquals(main, descriptor.getNode("main").getString())
            assertEquals(annotation.version, descriptor.getNode("version").getString())

            val config =
                z.getInputStream(requireNotNull(z.getJarEntry("config.yml"))).use {
                    YAMLConfigurationLoader.builder().setSource { it.bufferedReader() }.build().load()
                }
            assertEquals(
                listOf("<CONTROL_PLANE_URL>"),
                config.getNode("beacon", "endpoints").getChildrenList().map { it.getString() },
            )
            assertEquals("<NAMESPACE_ACCESS_TOKEN>", config.getNode("beacon", "bootstrap-token").getString())
            assertEquals(64, config.getNode("delivery", "reload-pool-size").getInt())

            val classes = z.entries().asSequence().map { it.name }.toList()
            val shared = listOf("api/BeaconAgentProvider", "api/BeaconAgent", "kit/BeaconAccess", "kit/BeaconSubscription")
            shared.forEach { path -> assertEquals(1, classes.count { it == "top/wcpe/beacon/agent/$path.class" }) }
            val excluded = listOf("com/velocitypowered/", "net/md_5/", "top/wcpe/beacon/agent/bungee/", "kotlin/")
            assertFalse(classes.any { name -> excluded.any(name::startsWith) })

            val env = Properties()
            z.getInputStream(requireNotNull(z.getJarEntry("META-INF/taboolib/env.properties"))).use(env::load)
            assertEquals("false", env.getProperty("enable-isolated-classloader"))
        }
    }
}
