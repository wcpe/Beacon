package top.wcpe.beacon.agent.core.messaging

import top.wcpe.beacon.agent.core.identity.AgentIdentity
import java.io.File
import java.nio.file.Files
import java.util.Base64
import java.util.Properties
import javax.crypto.spec.SecretKeySpec

/** 本机许可列表，必须显式限定当前身份、消息类型和每一条对端连接。无需读取 Beacon 的接入凭据。 */
internal class PluginMessagePolicy(
    val namespace: String,
    val self: String,
    val proxy: Boolean,
    val types: Set<String>,
    val keys: Map<String, SecretKeySpec>,
) {
    val hub: String? = if (proxy) null else keys.keys.single()

    companion object {
        private val NAME = Regex("[A-Za-z0-9_.-]{1,128}")
        private val KEY_NAME = Regex("BEACON_PM_[A-Z0-9_]{1,128}")
        private val TYPE = Regex("[A-Za-z0-9_.:-]{1,128}")
        private const val MIN_KEY_BYTES = 32

        fun load(
            folder: File,
            identity: AgentIdentity,
            env: (String) -> String? = System::getenv,
        ): PluginMessagePolicy? {
            val file = folder.resolve("plugin-message.properties")
            val props = Properties()
            if (file.isFile) Files.newBufferedReader(file.toPath()).use { props.load(it) }
            if (props.getProperty("enabled") != "true") return null
            require(identity.isValid() && identity.role in setOf("bukkit", "bungee"))
            require(identity.namespace == props.getProperty("namespace") && NAME.matches(identity.namespace))
            require(identity.serverId == props.getProperty("server-id") && NAME.matches(identity.serverId))
            val types = props.getProperty("types").orEmpty().split(',').map { it.trim() }.toSet()
            require(types.all { TYPE.matches(it) })
            val keys =
                props.stringPropertyNames().filter { it.startsWith("peer.") }.associate { property ->
                    val peer = property.removePrefix("peer.")
                    require(NAME.matches(peer) && peer != identity.serverId)
                    val name = props.getProperty(property)
                    require(KEY_NAME.matches(name))
                    val raw = Base64.getDecoder().decode(requireNotNull(env(name)))
                    require(raw.size >= MIN_KEY_BYTES)
                    peer to SecretKeySpec(raw, "HmacSHA256")
                }
            require(keys.isNotEmpty() && keys.values.toSet().size == keys.size)
            return PluginMessagePolicy(identity.namespace, identity.serverId, identity.role == "bungee", types, keys)
        }
    }
}
