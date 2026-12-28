package top.wcpe.beacon.agent.core.proxy

interface ProxyLinkDirectory {
    fun installLink(
        alias: String,
        address: String,
    ): Boolean = false

    fun ownsLink(alias: String): Boolean = false

    fun removeLink(alias: String) = Unit
}

data class ProxyLinkSnapshot(
    val links: Map<String, String>,
    val warming: Set<String>,
    val leaseMs: Long,
)

class ProxyLinkCoordinator(
    private val directory: ProxyLinkDirectory,
    private val now: () -> Long = { System.nanoTime() / 1_000_000L },
) {
    private data class Entry(val address: String, val until: Long)

    private val owned = mutableMapOf<String, Entry>()
    private var closed = false

    @Synchronized
    fun current(): Map<String, String> {
        expire()
        return owned.filterKeys(directory::ownsLink).mapValues { it.value.address }
    }

    @Synchronized
    fun expire() {
        val time = now()
        owned.filterValues { it.until <= time }.keys.forEach(::remove)
    }

    private fun remove(alias: String) {
        directory.removeLink(alias)
        owned.remove(alias)
    }

    @Synchronized
    fun exclude(ordinary: Set<String>) {
        owned.keys.filter { it in ordinary }.forEach(::remove)
    }

    @Synchronized
    fun apply(
        snapshot: ProxyLinkSnapshot,
        ordinary: Set<String>,
    ) {
        if (closed) return
        expire()
        val until = now() + snapshot.leaseMs.coerceIn(0L, 30000L)
        for ((alias, entry) in owned.toMap()) {
            if (alias in ordinary || !directory.ownsLink(alias) || changed(alias, entry, snapshot)) {
                remove(alias)
            }
        }
        for ((alias, address) in snapshot.links) {
            if (alias in ordinary || until <= now()) continue
            if (owned.containsKey(alias) || directory.installLink(alias, address)) {
                owned[alias] = Entry(address, until)
            }
        }
    }

    private fun changed(
        alias: String,
        entry: Entry,
        snapshot: ProxyLinkSnapshot,
    ): Boolean = alias !in snapshot.warming && entry.address != snapshot.links[alias]

    @Synchronized
    fun close() {
        closed = true
        owned.keys.toList().forEach(::remove)
    }
}
