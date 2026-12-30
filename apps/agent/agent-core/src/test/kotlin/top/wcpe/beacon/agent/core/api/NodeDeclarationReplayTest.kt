package top.wcpe.beacon.agent.core.api

import top.wcpe.beacon.agent.api.DeclarationApplied
import top.wcpe.beacon.agent.api.DeclarationOutcome
import top.wcpe.beacon.agent.api.NodeDeclaration
import top.wcpe.beacon.agent.api.SelfDeclaration
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** 重注册后只补当前身份仍缺失的字段，覆盖业务更新、清空和延迟补报的交错。 */
class NodeDeclarationReplayTest {
    private val holder = NodeDeclarationHolder()
    private val sent = mutableListOf<NodeDeclaration>()
    private val target =
        SelfDeclaration { patch ->
            sent.add(patch)
            DeclarationOutcome.applied(DeclarationApplied(patch.capacity().orElse(null), patch.labels()))
        }
    private val queued = mutableListOf<() -> Unit>()
    private val labels = mapOf("mode" to "host", "stage" to "ready")

    @Test
    fun `主动声明后每次重注册都补报最后生效的容量与标签`() {
        holder.set(target)
        holder.declare(NodeDeclaration.of(20, labels))
        holder.declare(NodeDeclaration.ofCapacity(0))
        repeat(2) {
            sent.clear()
            holder.set(target)
            val replay = sent.single()
            assertEquals(0, replay.capacity().get())
            assertEquals(labels, replay.labels())
        }
        holder.declare(NodeDeclaration.ofLabels(mapOf("mode" to "local")))
        holder.set(target)
        assertEquals(mapOf("mode" to "local"), sent.last().labels())
        holder.declare(NodeDeclaration.ofLabels(emptyMap()))
        holder.set(target)
        assertTrue(sent.last().hasLabels())
        assertTrue(sent.last().labels().isEmpty())
        assertEquals(0, sent.last().capacity().get())
    }

    @Test
    fun `从未声明过的字段不能覆盖注册默认值`() {
        holder.set(target)
        holder.declare(NodeDeclaration.ofLabels(labels))
        holder.set(target)
        assertEquals(2, sent.size)
        assertFalse(sent.last().capacity().isPresent)
        holder.reset()
        holder.declare(NodeDeclaration.ofCapacity(10))
        holder.set(target)
        assertFalse(sent.last().hasLabels())
    }

    @Test
    fun `通道中断保留待报字段且拒绝结果不会污染有效声明`() {
        var outcome = DeclarationOutcome.unavailable()
        val channel = SelfDeclaration { outcome }
        holder.set(target)
        holder.declare(NodeDeclaration.of(30, labels))
        holder.set(channel)
        holder.declare(NodeDeclaration.ofLabels(emptyMap()))
        holder.set(target)
        assertTrue(sent.last().hasLabels())
        assertTrue(sent.last().labels().isEmpty())
        assertEquals(30, sent.last().capacity().get())

        outcome = DeclarationOutcome.rejected("不接受该值")
        holder.set(channel)
        holder.declare(NodeDeclaration.ofCapacity(-1))
        holder.set(target)
        assertEquals(30, sent.last().capacity().get())
    }

    @Test
    fun `前一轮排队的补报失效且本轮业务更新先到时仅补其他字段`() {
        holder.set(target)
        holder.declare(NodeDeclaration.of(20, labels))
        holder.set(target, dispatch = { queued.add(it) })
        holder.set(target, dispatch = { queued.add(it) })
        sent.clear()
        holder.declare(NodeDeclaration.ofLabels(emptyMap()))
        queued.forEach { it() }
        assertEquals(2, sent.size)
        assertTrue(sent.first().hasLabels())
        assertTrue(sent.first().labels().isEmpty())
        assertEquals(20, sent.last().capacity().get())
        assertFalse(sent.last().hasLabels())
    }

    @Test
    fun `重注册发生在首次声明发送中时也要恢复声明`() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        holder.set(
            SelfDeclaration { patch ->
                started.countDown()
                release.await(5, TimeUnit.SECONDS)
                target.declare(patch)
            },
        )
        val sending = thread { holder.declare(NodeDeclaration.ofLabels(labels)) }
        try {
            assertTrue(started.await(3, TimeUnit.SECONDS))
            holder.set(target, dispatch = { queued.add(it) })
            assertTrue(sending.isAlive)
        } finally {
            release.countDown()
            sending.join(3000)
        }
        queued.single().invoke()
        assertEquals(2, sent.size)
        assertEquals(labels, sent.last().labels())
    }

    @Test
    fun `新注册的业务声明先到则跳过完全过时的补报`() {
        holder.set(target)
        holder.declare(NodeDeclaration.of(10, labels))
        holder.set(target, dispatch = { queued.add(it) })
        holder.declare(NodeDeclaration.of(0, emptyMap()))
        queued.single().invoke()
        assertEquals(2, sent.size)
        assertEquals(0, sent.last().capacity().get())
        assertTrue(sent.last().labels().isEmpty())
    }

    @Test
    fun `停机不会等待在途补报且下次启动不会复用旧声明`() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        holder.set(target)
        holder.declare(NodeDeclaration.ofLabels(labels))
        val slow =
            SelfDeclaration { patch ->
                started.countDown()
                release.await(5, TimeUnit.SECONDS)
                target.declare(patch)
            }
        holder.set(slow, dispatch = { queued.add(it) })
        val job = thread { queued.single().invoke() }
        try {
            assertTrue(started.await(3, TimeUnit.SECONDS))
            holder.reset()
            assertTrue(job.isAlive)
        } finally {
            release.countDown()
            job.join(3000)
        }
        sent.clear()
        holder.set(target)
        assertTrue(sent.isEmpty())
    }

    @Test
    fun `跨空间或换绑服务器都清除历史并取消上一轮补报`() {
        val identity = AgentIdentity("alpha", "one", "bukkit", "", "", "", 0, 1, emptyMap())
        holder.set(target, identity)
        holder.declare(NodeDeclaration.ofLabels(labels))
        holder.set(target, identity.copy(), dispatch = { queued.add(it) })
        identity.bind("beta", "one")
        holder.set(target, identity)
        queued.single().invoke()
        assertEquals(1, sent.size)
        holder.declare(NodeDeclaration.ofCapacity(10))
        identity.bind("beta", "two")
        holder.set(target, identity)
        assertEquals(2, sent.size)
    }
}
