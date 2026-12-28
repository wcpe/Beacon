package top.wcpe.beacon.agent.core.command

import top.wcpe.beacon.agent.core.api.ConfigReloadReport
import top.wcpe.beacon.agent.core.browse.AssetContent
import top.wcpe.beacon.agent.core.browse.BrowseEntry
import top.wcpe.beacon.agent.core.browse.DirListing
import top.wcpe.beacon.agent.core.browse.FileContent
import top.wcpe.beacon.agent.core.browse.TreeNode
import top.wcpe.beacon.agent.core.client.BeaconApiClient
import top.wcpe.beacon.agent.core.identity.AgentIdentity
import top.wcpe.beacon.agent.core.log.AgentLogBuffer
import top.wcpe.beacon.agent.core.platform.PlatformAdapter
import top.wcpe.beacon.agent.core.settings.AgentSettings
import top.wcpe.beacon.agent.core.settings.BackoffSettings
import top.wcpe.beacon.agent.core.settings.FileTreeSettings
import top.wcpe.beacon.agent.core.settings.OverrideSettings
import top.wcpe.beacon.agent.core.transport.HttpRequest
import top.wcpe.beacon.agent.core.transport.HttpResponse
import top.wcpe.beacon.agent.core.transport.HttpTransport
import top.wcpe.beacon.agent.core.transport.JsonCodec
import java.io.File
import java.nio.charset.StandardCharsets
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/**
 * 反向抓取执行器 [ReverseFetchExecutor] 编排单测（FR-39，见 ADR-0027）：
 * - 无待办命令 → 不读盘、不上传；
 * - 有命令 + 文本树 → 过滤后 uploadIngest，报文携命令 id + 文本文件；
 * - 超限（单文件超 1MB）→ 整体失败、不上传（不部分上传）；
 * - 未知命令类型 → 不读盘、不上传；
 * - 读盘剔除 jar / 二进制（端到端经 PluginsTreeFilter）。
 */
class ReverseFetchExecutorTest {
    /**
     * 按 URL 路由的 transport：commands 端点把预置命令体**只发 pendingCount 次**（模拟控制面 CAS：一条 pending 被拉走即 fetched），
     * 之后返回 204（无待办）——配合执行器的排空循环，避免同一命令被无限重拉。ingest 端点记录命中并返回 200。
     */
    private class FakeTransport(private val pendingCount: Int = 1, private val pendingBody: String = CMD_INGEST) : HttpTransport {
        var loseFirstReceipt = false
        val receiptBodies = mutableListOf<String?>()

        private val served = AtomicInteger(0)

        val ingestCalls = AtomicInteger(0)
        val lastIngestBody = AtomicReference<String?>(null)
        val scanCalls = AtomicInteger(0)
        val lastScanBody = AtomicReference<String?>(null)
        val errorCalls = AtomicInteger(0)
        val lastErrorBody = AtomicReference<String?>(null)
        val logsCalls = AtomicInteger(0)
        val lastLogsBody = AtomicReference<String?>(null)
        val resultCalls = AtomicInteger(0)
        val lastResultBody = AtomicReference<String?>(null)
        val browseCalls = AtomicInteger(0)
        val lastBrowseBody = AtomicReference<String?>(null)
        val assetContentCalls = AtomicInteger(0)
        val lastAssetContentBody = AtomicReference<String?>(null)

        override fun execute(request: HttpRequest): HttpResponse =
            when {
                // 文件资产内容回传端点（FR-164）：URL 含 /agent/assets/content。
                request.url.contains("/agent/assets/content") -> {
                    assetContentCalls.incrementAndGet()
                    lastAssetContentBody.set(request.body)
                    HttpResponse(200, "")
                }
                // 文件浏览结果回传端点（FR-110）：URL 含 /agent/files/browse-result（须在通用 /agent/files 前判定）。
                request.url.contains("/agent/files/browse-result") -> {
                    browseCalls.incrementAndGet()
                    lastBrowseBody.set(request.body)
                    HttpResponse(200, "")
                }
                // 命令结果回传端点（FR-91）：URL 含 /agent/commands/result（须在通用 /agent/commands 前判定）。
                request.url.contains("/agent/commands/result") -> {
                    resultCalls.incrementAndGet()
                    lastResultBody.set(request.body)
                    receiptBodies.add(request.body)
                    val status = if (loseFirstReceipt && resultCalls.get() == 1) 503 else 200
                    HttpResponse(status, "")
                }

                request.url.contains("/agent/commands") -> {
                    if (served.getAndIncrement() < pendingCount) HttpResponse(200, pendingBody) else HttpResponse(204, "")
                }

                // 取日志回传端点（FR-88）：URL 含 /agent/logs（须在通用分支前判定）。
                request.url.contains("/agent/logs") -> {
                    logsCalls.incrementAndGet()
                    lastLogsBody.set(request.body)
                    HttpResponse(200, "")
                }

                // error 端点须在 scan/ingest 之前判定：URL 含 /agent/files/error（FR-87，不与 scan/ingest 混淆）。
                request.url.contains("/agent/files/error") -> {
                    errorCalls.incrementAndGet()
                    lastErrorBody.set(request.body)
                    HttpResponse(200, "")
                }

                // scan 端点须在 ingest 之前判定：URL 含 /agent/files/scan（不与 /ingest 混淆）。
                request.url.contains("/agent/files/scan") -> {
                    scanCalls.incrementAndGet()
                    lastScanBody.set(request.body)
                    HttpResponse(200, "")
                }

                request.url.contains("/agent/files/ingest") -> {
                    ingestCalls.incrementAndGet()
                    lastIngestBody.set(request.body)
                    HttpResponse(200, "")
                }

                else -> HttpResponse(404, "")
            }
    }

    /** 极简 codec：decode 按 body key 给命令树；encode 把上行 Map 透传为可断言的字符串。 */
    private class FakeCodec : JsonCodec {
        override fun encode(value: Any?): String = value.toString()

        override fun decode(json: String): Any? = commandTrees[json] ?: emptyMap<String, Any?>()

        /** 各预置命令体对应的解析树（按 body key 索引；未预置则回空 map）。 */
        private val commandTrees: Map<String, Any?> =
            mapOf(
                CMD_INGEST to
                    mapOf(
                        "id" to 7,
                        "type" to "ingest-plugins",
                        "payload" to mapOf("scope" to "group", "group" to "area1", "target" to ""),
                    ),
                CMD_UNKNOWN to
                    mapOf(
                        "id" to 8,
                        "type" to "some-future-command",
                        "payload" to mapOf("scope" to "group", "group" to "area1", "target" to ""),
                    ),
                CMD_SCAN to
                    mapOf(
                        "id" to 9,
                        "type" to "ingest-plugins",
                        "payload" to mapOf("scope" to "group", "group" to "area1", "target" to "", "mode" to "scan"),
                    ),
                CMD_SUBMIT to
                    mapOf(
                        "id" to 10,
                        "type" to "ingest-plugins",
                        "payload" to
                            mapOf(
                                "scope" to "group",
                                "group" to "area1",
                                "target" to "",
                                "mode" to "submit",
                                "selectedPaths" to listOf("config.yml", "lang/zh.yml"),
                            ),
                    ),
                CMD_TAIL_LOGS to
                    mapOf(
                        "id" to 11,
                        "type" to "tail-logs",
                        "payload" to emptyMap<String, Any?>(),
                    ),
                CMD_RESYNC to
                    mapOf(
                        "id" to 12,
                        "type" to "resync-config",
                        "payload" to emptyMap<String, Any?>(),
                    ),
                CMD_BC_DIRECTORY_RESYNC to
                    mapOf(
                        "id" to 18,
                        "type" to "bc-directory-resync",
                        "payload" to emptyMap<String, Any?>(),
                    ),
                CMD_BROWSE_LIST to
                    mapOf(
                        "id" to 13,
                        "type" to "fs-browse",
                        "payload" to mapOf("op" to "list", "path" to "AllinCore", "offset" to 0, "limit" to 100),
                    ),
                CMD_BROWSE_FILE to
                    mapOf(
                        "id" to 14,
                        "type" to "fs-browse",
                        "payload" to mapOf("op" to "file", "path" to "AllinCore/config.yml"),
                    ),
                CMD_BROWSE_DENIED to
                    mapOf(
                        "id" to 15,
                        "type" to "fs-browse",
                        "payload" to mapOf("op" to "file", "path" to "../etc/passwd"),
                    ),
                CMD_ASSET_RESCAN to
                    mapOf(
                        "id" to 16,
                        "type" to "asset-rescan",
                        "payload" to mapOf("force" to true),
                    ),
                CMD_ASSET_READ to
                    mapOf(
                        "id" to 16,
                        "type" to "asset-read",
                        "payload" to mapOf("path" to "AllinCore/config.yml", "maxBytes" to 524_288),
                    ),
                CMD_ASSET_READ_DENIED to
                    mapOf(
                        "id" to 17,
                        "type" to "asset-read",
                        "payload" to mapOf("path" to "../etc/passwd", "maxBytes" to 524_288),
                    ),
            )
    }

    /**
     * 读盘可编排的平台桩：readPluginsTree / readPluginsTreeMetadata 返回预置数据并计数；同步执行 runAsync。
     * failRead=true 时两读盘方法均抛 IOException，模拟 plugins 目录读不了（FR-87 错误回传场景）。
     */
    private class StubAdapter(
        private val tree: Map<String, ByteArray>,
        private val failRead: Boolean = false,
        // 是否开放浏览能力（FR-110）：false 模拟壳层未实现 browse*（默认 null 实现），原语恒 null。
        private val browseEnabled: Boolean = true,
    ) : PlatformAdapter {
        val readCalls = AtomicInteger(0)
        val metadataCalls = AtomicInteger(0)
        val browseListCalls = AtomicInteger(0)
        val browseFileCalls = AtomicInteger(0)
        val browseAssetCalls = AtomicInteger(0)

        override fun runAsync(task: () -> Unit) = task()

        override fun runAsyncDelayed(
            delayMs: Long,
            task: () -> Unit,
        ) = task()

        override fun runSync(task: () -> Unit) = task()

        override fun dataFolder(): File = File(System.getProperty("java.io.tmpdir"))

        override fun readPluginsTree(): Map<String, ByteArray> {
            readCalls.incrementAndGet()
            if (failRead) throw java.io.IOException("permission denied")
            return tree
        }

        override fun readPluginsTreeMetadata(): Map<String, Long> {
            metadataCalls.incrementAndGet()
            if (failRead) throw java.io.IOException("permission denied")
            // 元信息桩：由预置树字节数派生大小（scan 只关心大小，不读内容）。
            return tree.mapValues { it.value.size.toLong() }
        }

        // 浏览原语桩（FR-110）：browseEnabled=false 或路径含 .. → 返回 null（模拟未启用 / 越权拒读）。
        override fun browseListDir(
            relPath: String,
            offset: Int,
            limit: Int,
        ): DirListing? {
            browseListCalls.incrementAndGet()
            if (!browseEnabled || relPath.contains("..")) return null
            return DirListing(
                path = relPath,
                entries = listOf(BrowseEntry(name = "config.yml", relPath = "$relPath/config.yml", dir = false, size = 12, text = true)),
                offset = offset,
                limit = if (limit > 0) limit else 100,
                total = 1,
                hasMore = false,
            )
        }

        override fun browseReadTree(
            relPath: String,
            maxDepth: Int,
        ): TreeNode? {
            if (!browseEnabled || relPath.contains("..")) return null
            return TreeNode(
                name = relPath,
                relPath = relPath,
                dir = true,
                size = 0,
                text = false,
                children = emptyList(),
                truncated = false,
            )
        }

        override fun browseReadFile(relPath: String): FileContent? {
            browseFileCalls.incrementAndGet()
            if (!browseEnabled || relPath.contains("..")) return null
            return FileContent(path = relPath, content = "k: v\n", truncated = false)
        }

        // 文件资产读取原语桩（FR-164）：browseEnabled=false 或路径含 .. → null（模拟未启用 / 越权拒读）。
        override fun browseReadAsset(
            relPath: String,
            maxBytes: Int,
        ): AssetContent? {
            browseAssetCalls.incrementAndGet()
            if (!browseEnabled || relPath.contains("..")) return null
            return AssetContent(path = relPath, binary = false, truncated = false, content = "k: v\n")
        }

        override fun publishConfigChanged(
            changed: Set<String>,
            newMd5: String,
        ): ConfigReloadReport = ConfigReloadReport.empty(changed, newMd5)

        override fun info(msg: String) {}

        override fun warn(msg: String) {}

        override fun error(
            msg: String,
            t: Throwable?,
        ) {}
    }

    private fun b(s: String): ByteArray = s.toByteArray(StandardCharsets.UTF_8)

    private fun identity() =
        AgentIdentity(
            namespace = "prod",
            serverId = "lobby-1",
            role = "bukkit",
            groupHint = "area1",
            address = "127.0.0.1:25565",
            version = "1.0",
            capacity = 100,
            weight = 1,
            metadata = emptyMap(),
        )

    private fun settings() =
        AgentSettings(
            endpoints = listOf("http://localhost:8848"),
            bootstrapToken = "tk",
            pollTimeoutMs = 50,
            requestTimeoutMs = 200,
            heartbeatFallbackMs = 100_000,
            backoff = BackoffSettings(initialMs = 1000, maxMs = 1000, multiplier = 1.0, jitterRatio = 0.0),
            snapshotEnabled = false,
            snapshotFileName = "snapshot.json",
            fileTree = FileTreeSettings(enabled = false, targetSubDir = "", appliedManifestFileName = "x.json"),
            override = OverrideSettings(commandWhitelist = emptySet(), backupDirName = "bk"),
        )

    private fun executor(
        transport: FakeTransport,
        adapter: StubAdapter,
    ): ReverseFetchExecutor {
        val client = BeaconApiClient(transport, FakeCodec(), settings())
        return ReverseFetchExecutor(identity(), client, adapter)
    }

    /** 带日志缓冲的执行器（FR-88 取日志路径用）。 */
    private fun executor(
        transport: FakeTransport,
        adapter: StubAdapter,
        buffer: AgentLogBuffer,
    ): ReverseFetchExecutor {
        val client = BeaconApiClient(transport, FakeCodec(), settings())
        return ReverseFetchExecutor(identity(), client, adapter, buffer)
    }

    /** 带强制重同步回调的执行器（FR-91 重同步路径用；回调返回 true=已执行、false=因未运行跳过）。 */
    private fun executor(
        transport: FakeTransport,
        adapter: StubAdapter,
        onResync: () -> Boolean,
    ): ReverseFetchExecutor {
        val client = BeaconApiClient(transport, FakeCodec(), settings())
        return ReverseFetchExecutor(identity(), client, adapter, onResyncConfig = onResync)
    }

    /** 带文件资产重扫回调的执行器（FR-163 重扫路径用；回调入参 force、返回是否已派发）。 */
    private fun assetExecutor(
        transport: FakeTransport,
        adapter: StubAdapter,
        onAssetRescan: (Boolean) -> Boolean,
    ): ReverseFetchExecutor {
        val client = BeaconApiClient(transport, FakeCodec(), settings())
        return ReverseFetchExecutor(identity(), client, adapter, onAssetRescan = onAssetRescan)
    }

    /** 带 BC 目录重同步回调的执行器（FR-201：成功后才允许回执完成）。 */
    private fun bcDirectoryExecutor(
        transport: FakeTransport,
        adapter: StubAdapter,
        onBcDirectoryResync: () -> Boolean,
    ): ReverseFetchExecutor {
        val client = BeaconApiClient(transport, FakeCodec(), settings())
        return ReverseFetchExecutor(identity(), client, adapter, onBcDirectoryResync = onBcDirectoryResync)
    }

    @Test
    fun `无待办命令时不读盘不上传`() {
        val transport = FakeTransport(pendingCount = 0) // 始终 204 无待办
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        executor(transport, adapter).trigger()

        assertEquals(0, adapter.readCalls.get(), "无命令不应读盘")
        assertEquals(0, transport.ingestCalls.get(), "无命令不应上传")
    }

    @Test
    fun `有命令与文本树时过滤后上传`() {
        val transport = FakeTransport() // 默认发 1 条 CMD_INGEST 后 204
        val adapter =
            StubAdapter(
                mapOf(
                    "config.yml" to b("k: v"),
                    "plugin.jar" to b("MZ"), // 应剔除
                    "world.dat" to byteArrayOf(0x00, 0x01), // 二进制应剔除
                    "lang/zh.yml" to b("hi: 你好"),
                ),
            )
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.readCalls.get(), "有命令应读盘一次")
        assertEquals(1, transport.ingestCalls.get(), "应上传一次")
        val body = transport.lastIngestBody.get()!!
        // 报文含命令 id 与文本文件，且不含 jar / 二进制 path。
        assertTrue(body.contains("commandId=7"), "报文应携命令 id：$body")
        assertTrue(body.contains("config.yml"))
        assertTrue(body.contains("lang/zh.yml"))
        assertTrue(!body.contains("plugin.jar"), "jar 不应进回传")
        assertTrue(!body.contains("world.dat"), "二进制不应进回传")
    }

    @Test
    fun `超限整体失败不上传`() {
        val big = ByteArray((PluginIngestLimits.MAX_FILE_BYTES + 1).toInt()) { 'a'.code.toByte() }
        val transport = FakeTransport() // 默认发 1 条 CMD_INGEST 后 204
        val adapter = StubAdapter(mapOf("huge.yml" to big, "small.yml" to b("k: v")))
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.readCalls.get(), "应读盘")
        assertEquals(0, transport.ingestCalls.get(), "超限应整体失败、不部分上传")
    }

    @Test
    fun `未知命令类型不读盘不上传`() {
        val transport = FakeTransport(pendingBody = CMD_UNKNOWN) // 发 1 条未知类型后 204
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        executor(transport, adapter).trigger()

        assertEquals(0, adapter.readCalls.get(), "未知命令类型不应读盘")
        assertEquals(0, transport.ingestCalls.get(), "未知命令类型不应上传")
    }

    @Test
    fun `空文本树上传空文件集`() {
        // 树全是排除项 → 过滤后空集，仍上传（让控制面据回执推进命令；空 ingest 合法）。
        val transport = FakeTransport() // 默认发 1 条 CMD_INGEST 后 204
        val adapter = StubAdapter(mapOf("plugin.jar" to b("MZ"), "bin.dat" to byteArrayOf(0x00)))
        executor(transport, adapter).trigger()

        assertEquals(1, transport.ingestCalls.get(), "过滤后空集仍上传一次")
        // 上行报文 files 为空数组（path 列表不含任何被剔除项）。
        val body = transport.lastIngestBody.get()!!
        assertTrue(!body.contains("plugin.jar") && !body.contains("bin.dat"), "剔除项不应进回传：$body")
    }

    @Test
    fun `scan 模式只读元信息走 scan 端点不走 ingest`() {
        // 含超 1MB 文件的树：scan 不应失败、列出全部（治根）。
        val big = ByteArray((PluginIngestLimits.MAX_FILE_BYTES + 1).toInt()) { 'a'.code.toByte() }
        val transport = FakeTransport(pendingBody = CMD_SCAN)
        val adapter =
            StubAdapter(
                mapOf(
                    "config.yml" to b("k: v"),
                    "metrics.jsonl" to big, // 超阈值
                    "plugin.jar" to b("MZ"), // 剔除
                ),
            )
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.metadataCalls.get(), "scan 应只 stat 元信息一次")
        assertEquals(0, adapter.readCalls.get(), "scan 绝不读内容")
        assertEquals(1, transport.scanCalls.get(), "应走 /agent/files/scan 一次")
        assertEquals(0, transport.ingestCalls.get(), "scan 不走 ingest")
        val body = transport.lastScanBody.get()!!
        assertTrue(body.contains("commandId=9"), "scan 报文应携命令 id：$body")
        assertTrue(body.contains("config.yml") && body.contains("metrics.jsonl"), "超阈值文件应列出（不失败）：$body")
        assertTrue(body.contains("overThreshold=true"), "超阈值应红标：$body")
        assertTrue(!body.contains("plugin.jar"), "jar 不应进清单")
    }

    @Test
    fun `submit 模式只回传选定子集`() {
        val transport = FakeTransport(pendingBody = CMD_SUBMIT) // selectedPaths = [config.yml, lang/zh.yml]
        val adapter =
            StubAdapter(
                mapOf(
                    "config.yml" to b("k: v"),
                    "lang/zh.yml" to b("hi: 你好"),
                    "secret.yml" to b("token: x"), // 未选定 → 不回传
                ),
            )
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.readCalls.get(), "submit 应读内容一次")
        assertEquals(1, transport.ingestCalls.get(), "submit 走 ingest 一次")
        assertEquals(0, transport.scanCalls.get(), "submit 不走 scan")
        val body = transport.lastIngestBody.get()!!
        assertTrue(body.contains("config.yml") && body.contains("lang/zh.yml"), "选定文件应回传：$body")
        assertTrue(!body.contains("secret.yml"), "未选定不应回传：$body")
    }

    @Test
    fun `scan 读盘失败回传错误到 error 端点`() {
        // FR-87：scan 读元信息失败 → 回传 /agent/files/error，令控制面任务转 failed 记 lastError（不静默卡 scanning）。
        val transport = FakeTransport(pendingBody = CMD_SCAN)
        val adapter = StubAdapter(emptyMap(), failRead = true)
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.metadataCalls.get(), "scan 应尝试读元信息一次")
        assertEquals(0, transport.scanCalls.get(), "读失败不应回传清单")
        assertEquals(0, transport.ingestCalls.get(), "scan 不走 ingest")
        assertEquals(1, transport.errorCalls.get(), "读失败应回传错误一次")
        val body = transport.lastErrorBody.get()!!
        assertTrue(body.contains("commandId=9"), "错误回传应携命令 id：$body")
        assertTrue(body.contains("reason="), "错误回传应携 reason：$body")
    }

    @Test
    fun `submit 读盘失败回传错误到 error 端点`() {
        // FR-87：submit 读内容失败 → 回传 /agent/files/error（其所属任务处 fetching）。
        val transport = FakeTransport(pendingBody = CMD_SUBMIT)
        val adapter = StubAdapter(emptyMap(), failRead = true)
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.readCalls.get(), "submit 应尝试读内容一次")
        assertEquals(0, transport.ingestCalls.get(), "读失败不应回传内容")
        assertEquals(1, transport.errorCalls.get(), "读失败应回传错误一次")
        val body = transport.lastErrorBody.get()!!
        assertTrue(body.contains("commandId=10"), "错误回传应携命令 id：$body")
    }

    @Test
    fun `旧整树读盘失败不回传错误`() {
        // 向后兼容：旧整树命令（无 mode、非受管任务）读盘失败不回传错误（无对应任务，沿旧静默放弃语义）。
        val transport = FakeTransport(pendingBody = CMD_INGEST)
        val adapter = StubAdapter(emptyMap(), failRead = true)
        executor(transport, adapter).trigger()

        assertEquals(0, transport.errorCalls.get(), "旧整树读盘失败不应回传错误")
        assertEquals(0, transport.ingestCalls.get(), "读失败不应回传内容")
    }

    @Test
    fun `取日志命令读缓冲快照回传到 logs 端点不读盘`() {
        // FR-88：tail-logs 命令 → 读自身日志环形缓冲快照回传，绝不读 plugins 树。
        val transport = FakeTransport(pendingBody = CMD_TAIL_LOGS)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        val buffer = AgentLogBuffer(capacity = 50)
        buffer.append("INFO", "已应用有效配置 md5=abc")
        buffer.append("WARN", "心跳一次失败")
        executor(transport, adapter, buffer).trigger()

        assertEquals(0, adapter.readCalls.get(), "取日志绝不读 plugins 内容")
        assertEquals(0, adapter.metadataCalls.get(), "取日志绝不 stat plugins 元信息")
        assertEquals(0, transport.ingestCalls.get(), "取日志不走 ingest")
        assertEquals(1, transport.logsCalls.get(), "应走 /agent/logs 一次")
        val body = transport.lastLogsBody.get()!!
        assertTrue(body.contains("commandId=11"), "日志回传应携命令 id：$body")
        assertTrue(body.contains("已应用有效配置") && body.contains("心跳一次失败"), "应回传缓冲行：$body")
    }

    @Test
    fun `未注入日志缓冲时取日志命令忽略不回传`() {
        // 向后兼容：未启用日志缓冲（executor 无 buffer）→ tail-logs 按未知能力忽略、不回传。
        val transport = FakeTransport(pendingBody = CMD_TAIL_LOGS)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        executor(transport, adapter).trigger() // 无 buffer 重载

        assertEquals(0, transport.logsCalls.get(), "未启用缓冲不应回传日志")
        assertEquals(0, adapter.readCalls.get(), "不应读盘")
    }

    @Test
    fun `重同步命令调回调并回传 done 不读盘`() {
        // FR-91：resync-config 命令 → 调重同步回调 → 经命令结果端点回传 done，绝不读 plugins 树。
        val transport = FakeTransport(pendingBody = CMD_RESYNC)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        val resyncCalls = AtomicInteger(0)
        executor(transport, adapter) {
            resyncCalls.incrementAndGet()
            true
        }.trigger()

        assertEquals(1, resyncCalls.get(), "应调重同步回调一次")
        assertEquals(0, adapter.readCalls.get(), "重同步绝不读 plugins 内容")
        assertEquals(0, adapter.metadataCalls.get(), "重同步绝不 stat plugins 元信息")
        assertEquals(0, transport.ingestCalls.get(), "重同步不走 ingest")
        assertEquals(1, transport.resultCalls.get(), "应走 /agent/commands/result 一次")
        val body = transport.lastResultBody.get()!!
        assertTrue(body.contains("commandId=12"), "结果回传应携命令 id：$body")
        assertTrue(body.contains("ok=true"), "成功应回传 ok=true：$body")
    }

    @Test
    fun `重同步回调抛异常回传 failed`() {
        // FR-91：回调抛异常 → 回传 ok=false（控制面据此 CAS failed）。
        val transport = FakeTransport(pendingBody = CMD_RESYNC)
        val adapter = StubAdapter(emptyMap())
        executor(transport, adapter) { throw IllegalStateException("boom") }.trigger()

        assertEquals(1, transport.resultCalls.get(), "失败也应回传结果一次")
        val body = transport.lastResultBody.get()!!
        assertTrue(body.contains("commandId=12"), "结果回传应携命令 id：$body")
        assertTrue(body.contains("ok=false"), "失败应回传 ok=false：$body")
    }

    @Test
    fun `重同步回调返回 false（未运行跳过）回传 failed`() {
        // FR-91 followup：停机窗口（forceResyncNow 因 !running 返回 false / lifecycle 持有者为 null）→
        // 回调返回 false，runResync 必须回传 ok=false，不误报 done（真实未执行重拉）。
        val transport = FakeTransport(pendingBody = CMD_RESYNC)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        executor(transport, adapter) { false }.trigger() // 模拟未运行/停机：回调返回 false

        assertEquals(0, adapter.readCalls.get(), "重同步绝不读 plugins 内容")
        assertEquals(1, transport.resultCalls.get(), "跳过也应回传结果一次")
        val body = transport.lastResultBody.get()!!
        assertTrue(body.contains("commandId=12"), "结果回传应携命令 id：$body")
        assertTrue(body.contains("ok=false"), "跳过应回传 ok=false（不误报 done）：$body")
    }

    @Test
    fun `未注入重同步回调时重同步命令忽略不回传`() {
        // 向后兼容：未注入回调（executor 无 onResyncConfig）→ resync-config 按未知能力忽略、不回传。
        val transport = FakeTransport(pendingBody = CMD_RESYNC)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        executor(transport, adapter).trigger() // 无回调重载

        assertEquals(0, transport.resultCalls.get(), "未注入回调不应回传结果")
        assertEquals(0, adapter.readCalls.get(), "不应读盘")
    }

    @Test
    fun lostReceiptOnlyRetriesFrozenResult() {
        val transport = FakeTransport(pendingBody = CMD_BC_DIRECTORY_RESYNC)
        transport.loseFirstReceipt = true
        var executed = 0
        bcDirectoryExecutor(transport, StubAdapter(emptyMap())) {
            executed++
            true
        }.trigger()
        assertEquals(1, executed)
        assertEquals(2, transport.resultCalls.get())
        assertEquals(1, transport.receiptBodies.distinct().size)
    }

    @Test
    fun `BC 目录重同步成功后回传 done 且不读 plugins`() {
        val transport = FakeTransport(pendingBody = CMD_BC_DIRECTORY_RESYNC)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        val syncCalls = AtomicInteger(0)

        bcDirectoryExecutor(transport, adapter) {
            syncCalls.incrementAndGet()
            true
        }.trigger()

        assertEquals(1, syncCalls.get(), "应只调用 BC 目录同步入口一次")
        assertEquals(0, adapter.readCalls.get(), "BC 目录重同步不得读 plugins")
        assertEquals(0, adapter.metadataCalls.get(), "BC 目录重同步不得扫描 plugins")
        assertEquals(1, transport.resultCalls.get(), "应回传一次命令结果")
        val body = transport.lastResultBody.get()!!
        assertTrue(body.contains("commandId=18"), "结果回传应携命令 id：$body")
        assertTrue(body.contains("ok=true"), "同步成功才允许回传 ok=true：$body")
    }

    @Test
    fun `非 BC Agent 收到目录重同步应回传不支持失败`() {
        val transport = FakeTransport(pendingBody = CMD_BC_DIRECTORY_RESYNC)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))

        executor(transport, adapter).trigger()

        assertEquals(0, adapter.readCalls.get(), "不支持的目录重同步不得读 plugins")
        assertEquals(1, transport.resultCalls.get(), "不支持也必须回传一次失败结果")
        val body = transport.lastResultBody.get()!!
        assertTrue(body.contains("commandId=18"), "结果回传应携命令 id：$body")
        assertTrue(body.contains("ok=false"), "不支持必须回传 ok=false：$body")
        assertTrue(body.contains("当前 Agent 角色不支持 BC 目录重同步"), "失败原因应为中文角色提示：$body")
    }

    @Test
    fun `浏览列目录命令调原语回传结果到 browse-result 端点`() {
        // FR-110：fs-browse op=list → 调 browseListDir → 回传结果，绝不读 plugins 树 / 不走 ingest。
        val transport = FakeTransport(pendingBody = CMD_BROWSE_LIST)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.browseListCalls.get(), "应调列目录原语一次")
        assertEquals(0, adapter.readCalls.get(), "浏览不读整棵 plugins 树")
        assertEquals(0, transport.ingestCalls.get(), "浏览不走 ingest")
        assertEquals(1, transport.browseCalls.get(), "应走 /agent/files/browse-result 一次")
        val body = transport.lastBrowseBody.get()!!
        assertTrue(body.contains("commandId=13"), "回传应携命令 id：$body")
        assertTrue(body.contains("ok=true"), "命中应回 ok=true：$body")
        assertTrue(body.contains("config.yml"), "回传应含列目录结果：$body")
    }

    @Test
    fun `浏览读单文件命令调原语回传内容`() {
        // FR-110：fs-browse op=file → 调 browseReadFile → 回传文件内容。
        val transport = FakeTransport(pendingBody = CMD_BROWSE_FILE)
        val adapter = StubAdapter(emptyMap())
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.browseFileCalls.get(), "应调读文件原语一次")
        assertEquals(1, transport.browseCalls.get(), "应走 browse-result 一次")
        val body = transport.lastBrowseBody.get()!!
        assertTrue(body.contains("commandId=14"), "回传应携命令 id：$body")
        assertTrue(body.contains("ok=true"), "命中应回 ok=true：$body")
    }

    @Test
    fun `资产读取命令调原语回传内容到 assets-content`() {
        // FR-164：asset-read → 调 browseReadAsset → 回传到 /agent/assets/content（携命令 id/path/content，不走 browse-result / ingest）。
        val transport = FakeTransport(pendingBody = CMD_ASSET_READ)
        val adapter = StubAdapter(emptyMap())
        executor(transport, adapter).trigger()

        assertEquals(1, adapter.browseAssetCalls.get(), "应调读资产原语一次")
        assertEquals(1, transport.assetContentCalls.get(), "应走 /agent/assets/content 一次")
        assertEquals(0, transport.browseCalls.get(), "不应走文件浏览端点")
        assertEquals(0, transport.ingestCalls.get(), "不应走 ingest")
        val body = transport.lastAssetContentBody.get()!!
        assertTrue(body.contains("commandId=16"), "回传应携命令 id：$body")
        assertTrue(body.contains("binary=false"), "文本应回 binary=false：$body")
        assertTrue(body.contains("k: v"), "命中应回传文件内容：$body")
    }

    @Test
    fun `资产读取越权路径原语返回 null 回传携 error`() {
        // FR-164：path traversal（../）→ 原语返回 null → 回传携脱敏 error（控制面据此回 asset_read_failed，不含内容）。
        val transport = FakeTransport(pendingBody = CMD_ASSET_READ_DENIED)
        val adapter = StubAdapter(emptyMap())
        executor(transport, adapter).trigger()

        assertEquals(1, transport.assetContentCalls.get(), "拒读也应回传一次")
        val body = transport.lastAssetContentBody.get()!!
        assertTrue(body.contains("commandId=17"), "回传应携命令 id：$body")
        assertTrue(body.contains("error="), "拒读应携 error：$body")
        assertTrue(!body.contains("passwd"), "拒读不应回传任何内容 / 目标细节：$body")
    }

    @Test
    fun `浏览越权路径原语返回 null 回传 ok=false`() {
        // FR-110：path traversal（../）→ 原语返回 null → 回 ok=false（控制面 CAS failed、admin 得 404）。
        val transport = FakeTransport(pendingBody = CMD_BROWSE_DENIED)
        val adapter = StubAdapter(emptyMap())
        executor(transport, adapter).trigger()

        assertEquals(1, transport.browseCalls.get(), "拒读也应回传一次（ok=false）")
        val body = transport.lastBrowseBody.get()!!
        assertTrue(body.contains("commandId=15"), "回传应携命令 id：$body")
        assertTrue(body.contains("ok=false"), "拒读应回 ok=false：$body")
        assertTrue(!body.contains("passwd"), "拒读不应回传任何内容：$body")
    }

    @Test
    fun `未启用浏览能力时浏览命令回传 ok=false`() {
        // FR-110 向后兼容：壳层未实现 browse*（默认 null）→ 原语恒 null → 回 ok=false，不崩、不影响主流程。
        val transport = FakeTransport(pendingBody = CMD_BROWSE_LIST)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")), browseEnabled = false)
        executor(transport, adapter).trigger()

        assertEquals(1, transport.browseCalls.get(), "未启用也应回传一次（ok=false）")
        val body = transport.lastBrowseBody.get()!!
        assertTrue(body.contains("ok=false"), "未启用浏览应回 ok=false：$body")
    }

    @Test
    fun `资产重扫命令调回调透传 force 并回传 ok=true`() {
        // FR-163：asset-rescan 命令 → 调资产重扫回调（透传 payload.force）→ 经命令结果端点回传 done，绝不读 plugins 树。
        val transport = FakeTransport(pendingBody = CMD_ASSET_RESCAN)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        val forceSeen = AtomicReference<Boolean?>(null)
        assetExecutor(transport, adapter) { force ->
            forceSeen.set(force)
            true
        }.trigger()

        assertEquals(true, forceSeen.get(), "应把 payload.force 透传给回调")
        assertEquals(0, adapter.readCalls.get(), "资产重扫绝不读 plugins 内容")
        assertEquals(0, adapter.metadataCalls.get(), "资产重扫绝不 stat plugins 元信息")
        assertEquals(0, transport.ingestCalls.get(), "资产重扫不走 ingest")
        assertEquals(1, transport.resultCalls.get(), "应走 /agent/commands/result 一次")
        val body = transport.lastResultBody.get()!!
        assertTrue(body.contains("commandId=16"), "结果回传应携命令 id：$body")
        assertTrue(body.contains("ok=true"), "已派发应回传 ok=true：$body")
    }

    @Test
    fun `资产重扫回调返回 false 回传 ok=false`() {
        // FR-163：回调返回 false（资产索引未启用 / 内部失败）→ 回传 ok=false，不误报 done。
        val transport = FakeTransport(pendingBody = CMD_ASSET_RESCAN)
        val adapter = StubAdapter(emptyMap())
        assetExecutor(transport, adapter) { false }.trigger()

        assertEquals(1, transport.resultCalls.get(), "未派发也应回传结果一次")
        val body = transport.lastResultBody.get()!!
        assertTrue(body.contains("ok=false"), "未派发应回传 ok=false：$body")
    }

    @Test
    fun `未注入资产重扫回调时命令忽略不回传`() {
        // 向后兼容：未注入回调（assets 关闭 / 旧装配）→ asset-rescan 按未知能力忽略、不回传。
        val transport = FakeTransport(pendingBody = CMD_ASSET_RESCAN)
        val adapter = StubAdapter(mapOf("config.yml" to b("k: v")))
        executor(transport, adapter).trigger() // 无 onAssetRescan 重载

        assertEquals(0, transport.resultCalls.get(), "未注入回调不应回传结果")
        assertEquals(0, adapter.readCalls.get(), "不应读盘")
    }

    companion object {
        private const val CMD_INGEST = "cmd-ingest"
        private const val CMD_UNKNOWN = "cmd-unknown"
        private const val CMD_SCAN = "cmd-scan"
        private const val CMD_SUBMIT = "cmd-submit"
        private const val CMD_TAIL_LOGS = "cmd-tail-logs"
        private const val CMD_RESYNC = "cmd-resync"
        private const val CMD_BC_DIRECTORY_RESYNC = "cmd-bc-directory-resync"
        private const val CMD_BROWSE_LIST = "cmd-browse-list"
        private const val CMD_BROWSE_FILE = "cmd-browse-file"
        private const val CMD_BROWSE_DENIED = "cmd-browse-denied"
        private const val CMD_ASSET_RESCAN = "cmd-asset-rescan"
        private const val CMD_ASSET_READ = "cmd-asset-read"
        private const val CMD_ASSET_READ_DENIED = "cmd-asset-read-denied"
    }
}
