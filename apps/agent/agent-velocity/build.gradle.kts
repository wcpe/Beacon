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

dependencies {
    // 与 Basic 配置模块共用它加载的 YAML 解析器，避免代理 API 的类路径差异。
    compileOnly("org.yaml:snakeyaml:2.6")
    testImplementation("org.yaml:snakeyaml:2.6")
    agentModules.forEach {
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

tasks.processResources {
    rename("config\\.example\\.yml", "config.yml")
}
