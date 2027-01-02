import io.izzel.taboolib.gradle.Basic
import io.izzel.taboolib.gradle.BungeeCord
import io.izzel.taboolib.gradle.PackagingMode
import io.izzel.taboolib.gradle.ProjectRole

// agent-bungee：以 TabooLib 形式运行在 BungeeCord 代理的数据面插件，产出 BeaconAgentProxy.jar。
// 装配 OkHttpTransport + KotlinxJsonCodec + 平台适配器，驱动 AgentLifecycle 接入控制面。
plugins {
    kotlin("jvm")
    id("top.wcpe.taboolib")
}

// 先让依赖模块完成评估（应用各自的 kotlin 插件），再进入本壳的 afterEvaluate；
// 否则 TabooLib 在 afterEvaluate 中解析 project 依赖会触发依赖模块的 kotlin 插件
// 在评估锁定期 apply，抛 projectsEvaluated 的 IllegalMutationException。
evaluationDependsOn(":agent-core")
evaluationDependsOn(":agent-adapters")
evaluationDependsOn(":agent-api")
evaluationDependsOn(":agent-kit")

// 将同一份运行时编进独立平台壳，不把另一平台的插件入口或 API 带入成品。
val proxySources = rootProject.file("agent-proxy/src/main/kotlin")
kotlin.sourceSets.main { kotlin.srcDir(proxySources) }
// detekt 的默认目录不包含额外 Kotlin 源集。
tasks.withType<io.gitlab.arturbosch.detekt.Detekt>().configureEach { source(proxySources) }

// 打进插件 jar 的仅本工程模块（agent 自有 core/adapters/api）；第三方库不打包，运行期由主类 @RuntimeDependencies 下载。
// 单独一条配置，便于在 jar 任务里精确 from(...)；显式排除 kotlin stdlib（TabooLib 运行期自带并重定位）。
val shadowed: Configuration by configurations.creating {
    exclude(group = "org.jetbrains.kotlin", module = "kotlin-stdlib")
    exclude(group = "org.jetbrains.kotlin", module = "kotlin-stdlib-jdk8")
    exclude(group = "org.jetbrains.kotlin", module = "kotlin-stdlib-jdk7")
    exclude(group = "org.jetbrains.kotlin", module = "kotlin-stdlib-common")
}

dependencies {
    // 与 Basic 配置模块共用它加载的 YAML 解析器，避免代理 API 的类路径差异。
    compileOnly("org.yaml:snakeyaml:2.6")
    testImplementation("org.yaml:snakeyaml:2.6")
    // 本工程模块：核心 + 适配器 + 对外 API + 便捷接入 kit，全部打进 jar（agent 自有代码）。
    // kit 必须随 api 一并打包，否则下游 compileOnly kit 运行期 NoClassDefFound。
    shadowed(project(":agent-core"))
    shadowed(project(":agent-adapters"))
    shadowed(project(":agent-api"))
    shadowed(project(":agent-kit"))

    // 编译期可见（不重复进 jar，由 shadowed 负责打包）。
    // 第三方 okhttp/kotlinx 不打包——改由插件主类 @RuntimeDependencies 运行期动态下载（参考 CoreLib）。
    compileOnly(project(":agent-core"))
    compileOnly(project(":agent-adapters"))
    compileOnly(project(":agent-api"))
    compileOnly(project(":agent-kit"))
    compileOnly(kotlin("stdlib"))
    // BungeeCord 平台 API（net.md_5.bungee.*）：TabooLib install(BungeeCord) 未把它加到编译类路径，显式 compileOnly 引入；
    // 仅编译期可见，运行期由 BungeeCord 代理本身提供（@jar 只取主 jar、不拉传递依赖）。
    compileOnly("net.md-5:bungeecord-api:1.21-R0.4@jar")

    // 测试：决策层（ReconnectDispatch）只需 BungeeCord 的事件枚举 + agent-core 的选路结果类型；
    // 事件胶水层（BungeeReconnectListener）还要构造真实的 ServerKickEvent / ServerConnectEvent，
    // 其构造器签名带 BaseComponent[]，故额外需要 bungeecord-chat；手写 ProxiedPlayer 替身要覆写
    // showDialog(Dialog)，再加 bungeecord-dialog。两者缺一编译即失败——api jar 的 @jar 写法不拉传递依赖。
    // 平台实例（ProxiedPlayer / Server / ServerInfo）由手写测试替身提供，不引入 mock 框架。
    testImplementation(kotlin("test"))
    testImplementation(project(":agent-core"))
    testImplementation("net.md-5:bungeecord-api:1.21-R0.4@jar")
    testImplementation("net.md-5:bungeecord-chat:1.21-R0.4@jar")
    testImplementation("net.md-5:bungeecord-dialog:1.21-R0.4@jar")
}

tasks.test {
    useJUnitPlatform()
}

taboolib {
    // 插件元信息：展示名（最终 jar 名为 BeaconAgentProxy）。
    description {
        name = "BeaconAgentProxy"
        contributors {
            name("Beacon")
        }
    }
    // 锁定 TabooLib 版本（与 bukkit 壳统一，消除两端版本漂移）。
    role = ProjectRole.PLUGIN
    frameworkVersion(providers.gradleProperty("taboolibVersion"))
    coroutinesVersion(providers.gradleProperty("taboolibCoroutines"))
    packaging(PackagingMode.SHARED, PackagingMode.EMBEDDED)
    artifacts {
        shared { classifier = "shared" }
        embedded { classifier = "embedded" }
    }
    env {
        // BungeeCord 平台 + 基础配置模块（读取 config.yml），枚举风格与 CoreLib / bukkit 壳一致。
        install(Basic)
        install(BungeeCord)
    }
    // 第三方库本身不打包（@RuntimeDependencies 运行期下载），但仍打包期 relocate：把 agent 自身字节码里
    // 对 okhttp3/okio/kotlinx.serialization 的引用重写到 top.wcpe.beacon.agent.lib.* —— 与运行期下载时的
    // relocate 目标一致，运行期下载的库即落到同一隔离命名空间，彼此及与 agent 互相可见。
    relocate("org.yaml.snakeyaml", "org.yaml.snakeyaml_2_6")
    relocate("okhttp3", "${project.group}.lib.okhttp3")
    relocate("okio", "${project.group}.lib.okio")
    relocate("kotlinx.serialization", "${project.group}.lib.kotlinx.serialization")
}

// 产出 jar 基础名固定为 BeaconAgentProxy，并把 shadowed 配置内的库与模块打进 jar，
// 供其后的 taboolibMainTask 做 relocate（taboolibMainTask 依赖 jar 输出原地重写）。
tasks.jar {
    archiveBaseName.set("BeaconAgentProxy")
    // 显式依赖 shadowed 配置（含 agent-api/core/adapters 的 jar 产出），避免隐式依赖告警。
    dependsOn(shadowed)
    from(shadowed.map { if (it.isDirectory) it else zipTree(it) })
    duplicatesStrategy = DuplicatesStrategy.EXCLUDE
    exclude("META-INF/*.SF", "META-INF/*.DSA", "META-INF/*.RSA", "module-info.class")
}
