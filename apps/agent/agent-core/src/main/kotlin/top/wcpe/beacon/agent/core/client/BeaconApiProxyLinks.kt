package top.wcpe.beacon.agent.core.client

import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.proxy.ProxyLinkSnapshot
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.JsonCodec

fun BeaconApiClient.proxyLinks(
    identity: AgentIdentity,
    applied: Map<String, String>,
): ProxyLinkSnapshot? {
    val response =
        exec(
            HttpRequest(
                method = "POST",
                url = "$base/beacon/v2/agent/proxy-links/snapshot",
                headers = headers(withBody = true, identity = identity),
                body = codec.encode(mapOf("version" to 1, "applied" to applied)),
                readTimeoutMs = settings.requestTimeoutMs,
            ),
        ) ?: return null
    val snapshot =
        when {
            response.statusCode in listOf(401, 403, 404, 405) -> ProxyLinkSnapshot(emptyMap(), emptySet(), 0L)
            response.statusCode != 200 -> null
            else -> parseProxyLinkSnapshot(codec, response.body)
        }
    return snapshot
}

private fun parseProxyLinkSnapshot(
    codec: JsonCodec,
    body: String,
): ProxyLinkSnapshot? {
    val obj = JsonTree.asObject(codec.decode(body))
    var valid = JsonTree.intOr(obj, "version", 0) == 1 && obj["links"] is List<*> && obj["warming"] is List<*>
    val lease = JsonTree.longOr(obj, "leaseMs", 0L)
    val links = mutableMapOf<String, String>()
    if (valid) {
        for (raw in JsonTree.asList(obj["links"])) {
            val item = JsonTree.asObject(raw)
            val alias = JsonTree.strOr(item, "alias", "")
            val address = JsonTree.strOr(item, "address", "")
            if (alias.isBlank() || address.isBlank() || links.put(alias, address) != null) valid = false
        }
    }
    return if (valid && lease in 1L..30000L) {
        ProxyLinkSnapshot(links, JsonTree.asList(obj["warming"]).mapNotNull { it as? String }.toSet(), lease)
    } else {
        null
    }
}
