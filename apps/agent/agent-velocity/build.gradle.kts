import io.izzel.taboolib.gradle.Basic
import io.izzel.taboolib.gradle.PackagingMode
import io.izzel.taboolib.gradle.ProjectRole
import io.izzel.taboolib.gradle.Velocity

plugins {
    kotlin("jvm")
    id("top.wcpe.taboolib")
}

val agentModules = listOf(":agent-core", ":agent-adapters", ":agent-api", ":agent-kit")
agentModules.forEach { evaluationDependsOn(it) }

repositories {
    maven("https://repo.wcpe.top/repository/maven-public/") {
        content { includeGroup("com.velocitypowered") }
    }
    maven("https://repo.papermc.io/repository/maven-public/") {
        content { includeGroup("com.velocitypowered") }
    }
}

// 与 BC 共享装配代码；两套平台类互不可见，既不捆绑代理 API，也不分发第二份 Kotlin。
val proxySources = rootProject.file("agent-proxy/src/main/kotlin")
kotlin.sourceSets.main { kotlin.srcDir(proxySources) }
// detekt 的默认目录不包含额外 Kotlin 源集。
tasks.withType<io.gitlab.arturbosch.detekt.Detekt>().configureEach { source(proxySources) }
val bundled by configurations.creating { isTransitive = false }

dependencies {
    // 与 Basic 配置模块共用它加载的 YAML 解析器，避免代理 API 的类路径差异。
    compileOnly("org.yaml:snakeyaml:2.6")
    testImplementation("org.yaml:snakeyaml:2.6")
    agentModules.forEach {
        bundled(project(it))
        compileOnly(project(it))
    }
    // 与 ServerProbe 一样只依赖跨版本公开接口，目标代理为 Velocity 4.4.2 / Java 25。
    val velocityApi = "com.velocitypowered:velocity-api:3.1.1"
    compileOnly(velocityApi)
    testImplementation(velocityApi)
    testImplementation(kotlin("test"))
    testImplementation(project(":agent-core"))
    testImplementation(project(":agent-adapters"))
    testRuntimeOnly("org.jetbrains.kotlinx:kotlinx-serialization-json:1.6.3")
}

tasks.test {
    useJUnitPlatform()
    val pluginJar = tasks.named<Zip>("taboolibEmbeddedJar").flatMap { it.archiveFile }
    inputs.file(pluginJar)
    systemProperty("beacon.velocity.jar", pluginJar.get().asFile.absolutePath)
}

taboolib {
    description {
        name = "BeaconAgentProxy"
        contributors { name("Beacon") }
    }
    role = ProjectRole.PLUGIN
    frameworkVersion(providers.gradleProperty("taboolibVersion"))
    coroutinesVersion(providers.gradleProperty("taboolibCoroutines"))
    packaging(PackagingMode.SHARED, PackagingMode.EMBEDDED)
    artifacts {
        shared { classifier = "shared" }
        embedded { classifier = "embedded" }
    }
    env {
        // API 与 kit 由 Velocity 插件加载器共享，不在额外沙盒里另建 Provider。
        enableIsolatedClassloader = false
        install(Basic)
        install(Velocity)
    }
    // 注解占位符默认会取 Gradle 模块名；显式对齐描述符，避免插件依赖和 TabooLib 的身份不一致。
    relocate("@plugin_id@", "beaconagentproxy")
    relocate("@plugin_name@", "BeaconAgentProxy")
    relocate("org.yaml.snakeyaml", "org.yaml.snakeyaml_2_6")
    relocate("okhttp3", "${project.group}.lib.okhttp3")
    relocate("okio", "${project.group}.lib.okio")
    relocate("kotlinx.serialization", "${project.group}.lib.kotlinx.serialization")
}

// 仓库统一忽略实际 config.yml，源码只保留没有任何真实接入信息的示例，打包时改为标准资源名。
tasks.processResources {
    rename("config\\.example\\.yml", "config.yml")
}

tasks.jar {
    archiveBaseName.set("BeaconAgentVelocity")
    dependsOn(bundled)
    from(bundled.map { zipTree(it) })
    duplicatesStrategy = DuplicatesStrategy.EXCLUDE
    exclude("META-INF/*.SF", "META-INF/*.DSA", "META-INF/*.RSA", "module-info.class")
}
