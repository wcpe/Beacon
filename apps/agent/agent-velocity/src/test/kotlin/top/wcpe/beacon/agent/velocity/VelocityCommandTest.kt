package top.wcpe.beacon.agent.velocity

import org.junit.jupiter.api.io.TempDir
import top.wcpe.beacon.agent.adapters.KotlinxJsonCodec
import top.wcpe.beacon.agent.core.identity.AgentCredentials
import top.wcpe.beacon.agent.core.identity.AgentCredentialsStore
import top.wcpe.beacon.agent.core.identity.JoinDecision
import java.nio.file.Path
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class VelocityCommandTest {
    @Test
    fun `未激活时可查看帮助和接入，已绑定后不改写接入信息`(
        @TempDir directory: Path,
    ) {
        val store = AgentCredentialsStore(directory, KotlinxJsonCodec())
        var calls = 0
        val command = VelocityCommand(store) { calls++ }
        assertTrue(command.handle(listOf("help")).any { it.contains("servers") })
        assertTrue(command.handle(listOf("status")).any { it.contains("等待审批") })
        assertEquals(listOf(JoinDecision.USAGE), command.handle(listOf("join")))
        assertEquals(listOf(JoinDecision.invalidEndpointMessage()), command.handle(listOf("join", "bad", "sample")))
        assertNull(store.load())
        val reply = command.handle(listOf("join", "http://localhost", "sample"))
        assertFalse(reply.any { it.contains("sample") })
        assertEquals("http://localhost", store.load()?.endpoint)
        store.setBinding(AgentCredentials.BoundIdentity("local", "proxy", "bungee", "localhost", null))
        val rejected = command.handle(listOf("join", "http://other", "unused"))
        assertEquals(listOf(JoinDecision.alreadyBoundMessage("local", "proxy")), rejected)
        assertEquals("http://localhost", store.load()?.endpoint)
        assertEquals(1, calls)
    }
}
