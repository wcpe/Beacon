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

dependencies {
    // 与 Basic 配置模块共用它加载的 YAML 解析器，避免代理 API 的类路径差异。
    compileOnly("org.yaml:snakeyaml:2.6")
    testImplementation("org.yaml:snakeyaml:2.6")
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
