// agent-bukkit：以 TabooLib 形式运行在 Bukkit 子服的数据面插件，产出 BeaconAgent.jar。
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

tasks.test { useJUnitPlatform() }

dependencies {
    testImplementation(kotlin("test"))
    testImplementation(project(":agent-core"))
    testImplementation("org.spigotmc:spigot-api:1.16.5-R0.1-SNAPSHOT") { isTransitive = false }

    compileOnly(project(":agent-core"))
    compileOnly(project(":agent-adapters"))
    compileOnly(project(":agent-api"))
    compileOnly(project(":agent-kit"))
    compileOnly(kotlin("stdlib"))
    // Bukkit 平台 API（org.bukkit.*）：本模块此前靠 `Class.forName("org.bukkit.Bukkit")` 反射调用
    // 在线人数 / 端口 / 最大人数 / 广播 / 存档 / 关服，纯粹因为编译期看不到 API。
    // 反射在 JPMS 下易被封装拦截、且拼错方法名只有运行期才炸；改为 compileOnly 硬链，
    // 方法签名由编译器校验。选 1.16.5：本模块编译目标是 JVM 8，更高的 API 会因 JVM 版本要求被 Gradle 拒绝。
    compileOnly("org.spigotmc:spigot-api:1.16.5-R0.1-SNAPSHOT")
}
