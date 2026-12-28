package top.wcpe.beacon.agent.core.client

import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.proxy.ProxyLinkSnapshot
import top.wcpe.beacon.agent.core.transport.HttpRequest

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
    if (response.statusCode in listOf(401, 403, 404, 405)) return ProxyLinkSnapshot(emptyMap(), emptySet(), 0L)
    if (response.statusCode != 200) return null
    val obj = JsonTree.asObject(codec.decode(response.body))
    if (JsonTree.intOr(obj, "version", 0) != 1 || obj["links"] !is List<*> || obj["warming"] !is List<*>) return null
    val lease = JsonTree.longOr(obj, "leaseMs", 0L)
    if (lease !in 1L..30000L) return null
    val links = mutableMapOf<String, String>()
    for (raw in JsonTree.asList(obj["links"])) {
        val item = JsonTree.asObject(raw)
        val alias = JsonTree.strOr(item, "alias", "")
        val address = JsonTree.strOr(item, "address", "")
        if (alias.isBlank() || address.isBlank() || links.put(alias, address) != null) return null
    }
    return ProxyLinkSnapshot(links, JsonTree.asList(obj["warming"]).mapNotNull { it as? String }.toSet(), lease)
}
