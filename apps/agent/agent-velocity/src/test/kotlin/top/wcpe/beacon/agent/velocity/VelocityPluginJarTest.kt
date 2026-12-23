package top.wcpe.beacon.agent.velocity

import com.velocitypowered.api.plugin.Plugin
import java.io.File
import java.net.URLClassLoader
import java.util.jar.JarFile
import kotlin.test.Test
import kotlin.test.assertContains
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull

/** 直接检查 TabooLib 重定位后的成品，而不是只检查编译目录。 */
class VelocityPluginJarTest {
    @Test
    fun `入口注解与描述符一致，原 API 和 kit 唯一且不混入平台类`() {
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
            val desc = z.getInputStream(z.getJarEntry("velocity-plugin.json")).bufferedReader().use { it.readText() }
            val values = mapOf("id" to annotation.id, "main" to main, "name" to annotation.name, "version" to annotation.version)
            values.forEach { (key, value) -> assertContains(desc, Regex("\"$key\"\\s*:\\s*\"${Regex.escape(value)}\"")) }
            val template = z.getInputStream(z.getJarEntry("config.yml")).bufferedReader().use { it.readText() }
            assertContains(template, "<NAMESPACE_ACCESS_TOKEN>")
            assertContains(template, "<CONTROL_PLANE_URL>")
            val classes = z.entries().asSequence().map { it.name }.toList()
            val shared = listOf("api/BeaconAgentProvider", "api/BeaconAgent", "kit/BeaconAccess", "kit/BeaconSubscription")
            shared.forEach { path -> assertEquals(1, classes.count { it == "top/wcpe/beacon/agent/$path.class" }) }
            val excluded = listOf("com/velocitypowered/", "net/md_5/", "top/wcpe/beacon/agent/bungee/", "kotlin/")
            assertFalse(classes.any { name -> excluded.any(name::startsWith) })
            val env = z.getInputStream(z.getJarEntry("META-INF/taboolib/env.properties")).bufferedReader().use { it.readText() }
            assertContains(env, "enable-isolated-classloader=false")
        }
    }
}
