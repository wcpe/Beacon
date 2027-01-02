package top.wcpe.beacon.agent;

import taboolib.common.env.RuntimeDependencies;
import taboolib.common.env.RuntimeDependency;

/**
 * 三个平台共用的 TabooLib 依赖声明。带库包由 test 命中包内类，精简包才下载。
 * 源前缀 !kotlin. 保持原样，目标 kotlin. 由 TabooLib 按制品模式映射，和调用方使用同一标准库。
 */
@RuntimeDependencies({
    @RuntimeDependency(
        value = "!com.squareup.okio:okio-jvm:3.6.0",
        test = "!top.wcpe.beacon.agent.lib.okio.Buffer",
        relocate = {"!okio.", "okio.", "!kotlin.", "kotlin."},
        transitive = false
    ),
    @RuntimeDependency(
        value = "!com.squareup.okhttp3:okhttp:4.12.1",
        test = "!top.wcpe.beacon.agent.lib.okhttp3.OkHttpClient",
        relocate = {"!okhttp3.", "okhttp3.", "!okio.", "okio.", "!kotlin.", "kotlin."},
        transitive = false
    ),
    @RuntimeDependency(
        value = "!org.jetbrains.kotlinx:kotlinx-serialization-core-jvm:1.6.3",
        test = "!top.wcpe.beacon.agent.lib.kotlinx.serialization.KSerializer",
        relocate = {"!kotlinx.serialization.", "kotlinx.serialization.", "!kotlin.", "kotlin."},
        transitive = false
    ),
    @RuntimeDependency(
        value = "!org.jetbrains.kotlinx:kotlinx-serialization-json-jvm:1.6.3",
        test = "!top.wcpe.beacon.agent.lib.kotlinx.serialization.json.Json",
        relocate = {"!kotlinx.serialization.", "kotlinx.serialization.", "!kotlin.", "kotlin."},
        transitive = false
    )
})
final class AgentRuntimeLibraries {
    private AgentRuntimeLibraries() {}
}
