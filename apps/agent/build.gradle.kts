import io.izzel.taboolib.gradle.Basic
import io.izzel.taboolib.gradle.Bukkit
import io.izzel.taboolib.gradle.BukkitHook
import io.izzel.taboolib.gradle.BukkitUtil
import io.izzel.taboolib.gradle.BungeeCord
import io.izzel.taboolib.gradle.I18n
import io.izzel.taboolib.gradle.PackagingMode
import io.izzel.taboolib.gradle.ProjectRole
import io.izzel.taboolib.gradle.TabooLibExtension
import io.izzel.taboolib.gradle.Velocity

// Beacon agent 根构建脚本：声明各子模块共用的插件版本与编译约定。
plugins {
    // 版本集中在 settings.gradle.kts 的 pluginManagement 声明；此处仅占位、不直接应用。
    kotlin("jvm") apply false
    kotlin("plugin.serialization") apply false
    id("top.wcpe.taboolib") apply false
    // ktlint / detekt 静态检查插件：根仅占位，真正按模块在 subprojects 中按是否含 Kotlin 插件择优应用。
    id("org.jlleitschuh.gradle.ktlint") apply false
    id("io.gitlab.arturbosch.detekt") apply false
}

// 默认从仓库根 VERSION 读取版本；发布工作流可用 -PbeaconVersion 覆盖 Maven 坐标，产品版本仍以 VERSION 为准。
// agent 为独立 Gradle 构建（根在 apps/agent/），VERSION 位于仓库根。
val beaconVersion: String = (findProperty("beaconVersion") as String?)
    ?.takeIf { it.isNotBlank() }
    ?: rootProject.projectDir.parentFile.parentFile.resolve("VERSION").readText().trim()

allprojects {
    version = beaconVersion
}

// 所有子模块统一的仓库与编译约定。
subprojects {
    repositories {
        // WCPE 仓库：承载 wcpe 定制版 taboolib（`6.5.1`）与 mc-testkit 等只在此托管的坐标，
        // 上游 repo.tabooproject.org / mavenCentral 都没有这些版本。
        //
        // **必须限定 group**：不加 content 过滤时，Gradle 会把它当作所有坐标的来源之一，
        // 于是此前已从 mavenCentral 缓存命中、可离线解析的工件（实测 kotlin-compiler-embeddable）
        // 会因来源归属变化而重新去远程解析，离线/受限网络下直接构建失败。
        maven("https://maven.wcpe.top/repository/maven-public/") {
            content {
                includeGroup("io.izzel.taboolib")
                includeGroup("top.wcpe.taboolib")
                includeGroup("org.tabooproject.reflex")
                includeGroup("org.spigotmc")
            }
        }
        maven("https://repo.wcpe.top/repository/maven-public/") {
            content {
                includeGroup("io.izzel.taboolib")
                includeGroup("io.izzel.taboolib.gradle")
                includeGroup("org.tabooproject.reflex")
                includeGroup("top.wcpe.taboolib.ioc")
                // 平台 API：agent-e2e 的 FR-274 回退探针需订阅 Bukkit 事件，
                // 而 TabooLib 的 install("platform-bukkit") 不把 API 传到编译类路径；
                // 该坐标 mavenCentral 无快照版本，私仓为主、Spigot 官方快照仓兜底。
                includeGroup("org.spigotmc")
            }
        }
        // Spigot 官方快照仓库（org.spigotmc 坐标的规范来源）：私仓代理不可用时兜底——
        // 2026-12 实测 repo.wcpe.top 对 spigot-api 快照元数据持续 404 瘫痪全量 Agent CI，
        // 而 hub.spigotmc.org 正常服务。限定 group 避免成为其他坐标的来源。
        maven("https://hub.spigotmc.org/nexus/content/repositories/snapshots/") {
            content {
                includeGroup("org.spigotmc")
            }
        }
        maven("https://maven-central.storage-download.googleapis.com/maven2/")
        mavenCentral()
        // TabooLib 官方发布仓库，解析上游 taboolib 各模块工件。
        maven("https://repo.tabooproject.org/repository/releases")
    }

    // Java 编译统一 UTF-8 编码。
    tasks.withType<JavaCompile>().configureEach {
        options.encoding = "UTF-8"
    }
    tasks.withType<Javadoc>().configureEach {
        options.encoding = "UTF-8"
    }

    // 所有 Java JAR 统一写入产品名与项目版本，便于验证 Bukkit/Bungee/API/Kit 产物。
    tasks.withType<Jar>().configureEach {
        manifest {
            attributes(
                mapOf(
                    "Implementation-Title" to "Beacon",
                    "Implementation-Version" to project.version.toString(),
                ),
            )
        }
    }

    // 目标字节码 Java 8（TabooLib 惯例），确保旧版 MC 服务端可加载。
    tasks.withType<org.jetbrains.kotlin.gradle.tasks.KotlinCompile>().configureEach {
        compilerOptions.jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_1_8)
    }
    plugins.withType<JavaPlugin> {
        extensions.configure<JavaPluginExtension> {
            sourceCompatibility = JavaVersion.VERSION_1_8
            targetCompatibility = JavaVersion.VERSION_1_8
        }
    }

    // 静态检查：仅对含 Kotlin 插件的模块应用 ktlint + detekt（纯 Java 的 agent-api/agent-kit 不需要）。
    plugins.withType<org.jetbrains.kotlin.gradle.plugin.KotlinPluginWrapper> {
        apply(plugin = "org.jlleitschuh.gradle.ktlint")
        apply(plugin = "io.gitlab.arturbosch.detekt")

        // ktlint：固定 ktlint 引擎版本、关闭对生成代码的检查（build 目录默认已排除）。
        extensions.configure<org.jlleitschuh.gradle.ktlint.KtlintExtension> {
            // 固定 ktlint 引擎版本，保证各机器规则一致。
            version.set("1.2.1")
        }

        // detekt：统一配置文件 + 共享 baseline，目标字节码与工程一致。
        extensions.configure<io.gitlab.arturbosch.detekt.extensions.DetektExtension> {
            // 集中的规则配置文件（仓库内唯一真源）。
            config.setFrom(rootProject.file("config/detekt/detekt.yml"))
            // 以配置文件为准而非内置默认全开，避免与本工程惯例冲突。
            buildUponDefaultConfig = true
            // 共享 baseline：把「真修需冒险大重构正常工作核心类/长方法」的存量 finding 挂起（详见 detekt.yml 顶部说明）。
            // baseline 仅豁免现有这批，规则对新代码仍生效——签名含文件/类名，跨模块全局唯一，故各模块共用一份。
            baseline = rootProject.file("config/detekt/baseline.xml")
            // 不忽略失败：未被 baseline 豁免的新 finding 仍让构建失败。
            ignoreFailures = false
        }
        // detekt 任务统一目标 JVM 字节码版本（与编译目标一致）。
        tasks.withType<io.gitlab.arturbosch.detekt.Detekt>().configureEach {
            jvmTarget = "1.8"
        }
        tasks.withType<io.gitlab.arturbosch.detekt.DetektCreateBaselineTask>().configureEach {
            jvmTarget = "1.8"
        }
    }

    // 发布仓库统一约定（FR-16 SDK 接入包）：默认只发 mavenLocal；远程仓库可选，
    // URL/凭据走 gradle property 或环境变量注入（不硬编码、不入库），缺省即只 mavenLocal。
    // P10 RC 使用 file:// 暂存目录组装 Central Portal bundle，签名密钥仅由受保护环境注入。
    plugins.withType<MavenPublishPlugin> {
        apply(plugin = "signing")
        val publishing = extensions.getByType<PublishingExtension>()
        publishing.repositories {
            // 默认目标：本机 ~/.m2，零配置可用。
            mavenLocal()
            // 可选远程：仅当显式提供 beaconPublishUrl（property）或 BEACON_PUBLISH_URL（env）时启用。
            val remoteUrl = (project.findProperty("beaconPublishUrl") as String?)
                ?: System.getenv("BEACON_PUBLISH_URL")
            if (!remoteUrl.isNullOrBlank()) {
                maven {
                    name = "beaconRemote"
                    url = uri(remoteUrl)
                    val user = (project.findProperty("beaconPublishUsername") as String?)
                        ?: System.getenv("BEACON_PUBLISH_USERNAME")
                    val pass = (project.findProperty("beaconPublishPassword") as String?)
                        ?: System.getenv("BEACON_PUBLISH_PASSWORD")
                    if (!user.isNullOrBlank() && !pass.isNullOrBlank()) {
                        credentials {
                            username = user
                            password = pass
                        }
                    }
                }
            }
        }

        val signingKey = (project.findProperty("beaconSigningKey") as String?)
            ?: System.getenv("BEACON_SIGNING_KEY")
        val signingPassword = (project.findProperty("beaconSigningPassword") as String?)
            ?: System.getenv("BEACON_SIGNING_PASSWORD")
        if (!signingKey.isNullOrBlank()) {
            extensions.configure<org.gradle.plugins.signing.SigningExtension> {
                useInMemoryPgpKeys(signingKey, signingPassword)
                sign(publishing.publications)
            }
        }
    }
}

// 每个平台只编译一份业务代码。两个模块分别交给 TabooLib 生成共享和内嵌框架的制品。
val agentPlatforms = mapOf(
    "agent-bukkit" to "BeaconAgent",
    "agent-bungee" to "BeaconAgentProxy",
    "agent-velocity" to "BeaconAgentVelocity",
)
val runtimeLibraries = listOf(
    "com.squareup.okhttp3:okhttp:4.12.1",
    "com.squareup.okio:okio-jvm:3.6.0",
    "org.jetbrains.kotlinx:kotlinx-serialization-json-jvm:1.6.3",
    "org.jetbrains.kotlinx:kotlinx-serialization-core-jvm:1.6.3",
)

subprojects {
    val platform = name.removeSuffix("-standalone")
    val artifact = agentPlatforms[platform] ?: return@subprojects
    val withLibraries = name != platform
    pluginManager.withPlugin("top.wcpe.taboolib") {
        if (withLibraries) evaluationDependsOn(":$platform")
        val shell = project(":$platform").extensions.getByType<SourceSetContainer>().named("main")
        if (!withLibraries) {
            shell.configure { java.srcDir(rootProject.file("agent-runtime/src/main/java")) }
        } else {
            runtimeLibraries.forEach { coordinate ->
                val library = dependencies.create(coordinate) as ExternalModuleDependency
                library.isTransitive = false
                dependencies.add("taboo", library)
            }
        }
        configure<TabooLibExtension> {
            description {
                name = if (platform == "agent-velocity") "BeaconAgentProxy" else artifact
                contributors { name("Beacon") }
            }
            role = ProjectRole.PLUGIN
            frameworkVersion(providers.gradleProperty("taboolibVersion"))
            coroutinesVersion(providers.gradleProperty("taboolibCoroutines"))
            packaging(PackagingMode.SHARED, PackagingMode.EMBEDDED)
            artifacts {
                shared { classifier = if (withLibraries) "shared-with-deps" else "shared" }
                embedded { classifier = if (withLibraries) "standalone" else "embedded" }
            }
            env {
                install(Basic)
                when (platform) {
                    "agent-bukkit" -> install(Bukkit, BukkitUtil, BukkitHook, I18n)
                    "agent-bungee" -> install(BungeeCord)
                    "agent-velocity" -> {
                        enableIsolatedClassloader = false
                        install(Velocity)
                    }
                }
            }
            if (platform == "agent-velocity") {
                relocate("@plugin_id@", "beaconagentproxy")
                relocate("@plugin_name@", "BeaconAgentProxy")
            }
            if (platform != "agent-bukkit") relocate("org.yaml.snakeyaml", "org.yaml.snakeyaml_2_6")
            relocate("okhttp3", "${project.group}.lib.okhttp3")
            relocate("okio", "${project.group}.lib.okio")
            relocate("kotlinx.serialization", "${project.group}.lib.kotlinx.serialization")
        }
        val modules = configurations.create("agentModules") { isTransitive = false }
        listOf("core", "adapters", "api", "kit").forEach {
            dependencies.add(modules.name, project(":agent-$it"))
        }
        tasks.named<Jar>("jar") {
            archiveBaseName.set(artifact)
            if (withLibraries) from(shell.map { it.output })
            dependsOn(modules)
            from(modules.map { if (it.isDirectory) it else zipTree(it) })
            duplicatesStrategy = DuplicatesStrategy.EXCLUDE
            exclude("META-INF/*.SF", "META-INF/*.DSA", "META-INF/*.RSA", "module-info.class")
        }
    }
}

// 单独解析精简包声明的 Maven 制品。它们不能出现在回归测试的默认类路径上。
project(":agent-e2e") {
    val samples = configurations.create("agentLibrarySamples") { isTransitive = false }
    runtimeLibraries.forEach { dependencies.add(samples.name, it) }
    tasks.withType<Test>().configureEach {
        inputs.files(samples).withPathSensitivity(PathSensitivity.NAME_ONLY)
        systemProperty("beacon.runtime.files", samples.asPath)
        systemProperty("beacon.runtime.coordinates", runtimeLibraries.joinToString(","))
    }
}
