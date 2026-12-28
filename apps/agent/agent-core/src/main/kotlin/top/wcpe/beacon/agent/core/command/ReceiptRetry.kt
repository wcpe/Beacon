package top.wcpe.beacon.agent.core.command

import java.util.concurrent.ThreadLocalRandom

internal class ReceiptRetry<Key>(
    private val schedule: (Long, () -> Unit) -> Unit,
    private val now: () -> Long = System::currentTimeMillis,
) {
    private data class Request<Key>(
        val id: Key,
        val until: Long,
        val send: () -> Int?,
        val finish: (Boolean) -> Unit,
    )

    private val pending = mutableSetOf<Key>()
    private var closed = false

    fun submit(
        id: Key,
        deadline: Long,
        send: () -> Int?,
        finish: (Boolean) -> Unit,
    ) {
        val accepted =
            synchronized(this) {
                when {
                    closed || id in pending -> false
                    pending.size >= 128 -> {
                        finish(false)
                        false
                    }
                    else -> {
                        pending.add(id)
                        true
                    }
                }
            }
        if (!accepted) return
        attempt(Request(id, minOf(deadline, now() + 30000L), send, finish), 0)
    }

    private fun complete(
        request: Request<Key>,
        ok: Boolean,
    ) {
        if (synchronized(this) { pending.remove(request.id) }) request.finish(ok)
    }

    private fun attempt(
        request: Request<Key>,
        index: Int,
    ) {
        val active = synchronized(this) { !closed && request.id in pending }
        if (!active) return
        if (now() >= request.until) {
            complete(request, false)
        } else {
            val result = runCatching(request.send)
            when {
                result.isFailure -> complete(request, false)
                result.getOrNull() == 200 -> complete(request, true)
                !canRetry(index, result.getOrNull()) -> complete(request, false)
                else -> scheduleNext(request, index)
            }
        }
    }

    private fun canRetry(
        index: Int,
        code: Int?,
    ): Boolean = index < 6 && (code == null || code in setOf(408, 429, 500, 502, 503, 504))

    private fun scheduleNext(
        request: Request<Key>,
        index: Int,
    ) {
        val base = 300L shl index
        val delay = base + ThreadLocalRandom.current().nextLong(base / 2)
        if (now() + delay >= request.until) {
            complete(request, false)
        } else {
            runCatching { schedule(delay) { attempt(request, index + 1) } }.onFailure { complete(request, false) }
        }
    }

    @Synchronized
    fun close() {
        closed = true
        pending.clear()
    }
}
