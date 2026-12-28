package top.wcpe.beacon.agent.core.lifecycle

import top.wcpe.beacon.agent.core.settings.CredentialSource
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.HttpResponse
import top.wcpe.beacon.agent.core.transport.HttpTransport
import top.wcpe.beacon.agent.core.transport.JsonCodec
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class RegistrationPreflightTest {
    @Test
    fun `pending 预检只发送 GET 并给出审批下一步`() {
        val transport = ScriptedTransport(HttpResponse(200, "pending"))
        val lines = runPreflight(transport)

        assertEquals(1, transport.requests.size)
        assertEquals("GET", transport.requests.single().method)
        assertTrue(transport.requests.single().url.contains("/beacon/v2/agent/registration"))
        assertFalse(transport.requests.single().url.contains("secret-token"))
        assertTrue(lines.any { it.contains("pending") && it.contains("等待管理员确认") })
        assertTrue(lines.any { it.contains("无需反复 join 或重启") })
        assertTrue(lines.none { it.contains("secret-token") })
    }

    @Test
    fun `401 预检不回显令牌`() {
        val transport = ScriptedTransport(HttpResponse(401, "unauthorized"))
        val lines = runPreflight(transport)

        assertTrue(lines.any { it.contains("401") })
        assertTrue(lines.none { it.contains("secret-token") })
    }

    @Test
    fun `不可达或无身份时不发起注册请求`() {
        val unreachable =
            RegistrationPreflightConfig(
                endpoint = "http://control.example",
                token = "secret-token",
                identityId = "identity-1",
                credentialSource = CredentialSource.CONFIG_FILE,
                requestTimeoutMs = 500,
            )
        val transport = ScriptedTransport(null, throws = true)
        val unreachableLines = runRegistrationPreflight(unreachable, transport, Codec())

        assertTrue(unreachableLines.any { it.contains("控制面不可达") })
        assertTrue(transport.requests.isNotEmpty())

        val noIdentity = unreachable.copy(identityId = null)
        val noIdentityTransport = ScriptedTransport(HttpResponse(200, "active"))
        val noIdentityLines = runRegistrationPreflight(noIdentity, noIdentityTransport, Codec())

        assertTrue(noIdentityLines.any { it.contains("尚无已保存 identityId") })
        assertTrue(noIdentityTransport.requests.isEmpty())
    }

    @Test
    fun `占位符配置不触网且结果说明仍是只读`() {
        val config =
            RegistrationPreflightConfig(
                endpoint = "<CONTROL_PLANE_URL>",
                token = "<NAMESPACE_ACCESS_TOKEN>",
                identityId = "identity-1",
                credentialSource = CredentialSource.CONFIG_FILE,
                requestTimeoutMs = 500,
            )
        val transport = ScriptedTransport(HttpResponse(200, "active"))
        val lines = runRegistrationPreflight(config, transport, Codec())

        assertTrue(transport.requests.isEmpty())
        assertTrue(lines.any { it.contains("未执行") })
        assertTrue(lines.last().contains("只读"))
    }

    private fun runPreflight(transport: ScriptedTransport): List<String> {
        val config =
            RegistrationPreflightConfig(
                endpoint = "http://control.example",
                token = "secret-token",
                identityId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
                credentialSource = CredentialSource.PERSISTED_CREDENTIALS,
                requestTimeoutMs = 500,
            )
        return runRegistrationPreflight(config, transport, Codec())
    }

    private class ScriptedTransport(
        private val response: HttpResponse?,
        private val throws: Boolean = false,
    ) : HttpTransport {
        val requests = mutableListOf<HttpRequest>()

        override fun execute(request: HttpRequest): HttpResponse {
            requests += request
            if (throws) error("transport failed")
            return response ?: error("missing response")
        }
    }

    private class Codec : JsonCodec {
        override fun encode(value: Any?): String = "{}"

        override fun decode(json: String): Any? = mapOf("status" to json, "namespace" to "prod", "serverId" to "lobby-1")
    }
}
