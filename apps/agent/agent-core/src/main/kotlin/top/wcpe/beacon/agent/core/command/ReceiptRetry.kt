package top.wcpe.beacon.agent.core.command

import java.util.concurrent.ThreadLocalRandom

internal class ReceiptRetry<Key>(
    private val schedule: (Long, () -> Unit) -> Unit,
    private val now: () -> Long = System::currentTimeMillis,
) {
    private val pending = mutableSetOf<Key>()
    private var closed = false

    fun submit(
        id: Key,
        deadline: Long,
        send: () -> Int?,
        finish: (Boolean) -> Unit,
    ) {
        synchronized(this) {
            if (closed || id in pending) return
            if (pending.size >= 128) return finish(false)
            pending.add(id)
        }
        val until = minOf(deadline, now() + 30000L)

        fun done(ok: Boolean) {
            if (synchronized(this) { pending.remove(id) }) finish(ok)
        }

        fun attempt(index: Int) {
            if (synchronized(this) { closed || id !in pending }) return
            if (now() >= until) return done(false)
            val code = runCatching(send).getOrElse { return done(false) }
            if (code == 200) return done(true)
            if (index >= 6 || (code != null && code !in setOf(408, 429, 500, 502, 503, 504))) return done(false)
            val base = 300L shl index
            val delay = base + ThreadLocalRandom.current().nextLong(base / 2)
            if (now() + delay >= until) return done(false)
            runCatching { schedule(delay) { attempt(index + 1) } }.onFailure { done(false) }
        }
        attempt(0)
    }

    @Synchronized
    fun close() {
        closed = true
        pending.clear()
    }
}
