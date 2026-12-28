package top.wcpe.beacon.agent.core.proxy

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ProxyLinkCoordinatorTest {
    @Test
    fun retainsOwnedLinksOnlyUntilLeaseAndProtectsLocalEntries() {
        val platform = mutableMapOf("local" to "manual")
        val managed = mutableMapOf<String, String>()
        val directory =
            object : ProxyLinkDirectory {
                override fun installLink(
                    alias: String,
                    address: String,
                ): Boolean {
                    if (platform.putIfAbsent(alias, address) != null) return false
                    managed[alias] = address
                    return true
                }

                override fun ownsLink(alias: String): Boolean = managed[alias] != null && managed[alias] == platform[alias]

                override fun removeLink(alias: String) {
                    if (ownsLink(alias)) platform.remove(alias)
                    managed.remove(alias)
                }
            }
        var now = 0L
        val sync = ProxyLinkCoordinator(directory) { now }
        val target = mapOf("link" to "host:1", "local" to "host:2")
        val first = ProxyLinkSnapshot(target, emptySet(), 1000)
        sync.apply(first, emptySet())
        assertEquals(mapOf("link" to "host:1"), sync.current())
        assertEquals("manual", platform["local"])
        platform.remove("link")
        sync.apply(first, emptySet())
        assertEquals("host:1", platform["link"])
        sync.apply(first.copy(links = mapOf("link" to "host:3")), emptySet())
        assertEquals("host:3", platform["link"])
        now = 500L
        sync.apply(ProxyLinkSnapshot(emptyMap(), setOf("link"), 1000), emptySet())
        assertEquals("host:3", platform["link"])
        now = 1000L
        sync.expire()
        assertTrue("link" !in platform)
        sync.apply(first, setOf("link"))
        assertTrue("link" !in platform)
        sync.apply(first, emptySet())
        platform["link"] = "replaced"
        sync.apply(ProxyLinkSnapshot(emptyMap(), emptySet(), 1000), emptySet())
        assertEquals("replaced", platform["link"])
        assertTrue(sync.current().isEmpty())
    }
}
