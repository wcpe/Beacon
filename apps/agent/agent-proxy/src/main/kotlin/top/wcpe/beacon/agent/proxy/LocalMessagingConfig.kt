package top.wcpe.beacon.agent.proxy

import org.yaml.snakeyaml.LoaderOptions
import org.yaml.snakeyaml.Yaml
import org.yaml.snakeyaml.constructor.SafeConstructor
import org.yaml.snakeyaml.nodes.MappingNode
import org.yaml.snakeyaml.nodes.Node
import org.yaml.snakeyaml.nodes.ScalarNode
import org.yaml.snakeyaml.nodes.Tag
import java.io.File
import java.nio.file.Files

/** 重载时独立读取本地开关，不修改启动配置或身份。调用方应在异步线程执行，读取失败时保留正在运行的状态。 */
internal object LocalMessagingConfig {
    fun readEnabled(dataFolder: File): Boolean =
        try {
            Files.newBufferedReader(dataFolder.resolve("config.yml").toPath()).use { reader ->
                // 只读语法树，保留 null、原始标量和重复键，避免将写入一半的空文件当成关闭指令。
                val root = requireNotNull(Yaml(SafeConstructor(LoaderOptions())).compose(reader))
                enabled(root)
            }
        } catch (_: Exception) {
            // YAML 异常会携带原始配置行，不能把异常链传给日志或命令行。
            throw IllegalArgumentException("无法读取 config.yml，请检查 YAML 格式和 messaging.enabled 布尔值")
        }

    private fun enabled(root: Node): Boolean {
        val value = root.field("messaging")?.field("enabled") ?: return false
        require(value is ScalarNode && (value.tag == Tag.BOOL || value.tag == Tag.STR))
        return value.value.lowercase().toBooleanStrict()
    }

    private fun Node.field(name: String): Node? {
        require(this is MappingNode && tag == Tag.MAP)
        val seen = mutableSetOf<String>()
        var result: Node? = null
        for (entry in value) {
            val key = entry.keyNode
            require(key is ScalarNode && key.tag == Tag.STR && seen.add(key.value))
            if (key.value == name) result = entry.valueNode
        }
        return result
    }
}
