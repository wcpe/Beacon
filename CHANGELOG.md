# 更新日志

本项目遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.0.0/) 与[语义化版本](https://semver.org/lang/zh-CN/)。

## 未发布

### 变更

- **Agent 打包** 三端的 `shared` 和 `embedded` 恢复按需下载网络与序列化依赖。原来需要随包携带依赖的部署请分别选择 `shared-with-deps` 和 `standalone`。Kotlin 包名按实际框架模式生成。详见 [安装说明](README.md#2-接入-agent)。

### 新增

- **后端业务状态** 插件可绑定本机提供方。Agent 在注册后异步上报就绪与在途计数，重连时保留排空，旧响应不能重新开放入口。

- **空空间首次接入** 自动化客户端可以提交首次签发审批，部署者在本机限权目录完成交接。已有空间凭据不会被覆盖，生产模式禁用该操作。

- **受管节点发布排空** 支持按当前运行代回读业务就绪与安全停服条件。排空期间停止向目标分配新流量，恢复服务前核对原操作所有权和新进程的关门确认。

- **身份核对** 可选身份契约核对注册、心跳、指标及声明的物理归属和代理集群，拒绝旧代次覆盖新会话。管理端区分旧客户端、核验成功与身份冲突，数据分区键独立保留。

- **GitOps 拓扑** 可在发布清单中引用现有大厅池的入口服务器，并在发布及回读时核对完整成员与归属。

- **代理消息热重载** 代理控制台的 `beacon reload` 会重读本地消息开关，并保留已注册的业务监听。停用时取消旧长轮询，卸载时中止推送流。
- **跨服消息恢复** 消息统一由 Beacon 处理。连接失败时按退避策略重新探测，恢复后复查目录，阻止旧请求再次发送。[维护期间的行为](docs/wiki/message-recovery.md)

- **下游代理引用（FR-304）** 按单向信任和目标审批投影独立代理目录，区分已配置和实际同步，不展开下层子服。
- **更新连续性（FR-305）** 增加注册预热保护、目录回执幂等重试与显式幂等单向消息。修复 SSE 退避重连时阻塞 Folia 定时线程、导致心跳停发的问题。普通命令和广播不自动重放。

- **声明式拓扑发布** 新增已发布清单回读和数据库映射对账。发布须由 full 管理密钥显式提交上版序号和摘要，保护未声明资产与现有服务器归属。详见[接入与回滚](docs/specs/v2-topology-release.md)。
- **失联提醒与排障（FR-299～302）**：同一次失联可合并站内信与 webhook 提醒，保留全部事件变化；新增提醒间隔和连接时间差的热设置。MCP 排障默认查看近一小时，可显式查看历史。数据库连接池支持环境变量覆盖，文件型 SQLite 单连接时启动提示。
- **Velocity 代理接入（FR-303）**：新增独立的 `BeaconAgentVelocity` 制品（插件 ID `beaconagentproxy`），与 BungeeCord 代理共用核心、配置格式和 `role=bungee` 协议。支持受管目录、首次大厅选服、断线回退、跨服消息、运维命令与连接/指标上报。
- **配置下发功能总开关（FR-284）**：分层定位调整后，Beacon 只做集群路由控制面（拓扑 / 调度 / 消息 / 健康 / agent 身份 / 审计 / 告警），配置下发迁入 JianManager。但「只用 Beacon」的部署仍需自带配置能力，故不删代码，改为一个**默认关闭**的开关统一收敛。
  - **新增配置项 `features.config-delivery.enabled`，默认 `false`**；也可用环境变量 `BEACON_FEATURE_CONFIG_DELIVERY_ENABLED=true` 打开（env 优先）。属**启动项、非热改**，改后须重启才生效。
  - **关闭时的收敛范围**（四组能力）：配置中心（`/admin/v1/configs/*`、`/admin/v2/config-files/*`）、文件资产（`/admin/v1/files/*`、`/admin/v2/assets/*`）、交付变更单（`/admin/v2/change-orders/*`、`/beacon/v2/stream/delivery/*`）、覆盖集（`/admin/v1/override-sets/*`），以及它们对应的 agent 侧下发通道（`/beacon/v1/agent/config/effective`、`/files/manifest`、`/files/content`、`/override-sets*`、`/beacon/v2/agent/assets/*`、`/beacon/v2/agent/delivery/*`）。
  - **路由层**：这些端点在关闭时**根本不注册**，请求落 404 —— 刻意不是 403，因为 403 会暴露「这里曾有东西」。实现上把四组路由整体搬进两个注册函数（`registerV1ConfigDeliveryRoutes` / `registerV2ConfigDeliveryAdminRoutes`），由 `NewRouter` 按开关条件调用；开启时内容与改动前逐字相同。
  - **MCP 工具层**：关闭时 `beacon.config.*` / `beacon.files.*` / `beacon.assets.*` / `beacon.delivery.*` / `beacon.override-sets.*` 五族工具从工具列表与真实注册两侧同时消失（判定加在 `mcpToolDiscoverable`，清单与注册共用同一真源，不会一侧关一侧开）。用前缀而非逐条名单：新增同域工具只要命名守约定就自动被开关覆盖。
  - **前端收敛**：`GET /admin/v1/system/status` 新增 `configDeliveryEnabled` 字段；前端 `NavPage` 增加 `configDelivery` 域标记，配置中心 / 文件资产 / 变更单 / 交付历史四页随开关收敛——侧栏不渲染、路由不注册（直接访问其 URL 会被兜底重定向回总览）、命令面板也搜不到。**审批页刻意不收敛**：配置能力关闭后仍需处理其它域的历史审批。
  - **不影响**六项核心能力（拓扑 / 调度 / 消息 / 健康 / 身份 / 审计 / 告警），也不影响 agent 运行参数下发（`/beacon/v2/agent/settings`，返的是 agent 自身心跳间隔 / 并发位等运行参数，不是游戏服配置内容），以及反向抓取 / 文件同步 / 命令通道（搬运文件与下发运维命令，不产出配置真源）。
  - **开关状态单一真源**：HTTP 路由挂载与 MCP 工具过滤都读同一个包级开关（`server.SetConfigDeliveryFeature` / `ConfigDeliveryFeatureEnabled`），不接受两处各传一份——否则漏传一处就是「管理面关了、MCP 还能调」的半开状态，而这类半开最难在评审里发现。
  - **测试**：新增关闭态四组路由 404 / 核心能力仍在（拓扑 / 调度 / 消息 / 健康 / 身份 / 审计 / 告警各取代表端点）、开启态与现状一致、MCP 工具两侧一致性、前缀归属守护、配置项默认值与 yaml 嵌套键生效、前端门禁纯函数与关闭态 Sidebar/路由收敛等 20 余条用例；既有 server 包用例经 `TestMain` 统一跑在「开关打开」前提上（它们验证的是能力装配后的语义，不是开关本身）。

- **配置数据导出与关闭态只读保留（FR-285）**：FR-284 关掉配置能力后**不删表**（保留审计追溯能力），但运维需要一条把历史搬到 JianManager 的单向通道。补齐两个面：

  - **导出端点 `POST /admin/v1/export/config-delivery`**（要求 `management.direct` 能力）：`{include?: ["config","file-assets","delivery","override-sets"], format?: "bundle"|"ndjson"}`，响应为流式 `tar.gz`（或 `ndjson.gz`）。**它独立于业务路由注册，不随配置下发开关消失**——关闭后才是它的主要用途。
    - **完整版本链**：不只当前 head，`config_layer_version` 全表按主键升序导出，撤销版本（`is_removal=true`）虽无内容但作为链上事实保留。
    - **内容寻址去重**：原始内容按**重算的** sha256 命名落 `config/contents/<sha256>`。用重算而非行上 `content_hash` 列：后者一旦哪次写入路径漏算，按它命名就会让两份不同内容挤进同一路径（后写覆盖前写，静默丢数据）。重算让「每个 sha256 恰好等于其内容的 sha256」成为结构事实。
    - **审计引用保留**：`created_by` / `created_at` 随行原样导出；**敏感值原样导出**（这是迁移不是展示）。
    - **一致性**：全部读在单个只读快照事务内完成（MySQL `REPEATABLE READ + ReadOnly`；sqlite 在该选项不可用时回退普通事务，其 WAL 读一致性仍成立）。用数据库快照而非进程内读写锁——同一份数据也可能被另一个进程实例或运维工具改，进程内锁拦不住；且只读快照不会把一次导出变成一次全站写冻结。
    - **审计**：成功路径在**写出响应前**记 `export.config-delivery`（含分组 / 行数 / 内容条数 / 字节数 / 逐表行数，**不含任何配置正文**）——下载可能被中途掐断，若只在成功后记，恰恰是「数据已被带走」的那次没有留痕。收集阶段失败记 `fail`；参数错误（400）不记，避免噪声。
    - **两段式实现**（`Prepare` → 写头 → `WriteTo`）：收集阶段的错误还能回正常 JSON 错误体；一旦开始写 tar 字节，错误只能表现为下载流中断。
    - **输出稳定**：行按主键升序、tar 条目 `ModTime` 固定零值，故同内容两次导出可逐字节比对。manifest 置于 tar 首位，流式读取先拿元信息。
  - **关闭态只读网关 `features.config-delivery.read-only-gateway`（新增配置项，默认 `true`，env `BEACON_FEATURE_CONFIG_DELIVERY_READ_ONLY_GATEWAY`）**：`enabled=false` 时是否仍提供一组 GET 端点供审计追溯。
    - **读留、写绝**：只注册 GET（`/admin/v1/configs*`、`/admin/v1/files*`、`/admin/v1/override-sets*`、`/admin/v2/config-files*`、`/admin/v2/config-versions/{id}`、`/admin/v2/assets` 搜索 / 扫描概要 / 比对、`/admin/v2/change-orders*` 单据 / 影响 / 目标 / 观察窗 / 事件 / 回滚记录 / 已交付版本、`/admin/v2/assets/sensitive-rules`）。逐条列 GET 而不是「注册全组再拦写方法」：后者依赖中间件判定永远正确，一旦新增写方法或调整 `isWriteMethod` 就会漏；逐条列的代价是两份清单，收益是「只读」成为**结构事实**。
    - **405 也要变成 404**：chi 在「路径存在但方法不匹配」时回 405 + `Allow: GET`，比 403 更露骨地承认资源存在。关闭态下对这些前缀的写方法显式转交 SPA 回退（去掉 `Allow` 头），与「路由从未注册」观感一致；判定按**段边界**匹配，避免 `/admin/v1/files` 把 `/admin/v1/file-sync/tasks`（有真实写端点、且不属配置域）一起吞掉。非本前缀的 405（如 MCP 端点只接受 POST）语义保留。
    - **刻意不含任何有写副作用的 GET**：如 `/change-orders/{id}/items/{itemId}/file-diff`（会建 asset-read 命令并唤醒 agent）。
  - **前端**：`system/status` 新增 `configDeliveryReadOnly`；新增只读历史页 `/config-history`（`NavPage.readOnlyHistory` 标记）——它**结构上没有任何写操作**（不复用 `/configs`，那页有十几处写入口，「按钮禁灰」漏禁一个就会真的发请求并拿到 404）。只在「关闭 + 网关开启」时出现，能力开启时反而隐藏（那时 `/configs` 更好用）。门禁推导把 `enabled=true` 时的 `readOnly` 强制压成 false，不让自相矛盾的状态流入下游。
  - **测试**：导出完整版本链（同链 v1/v2/v3 全在，不只 head）、sha256 去重（三份同内容压成 1 个条目且字节数按去重后计）、审计写入与「detail 不含正文」、失败路径留痕、包内目录结构与 manifest 路径一致性、ndjson 格式、请求校验、只读网关三种形态（GET 保留 / 写路由全消失 / 网关关掉时连 GET 都消失）、开启态与网关无关、写请求回 404 而非 403/405、导出端点两侧均存在、组合语义真值表、导出要求 `management.direct`（observer 无此能力）、前端门禁与只读历史页渲染。
- **管理台支持暗色主题**：页眉新增亮色 / 暗色 / 跟随系统三态切换，偏好存 `localStorage`，`system` 档实时跟随操作系统配色变化。`index.html` 内联脚本在首帧渲染前预置主题类，避免「先亮后暗」的闪烁；同时声明 `color-scheme`，让滚动条、`<select>`、日期选择器、`<dialog>` 背板等原生控件跟随主题。
  - 顺带修掉一批此前**静默失效**的设计令牌：`brand-200/300/700` 与 `surface-1/3` 只有消费方引用、未在 `@theme` 注册，Tailwind v4 不为未注册令牌生成工具类（无报错、无样式），导致骨架屏底色、hover 边框、选中态 ring 等 19 处效果实际未生效。
  - 修正暗色品牌梯度方向：原先暗色下 `brand-50` 变深、`brand-600` 仍偏暗，「浅底深字」语义被破坏，`bg-brand-50 text-brand-600` 对比度仅 **2.65:1**（低于 WCAG AA 的 4.5:1）。现重建梯度，该组合提升至 **10.44:1**、`bg-brand-100` 组合 8.83:1，亮色 7.17:1 保持不变。
  - 控件博物馆（ui-wiki）新增亮 / 暗切换，使「每个 UI 包导出都有展示页」这条覆盖率门禁对暗色变体真正生效（此前暗色从未被渲染验证）。

- **全局开发模式与 MCP 开发免审（FR-288）**：顶层 `development-mode`（或 `BEACON_DEVELOPMENT_MODE`）默认关闭，开启后可让需要开发便利的功能共用同一项目级开关，当前用于免去新 MCP 业务调用的人工审批。全局模式与 MCP 生产模式互斥；保留原有权限检查、请求 ID、执行回执和审计，不生成等待人工裁决的通知。管理台和 API 密钥的审批方式不变。

- **MCP 管理读写（FR-289～294）**：在既有工具基础上补齐显式管理工具，涵盖环境与命名空间、实例身份与参数、拓扑与调度、观测与告警、系统维护与文件同步（原配置版本、文件资产与交付任务类工具已随配置能力移除）。增加管理路由、操作与实际 SDK 注册的双向覆盖检查。按角色和开关返回可见清单。涉及明文、仅人工与跨主体内容的限制见 [管理操作覆盖](docs/specs/mcp-management-coverage.md)。

### 移除

- **配置能力移除（整体删除，不再保留开关）**：按分层定位（Beacon 仅集群路由控制面，配置 / 文件 / 交付由 JianManager 或其他外部配置系统承担），原 `features.config-delivery` 开关方案的配置能力已从控制面与前端**整体删除**，不再是「默认关闭、可开启」：
  - **删除域**：配置中心 v1/v2（配置文件、作用域覆盖链、版本、回收站、有效配置预览、敏感配置明文）、文件树与文件资产（清单上报 / 检索 / 比对 / 预览 / 差异 / 敏感规则、`asset-rescan` / `asset-read`）、交付变更单与编排（变更单、批次灰度、观察窗、回滚记录、已交付版本、`/beacon/v2/agent/delivery/*`、`/beacon/v2/stream/delivery/*`）、覆盖集，以及 `features.config-delivery.enabled` 与 `features.config-delivery.read-only-gateway` 配置项与 `POST /admin/v1/export/config-delivery` 导出端点。
  - **连带删除**：反向抓取（`reverse-fetch`）、拓印（`imprint`）、可逆操作（`reversible-operations`）、git 导出配置镜像（`gitexport`）与配置时间线等相关后端路由、服务、模型与测试。
  - **前端与 MCP**：管理台删除「交付」大域（`/assets`、`/configs`、`/changes`、`/changes/history`）及其导航、命令面板与门禁开关，现行导航为运维总览 + 全局审批 + 四大域（集群 / 可观测 / 接入与自动化 / 系统）；MCP 侧 `beacon.config.*` / `beacon.files.*` / `beacon.assets.*` / `beacon.delivery.*` / `beacon.override-sets.*` 工具及其审批适配同步移除。
  - **保留**：Beacon 启动配置（`config.yml`）、Agent 身份 / 拓扑 / 调度 / 健康 / 消息 / 审批 / 通知 / 审计 / 告警、Agent 运行参数下发（`/beacon/v2/agent/settings` 与 `/agent-settings`）、文件同步中心（file-sync）、受限目录浏览（browse）、agent logs。
  - **数据库**：旧表与历史数据**不自动 DROP**，需要迁移或归档时由部署方按自身运维流程处理；旧配置能力路由请求一律 404。
  - **文档**：README、`docs/ARCHITECTURE.md`、`docs/PRD.md`（相关 FR 标为已移除、保留历史编号）、`docs/UX.md`、`docs/API.md`、`docs/OPERATIONS.md`、`docs/wiki/*` 与 `docs/specs/config-delivery-feature-gate/spec.md`（改为退役记录）同步更新；已接受 ADR 正文保持不可变。

### 变更

- **发布平台** 控制面构建与在线更新只支持 Linux amd64、Linux arm64 和 Windows amd64。开发构建和候选发布不再等待 macOS 任务。已发布版本的历史资产保持原样。

- **审批关联信息速查**：工作台和表格抽屉都能悬停或聚焦预览服务器、归属、关联申请和变更单，点按可在原位查看、刷新只读详情。服务器按申请的命名空间定位，未知引用保留原文。只有主动打开完整页才跳转。
- **审批滚动与导航**：修复展开高级筛选后矮屏正文被挤没、切换表格短暂弹出旧详情、进入审批子路由后侧栏失去高亮的问题。桌面队列和详情各自滚动，窄屏可滚到完整内容。

- **审批中心导航归属调整与队列 / 详情信息密度优化**：审批规格早已写明「顶层任务型页面，与总览及四大域并列」，但代码此前把它挂在交付大域内，且页眉曾有的「全局审批」范围标记在一次重构中被误删（审批人无法从页眉确认「观测筛选不影响审批队列」）。本次把导航与密度一并收敛：
  - **审批移出交付大域**，成为与「运维总览」并列的顶层任务页：侧栏紧跟总览、位于所有大域标题之前；命令面板同步列为顶层项。交付大域回收为文件资产 / 配置中心 / 变更单 / 交付历史四页。
  - **页眉范围标记恢复**：`/approvals`（含 `/approvals/:id` 深链）页眉不再渲染观测范围选择器，替换为静态非交互的「全局审批」标记（Globe 图标 + 说明经悬浮标题暴露），让审批人一眼确认「页眉筛选对本页无效」，而不是留着暗示有效的选择器。
  - **队列降噪**：工作台列宽 320px → 360px；工具栏去掉与分页条重复的总数计数；卡片 meta 从五段压到三段（操作 / 主体 / 时间），命名空间与完整过期时间收进悬浮标题；过期倒计时只在 24 小时临期内显示并替换相对时间段（平常是噪音、临期才是信号，且加粗警示色）；默认不预置状态过滤，服务端将 `pending` 待处理排在全量队列前部，逐行「待审批」徽标不再重复渲染；终态记录保留展示但不提供操作；行内拒绝按钮降为 ghost 档，卡片行距微增。
  - **详情分层**：区段分隔从「每段一条分割线」改为「间距分层 + 两道语义分割线」（决策区（意图 / 理由）与证据区之间、证据区与追溯区（时间线 / 机器信息）之间），每道线都表意；详情标题字号层级固定；意图参数与证据对照的标签列宽统一为同一网格 token（此前 6rem / 7rem 各写各的，两行标签对不齐）；机器信息折叠为底部「机器信息」一行——申请编号常驻可复制，载荷哈希 / 版本 / 过期时间等追溯字段默认收起、不占决策视觉。
  - **审批列表契约对齐**：默认查询全量状态，不预置 `pending` 筛选；服务端分页前按待处理优先、pending 过期时间升序、其余状态创建时间倒序，并以申请编号稳定打破并列，保证跨页顺序一致。成功、失败、驳回、撤回和过期等终态记录继续保留用于追溯，但详情只读且不可批准、驳回、撤回或重试。
  - **测试**：审批页 66 条用例全过（卡片结构 / 机器信息折叠交互 / 分页总数唯一断言同步更新）；shell / command-palette / feature-gates 套件覆盖顶层导航与页眉范围标记断言。

- **UI 包新增折叠原语 `Collapsible` 与区段标题 `SectionLabel`**：审批再设计里「标题 + 可收起明细」原先是页面各自手写 `aria-expanded` + `ChevronDown` 旋转 + 条件渲染（5 处样式各写各的，展开也没有过渡），另有两处直接用原生 `<details>/<summary>`，箭头样式与键盘行为跟别处不一致。现收口到 `@beacon/ui` 并**全仓迁移**：
  - `Collapsible` / `CollapsibleTrigger` / `CollapsibleContent` 基于 radix-ui（`data-state` / `aria-expanded` / `aria-controls` 由 radix 维护，收起态内容不挂 DOM）；触发器支持 `count` / `hint` / `level` / `block` / `heading` 槽位与 `asChild`（自绘触发器，整行可点的复杂行用），箭头随 `data-state` 旋转，内容区用 `tw-animate-css` 的 `animate-collapsible-down/up` 做高度过渡（reduced-motion 关闭高度动画）。
  - `CollapsibleChevron` 给 `asChild` 自绘触发器用同一枚旋转箭头；`SectionLabel` 收掉详情面板 / 证据区反复写的 `text-xs font-semibold uppercase tracking-wide text-ink-3` 小标题样式。
  - **迁移范围**：审批详情（过期分区 / 时间线 / 证据一致区 / 未变化明细 / 快照独有块 / 意图更多参数 / 五处区段标题）、通知菜单与 `/notifications` 的行内展开（`asChild` 路径保留行头按钮、`data-slot` 与已读副作用钩子）、`/license` 依赖清单行、变更预览与向导的文件 / 配置 diff 展开、命令与审计 JSON 的「查看原文」。全仓已无原生 `<details>`，残留的 `aria-expanded` 仅 4 处非折叠语义（汉堡导航、悬浮面板开关、zone-tree 的 `role="treeitem"`、高级筛选工具栏按钮）。
  - 控件博物馆补齐 5 个导出展示（覆盖率 136 → 141）。
- **审批中心新增「表格」视图**：`/approvals` 此前只有主从工作台一种形态（每次展开一条），待办积压到几十条时无法横向比较。工具栏第一行新增视图切换（`aria-pressed` 切换按钮，非 Radix Tabs——两视图是整块内容替换，硬接 Tabs 会生成指向不存在面板的 `aria-controls`）：工作台（默认，行为与之前完全一致）↔ 表格。
  - **表格形态**：勾选 / 摘要 / 状态 / 风险 / 申请理由 / 主体 / 时间 / 操作 八列，紧凑密度 + 吸顶表头。过期行不折叠、直接排在末尾（表格本就是为「一次看全」而存在），操作列以「已过期」小字代替按钮。行内不提供批准——列表投影不含实时证据，批准入口仍是详情，与工作台卡片同一条约束。
  - **详情呈现**：工作台维持右栏常驻面板；表格改用右侧非模态抽屉（`560px` 宽，覆盖默认 `384px`，否则证据三列对照表会被压成竖排），渲染同一个详情组件，`data-slot="approval-detail-panel"` 锚点两模式共用。
  - **偏好持久化**：`localStorage` 键 `beacon.approvals.viewMode`，默认工作台（首次访问不改变既有体验），非法值一律回落默认。表格模式首屏不自动打开抽屉，深链 `/approvals/:id` 照常直开；抽屉关着时 ↑↓ 不劫持按键（那是正常滚动表格）。
  - **UI 包**：`DataTable` 新增可选 `rowAttributes`，供调用方同行透传 `data-selected` / 业务主键，避免为一个属性去复制整张表。

- **审批中心改为主从工作台布局**：列表+模态弹窗改为邮件式常驻双栏——左栏 320px 审批队列（独立滚动、选中行 3px 品牌色边条），右栏详情面板常驻不再开合。打开页面自动选中首行；↑/↓（或 j/k）键在队列行间移动选中、⌘/Ctrl+Enter 触发批准确认，像处理收件箱一样连续过审。深链 `/approvals/:requestId` 继续可用。窄屏回落上下堆叠。拓扑迁移/分配/换区类申请新增「当前归属 → 审批后归属」对照卡（当前侧从冻结快照推导、目标侧经名称解析），一眼看出这台机器要被挪去哪。批准/拒绝/撤回的二次确认仍走弹窗（确认语义不变）；不再使用的模态 sheet 动画预设一并移除。

- **审批中心信息架构重设计**：审批人的核心痛点是「不知道自己在批什么」——此前详情把申请快照、当前事实、快照/当前差异三个同构分区平铺（无变化时逐字重复三遍），操作目标参数完全不可见，标签全是 `服务 26=game-1`、`命名空间=3` 这类机器标识，申请理由在列表行被一行截断。重设计要点：
  - **决策意图卡**：详情第一屏新增操作意图区，按 operationKind 模板把冻结载荷参数重组为一句话意图（如「把 game-1 迁入 共享游戏池」「批准变更单 #66」）+ 白名单参数表（22 个决策键中文映射，嵌套快照不递归平铺，元信息键不进表）。覆盖生产实测全部高频操作（delivery.* / identity.* / topology.* / file / 生命周期 / mcp / credential），未收录操作回落通用形态；`payload` 缺失的历史申请回落原摘要逻辑，不会空白。
  - **显示名解析**：前端客户端富化——`命名空间=3` 解析为「MC 生产集群」、`服务 26` 解析为 displayName，复用现有 namespaces / zone-tree / lobby-clusters / servers 读接口与 react-query 缓存；payload 内嵌 serverSnapshot 自带的 displayName 零请求优先；四路任一失败静默回落原值（富化是增强不是硬依赖，加载中不阻塞首屏）。
  - **证据区块合并**：快照 / 事实 / diff 三分区合并为单一「目标状态」分区——有变化时变化对照（项目 / 申请时 / 现在）是唯一前置形态并加漂移计数徽标；未变化事实默认折叠为一行摘要可展开；快照独有行（delivery 批次 / 暂停原因等）独立子块保留。**漂移判定改为前端从 `currentDiff[].changed` 自行聚合**（后端 `driftStatus` 恒为 none 是死字段），有漂移即禁用批准并说明原因。
  - **列表行重构**：语义化短摘要（机器回落串才启用模板，人写摘要原文优先）；申请理由独立成行、两行截断、字号提升——它是审批决策的第一依据；meta 压缩为一行小字且移出 requestId（详情底部保留完整值）；critical/high 行左侧 2px 风险色边条，扫一眼分出轻重；失败原因（`failureSummary`）在失败行红色小字直出。
  - **行内批准按钮移除**：列表投影证据恒 unavailable 导致行内批准恒禁用（死 UI），且高风险操作本就应看证据后审批——行内只留拒绝与批量拒绝通道，批准必须进详情。
  - 顺带修复：`resultRef` 不再当 `<a href>` 渲染（它是 `apr-result-<id>` 不透明引用，点击必 404，现仅 http(s)/站内路径渲染链接）；审批 timeline 撤回误标 `approved`（见修复段）；时间线默认折叠、终态申请露最后一条；机器元信息（requestId / 哈希 / 版本）合并为底部一行可复制。
  - 契约补齐已存在但未消费的字段：`frozenPayload` / `preconditionSummary` / `failureSummary` / `attempt`。
  - **测试**：审批页测试 35 → 47 条（意图模板 / 证据分桶 / 名称解析回落 / 漂移禁用 / 行结构断言）；前端全量 866 条通过。

- **分层边界文档化（FR-286）**：多系统并存时「这个功能该放哪」必须有标准答案，否则会缓慢长出两套并行真源。补齐三处：
  - **`docs/ARCHITECTURE.md` 新增 §1.1「职责边界」**：给出四个系统的唯一职责与包含 / 不含项（Beacon = 集群路由控制面；JianManager = 基础设施 + 通道层 + 配置中心；ServerProbe = 数据面中介；业务台 = 业务语义持有者），并给出**一句话判定规则**：「需要知道玩家 / 区服 / 路由 → Beacon；需要知道文件 / 进程 / 配置内容 → JM；需要知道业务规则 → 业务台」。附三个易混场景的举证表（选服 / 某服插件配置内容 / 限时双倍经验），使规则可被对照检验而不是只靠记忆。
  - **`README.md`**：「配置与交付」特性组标注**（可选，默认关闭）**，并说明该组与 JM 的关系；新增「与 JianManager 的关系」一章，含职责对照表、判定规则、以及三种部署形态（只用 Beacon / 只用 JM / 两者都用）各自的开关取向与迁移路径（导出端点 + 只读保留）。
  - **`docs/API.md`**：新增「配置下发数据导出与只读网关」一节，登记导出端点与关闭态只读子集，并明写覆盖边界——Legacy v1 的 `config_item` / `file_object` 两代源层表**不在** spec §9.1 的包结构内，故本实现不导出（避免 JM 侧导入器拿到未定义数据）。
  - 前端 IA 收敛随 FR-284 / FR-285 落地：默认配置下主导航无配置 / 资产 / 变更单入口；只在关闭 + 只读网关开启时出现一个只读历史入口。

- **管理台导航（FR-298）**：环境和命名空间移至「集群」；Agent 接入与配置、MCP 客户端和 MCP 调用流水移至「接入与自动化」。原链接继续可用。
- **接入管理（FR-295、FR-296）**：MCP 客户端可搜索、按状态筛选并跳转调用流水。流水支持服务端跨页危险筛选与关联结果展示。Agent 设置须先明确目标，覆盖变更统一预览，区分控制面保存和节点实际应用。
- **资源组织（FR-297）**：环境、命名空间和信任目录提供真实分页、归属和双向信任统计。环境成员可跨页选择并预览增减，版本冲突时可核对最新映射后重试。

### 修复

- **安全停服** 后端人数未采集、过期或读取异常时，Agent 不再用缺省零刷新排空凭据。

- **Agent 定时任务** 心跳和文件扫描交由工作线程执行，减少共享定时线程阻塞。已移除的周期资产清单默认关闭。需要对接旧控制面的部署需同时开启 `assets.legacy-manifest` 与 `assets.enabled`。

- **控制面健康页** 长轮询明细只显示现有拓扑和命令通道。后端省略旧配置与文件通道时，页面仍可正常打开。

- **节点声明恢复** BeaconAgent 在同身份重新注册后立即异步补报已有容量和标签，缩短控制面重启后按标签选服的等待时间。显式清空标签和容量为零仍然生效，换绑时清除旧声明。

- **小区寻址** 支持按当前空间内的 `zoneId` 选服，决策记录保留请求编号。旧客户端沿用小区代码，修改显示名不再导致候选消失。同代码空区和跨空间误绑定不会造成误选或跨区广播。

- 同一子服上的多个插件可以同时订阅一个广播主题。各自注销不会影响其他订阅者，单个处理器抛出异常也不会让其他插件漏收切服回执。

- **观测读链路按复合身份精确选服（FR-287）**：`serverId` 仅在 namespace 内唯一，series / snapshots / messages / connections 四条读链路支持 `<namespaceId>:<serverId>` 复合字面量与 `serverNamespaceId` 伴随参数，跨 namespace 同名服不再混读；裸 `serverId` 保持原有合流语义。同步升级 `metric_sample_v2` 唯一键为 `(namespace_id, server_id, bucket_start_ms)`，避免同名服同刻样本互相覆盖，并修正前端选服持久化与 `namespaceId` 参数语义。
- **连接与心跳**：代理按批次发送时刻计算时间差，不再把换服、退出时的在线时长当作钟差；精确匹配在册长连接的跨日续报。热改 TTL 同步注册和心跳回包，未收到心跳不会因调大阈值而恢复。
- **管理台**：正常会话到期不再反复记警告，并发 401 只处理一次，旧请求不再清除新会话；运维设置按高影响标记提交理由和幂等键，区分已受理与已生效。
- **通知中心点击与铃铛预览**：普通通知行点击只就地展开 / 收起并标记已读，不再触发深链；行尾直达按钮与展开区「前往审批」仍是唯一站内跳转入口，浏览器系统通知的显式点击深链保持不变。展开通知后，标记已读也不再把正在阅读的详情移出五条预览；收起后恢复未读优先排序。

- **审批详情补「批的是什么」：输出集中脱敏后的冻结载荷**：此前详情只有脱敏证据快照与事实行，操作目标参数（目标大厅 id、`serverIds`、`targetKind` 等）完全不可见，审批人只能靠申请人的自由文本理由猜操作内容。现详情接口新增 `frozenPayload`（JSON 对象），由新增的集中脱敏管道生成：
  - **敏感键词表**：`content` / `secret` / `token` / `password` / `plaintext` / `body` / `fileContent` / `privateKey` / `apiKey` 及其大小写、蛇形变体，命中即把值替换为 `<redacted:sha256前12位>`（对原值取摘要便于审计核对，原文不落盘不出网）。
  - **`payload` 键按值形态二分**：是对象则递归其子键（部分操作在其中承载业务参数），是叶子标量则它就是正文自身（如 `message.payload.read`），按敏感键同等处理——否则短正文会原样透出。
  - **形状清洗**：字符串超 200 字符截断为「前 120 字符…(共 N 字节)」；容器递归上限 4 层，超出以占位标记截断；单值与整体序列化各限 2KB，整体超限时按 key 字典序稳定裁剪并说明省略字段数；不可解析为非对象 JSON 时返回空对象（fail-closed）。
  - 仅详情投影输出，**列表投影不含该字段**；原始 `payload` 仍绝不外发。

- **审批 timeline 撤回事件误标为 `approved`**：撤回路径在服务层只写 `finished_at`、不写 `decided_at` / `decider`，旧逻辑以 `decided_at` 是否非空作为决策事件判据，导致撤回时决策事件整条消失、其余状态则一律渲染成 approved。现按状态推导决策事件 type（withdrawn / rejected / approved），撤回以 `finished_at` 作为决策时刻、actor 取申请人本人（撤回人即申请者），且终态与决策事件同型时不再重复出条目。

- **范围与执行结果**：修正命令历史与统计按命名空间查询的口径，以及同名服务器在标签、排空与归属操作中的目标选择。补齐文件同步命令队列装配，反向抓取取消与审计同事务完成。旧 MCP 流水兼容新增的执行关联字段。

- **配置热重载订阅：异常不再逃逸出 `pump()`**：`agent-kit` 的订阅句柄由下游在既有 tick / 心跳里周期调用，但底层注册与重放原先在 `try` 之外，旧 agent jar 抛 `NoSuchMethodError` 或下游插件回调抛异常都会打断下游 tick，违背「fail-static 不阻断玩家进服」。现整体兜 `Throwable`，单插件异常不再影响宿主。
- **配置热重载订阅：基线不再因重放失败而永久丢失**：原实现先置位「已绑定」再重放，重放抛异常或前缀过滤后零匹配时，后续 `pump()` 会命中守卫直接返回，基线永不补发且句柄不会自我修复。现引入独立的重放完成标记，重放失败保留重试机会；同时加 3 次上限，避免下游持续异常时以 tick 频率反复冲击。
- **配置热重载订阅：重放快照改为双读校验**：`dataIds()` 与 `effectiveMd5()` 分属两个对象、无共享快照，两次读取之间若发生提交，会给下游一个「旧内容 + 新 md5」的错配快照，导致后续真正的变更被误判为已加载而漏掉一次重载。现按 md5 → dataIds → md5 读取，两次不一致即放弃本轮重放。
- **周期配置同步：记录插件重载失败明细**：该路径此前丢弃派发报告，插件重载失败完全不可见（规格 `delivery-reload-ack` 要求「记录明细后仍返回 true」）。现记录失败摘要，返回值仍为 true 以保持同步循环不中断。
- **审计流水：来源 IP 归一化并截断到列宽**：MCP 入口直接取 `X-Forwarded-For` 首段且无长度上限，超长值写入 `varchar(45)` 会在 MySQL strict 模式触发 1406，而该错误对日表写入通道是确定性失败——重试耗尽后**整批审计流水被丢弃**。现入口解析为规范 IP（去掉端口 / 方括号），非 IP 脏值剔除控制字符并截断到列宽。
- **配置校验：补 `auth.token-ttl-sec` 范围检查**：此前完全无校验，配 `0` 或负数会让令牌签发即过期（登录成功但下一次请求即 401，极难排查），超大值会在换算 `time.Duration` 时溢出为负。现要求为正且不超过 30 天。

### 文档

- **修复 ADR 状态标注与失效引用**：`ADR-0022` 标注其 Redis 名册实现与「否决 HTTP 端点」的备选方案已被 `ADR-0063` 取代（现行实现恰是被否决的那条路）；`ADR-0011` 标注决策 3 已被 `ADR-0095` 推翻（此前只有 0095 单向可查）。补 `docs/adr/README.md` 缺失的 0095、0096 两行，并修正 7 处指向不存在文件或路径少级的引用。

## 1.6.0（2026-10-28）

### 新增

- **子服关闭后按区回退大厅 + 登录池随机（FR-282）**：玩家已在子服内游玩时该服关闭/崩溃，此前会被直接断开回登录界面。根因在 BungeeCord 侧：`DownstreamBridge.disconnected()` 走 `updateAndGetNextServer()`，取 `listener.getServerPriority()` 建队列并**跳过当前服**——线上两个 listener 的 priorities 都只有 `[lobby-1]`，玩家在 `lobby-1` 上时唯一候选被跳过、队列为空，回退失败即断开；且 BC 的 priorities 只有顺序没有随机，还挂在 listener 上拿不到 zone 感知。
  - **三级回退优先级**：① 同区大厅（原所在服所属 zone 内、属 LobbyCluster 且可调度的成员）→ ② 全局登录池（跨区 LobbyCluster，按健康分最高 → 占用最低 → 同分随机）→ ③ 两级都无命中则**交还原生处理**：踢人路径不取消事件，BungeeCord 按原生行为断开玩家（本能力未加剧）；崩溃路径不改写 `target`，沿用原生回退目标。硬约束是「本能力**不新增**断线原因」，而非「保证任何情况下都不掉线」——踢人路径本来就会断线，无法也不会替 BC 兜住。
  - **同时接管两条断开路径（源码取证 `DownstreamBridge`）**：子服**主动踢人**走 `handle(Kick)` → `ServerKickEvent`；子服**进程消失/崩溃**走 `disconnected()`，**根本不产生 `ServerKickEvent`**——只接前者会漏掉玩家最常遇到的「整台子服挂掉」。后者由 BungeeCord 自己发起 `connectNow(def, SERVER_DOWN_REDIRECT)`，故改为在该跳转的 `ServerConnectEvent` 上接管。
  - **走公开 `ServerConnectEvent.setTarget` 重定向，不用内部 API/反射**：两条路径最终都收敛到该事件（崩溃走 `SERVER_DOWN_REDIRECT`、踢人走 `KICK_REDIRECT`），事件 `target` 可写，替换即可。内部 `ServerConnection.setObsolete(true)` 虽能实现同样效果，但依赖非公开契约、升级即碎，明确不采用。用 `Reason` 过滤还天然排除了主动 `/server`（`COMMAND`）与插件跳转（`PLUGIN`）。
  - **已知边界**：原生回退只在 `priorities` 里还能找到第二个候选时才发起跳转；若只配了玩家当前那台，BungeeCord 直接断开且不产生事件，本能力无从接管。故要求 `priorities` 覆盖全部大厅服（与多大厅容灾惯例一致），该场景兜底为原生断开，不比现状更差。
  - 连接阶段的失败仍交给 BC 自身重试链，接管会与原生逻辑重复。
  - **fail-static**：候选快照缺失、`pool.ready=false`、router/directory 未装配时一律不取消事件，不阻断玩家。
  - **随机源可注入**：并列候选的选取走可注入的 `randomIndex`，单测可确定性验证，运行期用 `Random.nextInt`。
  - 实现落 `agent-core` 的 `ReconnectRouter`（纯逻辑，只读内存快照，不做网络/磁盘/平台调用，不违反 ADR-0017 决策与执行分离）+ `agent-bungee` 的 `BungeeReconnectListener`（`ServerKickEvent` 设 `cancelServer`，`ServerConnectEvent` 替换 `target`）。规格见 [subserver-close-reconnect-fallback](docs/specs/subserver-close-reconnect-fallback.md)。
  - 另把「接哪些事件、何时不干预」抽为 `ReconnectDispatch` 决策层（只吃事件枚举与字符串，不依赖需代理实例的平台对象），并**首次为 `agent-bungee` 引入测试源集**：25 个单测覆盖回退决策范围、回退事件写入层（含 `cancelServer`/`isCancelled` 必须成对设置）与首次入服路由的旁路边界，平台对象用手写替身构造，全程不引入 mock 框架与反射。
- **E2E 接入 mc-testkit bot 编排（FR-283）**：Beacon 的 E2E 此前只声明 `serve` 拓扑（起服务端供人手测），**从未用过 `scenario` + `bot`**，也没有多后端拓扑先例——而「子服关闭后玩家被送回大厅」是玩家连接行为，纯服务端断言无法覆盖。
  - 新增 `reconnect-bot/` 机器人项目，内核依赖 npm 包 **`@wcpe/mc-testkit-bot`**（WCPE 私有源，经 `.npmrc` 作用域映射解析），**不复制内核源码**（ADR-0014 取代 ADR-0002）。
  - 新增三后端 + 代理的集群场景 `reconnect`：`game` 声明在最前（代理 priorities 按声明顺序取首个可用后端，bot 须先落在业务子服才能把它关掉）。
  - 桩侧 `ReconnectE2EProbe` 按 mc-testkit §3.6 契约**原子写结果文件**（`status` / `message`），路径取编排下发的 `MC_TESTKIT_E2E_RESULT_FILE`；仅在 `reconnect` 场景判定，`serve` 手测场景一律空闲。
  - 平台 API 经 `compileOnly(org.spigotmc:spigot-api:1.16.5-R0.1-SNAPSHOT)` 引入（选 1.16.5 而非 1.20.x：本模块编译目标是 JVM 8，paper-api 1.20.4 要求 JVM 17+ 会被 Gradle 兼容性校验拒绝），并把 `org.spigotmc` 加入 WCPE 私仓的 group 白名单。
  - 真机结果：bot 进 `game` → 该服关闭 → 经代理回退 → 落 `lobby-2`，结果文件 `status=PASS`。

### 变更

- **拆出入口大厅与共享游戏池，并在门面暴露两池能力（FR-281）**：`LobbyCluster` 从 FR-199 起只有一个用途——BC 首次落脚时挑一台等待大厅。但下游业务把它当成「跨区共享的游戏服池」复用，两种语义撞在一个池里：BC 落脚只按成员集合过滤、没有字段能区分「等待大厅」与「游戏服」，末段还是按分数 + 负载 + 随机取一台。**若为业务把 game 服放进池，玩家从 BC 进来就会被直接丢进游戏服**；反过来只放入口服，业务的共享池派房又会选中入口服来跑游戏房。这不是配置问题，是模型缺一层，故拆成两个池，决策见 [ADR-0096](docs/adr/0096-split-lobby-cluster-and-shared-game-pool.md)，规格见 [shared-game-pool-scheduling](docs/specs/shared-game-pool-scheduling.md)。
  - **两个池各自 namespace 唯一，`Server` 归属四选一互斥**：`LobbyCluster`（入口大厅，`Server.LobbyClusterID`）与新表 `SharedPool`（共享游戏池，`Server.SharedPoolID`）并列；`ZoneID` / `LobbyClusterID` / `SharedPoolID` 同时置两个返回 `409 SERVER_PLACEMENT_CONFLICT`。**成员集合因此天然不重叠**——「玩家不会被丢进游戏服」从运维约定变成机制保证，由 `TestFR281SharedPoolCandidatesDoNotLeakIntoLobby` 与 `TestFR281ServerPlacementIsExclusiveAcrossThreePools` 锁住。
  - **调度作用域新增 `shared_pool`**：与 `lobby` 并列，两档都要求 zone 为空；候选快照新增 `shared` 段（与 `lobby` 段各自独立解析与落盘）；`GET /admin/v2/shared-pools` 与 `{id}` 提供摘要与成员分页。
  - **门面新增 8 条 `default` 方法**：入口大厅 4 条（`acquireCandidateInLobby` / `candidatesInLobby`）+ 共享游戏池 4 条（`acquireCandidateInSharedPool` / `candidatesInSharedPool`）。既有签名**一字未改**，agent-api 仍是纯 Java 8、零三方依赖，老实现不重写也能编译。缺省实现**失败关闭**（抛 `UnsupportedOperationException`），不返回空表、不忽略作用域。
  - **三处口径严格分开**：本帧没有该池模型 ⇒ 读候选**抛 `IllegalStateException`**（当前状态、可重试），绝不返回空表冒充"池里没有机器"；池在而确实没有可调度成员 ⇒ 返回空表（稳定事实）；控制面 4xx ⇒ 取候选归 `UNAVAILABLE` 并原样带出对端码（池档的"问到了"只有 200 一条路），不读成"确实没有候选"。
  - **fail-static 与 zone 档同一套实现**：控制面不可达时用本地快照的对应池段决策，收窄 / 排序 / 三态判定与小区档共用同一个纯函数（`CandidatePool` 把两池差异收成数据）；`CHOSEN` 时 `CandidateView.zone()` 为**空串**（池成员不属于任何小区）；`healthOf` 依次覆盖所在小区、入口大厅池与共享游戏池（此前池成员的 `healthOf` 恒为 null）。
  - **降级补报的边界**：池决策没有 zone，而 `report-local` 的校验要求 zone 非空（空 zone 回 400，刷新循环会把整批退回队列、堵住后续所有小区档补报），故池档降级决策不入补报队列，日志留痕；要可查则应由控制面侧给显式 `scope` 标记，本次不越界。
  - **告警角色新增 `shared_pool`**：与 `lobby` 分级相同（都是玩家链路关键节点），但角色分开——把共享池故障标成「大厅故障」会把运维引向错误的排查方向。
  - **BC 首次落脚链路一行未改**：`InitialLobbyRouter` 继续只读 `lobby` 段与 `lobbyClusterMember()`，拆池对它是纯收益（池里不再混入游戏服）。
  - **门禁配套**：detekt `TooManyFunctions` 增 `ignoreOverridden`——契约实现类的 override 数量由上游接口决定，不是本类复杂度信号；`SchedulingCache` 已逼近阈值，故池段读写按 `PoolSection` 参数化而非各写一套同构方法。

## 1.5.0（2026-10-24）

### 新增

- **agent 配置热重载（FR-278）**：重载超时与并发位此前写死在启动参数里。现两者均可在运行期修改，且**改并发不丢在途任务**。
  - **改超时不重建池**：只更新超时预算（`AtomicLong`），下一次派发即按新值判定，不打断在途任务。
  - **改并发位优雅退役**：新池接管后续派发，旧池用 `shutdown()`（**不是 `shutdownNow()`**）停新提交、已排队与在跑的跑完，并持有到 `close()` 才中断——「改并发」不表现为任务失败。停机语义与热重载语义刻意分离。
  - **不抖动**：值与当前一致时不重建（每次换池都要起一批新线程，无谓抖动没有收益）；非法值（非整数 / 越界）保留旧值并告警，**不静默套用默认**。
  - **测试**：热更新链路以单测钉住「运行期真的生效」——此前该结论被托付给真机 e2e，缺单测覆盖。

- **控制面下发 agent 运行参数（FR-277）**：agent 的运行参数此前只能改本地 `config.yml` 再重启。现控制面可按作用域下发，agent 每 30 秒拉取一次（`GET /beacon/v2/agent/settings`）并落盘 `pushed-config.json`。
  - **断连仍生效**：缓存带 `formatVersion`，本轮取不到下发值时沿用缓存，**不退回代码默认**；下发项被删除时按「`config.yml` → 代码默认」逐级回退，并在日志中写明「已被撤销，回落到本地配置」。
  - **降级不启动失败**：缓存不可读 / 内容损坏 / 格式版本不支持三态分别归类，降级到本地配置并**按原因去重告警**（同一原因只报一次，不每轮刷屏），agent 照常启动。
  - **危险键走审批**：`override.command-whitelist` 等高危键的提交整单转审批，接口返回 **202** 票据且**库内零变更**，落库只发生在审批通过后的执行阶段；执行时校验基线未被并发改动，不符即整批拒绝而不覆盖。不含高危键的提交仍是原有 **200 直写**，响应体逐字不变。
  - **禁区键不可下发**：接入目标、凭据与 `identity.*` 在申请阶段即被拒（400 `AGENT_SETTING_KEY_FORBIDDEN`）且不产生票据——避免控制面被攻破后反过来接管被管理端；拉取侧另有剔除与审计作为双保险。
  - **加性演进**：老 agent 不调该端点故无感知，服务端对未知键照发、agent 侧放行未知键。

- **agent 零配置接入（FR-276）**：agent 此前必须在 `config.yml` 里手填控制面地址与 namespace token，凭据又与 `identity.yml` 混在一起——全新安装且配置全空时会不停地刷 ERROR 并进入无限重连，让人误以为「没配置」就是「配错了」。现新增 `/beacon join <控制面地址> <令牌>` 命令式接入：写入凭据文件后立即接入，随后在 Web 待确认列表中批准转 active。
  - **未接入 ≠ 配置错误**：`endpoints` 与 `bootstrapToken` 皆空时降为一条 INFO 提示并**不进入重连循环**，也不向控制面预建 pending 身份；直接配好 `config.yml` 的旧用法行为逐字不变。
  - **身份标识单一真源**：解析顺序为「凭据文件 > 旧 `identity.yml`（一次性迁移）> 新生成」，三者不会分裂成两套互不同步的 ID；旧 `identity.yml` 迁移后**保留不删**以便回滚，凭据文件不可读时先备份 `.corrupt-<时间戳>` 再迁移。
  - **凭据独立成文件**：token 只写入 `agent-credentials.json`，**不进 `config.yml`、也不进 `identity.yml`**——后者仅承载 `format-version` / `identity-id` / `created-at`。文件权限尽力收紧到 0600（创建时即用属主读写属性，写后 chmod 兜底，原子写经临时文件 + `move`），平台不支持 Posix 时降级但**显式告警一次**，不静默。
  - **已绑定实例拒绝重复接入**：守卫读凭据里的 `binding` 字段，非空即拒绝，防止一台服在控制面上对应两个身份；binding 由控制面确认归属时写回，解绑/否决时清空——不清空会永久挡住自助恢复，故两侧均有落地路径。

- **接入待确认列表带 token 标识（FR-279）**：`/servers` 的「注册待确认」抽屉此前只有服务器 ID / 类型 / 状态 / 操作，运维无法分辨「这条待确认请求是用哪个接入 token 递交的」——尤其顶栏环境选「全部」时，来自不同 namespace 的待确认请求在列表里完全看不出归属。现每条待确认行在服务器 ID 下方副标题处显示 **token 指纹**（形如「token 指纹 1a2b3c4d」），身份详情抽屉同步给出同一事实。
  - **只下发不可逆短标识，不动落盘**：取值由 `namespace.access_token_hash` 二次摘要截取 8 位小写 hex，**不新增任何数据库字段、不存 token 前缀明文**——token 明文仍只在创建 / 轮换响应返回一次，`access_token_hash` 仍是唯一的落盘凭据事实。指纹既不能反推 token，也不能用于认证。
  - **语义诚实**：同 token 恒得同一指纹（同 namespace 的多条身份一致，据此可确认「同一凭据接入」），跨 namespace 必然不同；token 轮换后指纹随之改变，界面不会继续显示已失效凭据的旧标识；未签发 token 的旧 namespace 服务端返回 `null`，界面显示「token 指纹未提供」而非伪造值。
  - **加性演进**：`GET /admin/v2/agent-identities` 与详情响应新增 `tokenFingerprint`（契约里为可选字段），不认该字段的旧前端照旧工作；接口与规格同步见 [API](docs/API.md)、[v2-agent-identity](docs/specs/v2-agent-identity.md) §5.2。

- **适配手机屏幕的页眉响应式**：页眉此前只有汉堡按钮一处响应式规则，环境/命名空间选择器、状态点、右侧工具区均无收缩策略，实测在 375px 视口下需要 841px 宽度（溢出 466px，接近屏宽一倍）。现按断点逐项收敛，11 个视口（320 / 375 / 390 / 414 / 430 / 640 / 768 / 1023 / 1024 / 1280 / 1440）实测页眉溢出与文档横向溢出均为 0。
  - **元素分档**：汉堡 `<768` 出现；控制面状态在 `<1280` 只留圆点、文字隐藏；命名空间选择器 `<640` 与合并菜单共处（见下条）；语言切换从 `640` 起恢复（属硬功能，不因屏幕小而消失）；刷新按钮仅 `1024` 起显示，小屏可下拉整页刷新。
  - **小屏合并菜单**：`<640` 时环境与命名空间合并为单个下拉菜单（菜单内分组），解决此前命名空间选择器整体隐藏导致**手机无法改选命名空间**的问题。
  - **内边距与间距单调递增**：修正 `sm:px-4 md:px-3 lg:px-4` 这类"断点间反复"的写法，避免中等宽度反而比窄屏更紧。

- **PageHeader 页头范式**：新增共享页头组件 `packages/ui` → `PageHeader`，为内容页提供统一的大标题 + 描述 + 动作区结构。页面身份由该组件承担，壳层不再放面包屑（`breadcrumb.tsx` 随之删除）；交付域各页与审批页已统一使用。

- **交付域空态引导**：新增共享空态框架 `empty-guide-frame.tsx`，资产 / 配置 / 交付历史 / 变更单四类页面复用同一标题与说明布局，动作区仍由各页自定义，避免结构调整需四处重复修改。

- **KPI 数值更新被看得见（数值跳动）**：KPI 卡片数值此前是硬替换——仪表盘、审计、命令观测、服务器、告警事件与服务分析的数值随轮询变化，用户看不出刚刚更新过。现 `KpiCard` **默认开启数值跳动**：`value` 传字符串时按前后值变化播放一次，传 `ReactNode` 时无法比较前值、自动降级为不跳动，因此既有卡片无需逐个改造即获得该效果。
  - **动画原语下沉设计系统**：`JumpValue` 移入 `@beacon/ui` 并以 `--animate-*` 主题变量注册（自动生成工具类，`ui-wiki` 组件演示可复用并已登记），`prefers-reduced-motion` 下降级为只变色不缩放。
  - **`/system` 自有点位一并接入**：控制面健康页使用自有 `Metric` 组件、不经过 `KpiCard`，故单独接入跳动，并处理复合节点形态（如堆内存由两段文本拼成「7 MB / 18 MB」），避免因值不是字符串而被静默跳过。

- **首屏加载骨架补齐**：服务器资产、区服结构树、拓扑画布、大厅集群与系统版本此前首屏加载期显示空白或裸文字（10 个页面完全没有任何 loading 处理）。现统一接入既有骨架组件；另修正仪表盘健康概览「有查询却直接读 `query.data`」——加载期既渲染空内容又缺字段保护。骨架只在首屏替换内容，有缓存的后台重新获取不闪白；空态与错误态的优先级保持不变。
  - **表格加载只换数据行**：`DataTable` 新增 `loading` 属性——表头与列宽原地保留、仅 `<tbody>` 换成骨架行，供首屏等显式加载场景使用，避免连结构一起重画导致加载完成后的跳动。

- **表单加载骨架 `FormSkeleton`**：设置项与健康权重表单加载期原先误用表格骨架，等宽列会把「短标签 + 长输入」画成两列格子，加载完成后跳动明显。现改为标签 + 输入框形状的占位，`ui-wiki` 已登记。

- **配置订阅支持按路径前缀过滤（`agent-api` / `agent-kit`，加性）**：此前插件订阅配置变更后，**任何一个** dataId 变更都会把它唤醒——多插件共存时，别人发布配置也会让本插件跑一趟重载回调，既浪费又给出错机会（插件若在无关回调里返 `failed` 会把整批交付打挂，文档已补纪律）。现允许只订阅自己目录：
  - **`EffectiveConfig.onChange(pathPrefix, listener)`**：仅当本次变更中存在以该前缀开头的 dataId 时才回调，回调集合也只含匹配项；前缀 `null`/空串等于不过滤。以 `default` 方法提供，**老签名 `onChange(listener)` 与既有实现零改动**（未实现过滤的旧 agent 退化为不过滤，无正确性风险）。匹配规则收口在 `DataIdPrefix`，core 的派发与 kit 的重放共用同一份，避免「真变更按 A 规则、重放按 B 规则」的漂移。
  - **`BeaconAccess.subscribeConfig(pathPrefix, listener)`**：kit 便捷层等价入口；前缀随 `BeaconSubscription` 保存，`pump()` 补注册与**注册即重放**都按它裁剪（重放零匹配则不回调，不拿空基线打扰下游）。无前缀订阅行为完全不变，且仍走单参注册——避免新插件跑到旧 agent jar 上触发 `NoSuchMethodError`。
  - **过滤在调用前生效**：被过滤掉的监听器既不执行、也**不进 `ConfigReloadReport.outcomes`**（它没跑过，不该凭空多出一条成功或失败记录）。逐监听器隔离与超时机制不变。
  - **测试**：`agent-core` 新增 `EffectiveConfigViewPrefixFilterTest` 10 例（命中 / 不命中不调用 / 空前缀不过滤 / 零变更仍回调 / 混用 / outcomes 不含被跳过者 / 命中后仍隔离与超时 / 上报式监听器 / 注销），`agent-kit` 新增 5 例（只重放匹配项、零匹配不重放、`pump()` 补注册不丢前缀、无前缀仍全量且走单参、前缀规则本身）。

- **交付重载回执传导与失败告警（FR-274 / FR-275）**：`hot_reload` 此前只要「文件落盘 + 通知派发完成」就回执 success，插件重载失败完全不可见（面板绿、无告警）。现补齐全链路：
  - **逐监听器隔离**：`EffectiveConfigView.fireChanged` 由裸 `for` 改为逐监听器 `try/catch(Throwable)`，一个插件抛异常不再让其余插件收不到通知。
  - **结果上报契约**：`agent-api` 新增 `ConfigReloadResult`（ok/failed + reason + appliedMd5/appliedVersion/appliedCount）与 `ReportingConfigChangeListener`（`extends ConfigChangeListener` + default 桥接，老插件零改动）。
  - **逐监听器可配超时**：`AgentSettings.configReloadTimeoutMs`（默认 0=内联无超时），超时按失败计并指明插件；线程池为守护线程，不阻止 JVM 退出。
  - **平台壳返回报告而非抛异常**：`PlatformAdapter.publishConfigChanged` 改返回 `ConfigReloadReport`——因周期同步路径（`ConfigApplier.apply`）也调该入口，抛异常会打断同步循环。
  - **一票否决（目标级）**：交付路径读报告，**任一插件失败即整个目标 `failed`**，不得降级为「仅告警、仍判 `activated`」；回执 `error` 仍如实携带「文件已落盘（本单变更已生效于磁盘），仅配置变更通知失败」前缀与逐插件明细。此处「部分成功」**仅指 failed 回执保留已落盘事实**（真实变更计数、备份标记、`reload` 段同存于该目标行），**不是**目标级或批次级的半成功。
  - **停批（批次级，非本 FR 新增）**：目标 `failed` 后由**既有**失败率 / 健康恶化熔断停推后续批次（阈值为 0 时关闭，单个目标失败**不会**立即停批，同批其余目标照常执行）。该机制早于本 FR，本 FR 只是触发它，故其验证归属编排引擎既有测试。
  - **回执与落库**：回执报文加性新增 `reload` 段；`change_target.reload_report`（TEXT，禁 JSON 列类型）在失败与成功路径都落库，供核对「回执成功但版本不符」。
  - **失败告警**：目标落 `failed` 时扇出 `publish-fail`（复用预留枚举），复用健康告警同一套 Dispatcher；**刻意不纳入 FR-232 收敛**——交付失败逐条可见、逐条处置。`alert.Alert` 加性扩展 `Type`/`Message`/`Detail`，健康路径行为不变。
  - **测试**：agent-core 749 例、service 新增 4 例、alert 域新增 2 例、告警接线 3 例，全绿；`go build ./...` 与 `go vet` 通过。

- **MCP 交付只读工具集（FR-245）**：交付域此前是全部领域中 MCP 覆盖度最低的一个——HTTP 面 21 项操作只暴露 6 项，且**全部是「创建审批申请」的写操作、只读侧为 0**：机器主体拿不到变更单号、看不见状态、发现问题也没有可读的止血依据，等于「盲写」。现补齐只读侧六个工具 `beacon.delivery.order.list` / `.order.get` / `.targets.list` / `.impact.get` / `.observe.get` / `.events.list`（`low` 风险、`observer` 与 `automation` 共用），语义与 `/admin/v2/change-orders` 系列读端点逐一对齐。规格见 [delivery-mcp-tools](docs/specs/delivery-mcp-tools.md)。
  - **返回一律有界投影**：列表强制分页、`order.get` 只回摘要字段与 `targetCounts` / `rollbackCounts` 计数（**不回**逐文件清单与批次明细）、`targets.list` / `impact.get` 逐目标分页、观察窗与事件沿用 HTTP 端点的有界条数；输出键名沿用既有 HTTP 视图字段名，不自造键名。
  - **跨 namespace 拒绝**：除 `order.list`（`namespaceId` 为字符串形式的数值 ID 且必填——列表按 namespace 定位）外，另外五个工具由 `orderId` 定位。观测范围参数（`envId` / `namespaceId`，均为字符串形式的数值 ID，传整数会被协议层按 schema 拒绝）是**调用者声明的收窄条件**、缺省即其可观测的全量范围（与告警处置同口径），服务端按单所属 namespace 判归属；范围外与不存在**共用同一条拒绝文案**（不泄露范围外单是否存在）。
  - **门禁**：六个工具全部登记 `mcpToolCatalog`（`low`、`OperationKind` 留空、**不带 `AutomationOnly`**——该标记的真实语义是「仅 automation 可发现」，挂上即令 observer 不可见），走 `mcpAddTool` 唯一注册入口，既有覆盖测试自动守护新增项。
  - **测试**：两 profile 可见性（清单与真实注册两侧）、投影有界断言（逐字段键集合精确比对）与全链路可读 + 跨 namespace `orderId` 拒绝的负向用例。

- **交付审批票据与 MCP 审批视图扩字段（FR-249）**：机器主体（AI）提交交付申请后只能拿到 `{approvalRequestId,status,operation}`——既不知道申请的是哪张变更单、也看不到影响面；申请被驳回或执行失败时同样只有状态，无从判断"为什么没成"。现按 [delivery-mcp-tools](docs/specs/delivery-mcp-tools.md) §3.6 补齐两侧契约。
  - **票据补归属与影响面**：六类交付申请入口（提交 / 草稿删除 / 继续 / 批次确认 / 整单回滚 / 结束回滚）的 `202` 票据新增 `orderId` 与 `impactSummary` 对象 `{targetCount,batchCount,payloadFiles,payloadConfigs}`。摘要在**创建申请那一刻即时统计**（只读当前落库的 targets / batches / items 行，`file_diff` 与 `config_change` 分计），draft 阶段目标与批次尚未固化故两项为 0，计数为 0 时保留 0 而不省略键；**不写入冻结 payload**、不随后续推进漂移。
  - **两侧同名同源**：HTTP 面直出结构体（既有键 `operationKey`）、MCP 侧投影（既有键 `operation`），两侧键名现状都不变，只同步新增后两键——MCP 投影不同步补键的话，AI 永远看不到归属单号。
  - **审批视图拆两档**：`beacon.approvals.own.list` 保持轻量并补截断后的 `failureSummary` 与 `finishedAt`（列表一次可能回多行，故按 200 字符截断）；`own.get` 在轻量档之上补完整失败摘要、`rejectReason`、`decisionReason`、`approvedBy` 与 `decidedAt` / `approvedAt` / `executedAt` / `finishedAt` 四个时间点（有值即返、不组装数组）；`withdraw` / `approve` / `reject` 沿用轻量档。两档都**不投影**审批申请的 `impactSummary` / `safeSummary` 文本列——避免与票据的对象键同名两型。
  - **隔离不变**：机器主体仍只可见自己创建的申请（服务端强制注入 `RequesterType` / `RequesterID`），新增负向用例锁定他人申请在列表不可见、详情一律拒绝且与"不存在"同形。
  - **测试**：六类申请点逐类断言 `orderId` 与四项计数，并断言计数**未进**冻结 payload；MCP 协议路径实测 `beacon.delivery.order.submit` 的结构化输出带两键；列表 / 详情字段集合逐键锁定（含两档字段数）与主体隔离负向用例。

- **MCP 交付组单与止损工具（FR-246 / FR-247）**：只读侧补齐（FR-245）后，交付域机器主体仍**建不了单、也止不了血**——HTTP 面 21 项操作里最常用的组单与止损只对人类管理台开放，AI 发现问题后没有任何处置手段。现补上五个**直接执行**（不创建审批票据）的工具，语义与 `/admin/v2/change-orders` 系列端点逐一对齐：组单三项 `beacon.delivery.order.create` / `.order.update` / `.order.diff-scan`（`low`）、止损两项 `beacon.delivery.order.pause` / `.order.cancel`（`high`）。规格见 [delivery-mcp-tools](docs/specs/delivery-mcp-tools.md) §3.3 / §3.4。
  - **组单一次成型**：`create` 可携带 `configChanges`，配置项与单在同一事务内落库（任一配置项非法则整单不落）；未提供即纯文件单。`update` 支持 `configChanges` 整组替换（传空数组即清空）。显式传入空 `batchSizes` 不会被当成「未提供」静默忽略，而是原样交给领域层拒绝（`batchSizes 不能为空`）——否则客户端以为改成了零批次、实际沿用默认值，成功与失败都看不出来。`diff-scan` 只回**计数聚合** `{add,update,delete,total,snapshotAt}`——逐文件明细在大单（上千差异项）下会撑爆返回体，明细仍走 HTTP 面。
  - **止损直执**：`pause` 把 `rolling` 打成 `paused(manual)` 且不打断在途目标；`cancel` 把 `rolling` / `paused` 打成 `cancelled`，`reason` **必填**（与 HTTP 面一致）并入审计与单据。两项均为可逆操作（可 resume / 可回滚），故取 `high` 而非 `low`。
  - **观测范围与只读工具同源**：建单必须落在调用者可观测的 namespace 内；其余四项按单所属 namespace 判归属，**跨 namespace 的 `orderId` 与不存在的单共用同一条拒绝文案**（不把范围校验变成存在性探针）。
  - **门禁**：五项全部登记 `mcpToolCatalog`（组单 `low` / 止损 `high`、均带 `AutomationOnly`、`OperationKind` 留空），走 `mcpAddTool` 唯一注册入口；`observer` 一个都不可见。
  - **测试**：目录等级与可见性、真实注册路径、一次成型（含非法配置项整单回滚）、差异扫描计数聚合、暂停/终止真效果与审计、拒绝文案逐条断言、跨 namespace 与不存在同文案。

- **交付系工具的拒绝理由透出（FR-248）**：交付系工具（六项既有申请类 + FR-246 / FR-247 的五项直执工具）被拒时此前**一律回硬编码文案并丢弃领域错误**，AI 只能得知「被拒了」而不知为何——而状态不允许、缺模板源、无目标、缺原因这几类的处置方向完全不同（等状态 / 补源 / 改 selector / 补参数）。现改为回**可区分的中文原因**，与告警域先例对齐。
  - **一处常量表**：领域错误码 → 稳定短语集中在 `mcpDeliveryRejectedReasons`（覆盖规格 §3.5 全部 16 个错误码，含大写的 `FORBIDDEN` 与 `not_creator`，另含交付域自身产出的 `missing_reason`）；code 取自既有真源（多数直接用 `apperr` 定义，改名即编译失败），短语不随领域内部措辞漂移。`illegal_state` 额外拼上**当前状态与目标动作**（如 `当前状态不允许该操作：当前状态 rolling 不允许 编辑`），便于直接定位卡点。
  - **不回空文案**：未列入表的错误沿用领域错误自带的中文说明（已按 [ADR-0057](docs/adr/0057-surface-desensitized-errors.md) 脱敏），非领域错误（存储层等）回统一兜底文案，不透传内部细节。
  - **测试**：逐错误码断言表内条目与映射结果（并断言表条目数精确匹配，防止静默增删）、兜底三条路径（领域说明 / 空说明 / 非领域错误）、以及经真实拒绝路径的逐工具文案断言。

- **交付 MCP 工具的入参与审计口径收口**：`beacon.delivery.order.resume` 的 `mode` 明确枚举并在输入 schema 里带上字段描述（`retry_failed` / `skip_failed`，越界在调用领域层之前即拒）；`beacon.delivery.rollback.finish` **移除 `reason` 入参**——HTTP 面与 service 都不接受调用方原因（申请原因固定为「结束交付回滚」且已进冻结 payload），此前声明该字段却静默丢弃，会让 AI 误以为原因已生效；`beacon.delivery.order.delete` 改用**独立入参类型**（与 `order.submit` 解耦，避免任一方字段变更改到另一方的对外契约）；机器主体经 MCP 调用交付工具时，审计来源地址统一记 **`mcp`**（表达来源类别而非 IP，人类管理台仍记真实地址）。

- **变更单详情单服级状态墙与审批进度视图（FR-254 / FR-255）**：交付执行期一直是「黑箱」——详情页只有批次级的进度条与「回滚中」计数，**逐台状态与失败原因全站没有一处渲染**（`ChangeTarget.error` / `rollbackError` 在代码里从未被消费）；提审之后同样断线，详情页看不到申请批到什么程度、被谁驳回、为什么没过。
  - **单服级状态墙**：详情页「灰度批次」Tab 接入既有 `GET /change-orders/{id}/targets`（此前仅历史页在用），逐台展示正推状态、回滚状态、失败原因、回滚失败原因与备份标记，并给出汇总行；执行中（灰度中 / 已暂停 / 回滚中）5s 自动刷新，终态不轮询。「哪台到哪一步、哪台失败为什么」一眼可见。汇总行口径分两层以免误读：总台数取接口 `total`（全单），失败 / 回滚失败计数只覆盖当前页、故文案显式标「本页 M 台失败」（列表分页 20 台一页）。
  - **审批进度视图**：详情页新增审批进度卡，展示本单关联的统一审批申请（状态 / 审批人 / 申请原因 / 驳回理由 / 更新时间）与逐条深链。**读法是按单号反查**——变更单表不落 `approval_request_id`（真机详情响应不带申请号，此前详情页那个依赖 `approvalRequestId` 的「查看统一审批」链接在真机上永不渲染），故按 `keyword=<单号>` 查审批列表再按 `resourceType`/`resourceId` 精确过滤，避免同号异类资源被误挂。
    - **截断与空命中的口径分开**：每单最多列最近 5 条，超出提示「本单共 N 条申请」（本地精确过滤后的条数，准确）；接口无按资源过滤的参数、只按单号关键词拉一页，故当响应 `total` 大于本页条数时另提示「审批中心按该单号命中 N 条记录，可能还有未展示的申请」——**不把关键词命中数冒充成本单申请数**。本页没有本单申请但服务端还有下一页时，卡片给「可能分页在后，去审批中心查看」而**不静默隐藏**（用户否则无法区分「本单没有申请」与「申请在下一页」）。

- **变更单进度事件 SSE 实时推送（FR-256）**：`GET /admin/v2/change-orders/{id}/events` 早已支持 `Accept: text/event-stream` 内容协商，但前端只把同一端点当**一次性数组**用（5s 轮询），实时通道从未被消费。现改为：优先建立 SSE 连接（`fetch` + `ReadableStream` 手工读帧并解析 `event` / `data` 帧与 `: keepalive` 保活注释），事件到达即并入时间线；**连接失败或流结束自动回退 5s 轮询**，界面标注当前处于「实时推送中」还是「轮询刷新中（5 秒）」。流内事件与轮询快照按 `seq` 去重合并，断线重连不重复也不丢进度。未使用 `EventSource`：它无法携带 `Authorization` 头，而控制面鉴权只认该头。观察窗 Tab 同接该事件流，事件到达即重取观察数据（断流仍由 5s 轮询兜底）。

- **目标级（子集）回滚（FR-270）**：回滚粒度此前只有**整单**——事故现场常见「某个小区那几台配错了」，却只能把没问题的几十台一起打回，二次事故风险远大于原始故障。现在管理台目标列表可勾选（先按批筛选再勾）发起「回滚选中目标」，MCP `beacon.delivery.order.rollback` 扩 `serverIds` 入参同能力，HTTP 新增 `POST /admin/v2/change-orders/{id}/rollback/targets`。
  - **范围与语义（拍板口径）**：只回滚选中目标的**文件**；**配置版本不回退**且确认弹窗与回滚记录都**明示「配置未回退」**（不是折叠说明）；**单主状态不变**（已完成的单仍是 `completed`），结果落目标级 `rollback_status` / `rollback_error` 与独立动作记录。**全选等价整单回滚**——选中集合覆盖本单全部可回滚目标时执行期回落整单路径（含配置版本回退），审批证据行也会据实改写为整单风险口径，避免审批人按子集的风险预期决策。
  - **越界即整单拒绝**：选中目标必须都曾推送过（`pushed_at` 非空），越界返回 `400 invalid_rollback_target` 且**不部分执行**；申请阶段即预检，避免等到审批通过才发现选错了台。
  - **推进与互斥**：子集回滚不改单主状态，故这些单不会被「按单状态筛」的活动单列表选中——编排器新增一路目标级扫描（按目标是否处于回滚推进态定位单），逐台复用整单回滚同一套下发 / 回执 / 心跳回归判定；扫描**排除 `rolling_back` 单**，与整单回滚互斥，同一目标不会被两条路径同时下发。
  - **MCP 面扩参而非新增工具**：同一 `delivery.rollback` operation、同一 202 票据契约、同一原因与幂等键语义，新增工具会让同一危险动作在目录里出现两个等级与两套拒绝文案；省略 `serverIds` 时行为与改动前**逐字一致**。
  - **测试**：Go 侧夹具规模（2 台单选中 1 台）覆盖「只选中台收到命令、其余不动、单主状态不变、配置版本行数不增」、全选回落整单（配置版本行数确增，证明断言可判别）、越界拒绝零部分落库、子集失败后再发起一次子集回滚各自留痕、交错动作下逐台结果归属正确、在途目标拒绝二次置态、无失败目标的重试被拒；MCP 侧断言 `serverIds` 冻进审批载荷、省略时载荷不含该键；web 侧勾选 → 弹窗明示配置未回退 → 提交 `serverIds` 与幂等键 → 票据反馈，以及**经真实演示模式（不打桩）**走完申请与批准后只有选中台变化。PRD 里「真机 20 台选 3 台」的场景**待真机验**。

- **交付 agent 能力版本守卫（FR-264，落实 [ADR-0069](docs/adr/0069-delivery-data-plane-blob-relay-and-agent-stream-transport.md) 后果段要求）**：ADR 早已要求「控制面须在启动 / 组单时校验目标 agent 能力版本，不对不支持流式交付的旧 agent 下发命令」，但 spec 与代码均无此守卫——旧 agent 会收到它根本执行不了的 `delivery_upload` / `push` / `activate` / `rollback`，表现为命令挂到超时，运维只看到「卡住」、看不到原因。现补上守卫。
  - **判定真源**：`agent_identity.agent_version`（agent 注册自报）与运维新增热改项 `delivery.min-agent-version`（默认 `0.29.0`，即 FR-165 数据面落地版本；**留空即关闭守卫**）逐段数值比较；**未上报版本一律按不支持处理**（fail-closed）。版本串带预发布后缀（`1.4.0-rc.1`）按前导数字段比较，不因后缀误判。
  - **三处挂点**：启动期校验全目标集 + 模板源（不合格即**整单拒绝启动**、一条命令都不建）；推送 / 生效下发前逐台校验（不合格目标就地置 `failed` 并写原因）；回滚下发前校验（落 `rollback_status=failed` + `rollback_error`，不动主状态）。拒绝原因含**实际版本、最低要求与不合格目标清单**，随目标视图透出。
  - **与 ADR-0088 不冲突**：`gracefulShutdownSupported` 是 agent **进程内**对「关服原语是否实现」的自探测（只决定 restart 能否回执 success）；本守卫是**控制面**对「版本是否够新到认识流式交付命令」的前置判定（只决定是否下发）。判定主体与时机均不同，同一台旧 agent 先被本守卫拒、即便侥幸下发也被 agent 侧能力探测拒——双 fail-closed。
  - **默认关闭守卫**（评审 P0）：`delivery.min-agent-version` 出厂默认改为**空串**。守卫是 fail-closed 的（未上报版本一律拒），而 agent 上报串来自 TabooLib `pluginVersion`（Gradle 侧 0.1.0 不生效），形态未经真机核对——拍猜测值作默认等于**上线即全量拒服**（全部目标被拒、首日无任何已批准单能启动）。改为显式配置才启用。
  - **事务安全（实测踩到）**：能力查询复用调用方事务连接。审批适配器在事务内启动变更单，守卫若另开连接，单连接池下会与外层事务**互等死锁**。
  - **测试**：版本比较纯函数穷举（空版本 / 低于 / 等于 / 段数不足 / 预发布后缀 / 下限为空）、启动拒绝且零命令落库、新版 agent 行为不变（命令照常下发、目标不被误伤）、批内单台不合格被拒且原因可读而合格目标不受牵连、下限置空即放行。

- **交付幂等语义收口（FR-263）**：控制面重启后命令重发、agent 重复 push/activate、result 重复回执、blob PUT 重传四类重复此前各自为政——有的靠 CAS 侥幸幂等，有的会重复推进状态、重复产生副作用。波次 A 已在 agent 侧定了「同一条命令只发一条回执」（[ADR-0088](docs/adr/0088-restart-activation-single-receipt-and-shutdown-capability.md)），本条补的是**控制面侧的确定行为**，两端合起来才是完整契约。
  - **命令重发**：新增 `FindActiveByTypeAndOrder`（幂等键 = `namespace × serverId × type × payload.orderId`），推送 / 生效 / 回滚三条下发路径先查后建，命中在途同键命令即**复用不新建**。只看**在途态**是刻意的——已终态的历史命令不得挡住重试 / 回滚的下一轮下发。幂等键取 payload 内 `orderId` 而非加列：payload 是 TEXT JSON，用 SQL JSON 函数会破坏 DB 可移植。
  - **重复回执**：锁定三条行为——不改命令状态、不改 `result_detail`（**失败原因不得覆盖已落定的成功事实**）、**不二次唤醒推进器**（唤醒是「回执落定」而非「收到回执」的副产物）。
  - **blob PUT 重传**：锁定秒传不重写磁盘（mtime 不变）与 8 路并发同内容只落一份、全部成功、字节一致。
  - **测试**：端到端锁定「目标回退 pending + 命令在途（模拟重启续跑）后重扫，推送命令条数保持 2 不变」——**改前实为 4**，即重复下发会产生二次副作用。

- **交付版本可见与回滚动作记录（FR-271）**：事故里两个最基本的问句此前都答不上来——「这台现在跑的是哪一单交付的版本」全站无处可查；「这次事故回滚过几次、谁发起的、为什么、打到哪几台、每台成没成」只能去审计流里拼。
  - **当前交付版本**：口径 = 该服最近一条 `activated` **且未被回滚**的目标记录所属变更单（含单号 / 单标题 / 生效时间）。直接建在既有 `change_target` / `change_order` 上，**不新增冗余状态列、不引入第二真源**：某台被回滚后该行转 `rolled_back`，自然被排除出候选、展示回退到上一单（无更早记录则显示「无交付记录」）。挂载于变更单目标列表逐行、服务器健康详情抽屉，并新增批量端点 `GET /admin/v2/change-orders/delivered-versions`（`serverIds` 上限 100，无记录的服不回行，避免把「查不到」伪装成一条空版本）。
  - **回滚动作记录**：新增 `change_rollback_record` + `change_rollback_record_target` 两表，每次回滚动作（整单 / 子集 / 重试）一行，含操作人 / 时间 / 原因 / 台数 / 是否回退了配置版本 / 逐台结果快照。与 `change_target.rollback_status` 分工明确：那张表答「某台**现在**是什么回滚态」（会被后续动作覆写），本表答「发生过**哪些**动作、当时打到哪几台」。逐台结果在动作创建时按当时真实状态初始化、在该台进终态时更新，故「第一次失败、第二次重试成功」两次动作各自留下自己的结果。
  - **两路可追溯且互指**：动作记录与领域审计在**同一事务**内写入，审计 detail 带 `kind` / `serverIds` / `configRolledBack` / `recordId`，`/audits?orderId=` 与 `GET .../rollback-records` 都能定位到另一次，不会出现「有记录没审计」或反之。
  - **测试**：交付版本回退语义（两台交付 → 回滚一台 → 该台无记录、另一台不受影响）、动作记录字段与逐台结果随终态更新、审计 detail 三键断言、web 侧记录列表渲染（含「配置未回退」与「配置版本已回退」两态区分）。

- **控制面自身健康进抓取端点（[ADR-0091](docs/adr/0091-control-plane-self-health-metrics.md)，扩展 [ADR-0090](docs/adr/0090-metrics-endpoint-dedicated-listener.md) 的端点）**：控制面的进程内部运行态（连接池、长轮询挂起、命令队列深度、指标写入丢弃）此前只有一个出口——管理台的 `/admin/v1/system/observability` 页面，而**该端点在管理面鉴权链之内，Prometheus 抓不到**。于是这些故障前兆在监控上完全不可见，只能靠人登录页面肉眼查看：连接池等待增长（2026-10-10「所有需 DB 端点挂起」事故的直接前兆）、命令队列积压（429 背压出现前唯一的信号）、指标写入丢弃（非零即代表数据**已经丢了**）。现新增 `beacon_self_*` 一组指标把它们暴露到抓取端点，与描述"被管实例"的 `beacon_instances_*` 前缀区分。
  - **抓取路径不触达 DB（本决策的核心约束）**：命令队列深度源自一次 `SELECT status, count(*) GROUP BY status`。抓取端点默认无鉴权且不设限流，若在抓取时执行该查询，等于让任何能访问该端口的人按任意频率驱动数据库查询——与 ADR-0090「收敛暴露面」的初衷方向相反。故按来源拆两条路：**内存类字段**（连接池统计、长轮询挂起数、丢弃计数）抓取时现读，进程内 O(1) 读取、无需缓存；**DB 类字段**（命令队列深度）由后台每 15s 刷新写入指标缓存，抓取只读缓存。管理台页面行为不变，仍实时查库。
  - **采集失败不伪装成"队列为空"**：刷新器查库失败时**保留上一轮值**（不写空 map），否则看板会显示队列清空——一个假的好消息，恰好掩盖"采集链路坏了"这个真问题。配套新增 `beacon_self_commands_snapshot_timestamp_seconds`（最后一次成功刷新的 Unix 秒），用 `time() - 本值` 判断陈旧度；进程刚启动、尚未完成首轮采集时为 0，据此刻区分「还没采过」与「真的空」。刷新器首轮**立即**执行（不等第一个 tick），把该窗口压到最小。
  - **枚举与命名**：命令队列状态固定输出全部六种（`pending/fetched/ready/done/failed/expired`，含值为 0 的），使曲线连续、可区分「某状态从未出现」与「刚清空」；不在枚举内的**未知状态照常输出**（静默丢弃会让代码未预期的取值永远不被发现）。指标名由单测锁定（改名会让既有看板与 PromQL 静默失效——查不到序列只返回空、不报错），状态清单亦有单测锁定与 `model.CommandStatus*` 常量一致。
  - **运维**：指标清单、命令队列 15s 缓存语义与陈旧度判据见 [OPERATIONS](docs/OPERATIONS.md) §3.2；告警规则新增四条（池等待增长 / 队列积压 / 写入丢弃 / 自身健康陈旧），其中写入丢弃与池等待取 `critical`。
  - **60 服规模实测校准（2026-10-14）**：在 40 核宿主机上跑 60 台注册 + v1核心/心跳/只读/纯内存/纯DB读 × 并发 8/32/128 共 11 档（每档 20s，全部 0 失败，RPS 3103~10235），据此修正了池等待告警的判据。**原拟的「等待次数速率 > 1 次/秒」是错的**：实测等待次数在正常负载下就达 1 万~2 万次/秒（11 档横跨 51~20207 次/秒，跨 3 个数量级），该阈值会持续误报。改为**平均每次等待的时长**（`rate(等待耗时) / rate(等待次数)`），实测稳定在 0.00025~0.0099 秒/次且与 p99 时延正相关（最慢档位 p99 89ms 对应均值 9.9ms），阈值取 50ms（正常上界约 10ms 的 5 倍余量）。命令队列积压阈值 `> 100` 仍为**未校准**的保守起点——命令由运维主动操作产生、不随 agent 流量增长，故该值在压测中恒为 0，压测覆盖不到这条路径（已在 OPERATIONS 注明调参方向）。
  - **压测 harness 同步**：规模压测的指标采集新增 `beacon_self_*`（此前只采 `go_*` 与 `process_*`），使自身健康指标纳入每档实测与报告；每档日志新增一行「自身健康」输出，与既有「内部证据」行交叉印证（两行同源、增量一致）。
  - **命令队列行为实测（2026-10-14，真机走完整审批→建命令→agent 拉取→过期链路）**：确认三件事并写入 OPERATIONS 读法表——① 命令**先进统一审批**、批准后才入队（`pending` 上升前必有一次审批动作，排查时先看审批）；② 队列**按服务器隔离**，持有一条未终结的 `fetched` 时该台**仍能立即拉到新命令**，新注册服务器不受既有积压影响；③ 后台清理器每 5 分钟扫一次，创建超 **1 小时**未终结的命令转 `expired`，**不永久堆积**、不阻塞该台后续命令。另确认队列指标联动正确（实测 `pending` 随建命令 0→3→6，过期后归零）。
  - **上报写入队列深度补指标（补掉 OPERATIONS 记录已久的缺口）**：此前「429 背压出现**之前**运维从指标上看不到积压」，只能等「多次重试仍失败而丢弃」的计数——而那时数据**已经丢了**。现补 `beacon_self_write_queue_depth{route}` 与 `beacon_self_write_queue_capacity`，逐路由暴露异步日表写入通道的队列水位（容量 4096，六条路由：metric_sample / health_snapshot / conn_event / message_trace / sched_decision / mcp_invocation）。读的是有界 channel 的 `len()`，O(1) 且并发安全。未注册路由时不输出该指标——容量为 0 时输出 depth=0 会被误读成「队列空、很健康」，而事实是「根本还没装配」。配套告警 `BeaconWriteQueueBacklog` 按水位 50% 逐路由判定（`max by (route)`，避免某路由积压被其他路由的空闲掩盖）。
  - **压测 harness 汇报队列水位**：主压测的每次旁路观测新增队列积压汇报（无积压时明确写「写入队列无积压（容量 4096）」，有积压则点名路由），规模压测的指标采集亦纳入 `beacon_self_write_queue_*`。实测（并发 32 / 25s，含写场景，39384 请求 0 失败）确认该负载下队列**无积压**，即当前容量对现有写入量充裕。

- **控制面 HTTP 层 RED 指标（扩展 `/metrics`，见 [ADR-0089](docs/adr/0089-http-layer-red-metrics.md)）**：`/metrics` 此前只有注册 / 健康 gauge 与发布 / 推送 counter——运维看得到「有多少实例在线」，看不到「接口有多慢、错多少」：既算不出 p95 / p99，也没法对延迟设告警，接口在报错这件事在指标上完全没有出口。现于**同一独立 registry、同一端点**（不新增端口、不改鉴权）新增接口维度的 RED 指标，由全局中间件逐请求观测。
  - **两个指标**：`beacon_http_requests_total{method,route,status}`（counter）与 `beacon_http_request_duration_seconds{method,route}`（histogram，单位秒）。
  - **显式分桶 1ms → 60s**（`0.001 / 0.005 / 0.01 / 0.025 / 0.05 / 0.1 / 0.25 / 0.5 / 1 / 2.5 / 5 / 10 / 30 / 60`）：控制面有最长 30s 的长轮询与更长的流式传输，沿用默认分桶（止于 10s）会把它们全堆进 `+Inf`，`histogram_quantile` 算出的分位数被上界拉平、完全失真。
  - **`route` 取 chi 路由模板而非真实路径**（如 `/admin/v2/config-files/{id}`），未命中（404 / 405 / SPA 回退）归一成固定值 `unmatched`——真实路径含 id / serverId / sha256 等高基数字段，按路径分维会瞬间打爆时序数。**鉴权 / 只读拒写短路**的请求 route 停在 `/admin/v2/*`、`/beacon/v1/agent/*` 这类**组级模板**（组内中间件短路时路由尚未匹配完），基数十仍有界，看板多出这类 series 属正常表现、不是模板漂移。
  - **中间件顺序是硬约束**：`httpMetricsMiddleware → recoverMiddleware → traceMiddleware → accessLog`。recover 捕获 panic 后用它自己那层的 `w` 写 500，只有位于它外层的包装器才看得到这次状态码写入；顺序反了会让 panic 产生的 500 **静默漏计**（指标平平稳稳、服务实际在 500）。有单测锁定该顺序，含「SPA 回退 panic 也记为 500」的用例。
  - **装配沿用 ADR-0020 的窄接口可选注入**：server 包只依赖 `HTTPMetricsObserver`（不 import metrics 包，保持分层单向），未注入即 no-op。
  - **运维读法**（Prometheus 抓取配置、p95/p99 PromQL、告警规则，以及「抓取自身也会被记进 `route="/metrics"`」「首个请求前 vec 指标不输出」「长轮询耗时须单列」几条坑位）：见 [OPERATIONS](docs/OPERATIONS.md) §3.2。

- **控制面压测基建：Go 微基准 + 端到端 HTTP 压测 harness**：控制面的延迟与吞吐此前没有可复现的量测入口——「慢」只能靠体感，热点改动（配置合并、健康计算）也没有基线可比。本次补两条可复现入口，供后续性能回归与容量判断引用；两者产出都落 `.tmp/`，不入库。
  - **Go 微基准**：`apps/server/internal/merge/bench_test.go` 覆盖深合并（10 / 100 / 1000 键 + 5 层深嵌套）、按 dataId 合并（yaml / json / properties × 规模，含有损与无损两条）、单段与整体 md5；`apps/server/internal/service/health_calc_bench_test.go` 覆盖健康因子计算与健康流水线。
  - **端到端 harness**（`apps/server/test/loadtest/`，build tag `e2e && loadtest`）：自起**隔离控制面**（独立 SQLite 库 + 动态端口，日志与库同在 `.tmp/loadtest/`）→ 登录 → 注册一批虚拟 agent → 场景预检 → 分级并发压测 → soak → 出 Markdown + JSON 报告，不依赖 k6 / vegeta / wrk 等外部工具。场景覆盖内存读（`/admin/v1/system/status`、`/admin/v1/topology`）、DB 读（`/admin/v2/servers`、`/admin/v2/zone-tree`）、agent 心跳（`/beacon/v1/agent/heartbeat`）与指标抓取（`/metrics`）。
  - **刻意不压管理面写端点**：写操作逐条落审计，压出来的会是审计写入能力而非接口能力——结论会误导容量判断，故不进场景。
  - **默认压低控制面访问日志**（`LOADTEST_CP_LOG_LEVEL=WARN`）：百万级请求的逐请求 INFO 日志会把 `.tmp` 写爆，也让磁盘 I/O 混进时延数字；需要完整访问日志时显式改 `INFO`。
  - **运行方式与环境变量**（`LOADTEST_LEVELS` / `LOADTEST_LEVEL_DURATION` / `LOADTEST_SOAK_CONCURRENCY` / `LOADTEST_SOAK_DURATION` / `LOADTEST_AGENT_SERVERS` / `LOADTEST_CP_LOG_LEVEL`，含冒烟跑法）：见 [OPERATIONS](docs/OPERATIONS.md) §3.3。
  - **v2 agent 数据面场景（第二批补）**：`/beacon/v2/agent/metrics/report`（成功码 **202**，不是 200）、`/schedule/candidates`、`/schedule/decide`。这是生产请求量最大的一面（1000 服每 5s 一批上报 ≈ 200 req/s，是心跳的 2 倍），此前零覆盖。引导需真实建 namespace → 注册 proxy 身份 → 审批成 active，缺一步上报即 403 `agent_not_confirmed`。鉴权为 `X-Beacon-Token` + `X-Beacon-Identity` + `X-Beacon-Boot` 三头，且 `samples` ≤ 120（超限 400）。
  - **挂起型端点单独探测（第二批补）**：长轮询 `/beacon/v1/agent/config/effective` 与 SSE `/beacon/v1/agent/stream` 不用 RPS 口径（一挂 30s 是设计如此），改测三件事——服务端观测到的并发挂起数、变更发出到连接返回的**唤醒时延**、以及连接是否稳。分区是因为把挂起记录混进 worker 池会把 p99 拉到几十秒，彻底搅乱分位数。实测：长轮询唤醒时延 p95 约 22ms；一条 SSE 连接在服务端对应 **4 个 waiter**（config/file/topology/command 四个 Hub，32 条连接 → 服务端峰值 128）。
  - **上报通道背压探测（第二批补）**：专门验证 spec「连接/消息上报 p99 仅含队列入队耗时、队列满 429」这句从未被验证过的声明。200 请求 × 200 事件批量 × 并发 16 实测全部 202、未触 429/503——说明入队通道与落库速率仍有余量；但**这不是「背压不存在」的证据**（4096 有界队列需更大批量 / 更高并发才可能触及）。探测函数支持调参复现。
  - **写路径场景默认关闭**（`LOADTEST_ENABLE_WRITE_SCENARIOS=1` 才纳入）：调查发现 admin 侧并无合适的幂等写端点——`POST /admin/v1/configs` 同 dataId 会 409（create-once，不落审计），`PUT /admin/v1/configs/{id}` 走审批且要求 at-rest cipher 启用（未配即 403）。故写场景改用 `PUT /admin/v2/servers/{serverId}/tags`（FR-227 直执 + 无条件强审计）。默认不纳入的理由不变：写操作逐条落审计，压出来的是审计写入能力。
  - **写路径实测暴露一个此前无人注意的问题**：`POST /beacon/v1/agent/data-plane/attach` 是**全场最慢端点**——并发 32 下 p50 78.34ms / p95 157.40ms / p99 232.70ms / max 697.10ms，比任何读端点慢一个量级；且**把并发降到 8 时长尾仍在 p99 236.78ms**，说明这不是「并发太高导致排队」而是写事务 + 审计在 sqlite 单写者下的锁等待。DB 连接池平均等待从读路径的 2.30ms 涨到 5.5ms，同档吞吐从数千 RPS 塌到 1420 RPS。直接影响容量判断：**1000 台服批量重注册（如整集群重启后）会成为控制面最重的压力**，而该路径此前既无 SLA 也无优化。
  - **吞吐的宿主机口径**：同代码同配置下宿主机 load 15 / 40 核时并发 32 实测 9918 RPS、整体 p95 8.11ms，load 36 / 40 核时同档仅 4303 RPS、p95 20.20ms——**相差 2.3 倍且全部来自争抢 CPU**。故 PRD §5 的时延门槛已显式标注「对应宿主机未饱和状态」，做性能对比必须固定或至少记录该口径，否则会把环境差异误判成系统退化。

- **控制面 `/metrics` 补 Go 运行时与进程级指标**：`prometheus.NewRegistry()` 建的是**空 registry**，client_golang 不会自动挂默认 collector，必须显式注册——此前 `/metrics` 只有业务指标，`go_goroutines` / `go_memstats_*` / `process_resident_memory_bytes` / `process_cpu_seconds_total` 一个都没有，**goroutine 泄漏、堆增长、GC 停顿、RSS/CPU 增长在 Prometheus 里完全看不见**，「稳定性」监控最核心的一块是瞎的（做压测时只能外部 `pidstat` / `/proc/VmHWM` 取数，正是缺口的症状）。现用 `collectors.NewGoCollector()` + `collectors.NewProcessCollector()`（v1.24.1 起根包的 `prometheus.NewGoCollector` / `NewProcessCollector` 均已标记 Deprecated，用新包否则 `staticcheck` SA1019）注册进同一独立 registry，实测新增 `go_*` / `process_* 共 40 条 series。`ProcessCollectorOpts.ReportErrors` 保持 false：进程指标属附带观测，单次采集失败应被忽略而非拖垮整次抓取。

- **日表跨日切换与 UTC 归属测试**：全仓按 **UTC 日期**切日表（避免时区导致的跨日归属歧义），但跨 UTC 00:00 的切换窗口此前无任何测试，而压测也等不到真午夜（下一次在 17 小时后）。现用 `EnsureDailyTable(db, model, day)` 这个现成接缝**注入日期**直接驱动切换，覆盖四条：跨日写入不串表 / 可切回补写、并发跨日写入（8 协程 × 3 日）无锁无丢行、本地与 UTC 不同日的时刻仍按 UTC 拼后缀、日表缓存键按 `(db, table)` 隔离。四条全绿（含 `-race`）；未发现 `EnsureDailyTable` / `DailyTableName` 的真实缺陷。**局限**：内存测试库的池是 `MaxOpenConns=1`，「无 `database is locked`」是结构性保证，多连接写锁竞争需另开专用池配置才能覆盖。

- **真实时钟跨 UTC 00:00 的日表切换长跑**：上条的注入日期用例覆盖的是「day 参数换了机制仍对」，但**真实墙上时钟推进到午夜时生产写入路径是否仍对**是另一回事——时区误用（拿本地日期拼表名）、写侧与查侧时钟源不一致、把「今天」钉死的缓存，都只在真实时间推进下才显形。本批补上真等午夜的端到端长跑（`test/loadtest/midnight_rollover_test.go`）：起隔离控制面 → 引导 v2 身份 → 等待期低频保活 → 午夜前 3min 起按 agent 真实 5s 批节奏密集上报（跨午夜）→ 从**外部只读连接**核对日表落盘事实。判据分两层：**通用不变量**（逐表逐行核对每行 bucket 是否落在表名所指 UTC 日，任何串表立即报红，两种模式都有判别力）与**跨日不变量**（跨日前表 max bucket < 日界 ≤ 跨日后表 min bucket，仅当窗口真含日界时断言，否则如实标注「无日界」而非伪装通过）。为什么必须真等：**已实测 `LD_PRELOAD` 时钟垫片对本项目二进制无效**——Go 经 vDSO / raw syscall 取时间、绕过 libc 的 `clock_gettime`，无法伪造进程时钟。
  - `MIDNIGHT_TARGET` 注入仅供冒烟（验证用例本身可用）；正式运行留空走真实午夜，报告会显式标注模式，注入模式下不产出真实午夜证据。

- **多连接 sqlite 写锁竞争的真实覆盖**：上条跨日用例的池是 `MaxOpenConns=1`，其「无 `database is locked`」断言是**结构性保证**——单连接不可能产生锁竞争，属假覆盖。现补真实文件库 + 多连接池（`internal/store/daily_table_rollover_multiconn_test.go`），并加**前置断言 `assertPoolIsTrulyMultiConn`**：并发持住 N 条 `*sql.Conn` 证明池确实多连接，防池退化后用例又悄悄变回假覆盖。
  - 覆盖三条：事务内「先读后写」跨两张日表（WAL 下最危险的 DEFERRED 升级路径）、8 协程分摊 3 个 UTC 日的并发建表 + 写入、相邻 1ms 分属 D/D+1 的一事务跨两表写。
  - **反向验证（三轴，均已恢复原状）**：去掉 `_txlock=immediate` 注入 → 先读后写用例**失败 17~19 / 32 个事务**（指纹 `database is locked (5) (SQLITE_BUSY)`，实测四次采样 17/18/18/19），加回后 0；去掉 `EnsureDailyTable` 的并发建表容错复判 → 另两用例分别失败 5 次 / 3 次（指纹 `table ... already exists`）。另实测 `busy_timeout` 注入在默认路径上冗余（驱动裸 DSN 本就返回 5000ms），已如实写明、未把它谎称成判别点。

- **429 背压边界的真实触发与量纲订正**：上批 200 请求 × 200 事件 × 并发 16 实测全部 202、未触 429，当时的记录是「需更大批量 / 更高并发才可能触及」——**这个判断是错的，根因是量纲错误**。入队计数单位是**批**而非行（`EnqueueRows` 无论批内多少行都只投一个 `writeBatch`、占 1 个槽位），故那 200 个请求对 4096 队列的压力是 **4.9%**，而非按行算的 977%——**相差 200 倍**。实测串行每请求 500 条事件，第 **4339 / 4550 / 4554** 个请求首次回 429 `conn_ingest_busy`（容量 4096 的 106%~111%，略高是因为 worker 一直在消费），即填满需 **4000+ 个请求（约 200 万条事件）**。
  - **四类 429 全部可达**，其中三类拿到**真实生产链路**的三重独立证据（响应体业务码 + 服务端访问日志带 traceId + `/metrics` 的 `beacon_http_requests_total{status="429"}`）：`delivery_upload_busy` / `delivery_download_busy` 用**确定性手法**触发（热改 `delivery.upload-concurrency=1`，`flowLimiter` 满即拒不排队；上传用 `io.Pipe` 挂住请求体、下载用 64MiB blob + 停读占住额度），并验证**恢复**（归还后立即成功、被拒请求零残留，证明是瞬时背压而非额度泄漏）；`conn_ingest_busy` 由上述饱和点实测触发。
  - 单元级另证「失败路径也归还额度」（哈希不符 422 时不泄漏上传额度，防一次坏上传把上传面永久打成 429）。
  - **可观测性缺口**：产品不暴露队列深度，429 出现前运维无法从指标上看到积压（只有「多次重试仍失败而丢弃」的计数）——建议补一条队列长度 gauge（容量已是有界 channel，`len(queue)` 即可）。

- **1000+ 子服规模容量实测**：此前只测过 64 台，规模效应未知。现把注册改造为有界并发（新增 `LOADTEST_REGISTER_CONCURRENCY`，**缺失或 =1 时走原串行路径、行为逐字不变**），1000 台注册 **1.78s / 0 失败**（串行需 20~30s）。
  - **结论：次线性，无系统性拐点**。心跳与 v2 上报在 **15.6 倍规模下几乎不掉**（保持率 95.4% / 95.1%）——内存注册表完全扛得住 1000 台。掉的是混入 `topology` 的族（57%~74%），而**高档位（128）保持率反而高于中间档（32）**（73.8% > 65.1%）——真正的资源拐点会表现为高档位崩得更厉害，此处相反。
  - **单端点归因（决定性证据）**：同进程、并发 1、池等待为 0 下先测 64 台再测 1000 台，把变量压到只剩注册表规模——**`topology` p50 0.33 → 2.35ms（7.1x）、响应体 8.9KB → 141.9KB**，其余端点（心跳 / list_servers / zone_tree / system_status / metrics）全部持平或变快。折合 **2.15µs/实例**，1 万台外推 ~22ms / ~1.4MB。
  - **池上限 A/B 排除「抬池即解」**：同二进制、同规模、**两组控制面同时常驻交替 3 轮**（消除本机 load 7~29 漂移的时序混淆），只改 `max-open-conns` 4 → 32：心跳 RPS 比值 **1.05x**（<20% 阈值），**抬池不解决吞吐**。且池 32 时仍有 26.7 万次池等待——说明请求在等别的东西，池排队只是现象。控制面峰值 CPU 仅 12.8/40 核、压测端 0.17~1.46 核，**两边都未饱和**。
  - **容量结论**：1000 台规模下心跳稳定工作点 **8,688 RPS**（p95 7.86ms / p99 11.19ms），v2 上报 3,609 RPS，混合只读 3,622 RPS；全部档位错误数 0。按心跳 10s/台折算，8.7k RPS ≈ **8.7 万台子服的稳态心跳**，1000 台只用掉 **1.2%**。**适用边界**：单机 sqlite + 4 连接池、本宿主机 40 核、单类负载隔离测量——**混合负载下不能把各单类容量相加**（v1 核心族混跑仅 4,596~5,049 RPS）。
  - **归因发现的两个「为拿一个计数就深拷贝整表」**（已修，见下条）：上面那 7.1 倍里，`topology` 的绝对成本有一大块是**无谓的深拷贝**，并非端点语义必需。故同批把两处读路径改为零拷贝。

- **`topology` 与 `system/status` 消除每请求深拷贝整个注册表**：两个读端点为拿一个结果集 / 一个计数，走的是 `Registry.List`——它为每个命中实例深拷贝一次 `Metadata` map 与 `Backends` 切片，且持写偏好的 RWMutex。1000 台规模下 `topology` 单次组装实测 **2.18ms / 981KB / 3280 allocs**。
  - **改法**（对齐仓库既有的零拷贝范式）：新增 `Registry.ForEachTopology` 窄投影——只带拓扑真正消费的 7 个标量 + **锁内拷贝**的 `Backends`，**不碰 `Metadata`**；死锁约束与既有 `ForEach` 同款（锁内不得重入 Registry）。`system/status` 改用同文件早就有的零拷贝 `StatusCounts()`（其注释本就写明「不深拷贝、不做 DB IO」）。
  - **实测**（1000 台，含 Metadata 与 Backends）：`topology` **2.18ms → 1.26ms、981KB → 652KB、allocs 3280 → 279**；`system/status` 在线数 **76µs → 55µs**。
  - **正确性按「不改变输出」锁**（性能优化的前提是行为等价）：用保留的旧实现与新实现对拍，覆盖可用/离线、空/非空 Backends、Backends 指向离线/未注册/**跨 namespace** 目标、多 namespace、不存在的 namespace；另有隔离性用例（篡改返回值与就地篡改回调里的 `Backends` 都不得污染注册表真源）。反向验证：漏投影 `ResolvedZone` → 等价性用例报红；`Backends` 不拷贝 → 污染用例报红。
  - **仍线性增长，未改变契约**：`topology` 的成本随实例数线性增长是端点语义决定的（必须返回全量节点与边），本次只消除深拷贝这一层；1 万台外推约 12.6ms / ~1.4MB，**仍无分页、无实例数上限、无缓存**，管理台若高频轮询需再补分页或缓存。

- **大文件 blob 下载吞吐、鉴权风暴、慢客户端三场景**：
  - **blob 吞吐**（真实链路打通：建单 → 引用 sha → 提审 → 批准 → 上传 → 下载）：1MiB~256MiB 单流吞吐 337~592 MB/s、首字节均 2ms；并发下载 1/4/16/64 路总吞吐 611/1402/1879/3313 MB/s，**非线性**（单流 700 → 86 MB/s，总吞吐仅 5.4x），饱和点约 16~32 路。Range 全部正确（`Content-Range` / `Accept-Ranges` / 越界 416 + `bytes */size` / 1MiB 分片拼接与全量逐字节一致）。**确认流式**：256MiB 下载期间控制面 RSS 增量 **0.5 MiB（占文件 0.2%）**。
  - **鉴权风暴**：`POST /admin/v1/auth/login` 单请求 CPU **92ms → 单核约 11 次登录/秒**，并发 1→64 时 RPS 仅 10.9→244.5（纯排队，p99 101→586ms）；对比 `/admin/v2` HMAC 令牌路径贵 **850x**、v2 agent 上报路径贵 **78x**。错误凭据风暴（默认 `AUTH_STORM_CONCURRENCY=32` × `AUTH_STORM_DURATION=20s`）下错误路径普遍**更便宜**（提前失败），login 例外（0.70，bcrypt 照样跑满）；正常请求 p95 仅 +8.2ms，风暴后即恢复。**全仓无失败计数 / 锁定 / IP 封禁**，狂打错误凭据不会触发封禁或 429 升级。
  - **慢客户端暴露一个真实缺陷（已修）**：blob 下载端点的 `StallWriter` 曾**完全失效**——75s 保持期内 0/8 条慢连接被中断（期望 30s 内全部中断），goroutine 转储证实 8 个卡在写路径。根因与修复见「修复」节。

- **页眉控制面资源指标（CPU / 堆内存）**：控制面自身健康此前只能进「控制面健康」页才看得到，页眉区域左侧一段空白无处安置信息。现于页眉环境选择器右侧接入一组实时指标：进程 CPU 占用（含迷你占比条）与 Go 运行时堆占用（`heapAlloc / heapSys`），8 秒轮询一次，CPU 或堆占用超过 80% 转警告色。
  - **整组即入口**：资源组本身是跳转 `/system`（控制面健康页）的客户端路由链接，悬停加深底色、键盘可聚焦并显示焦点环，避免"看得到指标却进不去详情"的断点。
  - **可访问名称带实时读数**：`aria-label` 拼入当前 CPU 百分比与堆内存读数（如「控制面 CPU 23%，堆内存 128/256 MB，点击查看健康详情」），读屏用户不必进入页面即可获知数值；装饰性迷你条仍 `aria-hidden`。
  - **降级不闪烁**：首次请求前或单项不可用显示 `—`；轮询失败保留上次有效值而非清空，避免数字反复跳变。
  - **窄屏让位**：资源组仅 `lg` 及以上显示——它在横向宽度上以内容准确性优先，不参与小屏压缩。

- **适配手机屏幕的页眉响应式**：页眉此前只有汉堡按钮一处响应式规则，环境/命名空间选择器、状态点、右侧工具区均无收缩策略，实测在 375px 视口下需要 841px 宽度（溢出 466px，接近屏宽一倍）。现按断点逐项收敛，11 个视口（320 / 375 / 390 / 414 / 430 / 640 / 768 / 1023 / 1024 / 1280 / 1440）实测页眉溢出与文档横向溢出均为 0。
  - **元素分档**：汉堡 `<768` 出现；控制面状态在 `<1280` 只留圆点、文字隐藏；命名空间选择器 `<640` 与合并菜单共处（见下条）；语言切换从 `640` 起恢复（属硬功能，不因屏幕小而消失）；刷新按钮仅 `1024` 起显示，小屏可下拉整页刷新。
  - **小屏合并菜单**：`<640` 时环境与命名空间合并为单个下拉菜单（菜单内分组），解决此前命名空间选择器整体隐藏导致**手机无法改选命名空间**的问题。
  - **内边距与间距单调递增**：修正 `sm:px-4 md:px-3 lg:px-4` 这类"断点间反复"的写法，避免中等宽度反而比窄屏更紧。

- **PageHeader 页头范式**：新增共享页头组件 `packages/ui` → `PageHeader`，为内容页提供统一的大标题 + 描述 + 动作区结构。页面身份由该组件承担，壳层不再放面包屑（`breadcrumb.tsx` 随之删除）；交付域各页与审批页已统一使用。

- **交付域空态引导**：新增共享空态框架 `empty-guide-frame.tsx`，资产 / 配置 / 交付历史 / 变更单四类页面复用同一标题与说明布局，动作区仍由各页自定义，避免结构调整需四处重复修改。

- **KPI 数值更新被看得见（数值跳动）**：KPI 卡片数值此前是硬替换——仪表盘、审计、命令观测、服务器、告警事件与服务分析的数值随轮询变化，用户看不出刚刚更新过。现 `KpiCard` **默认开启数值跳动**：`value` 传字符串时按前后值变化播放一次，传 `ReactNode` 时无法比较前值、自动降级为不跳动，因此既有卡片无需逐个改造即获得该效果。
  - **动画原语下沉设计系统**：`JumpValue` 移入 `@beacon/ui` 并以 `--animate-*` 主题变量注册（自动生成工具类，`ui-wiki` 组件演示可复用并已登记），`prefers-reduced-motion` 下降级为只变色不缩放。
  - **`/system` 自有点位一并接入**：控制面健康页使用自有 `Metric` 组件、不经过 `KpiCard`，故单独接入跳动，并处理复合节点形态（如堆内存由两段文本拼成「7 MB / 18 MB」），避免因值不是字符串而被静默跳过。

- **首屏加载骨架补齐**：服务器资产、区服结构树、拓扑画布、大厅集群与系统版本此前首屏加载期显示空白或裸文字（10 个页面完全没有任何 loading 处理）。现统一接入既有骨架组件；另修正仪表盘健康概览「有查询却直接读 `query.data`」——加载期既渲染空内容又缺字段保护。骨架只在首屏替换内容，有缓存的后台重新获取不闪白；空态与错误态的优先级保持不变。
  - **表格加载只换数据行**：`DataTable` 新增 `loading` 属性——表头与列宽原地保留、仅 `<tbody>` 换成骨架行，供首屏等显式加载场景使用，避免连结构一起重画导致加载完成后的跳动。

- **表单加载骨架 `FormSkeleton`**：设置项与健康权重表单加载期原先误用表格骨架，等宽列会把「短标签 + 长输入」画成两列格子，加载完成后跳动明显。现改为标签 + 输入框形状的占位，`ui-wiki` 已登记。


### 变更

- **agent 配置项补齐与口径对齐（FR-280）**：并发 reload 的插件数默认 **64**、可配范围 `[1, 256]`，既可从 `config.yml` 配置也可由控制面下发；配置重载超时默认 **30000ms**（0 表示不设超时）、上限 **3600000ms**。
  - **越界收口必须留痕**：本地配置与下发值越界都收口到合法区间，并告警带出**键名、原值、生效值、合法区间**四个要素，不静默改值。
  - **元数据描述与实际默认对齐**：修正此前「描述写 0、代码是 30000」的误导，服务端元数据、`AgentBootstrap` 与 `ReloadDispatcher` 三处默认值一致；服务端写入阶段即对越界值 400 拒绝，不落库。

- **退役第一版前端目录（FR-273）**：根级 `web/` 是第一版管理台，自 P1 起因「第二版二进制只嵌 `apps/web`」而整体冻结（FR-138），此后不再演进。它与生产链路已无任何耦合——二进制只 `go:embed apps/web/dist`、根 workspace 为 `apps/*` 与 `packages/*`、`Makefile` 与 `turbo` 均不引用——但 CI 仍为它跑依赖安装、lint、格式与覆盖率四项检查，E2E 还保留一个只测它的 Playwright job，等于长期为空壳付门禁成本。
  - **删除该目录**（255 个源文件、独立 workspace 与 lockfile），历史实现由 `git log -- web/` 追溯
  - **CI 移除四项旧版检查**与对应的 lockfile 缓存路径；`make web` 与 `make build` 链路不变（只构建 `apps/web`）
  - **E2E 移除「前端真后端」job**（`web-e2e-real`）；新版前端的假后端 E2E 仍在 `ci.yml` 作为 PR 必跑门禁
  - **文档补齐退役边界**：ARCHITECTURE 的 Legacy 边界与物理现状、ROADMAP 的冻结条目同步为「已退役」；并记入新版前端的待办功能缺口——旧版独有的覆盖集管理、反向抓取任务化、整树生效预览、可逆操作撤回、服务器实时文件树浏览，后台端点均在线但无前端入口

- **交付域页面重构**：变更单（列表 / 详情 / 创建向导 / 各 Tab）、配置中心（列表 / 详情 / 各 Tab / 回收站）、文件资产、交付历史页面整体重构，统一对接 `PageHeader` 与空态引导；新增资产路径选择器、服务器选择器、文档帮助组件，替换原先分散在页面内的实现。删除已被取代的 `namespace-picker.tsx`（页内不再放第二套命名空间选择器，改由页眉作用域承担）。
  - **作用域行为收紧**：未在页眉选定具体命名空间时，交付页**不再静默把全局范围改写为第一个可用命名空间**，改为展示引导说明并禁用写入口——避免写操作落到用户未选定的命名空间。
  - **三态区分**：环境选项、服务器候选的加载 / 空结果 / 错误三态分离，请求失败不再表现为"无符合条件的数据"，错误态给出明确文案与重试入口。
  - **删除语义化**：移除 `namespace-picker` 与 `breadcrumb` 两个组件文件。

- **审批中心恢复全局汇总口径**：`/approvals` 一度接入页眉命名空间筛选，选中具体命名空间后其他命名空间与全局操作类审批会从列表消失——与"审批中心是全部待审批申请的唯一汇总入口"的既有约定冲突，存在**漏掉待审批项**的风险。现恢复全局查询，不再继承页眉筛选；命名空间信息改为在行内作为该条申请的目标上下文展示。
  - **表头国际化**：审批列表表头（申请编号 / 摘要 / 领域 / 申请主体 / 状态 / 创建时间）此前硬编码中文，英文界面下仍显示中文，现已改为 i18n。

- **生命周期评审入口收进 Mock 开发工具**：服务器 / 命名空间生命周期评审此前虽受 `isDemoMode()` 保护，但作为整块页面区块直接铺在 `/servers` 与 `/namespaces` 真实页面上，演示模式下与正式功能混淆。现从真实页面移除，改为 Mock 开发工具面板内「生命周期评审」区块的两个按钮（服务器 / 命名空间），点击以弹层展示原评审界面。评审组件本体逻辑未改动，仅更换挂载位置。

- **壳层视觉调整**：`.app-bg` 背景光晕重新定位到内容区（原落点会被实色侧栏盖住）、主光晕放大并追加底部微光，避免短列表页面"上亮下死"；`--muted` 与弹出层阴影 `--sh-pop` 加深一档。

- **主动刷新不再遮挡页面内容**：页眉刷新走 `invalidateQueries`，有缓存时首屏骨架不触发，此前点刷新页面毫无反馈（项目骨架只判 `isPending`）。现由页眉刷新按钮置位全局刷新信号驱动页面内容区，期间容器带 `aria-busy` 供读屏识别，**但不遮罩、不替换内容**——更新由各数据组件自身的**数值跳动**表达，既不盖住用户正在看的数据，也不把数据行整块换成骨架。**后台 8 秒轮询不触发页面级加载态**，否则页面会每 8 秒闪一次。
  - **忙碌态设最短展示时长**：内网请求常在个位数毫秒返回，实测忙碌态只存在 23ms、取数淡出窗口只有 5ms，等于没有反馈。页眉刷新按钮、页眉取数（CPU / 内存 / 控制面状态）与页面刷新信号统一以 **400ms** 为下限（与图标旋转时长对齐），请求先返回则补足到下限再结束；连续点击刷新会重置窗口，不会提前解除。
  - **轮询期间也给反馈**：页眉数值在 8 秒周期轮询时同样淡化并带过渡，不再只有点刷新才有提示；状态点弹层内部仍按主动刷新判定，避免菜单打开时每 8 秒闪一次。

- **文件差异契约两侧字段改为必填可空（契约变更）**：`AssetDiffResponse` 的 `left` / `right` 原声明为可选，但后端始终输出这两个键——内容不同为对象、内容相同为 `null`。声明成可选让调用方误以为键可能整个缺失，Web 与 devmock 为此各自打了同样的 `Omit` 补丁，属契约本身失真。现改为**必填且可空**，与后端实际输出对齐；两处补丁随之移除、直接复用共享契约，devmock 的 identical 分支补齐两键为 `null`。**按本契约取值的客户端请注意**：这两个键始终存在，判断「两侧相同」应看值是否为 `null`，而不是判断键是否存在。

- **「控制面在线」状态本体改为导航链接**：「控制面在线」整行文字此前只是弹层触发器，点了不跳转。现状态本体（圆点 + 文字）是指向 `/system`（控制面健康页）的链接，与页眉资源组目标一致；展开指标明细改由右侧独立小箭头承担，两种操作互不干扰。

- **破坏性变更：主端口不再提供 `/metrics`，既有抓取配置必须改地址**：主端口（默认 `:8848`）上的 `/metrics` 已移除（`server.Handlers.Metrics` 字段随之删除），Prometheus 的 `static_configs.targets` 须从 `beacon.internal:8848` 改为抓取端点——同机抓取用 `127.0.0.1:8849`，跨机需先把 `metrics-endpoint.listen-addr` 放开到内网地址再指过去；容器形态还须把 8849 映射出来（容器内回环与宿主回环不是同一个网络命名空间，只改 `listen-addr` 不映射依旧抓不到）。降级前未做此改动，`up{job="beacon"}` 会立即归零——控制面本身没挂，是抓取地址变了。

- **抓取不再被自记进 `beacon_http_requests_total`**：抓取端点不再经过主路由的全局中间件链，Prometheus 每次 scrape **不会**再产生 `route="/metrics"` 的自记 series（[ADR-0089](docs/adr/0089-http-layer-red-metrics.md) 后果节曾专门提醒「算业务 QPS 时要剔除它」）。这是行为变化而**非缺陷**——抓取流量本就不是业务流量；算业务 QPS 的旧口径可相应简化，但**不要把该 series 归零误读成业务流量骤降**。运维细节（抓取配置、Bearer 的 `authorization:` 片段、告警读法调整）见 [OPERATIONS](docs/OPERATIONS.md) §3.2。

- **ADR 状态同步（正文均未改动）**：[ADR-0020](docs/adr/0020-prometheus-metrics-observability.md) 标注被 ADR-0090 部分取代——仅「同端口」与「不挂鉴权」两条失效，独立 registry、pull 模型、不在运行态写路径埋点、指标清单与窄接口注入计数器的解耦方式全部承继；[ADR-0089](docs/adr/0089-http-layer-red-metrics.md) 的状态前言补注指向 ADR-0090，其 RED 指标、显式分桶、路由模板口径与中间件顺序等决策不受影响。

- **运行时版本号携带候选后缀：`--version` 直接报告 `1.5.0-rc.2`（[ADR-0092](docs/adr/0092-runtime-version-carries-candidate-suffix.md)，部分取代 [ADR-0073](docs/adr/0073-standard-rc-ga-release-lifecycle.md) 第 4 条的运行时口径）**：此前候选构建的运行时版本被强制报告为 `1.5.0`，于是 `v1.5.0-rc.1` 与 `v1.5.0-rc.2` 的 `--version`、启动日志、状态页、更新页**逐字相同**，实测两者二进制**字节大小也完全相同**（30912775）——唯一区分依据只剩 Release 的 `SHA256SUMS.txt`，二进制离开下载目录就再也无法自证是哪个候选，而 rc.1 与 rc.2 可能含破坏性差异（如 `/metrics` 迁移），验收时误测旧候选的代价是发布事故。现候选构建注入的运行时版本为 `1.5.0-rc.2`，上述四个位置原样输出该串。
  - **`VERSION` 文件保持 `1.5.0`，只有注入值带后缀**：该文件驱动 RC/GA tag 构造（`prefix="v${VERSION}-rc."`）、产品资产名（`beacon-${version}-…`）与 `valid_version()` 校验；若把后缀写进去，RC tag 会变成 `v1.5.0-rc.2-rc.3`、GA tag 会误成候选、资产名更会与 GA 资产闭集校验冲突。改注入值只需动一处。
  - **版本比较两侧强度刻意不对称**：当前版本按运行时口径解析并**接受**候选后缀（候选实例的版本号就是它，拒绝会让判新静默退化为「无更新」）；远端版本按 GA 口径**严格拒绝**候选与开发后缀（在线更新只消费 GA，放宽会把候选装进生产实例）。排序按 SemVer 2.0.0 第 11 条：`1.5.0-rc.2 < 1.5.0`（候选可晋升到同号 GA）、`rc.10 > rc.9`（数字段按数值而非字典序）。候选序号之间的排序规则由比较器实现并被单测锁定，但**生产路径不会走到**——远端只接受 GA，故不存在候选→候选的在线升级，逐号验收需显式安装。
  - **换版对账改为按语义比对版本**：`ReconcileSystemExecutions` 此前用字符串相等比较「冻结目标版本」与「当前运行版本」，而两者形态天然不同——冻结目标来自 GitHub tag（`v1.5.0`，带 `v`），当前版本来自 `VERSION`（`1.5.0`，不带 `v`）。该失配早已存在（`v1.5.0` != `1.5.0`），候选后缀使其更隐蔽。现改为按正式版本三段比对（`v1.5.0` / `1.5.0` / `1.5.0-rc.2` 视为同一版本），任一侧无法解析时退回字符串相等（不确定即不判成功）。
  - **候选段字符集校验**：候选后缀只允许点分隔的非空字母数字段，禁止 `+`（构建元数据）、空段与数字段前导零，与核心三段的严格度保持一致。
  - **GA 会如实报告最终候选后缀**（如 `1.5.0-rc.2`）：GA 复用最终 RC 的同字节资产、不重建（[ADR-0074](docs/adr/0074-simple-rc-ga-release-flow.md) 第 3 条），抹掉后缀需重建或改写二进制，反而破坏「晋级不引入新变量」，且改写后 `SHA256SUMS.txt` 校验必然失败。该后缀如实标明字节来源，不是版本号错误。
  - **RC 构建期断言** `--version` 输出等于注入的运行时版本，不符即失败，使可辨识性成为发布门禁而非事后人工确认。agent JAR 内 `plugin.yml`、Maven 坐标与产品文件名的版本口径不变。

- **交付域页面重构**：变更单（列表 / 详情 / 创建向导 / 各 Tab）、配置中心（列表 / 详情 / 各 Tab / 回收站）、文件资产、交付历史页面整体重构，统一对接 `PageHeader` 与空态引导；新增资产路径选择器、服务器选择器、文档帮助组件，替换原先分散在页面内的实现。删除已被取代的 `namespace-picker.tsx`（页内不再放第二套命名空间选择器，改由页眉作用域承担）。
  - **作用域行为收紧**：未在页眉选定具体命名空间时，交付页**不再静默把全局范围改写为第一个可用命名空间**，改为展示引导说明并禁用写入口——避免写操作落到用户未选定的命名空间。
  - **三态区分**：环境选项、服务器候选的加载 / 空结果 / 错误三态分离，请求失败不再表现为"无符合条件的数据"，错误态给出明确文案与重试入口。
  - **删除语义化**：移除 `namespace-picker` 与 `breadcrumb` 两个组件文件。

- **审批中心恢复全局汇总口径**：`/approvals` 一度接入页眉命名空间筛选，选中具体命名空间后其他命名空间与全局操作类审批会从列表消失——与"审批中心是全部待审批申请的唯一汇总入口"的既有约定冲突，存在**漏掉待审批项**的风险。现恢复全局查询，不再继承页眉筛选；命名空间信息改为在行内作为该条申请的目标上下文展示。
  - **表头国际化**：审批列表表头（申请编号 / 摘要 / 领域 / 申请主体 / 状态 / 创建时间）此前硬编码中文，英文界面下仍显示中文，现已改为 i18n。

- **生命周期评审入口收进 Mock 开发工具**：服务器 / 命名空间生命周期评审此前虽受 `isDemoMode()` 保护，但作为整块页面区块直接铺在 `/servers` 与 `/namespaces` 真实页面上，演示模式下与正式功能混淆。现从真实页面移除，改为 Mock 开发工具面板内「生命周期评审」区块的两个按钮（服务器 / 命名空间），点击以弹层展示原评审界面。评审组件本体逻辑未改动，仅更换挂载位置。

- **壳层视觉调整**：`.app-bg` 背景光晕重新定位到内容区（原落点会被实色侧栏盖住）、主光晕放大并追加底部微光，避免短列表页面"上亮下死"；`--muted` 与弹出层阴影 `--sh-pop` 加深一档。

- **主动刷新不再遮挡页面内容**：页眉刷新走 `invalidateQueries`，有缓存时首屏骨架不触发，此前点刷新页面毫无反馈（项目骨架只判 `isPending`）。现由页眉刷新按钮置位全局刷新信号驱动页面内容区，期间容器带 `aria-busy` 供读屏识别，**但不遮罩、不替换内容**——更新由各数据组件自身的**数值跳动**表达，既不盖住用户正在看的数据，也不把数据行整块换成骨架。**后台 8 秒轮询不触发页面级加载态**，否则页面会每 8 秒闪一次。
  - **忙碌态设最短展示时长**：内网请求常在个位数毫秒返回，实测忙碌态只存在 23ms、取数淡出窗口只有 5ms，等于没有反馈。页眉刷新按钮、页眉取数（CPU / 内存 / 控制面状态）与页面刷新信号统一以 **400ms** 为下限（与图标旋转时长对齐），请求先返回则补足到下限再结束；连续点击刷新会重置窗口，不会提前解除。
  - **轮询期间也给反馈**：页眉数值在 8 秒周期轮询时同样淡化并带过渡，不再只有点刷新才有提示；状态点弹层内部仍按主动刷新判定，避免菜单打开时每 8 秒闪一次。

- **文件差异契约两侧字段改为必填可空（契约变更）**：`AssetDiffResponse` 的 `left` / `right` 原声明为可选，但后端始终输出这两个键——内容不同为对象、内容相同为 `null`。声明成可选让调用方误以为键可能整个缺失，Web 与 devmock 为此各自打了同样的 `Omit` 补丁，属契约本身失真。现改为**必填且可空**，与后端实际输出对齐；两处补丁随之移除、直接复用共享契约，devmock 的 identical 分支补齐两键为 `null`。**按本契约取值的客户端请注意**：这两个键始终存在，判断「两侧相同」应看值是否为 `null`，而不是判断键是否存在。

- **「控制面在线」状态本体改为导航链接**：「控制面在线」整行文字此前只是弹层触发器，点了不跳转。现状态本体（圆点 + 文字）是指向 `/system`（控制面健康页）的链接，与页眉资源组目标一致；展开指标明细改由右侧独立小箭头承担，两种操作互不干扰。

- **v1 agent 数据面要求身份与归属（破坏性变更）**：v1 组此前只挂共享 token 中间件，token 通过仅代表「某台已接入的 agent」，而 namespace / serverId 由请求体或 query 自报、完全可伪造。现 v1 数据面的心跳、上报、声明、服务发现、配置与文件读取、命令拉取、各类回传（含 file-sync 四条）均要求 namespace token + 已确认身份，并把自报归属与 DB 权威身份比对。
  - **升级前必须确认**：每个 agent 的 `beacon.bootstrap-token` 必须是其所属命名空间的 access token（不能是全局共享 `agent-token`），且其身份在管理台为 `active` 并已绑定 serverId。不满足的 agent 会在数据面上收到 401/403/409，且只会静默重试，不会自动重注册。
  - **归属不符统一返回 404**：与「命令/任务不存在」同码同文案，避免用 403 泄露他人实例是否存在。
  - **发现端点收窄**：`/discovery` 的 namespace 缺省时收敛到调用者身份所属环境，不再返回全环境拓扑。


### 修复

- **定时 E2E 归档被自身凭据文件误阻断**：FR-276 让 agent 凭据独立成 `agent-credentials.json` 并写入真实 token，而归档敏感内容扫描的候选集合是「整个 `mc-testkit` 目录」，**远大于真实上传范围**（工作流只上传 `.tmp/*.log`、`mc-testkit/**/*.log` 与 `mc-testkit/results/**`）。于是这个**根本不会被上传**的运行期文件被当成泄漏，报「归档候选文件含动态 accessToken」并阻断归档——扫描面一旦大于上传面，正常产物就会被误判。现候选集合改为与上传范围逐条对齐：`.tmp` 仅顶层 `*.log`，`mc-testkit` 递归 `*.log` 与 `results/**`。新增回归测试钉住两侧一致性（含「凭据 / `identity.yml` / `pushed-config.json` 不得入选」与「`results/**` 必须入选」）。

- **浏览结果正文长期留存**：直执浏览的结果写入后没有独立有效期，而清理器只处理已过期的 active grant、命令过期清理也不覆盖 `done` 状态——客户端断开或未读取结果时，文件正文会一直留在数据库。现为浏览结果新增独立过期时间（写入即设 5 分钟期限），清理器按期限清除未消费的 `done` 正文，不再依赖 grant；无 grant 与已完成未读取两条路径均有测试覆盖。

- **`GET /browse` 收回副作用**：该端点此前不带参数调用会创建命令并写审计，浏览器重试或客户端重复请求都可能重复下发。现改为只读取指定 `commandId` 的一次性结果，缺少或非法 `commandId` 返回 `400`，创建命令统一由 `POST /browse` 承担。

- **文件预览与差异的 `serverId` 解析歧义**：此前按全局 `serverId` 取首条记录，但 Server 的唯一键是 `(namespace_id, server_id)`——不同命名空间存在同名 `serverId` 时，可能解析到不确定的实例，进而读取**错误实例同路径的文件**并把审计归到错误命名空间。现预览与差异请求接受可选的 `namespaceId`，按命名空间与服务 ID 联合解析；未提供 `namespaceId` 时只接受全局唯一的 `serverId`，遇到歧义不猜测。

- **日志直执的单活跃限速竞态**：原实现"先统计活跃命令、再创建命令"，统计未绑定创建事务，并发请求可同时读到 0 而各自创建命令，违反单活跃限制。现按命名空间与服务 ID 串行化检查并绑定到创建事务，16 路并发测试断言恰有一条活跃命令（`go test -race` 通过）。

- **消息 payload 读取缺作用域校验与审计归属**：服务此前按全局 `messageId` 直接查正文，请求携带的 `envId` / `namespaceId` 不参与约束，且审计未写入 `NamespaceCode`，导致按命名空间检索审计时缺归属。现在先读消息元数据校验其命名空间属于本次观测范围，再读正文；审计写入对应命名空间。

- **日志解码失败被误报为"没有日志"**：`GetLatest` 忽略 JSON 解码失败，随后 `ReadLatest` 会把空行结果当作成功读取写审计并返回。现解码失败直接返回错误，不写成功读取审计，避免存储损坏时表现为"日志为空"而误导排障。

- **动画未尊重"减少动态效果"偏好**：表格箭头位移动画、CPU 进度条宽度过渡在 `prefers-reduced-motion` 下仍生效。现对新增动画补 `motion-reduce` 降级。

- **CPU 占用首屏 100% 失真**：原实现每次请求现调 `Percent(0)`，分母是「上次调用到本次」的时间差；控制面长时间无人访问后首次请求的分母被拉到数小时，把「就绪以来的平均值」当作当前占用——实测首屏显示 **100%** 并转警告色，第二次采样才回落到真实值 1%。现改为常驻后台协程**固定 5 秒采样写内存、端点请求只读缓存**：分母恒定、基线不再过期，请求路径不再做系统调用，采样间隔小于前端 8 秒轮询可保证每次请求都读到新样本。首个样本产出前降级显示「—」，不拿未就绪的值冒充真实占用。
  - **过旧基线直接丢弃**：采样间隔超过 2 分钟时只重建基线并降级为不可用（走既有「—」路径，8 秒后下一次采样给出真实值），彻底消除长时间空闲后的失真读数。

- **内容直读在前端不可用（功能性回归）**：后端按 ADR-0093 改为直读返回正文后，前端仍按「创建审批票据 → 等审批 → 消费授权」处理，响应里没有授权对象，页面直接抛「审批结果未提供可消费授权」，用户看不到任何内容。现 API 层改为直读命名（读取消息 payload / 预览资产 / 读取文件差异），按后端实际响应定义类型，移除旧审批封装与已无调用方的授权消费函数；消息 payload 弹窗改为**填原因后直接读取**并展示正文、哈希与大小，关闭即清空原因与结果，审计由后端在返回正文之前完成。devmock 同步改为直读返回，mock 与契约保持一致。
  - **命名空间随请求传递**：资产预览保留行上的 `namespaceId` 并传给后端，文件差异左右两侧分别携带，避免同名 `serverId` 跨命名空间解析。
  - **差异面板绑定命名空间**：左右选择改为携带 `namespaceId` 的对象，切换命名空间时清空选择、路径与结果，并在请求回调里比对当前命名空间，避免旧请求回写到新范围。变更单内的文件差异读取仍返回 `409` 走审批，未改动。

- **配置变更派发的监听器隔离（归真 FR-16「下游 SDK 接入包」）**：`EffectiveConfigView.fireChanged` 此前是裸 `for` 循环、无逐监听器兜错——**一个业务插件的重载回调抛异常，会让其后所有插件收不到本次配置变更通知，静默停留在旧配置**。该缺陷落在 FR-16 已交付的「配置订阅桥」能力内（`agent-kit` 的 `subscribeConfig` 依赖它派发），故 FR-16 由 `已交付` 退回 `开发中`，修复完成后随 FR-274 一并重新交付。
  - **逐监听器独立兜错**：改为 catch `Throwable` 而非 `Exception`——插件侧 `NoClassDefFoundError` / `LinkageError` 在 `agent-api` 版本不匹配时很常见，只兜 `Exception` 会让异常逃逸并打死交付命令执行线程，连回执都发不出去。
  - **聚合失败清单**：`fireChanged` 返回 `ConfigReloadReport`（逐监听器 `PluginReloadOutcome` + `failureSummary()`），两个平台壳（Bukkit / Bungee）在有失败时写 ERROR 日志，不再静默无痕。
  - **迭代快照**：派发前对监听器表取快照，避免监听器在回调内注销自身导致 `ConcurrentHashMap` 弱一致迭代漏派发。
  - **测试**：新增 `EffectiveConfigViewFireChangedTest` 6 例（抛异常不阻断其余、抛 `Error` 也被兜住、全成功无失败、无监听器空报告、注销后不派发、失败摘要含计数与插件标识）；`agent-core` 全量 737 例通过，`agent-bukkit` / `agent-bungee` 编译通过。
  - **后续**：重载结果传导为交付 ACK 见 FR-274，交付失败告警见 FR-275。

- **真机验收发现的两处链路断点（FR-274）**：单测与前后端门禁全绿，但真实 Paper + 真控制面的链路上 reload 明细始终落不到库——两处断点各自都能让 `change_target.reload_report` 恒为空，而 `error` 文本看起来「一切正常」，属最危险的一类静默丢数据。
  - **失败回执未携带 reload 段（agent 侧）**：`DeliveryCommandExecutor.failResultWithState` 构造回执时没有传 `reload`，失败路径（恰恰最需要明细的路径）把结构化结果整段丢弃。改为增加 `reload` 参数并由 `publishConfigChanged` 失败分支传入。
  - **回执入口未写入 result_detail（控制面侧）**：`deliveryResultDetail` 组装 `agent_command.result_detail` 时只写计数与 error、漏了 `reload`，推进器从 result_detail 反解时恒拿到 `nil`。改为 `input.Reload != nil` 时写入。
  - **回归锁**：新增 `hot_reload 插件上报失败时回执携带 reload 段`（并含「派发整体异常时**不得**伪造插件结果」——不知道就不编，是「不得假报」的另一面）、`TestDeliveryResultDetailCarriesReload`、`TestDeliveryResultDetailOmitsReloadForOldAgent`。
  - **顺带修 E2E 环境**：`agent-e2e` 两份模板的 TabooLib 运行期仓库原指向 `repo.tabooproject.org`，而 `wcpe` 定制库只托管在 `repo.wcpe.top`，导致 agent 插件在 Paper 内加载失败；已改指向后者（与 `build.gradle.kts` 注释一致）。
  - **真机验收结论**：`apps/server/test/e2e/hotreload` 通过（167.6s，真控制面 + Paper 1.20.4 + 真 BeaconAgent + 真业务插件），取证见 [delivery-reload-ack-acceptance](docs/specs/delivery-reload-ack-acceptance.md) §2。

- **归档库连接的等待预算从未收紧，连接等待防护在第二条连接上等于不存在（回归，本次 review 发现）**：`store.OpenArchive` 复用 `newDialector`，而后者一律以装配期口径 `boot=true` 建池——拿到的是初始预算为 `bootstrapTimeout`（30 分钟）的包装池，且**没有任何自动收紧**。主库在 `store.Open` 里显式调 `SetRuntimeBudget` 收回运行期值，归档库漏了这一步，于是 30 分钟预算被带到运行期：归档连接上的每条语句与每次取连接都按 30 分钟等待——正是本批「把无限挂起变快速失败」要消灭的形态，在第二条连接上缺席。
  - **修复**：`OpenArchive` 在建连接后补 `SetRuntimeBudget(db.ConnPool, archiveDB.CallTimeoutMs, archiveDB.TxTimeoutMs)`，与主库同口径；订正原注释「池参数与连接等待防护都已在 newDialector 内设好（与主库同一口径）」——该表述在收紧缺失时是错的。
  - 影响面与配套修复：`/admin/v2/archive/overview` 的归档侧行数统计、归档连通性探测，以及**冷查询**（`includeArchived`）的归档侧读取。**冷查询必须配套**——它是无 LIMIT 的全区间读（逐日表扫描、多服倍增），此前因该路径预算停在装配期 30 分钟而「碰巧」不受影响；收紧后若不显式绑定长期限，就会把「慢查询」变成「不可用查询」，与 v2-hot-cold-archive §4.4 向前端承诺的「本次查询包含归档库，可能较慢」直接冲突。故同时按次绑定 `coldQueryArchiveTimeout`（30 分钟，与归档数据面 `archiveLongQueryTimeout` 同口径），绑定点在冷查询的归档侧入口（`fetchColdSide` 与两个 `QueryRangeCold`）——**按次派生而非装配期一次性绑定**：`WithContext` 绑的 ctx 过了期限即永久失效，装配期绑定会让冷查询在进程启动 N 分钟后全部失败。
  - **测试**：新增 `TestOpenArchiveRestoresRuntimeBudget`（断言归档连接的实际预算被收紧为用户值；移除修复即报「实际 30m0s——装配期口径未收回」）与 `TestColdQueryBindsLongBudgetOnArchiveSide`（捕获归档侧查询的 ctx 期限，断言其为长期限而非秒级；移除绑定即报「未捕获到任何期限」）。

- **「持锁做 DB」守卫的开关解析与校验端不同口径，提交 `TRUE` 会静默不生效（本次 review 发现）**：`debug.lock-db-guard-enabled` **不在** `dangerousSettingKeys` 中，故它走的是 `SettingsService.Update` 这条活路径；而校验端 `validateSettingValue` 对 bool 用 `strconv.ParseBool`（接受 `TRUE` / `1` / `t`），消费端却用 `value == "true"` 字面比较。提交 `TRUE` 会「校验通过、落库成功、设置页显示已开，而守卫实际没开」——正是要消灭的静默失效。此前只修了 `applyDangerousInTx` 的 afterCommit 分支（该键根本走不到），活路径遗漏。
  - **修复**：`Update` 与 afterCommit 两处统一改用 `parseBoolSetting`（与校验端同口径）。
  - **测试**：新增 `TestUpdateLockDBGuardAcceptsParseBoolForms`，覆盖 `ParseBool` 接受的全部真值/假值写法；改回字面比较即报「提交 \"TRUE\" 后守卫应开启……热改静默失效」。

- **`online` 字段曾是「身份占位」而非真实在线状态，会给出假阳性（运维脚本会误判已死进程为在线）**：`GET /admin/v2/servers` 等端点暴露的 `online` 字段原判据是 `agent_identity.status = active`（身份表），而身份表在**进程被杀后没有写点把它改回去**——实测把服务进程停掉数分钟后该字段仍为 `true`，运维据此得出「还活着」。同服务内的 `serverOnline` 本就使用运行态注册表口径，列表路径却另用占位口径，两处口径漂移是根因。
  - **改为运行时口径**：抽 `instanceUsable`（`online` 或 `degraded` 均算在线）作单一判据，供 `/admin/v2/servers` 列表、单台详情、生命周期影响预览三处共用；`loadOnlineServerKeys` 重写为读运行态注册表，并按 `AlertOrphanMatchKey` 同范式归一 namespace code（大小写/空白差异不再导致漏配）。装配点漏注入注册表会打 WARN 留痕，不再静默把全部实例判为离线（`AssetService` 同步改为构造注入）。
  - **性能**：为批量读取注册表新增 `runtime.Registry.ForEach`（持读锁零拷贝遍历，只透出标量），替代原先每次调用都深拷贝整个注册表的 `List(Filter{})`——列表分页端点不再为几百条结果付 O(总实例数) 的拷贝代价。
  - **测试**：五态矩阵用例（注册表 online / degraded / lost / 身份 active 但注册表无条目 / 仅别的 namespace 在线）+ 跨视图口径一致性用例；把实现换回旧身份口径时四条连挂，确认判据有效。
  - 规格：[v2-zone-authority](docs/specs/v2-zone-authority.md)（在线/健康真源）+ [API.md](docs/API.md)。

- **批量导入文件的真实容量被标准库卡在约 498，多文件上传必然失败且只回笼统「参数错误」（生产压测 S3 用例）**：`POST /admin/v1/files/import` 声明单次最多 2000 个文件（`service.MaxImportFiles`），但 handler 走 `r.ParseMultipartForm`，而 Go 标准库 `mime/multipart` 内部有硬编码的 `maxParts = 1000`（不可配置），每个导入文件占 `files` + `paths` 两个部件，故部件数一到 `2 × 文件数 + 文本字段数 > 1000` 即报 `multipart: message too large`——实到 **497～498 个文件**（文本字段越多上限越低；实测 3 个文本字段时 498 通过 / 499 失败，6 个时 498 即失败）。`len(fileHeaders) > service.MaxImportFiles` 那道检查因此**永远是死代码**，声明的 2000 从未可达。失败又被笼统归成 `400 INVALID_PARAM`「参数错误」，运维无从得知真实原因（既不知道是文件太多，也不知道该拆批）。
  - **改为流式解析**：`handler.FileHandler.Import` 改用 `r.MultipartReader()` 逐部件读取（不再调 `ParseMultipartForm`，也不再依赖 `r.MultipartForm`），按部件名分流 `namespace` / `group` / `comment` / `reason` / `paths` 文本字段与 `files` 文件部件，**2000 的文件数声明真正可达**。既有语义逐条保持不变：`paths` 与 `files` 必须等长且按提交顺序对齐（第 i 个 `paths` ↔ 第 i 个 `files`，与前端交错提交还是先全 `paths` 后全 `files` 无关）、单文件 `MaxFileContentBytes`、聚合 `MaxImportTotalBytes`、path 安全与目标组校验仍由 service 兜底。
  - **错误可诊断（ADR-0057）**：文件数超限改为 `422 TOO_MANY_FILES` 且说明**带上实际上限数字**（不再与解析失败混为一谈）；`paths` 与 `files` 数量不一致的 `400 INVALID_PARAM` 带上两个数量；multipart 解析失败（非 `multipart/form-data`、boundary 缺失、请求体超上限、部件头损坏等）保留 `400 INVALID_PARAM` 但**带上脱敏后的底层原因**，不再只有笼统「参数错误」。
  - **内存与落盘保护自建**（流式模式下标准库的「内存阈值 + 落临时文件」兜底不再生效）：文本部件限读 4KiB；文件部件限读「单文件上限 + 1 字节」，超大部件只读 1MiB + 1 字节即拒；聚合字节达 `MaxImportTotalBytes` 立即中断；第 `MaxImportFiles + 1` 个 `files` 部件在其字节被读取**之前**即拒；部件总数限 `2 × 2000 + 16`（堵住未知部件的无界解析）；请求体总量另设上限兜底。最坏内存驻留 ≈ 聚合上限 + 单文件上限，且**全程不落任何临时文件**（旧实现经 `ParseMultipartForm` 会无限落盘）。
  - **测试**：新增 8 个 handler 用例——600 个文件（1203 个部件，旧实现必失败）受理、恰好 `MaxImportFiles`（2000）受理、2001 个文件被拒且错误含上限数字、`paths`/`files` 错位被拒、单个超大文件部件 / 单个超大文本部件 / 聚合字节超限 / 非 multipart 请求被安全拒绝、部件总数超限被拒，另加白盒用例锁定两种提交布局下的顺序对齐（内容落错 path 会静默污染文件树）。
  - 规格：[config-import-upload](docs/specs/config-import-upload.md)。

- **根治：单连接池下「审批批准」与「推进器 tick」反序获取两资源互等（生产 P0，2026-10-10）**：生产环境（sqlite）于 02:41:05 走完「建单 → 提审 → 批准」后，**所有需访问 DB 的 HTTP 端点永久挂起** 25 分钟（`healthz` / `metrics` 等不查库端点始终 200，掩盖了故障范围），靠重启恢复。**玩家不受影响**——Agent 持本地快照 fail-static，11 台生产服照常服务。本条与上条（连接池纵深防御）的关系：上条只抬高成环门槛，**本条才是消除环本身**。
  - **根因（两资源反序获取）**：① 审批批准执行**持连接 → 等编排锁**（`approval_worker.go` 的 `db.Transaction` 取走唯一连接 → `applyStartApprovedInTx` 请求 `s.mu`）；② 推进器 tick **持编排锁 → 等连接**（`advanceActiveOrders` 先取 `s.mu`，随后整轮 `ListActiveOrders` / `loadOrderRuntime` / `advanceOrder` / `refreshBlobReferences` 全是 DB 访问）。池内仅一条连接时无第三方可破环。
  - **为何不可自愈**：审批租约回收（`claimNext`）自身也要 DB 连接，连接被环占住 ⇒ 租约永不回收、worker 永不重试。与现场「`lease_until` 过期 20+ 分钟仍停 `executing`、`created_at == updated_at`（从未推进）」完全吻合。
  - **为何 `busy_timeout(5000)` 无效**：**等待发生在 Go 层 `database/sql` 连接池排队，根本没进到 SQLite 层；`busy_timeout` 只管 SQLite 文件锁，两套机制无关。**
**（2026-10-10 复核订正）标准库的连接等待其实**尊重 ctx**（`database/sql/sql.go` 的 `db.conn(ctx)` 明确 `select { case <-ctx.Done(): return nil, ctx.Err() }`），实测带 deadline 的 `WithContext` 约 600ms 准时返回。**真正的放大器是本项目主力写法 `db.Transaction(func(tx *gorm.DB) error {...})` 不传 ctx**（gorm 默认 `Statement.Context = context.Background()`，永不取消）——标准库给了超时能力，是调用侧没给它能超时的 ctx。该结论直接决定后续加固方向：**给持锁站点的事务加 ctx 超时即可把「永久挂起」变成「快速失败」**。
  - **修复①——推进器 tick 不再持编排锁**：`advanceActiveOrders` 整轮移除 `s.mu`。与控制操作的互斥**下沉到各写点的 CAS 前态**：tick 的每次状态迁移都是带前态条件的单表 CAS（`UpdateTargetCAS` / `UpdateBatchCAS` / `UpdateStatusCAS`）或小事务，控制操作并发改状态时 tick 的 CAS 直接未命中而不误动。唯一无法用 CAS 表达的「暂停后不得再下发新目标」由 `dispatchPending` 事务内新增的「单仍 rolling」守卫精确覆盖。这是 `.claude/rules/testing-and-quality.md` §3「DB IO 一律在锁外」在交付域的具体落实——该条款此前就被违反，只是未覆盖到 tick 路径。
  - **修复②——审批批准执行不再持连接等锁**：`applyStartApprovedInTx` 移除 `s.mu`。它是全包**唯一**持锁的 `*InTx` 变体，其余五个（`applyResumeInTx` / `applyRollbackInTx` / `applyRollbackTargetsInTx` / `persistConfirmInTx` / `applyFinishRollbackInTx`）本就不持——去掉后反而**统一了口径**。不削弱互斥的三重依据：状态迁移由 `UpdateStatusCAS(approved→rolling)` 定序；审批执行在进程内串行（单个 worker goroutine）；本函数不读写 `s.mu` 保护的任何内存（`observeByOrder` / `stallByOrder` 各由独立叶子锁保护，启动路径零引用）。**FR-259 的「两步同事务」语义不变**。
  - **测试**：新增两个复现用例（生产同款 sqlite + `MaxOpenConns=1`，驱动**真审批 worker + 真推进器**）——`TestAdvanceTickMustNotHoldMutexWhileWaitingForConnection` 与 `TestApprovalExecutionDeadlocksWithAdvanceTickOnSingleConnection`：修复前稳定失败（前者断言「tick 在等连接期间仍持 mu，db_in_use=1」；后者 10.6s 死锁超时并检出三方长停），修复后 **0.7s 通过**；另加单连接池下「审批执行期间不持 mu 等连接」的锁不变量用例。**既有测试集为何漏掉**：测试库是 MySQL + `MaxOpenConns: 2`（`testsupport/db.go`），驱动不同且多一条连接可破环——**结构性地无法触发本环**，故这些用例是首次覆盖该路径。
  - **规格**：[control-plane-db-pool-and-runtime-profiling](docs/specs/control-plane-db-pool-and-runtime-profiling.md)。

- **sqlite 默认连接池回退到 1 导致永久互等（纵深防御）**：生产 P0（2026-10-10 02:41:05）——sqlite + `max-open-conns: 1` 下，审批批准执行「持连接等内锁」与推进器 tick「持内锁等连接」反序获取两条资源，池内没有第三条连接可打破环，双方**永久互等、不可自愈，只能重启恢复**（现场审批行停在 `executing`、lease 过期 20+ 分钟无人回收，所有需 DB 的端点全部挂起，进程 37 线程全 `futex_wait`、WAL 零推进）。
  - **样例默认值收口**：`config.example.yml` 的 `max-open-conns` 由 1 改为 **4**、`max-idle-conns` 由 1 改为 **2**，与 `config.Default()` 既有值对齐。此前内置默认是 4 而样例是 1，而**样例才是首启释放为生产 `config.yml` 的模板**（`EnsureConfigFile`），即生产实际拿到的是 1——两者不一致本身即是缺陷。
  - **必须配套 `_txlock=immediate`（本次实测的关键发现）**：只把池调大反而会把「永久挂起」变成「频繁写失败」。sqlite 默认 DEFERRED 事务在 BEGIN 时不取锁，第一条写语句才把读锁升级为写锁，而 **WAL 下该升级不可等待**——若另一事务已改过该页，升级立即返回 `SQLITE_BUSY(5)` / `BUSY_SNAPSHOT(517)`，`busy_timeout` 完全不生效。实测池=4、8 并发各 15 轮「事务内先读后写」共 120 个事务：**DEFERRED 失败约 100–107/120（单次抽样有波动；四次复跑实测区间），加 `_txlock=immediate` 后 0/120（稳定）**。故 `store` 层现为 sqlite DSN 自动注入 `_txlock=immediate`（把竞争前移到 BEGIN 处等待；已显式指定 `_txlock` 的 DSN 尊重用户配置），与既有 WAL / `busy_timeout` 注入合成完整的多连接前提。
  - **明确不根治**：池被 N 个外层事务占满时，N 个参与者仍可闭合成环（实测池=2/4/8 全部永久互等）。给到 4 只是把「1 条即死」抬高成「需同时占满 4 条」，属**纵深防御**而非修复；环本身的根治在同批另两组（审批事务不持连接等锁、推进器 tick 不持锁等连接）。
  - **测试**：`applySQLiteTxLock` 注入与不覆盖语义逐例断言；新增并发回归用例「池=4 下『先读后写』事务零失败」——移除注入即变红（已反向验证：同一用例失败 28/40）。规格与完整实测数据见 [control-plane-db-pool-and-runtime-profiling](docs/specs/control-plane-db-pool-and-runtime-profiling.md)。

- **DB 等待改为有上限：把「永久挂起」变成「快速失败」+ 机器强制「DB IO 一律在锁外」（生产 P0 加固，2026-10-10）**：上两条分别根治了环的两半并抬高成环门槛，但事故里**真正让故障放大成 25 分钟不可自愈的，是「等待没有上限」**——只要还有任何一条「持锁等连接」的路径，同类事故就会重现。本条补齐三件事：等待有上限、写法有守卫、残留站点清零。
  - **认知订正（先纠正事故记录里的技术断言）**：此前记的「等待发生在 Go 层连接池排队、**不读 ctx、无超时**」**不成立**。`database/sql` 的 `db.conn(ctx)` 在池满进等待队列时明确 `select { case <-ctx.Done(): return nil, ctx.Err() }`，带 deadline 的 `WithContext` 实测约 600ms 准时返回。**真正的放大器是本仓主力写法 `db.Transaction(func(tx *gorm.DB) error {...})` 不传 ctx**（gorm 默认 `context.Background()`，永不取消）——标准库给了超时能力，是调用侧没给它能超时的 ctx。订正后加固方向从「做不到」变为「一处改动覆盖全部调用点」。
  - **连接等待预算（一处改动覆盖全部调用点）**：`store` 层包一层 `gorm.ConnPool`，为**所有**经 gorm 的语句与事务补预算，业务代码零改动、零逐个改 ctx。新增配置 `call-timeout-ms`（默认 **5000**，管「等连接」）与 `tx-timeout-ms`（默认 **60000**，管「事务寿命」），超时对外报 `503` + 业务码 `DB_WAIT_TIMEOUT` + 可读原因「等 DB 连接超时（可能是连接池耗尽或有长事务占用）」，让运维直接定位方向。**必须两阶段**：`database/sql` 会把事务的 ctx 绑到**事务寿命**上（`beginDC` 内 `go tx.awaitDone()`，ctx.Done 一到立即回滚），若用同一个短预算既管取连接又管事务寿命，任何活过该预算的正常事务都会被中途掐断——本仓最长事务是文件批量导入 2000 文件（实测 8.5s），用 5s 管事务寿命会直接误杀。实测两阶段**不损失性能**（300 次事务、池上限 4：单阶段 743ms / 两阶段 581ms，反而更快，因复用了刚占用的那条连接）。
  - **为什么不用 gorm 内建旋钮（实测对照）**：`DefaultTransactionTimeout` 只覆盖事务（`db.First` 裸查询仍挂起）；`DefaultContextTimeout` 只覆盖 Execute 注入（`Begin` 取连接的 ctx 路径不命中，`db.Transaction` 仍挂起）；ConnPool 包装层两者都覆盖。
  - **装配点是易错处（曾一度写错并已实测纠正）**：包装层必须经 **dialector 的 `Conn` 字段**注入，**不能**在 `gorm.Open` 之后赋 `db.ConnPool`——后者实测包装层命中 **0 次**（`gorm.Open` 末尾会把 `db.ConnPool` 固化进 `db.Statement.ConnPool`，而后续 `getInstance()` 取的是语句级那个字段），防护会形同虚设且不留任何迹象。已加专门用例锁定该装配点，防回归。
  - **顺手修掉一个「加防护反引入新故障」**：`call-timeout-ms` 是给在线业务语句定值的，但它同样约束**单条语句执行**，而 `AutoMigrate` 在 MySQL 大表上是一条 `ALTER TABLE`（实测单条语句预算是硬约束、到点即被掐断且无法续跑）。若沿用秒级预算，升级时一次慢 DDL 就会让控制面**再也起不来**（AutoMigrate 失败即 fail-fast）。故启动期建表 / 存量回填走独立期限（30 分钟）：够覆盖大表 DDL，又仍是有界值。
  - **锁内 DB 访问运行时守卫（防回归，把规范变成机器判据）**：新增 `internal/pkg/lockguard`，在 GORM 六个处理器各挂 `Before("*")` 锚点（该锚点**先于取连接**触发，故捕获的是 DB 访问**意图**，覆盖事故里最危险的「已持锁、正排在连接池队列上」那一态）。**关键设计决定**：常见做法用裸 `TryLock` 判定，但 `sync.Mutex` 不可重入，**TryLock 失败只说明锁被「某人」持有、不能说明被「自己」持有**，于是「A 持锁做非 DB 工作、B 做 DB 访问」会被误报——而并发正是本仓常态。故改为**按持有者 goroutine id 精确归属**，从根上消除该类误报。成本经快速路径控制（先读一个全局持有计数，为 0 时直接返回、**根本不取 goroutine id**：实测 6ns vs 5.8µs）。生产**只记 ERROR 日志、不 panic**（事故教训正是「不查库端点始终 200 掩盖了故障范围」，panic 会把「部分端点慢」升级为「进程崩溃」），经设置项 `debug.lock-db-guard-enabled` **默认关**、诊断窗口热开。
  - **控制操作去锁（环的放大器清零）**：`Pause` / `Cancel` 是仍持编排锁做 DB 的 HTTP 直连入口，只要有持锁方在等连接，这些端点就会跟着挂起。现按既有 `*InTx` 口径去掉 `s.mu`，互斥改由 CAS 前态承担：主迁移 `UpdateStatusCAS(rolling|paused → …)` 带前态条件（并发下至多一次命中，另一个必得 409）；`Cancel` 的收口更新（在途目标→failed、pending 批/目标→skipped）都是 `WHERE status IN (前态)` 的条件批量更新、**幂等**，故「紧急终止」语义不被削弱。
  - **测试（判别力优先）**：连接等待预算 11 个用例（池占满时裸查询/事务**准时失败**、**长事务不误杀**——防退化成一阶段、不覆盖调用方 deadline 的语句与事务两路、多轮含回滚路径后**无连接泄漏**、装配点全路径覆盖、预算语义）；守卫 6 个用例（**先自校准再断言**：不持锁不误报、持锁必捕获；精确归属排除误报；六个处理器逐一覆盖；包装锁与 `sync.Mutex` 语义一致）；控制操作去锁用例把 `Pause`/`Cancel` 移入观察窗断言零违规。**已用负向对照验证判别力**：把 `s.mu.Lock()` 加回 `Pause` 即失败并精确指认违规调用点（`requireChangeOrder`）。
  - **规格**：[control-plane-db-pool-and-runtime-profiling](docs/specs/control-plane-db-pool-and-runtime-profiling.md) §2A / §2B / §2C。

- **上述三块防护的独立评审收口（三处 P1，2026-10-10）**：第一轮交付后经独立评审复检出三处会让防护**自身**成为故障源或漏防的问题，逐条处置如下（完整理由与实测见规格 §4）。
  - **健康探测没有预算（P1-1）**：包装层只提供 `Ping()` 直通，而运行期调用方拿到的恰是**原生池**（`db.DB()` → `GetDBConn()` → `p.inner`），`(*sql.DB).Ping()` 内部走 `context.Background()`，池耗尽时**无界等待**——于是「所有需 DB 端点挂起」的症状会在 `/api/system/status` 与归档可达性探测上原样复现，而这两条正是排障最需要的。现新增 `store.BoundedPinger` / `NewBoundedPinger`（经类型断言取包装层、继承 `call-timeout-ms`；拿不到则回退原生池的 `PingContext`），`dbPinger` 接口改为带 ctx，并在 `SystemService` 侧另给 5s 调用侧上限。**保留无预算的 `Ping()` 是刻意的**：`gorm.Open` 的启动期自动 Ping 只认它，且启动期不能套秒级预算（慢启动首连超 5s 会把「能起来」变成「起不来」）。
  - **归档长查询被预算误杀（P1-2）**：`database/sql` 的语句 ctx **同时**管「等连接」「执行」与 `Rows` 生存期，而 `call-timeout-ms`（5s）是按在线业务语句定值的（实测中位 1.482ms）。归档的存在理由就是大表，验证步有 `COUNT(*)`、全量主键 `Pluck`、`IN ?` 大集合、`applyRange` 全区间等**按设计无 LIMIT** 的查询——保护上线后它们在 5s 处被掐断，`runVerify` 失败 → 任务失败，**表越大越必然失败**，等于把归档从「慢」变成「不可用」。现归档 runner 的两库在整单范围内绑定 `archiveLongQueryTimeout`（30 分钟，与 `bootstrapTimeout` 同源口径、仍有界），基线用 `context.Background()` 以与「关停后保持 running 续跑」的设计相容。**未采用「分块 + 游标」备选**：会改变 `pickArchiveSample` 的确定性取样集合、进而改变校验语义，属校验设计重写而非防护层修补。
  - **归档服务仍持锁做 DB（P1-3）**：`archive_service.go` 三处持 `s.mu` 做 DB（`CreateJob` 的 `HasActiveJob` 与前者的 `hotDB.Transaction`、`RetryJob` / `CancelJob` 的 `GetJob`），该锁是不受守卫观测的普通 `sync.Mutex`，而省略理由宣称「其余锁持有期间不做 DB 访问」——「系统性防护」在第二处服务上落空。现 `mu` 改 `lockguard.Mutex`、新增 `ArchiveService.AttachLockDBGuard()` 并在启动装配处补挂第二份守卫。**未按 A 路径（DB 移出锁外 + CAS 定序）改**：单飞判据只由 check-then-act 维护，活跃集是条件集合、两种方言都写不出部分唯一索引，改 CAS 会让两个并发 `CreateJob` 双双插入，把「至多一个」降级成「通常一个」——语义削弱而非加固；且本锁没有「持连接等它」的对偶（worker 全程不取它），不构成环。
  - **归属判据补一刀（评审未提，实测发现）**：`wrapTimeout` 原先只看「本层预算是否到点」，不校验底层错误是否真由 ctx 期限驱动。实测预算 300ms + `busy_timeout` 5000ms 时，一次纯 sqlite **写锁竞争**耗时 **5.01s** 才返回 `SQLITE_BUSY`，却被贴成「等 DB 连接超时（可能是连接池耗尽）」——对运维是方向性误导。现增加 `errors.Is(err, context.DeadlineExceeded)` 判据，池排队那一路覆盖不受损；并记录取值建议：`busy_timeout` 应显著小于 `call-timeout-ms`，让两类超时各归其位（默认 DSN 两者同为 5000 属临界形态）。
  - **P2 清单同步处置**：注释与配置漂移（`max-open-conns` 四处旧表述改为历史口径，并**新增样例与内置默认的漂移守卫用例**——该漂移正是 P0 事故的直接成因）；服务级用例改为**复用出厂守卫**而非自造 TryLock 探针（两者误报方向不同，判据分叉会让「用例通过」与「生产不报警」同时成立）；tick 用例文件头的控制操作范围说明订正为现状（`Pause`/`Cancel` 已不持锁）；`DefaultTxTimeoutMs` 的「保证 60s 内**释放**连接」改为「**发起**回滚」（回滚实际入队需经 `Conn.grabConn` 的 `closemu` 写锁、会被在途查询排队）；启动装配处注明该守卫在产品路径上是**回归绊线**（仍持 mu 的 `apply*` 系列生产入口全走 `*InTx`、只剩测试调用）。
  - **测试**：新增健康探测预算 3 例（池满准时失败——去掉包装层分支即挂到 testing 超时、池空闲必成功、调用方期限不被覆盖也不被误报成池耗尽）；长查询归属 2 例（归档数据面 ctx **必须带长期限且两库都带**——反向验证去掉绑定即红；50ms 极紧预算下经 `CreateJob` + `drainActive` 整单端到端成功）；归档锁内 DB 纳入观测 1 例（有牙 / 命中 / 关闭零噪声三段）；文件锁竞争不得被报成池耗尽 1 例（修复前必红）；样例与默认不漂移 1 例（反向验证改回 1 即红并指出两值差异）。
  - **规格**：[control-plane-db-pool-and-runtime-profiling](docs/specs/control-plane-db-pool-and-runtime-profiling.md) §4（含 §4.5 P2 清单处置表）。

- **两处阻断门禁的既有缺陷（本轮顺手修掉，均已实测确认非本轮引入）**：验证「防护是否真的落地」时发现门禁本身有两处红灯，它们与防护改动无关，但会让上述全部用例的保护**失效**，故一并修掉。
  - **P0 复现用例的时钟是定时炸弹**：`TestApprovalExecutionMustNotWaitForMutexWhileHoldingConnection` 与 `TestApprovalExecutionDeadlocksWithAdvanceTickOnSingleConnection` 把 fixture 时钟写死为事故时刻 `2026-10-10 02:41:00 UTC`。审批 worker 用该时钟写租约（`claimNext` → `lease_until = clock + 30s`），而许可签发判据在 `authz/authorization.go:527` 用的是**真实** `time.Now()`——于是真实时间一旦越过「写死时刻 + 30 秒」，批准执行再拿不到许可，两条用例**必然**失败（表现为「单未进入 rolling」/「未在 5s 内到达闸门」），与锁序、连接池毫无关系。**决定性实验**：仅把该写死值换成 `time.Now().UTC()`，两条立刻双双转绿。现改为 `p0FixtureClock()`（以真实当前时刻为基准、用例内恒定），既保留「时钟受控」的确定性，又不再与真实时钟比较时过期。**为什么不动生产代码**：给 `executionAdapter` 加可注入时钟只为让测试能写死日期，是把测试的人为约束泄漏进生产接口。
  - **换版验证期存在确定性 data race**：`CheckAndAutoRollback` 在启动后台定时器**之后**才读包级 `verifyDuration`，而测试用 `t.Cleanup` 恢复同一变量——上一个用例遗留的定时器 goroutine 与恢复动作并发读写（`-race` 实测 3/3 复现）。现把验证期在**启动 goroutine 之前**读入局部变量：验证期应在进入验证那一刻定下，而不是让后台定时器稍后再去读可能已被改写的全局值（本身就是更正确的语义，不只为了消 race）。

- **`/debug/pprof/*` 从未注册，取证被 SPA 回退静默吞掉**：事故时尝试取 goroutine 转储，`GET /debug/pprof/goroutine` **返回 200**，但内容其实是内嵌前端的 `index.html`——这些路径从未注册，请求一路落到 `r.NotFound(h.Web.ServeHTTP)` 的 SPA history 回退。于是「200 + HTML」被误读成「已拿到转储」，环图只能靠代码推理 + 测试复现，**无生产栈佐证**。
  - **全量注册且优先于回退**：索引页 / `cmdline` / `profile` / `symbol` / `trace` 与 `goroutine`、`heap`、`allocs`、`block`、`mutex`、`threadcreate` 六个 profile 全部显式注册为 GET，并置于 `NotFound` 之前（chi 具名路由优先，不再被 SPA 回退接走）；无尾斜杠的 `/debug/pprof` 301 到标准前缀。刻意沿用标准库前缀，否则 `go tool pprof` / `go tool trace` 与现成排障文档全部失效。
  - **不裸暴露**：复用管理面鉴权中间件（登录令牌 / API 密钥，缺 / 错 / 过期 `401`）并叠加 `requireFullRole`（readonly 角色与只读密钥 `403`）。理由是 pprof 暴露进程内部态（**堆转储可能含内存中的配置明文与凭据**），且 CPU profile / trace 会长时间占用 CPU，属仓库既有的「GET 但有真实副作用」归类。未采用「仅本机监听 / 独立端口」（与 ADR-0002 单二进制同端口冲突，且事故常需远程排障）与「仅 debug 开关启用」（会在最需要它时恰好不可用）。
  - **测试**：端点逐条注册断言、未鉴权 401（缺凭据 / 错令牌 / 错密钥）、有效令牌可取到真实 goroutine 栈（并断言不是 HTML）、readonly 403、不污染管理面路由目录；移除注册即复现事故现象（200 + `index.html`，已反向验证）。
  - **运维口径**：`docs/OPERATIONS.md` §6 补「所有需 DB 的端点都挂起」时的取证步骤（含登录换令牌、读栈要点），并强调**必须在重启前取栈**——互等不可自愈，重启会毁掉唯一的生产证据。

- **变更单终止的目标收口（FR-260）**：`cancel` 只把 `pending` 目标置 `skipped`，不处置 `pushing` / `pushed` / `activating`；而 `cancelled` **不在**推进器装载集 `deliveryActiveOrderStatuses` 内——终止后推进器永不再看这张单，这些在途目标既不通向 `activated` 也不通向 `failed`，成为「既不推进也不收尸」的孤儿：状态墙长期停在中间态，运维也分不清这台到底动没动盘。现在终止事务内按 `cancelInFlightStatuses` 逐个批量 CAS 把它们收口为 `failed` 并落统一脱敏原因「变更单已紧急终止，目标未确认生效」。
  - **收口取 `failed` 而非 `skipped` 是刻意的**：`skipped` 的语义是「从未开始、未动盘」，而这三态都**已经动了盘**（推送覆盖或已下发生效命令），标 `skipped` 会让运维误判「这台没被碰过」从而错过回滚；且这些目标 `pushed_at` 已非空、属回滚候选，只有 `failed` 与「曾覆盖磁盘」的事实自洽。
  - **批一并收终态**：承载在途目标的活动批（`running` / `observing` / `awaiting_confirm`）同样收 `skipped` 并补 `finished_at`——批停在非终态会使其 `finished_at` 恒空、终态批事件永不派生，也与同单已收口的批形态不一致。收口计数进审计 `detail.settled` 使「终止时扫了多少在途目标」可追溯。
  - **测试**：三台分别处 `pushing` / `pushed` / `activating` 时终止 → 全部 `failed` 且带终止原因、库内无在途态残留、批全 `skipped` 且 `finished_at` 非空、终止后再跑两轮推进器目标态不再变化；从未开始的 `pending` 目标仍置 `skipped`（既有语义不回退）。

- **交付 blob 引用保护与清理一致性（FR-261）**：数据面 blob 的生命周期与变更单不同步，四类一致性缺口会让「正在被消费的 blob 悄悄消失」或「磁盘与元数据互不相认」。
  - **引用刷新补全**：`last_referenced_at` 此前只在「模板源上传回执成功」那一刻刷新，保留期一过清理器就会把**仍被活动单消费**的 blob 删掉，目标侧表现为下载 404 且无任何告警（长跑单、久暂停单尤其容易撞到）。现编排器每轮推进与启动时按单批量刷新（新增 `TouchReferencesForOrders`）。
  - **孤儿回收**：清理器每轮扫 `blobs/` 目录，回收两类形态——① 磁盘有文件但元数据无行或非 ready（删文件，防容量泄漏）；② 元数据标 ready 但磁盘文件缺失（删元数据行，使 `Head` 回到「未就绪」而非「以为就绪、直到目标下载才 404」）。**文件名不是 64 位小写 hex 的一律跳过**，防误删本域之外的产物。
  - **上传残留**：`uploading` 残留清理此前只删元数据行、不删盘上文件——文件永久滞留占容量，且后续同 sha 重传会被 `placeBlobFile` 的「目标已存在即视为去重成功」跳过哈希校验，把一段未经校验的内容当成有效 blob。现连带删文件。
  - **MarkReady 行数校验**：此前 `UPDATE` 影响 0 行（占位行已被清理器回收）也静默返回成功，制造「元数据无行却以为上传成功」的幽灵态。现校验影响行数，为 0 返回 `409 blob_upload_slot_lost` 让 agent 安全重传。
  - **测试**：活动单引用 blob 超期不被删、两类孤儿各一条用例、非 sha256 文件不误删、残留清理后盘上文件消失、落账丢槽返回 409。

- **编排推进器停滞检测与自愈（FR-262）**：推进器每 2s 空转一轮，两类「已无事可做且**不会自行恢复**」的停滞此前**没有任何日志 / 告警 / 事件**——运维只看到「单还 rolling 但不动了」，只能翻库猜原因。
  - **两类停滞可见化**：批已到 `awaiting_confirm` 等人工确认（首报 5 min、此后每 30 min 重复）；rolling 且 payload ready 却**根本没有活动批**（批被并发迁走或数据不一致，首报 2 min、此后每 10 min 重复）。WARN 携单号 / 批号 / 停滞时长，并点明卡在哪一类等待上。节律去重，不会每 2s 刷屏；停滞解除（人工确认 / 单终态化）即停止提醒并释放观测状态；正常推进不得误报。
  - **只做可见化、不做自动推进**：本组的「自愈」= 让停滞被发现（WARN + 停滞类型 + 停滞时长），不包含任何自动推进动作——不自动放行推进门（那等于取消这道闸）、不自动补建活动批（「无活动批」往往是数据不一致的信号，自动补批会把不一致固化）。将来要做自动推进须另立 FR 重评推进门语义。
  - **停滞观测独立加锁**：`stallByOrder` 由新增的 `stallMu` 保护而**不复用 `s.mu`**——`clearObserve` 的调用方之一（审批执行适配器的 `afterCommit`）由审批 worker 在事务提交后执行、全程不持 `s.mu`，而推进器在 `mu` 下经 `detectStall` 读写同一张表，两侧构成并发读写（`-race` 实测报 `concurrent map read and map write`，该 fatal 不可 recover）；Go 互斥锁不可重入，复用 `mu` 会让已持 `mu` 的 `Cancel` / `applyConfirmBatch` 路径直接死锁。锁序 `mu → stallMu`，与 `mu → observeMu` 同向。
  - **只报日志、不进告警事件流**：否则「正常等人工确认」会在告警中心刷屏。若将来要「卡住就告警」，需先定阈值口径与降噪策略再单独立项。
  - **CAS 口径统一**：`tripBreaker` 与 `resumeCircuitBatch` 此前丢弃 `UpdateBatchCAS` 的命中结果，并发迁移时照样提交，落到「批未 failed 而单已 paused / rolling」的半截状态且无人知晓；现改为显式判命中——未命中分别走 `errCASSkip`（回滚事务）与 `409 illegal_state`（回报冲突）。
  - **测试**：确认门「未到点不报 → 到点报一次 → 未到间隔不重复 → 过间隔再报 → 确认完成后停报且清观测」四条节律；无活动批的两段阈值；正常推进不误报且不留观测；批 CAS 未命中不再落半截状态；`-race` 并发用例锁定推进器与审批 `afterCommit` 两侧不再有数据竞争。

- **观察窗内存释放与预热口径防呆（FR-265）**：① 自动收单（`advanceRollingBack` 的 `autoFinishRollback`）此前不释放按单索引的内存，而 `clearObserve` 只在确认批与人工终止两条路径上被调用——控制面长跑时终态单的观察窗缓冲与停滞观测**无界累积**；现把释放收敛到统一出口 `releaseTerminalMemory`，由包括自动收单与人工「结束回滚」在内的**全部**终态出口调用（人工结束回滚此前同样不释放）。**结束回滚的释放挂在生产的 afterCommit 上**：`applyFinishRollback` 明写「供同包测试复用」、全仓只有测试调用，生产路径是 `executeDeliveryRollbackFinishInTx`（此前返回 `nil` afterCommit）——释放在测试入口上修好而生产路径照旧泄漏，等于病换个出口复发；故该函数改为返回 `func(){ orchestrator.releaseTerminalMemory(order.ID) }`（与确认批同款写法），`releaseTerminalMemory` 只取 `observeMu` / `stallMu`、不取 `mu`，在 afterCommit 里调用安全。用例走 `registry.ExecuteInTx` + afterCommit 的生产路径断言，只测测试入口拦不住这类偏差。② `restartHealthWarmup`（90s）大于过短的观察窗时，restart 目标在**整段**观察窗里都被排除出健康恶化评估，健康恶化熔断**恒不触发**（分母恒为 0），而界面完全看不出「配了但永不生效」；现在组单 / 编辑期（`applyOrderInput`，创建与编辑共用）拒绝 `restart` + `unhealthyRateThresholdPercent > 0` + `observeWindowSec < 90` 的组合，错误文案直陈后果，让运维当场知道该调大观察窗还是改用非 restart 生效方式。关闭阈值或改用 `push_only` / `hot_reload`（无重启预热期）时短观察窗不受约束。该防呆**只对本次入参触及生效方式 / 健康恶化阈值 / 观察窗三者之一的请求生效**——存量单可能带着历史上合法的短窗组合，无条件校验会让它们连改标题都被 `400` 拒死（错误文案只谈观察窗，运维走不出来），故存量单可继续编辑无关字段，但一旦本次动到相关字段，冲突照样暴露。
  - **测试**：自动收单后观察窗缓冲与停滞观测均被释放；人工结束回滚**经审批 worker 的生产路径**批准后同样释放两者；短窗高危组合在创建与编辑两侧均被拒、观察窗恰为 90s 放行、关闭阈值或非 restart 时短窗放行；存量短窗单在触及三字段前仍可编辑无关字段。

- **交付 blob 无人引用的补偿回收与清理时间源（FR-261 补漏）**：自审时发现「审批回滚补偿删除」此前只在 spec 里论证为无需额外代码，实为漏做——无人引用的 blob 会白等满 7 天保留期；同时发现清理器时间源错用本地时间。
  - **补偿回收**：清理判定拆成两条独立路径——保留期路径（超期且不被非终态单引用）与无人引用路径（不被任何单引用即过 **1 小时短宽限**回收）。**必须拆开**：挂在保留期候选集后面的话，「超保留期候选为空」时整轮早退会吞掉补偿回收（实现期实测正是这样被吞的）。宽限**不为 0**——写入 blob 与「引用它的变更项落库」不在同一事务，瞬时存在「已落盘、引用行未提交」的窗口，零宽限会误删刚上传、马上要被消费的 blob。
  - **TOCTOU 收口（评审 P0）**：`purgeBlob` 改为**先删元数据行、行删成功才删盘**（原「先删盘」在补偿删除路径复发了本 FR 要修的病：并发窗口内删掉刚被引用的 blob，`Head` 按「元数据 ready 但磁盘缺失即未就绪」返回 404）；两条回收路径都在**删除前二次确认引用**，不拿旧快照删活 blob。
  - **approved 纳入引用刷新集合**（评审 P0）：approved 单在「审批通过 → 等模板源上传」的准备期常超 1 小时宽限，只靠启动那一次刷新挡不住。走推进器按状态批量覆盖（`deliveryBlobReferenceRefreshStatuses`），不碰 `delivery_order_service.go`。
  - **时间源**：清理器 `now` 由 `time.Now` 改为 `time.Now().UTC`。`last_referenced_at` 全链路以 UTC 落库，用本地时间相减会整体偏移一个时区差——**UTC+8 机器上等于把保留期判定提前 8 小时**，实测会误删仍在宽限内的新鲜 blob（这条是本机 UTC+8 环境实测撞出来的，不是理论风险）。
  - `ListSHAsReferencedByStatusNotIn` 的 `excluded` 传空改为不施加状态过滤（原样拼 `NOT IN` 空集合会生成非法 SQL）。

- **交付孤儿扫描起点轮转与文档漂移收口（FR-261 复审 P2）**：
  - **孤儿扫描起点轮转**：单轮 5000 上限原本只截断不轮转，而 `os.ReadDir` 按字典序返回 → 超上限部署里**分片前缀靠后的孤儿永远扫不到**，磁盘泄漏持续累积（原注释所称「剩余留待下轮」并不成立）。现起点做成轮转游标（记录上轮结束位置，下轮从其后继续）。游标只记「最后一个**已处理**的键」——若在截断处把未处理的键写进游标，下一轮的「跳过 ≤ 游标」会把它永久跳过，那是同款泄漏的另一副面孔。
  - **文档漂移**：spec §3.2「默认 `0.29.0`」改为默认空串（`0.29.0` 降为待真机核对的候选值）；§2.1 与 §3.1 的「`RowsAffected > 0`」口径改为以行存在性为准并写明 MySQL/sqlite 语义差异；§7 补游标轮转与反模式说明。
  - **下发查询批量化**：`dispatchPending` 逐台查在途命令在大批量次下退化成 N 次查询，改走 `FindActiveByTypeAndOrderBulk` 一次取回后内存命中（单目标路径仍用单目标版本，同真源由测试锁定口径一致）。

- **交付 restart 生效与回执语义收口（FR-266）**：`restart` 生效链路此前有三处会「看着成功、实际没生效」的语义漏洞。① `PlatformAdapter.gracefulShutdown` 是**默认空实现且不抛异常**：未覆写该原语的平台（测试桩、只读壳、后续新平台）会走到「回执 success 但进程不关」，控制面据「心跳回归」直接把目标判成 `activated`——**假成功且无任何告警**。现补**能力探测 fail-closed**（`gracefulShutdownSupported` 默认 false，Bukkit / Bungee 壳显式覆写），探测不通过时**绝不回执 success**，改为回执 `failed` 并给出可读原因（提示改用手工重启或 `hot_reload` / `push_only`），控制面据此按「关服指令回执失败」判 failed 并熔断止血。② **双回执收敛**：原实现「先回执 success『开始生效』、关服原语抛异常再回执 failed」，而控制面按命令前态 CAS（`fetched → done / failed`）只认第一条回执——第二条必被拒，失败信号等于丢进黑洞（进程没关、心跳照发、目标仍被判 `activated`）。现改为**关服原语成功下发之后**才回执 success、原语抛异常时只回执 failed，同一命令永远只有一条回执。③ **「已落盘仅通知失败」的部分成功语义**：`hot_reload` 的配置变更通知失败时文件其实已在推送阶段落盘，旧实现回一条计数全零的失败，无法与「什么都没做」区分；现失败回执保留**真实变更计数**与 `backup_present`，并在原因里按 phase 给出**可核实的**处置建议——改动前写死的「可整单回滚或手工重载后重试」在正推阶段并不成立（是否下发回滚由控制面预检决定），故正推只提「手工重载 / 按同版本重推」，回滚阶段才提回滚。规格见 [v2-delivery-orchestration](docs/specs/v2-delivery-orchestration.md) §4.6.4。
  - **可回执范围的边界写明**：阶段回执端点以**单号定位**（且按「该身份 + 该单 + 该 phase 类型最新的在途 `fetched` 命令」定位），命令载荷缺失 / `orderId` 非法的交付命令 agent **无处挂回执**（通用命令结果端点按控制面类型口径只接受 resync 类命令），故以 ERROR 级日志作为可达的可见通道并交控制面超时清理；被单飞门 / 启动清扫拒收的命令仍**回执 failed**（否则一直挂在 `fetched` 等过期，运维只看到「卡住」）。
  - **计数贯通到控制面 + 下界口径**：生效阶段的变更计数改取 `max(入参计数, 配置工件数)` 作**下界**（原实现正推恒传 0，失败目标在控制面上与「什么都没做」同形）；控制面 `failTargetWithResult` 把回执携带的计数与备份标记落到目标行 `changed_file_count` / `backup_present`（**只增不减**：0 计数回执不清零推送阶段已落定的事实），目标视图如实透出。
  - **处置建议按 phase 分野**：正推（`activate`）不再承诺「可整单回滚」——是否下发回滚由控制面按推送留痕 + 备份存在性预检决定，agent 无从核实，只给「手工重载 / 按同版本重推」；回滚（`rollback`）阶段备份已在盘，保留回滚建议。
  - **「只增不减」落到 SQL 条件更新（评审 P1）**：回执计数改为「仅当**大于**当前列值时才写入」（`CASE WHEN`），
    因为正推生效阶段取的是配置工件数下界、可能小于推送阶段落定的真实变更数——原实现只在 `> 0` 时写，会把
    「改了 3 个」覆写成「改了 2 个」；`backup_present` 仅在 true 时写（一旦落定不被 0 值回执清零）。
  - **推送失败回执同样带事实（评审 P2）**：覆盖 / 删除中途失败改为抛携「已变更项数 + 备份在盘」的推送异常，
    失败回执据此上报真实计数与 `backup_present`；覆盖器新增 `DeliveryApplyException` 携已成功变更的项数（失败项不计）。
  - **计数口径按阶段分野（评审 P2）**：`max(入参计数, 配置工件数)` 只用于正推（`activate`）；回滚（`rollback`）的入参
    本身是真实还原文件数，不再取下界（拿工件数顶替会虚报还原面）。控制面落点限定为「推送失败 + 正推生效失败」
    两类路径（回滚失败只落 `rollback_error`，本批不改回滚列语义）。
  - **推送中途失败的回滚资格（终审 P2）**：推送阶段失败但**盘上已改（计数 > 0）或备份已在**时，控制面一并补
    `pushed_at` —— 整单回滚的候选与预检都以 `pushed_at IS NOT NULL` 为准，补上才让「部分变更 + 备份已在」的目标
    **可被回滚覆盖**（此前只能展示、驱动不了回滚）；下载 / 备份阶段失败未动盘则不补，保持「没动盘就不入回滚集」。
    与 `reconcilePushing` 不冲突：只在目标仍为 `pushing` 时 CAS，落定即 `failed`，在途收口不再进入该路径。
    补真实 MySQL 集成用例 + 4 档单测（覆盖中途失败 / 0 项但备份在 / 下载失败 / 备份失败）。
  - **单飞门占用原因不指认占用方（终审 P2）**：拒收回执文案改为「其它交付活动正在进行（交付命令执行中或启动期
    临时目录清理中），本命令未执行（请重新下发）」——抢门失败与读取占用标记间的瞬时窗口下，指认「清扫中」或
    「并发重复」都可能反向误标；更细的占用方推测只进 WARN 日志（标「推测」）。
  - **目标行事实的读法标注（终审 P2）**：`changed_file_count` / `skipped_file_count` / `backup_present` 是**历史事实**
    （最近一次回执落定，重试重置 `retry_failed` / 回滚重试刻意不清零，回滚资格与运维判断都依赖它），目标处于
    pending / running 等非终态时仍可能展示上一轮的值；视图结构体、两处重试重置点与 spec §4.6.4 均标注该读法，
    判定「本轮结果」以 `status` / `error` 为准。
  - **顺序裁决入 ADR**：新增 [ADR-0088](docs/adr/0088-restart-activation-single-receipt-and-shutdown-capability.md) 取代 [ADR-0070](docs/adr/0070-agent-graceful-shutdown-primitive.md) 决策 2 的「先回执『开始生效』再关服」顺序描述（决策 1 / 3 / 4 不变），ADR-0070 状态行与 ADR 索引同步标注。
  - **测试**：关服能力探测拒绝路径（不调度关服、单次 failed 且原因可读）、关服原语成功下发后才回执 success、原语抛异常时**只有一次** failed（绝不残留假成功回执）、通知失败的部分成功回执保留计数与备份标记、正推阶段不承诺整单回滚且计数取下界；控制面侧补两条：失败回执的计数与备份标记落到目标行并经视图透出、0 计数回执不清零推送阶段已落定的事实。

- **交付备份完整性与回滚点保护（FR-267）**：本地备份此前有三处会**毁掉唯一回滚点**或让回滚写坏文件的缺陷。① 同单重推先 `clearDir` 清空本单备份目录再重建：若第二次推送途中失败，第一次的干净备份已不在盘（回滚点没了）；即便第二次成功，重备也会把**已被本单覆盖后的内容**当成「改动前原始内容」记进 manifest，回滚反而把文件写坏。现改为**增量合并**——既有条目原样保留、绝不重备，只追加工作集里尚未记录过的路径，也不清空目录（重推失败不影响既有回滚点）；既有 `manifest.json` 存在但无法解析时 fail-closed 抛错，不在无法确认回滚点的情况下继续动盘。② 还原只读 `path` / `action` 就复制，**完全忽略 manifest 已有的 `sha256` / `size`**：备份被截断或损坏时会静默把坏内容写回目标。现补还原前校验（大小 + 哈希，缺失即拒），不符则回执 failed 并给出含路径与两侧长度的可读原因，**绝不写回损坏内容**；目录条目不适用该严格比对：目录无法哈希、其 manifest 的 `sha256` 天生为空（既有形态而非损坏），只校验存在性与类型，否则任何含目录的交付单整单回滚都会被拒（真机验收 O4）。**。③ 保留清理此前只在「本次确实生成了备份」后触发：工作集全为 SKIP 的**闲置服**永远等不到清理，其过期 / 超额备份长期占盘。现改为**每次推送都触发**（与本次是否生成备份解耦）。

- **交付临时目录与失败路径清理（FR-268）**：交付临时下载目录此前只在**成功路径**清理：下载失败 / 备份失败 / 覆盖中断时，`delivery-tmp/<orderId>` 连同已下的半截大文件一起长期留盘，反复失败反复累积；进程启动时也不清扫上轮进程崩溃 / 被杀遗留的临时目录，且 `deleteRecursively` 的返回值被直接丢弃——删不掉也不告警。现改为**成功与失败两条路径都清**（同一次调用内的 `Range` 断点续传不受影响），并在启动期清扫临时根下的全部遗留目录（装配期于主线程只做登记、删盘转异步，不阻塞 MC 主线程），删除失败按项计数记 WARN；清扫与在途交付**双向互斥**（同一单飞门）：有命令在执行时清扫跳过并记 WARN，清扫持门期间到达的命令按「启动期临时目录清理正在进行」原因回执 failed（不误报为并发重复，需重新下发）。

- **交付链路网络韧性与错误透传（FR-269）**：四处「失败看不清 / 命令被静默丢」的缺陷。① 上传 PUT 与下载 GET 的重试**没有退避**，控制面抖动时三次尝试打在同一瞬间；现复用仓库既有 `ExponentialBackoff`，每次重试前按指数退避 + 抖动等待（单文件独立退避序列，成功即结束）。② 两个清单端点的**非 200 一律折叠为 `null`**，控制面拒单原因（如 `409 config_artifact_missing`：配置渲染工件未就绪）在回执与日志里完全消失；现失败结果保留 **HTTP 状态码 + 服务端错误码 / 说明**（脱敏并截断），连接级失败也带具体原因。③ 命令被并发单飞门拒收、或载荷缺失 / `orderId` 非法时**静默丢弃**；现被拒命令回执 failed 并给可读原因，无处回执的形态改记 ERROR 级日志。④ 清单与命令**单号一致性无人校验**：拉到别的单的清单会照着覆盖本服文件；现 `manifest.orderId` 与命令 `orderId` 不一致即 fail-closed 拒绝动盘 / 通知并回执 failed。
  - **文档同步**：`docs/specs/v2-delivery-orchestration.md` §4.5.2 / §4.5.3 补退避与临时目录生命周期，新增 §4.5.5「清单拉取的失败可诊断」。
  - **测试**：退避序列确定性断言（注入 sleep 记录 10 → 20）、非 200 保留状态码与错误码（真 JSON codec 契约用例）、连接级失败带原因、单号不一致拒绝动盘、单飞门拒收回执、orderId 非法只留 ERROR 日志、启动清扫与失败路径清临时目录、闲置服仍触发保留清理。
  - **表述修正**：拒收回执的定位口径改为与控制面实际实现一致（**该身份 + 该单 + 该 phase 类型最新的在途 `fetched` 命令**）——同类型多条在途时回执可能落到更晚那条，agent 侧只保证「不静默丢弃」，不再断言「准确挂到它自己身上」。

- **交付建单可一次携带配置变更项（FR-246）**：`DeliveryOrderService.Create` 此前按「`configChanges` 是 PATCH 专用」的旧约定**忽略该字段**，要挂配置变更只能「先建 draft、再 PATCH」两段式——中间态会被并发读到，机器主体也无法一次成单。现在创建路径与编辑路径共用同一套校验与 from 锚点计算（ADR-0071），配置项与单在同一事务内落库、任一配置项非法则整单不落（不留空壳单），审计 detail 记 `configChanges` 计数。HTTP 面请求体契约不变（原本就可传该字段，只是被忽略），前端既有两段式调用逐字兼容。

- **管理台提审必填原因与幂等键（FR-251）**：`/changes` 的两个「提交审批」入口（详情页生命周期动作、引导创建向导第 5 步）此前**既不携带请求体、也不携带 `Idempotency-Key` 头**调用 `POST /admin/v2/change-orders/{id}/submit`。真机上这必然失败，且失败方式很恶劣：后端 `RequestSubmit` 强制 reason 非空（缺则 `400 approval_reason_required`）；即便补上原因，建审批申请时还会校验幂等键（缺则 `400 INVALID_PARAM`），而 submit 是「先冻结状态、后建申请」两步非事务——**键校验失败发生在状态冻结之后**，单据会被永久卡在 `pending_approval` 且审批列表里查无对应申请（真机实测单 1 / 单 4 均已卡死，该死结由批 2 的 FR-259 收敛）。演示模式下 mock 两道都不校验，问题被完整掩盖。现在两处入口都先收集提审原因再提交：详情页复用既有高风险确认弹窗的原因输入（与驳回 / 终止同形，未填写时确认置灰），向导第 5 步新增必填「提审原因」字段（未填写时底部「提交审批」置灰）；提审时按 `randomId()`（非安全上下文可用的 UUID 生成器，与 API 密钥 / MCP 客户端先例一致）生成一次性幂等键随 `Idempotency-Key` 头发送，**同一提审意图重试复用同一键**（后端据此去重，换键会把重试变成新申请），弹窗关闭 / 向导重开即作废重来。原因与键一并进入审批申请与审计留痕。
  - **mock 对齐真机契约**：devmock 的提审端点补齐两道守卫并**保持真机判定顺序**（先 reason → 再查单 404 → 再状态 409 → 最后校验幂等键，键规则对齐 `validIdempotencyKey`：非空、≤64、可打印 ASCII），避免「演示模式能提审、真机 400」再次被掩盖；键校验刻意置于任何状态变更之前，演示模式不产生真机那种不可恢复的卡死单据。
  - **测试**：新增请求体 + 请求头契约用例（断言 `{ reason }` 与 `Idempotency-Key` 透传、缺原因 / 缺键 / 超长键时后端 400 原样抛给调用方不被吞掉）、详情页与向导的交互用例（未填写不可确认 / 提交置灰，填写后提审成功进入待审批、被拒时内联展示脱敏原因且不迁移状态）、以及「同一提审重试复用同一幂等键」的断言。

- **变更单申请动作按 202 票据消费并补齐幂等键（FR-252）**：六类申请动作（提交 / 草稿删除 / 继续 / 批次确认 / 整单回滚 / 结束回滚）真机一律 **202 + 交付审批票据**（`{approvalRequestId,status,operationKey,orderId,impactSummary}`），前端却仍按 `200 + ChangeOrderDetail` 声明与消费——类型是假的、成功反馈也是假的：点完弹窗静默关闭，既没有申请号也没有下一步入口；「批次放行」「整单回滚」在界面上仍被当成「点完就推进」的直执动作。现按票据消费：成功提示「已提交审批（申请号 X）」并附「去审批中心」动作（复用既有 sonner 写反馈，不引入新模态）。同时补齐四处**必然失败**的请求：delete / resume / 批次确认 / rollback / rollback-finish 五个动作此前**不携带 `Idempotency-Key`**（FR-251 只补了 submit），真机缺键即 `400 INVALID_PARAM` 且 submit 路径会把单据冻死；现在五个动作各按「同一意图复用同键、弹窗关闭即作废」传递幂等键，键由 `randomId()` 生成（与 API 密钥 / MCP 客户端先例一致）。顺带删除指向已废弃入口的死代码 `startChangeOrder` / `withdrawChangeOrder` / `approveChangeOrder` / `rejectChangeOrder`。

- **变更单详情审批入口收口与文件预览需审批引导（FR-253）**：详情页此前给了三个**真机必 403** 的按钮——「通过」「驳回」「撤回」调的是 `POST /change-orders/{id}/approve|reject|withdraw`，而这三个旧公开入口已被显式拒绝（审批决定只在统一审批中心）。现移除通过 / 驳回（审批动作只在 `/approvals`），「撤回」改为跳转审批中心（与页面既有「查看统一审批」同一路由模式），本页不再直调废弃端点；**已批准态不再给撤回入口**（服务端只允许 `pending` 撤回，给了也是死按钮），改为「去审批中心」看执行进度。变更项文件内容预览同因契约变更而失效：后端对读源服文件内容**恒回 409 `operation_requires_approval`**（读取内容必须先走统一审批），前端却按 403（敏感路径填原因）/ 504（agent 离线重试）分流，真实形态落入兜底错误分支——且「重试」是假的出口。现按 409 展示「需审批」引导与审批中心入口，不再给无效重试。

- **演示模式（devmock）对齐交付真机契约（FR-257）**：演示模式此前会在真机必然失败的路由上「成功」——六类申请动作直接改单据状态并回 `200` 详情（掩盖了票据契约），旧 approve / reject / withdraw / start 仍可推进单据，文件内容预览按 403 / 504 分流，种子审批行还用着真机不存在的资源类型与操作键。现逐项对齐：六类动作返回 202 票据且申请号在审批域可按同号读到（新增交付 → 审批的交接模块，避免两域互相 import 形成循环依赖）；**批准后**才在领域侧重放对应副作用（启动 / 继续 / 批次放行 / 回滚 / 结束回滚 / 删除），判定顺序与真机逐项同序（先原因 → 再查单 → 再状态 → 最后幂等键）；旧入口对齐 403；文件预览对齐 409；种子审批行改用真机的 `delivery.approve` 与 `change-order`。同时清理过时注释（宣称端点「全是 mock」）与随之失效的死代码。

- **回滚失败可重试有了生产入口（FR-262r）**：spec §4.7.2 明文「失败目标可重试」，实现里 `applyRollback` 也有重试语义（只重置失败目标、不重做配置版本回退），但该语义**只存在于同包测试可达路径**——生产入口 `RequestRollback` 直接以 `409 illegal_state` 拒绝 `rolling_back`，运维在真机上撞到失败目标后没有任何重试入口，只能靠「结束回滚」把残留失败当既成事实收单。现在 `rolling_back` 单可在生产路径发起重试：复用同一 `delivery.rollback` operation、原因必填、幂等键独立。
  - **为什么走审批而不是降级为直执**：§4.8.1 风险矩阵把「整单回滚」列在高风险一档，重试与首滚**副作用完全同质**（都会实打实覆盖线上文件、都会令目标重启），降级为直执等于开一个绕过审批的旁路，与矩阵直接冲突；FR-211 的分档里回滚属「破坏性推进」一侧而非止损。审批证据行另加一条「动作：回滚重试（仅重推失败目标，配置版本不再次回退）」，让审批人按正确的风险预期决策。
  - **不重做配置回退**：配置回退在不可变版本链上只能发生一次，重做会污染链；重试同时不改单主状态、不刷新 `rollback_at`，并**每次各写一条领域审计与动作记录**（此前重试路径审计缺失，「谁在何时为何重试过」查不到）。
  - **`rolling_back` 卡死修复**：`advanceRollingBack` 按 `rollback_status` 分支推进，空值**不落任何分支**——既不补初态也不计入任何计数。一旦某单进入回滚而全部目标回滚态为空（历史数据 / 人工改库 / 初态未覆盖），自动收单条件 `terminal > 0` 永假，单**永久停在 `rolling_back`**，只能人工收单。现改为穷尽分类：空值 + 曾覆盖磁盘 → 就地补回滚初态（有备份 `pending` / 无备份 `failed`）并纳入本次推进；空值 + 从未覆盖磁盘 → 显式归为「非回滚目标」并在无任何实际回滚工作时自动收口，审计记 `notApplicableCount` 以区分「全回滚成功」与「本就无回滚工作」。
  - **测试**：四条新用例——重试只重置失败目标且首次回滚时刻不变、审计两条；被覆盖但丢失回滚态的目标被补初态并**恰好下发一条**回滚命令；全为空值时自动收口为 `rolled_back`；审批 worker 全链路（`RequestRollback` 在 `rolling_back` 上被接受 → 批准 → 仅失败目标重置、单主状态与 `rollback_at` 不变、写同事务回执）。

- **回滚收口小修（终审 P2）**：① 置态 CAS 的 0 行按 MySQL **changed rows** 语义回读区分——SET 值与现值逐字节相同（同一 failed 目标以相同原因再次置态、`updated_at` 又落在同一毫秒）时 affected 为 0 但行其实命中，直接判未命中会把合法重试误拒成 409；回读须同时判 `pushed_at`，否则「未推送但回滚态已等于目标值」会被当成无变化写入而误命中（该误判已用真库用例证实并锁住）。② 两步写回的 `UPDATE` 加回「仍未终态」谓词，防 `SELECT→UPDATE` 之间被并发写终态而丢更新（0 行即静默 no-op）。③ 补 blocked 路径用例：整单拒绝时事务回滚必须让**先命中的台原样复原**，不留「半截置态」的孤儿在途目标。④ 测试库清表补两张回滚记录表，此前集成用例的残留行会跨运行累积。⑤ 规格 §3.6 写明「同台两条未终态行」的退化条件（写回丢失 + 该台再次进入回滚）与对账 / 补齐口径（以 `change_target` 为权威；推进器不做隐式补齐，需补齐应另立独立运维动作）。

- **逐台结果写回的 MySQL 1093 回归与在途守卫改 CAS**（第二轮评审返工，属 FR-270 / FR-271 范围）：
  - **同表子查询在生产报错**：上一轮把归属判定写成 `UPDATE change_rollback_record_target ... WHERE record_id = (SELECT MIN(record_id) FROM change_rollback_record_target ...)`——MySQL 不允许 UPDATE 的目标表出现在子查询里，直接报 `1093 ER_UPDATE_TABLE_USED`。因写回失败只告警不阻断推进，真库症状是「逐台结果永停在途、控制面毫无异常」，恰是本 FR 要修的东西在生产复活；SQLite 单测不会报这个错。现改为**两步走**（先 `SELECT` 出归属 id，再按字面值 `UPDATE`），并补**真 MySQL 集成用例**（`-tags=integration`，未设 `BEACON_TEST_DSN` 时按既有惯例 Skip）——已在本机一次性 MySQL 8.0.46 上实测：旧实现在该用例下确报 `Error 1093`，新实现通过，判别力成立。
  - **在途守卫由「先查后写」改逐台 CAS**：申请期守卫是 check-then-act，两次**并发批准**的相交目标集会在检查与置态之间互相穿透，同一台留下两条未终态的动作行（逐台结果归属随之失效）并叠加二次下发。现把前态允许集（空 / `rolled_back` / `failed`；`pending`、`running` 不迁移）下沉到置态 UPDATE 的 WHERE，任一台未命中即整单拒绝、事务回滚；逐台而非批量以便指出是哪一台。不选「执行路径持 `s.mu`」：审批 worker 在 DB 事务内取 `mu` 会形成「DB 锁 → `mu`」的顺序，与推进器的「`mu` → DB 锁」相反，属经典死锁形状。
  - **在途拒绝提到申请期**：与「空重试」的申请期预检同款（整单与子集两处入口），使实现与 API 文档的 409 口径一致；执行期 CAS 仍是真正的原子判定。
  - **测试判别力**：修掉一条「旧实现也能通过」的按批筛选用例（stub 的 `total` 此前给的是全单总数、真机给的是**筛选后**总数，两者不可区分）——改正后，旧 `total` 基数实现下该用例与「含未推送台」用例**双双转红**，覆盖评审指出的两个相反方向。

- **目标级回滚与回滚记录的三处正确性收口**（评审返工，属 FR-270 / FR-271 范围）：
  - **逐台结果归属**：`change_rollback_record_target` 的结果写回此前按「本单最新一条动作」定位，交错动作下会错配——后发起的动作（往往不含先前动作仍在途的那台）抢走归属，使先前动作记录里的该台**永远停在 pending**，结果凭空丢失。现改为按「该台在其中仍未终态的**最早**一条动作」定位，并在子集路径补上「在途目标拒绝二次置态」（`409 rollback_in_progress`，整单路径同守卫），使同一台在同一时刻只会有一条未终态记录、归属无歧义；把在途目标打回 `pending` 会与在途命令叠加造成同一台二次覆盖磁盘。
  - **演示模式子集回滚此前实际按整单执行**：`serverIds` 没进申请登记项，`applyTargetRollbackApproved` 不可达——演示模式的「子集回滚」会整单回退，与真机语义相反。现子集登记带 `serverIds`、全选（覆盖全部可回滚目标）时不带并回落整单；并补**不经打桩**的演示模式闭环用例（申请 → 批准 → 只有选中台变化、单主状态不变），避免「用打桩覆盖端点」再次掩盖偏差。
  - **界面「全选」判定基数**：前端此前用 `total` 判「全选等价整单回滚」，与后端 `eligible`（曾推送）口径不一致——存在未推送台时勾满可勾选台会误判成子集（界面说「配置不回退」而后端按整单执行，**明示与语义相反**），按批筛选时又反之。现由目标分页响应给出 `rollbackEligibleCount`（与执行期判定同源），前端按它判定；补两条用例（含未推送台勾满→整单口径、按批筛选勾满→子集口径）。
  - 顺带：无失败目标时的「回滚重试」显式拒绝（`400 no_failed_rollback_target`，不落 `targetCount=0` 空动作记录）；交付版本查询端点给 `change_target` 加 `(server_id, status, activated_at)` 组合索引（目标列表 5s 轮询会反复命中）；只读查询的空参 / 超限文案与回滚写路径分叉（不再让查询报错说「回滚」）。

- **回滚预检 UI（FR-255r）**：spec §4.7.2 L367 承诺「预检阶段即在前端明示哪些目标不可文件回滚」，实现里到点才在结果中看到 `failed`。现在整单回滚与目标级回滚的确认弹窗内先展示预检区块：全部可回滚时明确说「全部目标均可文件回滚」，有备份缺失时给出**台数与 serverId 逐台清单**（运维能直接对上是哪台）；**预检读不到数据时显示「预检不可用」而不是显示 0 台**——「未知」与「全部可回滚」在界面上必须可区分，否则一次查询失败会被显示成安全。逐台选择回滚时，选中集合里有未读到的台即整体标不可用，同样不把没读到当可回滚。

- **心跳热路径每请求少付 4 次 DB 取连接（`6 → 2`）**：`ensureServerActiveForNamespace` 原先按 `code` 查出 namespace 行之后，又经 `ensureServerActive` → `ensureNamespaceRuntimeActiveByID` 把它**按主键重读一遍**，且这两段各带一次 `HasTable`。`Migrator().HasTable` 并不是读内存，而是真发一条 `SELECT count(*) FROM sqlite_master ...`；而基础表只在启动期 `AutoMigrate` 后就不再变动（仓库无运行期 DropTable）。压测实测：DB 连接池约 69% 的语句到达时池已占满必须排队，该路径贡献了近一半的连接压力。
  - **两处改动**：① 拆出 `ensureServerRowActive`（只判 server 行存在且 active，环境资格由调用方保证），按 code 已读出 namespace 的调用方直接复用那一行、不再按主键重读；② 新增 `baseTableExists` 缓存基础表存在性。
  - **缓存键必须是（数据库句柄, 表名）而非表名**：只按表名会让「某库还没有该表」的答案污染其它库的判定，运行资格闸一旦被误判为「表不存在」就会**静默放行**归档 namespace——这比慢查询危险得多。开发中正是先按表名写、被既有测试抓红后才补上句柄维度。
  - **事务与日表不进缓存**：`*sql.Tx` 句柄每笔事务唯一，按它缓存会无界增长；日表（conn_detail / message / metric_sample_v2 等）的 `HasTable` 语义正是「缺表即跳过」，缓存会把「目前还没有」永远钉死。作用域写进 helper 注释，改调用点前必读。
  - **实测收益**（并发 32、混合负载）：心跳 `p50 10.79 → 4.03ms`、`p95 19.60 → 9.45ms`、`p99 25.39 → 13.07ms`；同期**未改动的端点只漂移 +7~22%（宿主机负载本身在变）**，可作内部对照组——说明降幅不是环境差异。DB 连接池每请求等待次数由 2.25 降至 1.22。
  - **测试**：按 SQL 语句计数守护「每请求 ≤ 2 条」，并已双向验证有牙齿（拆掉行复用记 3 条、去掉缓存读取记 4 条，均报红）；另有跨库缓存隔离、归档 namespace 仍被拒、事务内不缓存三条用例。

- **慢客户端保护在全站静默失效：`statusWriter` 缺 `Unwrap()` 令 `SetWriteDeadline` 从未生效**（本次压测发现并已修）：`internal/server/middleware.go` 的 `statusWriter` 只实现了 `WriteHeader` 与 `Flush`（后者是为修 SSE 500 历史事故而加），但**没有 `Unwrap() http.ResponseWriter`**。`http.NewResponseController(w).SetWriteDeadline(...)` 需要沿包装链逐层下钻到真正的 `*http.response` 才能设置连接级写截止时间，遇到本包装器即中断并返回 `feature not supported`；而 `internal/httpx/stall.go` 的 `Write` 里写的是 `_ = s.rc.SetWriteDeadline(...)`——**错误被有意忽略**（原注释：「SetWriteDeadline 失败时忽略，不会比未包装时更差」），于是「防慢客户端写阻塞」这道防线从未真正建立。**最小复现**：同一 writer 经 `statusWriter` 后 `SetWriteDeadline` 返回 `feature not supported`，补 `Unwrap()` 后返回 `<nil>`（底层 `SetWriteDeadline` 调用次数 1 → 2）。影响三处下载端点：`delivery_stream_handler.go`、`file_sync_handler.go`、`embedweb.go`。**为何此前未暴露**：全局故意不设 `WriteTimeout`（SSE / 长轮询需无限写），故没有第二道防线；且慢客户端占住的 goroutine 在正常测试里不会被观测到——只有专门的慢客户端探测才让它显形（blob 下载另有 `delivery.download-concurrency` 默认 64 兜住并发，file-sync 下载端点连这个都没有）。
  - **修复**：`statusWriter` 补 `Unwrap()`；`stall.go` 不再静默丢弃错误，改为按错误类型分流记 WARN——「底层不支持」（`errors.Is(err, http.ErrNotSupported)`，不能用 `==` 比较：`net/http` 的 `errNotSupported()` 包了一层 `%w`）全进程只记一次（去重防刷屏），其余错误（`SetWriteDeadline` 实为 `net.Conn.SetWriteDeadline` 透传，连接已关闭时返回传输错误）逐次记录且**不占用**那次去重机会，否则客户端断开这类常见事件会先把唯一的告警机会用掉、真正的「中间件链漏实现 Unwrap」此后永不被告出。`StallWriter` 自身同样补 `Unwrap()`。`Flush` 与 `Unwrap` 不可互替——前者是「显式透传某个具体能力」，后者是「让标准库自己能找到底层 writer」，且能力集合随 Go 版本增长（`SetReadDeadline` / `Hijack` / `EnableFullDuplex`），逐个透传必然漏。
  - **双向验证**：修复后 8/8 条慢客户端下载耗时 **30011~30015ms**（正是 30s 窗口），用例通过；还原成修复前形态后服务端日志记录 **0/8** 条（handler 从未返回、无访问日志），用例报红。单测锁定该装配点（还原即报红）。
  - **顺带修掉慢客户端用例的两处探针缺陷**（否则判据不可信）：① 该用例此前**只把结论写进报告、从不断言**，缺陷存在时照样绿——这正是它潜伏至今的原因，已补硬断言；② 客户端侧中断判定在大 blob 下**结构性失效**：服务端阻塞前已写入约 16MiB 内核收发缓冲，客户端要先排空才能读到 EOF/RST，而探测刻意只读 1 字节（否则会给服务端持续「腾地方」使 Write 永不阻塞满窗口），故改以**服务端访问日志耗时**为 ground truth（曾试过 CLOSE_WAIT 判定，实测本链路走 RST、不产生 CLOSE_WAIT，故放弃）。

- **双端 agent 在较新版 BungeeCord 上启动即失败（TabooLib 升级至 6.3.0-wcpe.3 修复）**：BungeeCord 于 2026-10-04 升级到 maven-resolver 2（`maven-resolver-provider` 3.9.16 → 3.10.0），移除了 `MavenRepositorySystemUtils.newServiceLocator()`。TabooLib 的 `AetherResolver` 在构造依赖解析器时直接调用该方法，故插件加载即抛 `NoSuchMethodError`，**运行期依赖（okhttp / okio / kotlinx）无法下载、agent 起不来**；而 TabooLib 的探测逻辑只检查 `org.eclipse.aether.graph.Dependency` 这类**类**是否存在、不检查**方法**，故不会优雅降级到 Legacy 路径。已用对照实验复现：同一份故障版 BungeeCord（构建 `c2f2`）下，修复前必抛 `NoSuchMethodError`、修复后成功解析 8 个构件；旧版（构建 `502c`，resolver 1.x）亦照常工作。
  - **修法（双路径兼容，不改服务端）**：优先用新版的 `RepositorySystemSupplier`（旧版不存在该类）构建解析系统，缺失时回退到原有 `ServiceLocator`；新版分支走反射（编译期依赖仍是 resolver 1.x），旧版分支拆为独立方法——JVM 仅在调用点实际执行时才解析符号，故 resolver 2 环境下未执行的旧方法体不会触发链接错误。`newSession()` 两代通用，session 构造无需改动。
  - **影响面**：不止 CI——任何使用该日期之后 BungeeCord 的服务端都会遇到；升级后需重新构建并部署双端 agent jar。

- **下拉选择器对键盘与读屏用户不可用**：`Combobox` 是 `packages/ui` 的共享组件，页眉环境 / 命名空间选择、各类实体选择器都经它渲染，但候选列表此前只响应鼠标——方向键不移动、回车不能确认、Tab 也到不了候选行，纯键盘用户根本选不中；读屏同样拿不到展开状态与当前高亮项。现按 WAI-ARIA combobox 模式补齐。
  - **首次按键就有反馈**：关闭态下按方向键即同时展开列表并落到首项 / 末项（此前要先按一次展开、再按一次才见高亮，容易被当成键盘失灵），两端环绕与原生 `select` 一致。
  - **高亮跟随滚动**：候选容器高度约 7~8 行，上百项候选时高亮很快跑出可视区；现在仅在高亮项越界时滚动到可见位置，不会把列表每次顶回顶部。
  - **`Home` / `End` 归还文本光标**：输入框内容是可编辑的查询文本，这两个键应移动光标而不是跳候选首尾（沿用原「跳首尾」行为会抢走光标本该做的事）。
  - **语义改准确**：输入框改为显式 `role="combobox"`（隐式 `textbox` 不支持 `aria-expanded`，读屏也不会播报「已展开 / 已折叠」）；`aria-controls` 仅在展开时给出——列表关闭时内容整棵卸载，此时再给 ID 就是悬空引用。
  - **焦点与当前值两套视觉**：键盘 / 鼠标高亮用背景色表示「回车会选中这一项」，当前值用左侧勾标记 + 加粗表示，两者同时命中时仍能分辨。
  - **候选异步刷新不丢高亮**：过滤结果被上层重新拉取而缩短时同步复位高亮，避免旧索引越界后回车选到错项。

- **移动端筛选菜单的环境与命名空间分组读屏无法区分**：`<640` 断点下两个下拉被平铺进同一个菜单，两个 `DropdownMenuRadioGroup` 没有名称时读屏听不出分组边界，也就分不清「当前选的是一组里的环境还是二组里的命名空间」。现两组各补 `aria-label`，并把选中态收敛为各项自身 `aria-checked` 的单一真源——此前分组 `value` 与各项勾选态同时表达选中，同一项会被播报两次「已选中」，正好把这次要解决的困惑又制造一遍。

- **浏览结果正文长期留存**：直执浏览的结果写入后没有独立有效期，而清理器只处理已过期的 active grant、命令过期清理也不覆盖 `done` 状态——客户端断开或未读取结果时，文件正文会一直留在数据库。现为浏览结果新增独立过期时间（写入即设 5 分钟期限），清理器按期限清除未消费的 `done` 正文，不再依赖 grant；无 grant 与已完成未读取两条路径均有测试覆盖。

- **`GET /browse` 收回副作用**：该端点此前不带参数调用会创建命令并写审计，浏览器重试或客户端重复请求都可能重复下发。现改为只读取指定 `commandId` 的一次性结果，缺少或非法 `commandId` 返回 `400`，创建命令统一由 `POST /browse` 承担。

- **文件预览与差异的 `serverId` 解析歧义**：此前按全局 `serverId` 取首条记录，但 Server 的唯一键是 `(namespace_id, server_id)`——不同命名空间存在同名 `serverId` 时，可能解析到不确定的实例，进而读取**错误实例同路径的文件**并把审计归到错误命名空间。现预览与差异请求接受可选的 `namespaceId`，按命名空间与服务 ID 联合解析；未提供 `namespaceId` 时只接受全局唯一的 `serverId`，遇到歧义不猜测。

- **日志直执的单活跃限速竞态**：原实现"先统计活跃命令、再创建命令"，统计未绑定创建事务，并发请求可同时读到 0 而各自创建命令，违反单活跃限制。现按命名空间与服务 ID 串行化检查并绑定到创建事务，16 路并发测试断言恰有一条活跃命令（`go test -race` 通过）。

- **消息 payload 读取缺作用域校验与审计归属**：服务此前按全局 `messageId` 直接查正文，请求携带的 `envId` / `namespaceId` 不参与约束，且审计未写入 `NamespaceCode`，导致按命名空间检索审计时缺归属。现在先读消息元数据校验其命名空间属于本次观测范围，再读正文；审计写入对应命名空间。

- **日志解码失败被误报为"没有日志"**：`GetLatest` 忽略 JSON 解码失败，随后 `ReadLatest` 会把空行结果当作成功读取写审计并返回。现解码失败直接返回错误，不写成功读取审计，避免存储损坏时表现为"日志为空"而误导排障。

- **动画未尊重"减少动态效果"偏好**：表格箭头位移动画、CPU 进度条宽度过渡在 `prefers-reduced-motion` 下仍生效。现对新增动画补 `motion-reduce` 降级。

- **CPU 占用首屏 100% 失真**：原实现每次请求现调 `Percent(0)`，分母是「上次调用到本次」的时间差；控制面长时间无人访问后首次请求的分母被拉到数小时，把「就绪以来的平均值」当作当前占用——实测首屏显示 **100%** 并转警告色，第二次采样才回落到真实值 1%。现改为常驻后台协程**固定 5 秒采样写内存、端点请求只读缓存**：分母恒定、基线不再过期，请求路径不再做系统调用，采样间隔小于前端 8 秒轮询可保证每次请求都读到新样本。首个样本产出前降级显示「—」，不拿未就绪的值冒充真实占用。
  - **过旧基线直接丢弃**：采样间隔超过 2 分钟时只重建基线并降级为不可用（走既有「—」路径，8 秒后下一次采样给出真实值），彻底消除长时间空闲后的失真读数。

- **内容直读在前端不可用（功能性回归）**：后端按 ADR-0093 改为直读返回正文后，前端仍按「创建审批票据 → 等审批 → 消费授权」处理，响应里没有授权对象，页面直接抛「审批结果未提供可消费授权」，用户看不到任何内容。现 API 层改为直读命名（读取消息 payload / 预览资产 / 读取文件差异），按后端实际响应定义类型，移除旧审批封装与已无调用方的授权消费函数；消息 payload 弹窗改为**填原因后直接读取**并展示正文、哈希与大小，关闭即清空原因与结果，审计由后端在返回正文之前完成。devmock 同步改为直读返回，mock 与契约保持一致。
  - **命名空间随请求传递**：资产预览保留行上的 `namespaceId` 并传给后端，文件差异左右两侧分别携带，避免同名 `serverId` 跨命名空间解析。
  - **差异面板绑定命名空间**：左右选择改为携带 `namespaceId` 的对象，切换命名空间时清空选择、路径与结果，并在请求回调里比对当前命名空间，避免旧请求回写到新范围。变更单内的文件差异读取仍返回 `409` 走审批，未改动。

- **审计详情可能写成非法 JSON**：审计 detail 用 `fmt.Sprintf` + `%q` 拼接，而 `%q` 对控制字符输出 `\x01` 这类 JSON 不认的转义；该列为 text 且写入前无校验，非法 JSON 会静默落库、破坏审计导出与检索。现所有含 `%q` 的拼接改为 `json.Marshal`，另修一处用 `%s` 直接塞进引号的同类写法，并连带处理承载 agent 错误原因的 `result_detail`。纯数值拼接保持不动（本就合法）。

- **取日志的正文永久滞留**：命令过期清理只覆盖 `pending/fetched/ready`，`done` 是终态够不到，成功回传的日志正文会永久留在库里。现按浏览正文同一套方案新增独立过期时间（回传时写入 5 分钟期限），读路径自行兜底、清扫器同轮回收，并让三类清理互不阻断。**行为变化**：取日志结果在 5 分钟后仍返回 `done` 但正文为空，需要正文时重新触发一次取日志即可。


### 安全

- **敏感内容读取改为直接执行并强化审计（[ADR-0093](docs/adr/0093-direct-sensitive-content-reads.md)，部分取代 [ADR-0079](docs/adr/0079-principal-capability-and-dangerous-operation-approval.md) 与 FR-209 对指定读取操作必须审批的结论）**：此前实时日志、文件正文、目录浏览与消息 payload 读取统一要求审批（`approval_required`），自动化主体为读一次正文需先申请、再等待批准、再消费授权，高频只读场景下严重阻碍排障。现改为**直接执行**：指定管理路由使用 operation `content.read`、capability `management.read`、分类 `direct`，不创建审批申请、也不要求签发或消费 grant。
  - **这是有意的安全策略放宽，代价必须明确**：任何经管理面认证且具备 `management.read` 的主体（**明确包括只读 API key**）都可直接读取上述正文。**持有相应凭据的自动化因此可能读取服务器上的凭据文件**。接受该代价的前提是"凭据本身已按最小权限发放"；若部署中存在过度发放的只读凭据，应视为需要收敛的风险。
  - **只读凭据不因此获得写能力**：路由中间件对该 operation 明确校验 capability，只读 API key 可调用这些读取端点，但不因此获得任何其他写操作能力。
  - **审计照常且前置**：每次读取仍记录主体、时间、目标与结果，专项审计在返回内容之前完成；正文本身不落审计。
  - **兼容路径保留**：旧审批申请与授权消费路径（文件资产预览 / 差异、消息 payload、日志读取与受限目录浏览的既有 grant 消费）保留可用，便于过渡期客户端逐步切换。

- **消息正文不再滞留前端缓存**：payload 读取使用 `useMutation`，响应正文会进入全局 `MutationCache`；关闭弹窗时 `reset()` 只清除当前 observer 的结果，缓存条目要到默认 `gcTime` 才被回收——正文虽从界面消失，仍可在这段时间内从缓存取到，对敏感正文属非预期留存。现该 mutation 设 `gcTime: 0`，无 observer 后立即回收，并补断言锁定「关闭后缓存中不得存在含正文的条目」。

- **Prometheus 抓取端点独立监听、默认只绑回环，并新增可选 Bearer 鉴权（[ADR-0090](docs/adr/0090-metrics-endpoint-dedicated-listener.md)，部分取代 [ADR-0020](docs/adr/0020-prometheus-metrics-observability.md) 的「同端口」与「不挂鉴权」）**：`/metrics` 此前挂在业务主端口上，而主端口默认是 `:8848`——Go 网络约定里 `:8848` 表示**绑定所有网卡**（非 `127.0.0.1`），`docker-compose.yml` 的端口映射同样未写宿主 IP。于是「内网信任面、不挂鉴权」这一文档前提与部署默认值之间存在落差：**只要主端口可达，无需任何凭据即可读到 `beacon_instances_registered{namespace,role}` 与 `beacon_instances_status{status}`**，也就是组织拓扑与容量画像（不含凭据，但正是侦察时先要的东西）；且它与承载管理台、agent 数据面、SSE 长连接的主端口共用监听地址，想收敛抓取就只能连带影响业务面。现改为**独立监听**，让暴露面可单独收敛。
  - **默认安全**：新增顶层配置段 `metrics-endpoint`，`listen-addr` 默认 `127.0.0.1:8849`（仅本机回环），**外部与公网默认抓不到**——放开与否成为运维的显式选择，而不再由默认值替他决定。改为内网 IP（如 `10.0.0.5:8849`）或 `:8849` 即可让外部抓取，亦可用 env `BEACON_METRICS_ENDPOINT_LISTEN_ADDR` 覆盖；置空字符串表示显式关闭该端点。写入 `host:port` 之外的形态、或让 `listen-addr` 与 `http-addr` 相同（相同即等于把抓取端点又挂回业务面，且后监听者必然 bind 失败），均在配置校验期直接拒绝并给出可读原因。
  - **可选鉴权**：新增 `bearer-token`，校验标准 `Authorization: Bearer <token>`（方案名大小写不敏感、恒定时间比较），缺失或不匹配一律 `401` 且不回 `WWW-Authenticate`（不透露期望的凭据方案）。该值属敏感项，**仅从 env `BEACON_METRICS_ENDPOINT_BEARER_TOKEN` 注入、不写入 `config.yml` 也不入 DB 设置 store**（沿用 `git-export.remote-token` 的既有范式）；**默认空 = 不鉴权**，因为默认监听已是回环，强制鉴权只会破坏同机抓取的开箱即用。监听在**非回环地址且未设凭据**时记一条 WARN（不阻断启动——内网可信域部署是正当场景，但要让运维明确知道任何可达该地址者都能匿名读取）。本批**不加限流**：限流属独立关注点，抓取端点独立后该职责可由网络层或反代承担。
  - **端点路径与指标清单零变化**：仍是 `GET /metrics`，仍是原来的独立 registry 与同一份指标（含 [ADR-0089](docs/adr/0089-http-layer-red-metrics.md) 的 HTTP 层 RED 指标），Prometheus 侧只需改地址、无需改指标名与查询。抓取端点绑定失败按**启动失败**处理（进 `errCh` 终止进程）：不静默降级，「以为在抓、实际没在抓」会一直持续到有人发现看板没数据，比直接失败更难排查。

- **敏感内容读取改为直接执行并强化审计（[ADR-0093](docs/adr/0093-direct-sensitive-content-reads.md)，部分取代 [ADR-0079](docs/adr/0079-principal-capability-and-dangerous-operation-approval.md) 与 FR-209 对指定读取操作必须审批的结论）**：此前实时日志、文件正文、目录浏览与消息 payload 读取统一要求审批（`approval_required`），自动化主体为读一次正文需先申请、再等待批准、再消费授权，高频只读场景下严重阻碍排障。现改为**直接执行**：指定管理路由使用 operation `content.read`、capability `management.read`、分类 `direct`，不创建审批申请、也不要求签发或消费 grant。
  - **这是有意的安全策略放宽，代价必须明确**：任何经管理面认证且具备 `management.read` 的主体（**明确包括只读 API key**）都可直接读取上述正文。**持有相应凭据的自动化因此可能读取服务器上的凭据文件**。接受该代价的前提是"凭据本身已按最小权限发放"；若部署中存在过度发放的只读凭据，应视为需要收敛的风险。
  - **只读凭据不因此获得写能力**：路由中间件对该 operation 明确校验 capability，只读 API key 可调用这些读取端点，但不因此获得任何其他写操作能力。
  - **审计照常且前置**：每次读取仍记录主体、时间、目标与结果，专项审计在返回内容之前完成；正文本身不落审计。
  - **兼容路径保留**：旧审批申请与授权消费路径（文件资产预览 / 差异、消息 payload、日志读取与受限目录浏览的既有 grant 消费）保留可用，便于过渡期客户端逐步切换。

- **消息正文不再滞留前端缓存**：payload 读取使用 `useMutation`，响应正文会进入全局 `MutationCache`；关闭弹窗时 `reset()` 只清除当前 observer 的结果，缓存条目要到默认 `gcTime` 才被回收——正文虽从界面消失，仍可在这段时间内从缓存取到，对敏感正文属非预期留存。现该 mutation 设 `gcTime: 0`，无 observer 后立即回收，并补断言锁定「关闭后缓存中不得存在含正文的条目」。

- **v1 数据面补齐身份与命令归属校验**：共享 token 下任一 agent 可凭自报的 namespace / serverId 顶替他人心跳与上报、读走他人的有效配置与文件正文、抢走他人待办命令；回传类端点还可凭可枚举的 `commandId` 把结果写进他人命令。现调用者身份一律取自 DB 权威绑定，回传类在 service 层比对命令归属、file-sync 另比对任务归属与 URL `taskId` 一致性，身份与归属不符统一按不存在拒绝。file-sync 的 blob 上传限任务源实例、下载限计划内目标。

- **前端敏感正文不留缓存**：资产预览与文件差异的 mutation 补 `gcTime: 0`，变更单内文件差异的查询同样处理——此前关闭弹窗或折叠后，正文仍会在缓存中停留默认回收期。


### 文档

- 新增 [ADR-0093](docs/adr/0093-direct-sensitive-content-reads.md) 并更新 [ADR-0079](docs/adr/0079-principal-capability-and-dangerous-operation-approval.md) 与 [ADR 索引](docs/adr/README.md) 的取代关系；同步 `docs/specs/agent-command-and-sensitive-content-approval.md`、`docs/API-v1-legacy.md`、`docs/UX.md`、`docs/PRD.md`、`docs/ARCHITECTURE.md`、`docs/API.md` 与 `docs/wiki/` 下相关口径。

- 新增 `docs/specs/control-plane-resource-header.md`，记录页眉资源指标的数据来源、轮询与降级口径。

- **交付编排 V2 规格回归真（FR-258）**：`docs/specs/v2-delivery-orchestration.md` 自 FR-207/211 统一审批内核落地后残留若干陈旧契约——正文仍描述已被替换的旧入口、旧能力位命名与旧启动闸，运维照规格操作会直接撞 `403` / `409` 或找不到入口；同时实现已成事实的若干机制（配置冻结工件表、重启预热、在途命令超时锚点、切版审计动作）在正文中缺失。现逐点对照实现改正，**纯文档改动、无运行时行为变化**。
  - **修正陈旧契约**：① `approved` 不再是新流程停留态——`approved → rolling` 由统一审批「批准并执行」后的持久执行器在同一事务内完成（领域适配器 `applyApprove` 后立即接 `applyStartApprovedInTx`），删除旧「执行权限 + 二次确认」与「公开 start 第二步」表述并注明 `approved` 仅历史数据兼容；② 变更单旧 `withdraw` / `reject` 入口已 fail-closed（服务层恒 `403`，不再直改状态），撤回 / 驳回职责由 `/admin/v2/approval-requests/{id}/withdraw`（申请人本人 + `approval.withdraw.own`）与 `.../reject`（原因必填）承担，终态回调在同一事务把单迁回 `draft`；③ 变更项 `file-diff` 端点恒 `409 operation_requires_approval`（FR-209 要求无执行许可的文件内容读取一律失败关闭），正确路径是文件资产域预览审批通道（`POST /admin/v2/assets/preview/approval-requests` → `.../grants/{grantId}/consume`），原设计期契约降级为「追溯用」并显式标注现状；④ §4.8.1 能力位由自造的 `delivery.view/edit/approve/execute/rollback` 改为实现真实名——operation 侧 `delivery.approve` / `resume` / `confirm_batch` / `rollback` / `rollback_finish` / `draft_delete`，主体侧 `management.read` / `management.direct` / `approval.request` / `approval.read` / `approval.decide` / `approval.withdraw.own`；职责分离改正错误引用（原指 §4.7）并如实表述为默认开启 `delivery.approver-separation-enabled`（命中返回 `403 approver_separation`，关闭后允许创建人自批）。
  - **补齐缺失事实**：新增 §3.6 `delivery_config_artifact`（配置灰度冻结渲染工件，唯一键 `(order_id, server_id, path)`，manifest 下发 / 下载授权反查 / 清理护栏三处共读）；§4.4.4 补 `restart` 生效目标的 90s 重启预热口径（`restartHealthWarmup`，预热期内整体排除健康恶化评估，仅 `restart` 适用）；§4.1 / §4.6.1 补 `activate_timeout_sec` 的计时锚点（推送与其余在途命令**从命令 `created_at` 起算**，`restart` 心跳回归从 `activating_started_at` 起算）；§4.8.2 审计清单补 `delivery.order.config_switch`。
  - **PRD 行内矛盾修正**：`docs/PRD.md` 中「阶段 / 版本线」列为「待排期 / 待排期」而状态列已写「已交付@vX.Y.Z」的行全部收敛，**全表零矛盾行**（共 40 行）。① 状态为「已交付@v1.1.0」的 16 行（含任务点名的 FR-207 / FR-209 / FR-211 / FR-212，以及同形同因、可用同一依据确证的 FR-205 / 206 / 208 / 210 / 213～220）统一为与同版本其他已交付行一致的 `P10 RC` / `v1.1.0-rc.1 → v1.1.0`；② 状态为「已交付@v1.2.0」及之后的 24 行（FR-221～244）按拍板的命名规则填 `GA 后迭代` / 该行状态列的实际交付版本（`v1.2.0` / `v1.3.0` / `v1.4.0`）。状态仍为「计划」「开发中」的行保持「待排期 / 待排期」不变。

- **新增交付回滚韧性规格（FR-262r / FR-270 / FR-271 / FR-255r）**：新建 [delivery-rollback-resilience](docs/specs/delivery-rollback-resilience.md)，把 [v2-delivery-orchestration](docs/specs/v2-delivery-orchestration.md) §4.7.2 已定下但未兑现的三处承诺（失败可重试、备份缺失预检、失败原因可见）与回滚粒度、可见性两处缺口一次性写清：数据模型（动作记录两表）、回滚重试为何走审批、目标级回滚的编排与互斥、MCP 扩参而非新增工具的理由、交付版本读模型口径与回退语义、风险与待定。同步更新 `docs/PRD.md`（FR-270 / FR-271 状态推进到开发中，FR-255 行的「回滚预检拆出单列」指向新规格）、`docs/API.md`（四个端点）与 `docs/specs/delivery-mcp-tools.md`（`targets.list` 投影补 `deliveredVersion`、回滚工具扩参口径）。

- **README 面向公开项目重写与截图更新**：原 README 以「已了解本项目」为前提书写——首屏是一段堆叠六个能力域的长句，截图区 4 张里含「UI 控件博物馆」这类开发者内部物，快速开始直接进入部署而未给出「先点一遍看看」的路径；另有一处与实现不符的能力声明。现按「30 秒看懂是什么 / 怎么跑起来」重写。
  - **首屏结论化**：标题下改为一句话定位（给谁用）+ 最硬差异化引用块（控制面挂 ≠ 数据面挂）+ 六条要点，徽章保留。
  - **截图换产品向四张**：运维总览 / 集群拓扑 / 交付变更单（原缺）/ 服务器资产；补「免部署免登录点一遍」的演示模式命令（`pnpm --filter @beacon/web dev`）。
  - **快速开始可照抄**：明确首启口令为**随机生成**并给出取值命令（`docker compose exec beacon cat /data/config.yml`）；Agent 接入改为可直接复制的 yaml 片段 + 取 token / 批准流程；补充「运行期 Agent 版本须 ≥ 编译所用 api/kit 版本」。
  - **能力声明回归真**：删除代理层「Velocity」表述——控制面虽识别 `velocity` 角色字符串，但 **Agent 侧无 Velocity 适配模块**，实际无法部署，原表述超出已实现能力；文档索引去掉内部需求向措辞并补 `ARCHITECTURE.md` / `API.md`。
  - **演示数据两处修正**（公开截图前置）：演示版本号由与仓库不一致的 `v0.21.0` 改为跟随 `VERSION` 的 `DEMO_VERSION` 常量并导出供测试引用（避免版本变更时断言漂移）；更新检查错误文案中的**内网代理地址**改为通用表述。

- **面向使用者的文档去内部化与私仓地址统一**：`docs/wiki/` 是给外部使用者的入口，但它链接到内部规格 / 决策记录与 API 参考，读者顺链过去会看到大量内部需求编号与待办表述；`docs/OPERATIONS.md` 亦有同类编号；另有多处散落的仓库地址不一致。现收敛为「使用者视角自足」。
  - **wiki 自足化**：12 篇 wiki 移除全部指向内部规格 / ADR / API / 架构文档的链接，改为就地写明结论性口径（新增「数据口径速查」「对象状态口径」「接口口径复查」「归档与升级的权限边界」等小节），信息量不下降。
  - **编号清理**：`docs/wiki/` 与 `docs/OPERATIONS.md` 中的内部需求编号全部移除（含标题内、行内括注与正文句内三种形态），并修正一处因改名失效的自锚点。
  - **私仓地址统一为 `repo.wcpe.top`**：README 与 SDK 文档的接入示例由占位仓库改为真实仓库地址；`apps/agent/settings.gradle.kts` 的插件解析仓库同步更新（已用 `--refresh-dependencies` 与完整 agent 构建验证可解析）。
  - **`SECURITY.md` 公开化改写**：去掉「内部项目、不接收外部报告」表述与内部 ADR / FR 引用，改为接收 GitHub 私密漏洞报告；README 相应补回漏洞上报指引。
  - **`.env.example` 数据库段修正**：原 `MYSQL_*` 五个键并非本项目的部署配置（compose 默认 SQLite、代码不读这些键，仅 CI 集成测试的 service 容器使用），却以「配置权威库」名义列出，会误导部署者；现改为真实的 `BEACON_DB_DRIVER` / `BEACON_DB_DSN`，并保留切换 MySQL 的注释示例。
  - **`docs/wiki/quick-start.md` 审批口径修正**：原文写「由另一位 human 批准」，与实现「允许审批本人提交的申请」不一致，现改为与实现一致的表述。

- 新增 [ADR-0093](docs/adr/0093-direct-sensitive-content-reads.md) 并更新 [ADR-0079](docs/adr/0079-principal-capability-and-dangerous-operation-approval.md) 与 [ADR 索引](docs/adr/README.md) 的取代关系；同步 `docs/specs/agent-command-and-sensitive-content-approval.md`、`docs/API-v1-legacy.md`、`docs/UX.md`、`docs/PRD.md`、`docs/ARCHITECTURE.md`、`docs/API.md` 与 `docs/wiki/` 下相关口径。

- 新增 `docs/specs/control-plane-resource-header.md`，记录页眉资源指标的数据来源、轮询与降级口径。

## 1.4.0（2026-10-07）

### 新增

- **节点自声明的运行期刷新与读回（FR-243）**：节点的容量与自定义键值标签**此前只能在注册那一刻写入一次**——agent 侧是启动期注入的不可变值（`capacity` 由 bukkit 壳反射读 `max-players`），服务端 `Register` 是整条覆盖、`Report` 只刷指标、`Heartbeat` 只刷心跳，接入方在运行期的变化只能靠重启或改配置。现在在「agent 对业务插件只读暴露」的边界内开一个**窄写入面**（决策见 [ADR-0086](docs/adr/0086-agent-self-declaration-narrow-write-surface.md)）：`POST /beacon/v1/agent/declaration` 刷新**自己节点**的容量与键值标签，并经 agent 门面 `BeaconAgent.declaration()` 暴露给同进程的业务插件。规格见 [agent-self-declaration-runtime-refresh](docs/specs/agent-self-declaration-runtime-refresh.md)。
  - **边界（只开一扇窄门）**：只能写**自己**的容量与标签；**改配置 / 改 zone / 写他人不可达**；声明是**只读事实**——自 **FR-244** 起**进入**调度准入判定（作为准入作用域的判定输入），但**仍不进**健康打分、候选排序与 `?tag.*=` 过滤的既有真源（`server_tag` 归 FR-227 不变）。**不含任何业务语义**：区、玩法模式、放量范围由接入方在自己的标签命名空间下自行解释，Beacon 不定义任何 key 的含义。
  - **幂等与部分刷新**：重复上报 = 刷新，不产生第二条记录、不叠加；缺键即不刷新该字段（`capacity = 0` 与「缺键」可区分）；`labels` 提供即整体替换（空对象 = 清空）。
  - **两类失败可区分**：「通道不可用」（401 / 404，可重试）与「声明被拒」（400，稳定事实）在服务端状态码与 agent 门面取值两层都分开——用同一个返回值承载两类结论，会让调用方无从判断该重试还是该改声明。
  - **有界**：标签沿用 FR-227 的约束（`key ≤ 32` / `value ≤ 128` / 单节点 `≤ 20`），超界即「声明被拒」。
  - **启动竞态**：声明若发生在"已装配但尚未注册成功"时，agent-core 记住最近一次声明并在注册成功后自动补报一次（幂等，重复补报无副作用）。
  - **向后兼容**：不下发该端点的旧 agent 行为逐字不变。
  - **读回补齐（本次一并入库）**：agent-api 的值对象 `ServiceInstance` 现暴露 `metadata()` 与 `capacity()`（不可变副本；旧控制面缺键 → 空 map），业务插件可在**本进程内**直接读回自己声明的标签与容量——此前记录的「标签读不回」边界就此解除（规格 §3.5）。

- **多台服务器批量接入脚本（`scripts/ops/onboard_servers.sh`）**：真机接入验收实测，一个 namespace 接 4 台机要手工走 8+ 次接口调用（每台两次批准、每台一次归属，另加建库与轮换 token），且每一步都只回泛化错误、必须读源码才能猜对——尤其「agent 配置里 endpoint / token 与控制面不一致」这一最常见的坑，失败时只表现为身份永远不出现，很难定位。现把「预检 → 等 pending → 批量批准 → 批量归属 → 中文汇总」收敛成一条可重入命令，**默认 dry-run**（只打印将执行的动作），必须显式传 `--apply` 才产生写操作。
  - **预检点名字段**：逐台读取 `plugins/BeaconAgent/config.yml`（代理为 `BeaconAgentProxy`），比对 `beacon.endpoints[0]` 与 `beacon.bootstrap-token`；不一致时输出「文件 + 字段 + 现值 + 应改值」，token 只打前 11 位前缀、不落明文。可选 `--expect-token-file` 与控制面当前 token 精确比对（不提供时退化为「各台之间必须一致」的弱校验）。
  - **不把 202 当成功**：逐台 `agent-identities/{id}/approve`（带 `serverId`）后，用返回的 `approvalRequestId` 调 `approval-requests/{id}/approve`，再**轮询到 identity 真正 `active`** 才计入达成。
  - **消化端点差异**：大厅成员走 `server-placement-transfers`（字符串 `serverId`），区 / BC 集群**首次分配**走 `server-assignments`、**改派**走 `server-rezones`（两者用 servers 表数字行 id）；三条路径同为「先出票、再批准才执行」，脚本内部按当前归属自动选路并统一批准。
  - **幂等可重入**：已 `active` 的身份跳过批准，已归属到目标的跳过分配，重复执行零写请求（真机实测：对已接入的 3 台重复 `--apply`，审批请求总数不变）；失败可单台重跑，汇总表按台给出「卡在哪一步、下一步做什么」。
  - **测试**：`scripts/ops/test_onboard_servers.sh` 自带本地伪控制面，85 项断言覆盖预检报错定位、token 跨台不一致、dry-run 零写请求、pending → 两步批准 → 轮询生效、三条归属端点各自生效、重复执行幂等、清单语法与凭据 / namespace 错误退出码。
  - **文档同步**：[docs/OPERATIONS.md](docs/OPERATIONS.md) 新增 §1.3「批量接入多台服务器（脚本）」，§1.1「接 Agent」指向该节。
D
- **namespace 接入 token 轮换（FR-238）**：规格 [v2-namespace-isolation](docs/specs/v2-namespace-isolation.md) §4.5 早已冻结 `POST /admin/v2/namespaces/{id}/token/rotate` 契约（新明文仅返回一次、旧 token 即刻失效），但端点一直未实现——凭据疑似泄露或需定期轮换时，运维只能重建 namespace。现补齐端点与管理台入口：轮换在事务内派生新 token、落 sha256 哈希并写 `namespace.token-rotate` 专项审计；旧哈希被覆盖的那一刻起旧 token 全部校验失败（失败关闭，无宽限期），该域所有 agent 在换用新 token 前请求一律 401。
  - **管理台**：`/namespaces` 详情面板新增「接入 token」区块与轮换入口，二次确认明示「旧 token 立即失效、全部 agent 换用前 401」与「新明文仅展示一次」，并要求手输 namespace code 复述防误触；轮换结果复用既有一次性 token 弹窗，关闭即弃、不落前端存储。
  - **测试**：集成测试覆盖新 token 可用、旧 token 401 与审计落库；组件测试覆盖轮换入口、手输复述闸（未输入 / 输错均禁用）、取消不发请求与成功弹明文（反向验证：去掉复述闸则用例失败）。

- **告警事件表纳入热冷归档域（只归档已处理行，默认保留 180 天）**：`alert_event` 是 FR-89 的告警留痕表，自落地起**只增不减**——已闭事件（`status='resolved'`）的历史行永久占着热库，与其它数据域靠保留期收敛体量的口径不一致。现把该表登记为**第 9 个归档域**（单表形态，按 `created_at < cutoff` 的行区间分批搬运），保留期键 `archive.retention-days.alert-event`（默认 **180 天**，与 `audit` / `mcp-invocation` 同档：告警属运维处置留痕），并登记进 `settingsWhitelist` 与 `dangerousSettingKeys`（改动走危险设置审批 + 审计）。
  - **硬约束：只归档已处理的行**。`status <> 'resolved'` 的行是**未处理待办**，运维必须能在热库看到它——归档把行搬进冷库并从热库删除，若按整表区间搬运，待办会直接从热库消失。归档域因此新增可选字段 `extraWhere`（值为**代码内常量**、不接受任何外部输入，无注入面），本域取值 `status = 'resolved'`，并施加在**全部行选择路径**上：搬运 SELECT、热库删除选数、dry-run 预估与校验计行（热 / 冷两侧）、区间下界、抽样主键集、overview 热库 / 归档 / 到期三个水位以及任务 item 展开的域内计数。任一条路径漏掉都会造成「按 A 集合搬运、按 B 集合删除」的静默数据丢失，故条件收口在单一 helper（`applyDomainFilter`）上，由测试锁定。
  - **删除阶段另加一道收口**：本域的过滤谓词**可随业务状态变化**（告警会被人工处置、被恢复 `online`、被实例 / 环境归档与永久删除、被孤儿清理器自动消解），于是会出现「copy 阶段不匹配、delete 阶段匹配」的行——它们**从未搬到归档库**，默认删除路径会把它们直接删掉（热库没有、冷库也没有）。附加过滤域现走加固删除路径：以主键游标单调推进（选出但不删的行不会让循环原地打转）且**只删「归档侧确认存在」的主键**，删除集合恒 ⊆ 已搬运集合；漏搬的行留在热库交给下一轮任务，跳过行数落 WARN 日志（默认路径对既有 8 域逐字未改）。
  - **测试**：新增 `alert_event_archive_test.go` 七项用例——dry-run 预估量与 execute 实际搬运量一致且都只含已处理行、**未处理（`open` / `acknowledged`）旧行与保留期内的行在 execute 后仍是热库行**（逐 id + 状态断言）、overview 水位与「实际可搬运集合」同口径、删除阶段对「归档侧不存在」的行零删除（并反向验证已搬运行照常删除）、域注册表规模 / 顺序、保留期键四处登记。既有两处「热改项总数」golden 断言同步 39 → 40，handler 的归档域总数断言同步 8 → 9。


- **namespace 显示名与描述编辑入口（FR-239）**：后端 `PATCH /admin/v2/namespaces/{id}` 早已支持 `displayName` 与 `description`，但管理台没有入口——改一个显示名也要直接打 API。现补齐：详情面板新增「编辑」入口与「稳定业务标识创建后不可修改」的常驻提示；编辑弹窗里 `code` 以**只读**输入展示，只读由三重保证（只读输入、不进请求体、服务端 `IMMUTABLE_IDENTIFIER` 兜底）；保存后列表与详情同步刷新。真机验收：改名与描述落库、`code` 未变、审计命中 `namespace.update`。

- **MCP 工具调用流水落库与查询（FR-240）**：此前 `tools/call` **完全不落库**——协议入口把请求直接转发给 MCP SDK，各工具 handler 内部的领域审计也不带工具调用上下文（工具名 / 风险等级 / 耗时 / 结果），流水页面因此没有数据源。现用 SDK 的 receiving middleware 在 server 构造期收口（不改 78 处工具注册与 handler 签名）：每次调用记 clientId / profile / 工具名 / 风险等级 / 结果 / 原因码 / 目标摘要 / 耗时 / traceId 与时间；**参数与结果正文一律不入库**（三档脱敏——目标标识白名单是唯一允许存值的一档，内容类键只记键名与字节数，其余只记键名，文本先脱敏再截断）；结果与原因码复用既有 `IsError` / `GetError` 约定，未知工具另补判据覆盖「目录内但本次未注册」；写入异步非阻塞（队列满即丢弃并计数），保留 180 天并纳入归档域与危险设置键；新增游标分页加六维过滤的查询端点与按 id 查单行。规格见 [mcp-invocation-audit](docs/specs/mcp-invocation-audit.md)。

- **MCP 调用流水页面与危险操作视图（FR-241）**：管理台新增 `/mcp-invocations`，沿用连接明细页与审计页的主从范式（不自创交互）：主列六维筛选条加游标分页，右侧详情抽屉展示字段全集并常驻说明「参数正文与结果正文都不入库」；**危险操作视图**可一键收窄到被拒或关键风险调用（开关带条数与口径说明），危险行附整行标记，便于追溯凭据异常与被拒调用。

- **MCP 生产模式执行面拒执（FR-242）**：FR-237 的 `production-mode` 此前只在注册与清单期隐藏 critical 工具——工具若因开关翻转时机意外可见、或客户端缓存了旧清单，仍可被调用。现在调用路径上再判一次同一开关与同一份工具目录（不引入第二真源）：拒绝时原 handler **完全不执行**（零副作用）；正常路径下工具本就未注册（表现为 SDK 的 `unknown tool`），本层是「已注册后翻转开关」的兜底（纵深防御）。持久留痕由 FR-240 的调用流水承担，同一事件不双写。

- **调度准入作用域（FR-244）**：调度决策此前**只认 `zone` / `purpose` / `plugin`**——调用方无法表达"我只要某一类节点"（例如某个玩法模式、某一档放量范围）。现把 FR-243 写进注册表的那一份节点自声明标签**只读接入**调度准入判定（决策见 [ADR-0087](docs/adr/0087-scheduling-admission-scope-over-self-declared-labels.md)）：`POST /beacon/v2/agent/schedule/decide` 新增可选请求键 `admissionScope`，在**生成候选的那一刻**收窄候选；`GET /beacon/v2/agent/schedule/candidates` 每台候选按需带出 `labels`。**只读接入、不新增第二真源**（决策读的就是声明端点写进注册表的那一份），仍不进健康打分、候选排序与 `?tag.*=` 过滤真源。规格见 [sched-admission-scope](docs/specs/sched-admission-scope.md)。
  - **为什么要作用域**：`purpose` / `plugin` 是自由文本自述，不构成可判定的契约（无上限也无相等语义）；"某一类"只能由接入方在**自己声明的标签**上解释（Beacon 不解释任何 key 语义），而前一版「声明不进入调度决策」的措辞恰好让它读不到。本次据此**重新裁定 ADR-0086 决策 4 的该条**（该 ADR 其余决策不变），语义为**备选之间 OR、备选之内 AND、逐项精确相等**（不 trim、不折叠大小写，归一化只由写声明的一方做一次）。
  - **三态与 503，不静默忽略**：作用域非空而本进程**没有**标签读取真源时返回 `503 admission_unavailable`（当前状态、可重试）——**绝不**退化成"忽略作用域照旧决策"，也**不**报成"没有候选"；门面补 `ScheduleState` 三态（`CHOSEN` / `NO_CANDIDATE` / `UNAVAILABLE`），并把占位实现与降级路径此前把"看不到"印成 `no_candidate` 的取值**更正为 `unavailable`**；候选契约 `labels` **缺键 = 真源未装配**、`{}` = 该节点没声明过，两种状态在线上可区分。
  - **退化形态与上限**：缺键 / `null` / 空数组 / 全空备选（如 `[{}]`）一律按**不限制**处理（逐位等同旧行为，不读真源、不报 503）；备选 ≤ 8、单备选键 ≤ 20（键值长度沿用 FR-227 的 `key ≤ 32` / `value ≤ 128`），且 `key` 去空白后须与原文相等，越界或非规整一律 `400 INVALID_PARAM`。
  - **判定顺序与结论**：先准入作用域、后可调度性，决策明细 `excluded` 记 `admission_scope_mismatch` 并排在健康原因之前；`admissionExcludedCount` 只计因作用域被排除的台数（健康原因不计，为 0 时不下发该键）；**全部**候选都被作用域滤掉时 `failReason = no_candidate_in_scope`（稳定事实），而"部分作用域排除 + 部分健康排除"仍为 `no_candidate`（健康属可恢复的当前状态）。
  - **兼容性与取值变更**：`BeaconScheduling` 新增两条 `default` 重载（`scope` 为 `null` / 空作用域 → **委派既有重载**；非空 → 缺省实现抛「不支持」，**绝不静默忽略**），既有三个方法与两个既有构造器的**签名一字未改**（本次以 `javap` 人工逐条比对，仓内暂无自动化二进制兼容门禁）；旧 agent 不下发 / 不读新键时行为逐字不变；降级期候选快照**保留 `labels`**，而原本不带该字段的旧快照恢复后仍是"看不到"（不被空 map 冒充）。

### 修复

- **CI 门禁对堆叠 PR 的中间层失效**：`.github/workflows/ci.yml` 的 `pull_request` 原限定 `branches: [master]`，于是 base 指向上层 feature 分支的堆叠 PR **完全不触发 CI**（GitHub 显示 `no checks`）——中间层得以在无门禁状态下把破坏性变更累积到下一层。本轮正是如此：`feat/roster-and-zone-authority` 把归属真源迁到 `server.zone_id`、跑红了两个仍只种旧 `zone_assignment` 表的集成用例，而修种子的提交落在它上面的第三层，导致该 PR 从打开起 CI 恒红。现去掉 base 分支限制：任意 base 的 PR 都跑质量任务，`push` 仍限 `master`、产物生成路径不变。`pull_request` 事件取 **base 分支**上的本文件，故改动随最底层 PR 合并前即可对其上的堆叠层生效。

- **审计按结果（成功 / 失败）筛选**：`audit_log.result` 列（`ok` / `fail`）自审计域落地起就已写入，KPI 卡也一直按它拆分成功 / 失败计数，但**查询链路完全没有该维度的过滤**——`AuditFilter` 无字段、handler 不解析参数，审计页想「只看失败操作」只能导出后自行筛。现补齐：仓储层 `AuditFilter` 增 `Result` 并在共用的 `applyFilter` 加等值条件（一处改动即覆盖热查询、冷查询并表与导出三态，`List` / `ListCold` / `Stream` 同口径），handler 的公共过滤提取函数解析 `result` 参数并做白名单校验（仅 `ok` / `fail`，非法值 `400 INVALID_PARAM`；校验点在写响应头之前，非法值不污染导出响应）。管理台审计页筛选条新增「结果」下拉（位于目标类型与时间范围之间），列表、导出与冷查询同口径；`GET /audits/analytics` 同样校验该参数，但聚合口径刻意不受其影响——返回结构自身即按 ok / fail 拆分统计，过滤后另一计数恒为 0 会自相矛盾。
  - **顺带修复**：`delivery.blob.cleanup` 的审计写入此前落 `result="success"`（不在 `ok` / `fail` 约定内，被 KPI 聚合当成失败），已归一为 `model.ResultOK`；同一轮排查把 MCP OAuth 域几处 `"ok"` / `"fail"` 字面量也换成常量，防后续漂移。历史脏值（已落库的 `success` 行）不受本次影响，需运维窗口单独清洗。

- **告警簇代码审查提出的四项加固（审查结论为「可安全合入」，这四项在合入前顺手补齐）**：
  - **单条 MCP 告警工具的观测范围校验缺失（中）**：`beacon.alerts.events.handle` 只取 `id/status/note`、**没有 scope 入参**，而同一批的 `beacon.alerts.events.batch-handle` 会把 `envId` / `namespaceId` 解析成观测范围并注入筛选条件——于是**批量受约束、单条不受约束**，持有 `automation` 凭据的调用方可绕过观察范围直接改行（范围外的行对只读工具不可见，却能被单条工具改掉）。现给单条工具加 `mcpScopeInput` 并按**目标告警的 `namespace`** 判定（`scope.All` 恒真，否则须为 `scope.NamespaceCodes` 精确成员），范围外即拒且零写。单条没有筛选条件可注入，只能「先读目标、再判范围」——判据是目标自身的事实（告警的 `namespace` 落库后终身不变，不存在读到处理之间被改走的窗口）；**范围外与「目标不存在」共用同一条拒绝文案**（`告警不存在或不在观察范围内`），否则两者文案的差异本身就是一个存在性探针（可逐 id 探出观察范围外是否存在该告警）。范围解析失败统一回「观察范围无效」（与批量同文案，原为字面量，现收口为常量）。服务层为此新增 `AlertEventService.Get(id)`（不存在 → `ErrAlertEventNotFound`），`Handle` / `HandleBatch` 的语义与 HTTP 面一字未改。
  - **孤儿清理器的判据 3 键比对依赖逐字节相等（中，当前不可达但成本极低的加固）**：候选侧的 `namespace` 来自 agent 上报落库值（`alert_event.namespace`），在册侧来自 `namespace.code`（控制面登记值），两侧仅大小写或首尾空白不同就会**漏配** → 判据 3 被误判为「不在册」→ 在册实例的告警被自动关闭（安全红线被绕过）。现新增 `repository.AlertOrphanMatchKey`（`TrimSpace` + `ToLower`）作为**单点归一**：在册集合以此建键、候选侧在比对现场用同一函数现算，两侧不可能分叉。归一只服务于判据 3 的集合命中——候选自身携带的 `Namespace` / `ServerID` 保持原值（它们要回查运行时注册表、并作为自动消解 UPDATE 的 `WHERE` 入参，归一会让大小写敏感的库上 UPDATE 打不中行），这一点在函数与聚合处都写了注释。
  - **孤儿清理器的自动消解会无条件覆盖人工已读痕迹（低）**：该路径原先复用 `AutoResolveByServer`（`status <> 'resolved'` 全关），会把 `acknowledged` 行的 `handled_by` / `handle_note` 覆写成 `system` + 固定文案，而本表无历史表、自动消解不逐条写审计——事后无法从行上区分「人工已处理」与「系统自动消解」（正是人机留痕设计要区分的事）。现新增 `AutoResolveOpenByServer`（只消解 `status='open'` 的行），孤儿清理器改用它；**生命周期触发点（恢复 `online` / 主动下线 / 归档 / 永久删除）仍复用原写点**——它们以「该实例的告警已无出路」为前提（触发条件已消失或实例已由运维处置），关掉人工确认过的行是期望行为，而**外部消失**只有「实例不见了」这一事实，不据此撤销运维的处置痕迹。**语义变更与取舍**：代价是「外部消失 + 人工已确认」的告警不再被自动关闭、需运维自己收尾（降噪主量的压测滞留告警全部是 `open`，故不受影响），方向与判据 3「宁可留噪音、不可静默抹掉运维可见的状态」一致。既有用例中「`acknowledged` 行也被消解」的断言已按新语义改写为「保持 `acknowledged` 且 `handled_by` / `handled_at` / `handle_note` 三列逐字段不变」，并新增仓储层用例锁定该写点。
  - **注释与目录登记的风险等级不一致（低）**：`mcp_tools.go` 注册处的注释写「告警处置：中等风险直接执行」，而 `mcpToolCatalog` 登记为 `high`、spec 与 API 文档同为 `high`——「风险等级」与「是否走审批」是两把尺子，注释把两者混为一谈，容易被后人当成放宽门禁的依据。注释已改为「**高风险**（与目录登记同档）但直接执行」，并把该理由写进注释本身；[ARCHITECTURE](docs/ARCHITECTURE.md) 里同一处「中等风险动作」的措辞一并改正（文档与代码同源的错误措辞需要一起改，否则下次审查还会以文档为准）。
  - **测试**：新增/改写五项——单条工具的范围用例（范围外拒绝且状态 / 痕迹 / 审计零改动、范围外与不存在文案逐字一致、失效范围先拒、范围内正常直执、缺省范围即全局）、孤儿清理器的键归用例（候选写成 `PROD` / ` prod ` / `LOBBY-1`，在册目录为 `prod` / `lobby-1`，断言保持 `open`）、仓储层 `ActiveServerKeys` 归一断言、仓储层「只消解 `open`、`acknowledged` 三列痕迹逐字段保留」用例，并改写原「`acknowledged` 也被消解」断言。三项加固均做**变异验证**（分别去掉范围校验、去掉归一、把新写点改回 `status <> 'resolved'`，对应用例精确报红）。
  - **文档同步**：[mcp-domain-tools-and-approval-handoff](docs/specs/mcp-domain-tools-and-approval-handoff.md) §4.2（单条也受观测范围约束、范围外与不存在同文案的理由）、[API](docs/API.md) 告警处置工具一行、[alert-dedup-and-auto-resolve](docs/specs/alert-dedup-and-auto-resolve.md) §3「安全红线 / 关闭动作」与 §6 验收、[ARCHITECTURE](docs/ARCHITECTURE.md) MCP 段。

- **代码审查发现的三处缺陷（上一条「消息分片路由」与拓扑别名改动的引入 / 遗留，均有明确复现证据）**：
  - **按 ID 直查的回退窗口会被「未来日表」挤占（高危）**：`recentDailyTables` 按日降序取最近 8 张日表时**未过滤晚于当前的日期**——而上一条修复的动机恰是「历史脏数据落在 `msg_trace_97270109`（公元 9727 年）这类未来日表」，这类表按日降序恰好排在真实日表之前，会把整个回退窗口占满，于是**新消息按 ID 直查反而查不到**（回退能力被自己的脏数据反噬）。现给该函数加「锚点 = 控制面当前时刻」，留 1 天时钟容差（容纳建表任务预建的「明日」日表与跨时区 / 时钟偏差）后**丢弃晚于锚点的日表**，再取最近 limit 张，窗口语义明确为「约 8 个真实日表」；`FindByMessageID` / `FindByCorrelationID` / `FindCorrelated` / `FindPayload` 四条直查路径统一经 `recentLookupTables` 传锚点。未改成全表扫描（防全表扫描是硬约束）。**取舍（有意识）**：垃圾日表里的历史行不再参与有界回退（要查只能显式按表查 / 人工搬表），窗口优先保证当前写入路径刚落库的行必可查。
  - **`parentId: 0` + 合法旧字段被判成「冲突」（中，对部分客户端是行为回归）**：`v2ParentRef` 原判定顺序把「`parentId: 0` 且旧字段有值」当冲突，并提示「保持两者取值一致」——对零值无从执行；而改前该请求合法（未知字段被忽略），对「同时序列化新旧两字段、新字段取零值」的客户端属向后兼容回归。现把 `parentId == 0` 视为「未提供」并回落到旧字段，只在 `parentId > 0` 且与旧字段不一致时报冲突；`parentId: 0` 且旧字段也缺省仍报「缺父级」（文案照旧点名应传字段）。
  - **消息发送校验仍用「不校验版本位」的旧函数（判定为有意，补注释锁口径）**：`validateSendParams` 用 `store.TimeMsFromUUIDv7`（只判可解析、不校验版本位）而非写侧已改用的 `TrustedTimeMsFromUUIDv7`。经比对 spec §3.3「非规范 UUIDv7 的 ID 仍被受理（不新增拒绝路径、不改响应形状）」、§3.1「不做拒绝写入」、§7 验收 #5（明确覆盖 UUIDv4 客户端）与 `docs/API.md` send 一行，判定为**有意设计而非遗漏**：UUIDv4 必须继续受理，否则该消息连终态行都没有。故**不改行为**，只在该行加中文注释写明「仅校验可解析性、不校验版本位——UUIDv4 合法」，并标注「若改判会让现有 UUIDv4 调用方开始 400，属契约行为变更」；spec §3.3 同步写明该口径。
  - **测试**：repository 新增 `TestMessageDirectLookupIgnoresFutureDayTables`——8 张公元 9727 年垃圾日表 + 8 张真实日表（含明日预建表），断言真实行按 ID 直查与 payload 直查均命中、同一 `message_id` 的影子行命中的是真实日表那行、回退窗口逐张等于真实日表（顺序与 1 天容差一并锁定）；**已验证关闭过滤时该用例精确报红**（窗口被垃圾日表占满、真实行查不到，即审查描述的场景）。handler 新增 `TestV2TopologyCreateZeroParentIDFallsBackToLegacyField`——`parentId: 0` + 三个旧字段分别建成 BC 集群 / 大区 / 小区，并反向锁定「`parentId > 0` 且不一致仍冲突」与「零值 + 旧字段缺省仍是缺父级」，被拒请求零落库；**已验证旧判定下该用例报红**（`parentId(0) 与 namespaceId(1) 冲突`）。既有用例 `TestMessageDirectLookupFindsLegacyMisroutedRow` 的断言（垃圾日表里的历史行仍可回退查到）与本次修复直接冲突，已按新语义改写为上述用例。
  - **文档同步**：[v2-connection-message-storage.md](docs/specs/v2-connection-message-storage.md) §3.1（回退窗口只含真实日表、1 天容差、约 8 个真实日表及取舍）、§4.2「未投递消息的可追踪语义」第 1 条、§3.3（发送侧只判可解析性、不校验版本位）。

- **批量接入脚本的换区路径必然误报失败（与真实语义不符）**：换区是**两段式**——批准工单只做「清空全部归属 + 写预填目标 + 把绑定身份重入 pending」，归属要等该身份**再次确认**时才落地（`initRezone` → `driveIdentityPending`，再由 `applyApproveBinding` → `completeRezoneApprove` 落区）。脚本此前在批准工单后**直接轮询归属**，从未补这次重确认，于是换区的机器必然白等满 `--execute-timeout`（默认 120s）、被标记「归属 fail」，整条命令以退出码 3 结束；必须**再跑一遍**（第二遍在步骤③重新批准身份）才成功。现补 `wait_identity_pending` 并复用 `approve_one` 完成重确认，汇总表标为「重批准」以区别于首次批准；判据刻意是「**必须等到 pending**」——若把仍然 active 的旧状态当作「无需重确认」放行，重确认会被静默跳过、归属永不落地，而脚本只会看到超时。
  - **测试保真度同步修正**：伪控制面原先把 `rezone` 与 `assignment` 归为同一 kind 并**立即落位**，与真实语义相反，因此既有 83 项断言全绿也掩盖了该缺陷。现按 `initRezone` 的两段式语义实现（清空归属 + 写 pending + 身份重入 pending，身份确认时才落区），并补两条断言锁住「换区机身份被批准两次」与「汇总表出现重批准」（断言 83 → 85）。**反向验证**：去掉重确认后测试立即在 apply 场景失败。

- **一键接入脚本的两个高危缺陷：凭据经 curl argv 暴露给同机进程；`--rotate-token` 自相矛盾且会把该域既有 agent 全部打 401**：两者都在 `scripts/ops/onboard_servers.sh` 上，且都是「脚本自己的声明与实现相反」——顶部写着凭据不得进命令行，代码却把凭据展开进 curl 的 argv。
  - **凭据进 argv（修法：改走 0600 的 curl `-K` 配置文件）**：`http_get` / `http_post` 与登录、namespace 列表两处裸调用都用 `-H "Authorization: $auth_header"` 和 `-d "$payload"`，这些值会展开进 curl 的 argv；argv 来自 `/proc/<pid>/cmdline`（权限 `444`，**同机任何用户 `ps auxww` 即可读到**，而 `/proc/<pid>/environ` 只有属主可读）。现新增 `curl_request` 收口全部四个调用点：`Authorization` 头与请求体经 `mktemp` 生成的 **0600** 配置文件（`header = "..."` / `data-binary = "@<请求体文件>"`）交给 curl，argv 里只留一个路径；配置文件与请求体用完即删，退出钩子（`0 HUP INT TERM`）连整个 0700 工作目录一起清掉。状态码处理、错误文案、dry-run 语义逐字未改。
  - **实测对照**（伪控制面把登录与 GET 各挂 8 秒以留出抓取窗口，同时采样所有 curl 进程的 cmdline）：修复前抓到 `-d { "username": "admin", "password": "SUPER-SECRET-PASSWORD" }`（口令 2 次）与 `-H Authorization: Bearer session-token-abc123`（会话 token 2 次）；修复后同样两次调用只剩 `-K /tmp/…/private.XXXXXX`（该文件 `-rw-------`），口令与 token 各 0 次。
  - **`--rotate-token` 自相矛盾（修法：拆成独立子命令，新明文按 0600 落盘）**：原实现把轮换当作接入流程的前置，轮换后的新明文只留在内存变量里（stdout 只打前缀），紧接着的 token 比对却拿**新明文**去比**各台配置里的旧 token**，必然 mismatch → `exit 1`；而轮换此时已经生效，该 namespace 下既有 agent 全部 401，调用方却拿不到新明文。现拆为 `--rotate-token-only`（只轮换，不与接入流程耦合；`--token-out <文件>` 按 0600 落盘并拒绝覆盖已存在文件，或 `--print-token` 打印一次），接入流程见到废弃的 `--rotate-token` 直接报用法错误并指明正确用法；轮换前先验证明文去处（目录存在可写、目标不存在），轮换后响应无 token 字段则引导到管理台重轮换，只有落盘失败才把明文打到 stderr（避免「轮换已生效却没人知道新 token」）。轮换子命令同样默认 dry-run，且与 `--manifest` 互斥。
  - **测试**：`test_onboard_servers.sh` 断言 43 → 83 项。新增包装 curl 记录每次调用的 argv、`-K` 文件内容与权限：`Authorization` / 密码 / 会话 token / 请求体均不出现在 argv，每次调用都带 `-K` 且配置文件与请求体恒为 0600，凭据确实在配置文件里（而不是「干脆没传」），退出后临时目录零残留（含报错退出路径）；轮换侧覆盖 `--rotate-token` 报错且零请求、无去处时退出 2、dry-run 不轮换不落盘、apply 后新明文与响应一致且权限 600 且零 approve、`--print-token` 恰好打印一次、目标已存在时拒绝覆盖且不轮换。`sh` / `bash` / `dash` 三种解释器全绿。
  - **文档同步**：[docs/OPERATIONS.md](docs/OPERATIONS.md) §1.3 增补「凭据怎么到达 curl」与「轮换 token 的正确用法与爆炸半径」（含 `--rotate-token` 的废弃原因）。

- **跨服消息「发出去就消失」：非 UUIDv7 的 `message_id` 让终态行落进永不进入查询窗口的垃圾日表**：真机接入验收实测——用 agent 身份 `POST /beacon/v2/agent/messages/send`（`targetKind=server`）发送，响应 `200 {status:accepted}`；目标 agent 未启用 messaging（默认 `messaging.enabled=false`，不 poll）故消息不会送达，但按 `msg_trace_<日期>`、按 `message_id`、按 `namespace_id` 全查不到任何记录，等待数分钟仍无 `expired` / `failed` 痕迹，表现为「既没投递、也没落终态、无任何痕迹」。排查结论：**消息终态其实已经落库，只是落错了分片**——`store.TimeMsFromUUIDv7` 只取 UUID 前 48 位当毫秒时间戳、**不校验版本位**，而实测客户端的 `message_id` 是 UUIDv4 随机 ID（实测两条产线行均为此形态，payload 为验收测试内容），随机位被当成毫秒 → 终态行写进「由随机位推出的荒诞日期」日表（年份在数千年后），日期分片枚举（列表、异常链路聚合、按日期 SQL）永远看不到它；规格 §3.1 要求的「ID 时间与时钟偏差护栏」此前完全没有实现，另有两条静默丢行路径（`FlushDaily` 对无法解析 ID 的行直接计去重跳过，只在 Debug 日志可见）。**TTL 过期轮本身没有缺陷**（prod 该行确为 `expired(ttl_expired)`，清理轮日志正常）。
  - **修法（写侧：日表由可信时间决定）**：新增 `store.TrustedTimeMsFromUUIDv7`（校验 RFC 9562 版本位 7 + 变体位 10）。规范 UUIDv7 且内嵌时间与 `created_at` 偏差 ≤24h → 仍按 ID 时间定日表（「由 ID 即可定位物理表」不变）；否则按**控制面接收时刻**定日表并记 WARN。**不改「拒绝写入」**（拒绝同样等于该消息没有任何追踪行）、**也不再有「ID 解析失败即跳过」**：任何一条终态记录都落进可被查询窗口枚举到的日表，`msg_trace` / `msg_payload` 仍同事务写两表。
  - **修法（读侧：按 ID 直查有界回退）**：`created_at` 定表的行推不出表名，故按 `messageId` / `correlationId` / payload 直查在首选日表未命中时，最多再探测 8 张该基名最近日表（一次表名枚举 + 主键点查，不做全表扫描、不隐式建表），命中记 WARN。发送方 / 运维拿 `message_id` 仍能查到最终去向与 `fail_reason`。
  - **顺带**：`sentAt` 缺省回退只采用**可信**的 UUIDv7 内嵌时间，随机 ID 不再把随机位当发出时刻写进 `hops`（宁缺勿假，`sent` 事件时间留空）。
  - **测试**：store 新增结构校验用例（UUIDv4 / 版本 6 / 变体非法一律判不可信）；repository 新增四组——不可信 ID 按接收时刻落表且垃圾日表根本不产生、完全不可解析的 ID 不再被丢弃、按 ID 与 payload 直查回退命中（不存在者仍返回空）、`serverId + 时间窗` 列表查询可见；service 新增端到端用例（send → 目标全程不 poll → 超 TTL → `expired(ttl_expired)` 在真 sqlite 日表里按 ID 与管理面查询口径均可见，同时覆盖规范 UUIDv7 与实测 UUIDv4；正常 poll 的 `delivered` 路径作回归对照，含 `dispatched_at` / `delivered_at` / `duration_ms`）；handler 新增管理面可见性用例（`/admin/v2/messages?messageId=` 与 `serverId+时间窗` 都能看到该过期消息）。
  - **已知缺口（已登记 spec §8 待定 11）**：控制面进程重启仍会连同内存中的 in-flight（`accepted` / `dispatched`）消息一起丢失且不留终态行——本域按「终态才落库」设计，落库前不可查；如要求「重启后仍可追踪」，需另立「入队落 pending + 终态覆盖写」方案（接受 2× 写放大）。
  - **文档同步**：[v2-connection-message-storage.md](docs/specs/v2-connection-message-storage.md) §3.1（落表日判定与有界回退）、§3.3（`message_id` 契约与兜底口径）、§4.2（新增「未投递消息的可追踪语义」）、§5/§7 验收 #5、§8 待定 11；[docs/API.md](docs/API.md) send 与 messages 列表两行补充语义说明（响应形状未变）。

- **真机接入验收用 HTTP API 从 0 建拓扑连踩三坑（每个都只回 `INVALID_PARAM` 或语义不明的错误，必须读源码才能猜对）**：
  - **父级字段名三套 → 统一别名 `parentId`**：`POST /admin/v2/bc-clusters` 用 `namespaceId`、`/regions` 用 `bcClusterId`、`/zones` 用 `regionId`，而同一能力的 MCP 建树工具入参统一叫 `parentId`（`beacon.topology.*.create`），照 MCP 文档写 HTTP 调用必错。现三个创建端点**同时接受** `parentId` 与各自原有字段（旧调用方一字不改）：只给其一时取该值；两者都给且不一致 → `400 INVALID_PARAM` 并点名冲突的两个字段；两者都缺省 → `400 INVALID_PARAM` 并点名应传 `parentId`（附旧字段名），不再回泛化的「参数错误」。
  - **`name` / `code` / `displayName` 语义混乱 → 文案自解释**：传 `{"name":"接入验收集群","code":"onb-bc1"}` 被拒为 `AMBIGUOUS_IDENTIFIER`，但原文案只说「name 与 code 不一致」，完全不提示正确姿势（`name` 是兼容旧字段、须等于 `code`，展示名走 `displayName`）。**只改文案、不改判定规则**——该错误由环境 / namespace / BC 集群 / 大区 / 小区五类创建共用 `normalizeStableName`，接受与拒绝规则是契约，逐字未动；新文案直接给出修正方式（`name` 须与 `code` 完全相同，展示名改用 `displayName`，或只传 `code + displayName`）。合法组合（只传 `code` / `code + displayName` / `name == code` / 只传 `name`）行为不变并有测试锁定。
  - **大厅成员分配端点割裂 → `server-assignments` 直接受理**：`POST /admin/v2/server-assignments` 对 `target.kind=lobby_cluster` 直接 `INVALID_PARAM`，必须改调 `/admin/v2/server-placement-transfers` 且没有任何提示。现按**方案 A** 在 assignments 端点上直接受理：把数字 `serverIds` 逐台解析为业务 `serverId` 后复用既有的单服迁移 service 方法（`RequestTransferServerPlacement`，不复制归属迁移逻辑、不制造第二套语义），一台一张票据按请求顺序返回——`202` + `{approvalRequestId,status,operationKey,secretReturned,tickets:[{serverId,approvalRequestId,...}]}`，`operationKey=topology.lobby_member.move`；批量提交按 server 分片派生 `Idempotency-Key`，重放幂等。单服语义原样保留（排空门、已确认 backend 角色校验、`lobby_cluster.member.*` 专项审计、归属互斥），非法入参（`serverIds` 为空 / 含无效 id / `target.id=0` / `isDefaultEntry=true`）回可读 `INVALID_PARAM` 并指出修正方式。原 `/server-placement-transfers` 端点行为一字未改（有回归测试锁定），MCP / 内部调用方拿到的也不再是泛化参数错误。
  - **测试**：handler 新增五组用例（`parentId` 单给 / 旧字段单给 / 两者一致 / 两者冲突 / 缺父级与显式 0；四种 name-code 组合 + 不一致文案；大厅单台与批量落地 + 非法入参可读；原迁移端点不回归）；service 新增三组用例（转发前校验且零副作用、逐台出票与重放幂等、非 HTTP 调用方的可读指引）。文档同步：`docs/API.md` 区服权威段与两个端点行、`docs/API-v1-legacy.md` 迁移指引、`docs/specs/stable-business-identifiers-and-display-names.md` 与 `docs/specs/lobby-cluster-authority.md` §3.4.2。

- **环境删除守卫的「区服归属」检查读退役表而静默失效**：`NamespaceService.guardDeletable` 判「该环境是否仍有区服归属」时一直查已退役的 `zone_assignment` 表（该表仅由 v1 写路径写入，生产恒 0 行），而它前一道「在线实例」检查只看运行时注册表——两者叠加，**环境下的实例全部离线后，删除守卫不再有任何拦截**。现改读现行真源 `server.zone_id`（新增 `ServerPlacementRepository.CountAssignedByNamespace`，口径与归属解析一致：只计已分配到小区的实例，仅挂 BC 集群 / 仅入大厅集群不计入），并同步测试种子（种整条 `namespace → bc_cluster → region → zone → server.zone_id` 链路）与三处装配点，测试含反向验证（把计数改成恒 0 后用例精确报红）。
  - **影响面**：v1 `DELETE /admin/v1/namespaces/{code}` 已返回 410 且 `NamespaceService.Delete` 当前无生产调用方，故本条属「修正逻辑正确性、防未来误用」，不是线上行为变更。

- **同一实例反复检出并发身份冲突把「事件」页刷屏（`identity-conflict` 未纳入 FR-232 收敛）**：告警收敛此前**只对 `health-transition` 生效**——`identity-conflict` 每次检出都插一行，理由是「每次 `detail` 带不同的 boot 冲突明细，合并会丢上下文」。但真机上一次冲突处置后（保留一方恢复 `active`）副本再起、再被检测往复，就会再插一行：同一台机器的同一件事被拆成多条待办，待办数随检出往复无界增长，与刚修掉的「一次恶化被拆成多条」同因。现把 `identity-conflict` **纳入收敛**，语义与 `health-transition` **完全一致**：同一实例在未 `resolved` 期间**只保留 1 行**，`occurrence_count` 累计检出次数、`last_at` 刷新、`level` 取最高、`status` 不回退（`acknowledged` 保持）、`created_at` 保持首发；`message` / `detail` 取**最新一次**冲突（反映最近一次冲突双方，最具诊断价值）。已 `resolved` 的行不参与合并，同键再检出照旧另起一行。
  - **不需要类型分支**：该类型不写 `to_status`（恒为空串），方向维度「只升不降」的比较对空值自然不成立；参与收敛的类型集收口在 `service.convergesOnRecord` 单点定义，其余预置枚举（`publish-fail` / `backend-unreachable`，均无真实触发点）仍逐条留痕。
  - **取舍**：合并后单条 boot 冲突明细只留最近一次，「检出过 N 次」由 `occurrence_count` 表达；**逐次检出**改由 identity 域审计追溯（每次检出写一条 `identity.conflict_detected`，`target_ref=identityId`，含时间），这是「何时检出几次」的唯一来源。**逐次 boot 明细在任何地方都不留存**（审计 `detail` 为空、`agent_identity.conflict_peers` 每次覆盖只存最近一组）——合并前亦然，非本次新增的信息损失。
  - **测试**：新增四个用例——同键连续检出 3 次仍 **1 行**（计数 3、`detail` / `message` 取最后一次、`created_at` 首发、`to_status` 恒空、`last_at` 前进）、**不同实例 / 不同 namespace 不互相合并**（对照行计数与文案逐字段不变）、`acknowledged` 再检出不回退、`resolved` 后再检出另起一行；另加**端到端接线用例**（sink 用真 `AlertEventService`，与 `cmd/beacon/main.go` 装配一致）：两次检出 → 2 条 `conflict_detected` 审计 + **1 行**告警（计数 2、`detail` 含第 2 次检出的 boot）。既有 `TestFR232*` 全绿（`health-transition` 收敛不回归）；原先断言「identity-conflict 不参与收敛」的用例已按新语义改写（类型隔离断言保留：两类仍各成一行、互不触碰）。规格见 [alert-dedup-and-auto-resolve](docs/specs/alert-dedup-and-auto-resolve.md) §3。

- **运维主动下线的实例，其未处理告警永久滞留 `open`**：告警的自动关闭路径此前只有「实例恢复 `online`」（FR-232）与「实例 / 环境被归档或永久删除」两类，**v1 主动下线**（`InstanceService.Offline`，FR-49）不在此列——运维在管理台把实例「下线」后，该实例被明确判定不应再上线（落 `server_offline` 拒绝态，重注册一律 `403 INSTANCE_OFFLINE_REJECTED`），却没有任何路径去关它的告警，待办里因此留下一条永远不会消失的条目。现把主动下线接入自动消解：写入下线态**成功之后**顺带把该实例的未处理告警置为 `resolved`。
  - **处理语义**：落 `handled_by=system` + `handle_note=「实例已主动下线，自动消解」`（与其余自动消解触发点同风格，管理台仍能区分系统自动消解与人工处理）；已 `resolved` 行不参与 UPDATE，重复下线幂等（0 行受影响且不改写既有处理时刻）；严格按 `(namespace, serverId)` 收敛，同环境其它实例与其它环境的告警**不受影响**。
  - **取消下线（`Online`）刻意不做任何告警动作**：它只解除拒绝态，实例此刻仍未上线（下线已把它移出内存可用集，需 agent 降频探测重注册或运维 reconnect），把「运维点了取消」当成「实例已恢复」会把尚未恢复的真实故障悄悄标成已处理，运维再也看不到该实例的待办；其告警仍由既有恢复路径（重注册 / 心跳翻回 `online` 时的自动消解）处理。
  - **失败不阻断下线**：消解在事务**提交之后**执行、失败仅记 WARN（与 `maybeAutoResolve` 同取舍）——下线是运维的明确意图，不能因告警表侧的读写问题而失败或回滚。测试覆盖四项：下线后消解（open / acknowledged 均落 `resolved` + 正确 note）、不误伤其它实例与其它环境、重复下线幂等、`Online` 不动作（并以真实恢复路径作对照，证明消解链路本身有效）；另覆盖「告警表不可用仍下线成功且下线态照常落库」。规格见 [alert-dedup-and-auto-resolve](docs/specs/alert-dedup-and-auto-resolve.md) §3。

- **连接明细页默认时间窗过小，页面看起来「没有数据」**：本页按「窗口内**新开**会话」过滤（`opened_at` 落在时间窗内），而进页默认窗只有 1 小时——真实流量稀疏时（真机实测某 UTC 日仅 4 次会话、最近一次在 73 分钟前）默认视图恒空，且空态只说「当前条件下无连接记录」，既不提示口径也不给出路，容易被误判成接口坏了。现把默认窗上调为 **24h**（时间窗上限 168h 与「强制显式时间范围」防护机制均未变，24h 最多跨 2 张日表，仍禁全量扫描；规格 [v2-connection-message-storage](docs/specs/v2-connection-message-storage.md) §4.3 与 §决策 7 同步更新），空态文案补上查询口径与出路（可扩大时间范围，或填写服务器 ID / 玩家 UUID 查询历史）；URL 非法 `window` 参数的回落口径同步改为 24h。
  - **未做**：查询口径仍是「窗口内新开会话」，未改为「窗口内活跃」（含仍未断开的长会话）——那属后端过滤语义变更，需另行确认。

- **管理台多处把后端英文枚举直接当文案显示（i18n key 未映射）**：审计页「最高频动作」KPI 卡此前直接把 `audit_log.action` 的原始枚举当值渲染（`value: top?.action`），不经任何 i18n——`instance.register` 一旦成为窗口内最高频动作，卡片上就会出现裸枚举；审计 action 的本地化映射本身也不完整（后端 `enums.go` 定义 155 个动作，locale 只映射了 89 个），未映射的动作在列表 / 详情 / 命令面板里回退显示英文枚举；命令观测页的类型白名单与翻译都缺 `bc-directory-resync`（后端早已有该命令类型，但类型下拉列不出、深链 `?type=` 会被静默重置为「全部」）；英文界面另有 8 个 `system.*` 键缺失（MCP 客户端明文弹窗的复制 / 已复制 / 关闭按钮、环境表单的业务标识与显示名字段）而回退中文。
  - **修复方式**：抽出共享的 `auditActionLabel`（单一 key 前缀 + 单一 `t()` 调用点），KPI 卡、审计列表、审计详情面板与页眉命令面板四处复用，未映射动作仍回退原始枚举（宁可显英文也不显裸 key，同时不阻断后端新增动作）；locale 两语补齐 69 个缺失动作映射（zh / en 键集完全对齐）与 `bc-directory-resync`，命令类型白名单同步补项；`en/system.ts` 补齐 8 个缺键。
  - **防回归**：审计 action 覆盖测试改为**真源驱动**——测试直接解析后端 `enums.go` 的 `Action*` 常量，与 zh / en 两份 locale 取差集断言为空，并经真实 i18next 实例取值验证点号键解析（此前是手工硬编码 29 个动作的清单，后端 155 个里缺的 69 个测不出来）；测试同时断言真源动作数下界，防正则 / 路径失配导致守护空转。

- **审计页「目标类型」筛选器被复制粘贴渲染成两个**：同一 state 上挂了两个一模一样的下拉，界面上并排出现两项「目标类型」。删除重复项，保留一个。

- **告警「确认」与「标记已处理」两个动作没有任何语义说明**：两个按钮并排出现却都不解释差异，真机反馈「两个处理方式不知道选哪个、为什么要两个」。现补 hover 提示：**确认**＝已接手但事件尚未结束（后续同类触发继续合并进该条、不新增行，并立即停止计入健康分罚分）、**标记已处理**＝关闭该事件（同类异常再次发生会另开一条新记录）。状态机本身未改。

- **实例 / 环境被归档或永久删除后，其未处理告警永久滞留 `open`**：告警的自动关闭路径一直只有「实例恢复 `online`」（FR-232），而归档与永久删除**完全不触碰** `alert_event`——实例已从 `server` 表消失、永远不会再恢复，其告警因此再也回不到 `resolved`（prod 实测：155 条 open 告警涉及 53 个已不存在的实例，**压测实例用完即删**的场景尤其集中，待办数只增不减）。现在四条生命周期路径与既有命令过期逻辑并列、在同一事务内顺带自动消解：**实例归档**、**实例永久删除**（`server.permanent-delete` 审批链，以及 `updateServerLifecycle` 内并列为防御的永久删除分支）、**环境归档**、**环境永久删除**（关闭该环境下全部未处理告警，含集群级无实例行）。
  - **处理语义**：一律落 `resolved` + `handled_by=system`，`handle_note` 分别记「实例已归档，自动消解」「实例已永久删除，自动消解」「环境已归档，自动消解」「环境已永久删除，自动消解」，管理台仍能区分系统自动消解与人工处理；已 `resolved` 行不参与 UPDATE，重复执行幂等（0 行受影响且不报错）。
  - **消解边界**：实例级按 `(namespace, server_id)` 收敛、环境级按 namespace **code** 收敛（`alert_event.namespace` 存的是 code，实例路径手上只有 `namespace_id`，故先解析，解不到时静默跳过不阻断生命周期操作）。测试对「同环境其它实例」与「其它环境」两类告警都断言**未被触碰**——一条 UPDATE 打宽会把无关告警误标为已处理，比不消解更危险。
  - **未做**：「恢复 `online`」的既有自动消解行为未改；未新增定时任务或保留期清理。（**v1 主动下线**当时不在此列，已由后续条目单独接入。）规格见 [alert-dedup-and-auto-resolve](docs/specs/alert-dedup-and-auto-resolve.md) §3。

- **同一实例的一次健康恶化被拆成多条告警刷屏（FR-232 收敛键含方向）**：告警收敛键原为 `(namespace, serverId, type, to_status)`——**方向每变一次就新开一行**。prod 实测 10 台实例下线，每台经历 `degraded(info) → lost(warning) → offline(warning)`，三跳各开一行共 **30 条**涌进「事件」页：同一台实例的同一件事被拆成 3 条待办，处理完一条还剩两条，且都算作「未处理」。现把收敛键改为 `(namespace, serverId, type)`（**去掉方向维度**）：**同一实例同类型在未处理期间只保留 1 行**，恶化链上的后续跳数并入该行，30 条 → **10 条**（每台实例待办恒为 1 条）。
  - **合并取最严重（不是无条件覆盖）**：行内 `to_status` **只升不降**，严重度序 `degraded < lost < offline` 由 `healthStatusSeverity` 单点定义——否则 `offline` 之后再来的 `lost` 会把方向降回轻态，丢掉「该实例已下线」这一信号；`level` 仍取最高（`severity_override` 非空的人工改级条目不动）；`occurrence_count` 累计跳数、`last_at` 刷新、`created_at` 保持首发时间；`message` / `detail` 取**最新**一跳（收敛行是「进行中的同一个事件」，文案反映此刻状态而非首次快照）。
  - **不误合并 / 不回退**：不同实例、不同类型（`health-transition` vs `identity-conflict`）各成一行且互不触碰；已 `acknowledged` 的行再触发仍保持 `acknowledged`；已 `resolved` 的行不参与合并，同键再触发另起一行（既有语义未改）。本次收敛**只对 `health-transition` 生效**（该边界已由上方「同一实例反复检出并发身份冲突把事件页刷屏」条目扩大：`identity-conflict` 现按同一语义收敛，类型隔离不变）。
  - **既有库升级安全**：收敛索引由 `idx_alert_event_dedup`（`server_id, namespace, to_status, type`）换为 `idx_alert_event_dedup_v2`（`server_id, namespace, type`）。实测 GORM `AutoMigrate` 对索引**只增不删、且同名索引不比对列定义**（表中已有同名索引即跳过，改 tag 不会生效），故迁移在 `AutoMigrate` 之后**显式 DROP 旧索引**（`HasIndex` 判存 → 既有库执行一次、全新库与重复启动均为无操作）。**只删索引，不删列**：`to_status` 列保留，历史行方向仍可读可筛；升级专项测试覆盖「旧索引被清理、新索引列序正确、一列不删、一行不丢、字段值原样」。

- **实例被外部删除后，其未处理告警永久滞留 `open`（没有删除信号可依赖）**：告警的自动关闭路径此前只有「恢复 `online`」与「实例 / 环境被归档或永久删除」两类——都要求控制面**先收到**那条生命周期操作。但实例被**外部删除**（压测实例用完即删、实例被直接销毁、从未在 `server` 表登记过对应行）时控制面收不到任何信号：`server` 表里没有行可走生命周期消解、注册表里早已没有该实例、告警也永远等不到 `online`，于是永久停在待办里（prod 实测：压测结束滞留 30+ 条，与此前 155 条同因）。现新增后台清理器 `AlertOrphanSweeper`（单 goroutine + 10 分钟周期，随进程关停退出）自动关闭这类告警。
  - **四项判据（缺一不可）**：① 该 `(namespace, serverId)` 存在未处理（`status <> 'resolved'`）告警；② 该实例**不在运行时注册表**（无任何在线 / 失联登记）；③ 该实例**不在 `server` 表活动目录**（不存在 `lifecycle = active` 的行；`archived` / `tombstoned` 行不算在册，其告警由既有生命周期消解覆盖）；④ 其告警最近触发时间（`last_at`，空则 `created_at`）距今**超过阈值**。
  - **安全红线（判据 ③）**：**在册**的真实实例即使离线很久，其告警也**绝不能**被自动关闭——运维必须看到。测试对「在册 + 不在注册表 + 远超阈值」断言保持 `open` 且无任何处理痕迹，并做了变异验证（去掉判据 ③，该用例立刻失败）；反之未在册的归档 / 墓碑行照常兜底关闭，否则墓碑行会让告警永远滞留。
  - **关闭语义**：走 `AlertEventRepository.AutoResolveOpenByServer`（一条 UPDATE、**只影响 `status='open'` 的行**，天然幂等），落 `handled_by=system` + 固定说明「实例长期失联且不在受管目录，自动消解」，管理台据此区分系统自动消解与人工处理；**不碰 `acknowledged` 行**（人工已确认的行带手写的 `handled_by` / `handle_note`，覆盖后本表无历史表、自动消解不写审计，再也分不出人机痕迹——取舍见 [alert-dedup-and-auto-resolve](docs/specs/alert-dedup-and-auto-resolve.md) §3「关闭动作」）；不逐条写审计、不新增 HTTP 端点、不动前端。
  - **阈值可配**：新增热改设置键 `alert.orphan-timeout-hours`（默认 24 小时、下界 1；config.yml 作首启种子，设置页 / 设置 API 热生效并登记为高影响设置、改动走审批 + 审计）。配置层对 ≤0 的取值 fail-fast，否则「已超阈值」判据恒真、告警当轮即被抹掉。
  - **查询形态**：候选聚合与在册目录各一条集合查询（新文件 `repository/alert_orphan_repo.go`，未触碰 `alert_event_repo.go`），无 N+1。候选聚合取「行级读时间 + 应用层按实例取 `MAX(COALESCE(last_at, created_at))`」而非 SQL `MAX(...) GROUP BY`——聚合表达式列没有声明类型，SQLite 驱动会把时间聚合结果当字符串返回（实测 `unsupported Scan ... into type *time.Time`），行级查询的时间列各驱动都能原生扫描成 `time.Time`（守 DB 可移植）。`server_id` 为空的非实例维度行（集群级告警）不参与本清理器。

- **`degraded`（亚健康）单独刷告警，一次网络抖动就能刷屏**：健康扫描此前把 `degraded` / `lost` / `offline` 三个态都当「异常转移」派发告警，而 `degraded` 只是「心跳变陈旧、尚未达 TTL」的提示级态（后端实例自动定级 `info`）——一次网络抖动或一次 GC 停顿就能让一批实例同时转 `degraded`，刷出成片提示级告警，且它们随后要么自行恢复、要么转 `lost` 由后者再告警一次，属纯噪音。现把派发范围收窄为**只为 `lost` / `offline` 告警**：`degraded` 不再单独产生告警（真正失联仍照常告警，不丢信号）。
  - **不动 `isAbnormal`**：它的语义是「健康判定异常集合」且被别处复用，收窄它会把与告警无关的健康判定一并改掉；过滤只做在告警派发函数内，并有测试断言 `isAbnormal(degraded)` 仍为真，防后人「顺手」收窄。
  - **测试同步**：原断言「3 个异常转移各告警 1 次（含 `degraded`）」的用例改为断言只剩 `lost` / `offline` 两条，并新增「只发生 `degraded` 转移时一条告警都不派发」的回归用例。

## 1.3.0（2026-09-30）

### 新增

- **MCP bearer 支持客户端凭据直连（长驻客户端免自行续期）**：`/admin/v2/mcp` 此前只接受经 `POST /admin/v2/oauth/token` 换取的 `mct_` 短期 access token，而该 token 只有 15 分钟有效期——长驻客户端（常驻 Agent 运行时、MCP 客户端进程）必须自行实现续期循环，否则就得外挂 stdio 桥接脚本代持并刷新凭据。现在 bearer 增加第二类形态：客户端 secret（`mcs_`）可**直接**作为 bearer 使用，客户端因此不再需要续期逻辑，也不再需要桥接进程。
  - **行为变化**：`Authorization: Bearer` 按前缀分派——`mcs_` 走客户端凭据直连校验，其余凭据（含 `mct_`）仍走原有 access token 校验，**token 路径未改一行**。直连凭据可反复使用、无 15 分钟窗口；前缀不合规 / 哈希不匹配 / 客户端已吊销统一回 `401`，不区分内部原因。
  - **规范约束不变**：access token 有效期仍为 15 分钟，两类形态都**不签发 refresh token**；直连路径不参与 audience 校验（端点固定为 `/admin/v2/mcp`，该路径的 audience 精确比对只存在于 token 路径）。
  - **安全边界**：直连模式下 secret 本身即长期凭据，其吊销与轮换**天然即时生效**——吊销（client 转 `revoked`）与轮换（改写 `secret_hash`、递增 `secret_version`）在下一次请求即被拒，无需缓存失效、也无需等待窗口过期。正因凭据不再自然过期，**生产环境必须经 HTTPS 反向代理**，明文直连仅限内网 / 回环（`mcp.allow-insecure-internal`）。明文 secret 仍只在创建 / 轮换响应中出现一次。
  - **回归测试**：补 4 项用例（正确 secret 放行且主体与客户端记录一致、已吊销拒绝、轮换后旧 secret 拒绝而新 secret 放行、前缀命中但哈希不匹配与 `mct_` 形状 / 过短 / 空凭据一律拒绝）。规格见 [built-in-admin-v2-mcp-and-oauth](docs/specs/built-in-admin-v2-mcp-and-oauth.md) §4.4，接口见 [API](docs/API.md)，运维排障见 [OPERATIONS](docs/OPERATIONS.md) §9.2。

- **MCP 工具风险分级真源与生产模式门禁（FR-236 / FR-237）**：MCP 的 78 个工具此前只有 `observer` / `automation` 两档 profile，**跨环境固定**——同一份 `automation` 凭据在测试与生产环境看到的工具完全一样；且工具清单是硬编码字符串，与既有 `OperationDescriptor` 的风险等级靠「工具名去前缀 ≈ operation kind」的**未声明隐式约定**耦合（实测 50 个映射里仅 5 个真符合该约定，其余为点号转下划线、复数转单数、词序反转乃至完全无关名）。
  - **工具级风险目录（FR-236）**：新建 `mcpToolCatalog` 作为工具发现与门禁的**单一真源**（工具名为唯一键，登记风险等级、可见 profile、`RequireApprovalDecide` 与对应 operation kind，后者的显式化取代了上述隐式约定）。`MCPToolNames` 改为从目录派生、删除原 78 项字符串清单；新增泛型 helper `mcpAddTool` 包裹 SDK 注册（69 处调用点，覆盖全部 78 个工具），与 `MCPToolNames` **共用同一判定函数**，使「清单声明」与「真实注册」不可能漂移。
  - **分级结果**：`critical` 10 项 / `high` 44 项 / `low` 24 项。有 operation kind 的工具其 MCP 面等级**不得低于**既有 descriptor（测试断言该不变量，保证 MCP 面只比人类管理台更严）；其中 9 项在 MCP 面**提级**为 `critical` 而**不改动既有 descriptor**（零回归）——依据是机器主体的可发现面应严于人类管理台。
  - **生产模式（FR-237）**：新增 `mcp.production-mode` 启动项（默认 `false`，仅 yaml）。开启时 `critical` 档工具对客户端**完全不可发现**（表现为「工具不存在」而非「执行被拒」），`low` / `high` 不受影响；与 `mcp.allow-approval-decide` 正交但**优先**（生产模式下即使开启该开关，审批决定工具仍不可发现）。关闭时 `tools/list` 与既有**逐工具零差异**。`GET /admin/v2/mcp/config` 增加只读字段 `productionMode`，管理台客户端页同步展示。
  - **附带收益**：automation 侧 78 个工具的完整定义实测约 22–26 KB（≈7,000–9,000 tokens 的会话级固定开销），生产模式隐藏 10 项可减少约 13%。
  - **回归测试**：目录自洽（工具名非空唯一、等级取值合法）、**真实注册集合与目录派生集合双向一致**（经 `mcp.NewInMemoryTransports` 会话枚举，避开静态扫描漏掉 helper 注册的 15 个工具）、descriptor 不变量（精确覆盖 + 显式豁免清单，防 kind 拼错后静默免检）、生产模式两态差集精确等于 critical 集合（对 `allow-approval-decide` 两态各验一次）、observer 集合不受开关影响；生产模式同样作用于**运行时注册**（防「清单隐藏、实际仍可调用」错位）；**新增工具漏登记即以红灯暴露**——`mcpAddTool` 对未登记工具留痕、覆盖测试断言该痕迹为空（变异验证：删除目录中任一项条目，测试立即失败并指名漏登记的工具）。规格见 [mcp-tool-risk-grading](docs/specs/mcp-tool-risk-grading.md) 与 [mcp-production-mode-gate](docs/specs/mcp-production-mode-gate.md)。

### 变更

- **agent 数据面注册端点更名为 `/data-plane/attach`（FR-233，语义消歧）**：v1 的 `POST /beacon/v1/agent/register` 与 v2 的 `POST /beacon/v2/agent/register` **同名却不同职责**（v1 = 数据面挂载 + 机器注册直落；v2 = 身份状态机 pending→审批→active），在真机搭建时直接造成过接入误判（判定「功能重叠该退役一个」，并据此排查到错误方向）。现把 v1 端点更名为 `POST /beacon/v1/agent/data-plane/attach`，语义显式化为「**挂载数据面**」而非「注册身份」。
  - **运行时行为逐字不变**：鉴权、机器注册直落（FR-222）、审计、registry 写入、状态码语义全部保持。新端点仍留在 `/beacon/v1/agent` 路由组内（该组挂 `agentTokenMiddleware`，是机器注册「受信内部调用方」判定的唯一来源，移出即静默失效）。
  - **旧路径保留一个版本周期的兼容别名**，行为不变，但**仅旧路径**在响应回带 `Deprecation: true` 与 `Link: </beacon/v1/agent/data-plane/attach>; rel="successor-version"`；新路径不带（头设在路由包装层而非 handler，避免新路径也被读作已废弃）。旧客户端忽略未知响应头即可，故为非破坏性。
  - **agent 插件**改用新路径，并在新路径返回 404（对端为尚未支持新路径的旧控制面）时自动回退旧路径重试一次——避免「插件先升级、控制面后升级」导致接入中断；其余状态码（200/400/401/403/409）一律不回退，以免掩盖真实错误（如 409 重复 serverId 被误当作版本不匹配而重试）。
  - **配置注释澄清两个 token 的区别**：控制面 `agent-token` 是**共享 token**（v1 数据面凭据 + 机器注册唯一信任源）；agent 本地键 `beacon.bootstrap-token` 是 **namespace token**（v2 身份注册凭据，按库中哈希校验）。二者是不同凭据、取值互不相同——用错通道正是真机 401 的常见成因，此前 `config.example.yml` 的「需与 bootstrap-token 一致」表述含混。
  - **外部平台（如 JianManager）需同步推送路径**；兼容别名窗口内旧路径仍可用。规格见 [agent-registration-endpoint-disambiguation](docs/specs/agent-registration-endpoint-disambiguation.md)，决策见 [ADR-0084](docs/adr/0084-agent-registration-endpoint-disambiguation.md)。


### 修复

- **golangci-lint 的 `exhaustruct` 禁用失效（工具链配置漂移）**：`.golangci.yml` 的 disable 列表列的是 `exhaustruct`，而 golangci-lint 自 **v2.13.0** 起把该 linter 拆成两个**并列条目**——旧的 `exhaustruct`（标记 Deprecated）与新的 `exhaustruct_v5`（`WithVersion(5)`）。`default: all` 会启用新条目，仅 disable 旧名因此失效：本地 v2.14.0 下暴露 **3232 个**存量问题（涉及 403 个文件，测试占 61%）。经核对，v2.12.2→v2.14.0 之间 builder 的唯一新增注册项即它，其余 disable 项均有效（未知 disable 名会硬报错，本地跑通即证明）。
  - **修复**：`.golangci.yml` 补列 `exhaustruct_v5`，并把 CI 与 RC 两条流水线的 `golangci-lint-action` 版本从 `v2.12.2` 升到 `v2.14.0`——**两者必须成对**：只补 disable 会让 v2.12.2 因不认识该名而硬报 `unknown linters`。写法沿用仓库既有先例（`wsl`/`wsl_v5`、`gomodguard`/`gomodguard_v2` 均为新旧双列）。
  - **顺带修一处既有告警**：升版后 `revive` 新报出 `service.NewGopsutilCPUSampler` 返回未导出接口（`unexported-return`）。按该规则的意图把 `cpuSampler` **导出**为 `CPUSampler`——接口语义与全部实现不变，调用方以 `:=` 推断类型故无需改动。
  - **验证**：本地 v2.14.0 全量 `golangci-lint run ./...` 报 **0 issues**；`service` / `handler` 包测试全绿；`go vet`、`gofmt` 通过。


- **MCP 通道在会话空闲后永久卡死（端点无状态化）**：`/admin/v2/mcp` 的 Streamable HTTP 传输此前配置了 5 分钟会话空闲超时。会话一旦失效，客户端再次调用会收到 session not found；而主流客户端（含 NarraFork 内置 HTTP 客户端）在会话失效后不会重发 `initialize`，通道因此永久卡死、只能人工重连。现端点改为**无状态**（方向依据 MCP SEP-2567）：不读也不写 `Mcp-Session-Id`，每个请求使用带默认初始化参数的临时会话，传输只接受 POST。
  - **行为变化**：不再下发 `Mcp-Session-Id`；客户端携带的陈旧会话 id 被忽略而非据以拒绝；GET 返回 `405` 并带 `Allow: POST`（DELETE 不再具备会话终止语义，故不注册进 MCP 路由）；服务端重启或长期空闲不再使通道失效。**鉴权、受众校验与工具可见性逐字不变**（无状态化不放宽任何安全检查）。
  - **审计**：规格中原列的 `mcp.session.opened/closed` 随无状态化取消——无会话即无生命周期事件（该项自规格起草起从未实现）。
  - **回归测试**：该端点的会话行为此前零测试覆盖，本次补 5 项断言（无会话头可连续调用、响应不下发会话 id、携带陈旧会话 id 不被拒、GET、DELETE 在 handler 层返回 405 且带 `Allow: POST`、缺 bearer 仍 401）。规格见 [built-in-admin-v2-mcp-and-oauth](docs/specs/built-in-admin-v2-mcp-and-oauth.md)。
- **按玩家寻址的跨服消息全部失败（真机 Lodestone e2e 发现）**：门面 `sendToPlayer(playerName, ...)` 面向调用方收的是**玩家名**，而控制面名册只按**玩家 UUID** 索引——agent 把名字原样填进 wire 的 `targetPlayerUuid`，两侧无人转换，结果所有按玩家寻址的消息（跨服私聊、切服结果回传等）都落 `failed / player_not_online`，即便该玩家明明在线。修复分两处：
  - **名册同时索引 UUID 与玩家名**（小写归一，UUID 优先）：`roster.Store` 加 `byName` 索引与 `ResolvePlayer`（先查 UUID、未命中回退按名）；连接摄入登记玩家名；名册重建的 `SELECT` 补 `player_name` 列并恢复名索引（**漏这处会让控制面一重启名索引即为空、缺陷复现**）。转换只能在控制面做——子服 agent 只有本服在线列表，看不到异服玩家，无法自行把名换成 UUID。
  - **名册的「当前所在服」改取 `last_backend`**：原先取 `first_backend`，而 open（玩家刚登入代理时发）尚不知后端、首后端要等 close 才上报，故名册长期只有代理——按玩家寻址的消息被投到代理、因无对应 handler 报 `no_handler_for_type`。现改为：agent 在玩家**进入 / 切换到**某子服时补发一条携当前位置的 open（复用既有 `kind`，不动 wire 枚举），存储层 open 冲突时**只刷新位置列**（有值才覆盖）而非整体丢弃。逐步切换本身仍不记流水（守既有会话行取舍）。
  - 回归测试：roster 按名解析 / 大小写不敏感 / close 同步摘除 / 重建后按名可解析；`message_service` 按名投递（同域 + 跨域 + 不在线仍判 failed）；`insertConnOpens` 位置刷新与保留；`ProxyConnectionTracker` 补发 open 复用 connId。
- **批量建服时每台都要人工解绑身份（FR-235，真机验收发现）**：CP 推送（FR-222 机器注册）会替**尚未启动插件**的服预先建一行 active 身份——因为插件还没生成自己的身份，控制面只能凭空造一个占位身份。等插件真启动注册并走审批时，会撞上这行**控制面自己造的壳**，被当成「他人占用」要求人工 `forceUnbindOccupier`；批量建 N 台即 N 次人工解绑，与 FR-222「消灭 60 次人工审批」的立项初衷**直接冲突**（2026-09-24 真机 11 台全部中招，逐台人工解绑才完成接入）。
  - **判别依据**：预置空壳从不带 `boot_id`（它是插件进程级随机值，控制面不可能预知），而真 agent 身份在注册入口强制要求 `bootId` 非空。故「来源为机器注册 **且** `boot_id` 为空」唯一指向控制面预置的壳。
  - **修复**：①机器注册新建身份标记来源 `machine_registered`（新增枚举）；②审批遇占用者时，若判定为预置壳则**自动解绑让位**，不再要求人工，让位记独立审计动作 `identity.preplaced_yielded`（与人工强制解绑可区分，见下方修复条目）；③存量按同判据回填（幂等）。
  - **安全边界不变（明确不做）**：**真身份**之间的冲突（有 `boot_id` 或来源非预置）仍返回 `server_id_occupied` 并必须人工强制解绑，FR-141 身份冲突防线不削弱；`disabled` 身份拒绝被机器注册复活的边界不变。
  - **升级后存量冲突自动消退**：已被回填标记的预置空壳，其 pending 身份可直接审批通过，无需人工解绑。外部平台（如 JianManager）**无需改动**。规格见 [preplaced-identity-auto-yield](docs/specs/preplaced-identity-auto-yield.md)。
- **被人工禁用的预置身份会被自动让位（FR-235，代码审查发现）**：FR-235 的自动让位判据只看「来源为机器注册」与「`boot_id` 为空」，未排除 **`disabled` 状态**——而 `disabled` 是人工/审批侧的**止损动作**（`refreshMachineRegisterIdentity` 明确「不得被机器注册通道悄悄复活」）。结果是：把某个预置身份禁用后，真 agent 审批时**不勾选强制解绑也能顶掉它**，绕过止损意图。现判据增加状态维度（`disabled` 一律不自动让位，必须人工显式强制解绑），与机器注册路径的同类边界对齐。
- **自动让位与人工强制解绑在审计上无法区分（FR-235，代码审查发现）**：自动让位原复用 `identity.rebind_with_force_unbind`（前端标签「强制换绑身份」），审计看起来像人工强制操作，无法回答「谁让的位」。现自动让位改记独立动作 `identity.preplaced_yielded`（operator=`system:preplaced-yield`），人工强制解绑仍记原动作。
- **插件回退判据漏判「老控制面 + 已构建前端」形态（FR-233，代码审查发现）**：原判据「新路径返回 404 才回退」经真机实测证伪——老控制面把未匹配路径交给内嵌前端做 SPA 兜底（`r.NotFound(h.Web.ServeHTTP)`），**有前端产物的正式构建会回 200 + text/html 而非 404**（实测：无前端回 404 text/plain、有前端回 200 text/html）。此时插件不回退，反而把 HTML 当 JSON 解析并抛异常，注册中断。现改为按响应 `Content-Type` 是否为 `application/json` 判定（三种形态实测全部正确），并补两条加固：200 响应必须含非空 `instanceKey`（否则判失败，不把「假成功」带入数据面）、解析异常兜底转 `Failed` 交上层退避（不让异常逃逸打断注册循环）。
- **MCP 内网直连部署的 `allowed-hosts` 语义说明与实现相反**：`config.go` 注释称该白名单留空会「回退 SDK 默认（放行 localhost/127.0.0.1 等）」，但 `MCPProxyPolicy.hostAllowed` 在留空时**只放行与 `public-base-url` 的 host 完全一致的 Host**，导致同机 MCP 客户端连 `127.0.0.1:19999` 持续 401，且日志只显示 `ADMIN_UNAUTHORIZED`，无从判断是 Host 白名单所致。现把三处注释（`config.go` / `mcp_proxy_policy.go` / `config.example.yml`）改为与实现一致的描述，并在 `docs/OPERATIONS.md` 新增 §9.1「内网明文直连部署」——给出含 `allowed-hosts` 的完整配置样例，以及客户端侧必须对齐的 audience / 凭据归属 / Host 三要素（多套 Beacon 共存时拿错凭据同样只回 401 `invalid_client`，需分别核对）。

## 1.2.0（2026-09-24）

### 新增
- 未归属服可直接指派为大厅成员（A1 / FR-225）：`/zones` 未分配篮的目标选择树新增「大厅集群（入口服）」节点，与小区 / 集群并列呈现（同样受搜索过滤）。选中大厅目标后对每台服逐条**走统一审批**提交归属迁移（`transferServerPlacement`，与小区 / 集群分配同一通道，不新增直改通道）；「同时设为默认入口」在大厅目标下隐藏（默认入口是小区级语义，大厅成员不适用）。大厅集群按 namespace 唯一（ADR-0075），故选「全部命名空间」时按所选服的共同命名空间回退解析，跨命名空间选择时不提供该目标。
- 拓扑呈现大厅集群成员（A4 / FR-225）：可视化拓扑在树分组下方新增「大厅集群（入口服）」层，逐台渲染 `lobby_cluster_id` 非空的子服（门字形 + 在线/离线状态点），标签显示「入口服 N 台 · 含离线」；点成员节点出右侧面板给出入口服身份与在线/离线态。按 ADR-0083「入口服 = 大厅成员」，不新增独立入口实体，数据取既有 `/admin/v2/servers`。
- 告警收敛与防堆积（FR-232，增强 FR-89/FR-157）：`alert_event` 新增 `occurrence_count` / `last_at` / `to_status`（方向维度）列与 `(server_id, type, to_status)` 复合索引。`health-transition` 告警写入改为按收敛键合并——同一未恢复键重复触发只 `occurrence_count+1`、刷新 `last_at`、取最高级，不插新行；已 `acknowledged` 的条目再触发不回退 `open`；实例由非 online 恢复为 online（心跳续上 / 重新注册）时其未恢复告警自动置 `resolved`（`handled_by=system`，note 标明自动消解；触发挂在 `InstanceService.Register`/`Heartbeat`——恢复不经健康扫描的 Sweep 输出）。列表显示合并计数徽标「×N」与「最后」触发时刻，抖动场景下待办计数保持有界。
- 告警分级与人工升降（FR-231，增强 FR-157）：按「健康级别 × 角色」矩阵自动定级（`offline`/`lost` 的 proxy/大厅成员 → `critical`、普通 backend → `warning`；`degraded` 的 proxy/大厅 → `warning`、其余 → `info`），角色由控制面权威事实解析（`kind=proxy` → proxy、`lobby_cluster_id` 非空 → lobby、其余 → backend；无角色信息按 backend 规则安全降级）。新增 `GradeAlert` 纯函数（穷举单测）；新增 `severity_override` / `overridden_by` / `overridden_at` 列与 `POST /admin/v1/alert-events/{id}/level` 人工改级端点（写覆盖列 + `alert-event.level_overridden` 审计）；前端详情面板新增「调整级别」与「已手动调整」标记。
- 告警详情关联该服近期状态与时间线（FR-230，增强 FR-157）：新增只读聚合端点 `GET /admin/v1/alert-events/{id}/context`，一次性返回该服近期状态（健康真源：级别 / 分数 / 在线 / 原因 / 采样时刻）+ 该服告警时间线（查 `alert_event`，近 24h 内最多 20 条、时间倒序、含级别与处理状态），`/alert-events` 详情面板内嵌呈现。服务器已归档 / 域外 / 无 `serverId` 时状态卡降级空态（无 `serverId` 的集群级告警时间线按 namespace 退化），不报错；不复制存储、观测范围循 FR-213。
- 告警按筛选批量处理（FR-229，增强 FR-157）：新增 `POST /admin/v1/alert-events/handle`，按当前筛选条件（类型 / 级别 / 观测范围）对全部「未处理」告警一条 UPDATE 跨页批量落 `acknowledged`（一键已读）或 `resolved`（一键已处理），并在同事务写一条 `alert-event.batch_handled` 批量审计（含条件 + 命中数 + 操作者）；已非 open 条目不受影响，重复执行幂等。前端 `/alert-events` 新增「处理当前筛选」入口。术语统一为「已读 = acknowledged、已处理 = resolved」，不改既有三态 UI。
- 服务器键值标签（FR-227）：server 支持可维护的 `key=value` 标签（**破坏性语义变更见「变更」**）（单机 ≤20 个，key ≤32 / value ≤128，key 唯一、重复覆盖）。新增 `server_tag` 表；`PUT /admin/v2/servers/{serverId}/tags`（按 key 增改）、`DELETE /admin/v2/servers/{serverId}/tags/{key}`（幂等删除），均为低风险直执 + `server.tag_updated` 强审计（含 key 与新旧值）；列表支持 `?tag=k:v` 重复参数交集筛选，`ServerView` 回带 `tags`；资产列表展示标签 chip、支持标签筛选与弹窗增删。**同源**：FR-29 的 `tag.<key>=<value>` 发现过滤改读 `server_tag`（不再匹配实例注册 metadata），以本表为 server 标签唯一真源。
- 健康详情区分「角色不适用」与「未上报」（FR-228 §4）：此前所有不适用因子统一显示「不适用」，运维无法分辨是「该角色本就没有这个指标」（如 proxy 无 tps/capacity、backend 无 conn）还是「agent 未上报 / 采不到值」——前者无需动作，后者要排查。现按 `kind` + 因子名在前端推导成因（不改契约、不改后端）：角色本就不适用仍显示「不适用」，未上报 / 数据不可得改显「未上报」。依据 FR-32 §4.4 适用矩阵与后端 `health_calc.go` 的 applicable 判定（后者已由 `TestFactorApplicabilityByKind` 固化），推导规则有穷举单测与接线测试双重守护。
- Agent 上报容量上限（FR-228，增强 FR-32 健康打分）：agent-bukkit 反射读取 Paper `max-players` 并注入身份 `capacity`（取不到回 0），使健康 `capacity` 因子由「不适用」转为参与打分（该列已存在，此前恒为 0）。旧 agent 仍降级为不适用，不改总分口径。**`conn` 因子语义已拍板（2026-09-22）：维持 FR-32 母规格的 proxy 口径（`r=conn/connSoftLimit`），不改公式**——原稿设想的「backend 饱和度 `playerCount/capacity`」与母规格「backend 无 conn」冲突，且现行 `capacity` 公式本身就是占用率（`online/maxOnline`），字面实现会让两因子对同一实例重复计分；改语义还会把 backend 评分分母由 90 抬到 100、改变落位排序，故不采纳（详见规格 §7）。
- Agent 上报服务器工作目录（FR-226，增强 FR-208）：v2 注册请求体新增可选字段 `serverWorkDir`（服务器工作目录绝对路径，取 agent 的 plugins 上级目录，与 FR-163 扫描根一致）；控制面 `agent_identity` 新增 `server_work_dir` 列并在身份 / 冲突视图回显，使并发身份冲突下能一眼分辨「哪台、哪个目录」。仅注册时上报一次，心跳可选携带（空值不覆盖上次上报）；旧 agent 未上报时字段为 `null`，视图降级展示「未上报」且不报错；纯增字段，向后兼容（旧控制面忽略该键）。
- 拓扑建树 MCP 工具（FR-221）：新增 `beacon.topology.bc-clusters.*`、`regions.*`、`zones.*` 共九个工具，语义与既有 `/admin/v2` 端点逐一对齐。建树是低风险结构操作，按「低风险按能力直执」原则直接执行并写审计，不产生审批票据；删除非空节点按既有约束拒绝；observer profile 不暴露写工具。
- 内部信任通道与机器注册（FR-222）：新增 `mcp.allow-machine-register` 开关（默认 false，公网部署必须保持关闭）。开启后，持 `X-Beacon-Token` 共享 token 的受信内部调用方经 `POST /beacon/v1/agent/register` 提交的注册直接置为 active 并完成绑定；关闭时行为与现状完全一致（仍落 pending 待人工确认）。无论开关状态，机器注册意图均写 `identity.machine_registered` 强审计（含 serverId、lastAddr 与调用来源 IP）。开启时启动校验强制 `agent-token` 为强随机值（拒绝留空与已知弱默认），否则拒绝启动。
- 审批决定工具与闭环自动化（FR-223）：新增 `beacon.approvals.approve` / `beacon.approvals.reject`（拒绝须给理由），仅 automation profile 可见；新增 `mcp.allow-approval-decide` 开关（默认 false）控制放行。默认关闭时审批决定权仍归人类，保持原分权设计；内网单操作者部署可显式开启以打通自动化闭环。批准与拒绝均写强审计。
- MCP 客户端管理台页（FR-224）：管理台新增 `/mcp-clients`（系统大域），承载 OAuth 客户端的日常运维——客户端清单（名称 / profile / secret 前缀与版本 / 状态 / 创建时间）、profile 能力说明、创建 / 轮换 / 启用 / 吊销四个生命周期动作，以及 MCP 入口部署配置的只读查看。创建 / 轮换 / 启用沿用既有审批申请端点（明文 secret 仅首次响应出现一次），吊销为二次确认后的直接止损；空 / 常规 / 超大量 / 异常四态齐备。
- 新增只读端点 `GET /admin/v2/mcp/config`：暴露 MCP 入口的启用状态、公网基址、可信代理网段、内网直连模式与两个开关，供运维判断外部 Agent 为何无法连接。任何启用状态下均返回 200；字段集合固定，绝不回显任何凭据（如 agent 共享 token）。
- 发布说明自动生成与依赖周更（FR-234）：RC 发布与 GA 晋级均开启自动发布说明（`generate_release_notes`，GA 显式以**上一个 GA** 为起点），Release 正文自动含「自上一 GA 起合并的 PR 标题清单」与 `Full Changelog` 对比链接，人工正文段保留在前；约定 PR 标题沿用 Conventional + 中文，标题质量直接决定对外 Release 说明外观。同批新增四生态（Go module / Gradle / npm / GitHub Actions）每周依赖更新配置，统一 `chore(deps)` 前缀、每次 ≤5 个开放 PR、全部经 PR 质量门合入 `master` 不直推。发布产物内容与不可变语义（tag 固定、资产原样复制、SHA-256 核验）不变。

### 变更
- **运维总览布局紧凑化（E1，FR-154 布局优化）**：`/dashboard` 在 1080p 下一屏看不全（底部告警 / 调度两区段需滚动），与 §「1920x1080 一屏优先」及 FR-154 验收不符。经演示模式 A/B mockup 用户浏览器评审拍板后落定：①补齐 E5 漏网——内容区彻底去标题（健康区「集群健康总览」标题行移除），各卡标题行统一收敛到区段头；②重复下钻入口去重（健康区「前往服务器」移除，`/servers` 入口由状态墙「查看全部」承担）；③**超量内容收进卡内自区滚**（状态墙 12 行、告警超量列表），不再随行数撑高整页；④轻微收紧区行距、卡内边距、玩家流画布高与调度成功率字号。落定后 1080p 实测四区段与 KPI 带同屏可见（底部边界 821px / 视口 900px），且 huge 场景（1200+ 服、1200 告警）高度与常规态一致。评审脚手架（`/dashboard-preview` 与 `EXTRA_PAGES` 机制）随评审结束移除。
- MCP 客户端管理由「仅管理 API + 审批中心」扩展为独立管理台页；相应修订 [built-in-admin-v2-mcp-and-oauth](docs/specs/built-in-admin-v2-mcp-and-oauth.md) 原「不新增独立 MCP 客户端管理页面」的决定，并在 `docs/UX.md` 的信息架构表登记该页。该页只消费既有管理端点，不改变「机器主体永不审批」的分权设计。
- `GET /admin/v2/mcp-clients` 与单条详情补充生命周期字段 `createdBy` / `createdAt` / `updatedAt` / `revokedAt`（未吊销时省略 `revokedAt`），供管理台回答「何时建的、谁建的、何时被吊销」。纯增字段，向后兼容。
- 管理台页眉与卡片样式统一：页面根间距、卡片内边距与页眉图标尺寸此前各页取值不一（间距有五种取值、内边距含 15px 魔数），现统一为设计系统刻度；并为此前缺少副标题的页面补齐职责说明。
- **服务器 `tag.*` 发现过滤真源切换（FR-227，破坏性）**：`/beacon/v1/agent/discovery?tag.<key>=<value>` 的匹配目标由**实例注册 metadata**（agent 上报、内存态）改为 **`server_tag` 表**（标签接口写入）。升级后，仅经标签接口登记的标签参与过滤；原先依赖 agent metadata 打标签的用法**不再命中**。因 metadata 不落库、无历史可迁移，需在升级后重新登记标签。
- **页眉层级与页面操作行归位**：①第二层页眉改为**面包屑在最左**（汉堡之后、环境 / 命名空间选择器之前），页面身份先于范围过滤出现；②原先「左半空、右半按钮」的**独立页级操作行**取消，各页操作下移融入内容区：`/zones` 并入区服树吸顶工具条、`/topology` 并入页签行、`/assets` 并入页签行、`/changes` 与 `/configs` 与 `/changes/history` 并入各自列表卡工具条、`/lobby-clusters` 并入作用域工具条卡。随之**移除已无引用**的 `@beacon/ui` `PageHeader` 组件（其唯一职责即该独立操作行；ui-wiki 对应条目并入 `SectionHeader`），避免后续页面再落回该形态。
- **页头去掉长描述并统一「全部命名空间」文案（E2 / E4）**：`PageHeader` 移除 `description` 接口与全部 26 处渲染点（25 页 + page-scaffold），页面职责说明不再重复占据首屏——原「内容区去大标题」后遗留的最后一段页内说明文案随之清空；同时清理随之失效的页面级 `*.mission` i18n 键（中英各 21 条）。「全部 namespace」中英混写统一为「全部命名空间」，`shell/env-filter` 全量接入 `common.envFilter.*`（中英各 14 键），审批页筛选文案同步归位为「命名空间」。
- **KPI 卡紧凑化并扩充各页指标**：`KpiCard` 改为紧凑形态（图标由右上角移到标签左侧、内边距与圆角收紧、数值字号下调），便于一行扫读多张卡，5 个页面统一生效。各页指标同步扩充（均取自既有列表 / 分析 / 健康接口，未改后端契约）：`/servers` 3→8（总数 / 在线 / 离线 / 待确认 / 未分配 / 亚健康 / 健康异常 / 遗留无身份）、`/alert-events` 4→7、`/audits` 3→6、`/commands` 5→7、`/dashboard` 4→6。口径上 `/servers` 的计数一律取健康视图在同一观测范围内的派生值，故各卡同域可比；「遗留无身份」由「当前页」改为该范围全量。数据未就绪一律以「—」占位，不把未取到读成 0。
- **服务器页操作列补图标与「?」说明（F1）**：`/servers` 操作列原「健康详情」为纯文字按钮、次要运维动作收在无说明的「⋯」菜单里。现「健康详情」补可见图标（Activity），「⋯」菜单项（默认入口 / 排空 / 禁用 / 解绑）各补图标，操作列表头新增「?」小问号——悬停 / 聚焦弹出该组操作的含义与写操作前提，并兼作无障碍名；「⋯」触发器 `aria-label` / `title` 明确为「更多操作」。

### 修复
- **告警级别筛选与展示未跟随人工改级（FR-231）**：按级别筛选查的是 `alert_event.level` 原始列，未考虑人工覆盖列 `severity_override`——把一条告警从 `warning` 改为 `critical` 后，`?level=critical` 查不到它、`?level=warning` 仍能查到；前端级别徽标也只显示原始级别，出现「筛出 critical 却显示 warning」。现统一按**生效级别**判定：后端筛选用 `COALESCE(NULLIF(severity_override, ''), level)`（标准 SQL，MySQL / SQLite / Postgres 通用），前端徽标改用 `severityOverride ?? level`（`✎` 标记保留以示人工调整）。
- **共享 agent token 比较改为常数时间**：v1 数据面中间件此前用 `rawToken == token` 比较 `X-Beacon-Token`，存在时序侧信道（可逐字节推断共享 token）。该 token 在开启 `mcp.allow-machine-register` 时是机器注册直落 active 的**唯一信任源**，故改用 `crypto/subtle.ConstantTimeCompare`（与 `auth.go` 的用户名比较同范式），并补长度不等 / 前缀 / 等长不同 / 空值等边界用例锁定。
- **待确认服务器 E2E 用例间歇失败**：`cluster-fr155` 的「注册待确认 → 确认接入」用例用全页 `getByRole('row')` 过滤 serverId 定位待确认行；确认接入后该服进入**资产表**（同样含 serverId），reload 后断言「待确认行消失」恒假失败（master 定时 E2E 近 10 次挂 4 次）。现把定位器限定在待确认抽屉内（`[data-slot="sheet-content"]`），并在 reload 后重新打开抽屉再断言，语义与作用域都正确。
- **告警列表 `?status=` 筛选被静默忽略（真机验收发现）**：`AlertEventFilter` 缺 `Status` 字段、`applyAlertEventFilter` 无对应分支、handler 也未接线，导致 `GET /admin/v1/alert-events?status=open` 被静默忽略——实测返回 18 条中混有 16 条 `resolved`，「只看未处理」形同虚设（前端还因此在客户端做分页后过滤，会丢行）。现补全三处（filter 字段 + 仓储条件 + handler 接线）。批量处理端点本身不受影响（仓储层自带 `status='open'` 条件，不会误伤已处理条目），故此为列表查询的独立缺陷。
- **告警收敛字段从未输出（FR-232，真机验收发现）**：`occurrenceCount` / `lastAt` 已定义于契约与 DB 列（migration 正常建列、写路径也正确落值），唯独漏在 handler 视图 DTO 与转换处，导致前端收敛徽标「×N / 最后」永远拿不到数据——功能等于不可见。现补全两字段输出。两处缺陷均为单测覆盖盲区（单测直接构造 service 调用，绕过 HTTP 参数解析与视图序列化层），由真机端到端验收暴露。
- **观测范围解析期不再误报空态**：页眉选了具体环境但 env 选项尚未就绪时，`useEnvNamespaceScope()` 依 fail-closed 语义返回空集合，各页会把这**未解析**的一瞬渲染成「无数据」空态。现改为**不发请求**（受 scope 收窄的 query 一律 `enabled: !envPending`），由 react-query 原生 pending 态承接骨架——11 个观测数据页（/alert-events、/audits、/commands 历史与队列、运维总览状态墙与告警卡、/servers 资产与待确认、服务分析对比 / 选服 / 决策）在解析期显示骨架而非空态；`NamespaceSelect` 解析期禁用并显示「范围解析中…」；`/servers` 待确认计数解析期置未知（徽标不渲染、KPI 显示「—」），不再显示假 0。用 `isPending` 而非 `isLoading` 判定：`enabled: false` 时 `isLoading = isPending && isFetching` 恒为 false，只有 `isPending` 能表达「尚未取数」。骨架语义为「新数据来到前不残留旧范围数据」，与 FR-214 的「切范围以骨架替代旧数据」一致。
- **测试套件单测时限校准（修复偶发脆失败）**：vitest 单测默认 5s 上限在 47 个文件并行（jsdom + MSW）下不够——同一用例单跑 1.1s、并行 2.0–4.0s，每轮全量稳定有 9–14 条落在 4–5s（最慢 4957ms，距失败线仅 28ms），冷启动那轮越线 3 条。现按既有约定（30 处用例已显式传 `20_000`）统一设 `testTimeout: 20_000`，只放宽上限、不改任何断言。
- **观测范围收窄此前整体失效（修复）**：页眉「观测环境 / 命名空间」选择器自 FR-213 起已切到 `observation-scope` 真源，但数据侧 `useEnvNamespaceScope` / `useEnvNamespaceCodes` 仍读旧的 `state/env-filter`（该 store 再无写入方、恒为「全部环境」），导致 `/servers`、`/zones`、`/topology`、`/audits`、`/commands`、运维总览等**所有观测 / 集群页的 env 收窄静默失效**——按环境过滤后仍请求全量。现统一改读页眉实际选择（`observation-scope`），并删除已死的 `state/env-filter.ts`；范围失效 / 空映射仍 fail-closed（不回退全量）。
- **点按钮改变页面布局的交互改为浮层**：三处交互此前点击后会在文档流里撑开区域或替换整页主体，把下方内容挤走，与「详情一律非模态浮层、不顶动布局」的交互契约不符——`/changes`「交付流程」原为列表上方内联插入说明卡（改为模态 Dialog 展示五步生命周期）、`/configs`「回收站」原为三元切换致整页主体（列表 + 详情）被 `TrashView` 替换（改为右侧滑出 Sheet，列表不再消失）、`/alert-events`「按筛选批量」与「批量标记已处理」原在工具条内联展开备注输入把列表下推（均改为模态 Dialog 填单）。
- **审批页命名空间筛选接真实列表**：`/approvals` 的命名空间筛选原为硬编码字面量「namespace 1 / namespace 2」（用户可见且无 mock 标识）。现改取真实全量命名空间（该页为全局审批，不继承页眉 env 作用域），保留 `all` / `global` 两个语义哨兵项，其余渲染 `displayName`/`name` + `#id`。同批把面包屑当前页那一档提升为 `<h1>`——E5 删掉内容区大标题后全站零 `<h1>`，丢失「跳转到页面标题」地标且层级倒挂；该 `<h1>` 位于页眉、在 `<main>` 之外，不破坏「内容区无大标题」的验收。
- **MCP 部署文档链接指向仓库默认分支**：`/mcp-clients` 配置卡中的文档链接此前写作 `blob/main`，而本仓库默认分支为 `master`（无 `main` 分支），点击必然 404。现改为 `master`，可正常跳转至 `docs/OPERATIONS.md` §9。
- **运维总览连接流「明细」不可点（D2）**：`/dashboard` 玩家流 / 连接流卡的「明细」此前是无链接的纯文本标签（该文件 0 处 `react-router-dom`，其余四张卡各 1 处），点击无任何跳转，「有数据应出明细」在结构上不可能发生。现改为链接指向 `/connections?window=1h`；配套让 `/connections` 支持 `?serverId=` / `?window=` 深链（与 audits / commands 的 URL 初始化口径一致），非法 `window` 回落 1h，使下钻后观测窗与卡片一致、不漂移。
- 提审与执行路径的服务端装配错误不再报成调用方错误：十余个提审入口（资产预览、日志/浏览、消息正文、拓印、反向抓取、配置与文件覆盖集、交付编排）此前把「服务未装配」「密钥不可用」这类服务端故障与「缺参数」混用同一个 400 或 403，会把排查方向引偏。现装配缺失统一回 500 `INTERNAL`，参数问题保留 400，交付编排的非法状态改回 409 `illegal_state`；文件覆盖集执行适配器不再把「执行许可不符」（安全事件）掩盖成「审批目标已变化」。
- 敏感内容授权消费的失败原因不再误导：资产双侧读取消费端点此前在授权不存在、参数缺失、正文尚未回传时一律返回泛化 403「只读密钥无权执行写操作」，调用方会去查权限，而真实原因可能是 `grantId` 拼错或顺序不对。现分别返回 410 `sensitive_access_not_found`、400 `INVALID_PARAM`、409 `sensitive_access_not_consumed`，服务端装配缺失改报 500 `INTERNAL`。共享授权服务层同时把「审批后目标 / 哈希漂移」区分为 409 `sensitive_access_target_drift`，该系列其余消费入口在授权判定这一层一并受益；但各入口自身的前置校验（缺 `commandId`、命令未就绪或类型不符、配置项非敏感、单文件预览正文尚未回传、授权组不完整等）本轮未迁移，仍返回泛化 403——「配对不完整」（授权组不足两条或同侧重复）由授权仓库层失败关闭，本轮未作区分。
- 提审入口的失败原因不再误导（同一类缺陷的其余实例）：`beacon.agent.server.resync` 缺 namespace/serverId、设置提审 key 不存在或选错入口、OAuth token 端点缺参数或 scope 越权，此前均报泛化 403「只读密钥无权执行写操作」，会把调用方引向排查权限。现分别返回可区分的 400（`INVALID_PARAM` / `SETTING_KEY_NOT_ALLOWED` / `SETTING_KEY_NOT_DANGEROUS` / OAuth 规范错误码），服务端装配缺失改报 500 `INTERNAL`，与各自的真实处置方向一致。
- MCP 客户端申请的失败原因不再误导：此前「缺 `Idempotency-Key`」「缺审批原因」「机器主体提审」三类失败统一返回 `403 FORBIDDEN`（文案「只读密钥无权执行写操作」），会把调用方引向排查权限。现分别返回 `400 idempotency_key_required`、`400 reason_required`、`403 human_only_operation`，各自指向正确的处置方向。
- 拓扑页健康数据加载失败：`/topology` 此前把「全部命名空间」以显式 `namespaceId=0` 传给 `/admin/v2/health`，触发 400 `invalid_observation_scope`，导致拓扑图节点着色与代理在线数取不到数据。现按观测范围契约以「省略参数」表达全量。
- 运维总览底部告警卡内容被裁切：告警卡的长文本（如并发身份冲突摘要）会把内部网格撑宽，超出部分被内容区的横向裁剪静默截掉。现补齐收缩约束链，溢出归零。
- 拓扑图画布撑破布局导致整页缩放：画布舞台层用固定像素宽度且未脱离文档流，会把内容区推到超出视口，触发内容区宽度自适应把**整页**等比缩小（标题、按钮、文字、图标一并变小）。现改为绝对定位，画布按自身尺寸缩放平移查看，不再影响页面布局。

## 1.1.0（2026-08-12）

### 新增
- 更新 README 与使用 Wiki：明确公开 GA 和待公开发布基线的边界，并补齐统一审批、资源生命周期、敏感正文授权与 MCP 自动化的运维入口。
- 稳定业务标识与可变显示名称（FR-205）：六类资源返回 id/code/displayName；code 创建后不可变，displayName 可 PATCH；旧 name 等价于 code，不一致返回 AMBIGUOUS_IDENTIFIER；server displayName 为空时自动回填 serverId。
- 人类与机器主体及语义能力授权（FR-206）：统一 Principal 映射，旧 full/readonly 兼容；operation descriptor 启动校验 fail-closed；机器主体永远不能审批。
- 危险操作统一审批核心（FR-207）：不可修改冻结申请 + 统一状态机；只有 human 能批准/拒绝；24h 只约束 pending；CAS pending+version → executing；Idempotency-Key 重放保护；worker 内存信号 + DB 轮询兜底；ExecutionPermit 不可伪造。
- 身份、凭据、信任与拓扑危险操作适配（FR-208）：身份确认、解绑、启用、恢复重新申请资格、信任授予及 V2 拓扑迁移均通过统一审批执行；撤销、禁用和启用排空继续作为强审计止损动作；凭据一次性兑换。
- Agent 命令与敏感内容访问审批（FR-209）：Agent 命令、实时日志/文件/反向抓取、敏感配置/文件/payload 均通过统一审批；ExecutionPermit 或 SensitiveAccessGrant 一次性消费；未登记时 fail-closed；不保存敏感正文。
- 控制面升级、回滚与系统设置审批（FR-210）：升级冻结确定 GA 资产和 SHA-256，回滚使用与 `.old` 同生命周期的备份 manifest，设置按元数据和版本 CAS 执行；系统执行记录与 receipt 持久化，并在重启后对账。
- 配置、文件、覆盖集与交付审批适配（FR-211）：发布、回滚与软删公开入口失败关闭；文件正文和覆盖集参数只存加密待执行记录，批准 worker 与领域写入、审计及 execution receipt 同事务执行；ChangeOrder submit 冻结变更单并一次创建审批，批准后直接启动灰度。
- 审批中心（FR-212）：全局审批列表 + 徽标不随页眉变；服务端筛选 + 分页稳定；详情比较快照 + timeline；human 批准并执行；机器主体隐藏批准和拒绝动作。
- 权威观测范围契约（FR-213）：env 映射多 namespace 只包含该集合；失效 fail-closed 不回退全量；旧 namespaceId 保持单 namespace 语义；热库/归档库/跨日表同一范围。
- 前端观测范围接入（FR-214）：切 env 级联重置 namespace；失效 scope 停止查询；所有观测页发送 FR-213 参数；scope 不改变 mutation 目标。
- 服务器归档与恢复（FR-215）：`server.archive` / `server.restore` 由统一审批 worker 在领域事务内执行并写执行回执；归档保留身份绑定和拓扑事实，默认列表、目录与命令候选排除归档 server。
- namespace 归档与恢复（FR-216）：namespace 归档后对整棵子树产生有效停用而不改写子资源自身状态，恢复后按原状态重现；两步均审批并留档。
- 服务器永久删除与墓碑（FR-217）：归档服务器经批准后执行逻辑永久删除，保留不可复用 serverId、审计与历史关联墓碑，不提供冷却期或复活。
- namespace 永久删除与子树墓碑（FR-218）：归档 namespace 无额外冷却期，经批准后在单次原子操作中墓碑化权威子树；预览完整影响范围，所有业务标识永久不可复用。
- 内置 `/admin/v2/mcp` 与 OAuth Client Credentials（FR-219）：Beacon 进程内提供远程 Streamable HTTP MCP，公网仅经 TLS 反代访问；独立 OAuth 客户端短令牌、受众绑定、撤销/轮换可用；MCP bearer 无法调用普通管理 REST。
- MCP 显式领域工具与审批交接（FR-220）：MCP 仅暴露显式领域工具；低风险按能力直执，高风险只创建审批请求并返回 ID；机器可查询/撤回自己的请求但无任何审批工具；observer 只读，automation 低风险直执。
- API 密钥创建/轮换纳入统一审批执行：批准 worker 在领域事务内生成密钥、写执行回执并保存独立密钥加密的一次性领取密文；仅原申请 human 可通过审批端点领取一次明文，审批、审计与日志不保存明文或哈希。
- MCP 只读工具：新增元数据、拓扑、指标、历史与审计的显式脱敏只读工具，observer 与 automation 均可使用。
- 全局 LobbyCluster 管理闭环（FR-199～204）：namespace 唯一大厅集群与成员互斥归属、BC 全 namespace 目录和首次大厅落脚、立即目录重同步、BC 本地查询命令、Agent 极简身份接入，以及 BC 多 listener 地址探测与逐项覆盖。真实环境已验证双入口首连、目录命令、故障切换与覆盖恢复；真实 RC tag / Release 仍待发布流程创建。
- 补齐 UI 控件博物馆开发文档 `docs/UI-WIKI.md`：启动命令、覆盖率门禁、新增控件流程，以及与管理台演示模式的边界说明。
- README 增加管理台演示截图（运维总览 / 服务器 / 拓扑）与 UI 控件博物馆截图；截图取自 mock `normal` 场景数据加载完成后的页面。
- 规划 0.31.x 对齐中间版管理台壳层重做（FR-186～FR-189）：侧栏图标轨折叠动画、双段页眉与身份收敛、全局运维指标真数据、小屏抽屉；规格见 `docs/specs/admin-shell-redesign-0.31.md`。
- 页眉全局搜索命令面板 MVP（FR-193）：Ctrl/Cmd+K 与页眉入口唤起；导航分组可键盘选择并跳转；可选服务器关键词 / 审计动作深链；规格见 `docs/specs/header-command-palette-mvp.md`。
- 页眉语言切换骨架（FR-194）：中/英 + localStorage 持久；en 仅壳层文案，缺键 fallback 到 zh-CN。
- 页眉通知入口（FR-195）：未处理告警角标 + 只读下拉摘要，跳转 `/alert-events`。
- 页眉刷新当前页（FR-196）：按路由 queryKey 前缀 invalidate，不整页 reload。
- 新增适用于全部 SemVer 版本的不可变 RC / GA 发布入口：RC 使用 `vX.Y.Z-rc.N` 固定真实 tag、peeled commit 与一次构建出的产品资产；GA 使用 `vX.Y.Z`，只从最终 RC 原样复制资产，不重新编译、打包、重建或重签。
- 新增通用发布校验：`release-check` 只做版本、tag 格式与 GA workflow 静态审计，不要求真实 tag；`release-verify-rc` / `release-verify-ga` 必须从真实 tag 解析 peeled commit 并核对调用方给定身份，不能用手工 SHA 绕过。
- GA 校验新增 RC 基准资产目录：RC 与 GA 目录各自先校验完整资产集合和 `SHA256SUMS.txt`，再逐项比较文件名、字节大小与 SHA-256，并把校验和文件本身纳入 RC/GA 字节一致性检查。

### 变更
- RC/GA 发布流程新增 SDK Maven 双坐标：RC 发布 `beacon-agent-api` 与 `beacon-agent-kit` 的 `X.Y.Z-rc.N`，GA 在 GitHub 产品资产原样晋级成功后发布不同的 `X.Y.Z` 正式坐标；仅此 Maven 制品允许在 GA 重新生成，GitHub 产品资产继续逐项原样校验（[ADR-0082](docs/adr/0082-rc-ga-sdk-maven-publication.md)）。
- 交付变更单旧审批入口改为创建统一审批申请；批准 worker 在同一事务内持久启动变更单并写入执行回执，避免 API Key 或机器主体直批旁路。
- 交付公开启动入口已移除；变更单只会由已批准的统一审批 worker 在领域事务内启动并写入执行回执。
- 交付灰度继续操作改为冻结暂停状态与继续参数的统一审批申请；公开 service 入口失败关闭，批准 worker 同事务恢复并写入执行回执。
- 交付整单回滚改为统一审批申请；回滚的配置版本记账、目标初始化、领域审计和审批回执共用一个数据库事务。
- 交付批次推进门改为统一审批申请；待确认批和目标状态哈希冻结后，批准 worker 才可放行下一批或完成末批。
- 开发构建与发布准备流程标准化（FR-182）：移除移动 `dev` tag、开发 GitHub Release 与 `<基线>-dev.<提交距离>.g<sha>` 开发发布版本，临时开发产物改由 GitHub Actions Artifact 承载。
- pull request 只运行 Go、Web、Agent 与真实集成质量门，不执行产品打包，也不上传产品 Artifact。
- `master` 仅在全部质量任务成功后按 `linux-amd64`、`linux-arm64`、`windows-amd64`、`darwin-arm64` 四个平台打包；Artifact 按 source commit 与平台命名、保留 7 天，且只有最终状态成功的 run 可供开发验证。
- RC workflow 在写候选 tag 前强制运行发布契约测试、GA workflow 禁构建/打包/重签静态审计和既有质量门；GA workflow 解析最终 RC commit 后切换到该提交执行校验，并在创建前和公开回拉后都与同一 RC 资产目录比较。
- 本轮发布流程调整不改变 REST API、`agent-api`、Agent 协议、序列化格式或 GA-only 在线更新语义；历史 `prerelease` 更新设置继续归一为 `stable`，RC 与 Actions Artifact 仍需显式安装。
- 升级兼容继续采用 forward-only expand / 可重入回填；升级前须备份 MySQL 与 Agent 本地状态，若目标版本无法读取当前 schema 或本地状态，应停写并从同一协调备份恢复，而不是执行未经验证的 down migration。
- Agent 真机 E2E 编排从 jpenilla run-task 迁移到 Maven 正式版 `mc-testkit 0.5.0`：统一 `servePaper` / `serveDirectory` / `serveProxy`，代理改用原生 BungeeCord 与固定 `backend` 路由；动态 access token 在 harness 内先持久化不可逆 SHA-256 + 字节长度指纹，再注册 Actions 掩码，归档前按指纹扫描且不写明文 token 文件。
- `docs/specs/ui-component-museum.md` 状态对齐为已交付，并补齐文档同步任务勾选。

### 修复
- 旧 V1/V2 namespace DELETE 已迁移为 `410 namespace_delete_migrated`，不再触发硬删、副作用或隐式审批；readonly API key 仍由写守卫优先拒绝为 403。
- 页眉 env scope 的临时前端过滤改为 fail-closed：失效 env 与空映射不再回退全量，多 namespace 改为逐个受限请求，等待 FR-213/214 服务端权威观测范围归真。
- 对齐 ADR-0063：Bukkit/Bungee v2 壳层不再装配 Legacy Redis 消息引导，HTTP relay 成为业务插件消息门面的唯一写入者，避免 Legacy 停止复位仍在运行的 HTTP 门面。
- Redis 下发连接配置改为严格 fail-closed 解析：拒绝错误类型、非精确整数与越界值，连接表示固定脱敏 password，避免错误降级为无密码连接或日志泄露。
- 空全局 Agent token 不再匿名放行；无有效全局 token 时必须通过 v2 身份鉴权。
- 管理口令在认证器构造时转为 bcrypt 哈希，进程内不再保存明文口令。
- 修正全局 CSS 对完整背景 token 的错误包裹及带空格字体族的无效写法。
- HTTP 消息运行时 fail-closed：send/poll/ack 与出站信封解析异常会清零可用性、停用当前轮询代；`stop()` 后在途回包不再投递/ack；`poll.start()` 失败回滚 bus/holder 并可重启。
- Bukkit 壳层移除遗留 Jedis/commons-pool/Gson 运行时下载依赖，避免 v2 仍拉取 Redis 客户端。
- 贯通 FR-178 环境过滤器到运维主路径：选「全部环境」默认可见全量；选具体 env 收窄仪表盘/服务器/区服/拓扑/告警/命令/审计/服务分析/变更单等有 ns 维度的列表；mock 对 `namespaceId=0` 与真后端「全量」语义对齐。
- 解绑身份时同步清空服务器区服归属，并支持 `target:null` 解除分配；资产列表身份优选 active/disabled/conflict，避免解绑命中历史 unbound 行。
- 扩充审计动作中文映射与筛选候选；命令 `resultDetail` 支持 JSON 键值可视化。
- 拓扑侧栏展示真实 serverId 列表；区服/拓扑在全部环境下默认「全部命名空间」，有服小区默认展开。
- 开源协议页版权声明统一为 `wcpe`，清单收紧为运行时依赖。
- 修复 Gradle serve 子进程早退仍等待业务超时的问题：harness 统一持有 Wait/Stop 生命周期，提前报告任务退出结果与 stdout/stderr 证据路径。
- 修复 directory fail-static 将请求失败误当权威空目录的问题；仅控制面成功返回的空集合才清空动态目录，失败时保留既有目录。
- 修复 override 第二轮复用旧 identity 的验收漂移；每轮独立 Paper 生命周期均重新等待 pending、解绑旧占用并审批本轮 identity。
- 修复 Linux 远端 E2E 无法执行 Gradle Wrapper 的文件权限，并在导出随机测试口令与签名密钥前注册日志遮蔽，避免临时凭证出现在 Actions 日志中。
- 修复结构化消息 payload 被错误限制为字符串的问题：send / poll 现按任意 JSON 值契约往返，`lodestone:roster` 等带冒号 `msgType` 始终合法，原错误来自 payload 类型契约。
- 修复配置发布与旧操作撤回在真实 MySQL 并发时，撤回先占用下一版本号会让新发布错误返回 `CONFIG_CONFLICT`；现在仅对并发回滚造成的版本竞争重读后重试，普通并发发布仍保持冲突语义。
- 修复配置时间线 MySQL 集成测试对 RFC3339 时间字符串直接做字典序比较导致的偶发误判；改为解析真实时间后校验倒序，并覆盖同秒不同小数精度碰撞。

### 已知问题
- v1.1.0 发布提交与本地质量门已完成；公开前仍须在同一提交创建 RC/GA 标签、执行跨平台 RC 构建并将 RC 资产原样复制为 GA。
- `release-check` 只证明格式和 GA workflow 静态约束，不能替代针对真实 tag 与下载资产目录执行 `release-verify-rc` / `release-verify-ga`。

## 0.30.0（2026-07-17）

### 新增
- 补齐 FR-171 `hot_reload` 免重启配置热更：交付清单区分普通文件与 V2 配置冻结工件，Agent 在生效与回滚阶段仅对配置工件触发既有配置变更回调并据结果回执；管理台开放热更生效选项，并对含 `.jar` 的组合显式提示 JAR 仅落盘、仍应使用重启生效。
- 新增真实 Paper 端到端验收：隔离 SQLite 控制面、BeaconAgent 与 BeaconE2E 业务插件经生产变更单链路验证配置热更正向生效、整单回滚、业务回调失败回执，以及失败后 Paper 与 Agent 持续在线。

> 验证（v0.30.0 整体）：server `go test ./...` 全绿、`golangci-lint run ./...` 0 issues、gofmt/goimports 通过；agent `gradlew.bat ktlintCheck detekt test build --no-daemon` 成功；前端 `check:ui-wiki` / `typecheck` / `lint` / `test` / `build` 全绿（devmock 81 + web 248 vitest）；FR-171 真机 `TestDeliveryHotReloadE2E` 复核通过（169.31 秒），覆盖 activated、rolled_back、failed 与失败后存活三重证据；`make package` 以 0.30.0 完成控制面与 Bukkit / Bungee Agent 正式制品构建。

## 0.29.3（2026-07-17）

### 修复
- 稳定拓扑失败率标签回归：改用常规场景并注入单条 100% 失败率的可解析异常边，避免超大量场景在完整 Vitest 套件中触发默认超时，同时保留 SVG 标签的精确断言。
- 修复 Windows Git Bash 下 `make agent` / `make package` 无法进入 agent 目录及调用 Gradle wrapper 的问题：统一使用 `apps/agent` 与 `./gradlew.bat`，Linux / macOS 分支保持不变。

### 安全
- 将正式 pnpm 工作区的 Vitest 从 3.2.4 升级到 3.2.6，并同步根锁文件；`pnpm audit --audit-level high` 无已知漏洞。

> 验证（v0.29.3 整体）：前端 `check:ui-wiki` / `typecheck` / `lint` / `test` / `build` 全绿（devmock 81 + web 246 vitest，拓扑目标用例 5 次复核通过）；server `go test ./...` + `golangci-lint run ./...` 通过；agent `gradlew.bat ktlintCheck detekt test build` 与 `make agent` 通过；`make package` 完成前端、server 与 agent 打包；`pnpm audit --audit-level high` 无已知漏洞。

## 0.29.2（2026-07-17）

### 新增
- 生效编排 restart 生效（FR-171 部分交付 restart-only，规格 [v2-delivery-orchestration.md](docs/specs/v2-delivery-orchestration.md) §4.6.1，[ADR-0070](docs/adr/0070-agent-graceful-shutdown-primitive.md)）：交付向导批次生效方式选择器（仅推送 push_only / 重启 restart）；restart 经 agent 优雅关服平台原语 `gracefulShutdown`（Bukkit 反射 save-all + 关服 / Bungee ProxyServer.stop）+ 宿主自启拉起，控制面观测 identity 心跳回归判 activated（注册 / 健康真源 = Go 进程内存，agent 回执「已开始关服」不直接判生效）；关服后 `activate_timeout_sec` 内未回归判生效失败并计入熔断；观察窗采健康分 / TPS / 告警。
- 配置灰度 restart-only 生效与正式切版（FR-171 配置维度，[ADR-0071](docs/adr/0071-config-gray-effectuation-model.md) Model A）：解禁含配置项变更单启动；控制面按每个目标渲染配置明文（`EffectivePlaintext` 把灰度作用域 pin 到 to_version、稳定键序冻结渲染）写内容寻址 blob + 持久化冻结渲染工件表，config 项归一为清单文件项经数据面下发落盘、restart 读盘生效；末批推进门确认时正式切版（清 pin + 记该作用域已交付版本，config-center head 自然对齐 to、零配置域调用）；`(config_file, scope)` 冲突守卫防两单并发灰度同作用域经 head 互泄；from 锚点三分支（上一交付版本 / based_on / 链首空）。**配置域代码零改动**，仅调用 `EffectivePlaintext` / `RollbackVersion` / `RemoveScopeContribution` 现有原语。
- 整单回滚（FR-167，规格 §4.7.2）：`POST .../rollback` + `.../rollback/finish` 端点 + 推进器 `rolling_back` 一次性全量回滚分支；agent `DeliveryBackupManager.restore` 按备份 manifest 反转还原磁盘（update / delete 从备份复原、add 删除新增文件）；config 项经配置中心 `RollbackVersion(from)` / `RemoveScopeContribution` 使 head 记账回退、与 agent 磁盘还原对齐（幂等吞 `CONFIG_NO_CHANGE` 与「无可撤销贡献」）；restart 生效方式还原后优雅关服、控制面心跳回归判 `rolled_back`（回滚重启锚点以 `rollback_at` 为基准重置）；备份缺失目标预检直接 failed；重复调用仅重置失败目标重试；回滚全动作（`delivery.order.rollback` / `rollback_finish` + `config.version.rollback`）入审计。
- 统一权限与审计（FR-168，规格 §4.8）：删除 draft 单补高风险原因入审计（spec §4.8.1「权限 + 原因 + 二次确认」，路由显式挂 `requireFullRole`，前端删除对话框要求填原因、向导自动丢弃草稿传系统原因）。交付高风险端点（审批 / 驳回 / 启动 / 推进门 / 暂停继续 / 紧急终止 / 整单回滚 / 删除 draft）统一 full 角色 + 二次确认 + 原因；`delivery.order.*` 全 15 动作审计 detail 含 `orderId`，`/audits` 按单号贯通变更单从创建到回滚完整链路。

### 修复
- restart 生效冷启动健康被误判熔断（真机逮，push_only / 单测测不出）：restart 必然重启目标，冷启动期健康评分未从关服断供（lost，score=0 / unhealthy）或样本不足的低分恢复，观察窗立即评估把这段重启固有的短暂不健康误判「生效导致健康恶化」触发熔断，致目标已成功生效（心跳回归 / 文件落盘 / 备份就绪）后仍被暂停；修复 = restart 目标 activated 后给 90s 重启预热宽限、宽限内排除该目标出健康恶化评估（`casTarget` 同步内存 `activated_at`），预热后仍 unhealthy 正常熔断。
- 配置渲染 blob 下载授权恒 403（真机逮，授权路径零测试覆盖）：下载授权仅按 `kind='file_diff'` 项的 sha256 反查单，config 渲染项 sha256 为 NULL 匹配不到任何单致目标拉取 config blob 恒 403、agent 报「流式下载 / 校验失败」熔断；修复 = 新增配置灰度冻结渲染工件表持久化 `{order, server, path, sha}`，清单 / 下载授权 / 清理护栏三处读工件不重渲染（`ExistsAuthorizedSHA` 严格到「该单该目标该 blob」放行），一并消除 manifest 重渲染的 head 漂移竞态 + config blob 漏清理保护。

> 验证（v0.29.2 整体）：server `go test ./...` 无 FAIL（含回滚 5 单测 + config-gray 授权真链路 + delete reason 审计 + restart 预热）+ `make lint`（golangci 0 issues）；agent `gradle ktlintCheck detekt build`（restore / runRollback 单测）；前端 `build` + 34 files / 246 vitest。真机验收（prod2，lobby-1 → lobby-2）：restart 生效（优雅关服 → 宿主自启 → 心跳回归 activated + 超时熔断 + 冷启动预热保护）、config-gray restart（渲染落盘 v2 + 覆盖备份 → restart → completed → 末批切版 → 下一单 from 前移）、整单回滚（order 7 rolled_back：config head 回退 + 磁盘还原 + restart 再生效 + 审计三条链贯通 + 终态双拒）、delete reason 真机入审计。
>
> 后续待做：`hot_reload` 免重启配置热更生效（FR-171 剩余）——需打通 V2 配置渲染（层版本链 `EffectivePlaintext`）→ agent 配置应用（`EffectiveService` / `ConfigApplier` onChange）两套独立系统；用户拍板 restart-only MVP 先行绕开此鸿沟，agent 侧对 hot_reload 诚实回执 failed、前端选择器暂不开放。

## 0.29.1（2026-07-16）

### 新增
- 交付数据面（FR-165，P9 数据承载层，规格 [v2-delivery-orchestration.md](docs/specs/v2-delivery-orchestration.md) §4.5/§5.2/§5.3，[ADR-0069](docs/adr/0069-delivery-data-plane-blob-relay-and-agent-stream-transport.md)）：控制面全局 sha256 内容寻址 blob 中转存储（TeeReader 边收边算哈希 + 临时文件 + 原子入位、同 sha 全局去重秒传、上传 / 下载并发限流与容量预检）；流式数据面 `/beacon/v2/stream/delivery/blobs/{sha256}`（HEAD 就绪查询 / PUT 流式上传内容哈希不符 422 丢弃 / GET 流式下载 Range 断点续传），挂 agent 双 header 鉴权 + blob 归属校验（模板源仅上传本单待传 sha、目标仅下载本单清单 sha）；agent 面 `/beacon/v2/agent/delivery`（upload-manifest / manifest 拉取 + result 阶段回执）；后台清理器周期删「终态超保留期且不被非终态单引用」的 blob 与上传残留（入系统审计）；5 项数据面运维热改项（blob 保留期 / 容量 / 上传下载并发 / 清理间隔）。agent 侧新增 core 流式端口 `BlobStreamTransport`（OkHttp 实现落适配器，守 ADR-0005 core 零 HTTP 库）+ 上传器（HEAD 去重 + PUT 重试）+ 下载器（Range 续传 + sha256 校验 + 重试，先全下临时目录校验齐全再应用）+ 备份管理器（覆盖前逐文件备份 + manifest.json，落 `dataFolder()/delivery-backups/<orderId>/`，保留每服 5 单 / 30 天）+ 覆盖器（本地 sha256 相同跳过 + 路径守卫 + 原子入位）。
- 灰度编排引擎（FR-166，规格 §4.1/§4.3/§4.4/§4.6.3/§5.1）：编排推进器 goroutine 单一驱动源（启动 `drainActive` 恢复活动单 + ticker + 回执 wakeCh 即时唤醒，控制面重启按库内状态续推 fail-static）；`POST .../start`（approved→rolling，冲突守卫、selector 固化落 `change_target`、批次规划 percent / count 稳定切批、payload 准备下发 `delivery_upload`）；三层状态机 CAS 推进（目标 pending→pushing→pushed→activating→activated，push_only 立即生效；批 running→observing→awaiting_confirm；命令超时 / 离线 / 回执 failed 判 failed）；自动熔断（失败率 + 观察窗健康恶化占比任一超阈→批 failed + 单 paused + 未下发 skipped + 系统审计）；控制操作 `/pause`（不打断在途）`/resume`（retry_failed / skip_failed）`/cancel`（未开始置 skipped）`/batches/{n}/confirm`（推进门放行、末批即完成）；`GET .../events` 真 SSE（Accept 内容协商，逐目标事件走流、JSON 轮询回退）+ `/observe` 观察窗内存缓冲接真（5s 桶健康分 / TPS / 告警）。`/changes` 执行视图（灰度批次 / 观察窗 / 进度时间线）从演示 mock 接真。

### 修复
- 交付向导生效方式默认改「仅推送」（push_only）：原对文件单硬编码 `restart` / 配置单 `hot_reload`，但 agent 侧 restart / hot_reload 生效动作尚未实现，启动会判失败；改为固定 push_only（推送到位、随子服下次自然重启生效），与已实现的生效方式一致。

> 验证（v0.29.1 整体）：server `go build`/`vet`/`make lint`/`go test`（27 包无 FAIL，含数据面 blob 去重 / 哈希守卫 / 容量 / 清理器单测 + 编排引擎 12 组单测：批次切分 / push_only 全生命周期 / 熔断 + retry / 暂停保在途 / 终止 skipped / 含配置拒 / 冲突守卫 / payload 准备 / 重启恢复）；前端 `build`/`lint`/`test`（246 vitest）；agent `gradlew ktlintCheck detekt build`（流式传输 / 下载续传 / 备份保留 / 覆盖跳过 / push 编排单测）。真机端到端验收（prod2，lobby-1 模板源 → 新部署 lobby-2 目标，push_only）：组单→差异→审批→启动→payload 上传→流式推送→覆盖前备份→文件覆盖→push_only 立即生效→观察窗→推进门确认→单 completed；文件真从 lobby-1 经 blob 中转流式传到 lobby-2（含敏感名 + 二进制），备份 manifest 完好，审计按 orderId 完整贯通（create→diffScan→submit→approve→start→batch_confirm）。
>
> 后续里程碑待做：restart / hot_reload 生效动作（agent 侧优雅关服 / 配置热更 + 控制面心跳回归判定，[ADR-0070](docs/adr/0070-agent-graceful-shutdown-primitive.md)）、配置灰度 pin 冻结渲染与末批正式切版（[ADR-0071](docs/adr/0071-config-gray-effectuation-model.md)，当前含配置项变更单启动被拒）、整单回滚（文件备份还原 + 配置版本回退 + 重新生效，FR-167，回滚 UI 已就位、端点待实现）、交付能力统一权限风险分级与贯通审计（FR-168）。

## 0.29.0（2026-07-15）

### 新增
- 交付编排 V2 变更单模型：组单 / 影响预览 / 审批链后端接真（FR-162，P9 首个增量，规格 [v2-delivery-orchestration.md](docs/specs/v2-delivery-orchestration.md) §3/§4.1-4.3/§5.1）。交付域五表落地（`change_order` / `change_order_item` / `change_batch` / `change_target` / `delivery_blob`，枚举 VARCHAR + JSON 落 TEXT 可移植）；`/admin/v2/change-orders` 15 端点接真：draft 增删改查（`scan_dir` 扫描目录范围随单持久化）、**同步差异扫描**（读文件资产最新快照按目标集并集语义算差异，update 胜 add、scanDir 前缀过滤、≤100 服分块查询；selector 未设时对照集回退 namespace 内全部合格目标，适配向导「先扫差异、后定范围」步序）、selector 解析（全量 / 大区 / 小区 / 单服并集减 excludes、合格性过滤、模板源自动排除、**跨 namespace 引用拒绝**）、影响预览（批次划分 / 去重传输量汇总 + 逐目标在线 / 健康 / 新增更新删除跳过计数 / 配置作用域命中 from→to）、提交 / 撤回 / 审批 / 驳回（CAS 状态迁移、**approved 后任何编辑自动作废审批回 draft**、审批职责分离默认开且审批人≠创建人、驳回原因必填）、变更项文件内容预览接真（复用文件资产安全通道：敏感路径 403+原因放行入审计、agent 离线 504、二进制仅元数据、双侧真实内容 + 实际对比目标回填）。配置变更项 from 锚点按 ADR-0071 三分支（上一交付版本 → based_on 兜底 → 链首空）。全生命周期写动作事务内自记审计（detail 恒含 orderId，`/audits` 按单号可追溯完整链路）。新增运维热改项 `delivery.approver-separation-enabled`（单管理员部署可关闭，关闭动作入审计）。
- 交付编排三项架构决策（ADR-0069/0070/0071）：交付数据面（控制面 sha256 内容寻址 blob 中转 + agent `BlobStreamTransport` 流式端口，扩展 ADR-0005，随 M2 实现）、agent 优雅关服平台原语（restart 生效靠宿主自启拉起，重申 ADR-0011 禁进程管理，随 M4 实现）、变更单配置灰度生效语义模型（模型 A：配置中心 head=最新定稿非生效、灰度 pin 落后者到 from、末批清 pin 即切版、配置域代码零改动）。
- `/changes` 变更单页从演示 mock 接真（前端接缝）：引导创建向导「扫描目录范围」输入（默认 `plugins/`，改范围作废已扫差异）、文件预览三形态（文本双侧 diff + 对比目标标签 / 二进制仅元数据 / 敏感 403 内联填原因重取）、影响预览逐目标「配置命中」列、`/changes?order=<id>` 深链自动选中打开详情（交付历史「在变更单中打开」跳转生效）；`/audits` 页补 action→中文映射机制与 16 个交付审计动作文案（未映射动作回退原文）。契约定稿：`FileDiffResponse` 增 `binary` / `serverId` 字段并转正原「仅 mock」端点，影响预览逐目标增 `configScopes`。

### 修复
- 修复资产搜索 `GET /admin/v2/assets` 带 `pathPrefix` / `name` 过滤在 MySQL 8 报 SQL 1064、接口 500 的问题：原 LIKE 转义用 `ESCAPE '\'`（MySQL 字符串字面量消费反斜杠成语法错误，sqlite 单测无感），改用与交付域一致的 `#` 转义符（三方言行为一致），并新增真 MySQL 集成回归覆盖前缀 / 子串过滤与 `_` 通配符字面匹配。

> 验证（v0.29.0 整体）：后端 `go test ./...` 全绿（含交付域 19 单测：状态机穷举 / selector / 并集差异 / from 锚点 / 契约形状）+ 真 MySQL 集成实跑（组单→差异→提审→审批全链 + file-diff 契约）+ `make lint` 0 issue；前端 `build` / `lint` / `test` 全绿（devmock 81 + web 246 vitest）；agent 本版零改动（jar 与 0.28.0 相同）。真机验收（prod2，lobby-1 模板源 + 新部署 lobby-2 目标）：向导五步组单、真资产快照差异扫描（新增 3 / 修改 1、同哈希 567 文件正确跳过）、文件预览三形态、影响预览真健康数据、审批分离拒自批→设置热关→审批通过、删除草稿高风险确认、`?order=` 深链、审计链按 orderId 完整追溯，全项通过（记录 `.tmp/acceptance-p9-m1-2026-07-15.md`）。真机验收期间发现并修复「diff-scan 未设 selector 恒 0 项」缺陷（对照集回退，随本版）。执行 / 灰度批次 / 生效 / 回滚（FR-165/166/167/168/171）随 P9 后续增量交付。

## 0.28.0（2026-07-15）

### 新增
- 文件资产 V2 索引后端（FR-163，规格 [v2-file-assets.md](docs/specs/v2-file-assets.md)，上报协议见新增 ADR《文件资产清单上报协议》）：agent 周期扫描本机 `plugins/` 与根配置白名单，把每文件「路径 / sha256 / 大小 / mtime」清单**只读**上报控制面（对目标文件系统零写入）。上报走**增量 diff + 摘要校准 + 全量分片兜底**协议：清单摘要两侧同源，增量携 `baseDigest` 单事务应用、基线失配返回 409 `asset_manifest_out_of_sync` 令 agent 退全量自愈；全量 >2000 文件分片、5 分钟内按 `uploadId`/`seq`/`eof` 收齐后单事务原子整体替换该服全部行（替换期查询不见半截清单）。控制面新增端点：`POST /beacon/v2/agent/assets/manifest`（agent 面清单上报，挂 token↔namespace + identity 鉴权，未确认 403）、`GET /admin/v2/assets`（按服务器 / 路径前缀 / 扩展名 / 哈希组合搜索分页，`namespaceId` 必填、裸文件名查询拒绝、`pageSize≤200`）、`GET /admin/v2/assets/scan-status`（每服扫描概要）、`GET /admin/v2/assets/compare`（跨服同路径哈希分组比对 + 缺失服列表，多数派在前）、`POST /admin/v2/assets/rescan`（批量下发 `asset-rescan` 命令走既有长轮询命令通道，在线服建命令、离线服标记不阻断整批，`force` 忽略 agent mtime 缓存全重哈希）。重扫记 `asset.rescan` 专项审计（detail 仅目标 serverId 列表 + force，无文件内容）。`/assets` 页面（清单 / 概要 / 比对 / 重扫）从演示 mock 接入真实后端。
- 文件资产内容预览与安全边界（FR-164，P8，规格 [v2-file-assets.md](docs/specs/v2-file-assets.md) §4.5/§4.6/§4.7）：`/assets` 页文本文件可实时预览与两侧 diff、二进制只展示元数据、命中敏感路径默认禁止查看。**控制面不存文件内容**——预览经 `asset-read` 命令下发 + agent 读盘回传 + 控制面内存中继同步透传（10s 等待上限），内容瞬态不落库、不进审计 detail、不缓存；响应 sha256/size 取清单（`file_asset`）权威值（二进制全文哈希，agent 侧只读前缀无法算全文哈希）。敏感路径规则持久化为运维设置项 `assets.sensitive-path-patterns`（glob 清单，控制面匹配、agent 不感知敏感语义），默认清单覆盖 `**/*secret*` / `**/*password*` / `**/*.pem` / `**/.env` / `plugins/Beacon/**` 等；命中的预览 / diff 须带非空原因单次放行（无原因 403 `asset_sensitive_path`），放行审计标 `sensitiveOverride` + 原因原文。管理面新增 `POST /admin/v2/assets/preview`、`POST /admin/v2/assets/diff`（两侧清单哈希相同短路 `identical` 不取内容、二进制或超 512 KiB 拒绝 `asset_diff_unsupported`）、`GET/PUT /admin/v2/assets/sensitive-rules`（整体替换、写审计，`/settings` 不重复暴露）；agent 面新增 `POST /beacon/v2/agent/assets/content`（凭鉴权身份归属、防跨 agent 越权投递）。审计登记 `asset.preview` / `asset.diff` / `asset.sensitive_rule_update`，detail 绝不含文件内容。前端 `/assets` 预览 / diff 面板接真（敏感 403 后原因输入重试、二进制只显元数据、截断提示、identical 短路提示）+ 新增敏感路径规则编辑弹窗（页内非结构性小面板）。错误按 ADR-0057 脱敏展示：agent 离线 `asset_agent_offline`、预览超时 `asset_preview_timeout`。agent 复用文件浏览只读安全口径（路径遍历 + 符号链接不逃逸），二进制按 NUL / 非法 UTF-8 权威判定。
- 并发身份冲突可视化闭环（FR-177，P8，规格 [v2-agent-identity.md](docs/specs/v2-agent-identity.md) §4.4-4.7/§5）：复制整服目录导致的**并发双实例**（同 identityId 交替 bootId）现可在冲突窗口内被检测并冻结。控制面新增进程内 `bootwatch` 注册表（map+锁，注册/健康类真源在内存、不引中间件）追踪每 identityId 的 bootId 往复轨迹——**注册往复**（被顶替过的旧 boot 重新登顶，A→B→A）判为并发双实例、转 `conflict`（T12），写 `conflict_reason=duplicate-boot-id` + 持久化冲突双方 `conflict_peers`（`{bootId,lastAddr,lastSeenAt}` JSON 落 TEXT，DB 可移植）+ system 审计（`identity.conflict_detected`）+ 告警（新增 `identity-conflict` 告警类型，落告警事件供管理台可见）；**单向切换**（故障换机 / 正常重启，含旧机拖尾上报）绝不误判。冲突态下双实例数据面请求一律 409、不可调度。新增 `POST /admin/v2/agent-identities/{identityId}/resolve-conflict`（`keepBootId` + 必填 `reason`）：保留指定实例恢复 active、清冲突字段、写 `identity.conflict_resolved` 审计，落败方后续请求持续 409 并附「删除本目录 identity.yml 重新接入或下线本实例」指引；非 conflict → 409、`keepBootId` 不在冲突双方 → 400。身份详情端点回显 `conflictPeers` 冲突双方明细。检测窗口经新增运维热改项 `identity.conflict-window-sec`（默认 600 秒）配置。数据面上报鉴权（指标 / 调度 / 连接 / 消息 / 心跳）补 bootId 感知：陈旧 boot 返 **404** `agent_stale_reregister` 促 agent 重注册喂养往复检测——复用 agent 既有「404→重注册」路径（v1 数据面中间件透传该真实状态、不吞成固定 401，否则 agent 心跳收不到 404 无法重注册、真实并发双实例潜伏不被检测）；未带 `X-Beacon-Boot` 头时兼容旧行为不变。前端新增独立「身份冲突」页 `/identity-conflicts`（挂侧栏「集群」组、有冲突时侧栏红点计数）：冲突卡片平铺，卡头 serverId · namespace + 冲突原因徽标，卡体左右两栏平铺冲突双方 bootId/来源地址/最后活跃（差异高亮），就地「保留实例 A/B」（唯一高风险模态：原因必填 + 落败方 409 指引）或「解绑此身份」；空态友好非警示，演示模式可点击、四态齐备。**真机验收**：复制整服目录起第二实例，两真实 agent 经心跳陈旧 404 自动重注册往复、在冲突窗口内**自动**转 conflict（conflictPeers 回显真实双方 bootId），resolve 保留一方恢复 active、落败方持续 409、conflict_detected/resolved 审计闭环全过。
- env 展示维度体验（FR-178，P8，规格 [v2-zone-authority.md](docs/specs/v2-zone-authority.md) §3.4/§4.1/§5）：env 是纯展示 / 过滤维度，不参与隔离判定 / 调度 / 配置作用域链。新增 env 增删改与「整体替换 env→namespace 映射」全套 Go 后端（`repository/env_repo.go` + `service/env_service.go` + `handler/env_handler.go`，5 端点 `GET`/`POST` `/admin/v2/envs`、`PATCH`/`DELETE` `/admin/v2/envs/{id}`、`PUT /admin/v2/envs/{id}/namespaces`）：映射 PUT 幂等、事务内先删后插，被其他 env 占用的 namespace 报 409 `ENV_NAMESPACE_CONFLICT` 并指明冲突方（namespace 名 + 占用 env 名），删 env 级联删除其映射行；env 增删改与设置映射均在事务内自记专项审计（`env.create` / `update` / `delete` / `set-namespaces`，已登记 FR-72 兜底覆盖集免双记）；「一个 namespace 至多属一个 env」由 `env_namespace.namespace_id` 唯一索引 + 应用层预检双重兜底。契约 `@beacon/contracts` 新增 env 类型、`@beacon/devmock` 新增 env 域全套 mock（空 / 常规 / 超大量 / 异常四态齐备）。前端演示模式管理台新增「环境」页（`/envs`，系统组）——env 列表 + 创建 / 编辑 / 删除 + 映射编辑器（勾选 namespace、就地标注占用方，保存冲突内联展示脱敏 409 文案）；顶栏新增 **env 过滤器**（全局作用域、选中态持久化、切换即失效重取），经共享 namespace 作用域选择器把 `/zones`、`/topology` 视图按选中 env 的 namespace 集合收窄。前端经 mockup 评审门拍板（`/envs` 独立页 + 顶栏过滤止于 zones+topology）后接真：`/envs` 页显示真控制面 env 数据、顶栏 env 过滤器可用、后端 env CRUD + 冲突 409 真机验过。

> 验证（v0.28.0 整体）：后端 `go test ./...` 全绿（33 包，含文件资产 / 冲突检测 / env 服务单测 + 真 MySQL 集成 + 审计覆盖守护）+ `make lint` 0 issue；前端工作区 `build` / `lint` / `test` 全绿（devmock 81 + web 215+ vitest）；agent `gradlew build`（ktlint + detekt + test）绿。四条 FR 均真机验收：文件资产 preview/diff/敏感放行/审计/compare/rescan、身份冲突**真机自动检测**（复制整服目录起第二实例，两真实 agent 心跳陈旧 404 自动重注册往复 → 冲突窗口内自动转 conflict + resolve 闭环）、env 前端接真。真机联调逮 3 个单测 / 前端测不出的 bug 已修复：FR-164 asset-read 根不一致（用 plugins 根而非父服务器根）+ BufferingPlatformAdapter 漏委托、FR-177 陈旧 boot 应返 404 而非 401（agent 只认 404 重注册、v1 中间件曾吞 404 成 401）。

## 0.27.2（2026-07-14）

### 变更
- 将 Vitest 从 2.1.9 升级到 3.2.4，与 Vite 6 保持兼容；根工作区与 legacy `web/` 的测试、覆盖率、Playwright 与构建门禁均通过。

### 修复
- 修复控制面启动统计敏感配置时在 MySQL 8.0 生成 `WHERE sensitive = true`，因 `sensitive` 保留字触发 SQL 1064、阻断启动的问题；改用 GORM 方言感知列引用，并新增真 MySQL 回归覆盖空表与单条敏感配置。
- 修复 legacy `web/` 的 Prettier 门禁：将自动生成的 `public/monaco/` 明确排除，只格式化受管源码，避免第三方 Monaco 资产进入格式化改动。
- 修复真机 Go E2E 与第二版 agent 契约漂移：旧目录、指标与覆盖集用例改用 namespace access token 完成 pending → active → legacy online；同步 server 分配 `{results}` 响应断言，并修正 Gradle 实际运行目录与残留观测假绿。

### 安全
- 将 Go 工具链从 1.26.4 升级到 1.26.5，修复 `crypto/tls` 的 GO-2026-5856；`govulncheck` 对当前调用链报告 0 个漏洞。
- 将 Vite 从 5.4.21 升级到 6.4.3，修复 GHSA-fx2h-pf6j-xcff；发布所用根工作区 `pnpm audit` 无已知漏洞。

## 0.27.1（2026-07-14）

### 新增
- 配置中心 V2 页面交互增强（FR-161 前端侧，P7）：`/configs` 详情补**文件元数据编辑**（PATCH 描述 / JSON Schema / 敏感键路径，改敏感路径走高风险二次确认 + 原因必填）；作用域概览**五层全显**（无贡献层标识 + 五层色点），空层「添加本层配置」完成首次贡献（namespace 直开空白编辑器，bc_cluster / region / zone 结构树选实体，server 服务端搜索分页不卡 1000+）；有效预览**目标五选一**（仅 namespace 基线 / bc_cluster / region / zone 假想目标 / server 真目标）+ 逐键来源改**五层五色色块与图例** + 被删除键标执行删除层；diff 补全**三种侧描述符**任意组合（层 head / 历史版本 / 有效结果，覆盖版本间 / 层间 / 目标间对比）；编辑器**实时校验**（内容变更 500ms 去抖调 validate，语法 / schema 违例逐条 `{path,message}` 内联）+ 敏感占位符说明条（`__BEACON_MASKED__` 保持不变即沿用旧值、替换新值保存后不可再查看明文）；回退 / 撤销确认框固定提示「此操作不影响线上，生效需走变更单」。契约收敛：8 个散落响应类型迁入 `@beacon/contracts`、mock 全端点 `satisfies` 锚定、`ConfigDeletedKey` 补 `scopeName`、api client 补 PATCH 端点。演示模式 devmock 换**真语义嵌套合并引擎**（json 全语义 / yaml 缩进简版 / properties 扁平；标量覆盖 / map 深合并 / list 整替 / null 删键 + 递归叶子 provenance + 嵌套敏感路径脱敏与占位符回填）与 **JSON Schema 九关键字子集校验器**（部分校验 + required 仅 namespace 层 + null 跳过），validate 与保存端点共用同一引擎、保存按规格 §4.2 顺序执行。

> 验证：devmock 74 测试（新增合并引擎 / schema 校验穷举 23 例）+ web 214 vitest（新增 /configs 增强 10 例：五层首贡 / 保存 409 冲突 / 实时校验与 schema 阻断 / diff 三描述符 / 回退撤销固定提示 / 回收站恢复与彻底删除 / 敏感脱敏与占位符回填 / 目标选择器 / 元数据高风险确认）+ 工作区 typecheck / lint / build 绿。

## 0.27.0（2026-07-14）

### 新增
- 配置中心 V2 完整 Go 后端（FR-160/161，规格 [v2-config-center.md](docs/specs/v2-config-center.md)）：以**文件**为一等公民重建配置中心，作用域与第二版区服权威模型五层完全一致（namespace→bc_cluster→region→zone→server，低→高键级深合并覆盖：标量覆盖 / map 深合并 / list 整替 / null 删键；未分配 zone 的 server 只受 namespace + server 两层影响）。新表 `config_file`（可空 `deleted_at` 回收站软删）+ `config_layer_version`（文件 × 作用域**不可变追加链**，唯一索引兜底并发插入，内容 sha256）。管理面 `/admin/v2/config-files*`、`/admin/v2/config-versions*` 全 17 端点：文件 CRUD / 回收站（软删屏蔽 404、恢复重名 409、purge 原因必填并连带删链 + 审计摘要记各链最终版本号与 hash）/ **保存即定稿**七步流水线（scope 校验→1 MiB 上限→语法门→敏感回填→schema 校验→乐观并发 `basedOnVersionId`（旧基线 409）→归一化判无变化→事务内 max+1 插入 + 审计）/ 回退（基于历史版本生成新版本、过当前 schema 可被收紧阻断）/ 撤销层贡献（removal 版本）/ 编辑器实时 validate（与保存同引擎，不落库不审计）/ 有效预览（`effectiveContent` 脱敏 + `effectiveHash` 基于明文 + 逐键 provenance `{path,scopeLevel,scopeRefId,scopeName,versionNo}` + `deletedKeys` + 层摘要，假想目标支持 zone / region / bc_cluster / 仅 namespace）/ 统一 diff（`version:` / `scope:` / `effective:` 三描述符任意组合）。**schema 校验**引入 `santhosh-tekuri/jsonschema/v6`（Draft 2020-12 子集，经确认新增依赖）：保存 schema 先过元 schema 自校验，内容按**部分校验**执行（只校验出现的键、`required` 仅 namespace 基线层强制、显式 null 删键指令跳过类型校验、properties 格式按扁平键名校验 pattern/enum），违例逐条 `{path,message}` 返回并阻断落库。**敏感值 write-only 全链脱敏**：`sensitive_paths` 精确路径命中的叶子值在版本详情 / 有效预览 / diff / 审计 detail 一律 `__BEACON_MASKED__`，保存提交占位符自动回填链 head 明文（回填后 hash 与直接提交明文一致），审计 detail 只落键路径级摘要、任何位置不落明文。跨 namespace 写入 / 解析一律 `CONFIG_SCOPE_MISMATCH`。为 P9 变更单预留**进程内明文有效渲染接口**（支持 scope→versionId 版本指派覆盖参数，不经任何 HTTP 端点）。本域只产出「已定稿的配置版本」，无 agent 面端点、无下发 / 灰度链路（归 P9 变更单）；`/configs` 页面接真随 0.27.1。

> 验证：go 全量单测（schema 九关键字穷举 / 敏感脱敏回填哨兵值 / 保存流水线纯函数）+ 真 MySQL 集成 6 用例 `-count=2` 全绿（五层覆盖顺序与 provenance、跨 ns 拒绝、版本链回退撤销 409、敏感全链脱敏 + 日志无明文、回收站闭环含 purge 连带删链、schema 阻断与 validate 一致性）+ `make lint` 0 issue + 审计覆盖守护测试（17 端点写路由全登记）。

## 0.26.3（2026-07-14）

### 新增
- 连接明细与消息链路查询页（FR-181）：可观测组新增 `/connections` 与 `/messages` 两页，接真 `/admin/v2/connections*`、`/admin/v2/messages*`。**查询防护**对齐 spec §4.3——精确 ID（connId / messageId / correlationId）直查免时间范围，否则必须 serverId 或玩家 UUID + 时间范围（≤168h），条件不满足不发请求、查询按钮禁用并给引导空态；点「查询」才提交。**原生游标分页**（无总数，「上一页 / 下一页」+ 页序）。**冷查询**「包含归档」勾选（FR-152）。连接详情面板行数据直显 14 字段；消息详情正文行数据直显 + **逐跳链路时间线 / 关联消息**异步增强区（独立骨架与错误态、永不空白）+ 广播 fan-out 聚合计数（FR-180）+ **payload 受控查看**（复用原因必填 + 先审计后返回弹窗）。详情面板打开时自动收起次要列避免主表横向滚动；查询控件带持续可见字段标签；数据表可点击行全站支持键盘操作（tabindex + Enter / 空格 + 可见焦点态）。演示模式 devmock 超大量场景消息集中于头部后端以稳定演示游标翻页。

> 验证：mockup 门两轮用户浏览器评审（首轮 2 阻断 4 建议全数修复）+ 9 条页面 vitest（防护空态 / 检索 / 详情 / 游标往返 / 键盘激活 / payload 闭环）+ 204 web 全量 + 51 devmock + typecheck / lint / build 绿 + **prod2 真机真数据验收**（真 bot 连接会话 3 条与全字段详情、FR-180 真广播消息含「目标 2 · 送达 2」聚合与真 4 跳链路、payload 受控查看取回真原文 + SHA-256 且 message.payload.view 审计落库、冷查询勾选真归档库归并返回）。

## 0.26.2（2026-07-14）

### 修复
- 修复小区默认入口 v1/v2 双真源断层，真源收敛 v2 `server.is_default_entry`（[ADR-0067](docs/adr/0067-default-entry-v2-authority.md) 取代 ADR-0031 存储决策）：此前管理台唯一可写的 v2 默认入口列**无任何下发链路消费**、BC fallback 注入读的 v1 `zone_default_entry` 表**写端点从未有 UI 调用者**（表恒空、动态默认服注入从未激活）——管理台改默认入口 BC 永远看不到。现发现 / 实例视图的 `zoneDefaultEntry` 标志改由 v2 列解析（管理台勾选 / toggle 即下发 BC）；v1 只读列表 `GET /admin/v1/zones/default-entry` 改 v2 背书（形状不变，Legacy 兼容）；**v1 写端点 `PUT/DELETE /admin/v1/zones/default-entry` 与 `zone_default_entry` 表移除**（无调用者的静默失效陷阱）。管理台 /servers 行操作补「设为 / 取消默认入口」toggle（补 PRD P3「default-entry 页内可操作」缺口）。e2e 新增贯通断言（v2 置默认入口 → v1 发现打标 + v1 列表可见）。已知边界：实例 zone 解析仍走 v1 zone_assignment（v1/v2 拓扑真源分裂为独立事项，见 ADR-0067）。
- 修复集成测试共享库残留日表污染行数敏感断言（`TestSchedDecisionQueryMySQL` 三天查询窗撞上历史固定日期种子表误报 6 行）：`testsupport.OpenTestDB` 清表阶段用跨方言 `Migrator.GetTables` 枚举、凡带 `_YYYYMMDD` 日期后缀的残留日表一律 Drop；删除各测试分散的按天点名 drop 绕行 helper。

> 验证：TDD 复现测试 + go 全量单测 25 包 + 真 MySQL 集成 + rezone e2e 贯通断言（v2 置默认入口 → v1 发现打标）+ 195 vitest + **prod2 真机全链实证**（管理台 v2 写 → v1 发现下发 → BC 日志「设置 BungeeCord 默认/fallback 服为 lobby-1」，对照修复前历史「未设默认服」告警）。

## 0.26.1（2026-07-14）

### 新增
- 管理台归档与冷查询前端接真（FR-152/153/158 前端，P6 收口）：**冷查询「包含归档」勾选**落地四处已有页面——审计 `/audits`（补「全部 / 近 24 小时 / 近 7 天 / 近 30 天」时间范围预设，勾选后自动收敛 30 天、选回全部时间自动退出冷查询，避免强制范围 400 死角）、服务分析调度决策（时间窗现成）、指标时序（补时间窗控件并新增「近 30 天」档——热采样保留 14 天，更早走归档）、健康快照回放。列表类（审计 / 调度决策）冷查询分页从页码切 **keyset 游标**（后端不回 total，「上一页 / 下一页」+「第 N 页（含归档）」），聚合类（时序 / 快照）无分页并表、响应形状不变；api 层把热 `{items,total}` 与冷 `{items,nextCursor}` 归一为统一 shape，抽共享游标翻页控件与游标栈。**归档任务进行中自动轮询**：归档清理块列表 / 水位与详情面板在存在非终态任务（排队 / 进行 / 取消中）时 5 秒轮询刷新进度、全部终态即停。**设置页归档策略分组**：13 个 `archive.*` 键（保留期 / 调度 / 批量 / 校验 / 冷查询跨度）在 `/settings` 运行参数下按「归档策略」分组逐行编辑热更。演示模式 devmock 同步补齐冷查询分支（强制时间范围 ≤31 天 400 + 游标切片）与 `archive.*` settings 种子。

> 验证：194 vitest（新增审计 / 决策 / 时序 / 快照冷查询用例）+ 51 devmock 测试 + 全工作区 typecheck/lint/build 绿 + demo 浏览器实测（审计冷查询游标翻页往返、请求参数契约核对、时序 30 天冷查询、设置页归档分组 13 键）。

## 0.26.0（2026-07-14）

### 新增
- 热冷数据归档核心、管理面 API 与冷查询后端（FR-151/152/153 后端，[ADR-0066](docs/adr/0066-hot-cold-archive-dual-connection.md)）：控制面新增归档库**第二个独立连接**（同实例独立 database `beacon_archive` 或独立 `archive.dsn`，`store.OpenArchive` 复用方言、不可达仅 WARN 降级不阻断启动），进程内**单例后台工作器**（goroutine + 每日 `archive.schedule-hour-utc` 触发、单飞 409）把到期数据分域搬迁：`copying`（主键升序分批、`OnConflict` 主键自赋值幂等、cursor 断点续跑）→ `verifying`（行数 + sha256 抽样**删除前置校验门**，`verify_passed=true` 才删）→ `deleting`（日表整表 `DropTable` / audit 单表 `DELETE ... IN`），全程**应用层搬运、禁跨库 JOIN/UNION/`INSERT...SELECT`/`DELETE LIMIT`**，两库无分布式事务靠幂等补偿收敛。7 域（metric_sample/health_snapshot/sched_decision/conn_detail/msg_trace/msg_payload 日表 + audit 单表）保留期默认 14/30/60/60/60/30/180 天。管理面 `/admin/v2/archive/*` 六端点（overview / jobs 创建[dry_run｜execute]、列表、详情、retry 断点续跑、cancel，全程写审计）。冷查询：`/audits` 与 `/admin/v2/{metrics/series,sched-decisions,health/snapshots,connections,messages}` 六端点接受 `includeArchived=true`——热 / 归档双连接同构查询 + 应用层有序归并取前 N + **主键去重保热侧**，强制时间范围 ≤ `archive.cold-query-max-days`（默认 31，违反 400）、归档不可达 503（绝不静默只返热库）、namespace 隔离不绕过；默认查询零回归只走热库。13 个 `archive.*` 策略键（保留期 7 项 + auto-enabled/schedule-hour-utc/batch-rows/batch-interval-ms/verify-sample-size/cold-query-max-days）入 `/admin/v1/settings` 白名单（保留期 ≥7 守卫、热更下一次任务与冷查询生效）。前端页面接真（归档清理块 / 冷查询「包含归档」勾选 / 设置页归档策略）随后续版本。

> 验证：go 全量单测 + 真 MySQL 双库集成（归档搬迁 / sha256 校验门 / 幂等重跑收敛 / 冷查询跨库归并去重，`-count=2`，逮修一处 `OnConflict{DoNothing}` 对 `[]map`+动态表名在 MySQL 生成空 `ON DUPLICATE KEY UPDATE` 的可移植 bug）+ 真控制面 archive Go e2e（overview→dry_run→execute 真搬运 + 校验门通过后删热库 + retry/cancel 守卫 + readonly 403）+ `make lint` 全绿。

### 修复
- `/admin/v2` 全体写端点兜底审计「双记」（内部缺陷）：兜底写审计中间件 `auditWriteMiddleware` 同挂 `/admin/v1` 与 `/admin/v2` 两鉴权组，但资源词推导硬编码只剥 `/admin/v1/` 前缀——对 `/admin/v2/...` 的 RoutePattern 前缀未剥净、资源词解析为空，落出 `action=".create"`、`targetType=""` 的垃圾兜底行。而 v2 各域写端点（环境创建 / 信任、身份状态机、bc-cluster / region / zone、server 分配 / 换区 / draining / 默认入口、健康权重 PUT、消息 payload 查看）均已在 service 事务内自记专项审计，故每次写产生「专项 1 条 + 垃圾 1 条」双记、污染审计台。修复：前缀剥离与防漂移守护统一支持 `/admin/v1` 与 `/admin/v2`（改为 `adminAPIPrefixes` 前缀集合），把 18 个 v2 自审写端点登记进兜底覆盖集使其跳过；守护测试 `TestAuditCoveredRoutesMatchRegisteredWriteRoutes` 扩展枚举 v2 写路由，此后任一新增 v2 写端点未登记即测试失败，同缺陷不再复发。

> 验证：go 全量单测 + 真 MySQL 集成（含 v2 自审端点端到端断言恰 1 条专项审计、无 `.create` 垃圾行）+ `make lint` 全绿。

## 0.25.3（2026-07-13）

### 新增
- 跨服消息广播寻址与 topic 门面复活（FR-180，[ADR-0065](docs/adr/0065-message-broadcast-addressing.md)）：`messages/send` 新增 `targetKind=broadcast`（可选 `targetZone` 做 zone 级定向），控制面按当前在线服集合 fan-out——无 zone 即发送者 namespace 全部在线服（含自身）、有 zone 即该 zone 在线服；**可丢语义**（只投在线、离线不补、TTL 过期即弃）、跨 namespace 广播拒绝、无订阅状态表（不撞禁 MQ 红线）。**一条广播只落一行 `msg_trace`**（`target_kind=broadcast` + 可空聚合列 `target_zone`/`fanout_total`/`delivered_count`/`failed_count`/`expired_count`，防 ×N 写放大），payload 只存一份，广播行不入拓扑 edge 聚合；管理面 `/admin/v2/messages` 支持 `targetKind` 过滤并输出聚合字段（payload 照旧不出列表）。agent 侧 `Messaging.publish(topic, payload)` / `subscribe(topic, handler)` 从 no-op **复活为真实广播**（业务插件零改动，topic 落 `msgType`、本地 topic 分发表与定向 `on(type)` 隔离），新增 `publish(topic, payload, zone)` 重载做 zone 定向（接口只增不改、纯 Java 8 二进制兼容）。契约 `MessageItem` 补 `broadcast` 与聚合字段。真 Paper e2e 验证 `publish → subscribe` 闭环与单行聚合落库。修复：poll 协调器构建入站信封漏传 `broadcast` 标记致广播被误判定向、订阅者不触发（e2e 真联调逮出，单测因绕过协调器漏检，已补协调器回归单测）。

> 验证：Go build/vet/test + `make lint` + 真 MySQL 集成 `-count=2`（含广播加列迁移）+ agent gradle test/ktlint/detekt + 真 Paper e2e（`broadcast_delivered` 子用例验 subscribe 收到与单行聚合 `fanout_total=1/delivered_count=1` 落库、directed/rpc/player 零回归）全绿；前端 lint/build + vitest 190（契约扩展 broadcast union 与聚合字段不破）。广播端到端由真 agent-api e2e 证（真机等价）；prod2 双端重部与 Lodestone 广播接入随其上线时连同 lobby 端 messaging 开关一并现场落地。

## 0.25.2（2026-07-12）

### 新增
- `/topology` 与可观测页贯通接真（FR-156/157，`/dashboard` 流与告警补全收口 FR-154）：拓扑页消息流 / 异常链路消费真后端 `messages/stats(groupBy=edge)`，消息样本新增 **payload 受控查看弹窗**（必填原因 ≤255 → `POST /admin/v2/messages/{messageId}/payload` → 展示原文 + SHA-256，403/400 内联脱敏展示；payload 仅弹窗内存持有、不写日志不落列表）；`/dashboard` 玩家流 / 连接流卡随 `connections/stats` 就位自动接真，告警卡 `status==='open'` 过滤对真数据生效。`/commands`、`/audits`、`/alert-events` 三页 API 层与 devmock 对齐真后端形状（audits `targetType` 改服务端过滤、删无效 `actionPrefix`、告警处理空备注落 `null`）；**互跳链接消费 URL 查询参数**（`/commands`、`/audits` 经 `useSearchParams` 初始化筛选，command↔audit↔alert 互跳真正落位，audits 支持按 action 定位 `message.payload.view` 审计）；告警处理闭环（acknowledge / resolve + 备注）接真。`/service-analysis` 页内新增**调度决策下钻**（时间窗 + 过滤 + 分页 + 逐台 excluded 排除原因详情面板）与**健康快照回放**（按服分数时序 / 等级分布 / 权重 rev / 不可调度原因）两个子视图，`?view=` 直达，dashboard 调度概览入口可达。前端测试：vitest 190 例（新增 21）、Playwright 真后端套件 31 例全绿（新增 topology / observability / drilldown 三 spec，契约交叉校验 + 互跳真点击）。

> 验证：根 lint / build 5/5 + vitest 190 + Playwright 真后端 31 例全绿；Go / agent 自 0.25.1 零改动、门槛沿用。prod2 真机回归：控制面与双端 agent 全量重部，真玩家机器人经代理登入登出产出 `conn_detail` 会话行（时长 / 断开分类 / 首末后端正确）并经管理面查询命中；dashboard 连接流卡真数据渲染；告警存量回填 resolved 精确、处理闭环（resolve + 备注 → 状态翻转 + 审计落库）；`/audits`、`/commands` URL 互跳过滤生效；`/topology` 放射图真集群渲染、消息剖析真端点空态；服务分析下钻健康快照回放 120 个真实点、`?view=` 直达。

## 0.25.1（2026-07-12）

### 新增
- 连接与消息管理面查询（FR-145/149 查询侧）：`/admin/v2` 新增 `connections`（列表 / 单连接详情 / 时间桶聚合 stats）与 `messages`（列表**永不含 payload** / 详情含 `hops` 链路与 `correlated` 关联摘要 / stats 异常链路聚合 `groupBy=edge|type` 供 `/topology`）七端点，响应键逐字对齐 `packages/contracts`。查询防护落地（spec §4.3）：无精确 ID（connId / messageId / correlationId 直查免时间范围）必须带 serverId / playerUuid + 显式时间范围（≤168h / 8 张日表），违反回 400 `query_guard_violation`；游标分页（默认 50 / 上限 200）+ 逐日表倒序短路，禁全量扫描。
- 消息 payload 受控查看审计门（FR-150）：`POST /admin/v2/messages/{messageId}/payload` 原因必填（≤255 字）、readonly 角色 403（full 即具备 `message.payload.view`，P9 FR-168 统一收编风险分级）、**先写审计后返回内容**（同请求内审计写入失败则整个请求失败）；审计条目含原因原文 / 操作者 / messageId，**绝不含 payload 内容**；列表与详情响应体经契约测试断言不出现 payload 字段。
- 告警事件处理工作流与健康告警因子接真（FR-157，[ADR-0064](docs/adr/0064-alert-event-handling-workflow.md)）：`alert_event` 表加 `status`（open / acknowledged / resolved，VARCHAR + 应用层校验）/ `handled_by` / `handled_at` / `handle_note` 列，存量历史行幂等回填 `resolved`；新增 `POST /admin/v1/alert-events/{id}/handle`（readonly 403、写审计 `alert-event.acknowledge|resolve`），列表响应补齐 status 族字段、消除前端 mock 契约超集漂移。健康分 `alert` 因子（`100 − activeAlerts × alertPenalty`）的 `activeAlerts` 由恒 0 接真为「当前 `status=open` 计数」——健康计算轮开始时一条分组查询批量取全量、逐实例零查库（fail-static：取数失败按 0 计不阻断计算轮）。

> 验证：go 全量单测 + 全量真 MySQL 集成 + `make lint` + 连接/消息 wire e2e 双例（真 Paper / Waterfall + 真双端 agent）在集成态全绿；agent 与前端自 0.25.0 零改动、门槛结果沿用。版本验收报告全项通过（查询防护 400 边界 / payload 不出列表 / 先审计后返回 / activeAlerts 每轮批量取一次均有测试锁死）。页面接真与 prod2 真机验收随后续版本收口。

## 0.25.0（2026-07-12）

### 新增
- 跨服连接明细与消息追踪数据面（FR-145/149/150 数据侧，[ADR-0063](docs/adr/0063-cross-server-message-control-plane-relay.md) / [ADR-0064](docs/adr/0064-alert-event-handling-workflow.md)）：控制面新增 `conn_detail` / `msg_trace` / `msg_payload` 三张 UTC 日期后缀日表（复用 `EnsureDailyTable` 按需建表、零方言、禁 `PARTITION`，跨日查询逐表游标合并，主键 UUIDv7 内嵌时间戳定位日表），经 `AsyncDailyWriter` 异步批量入库（请求 goroutine 不碰 DB、队列满 429）。proxy 侧 agent 采集每玩家连接 open / close 会话行（有界内存缓冲 + 5s 或 200 条批量上报、fail-static 本地缓冲补报、`bootId` 孤儿会话对账），控制面据连接明细在内存维护 `player_uuid → 所在服` 名册供按玩家寻址解析。跨服消息由 Redis 数据面直连改为**控制面 HTTP 单跳中转**（ADR-0063 取代 Legacy ADR-0016）：agent 面新增 `connections/batch`、`messages/send`、`messages/poll`（长轮询无消息 204）、`messages/ack` 四端点；消息状态机（accepted → dispatched → delivered / failed / expired，TTL 30s、重投 2 次、每服投递队列 1000）在控制面内存演进、终态时同一事务一次性写 `msg_trace` + `msg_payload`；agent 侧 `Message` 信封扩展 `messageId`(UUIDv7) / `hops`、`MessageBus` 底层换 HTTP 传输并保留门面向后兼容（topic 发布订阅按 v2 边界下线为 no-op）。payload 默认不出列表、上限 64KB 超限拒发。查询端点与前端接真随后续版本补齐。

> 验证：go 全量单测 + 全量真 MySQL 集成 + Go e2e（真 Paper / Waterfall + 真双端 agent jar + 真控制面 wire 联调，连接采集落库与消息 send/RPC/失败链路全绿）+ agent gradle test / ktlint / detekt 全绿。因本片纯数据面、无用户可见面且无玩家 / 业务插件触发新路径，功能由真 agent e2e 证；prod2 真机重部待后续切片重部点补验回归。

## 0.24.4（2026-07-12）

### 新增
- `/dashboard` 与 `/service-analysis` 接真（FR-154 本期部分）：运维总览的健康与调度概览、服务分析的指标时序与数据对比从 mock 切到真实后端——集群健康总览（分角色实例数 / 在线合计 / 平均 TPS·CPU / 健康等级分布 / 可调度计数）、服务器状态墙、调度概览（决策总数 / 成功率 / 降级占比）消费 `/admin/v2/metrics/summary`、`/health`、`/sched-decisions/summary`；服务分析消费 `/admin/v2/metrics/series`（步长桶聚合时序）与 `/health/{serverId}`（因子对比）。玩家流 / 连接流卡在其端点（连接明细域）就位前显示中性占位「连接流数据暂未开放」，不再显示误导性错误文案；告警卡走既有 `/admin/v1/alert-events`。`flow-overview` 解除对 `@beacon/devmock` 的生产耦合（时间基准改本地时钟，生产代码只依赖 `@beacon/contracts`）；契约包补 `HealthSnapshotsResponse` 包装类型并给 devmock 快照 handler 加 satisfies 锚定。新增真后端 Playwright 用例（dashboard 各卡可达与契约交叉校验、service-analysis 可达）。真机浏览器验收：真控制面 + 真双端 agent 下五卡全真数据渲染。

### 修复
- Agent 进程 CPU 采样在现代 JVM 上恒不可用（-1）：`readProcessCpuLoad` 原按实现类反射调 `getProcessCpuLoad`——JDK 9+ 模块化下实现类所在内部包未导出，反射被模块封装拦截（`InaccessibleObjectException`），导致 GraalVM 17 / JDK 21 等一切现代 JVM 上 CPU 采样恒回退哨兵 -1（真机与 e2e 观测到的 `cpu_pct_avg=-1` 根因即此，非宿主性能计数器问题）。改经已导出的扩展接口 `com.sun.management.OperatingSystemMXBean` 查方法调用，无需 `setAccessible`；接口缺失的异构 JVM 仍回退哨兵。修复后真机双端 CPU 落真值并参与健康 cpu 因子计算。

## 0.24.3（2026-07-12）

### 新增
- 本机 agent-api 调度接口与 fail-static 降级（FR-148）：agent-core 新增 `BeaconScheduling` 门面（业务插件经 `BeaconAgent.scheduling()` 获取，纯 Java 8 只读契约、仅本 JVM，直连 Beacon HTTP 不作为契约）：`acquireCandidate(zone[, purpose])` 异步取一台可调度候选，`candidatesInZone` / `healthOf` / `selfHealth` / `dataSource` 读本地缓存快照（O(1)、可主线程调用）。正常路径经控制面在线决策（`POST /beacon/v2/agent/schedule/decide`，读超时 800ms）；`SchedulingView` 每 10s 拉候选（`GET /schedule/candidates`）刷新 `@Volatile` 快照并原子落盘 `candidates-snapshot.json`（重启恢复）。**fail-static**：控制面不可用时（网络 / 5xx / 超时）自动用本地快照在目标 zone 内 `highest_score` 本地决策（`source=LOCAL_FALLBACK`、本地 traceId），玩家链路不等待、不阻断、**绝不抛因控制面不可达的异常**；降级期决策记入内存补报队列（容量 512、满丢最旧），控制面恢复后经 `POST /schedule/report-local` 批量补报入库（`source=local_fallback`、按 localTraceId 幂等）；快照超龄 >10 分钟仍继续使用但数据源标 `STALE`（fail-static 优先可用性）。指标上报 202 响应内 `self` 健康字段解析后供 `selfHealth()` 返回（约 5s 新鲜度）。HTTP / JSON 实现只在适配器（延续 ADR-0005，core 依赖 `HttpTransport` / `JsonCodec` 接口）；门面对业务插件只读、无改配置 / 改 zone 旁路（架构不变量 §1 / §5）。

## 0.24.2（2026-07-12）

### 新增
- 健康值模型（FR-147）：控制面新增健康计算轮，每 5s 对全部已确认实例重算——锁外读 DB 事实（v2 `server` 的 zone 归属 / `draining` / kind、`agent_identity.status`）+ 读每实例 60s 指标内存窗口（cpu / tps 用 avg、容量 / 连接用 max 取保守值、延迟按 kind 取上报 RTT 或后端探测 RTT），把 TPS / CPU / 容量 / 连接 / 延迟 / 告警六因子各归一到 0~100 后加权求综合分（**仅对适用因子求和、权重自动重归一**：proxy 无 tps / capacity、backend 无 conn、RTT 缺失剔除 latency，不因角色差异失真），输出 `score`(0-100) / `level`(healthy / degraded / unhealthy) / `schedulable` / `reasons` / `factors` 并整批原子替换内存健康视图（独立锁、单一真源，调度决策与管理面共读）；窗口无数据沿用上一轮结果 ≤30s、超 30s 判 `lost`。告警因子 P4 期恒 0（输入源随 P5 告警事件域接入）。`schedulable` 七类原因（`kind_not_schedulable` / `pending_confirm` / `unassigned` / `disabled` / `draining` / `lost` / `unhealthy`）可叠加，**degraded 仍可调度**（仅排序劣势）。每 30s 把全量视图（含 factors 明细与 weightsRev）经异步写入通道批量落 `health_snapshot_YYYYMMDD` 日表供回放。
- 健康权重版本化配置与热更（FR-147）：新增 `health_weights_rev` 表与专用配置服务（`RWMutex` 缓存整块 + 指针原子替换），`GET|PUT /admin/v2/settings/health-weights`——PUT 校验（权重非负、good / bad 边界有序、`0<degradedMin<healthyMin≤100`，非法回 `400 invalid_health_weights`）后**事务内**写设置镜像 + 插入新 rev + 写审计，提交后内存原子替换、下一轮计算生效；快照与决策记录带 `weightsRev`，配合历史 rev 可精确回放解释任一历史分数。权重对象独立存储、不进运维设置标量白名单。
- 健康与指标管理查询端点（FR-147）：`GET /admin/v2/health`（内存实时、分页 + namespace / zone / level / schedulable 筛选）、`/health/{serverId}`（含 factors 因子分解与 weightsRev）、`/health/snapshots`（健康快照回放、查询侧不隐式建表）、`/metrics/summary`（集群聚合概览、内存实时）、`/metrics/series`（单 / 多服时序，serverId 必填**禁全量扫**、step 服务端桶聚合、跨日自动并表）。指标上报响应 `self` 字段从占位 `null` 改为回填真实健康视图（score / level / schedulable / reasons），供本机 agent-api `selfHealth` 消费（P4c）。
- 调度决策记录（FR-146）：控制面新增调度决策服务，在健康视图内存真源上**纯内存决策（全程无 DB 读、目标 <5ms）**——按请求方 namespace + zone 名圈定候选，逐台按 `schedulable` 判定记入 `excluded[{serverId, reason}]`，剩余按 `highest_score` 策略择优（分数最高者胜、同分优先容量占用率低者、再同随机），无候选 `no_candidate` / zone 不存在 `zone_not_found`。每次决策生成唯一 `traceId`，把请求方 / zone / 策略 / 候选数 / 逐台排除原因 / 最终选择 / 失败原因 / 耗时经异步写入通道落 `sched_decision_YYYYMMDD` 日表（`trace_id` 唯一键幂等、跨日拆表），请求 goroutine 不落库。新增 agent 面 `GET /schedule/candidates`（候选快照）、`POST /schedule/decide`（在线决策）、`POST /schedule/report-local`（降级期本地决策批量补报，≤100 条 / 批、按 `localTraceId` 幂等、`source=local_fallback`），均挂 token↔namespace + identity 鉴权（未确认 `403`）。新增管理面 `GET /admin/v2/sched-decisions`（跨日并表分页、时间范围必填）、`/{traceId}`（详情可解释「为什么选 / 不选某台」）、`/summary`（总数 / 成功率 / 失败原因 Top / 降级补报占比），决策可追溯排查。健康快照与调度决策日表复用 P4a 的异步写入通道（泛化为多表路由，共享背压与批量语义）。

### 修复
- 采样启动期指标桶样本数超额（FR-144）：修复 agent 采样协调器 `start()` 非幂等的缺陷——启动爬坡期多个触发点（心跳 / 长轮询 404 重注册 / 断连恢复）各补打一帧立即样本，叠加旧采样代循环退出前的重叠窗口，导致 >5 个 1s 样本挤进同一个 5s 桶（规格标称 1~5）。改 `start()` 幂等（仅「未激活→激活」转变时补立即帧，重复调用不补帧、不重启现有循环），并在批内聚合端对每桶封顶 ≤5 条（取最新 5 条计算 avg / max / min）作防御性兜底；端到端桶样本数断言随之收紧回 `1..5`。

## 0.24.1（2026-07-11）

### 新增
- 指标采样入库·控制面接收端（FR-144 后端半边）：新增 agent 面 `POST /beacon/v2/agent/metrics/report`，接收双端 agent 每 5s 批量上报的 5s 桶聚合指标（TPS / CPU / 内存 / 在线 / 连接摘要）。端点挂 token↔namespace + identity 鉴权中间件（未人工确认的身份 `403 agent_not_confirmed`、token / 身份非法 `401`），把权威 namespace / serverId / kind 注入上下文、绝不信任请求体自报身份。接收路径**请求 goroutine 不碰 DB**——只做时钟偏移校验（>5min 回 `400 clock_skew_too_large`）+ 更新每实例 60s 内存窗口（独立锁、12 批环形、供后续健康计算与 dashboard 实时读）+ 非阻塞入队即回 `202 {accepted, deduplicated, self}`；有界队列满回 `429 metrics_ingest_busy` 背压 agent（数据不丢在 agent 侧）。后台写入协程池攒批（200 行 / 500ms）事务批插到当日 `metric_sample_YYYYMMDD` 日表——全仓首个日表基建：`store.EnsureDailyTable` 经 GORM Migrator 按需建表 + 进程内表名缓存、UTC 日期后缀、零方言可移植；唯一键 `(server_id, bucket_start_ms)` 幂等去重（重放 / 补报安全，回报 `deduplicated`）、跨日批自动拆表；写入多次重试仍失败则丢弃并累计计数暴露到 `/system` 自观测（错误不静默，ADR-0057）。`self`（自身健康）字段暂占位 `null`——健康值模型（FR-147）属 P4b。调度候选 / 决策 / 补报（FR-146/148）、管理面查询与页面接真尚待实现。
- Agent 侧指标采样与批量上报（FR-144，agent 半边）：双端 agent 以 1s 粒度采样基础指标（backend：TPS / CPU / 内存 / 在线 / 容量；proxy：连接数 / 后端可达性·RTT / CPU / 内存）入有界环形缓冲（600 条 / 10 分钟，写满覆盖最旧并计丢弃数），每 5s 批内按 5s 桶聚合（avg / max / min）后批量上报 `POST /beacon/v2/agent/metrics/report`（信封与 samples 元素键全 camelCase，与控制面接收结构体一致）。断连（网络错 / 5xx / 429）保留缓冲、固定 5s 节奏重试，恢复后一次批补报积压的多个已闭合桶、样本零丢失，`droppedSinceLast` 随首个成功批上报使「丢了多少」可见。**核心改造**：采样与上报全程不在 MC 主线程——bukkit 子服改由主线程每 tick 零成本原子埋点（tick 计数 + 在线 volatile），采样线程只读原子值推算 TPS / 在线，替换旧「async 线程反射调线程不安全的 `Bukkit.getOnlinePlayers()` / `getTPS()`」；proxy 后端可达性 TCP 探测慢刷缓存、1s 采样只读缓存不被阻塞。控制面接收 / 入库端与 `/dashboard`·`/service-analysis` 接真为 FR-144 控制面半边，另行交付。

## 0.24.0（2026-07-11）

### 新增
- 管理台登录鉴权（FR-179）：第二版管理台 `apps/web` 建立完整登录鉴权闭环，作为 P3-P10 全站接真的前置。登录页 `/login` 接真——真实 `POST /admin/v1/auth/login`，成功把令牌存 localStorage（持久，刷新恢复登录态）、回跳来访页或首页，失败内联展示后端脱敏文案（ADR-0057）；登录页视觉沿用阶段 A 拍板 mockup，仅换提交行为。所有 `/admin/*` 请求统一注入 `Authorization: Bearer <令牌>`（四处重复的请求封装收敛为集群域单一实现，鉴权注入与 401 行为一致）；任意 `/admin/*` 遇 `401` 即清令牌 + 跳 `/login`（后端无 refresh，不自动续期）。受保护路由加路由守卫——无令牌跳登录并记住来访路径、登录后回跳；**demo 模式（FR-159）免登录**，守卫放行、演示门控不回归。页眉操作人区新增登出入口——`POST /admin/v1/auth/logout`（记审计）+ 清本地令牌 → `/login`。单 admin，不含 API-key 登录 / RBAC / 记住我 / 2FA。

### 变更
- 真后端 Playwright E2E 套件（`smoke` / `apikeys-crud` / `cluster-fr155`）迁移到内嵌 `apps/web` 形状：登录改走真实 `/login`（`loginRealAdmin`），页面对象与 heading 对齐 `apps/web` i18n；真后端另立 `web/e2e/real/pages.ts`，与假后端共享 `shared/pages.ts` 隔离，收口 FR-155 切内嵌前端时遗留的真后端套件错配。

## 0.23.0（2026-07-11）

### 新增
- 集群管理页接真数据面（FR-155）：`/servers`、`/zones`、`/namespaces` 三页从演示 mock 接入真实 v2 控制面 API——注册确认 / 身份绑定 / 区服分配 / namespace 信任 / zone-tree 结构树 / 换区工单 / 排空 / 默认入口。后端补齐缺口端点：`GET /admin/v2/zone-tree`（BC 集群 → 大区 → 小区 + 未分配计数，一次拉四表拼树）、`GET /admin/v2/agent-identities/{identityId}`（单条身份详情附换区预填）、`POST /admin/v2/server-rezones`（换区工单：已分配服解绑清归属 + 写预填 + 身份重入 pending，单事务原子，**禁后台直接改派**）、`PUT /admin/v2/servers/{serverId}/draining`、`PUT /admin/v2/servers/{id}/default-entry`（未分配 → 409）；`GET /admin/v2/servers` 改返富化视图（camelCase + 归属名 / 默认入口 / 在线摘要），`POST /admin/v2/server-assignments` 响应改 `{results}`，`GET /admin/v2/namespaces`、`GET /admin/v2/namespace-trusts` 补计数 / 双方名摘要，`approve` 放开换区重确认按预填 / 指定目标落区或暂不分配。写操作单事务原子 + 审计。经真 MySQL 集成、Go `-tags=e2e` 换区→draining 链路、Playwright 真后端三页链路三重验证。
  > 接真前置：`apps/web` 管理台登录 / 鉴权（`Authorization: Bearer` 注入）尚未建（单立 FR-179），控制面 `adminAuthMiddleware` 要求令牌——本版交付**接真数据面**，浏览器真机直用待 FR-179 落地。

### 变更
- 前端响应契约类型独立成 `packages/contracts`（`@beacon/contracts`，纯 type-only、无运行时依赖）：`apps/web` 生产代码不再在类型层依赖演示 mock 包 `@beacon/devmock`，`import type` 一律改指向 contracts；devmock 反向依赖 contracts，其 handler 仍以 `satisfies XxxResponse` 锚定契约防漂移。纯类型搬迁、零行为变更，演示 mock 构建隔离不变（ADR-0062）。

### 修复
- 修复 `SheetOverlay` 未用 `forwardRef` 导致的 ref 警告。

## 0.22.0（2026-07-10）

### 新增
- P2 全量 mock 管理台（FR-172）：`apps/web` 第二版管理台按 `docs/UX.md` §2 落地全部 17 个页面的可点击、可演示 mock——运维总览、集群（服务器 / 区服分配 / 拓扑）、可观测（服务分析 / 命令观测 / 审计 / 告警事件）、交付（文件资产 / 配置中心 / 变更单 / 交付历史）、系统（运维设置 / 控制面健康 / 版本与更新 / 密钥 / namespace）。页面数据形状只依赖 `docs/API.md` 第二版契约草案，不接真后端；写操作（注册确认 / 区服分配 / 变更单灰度推进 / 整单回滚 / 密钥轮换 / 信任收回等）走 mock 内存闭环，操作后状态即时可见。
- P2 「交付」大分类 IA（FR-170）：侧栏在集群、可观测、系统之外新增「交付」大域，挂载文件资产、配置中心、变更单、交付历史四页，明确「看 / 改 / 发 / 溯」职责边界；全站导航按 UX.md §2 顶层总览 + 四大域重构。
- P2 演示模式（FR-159）：前端产物内置 `@beacon/devmock` 全域 MSW handlers 与四态数据集（空态 / 常规 / 超大量 1000+ 子服 / 异常），页眉常驻「演示模式」徽标与场景切换器，切换即全量刷新页面数据，无需后端即可演示与评审全站运维链路。
- 管理台设计语言（FR-172 评审门迭代）：`@beacon/ui` 固化明亮现代 SaaS 视觉（靛蓝品牌、四级墨阶、双层软阴影、状态药丸、高密度表格），全站 17 页统一交互定稿模式——详情一律非模态侧面板（不遮罩 / 不模糊 / 不顶动布局）、列表主从 + 吸顶筛选 + 行内前置关键信息 + 列表自区滚与吸底分页；模态仅保留创建与高风险确认。
- 交付引导（FR-172 评审门迭代）：变更单新增「引导创建」五步向导（选交付内容 → 选黄金模板源扫差异 → 挂配置变更 → 交付范围与批次编排 → 影响预览与提交），配置与范围支持搜索、多选、Shift 连选、全选反选，批次编排窗口支持推荐批次与自定义并校验总和；文件差异与配置变更均可展开预览内容（新增 / 修改行级 diff / 删除）。变更单详情与交付历史复用同一套变更内容预览与编排预览控件，覆盖影响范围、灰度批次手动推进、观察窗、进度时间线（可视化 / 详细双模式）与整单回滚追溯。
- 集群拓扑可视化（FR-172 评审门迭代）：`/topology` 采用放射网络拓扑画法（代理节点放射连小区聚合节点、大区淡色分区、节点健康着色、异常链路红色加粗并直标失败率、数据流动画），画布支持滚轮缩放与拖拽平移、「适应视图」为 100% 基准；超大量场景按小区 → 大区两级聚合并明示截断，实测 1200 台规模流畅无卡死。

### 修复
- 修复内容区超出可视宽度时右侧内容被裁切、无法查看的问题：改为整体等比缩小到刚好放下，100% 浏览器缩放下只保留纵向滚动。
- 修复 Tailwind 内容扫描未覆盖 `packages/ui/src`，导致组件内独有工具类（复合变体 / 任意值阴影 / 模态遮罩底色等）静默不生成、质感失真的问题。
- 修复模态框内滚动容器裁切卡片左侧阴影的问题（`overflow-y-auto` 会连带裁切横向溢出）。
- 修复演示模式下请求未被 mock 拦截时落到 SPA 返回 HTML、被当作 JSON 解析而崩溃的问题。
- 修复演示 mock 未与生产构建隔离的问题：门控收敛到 `isDemoMode()`（dev 与 `vite build --mode demo` 开启），常规发布构建不注册 Service Worker、不产出 `mockServiceWorker.js`、mock handlers 与 msw 运行时不进入产物，避免拦截真实 `/admin/*` 使控制面后端不可达。
- 界面文案 `namespace` 统一改为「命名空间」；全站残余原生 `<select>` 替换为组件库 `Select`。

## 0.21.0（2026-07-07）

### 新增
- P1 v2 控制面基础闭环：新增 agent `identity.yml` 首启生成 / 损坏 fail-closed、v2 注册 pending→approve→active 确认流、namespace token 哈希与 trust 快照、区服权威表（namespace_trust/env/bc_cluster/region/zone/server/agent_identity）迁移、admin v2 身份迁移与未分配 server 首次分配端点；agent v2 active 后继续衔接 legacy 数据面注册，保持既有配置 / 心跳链路可用。
- P1 v2 真机 Bungee smoke/E2E：新增 `go test -tags=e2e ./apps/server/test/e2e/p1v2`，在真实 BungeeCord 目录验证 `identity.yml` 首启、pending→approve→active、legacy v1 online 衔接、approve 后未分配 server、首次分配到 BC 集群、重启身份持久与损坏身份 fail-closed。
- P1 monorepo 根级前端工作区：新增根级 `pnpm-workspace.yaml`、`turbo.json` 与根 `package.json`，并把 `@beacon/ui` 与 UI 控件博物馆提升到 `packages/ui`、`apps/ui-wiki`；新增根级 `scripts/check-ui-wiki-coverage.mjs`，校验 ui-wiki 覆盖全部 UI 包导出。
- P1 第二版前端基建包：新增 `packages/devmock`、`packages/eslint-config`、`packages/typescript-config`，`packages/devmock` 提供 MSW handlers 与浏览器 worker 启动入口，`apps/web` 使用 TanStack Query 承载服务器状态、Zustand 承载客户端 shell 状态，根级 `pnpm run lint` 通过 Turborepo 覆盖第二版前端工作区的 strict typed ESLint。
- P1 Go 静态检查档位提升：`.golangci.yml` 切到 `default: all` 基线，集中声明 Legacy / 主观格式 / 不适用栈的禁用清单，`golangci-lint run` 作为 CI 与本地 Go linter 真源。
- P1 monorepo `apps/agent` 迁移：把 Kotlin/TabooLib agent 从仓库根 `agent/` 迁入 `apps/agent/`，同步 Gradle 版本读取、Makefile、CI、E2E harness 与运维文档中的路径。
- P1 monorepo `apps/server` 迁移：把 Go 控制面入口与 `internal/` 分层迁入 `apps/server/`，同步控制面构建入口、版本注入路径、Dockerfile、Release/E2E workflow 与 Go E2E 包路径。

### 修复
- 修复未装配 v2 控制面处理器时错误 agent token 触发空指针 panic 的问题，legacy agent 数据面仍按预期返回 401。
- 修复可逆操作账目在 MySQL 8 严格模式下把未撤回时间写成零值时间的问题，未撤回记录改以 NULL 表示。
- 修复撤回旧发布与同对象新发布并发竞争时 MySQL deadlock 原样透出的问题，事务回滚后按账目最终状态返回已覆盖结果。
- 修复 Windows 本地 `make package` 把 `mkdir -p` 误当目录名的问题，打包目录创建、复制、清理与 Gradle 调用改为平台分支命令。

## 0.20.0（2026-07-07）

> 第二版起点：本版为纯文档发布——第二版规格基线全部冻结，无运行时代码变更。此后按 [docs/ROADMAP.md](docs/ROADMAP.md) 版本线推进：工程化基建（0.21.x）→ 全量 mock 管理台（0.22.x）→ 后端按域接真（0.23.x-0.29.x）→ RC（0.30.x）→ 1.0.0。

### 新增
- 第二版 PRD 基线（[docs/PRD.md](docs/PRD.md)）：集群调度中间件控制面定位、核心约束（namespace 强隔离 / 首次接入人工确认 / 业务插件只走本机 agent-api / payload 查看填原因）、FR-138~FR-176 共 35 条功能需求与阶段验收表。
- 第二版路线图真源（[docs/ROADMAP.md](docs/ROADMAP.md)）：0.20.x → 1.0.0 版本线、阶段目标与退出条件、规格清单。
- 前端交互真源（[docs/UX.md](docs/UX.md)）与 mockup 评审门规则（`.claude/rules/ux-spec.md`）：导航四大域信息架构、页面唯一职责、全局交互契约；新页面 / 结构性大改先过 mock 评审拍板。
- 九份第二版域规格（`docs/specs/v2-*.md`）：agent 身份、namespace 隔离、区服权威（含全仓建表约定）、采样健康调度、连接消息存储、热冷归档、配置中心、文件资产、交付编排（变更单统一灰度生效）。
- 第二版 REST 契约草案（[docs/API.md](docs/API.md)）：跨域通用约定（权威）+ 按域 126 端点索引 + 契约治理规则（草案冻结、破坏性变更走新 ADR）。
- ADR-0060（monorepo 工作区布局与第二版前端栈：pnpm + Turborepo + apps / packages，Vite / React Router / TanStack Query / Zustand / react-i18next / MSW）、ADR-0061（静态检查最严档三线：TS strictTypeChecked / Go golangci 全量启用档 / Kotlin detekt 全规则）。

### 变更
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) 重写为第二版架构真源：控制面 / 数据面硬边界、monorepo 目标布局、领域模型、热冷双库与日期分表、通信三分面、mock 先行前端架构、阶段映射。
- 原 REST 契约整体归入 [docs/API.md](docs/API.md) 的 Legacy 维护态章节（正文不动，随各域接真被 v2 契约取代）。
- Legacy（v0.1.0 - v0.19.x）冻结策略落文档：旧功能需求、旧页面原型不再驱动开发，需要的能力在第二版重新立项、重写规格、重新验收。

## 0.19.0（2026-07-07）

> Legacy（第一版）收尾版：本版为 v0.1.0 起第一版探索期的最后一个功能版本；自下一版（0.20.x）起进入第二版路线（见 [docs/ROADMAP.md](docs/ROADMAP.md)），第一版功能进入维护态冻结。

### 新增
- 管理台中间件高密度运维视觉重构（FR-137）：按已确认的简洁中间件后台方向收口 `/dashboard`、`/file-sync`、`/servers`、`/zones`、`/topology` 五页。可观测看板改为 KPI 矩阵 + 集群健康矩阵 / 实时任务 / 最近异常 + 服务器明细表；文件同步中心改为 5 步向导（源与目录 → 目标范围 → 灰度策略 → 安全检查 → 预览与启动），最后一步先通过 `create + plan` 展示源清单、目标集合、批次、熔断参数与风险摘要，确认后才允许启动；任务详情响应同步补 `sourceReady` / `sourceFileCount` / `sourceTotalBytes` / `batches`，用于刷新后恢复规划预览与批次进度。服务器页固定为摘要 / 筛选 / 密表 + 右侧明细，行点击只切详情；服务器详情改为宽模态框，补「概览 / 健康 / 变更历史 / agent 日志 / 文件浏览 / 命令记录」六区块，文件浏览和命令记录复用既有真实端点；排空 / 取消排空 / 取消下线 / 强制重同步改为二次确认后提交，重同步成功提示命令 ID，并补 resync + browse + commands 的服务器页后端集成回归用例。区分配改为指标卡 + 筛选工具条 + 区树 / 容量矩阵 / 风险详情 / 最近指派记录；集群拓扑改为指标卡 + 图层列表 / 分层拓扑画布 / 节点诊断 / 异常链路表。全程不新增依赖；本轮不包含目标端 dry-run 扫描协议或文件级差异分页接口。
- 管理台通用 UI 组件包与控件博物馆（FR-134~FR-136，见 [ADR-0059](docs/adr/0059-internal-ui-package-and-component-museum.md)）：新增内部包 `web/packages/ui`，承载 shadcn 基元与通用展示组件；主后台 Web 改为通过 `@beacon/ui` 消费，`Layout` / `SystemHeader` / `CommandPalette` / `EnvSelector` / `useMessage` 等业务壳组件继续留在主应用。新增独立开发期 wiki 子项目 `web/apps/ui-wiki`，展示 UI 包公开导出的组件 / variants / sizes / states，不注册到主后台生产路由；新增 `scripts/check-ui-wiki-coverage.mjs` 校验 wiki 覆盖全部 UI 包导出，并补 `web/README.md` 说明导入规范、wiki 命令与新增控件展示约束。
- 顶栏醒目标记演示模式（mock 假后端）（`web/src/components/SystemHeader.tsx`）：演示模式（登录页「演示模式」入口或构建期 `VITE_USE_MOCK`）下，所有数据是浏览器内存里的假数据、非真实控制面，但此前界面与真后端几乎无差别，极易把假数据误当真后端排查（例：以为「配置中心拉不到数据」是真后端坏了，实则在 mock 演示的空环境）。修复体验：`isMockEnabled()` 为真时在顶栏「已连接」药丸后显示橙色「演示模式」徽章（脉冲点 + 悬浮说明「数据为假、刷新即重置」），一眼区分假数据 / 真后端。双面板工作台此前所有写操作（新建 / 反向抓取 / 下发发布 / 删除）均为纯前端 mock toast（FR-114 原型留桩），仅读链路（受管树 `listFiles` / 服务器树 `browse` / 同步队列 / 操作日志）接真后端。本批把写操作全部接到既有真实端点——① 新建配置 → `createFile`（覆盖层由当前 scope chip 推导，path 相对 plugins/ 根、自动去 `plugins/` 前缀防树内双层）；② 反向抓取 → `createScanTask` 建受管任务 + 审核浮层轮询真扫描清单 + `submitReverseFetchTask` 提交选定 + 冲突逐文件 `conflictDiff`/`resolveConflicts`（复用 FR-58~60）；③ 发布选中 → `getFile`+`publishFile` 触发区内在线服秒级热更（复用 FR-2）；④ 删除 → `deleteFile`；写成功统一失效 `wb-managed-tree`/`wb-sync-queue` 重拉真相，mutation `onError` 脱敏 toast（复用 FR-122）。同步队列行名由 `resultDetail` 原始 JSON 改类型友好中文标签（反向抓取 / 浏览文件 / 热更下发 @ 实例）。导入到组留 P2 待接。新增 `WbCreateFileDialog`、改 `IngestReviewOverlay`（轮询扫描 + 新 onConfirm 提交契约 + 扫描/提交态）、`useWorkbenchData`（队列友好标签 + server 选项带 group + 扫描轮询 refetchInterval），补 / 改 vitest。真机：新建端到端过、反抓 `createScanTask` → agent 真扫 28 文件回传 pending-review 过（ingest / 热更后半程需稳定 agent）。
- 页眉视觉调整（FR-126，增强 FR-121/123 品牌区，纯前端，mockup 经用户确认）：① 品牌区 logo 放大（`size-5`→`size-7`）+「Beacon」名放大（`text-base`）置于 logo 右；② 控制面版本徽章从品牌区移到顶栏状态条「已连接」连接药丸之后（仍可点进版本页 + 有更新红点），品牌区不再含版本；版本徽章随状态条常驻（不再随侧栏折叠隐藏）。
- 网络代理连通测试（FR-124）：「版本与更新 → 高级设置 → 网络代理」加「测试连通」按钮——后端 `GET /admin/v1/system/proxy-test` 用已保存的 `update.proxy-url` 构造出站 client 发一个轻量 GitHub release 请求，连通且 2xx → `{ok:true}`、失败 → `{ok:false, message:<脱敏原因>}`（不泄露代理账密）；前端行内 toast 回显「可连通 / 测试失败：原因」（有未保存改动时禁用、提示先保存——测的是已保存值）。让运维配代理后即时验证能否连通 GitHub，而非等更新时才发现卡住。注：在线更新仅用显式 `update.proxy-url`、**不读系统 `*_PROXY` 环境变量**（[ADR-0047](docs/adr/0047-update-outbound-proxy-and-secret-redaction.md) 既定决策）——proxy 提示文案已补此说明。
- 在线更新下载取消（FR-125，依赖 fix-b 可取消 context）：更新下载进行中加「停止」按钮——后端 `POST /admin/v1/system/update/cancel` 取消异步 apply 的可取消 context（中断下载）；核心把 `ctx.Canceled` 的下载失败按**已取消**处理（进度回 `idle` 非 `failed`、记 `system.update-cancel` 审计、清临时文件），留干净可重试态；前端 `VersionUpdatePage` 下载进行中显「停止」按钮，点击 `cancelUpdate` → 后端中断 + 回到可重试态。让运维卡住时能主动中断、不必杀进程。补核心取消单测（`ctx.Canceled`→idle+cancel 审计）+ 前端停止按钮用例。
- 品牌标识 + 动态页标题（FR-123，纯前端 + 静态资源）：① 新增灯塔/信标光束矢量 SVG logo（`web/public/logo.svg`，靛蓝品牌色）；② 整宽顶栏品牌区改 **logo + 「Beacon」+ 版本号**（移除原连接小灯 FR-78，连接态仍由顶栏「已连接」药丸显示）；③ 浏览器标签图标（favicon）设为该 logo（`web/index.html` 加 `<link rel="icon">`，浏览器缓存）；④ 浏览器标签标题改动态 **「<当前页名> - Beacon」**（页名取导航叶子名、先精确后前缀匹配使子路由归父页，登录页「登录 - Beacon」、未知路由回退「Beacon」；新增 `useDocumentTitle` hook）。
- 全局错误脱敏展示（FR-122，见 [ADR-0057](docs/adr/0057-surface-desensitized-errors.md) 与 [.claude/rules/error-surfacing.md](.claude/rules/error-surfacing.md)）：此前后端 `render.WriteError` 对非预期内部错误**一律对外返回笼统「内部错误」、真因只进日志**，运维在前端看不到失败原因、问题被静默隐藏。改为反转姿态——**操作出错时把脱敏后的真实原因展示到前端**：① 新增叶子包 `internal/redact.Desensitize` 打码凭据类敏感片段（URL 里 `user:pass@` 密码段、`token=`/`password=`/`secret=`/`pwd=`/`api-key=` 键值、`Bearer`/`Basic` 令牌），内网地址 / 主机名 / 路径等运维上下文**不打码**（非凭据、是定位关键）；② `render.WriteError` 对内部错误返回 `redact.Desensitize(err)` 真因（仍记完整日志 + `traceId` 可对账）；③ 前端 react-query `MutationCache` 全局兜底 onError——未自带 `onError` 的写操作失败也 toast 出该脱敏错误，杜绝静默失败。配套新增防漂移规则 `.claude/rules/error-surfacing.md`、同步 `docs/API.md` 错误响应描述。

### 修复
- agent filesync 遗留静态检查违例（`FileSyncPathGuard` ReturnCount 超限、`FileSyncBackupManager` 函数签名格式），agent gradle build 恢复全绿。
- 区分配页仍与设计稿交互不一致（`web/src/pages/ZonesPage.tsx`）：1000+ 子服时区树 / 详情会把页面撑长，中间容量矩阵还保留“操作”列，必须点行尾按钮才切详情。修复：区树、容量矩阵、分配详情三块改为视口内滚动列表；容量矩阵移除“操作”列，点击整行或键盘 Enter/Space 直接切换右侧详情，保持一屏高密度运维布局。
- 配置中心服务器面板「只有 plugins、点不进去」（`web/src/pages/configs-workbench/useWorkbenchData.ts`）：`useServerTree` 调浏览端点 `op=tree` 时未带 `maxDepth`，而后端不带 maxDepth 时只回根节点（`children` 空 + `truncated`），故右侧服务器文件树恒只显示一个空 plugins 根、无法展开看真实文件。修复：浏览改带 `maxDepth=4`（覆盖 plugins/插件/子目录/文件常见深度，更深由 agent 硬上限收口），服务器树即返回完整子树（实测 s1-1 返回 47 节点、各插件目录与 jar 齐全）。
- 配置中心在「全部环境」下拉不到配置、新建报「参数错误」（`web/src/pages/ConfigWorkbenchPage.tsx`）：全局环境选择器含「全部环境」选项（namespace 空串），而配置工作台按**单一环境**管理配置——空环境下受管树查询被 `enabled:!!namespace` 禁用故左面板恒空（看似「拉不到配置文件」），且新建 / 抓取等写操作把空 namespace 发给后端被 400「参数错误」（看似「无法新建 / 编辑」）。全新用户 / 清了 localStorage 环境即落到空环境，正中此坑。修复：工作台在 namespace 为空时改显明确引导态「请先在右上角选择一个具体环境（如 prod / test）」并隐藏主操作按钮（新建 / 反向抓取 / 导入），不再渲染会静默失败的空面板；选择具体环境后恢复正常双面板。
- 演示模式（mock 假后端）配置中心在 test 环境拉不到受管配置、看似无效（`web/src/api/mock/data.ts`）：mock 仅为 `prod` 环境 seed 了受管文件，而演示默认落在 `test` 环境（mock 有 test-01 服务器却无 test 受管配置），故配置中心左面板（受管配置）恒空、误以为「拉不到配置文件 / 无法编辑」（实际新建 / 抓取等写操作正常）。修复：为 `test` 环境补 seed 受管配置（Essentials/WorldGuard 等，path 按真后端约定相对 plugins/ 根、不带前缀避免树内双层），使演示模式两环境配置中心开箱即有内容。
- 配置工作台「发布选中」影响面恒 0 台、发布按钮禁用（FR-128 发布路径修复，`PublishPanel` / `ConfigWorkbenchPage` / `useWorkbenchData` / `ManagedNode`）：发布面板用默认 `group=空` 查影响面端点，后端 `400 INVALID_PARAM` → 受影响在线服恒 0 台 → 「发布并热推」按钮被禁用、组级受管文件永远发不出去。根因：受管树节点丢了文件的真实 `scopeLevel`/`group`，发布面板无从按真实覆盖层算影响面。修复：`ManagedNode` 保留后端原始 `scopeLevel`/`group`/`scopeTarget`，工作台取首个选中文件的真实覆盖层 + 大区透传给 `PublishPanel` → 影响面按真实 scope 算（如组 area1 → lobby-2/s1-1 共 2 台）。真机验：组级文件发布面板正确显「热推到 2 台」+ 发布成功（版本 v1→v2）。
- 全新集群无法创建首个区（`web/src/pages/ZonesPage.tsx`）：「区分配 → 新增 区 / 指派」对话框的「小区」字段校验闸要求其值须落在 API 拉来的候选内、且 Combobox `allowCustom={false}`，但全新集群尚无任何区、候选恒空，导致「指派首个 server 即创建该区」的首个区永远建不出来（提交报「非法值」）。修复：小区是**待新建的区名**、应允许候选外新值——校验闸去掉对小区的「须在候选内」限制（仅环境 / serverId / 大区仍严格校验防越界提交），「小区」Combobox 改 `allowCustom`。
- 更新中切到别的页进度丢 + 重复点击更新（fix-c / fix-d，`web/src/pages/VersionUpdatePage.tsx`）：`applying` 是页面本地态、离开即丢（后端异步其实在跑），切走再回来看不到进度、且可能重复触发。修复：进行中态改从**后端进度派生**——`inProgress = applying（本会话）|| 后端 phase ∈ {checking/downloading/verifying/staging/ready-restart}`，进度区显示、进度轮询、按钮禁用、「停止」按钮均据 `inProgress`，故切走再回来仍持续看到进度；「立即更新」按钮在 `inProgress` 时禁用、`handleConfirm*` 进行中直接忽略（防重复触发，后端 `409 UPDATE_IN_PROGRESS` 为最终兜底）。
- Ctrl+C / 关停关不掉 beacon + 异步下载不随关停取消（fix-b，`cmd/beacon/main.go` / `internal/service/update_service.go`）：根因——① 异步在线更新下载（fix-1）用 `context.Background()`，与进程信号 ctx 脱钩，Ctrl+C 时下载不取消、脱离生命周期；② HTTP `srv` 未设 `BaseContext`，SSE / 长轮询等长连接不随关停取消，`srv.Shutdown` 干等到 35s 超时才返回（"关不掉"观感）。修复：① `srv.BaseContext` 设为进程信号 ctx——Ctrl+C / SIGTERM 时取消所有在途请求，长连接据 `r.Context()` 即时退出、连接 drain，Shutdown 不再干等；② 异步 apply 改用派生自信号 ctx 的可取消 context（关停即取消下载）+ 存 cancel 供手动取消（`CancelApply`，FR-125 复用）。补 `CancelApply` 取消进行中下载的单测（含 race）。
- 在线更新判新方向反——dev 构建被提示「更新回」同基线正式版（fix-a，`internal/update/semver.go`）：当前运行滚动 dev 构建（如 `0.18.0-dev.8.g…`，是 v0.18.0 之后 N 个提交=更新的代码），正式版渠道却提示「可更新到 v0.18.0」——把更旧的同基线正式版当更新推。根因：`IsNewer` 在「同基线 + 一正式一 dev」分支无条件 `return true`、不分方向。按 [ADR-0056](docs/adr/0056-rolling-prerelease-dev-distance-version.md) 语义 `dev.<N>` 是基线后 N 个提交，故改为按方向判（`return rem.isPre`）：远端是 dev（当前正式）→ dev 更新 → 提示；远端是同基线正式版（当前 dev）→ 正式是更旧基线 → 不提示。补 semver 单测（dev→同基线正式 = 不更新、真机 `0.18.0-dev.8`→`0.18.0` = 不更新）。
- 在线更新点击「立即更新并重启」无反应、失败无提示（fix-1，见 [.claude/rules/error-surfacing.md](.claude/rules/error-surfacing.md)）：根因——后端 `ApplyUpdate` 在 HTTP 请求内**同步**跑整段下载（202 要等下载完才返回），前端 `await triggerUpdate()` 之后才进 applying 态，故下载期无反馈、进度不轮询；且长阻塞请求被浏览器 / 代理取消导致下载 `context canceled`。修复：① 后端 `UpdateService.Apply` 改**异步**——受理即返回，下载 / 校验 / 落位 / 重启在后台 goroutine 内用**非请求 `context.Background()`** 跑（与请求生命周期解耦、不再被取消），并发守卫（已有更新进行中再触发 → `409 UPDATE_IN_PROGRESS`）；② 失败原因写入进度态，状态端点 `error` 字段**脱敏后**（复用 FR-122 `redact`）返回，前端轮询展示；③ 前端点击即进 applying 态（即时反馈 + 启动进度轮询），失败后保留进度区显原因、按钮经 `!failed` 重新启用以便重试、失败即停轮询不空转。
- 密集卡片 / 控件窄屏挤压裁切（fix-B，`PageHeader` / 配置工作台）：窄宽度下第二层页头标题（如「配置中心」）、配置工作台面板标题（「受管配置」等）被 flex 挤到内容宽以下、CJK 文本逐字竖排。① `PageHeader`：标题加 `shrink-0` + `whitespace-nowrap` 不再被挤压，副标题次要项窄屏隐藏（`lg` 显），头带 `min-w-0` + `overflow-hidden`。② 配置工作台：双面板行改 `overflow-x-auto`、每个面板设 `min-w-[320px]`，低于阈值整行横向滚动而非把内容挤成竖排；面板标题改 `truncate` 省略、图标 / chip 不收缩。
- 顶部状态条窄屏裁切（fix-A，`SystemHeader`）：整宽顶栏固定高 `h-10` + 状态条外层 `flex-wrap`，窄屏内容换行后被固定高裁掉（控制面状态 / 连接药丸 / 运行·在线被切在顶边）。改为 `flex-nowrap` + `min-w-0` 不换行，并对次要项做断点渐进收窄——标题（`xl` 显）、运行·在线（`lg` 显）、搜索文案 + 快捷键提示（`lg` 显，仅留搜索图标）窄屏自动收起；连接药丸 + 主题 / 大屏 / 账户头像始终显示，不裁切。

### 变更
- 页眉与侧栏布局重构（FR-121，增强已交付布局 FR-92/93/ADR-0048，纯前端）：① 整宽顶栏品牌区 **单击**跳「可观测看板」（保留）、**双击**切换侧栏折叠/展开（单击延迟 ~200ms 判定、双击取消单击跳转防误触）；控制面版本徽章从状态条移到 logo 右侧（抽为独立 `VersionBadge` 组件，仍可点进「版本与更新」页 + 有更新红点，FR-100）。② 当前操作人 + 登出从侧栏底部移到顶栏右上角——首字母头像 + 下拉（操作人全名 + 登出，新增 `OperatorMenu` 组件，登出逻辑随之内聚）。③ 侧栏底部去操作人块，改放「开源协议」链接（新标签打开仓库 LICENSE）+ 折叠/展开按钮。`SystemHeader` 去版本徽章、右上角加账户菜单。

## 0.18.0（2026-06-28）

### 变更
- 控制面更新改单进程二进制自替换 + 自动回滚，移除 launcher 监督进程（FR-119，见 [ADR-0053](docs/adr/0053-single-binary-self-replace.md)，取代 [ADR-0045](docs/adr/0045-builtin-launcher-supervisor.md) + 部分取代 [ADR-0044](docs/adr/0044-control-plane-online-self-update.md) 决策 5/6/7）：删除独立第二二进制 `beacon-launcher`（`cmd/beacon-launcher`）与退出码协议（`internal/exitcode`），改为**主进程单进程自我替换**——在线更新下载校验落位 `beacon.new` 后优雅关停释放端口 → rename 让位三步（`beacon`→`beacon.old`、`beacon.new`→`beacon`）→ spawn 新进程 → 旧进程退出。Windows 允许 rename 运行中的 `.exe`（证伪原 ADR「主进程自换必败」前提），无需第三方监督进程换文件；下载临时文件与运行二进制同目录同卷，全程 rename 原子。新增 launcher 原本不具备的**自动回滚**：换版成功后写 sentinel 标记，新版启动早期自检——稳定运行过验证期（10s）或收到正常关停信号即确认成功（删 sentinel + `.old`），换版后反复起不来（启动计数达阈值 3）则在 `main` 启动早期自动 rename 回退 `.old` 并重启旧版、闭合崩溃循环。进程崩溃的自动重启改交外部监督（docker `restart` / systemd `Restart=`，`docs/OPERATIONS.md` 补推荐部署）；`Makefile`/`Dockerfile`/CI `_build-release.yml` 去 launcher 产物、Docker `ENTRYPOINT` 回 `beacon`。**手动回滚 API + 前端按钮属 FR-120**。真机（Win+Linux）真换版与「起不来自动回退」待验。
- 控制面更新支持手动回滚到上一版本（FR-120，见 [ADR-0053](docs/adr/0053-single-binary-self-replace.md)）：新增 `POST /admin/v1/system/rollback`（无 `.old` 备份 → `409 NO_ROLLBACK_AVAILABLE`、readonly → 403、审计 `system.update-rollback`）+ 状态端点 `GET /system/update` 增 `rollbackAvailable` 字段；前端「版本与更新」页加「回滚到上一版本」按钮（仅有 `.old` 时显示）+ 二次确认 + 重连回显。回退复用 FR-119 的 `.old` 备份：主进程优雅关停 → rename 回退（当前 → `.failed`、`.old` → 运行路径）→ spawn 旧版重启。与 FR-119 自动回滚互补（自动=崩溃循环兜底，手动=主动退回）。真机回滚待验。
- 滚动预发布版本号改 `<基线>-dev.<提交距离>.g<sha>`、判新改「基线比较 + 提交距离序号」（见 [ADR-0056](docs/adr/0056-rolling-prerelease-dev-distance-version.md)，取代 [ADR-0055](docs/adr/0055-rolling-prerelease-dev-sha-version.md) 全部、[ADR-0054](docs/adr/0054-rolling-prerelease-version-ci-computed.md) 基线 minor+1）：纯 `X.Y.Z` 滚动预发布在开发周期内恒定，真机一次更新后检测不到后续 push、无法反复验证在线更新。严格对齐姊妹项目 JianVideo——版本号 = `<最新正式 tag 基线，不 +1>-dev.<提交距离>.g<7 位 sha>`（如 `0.17.0-dev.3.g6b6dd71`），计算收敛到 `scripts/dev-version.sh`（CI 与本地共用）；in-app 判新改「基线比较 + 提交距离序号」，同基线 dev 间比提交距离序号（远端序号大才更新）——每次 push 提交距离 +1 → 真机可反复触发换版 / 回退 / 回滚验证，无新提交不误报、提交距离为 0 时 CI 跳过发布。移动 tag `prerelease` → `dev`，正式渠道不变（仍纯 `X.Y.Z`、tag↔VERSION 校验）。`internal/update/semver.go` 用 `isPre`/`devSeq` 替代 `prerelease` 字段、`IsNewer` 改提交距离序号判定。

### 修复
- CI 发布流程两个 bug（见 [ADR-0054](docs/adr/0054-rolling-prerelease-version-ci-computed.md)，改 `_build-release.yml`/`prerelease.yml`，关键文件经用户明确要求）：**① 滚动预发布版本号停留在已发布正式版号**——原取根 `VERSION`，而 `VERSION` 发布正式版后不递增，导致推 master 的滚动预发布与上一正式版同号、被 `prerelease.yml` 去重跳过 no-op、in-app「同号不提示」永远检测不到；改为 **CI 基于最新正式 release 自算 minor+1**（`releases/latest` → `X.(Y+1).0`、与 `VERSION` 解耦、自动领先），取代 ADR-0052 决策 2。**② Release 不读 CHANGELOG**——原用 `generate_release_notes`（GitHub commit 流水）从不读 `CHANGELOG.md`；改为从 CHANGELOG 提取本版段作 Release 正文（正式版 `## X.Y.Z`、滚动预发布 `## 未发布`），预发布保留警示头。版本号计算抽到单一 `meta` job、各构建/发布步骤共用保证一致。
- 控制面在线更新下载进度百分比恒 0%（`internal/update`）：下载阶段 `downloadBinary` 用 `io.Copy(io.MultiWriter(tmp, hasher), …)` 落盘并算 SHA256，但**全程从不更新进度 `Percent`**，`reset` 归零后再无人写，前端「立即更新」下载阶段进度条始终显示 0% 直到跳下一阶段。给进度态加线程安全 `setPercent`，并在下载 `MultiWriter` 上挂一个旁路计数器 `progressWriter`（本身不落盘，按 已下字节 / `Content-Length` 实时更新百分比、超额封顶 100；`Content-Length` 未知时不更新、不误报）。补 `progressWriter` 单元用例与「下载完成后 `Percent`=100」回归用例。

## 0.17.0（2026-06-27）

### 新增
- 版本与更新页交互完善（FR-118，增强 FR-100/101/108，纯前端，无后端 / agent 改动）：① **「立即检查」从第二层页眉主操作槽下移到页面正文**（紧挨「版本信息」分区的状态行，便于在版本/更新上下文里直接检查），第二层页眉只保留「立即更新」；全局顶栏 `SystemHeader` 版本徽章 + 红点（FR-100）保留不动。② **「立即更新」走完给明确成功 / 失败裁决**——更新流程结束后一次性 toast：成功（重连边沿）=「已更新到 vX，控制面已重连」、失败（进度 `phase=failed`）=「更新失败：<原因>」；该版本 release 内容在更新过程中仍可见（`releaseNotes` 安全渲染，不回归 FR-101 二次确认 / 进度 / 重连）。③ **切换更新渠道后回显重检结果**——切渠道由原来只提示「正在按新渠道重新检查…」补上重检**裁决**：发现更新（「已切到 X 渠道，发现新版本 vY」）/ 未发现更新（「当前已是最新版本」）/ 检查失败（「检查更新失败…」）。`zh-CN.ts` 补 `updateModal.updateSucceeded/updateFailed` 与 `versionUpdate.recheckHasUpdate/recheckUpToDate/recheckFailed`。**②③ 真链路（真实下载换版重连 / 真渠道 release）依赖 FR-117 发出的 Release，本地以 mock 验 UI 交互，待 push + Release 后真机端到端验。**
- CI 推 master 自动发滚动预发布 + in-app 更新两渠道按版本号判新（FR-117，CI + 控制面，见 [ADR-0052](docs/adr/0052-rolling-prerelease-channel.md)，取代 [ADR-0046](docs/adr/0046-rc-prerelease-channel.md) 的 rc / 不滚动决策）：渠道收敛为 **正式版（stable）/ 滚动预发布（prerelease）两条**（去 rc）。**CI**——`prerelease.yml` 由 rc-tag 触发改为 **master push 触发**，调用 `_build-release.yml`（新增 `rolling`/`rolling-tag` 入参）以固定移动 tag `prerelease` force-update **覆盖发布同一个** prerelease Release（`prerelease=true`、只留最新一份、5 平台二进制 + launcher + 双端 jar + `SHA256SUMS.txt`），版本取根 `VERSION`、Release 标题 `v<VERSION>`、不参与 tag↔VERSION 校验；`release.yml`（无后缀正式 tag → stable）行为不变。**in-app 更新**——`update.channel` 枚举改 `stable`/`prerelease`；判新改为**语义版本号 `X.Y.Z` 比较**（渠道版 > 运行版才提示、同号不提示、跨号才提示），渠道区分仍用 GitHub `prerelease` 布尔；滚动预发布版本号取 Release 标题（其 tag 为移动标签 `prerelease`，非语义版本，版本解析 tag 优先、回退 name）；`assetName` 去前导 `v` 与 CI 产物命名同口径。注：「推 master → CI 真发出 / 覆盖滚动 Release、管理台预发布渠道可检」需 push + GitHub Actions 真验，本地不可验。

### 修复
- 全局顶栏「运行 / 在线」由两行改一行（`web/src/components/SystemHeader.tsx`）：原 `StatItem` 把「运行 / 在线」标签独占一行、值「运行 X · 在线 N」另起一行，顶栏占两行偏高；去掉标签行，只留「运行 X · 在线 N」一行（移除已无引用的 `StatItem` 组件与 `systemHeader.runtime` 标签键）。

## 0.16.0（2026-06-27）

### 新增
- agent 只读交互式文件浏览 + 控制面浏览端点（FR-109 / FR-110，见 [ADR-0049](docs/adr/0049-agent-fs-browse.md)）：agent-core 新增**只读**交互浏览原语（懒列目录 / 读子树 / 读单文件，限 plugins 根 + path traversal 强校验 + 纯只读 + async 不碰 MC 主线程 + 大目录分页 + fail-static，区别于 FR-58 一次性 scan）；控制面新增 admin 只读端点 `GET /admin/v1/instances/{serverId}/browse`，复用 `agent_command` 命令生命周期（FR-104）代理 agent 浏览、`full` 角色 `readonly`→403、触发与结果入审计（`file.browse`，文件内容不入 detail）。是双面板工作台右面板「实时浏览在线服 plugins」的底座；改 agent-core → 双端 jar 重建。
- 侧栏可折叠图标条（管理台打磨）：侧栏与品牌区可折叠为窄图标条（w-14 仅图标 + tooltip）/ 展开（w-56 图标 + 文案），折叠态隐藏品牌文案、分区标题降细分隔线、底部仅留图标按钮；折叠态持久化 localStorage（新增 `web/src/state/ui.ts`，镜像 preferences 订阅者模式），保持 FR-93/ADR-0048 扁平 IA。
- 配置文件真详情多标签编辑器（FR-112，增强 FR-23，依赖 FR-111，见 ADR-0050 决策 3）：`/configs/:id` 从「工作台页内浮层深链」升级为**真子路由**——新增聚焦编辑单个受管文件的真详情页 `web/src/pages/ConfigEditorPage.tsx`，双击工作台文件即进该路由（右键「编辑」仍保留页内浮层做轻量快捷编辑）。保留多标签横切 + Monaco 历史 diff（点历史版本 → 当前 ⟷ 该版本并排）+ 保存确认（FR-67 `ConfigSaveConfirmDialog`：看 diff + 填备注 + 影响面）+ 局部面包屑 / 返回；**保存接既有 `publishFile`（`PUT /admin/v1/files/:id`）真落库**、出新版本（dev 经新增 mock PUT handler 可用）。纯前端、不改后端契约。
- 两层页眉框架 + 环境全局上下文（FR-105，管理台前端布局重设计批1 地基）：把原「全局状态条 + 各页自管 h1」统一为两层骨架——第一层 `SystemHeader` 全局状态条（连接 / 版本 / 运行）保持不变，新增第二层「页面头带」`web/src/components/PageHeader.tsx`（当前页标题 + 计数/副标题槽 + 环境槽 + 主操作槽，单一真源、`usePageHeader` 注入）；`namespace`(环境) 升为前端全局上下文 `web/src/state/environment.ts`（localStorage 持久化、跨页记住、刷新仍在、不调新后端端点），环境范围页页眉显 `EnvSelector`。全 17 个导航页接入、移除重复标题、主操作上提；`navModel` 加 `envScoped` 标记。不含列表页 A+E / 卡片降级 / 页内组织（FR-106/107/108）。
  - 真机打磨（仍属 FR-105，纯前端）：第一层状态条上移为「贯穿整宽顶栏」（左品牌区宽 = 侧栏宽、含连接小灯可点跳看板，右控制面状态条占满），`Layout` 外层改 `flex-col`、`SystemHeader` 只渲染状态条内容（外壳由顶栏统一）、断线横幅放右列内容区顶；两层页眉高度压低至 ~40px（顶栏 / `PageHeader` 均 `h-10`）；内容区「环境」筛选去重——`DashboardPage` / `ServersPage` / `AuditsPage` / `AlertEventsPage` / `ServiceAnalysisPage` / `CommandObservabilityPage` / `ZonesPage` / `TopologyPage` 八页移除页内环境筛选控件 + 本地 namespace state，改读页眉全局环境（`useEnvironment`，纳入 react-query queryKey 驱动切换重查），其它筛选维度（大区/小区/角色/状态/时间窗）保留页内（`Zones` 指派表单的环境写入字段保留；`Topology` 端点必填、全局环境为「全部」时提示在页眉选具体环境）。
- 列表页 A+E 密集控制台范式（FR-106，依赖 FR-105，管理台前端布局重设计批1）：服务器 / 审计 / 告警事件 / 密钥 / 环境五页去卡片化——取消「筛选 Card + 表格 Card」外壳，改为 顶部汇总条 metric（新增纯展示组件 `web/src/components/SummaryStrip.tsx`，关键计数全从已拉前端数据派生、不加新后端）+ 内联吸顶工具栏（chip 紧凑筛选，保留全部既有筛选维度与「查询」）+ 裸密表（去 `<Card>` 外壳、列多横向滚动）；服务器页版本/agent 合一列（`版本 · agent`，不一致沿用 FR-86 黄框）、未分配实例整行浅黄不回归。⋯ 操作菜单 / 5s 轮询 / 点行 Sheet / 各筛选 / 审计导出 csv·json / 密钥·环境新建对话框等行为不回归；主操作仍在第二层页眉。纯前端。
- 卡片降级 + 全站页眉接入收尾（FR-107，依赖 FR-105，纯前端）：落实「卡片降级」原则——`Card` 仅保留给真正有边界的对象（单条详情 / 模态 / 可点磁贴），区段容器不再裹 `Card`。新增 `web/src/components/SectionHeader.tsx`（区段标题：图标 + 标题 + 计数 / 右槽 actions + `border-b` 细线轻分隔），三页去卡片化：大区（`ZonesPage`）筛选条 / 区汇总 / 归派看板三段、集群拓扑（`TopologyPage`）控件图例段 / 画布段、可观测看板（`DashboardPage`）集群总览条 / 状态墙 / 分角色面板（子服 · BC）/ 时序图段，外层区段 `Card` 均改区段标题 + 轻分隔；看板解锁开关与时间窗切换上提区段标题右槽。行为不回归：大区 FR-71 解锁改派安全门（解锁 / 复述改派 / 二次确认取消 / 排空门 409「先排空」提示）、拓扑 ECharts 图渲染与实时轮询、看板各图表与状态墙数据布局均原样保留。`zh-CN.ts` 补 `common.filter` / `dashboard.overviewTitle`，无缺键、暗色正常。不含批2 页面（配置中心 / 拓印 / 反抓 / 文件树预览）。
- 重内容页页内组织（FR-108，依赖 FR-105，纯前端）：治「内容太多」不加全局三级路由、侧栏保持扁平，靠页内 tab / 锚点组织各页内容。新增公共 `web/src/components/AnchorRailLayout.tsx`（左 sticky 分区锚点 rail + 右滚动内容 + scroll-spy 高亮 + 点击平滑滚动，纯展示）。① 命令观测改页内 segmented tab（实时 / 历史 / 分析三视图，默认实时，切换不跳路由、写 URL `?view=` 可深链 / 刷新保持）；② 服务分析卡片降级（区段 Card→标题 + 细线 / 留白，KPI + 排行 + 趋势保留）；③ 控制面健康保留仪表环总览行 + 新增左侧锚点 rail（进程运行时 / 数据库 / 长轮询 / 注册表 / 命令队列，rail 项带健康色点）+ 明细去卡片化；④ 运维设置 6 域横 tab 改左侧锚点 rail + 设置行去 Card 外壳（不回归 FR-62/77 逐项编辑 / 恢复默认 / 跨域批量保存）；⑤ 版本与更新 3 区段改左侧锚点 rail + 主操作「立即检查 / 立即更新」上提第二层页眉（不回归 FR-94/100/101 渠道 / release 安全渲染 / 二次确认 + 进度 + 重连 / 代理脱敏 / 更新设置）。
- 配置中心双面板工作台**交互原型**（FR-111/112/114，纯前端 mock，先行锁 UX，后端真链路待 FR-109~111）：`/configs` 改为双面板 Xftp 式工作台 `web/src/pages/ConfigWorkbenchPage.tsx`（`web/src/pages/configs-workbench/*`）——左受管配置树 ↔ 右某在线服实时 plugins，跨面板拖拽 抓取 / 下发、文件夹可拖；底部 dock 切「同步队列 / 操作日志」（每次大操作留详细日志、可逐条 / 批量撤回，下发 / 发布撤回即回滚到操作前、文件右键回滚历史版本）；双击文件开悬浮覆盖编辑器（多标签 + diff / 历史 / 保存确认）。「生效预览」改 IDEA 并排 diff（左 全局基线 / 右 本实例生效，被覆盖键红删绿增 + 每文件「N 处定制」+ 顶部覆盖面计数，判断这批改动覆盖多少）；选中态走顶部常驻固定状态栏（不挤布局、防选错文件），同步状态 / 覆盖层图例移入「配置中心」页眉小字，自管满屏页 `h-full` 固定滚动修复。数据全由前端 mock 驱动（`web/src/api/mock/workbench.ts` 经 `handlers.ts` 暴露 dev 专用 `/admin/v1/workbench/*`，**不对应任何真实后端端点**）。**本原型的真实链路已在本版落地：FR-111 接真端点（mock 退场）+ FR-113 退役 ConfigsPage；FR-114 锁定的 UX 随本版交付。**
- 配置工作台接真实后端端点（FR-111，纯前端，依赖 FR-110，见 [ADR-0050](docs/adr/0050-config-xftp-workspace.md) + [docs/specs/config-xftp-workspace.md](docs/specs/config-xftp-workspace.md)）：`/configs` 双面板工作台从 mock `/admin/v1/workbench/*` 假端点**改接既有真实端点**——前端在客户端做薄编排 / 适配，**不新造聚合 BFF、不改后端契约**（除已落的 FR-110 浏览端点）。`useWorkbenchData` 九个 hook 按 [ADR-0050](docs/adr/0050-config-xftp-workspace.md) 决策 2 映射表改调 `api/client` 既有真函数：左受管树←`listFiles`、右某在线服**实时浏览**←FR-110 `browse`（`GET /instances/{serverId}/browse`，懒列 / 读文件）、生效预览←`effectiveFiles`（逐键来源）、受管文件 + 历史←`getFile`+`listFileRevisions`、scope/server 候选←`listInstances`、同步队列←`listCommands`（FR-104 命令生命周期）、ingest 清单←`getReverseFetchTask`、发布影响面←`impactPreview`（FR-79），并适配成既有工作台视图形状（组件契约不变、FR-115 测试仍全绿）。新增 `api/client.ts` 的 `browse()` 真函数 + `BrowseOp`/`Browse*Result` 类型；视图类型从 `mock/workbench.ts` 迁到 `pages/configs-workbench/types.ts`（拓印示意 diff 迁 `sampleData.ts`），**原型 `mock/workbench.ts` 删除、`/admin/v1/workbench/*` mock 路由退场**；保 dev 可用——补 FR-110 浏览最小 mock handler 让右面板可浏览。**操作日志 / 撤回真后端属 FR-116（[ADR-0051](docs/adr/0051-config-operation-undo.md)）不含**；左树同步状态交叉算 / 拖拽写流程端到端属真机维度。**真机已验：右面板实时浏览（读真 plugins 树 / 文件、`../` 遍历拒）、左→右下发→FR-46 拓印门、生效预览来源、操作日志真命令流。**
- 配置 / 反抓 / 拓印三页合一 + 退役 ConfigsPage（FR-113，feat/ref，纯前端，依赖 FR-111+FR-112，见 [ADR-0050](docs/adr/0050-config-xftp-workspace.md) 决策 4 与 [docs/specs/config-xftp-workspace.md](docs/specs/config-xftp-workspace.md) §8）：反向抓取（`/reverse-fetch`）、按需拓印（`/imprint`）两条独立页与已孤立的旧单面板 `ConfigsPage` 一并退役，能力收进双面板工作台**单入口**——抓取 / 下发拖拽 + ingest / 拓印审核浮层 + 底部同步队列在工作台内闭环。侧栏「配置管理」组从 4 项收敛为 2 项（配置中心 + 文件树预览），全局命令面板（Ctrl/Cmd+K）随导航单一真源同步收敛；旧链接 `/imprint`、`/reverse-fetch` 自动重定向到配置中心，不留死链。删页连带清理其专属子组件 / 测试 / 孤立文案。**反抓 / 拓印后端能力（FR-46 / FR-58~60）一字不改**——仅前端入口从独立页迁进工作台。**真机已验：`/imprint`·`/reverse-fetch` 重定向到配置中心、侧栏「配置管理」仅 2 叶子、工作台单入口。**
- 配置操作级撤回子系统（FR-116，feat，控制面 + 前端，无 agent 改动，依赖 FR-111，见 [ADR-0051](docs/adr/0051-config-operation-undo.md) 与 [docs/specs/config-operation-undo.md](docs/specs/config-operation-undo.md)）：把工作台「撤回 / 回滚 / 操作日志」从原型 UX（FR-114）落成真实后端能力——清单内三类大操作（下发 push / 发布 publish / 反向抓取 ingest fetch）支持**事务级撤回**，工作台操作日志可逐条 / 批量撤回，撤回后控制面配置 / 纳管真源真正回到操作前并按需经长轮询重推到在线服。新增 `reversible_operation` 可移植表（反向快照 JSON 落 TEXT、枚举落 VARCHAR）+ 撤回端点（`GET /admin/v1/reversible-operations` 列账目、`POST /admin/v1/reversible-operations/{id}/undo` 撤回，full 角色 readonly→403、幂等、入审计 `config.undo-*`）；记账与正向写同事务、撤回多表写事务原子、提交成功后才唤醒长轮询；幂等（status CAS 闸）+ 并发安全 + 过期（`undo.window-hours` 默认 24h 后清理器置 expired）+ 被覆盖（同 scope 新操作置 superseded）双闸防脏撤回；撤回复用既有版本回滚 / 反抓软删 / 长轮询重推，agent 零改动。前端工作台撤回从 mock 接真实端点。**真机已验：publish 记可逆账目 → undo 回滚内容 → status reversed → 幂等再撤成功（真 sqlite，`reversible_operation` AutoMigrate 入库）。真 MySQL 集成 `-count` 待补（本机无凭据；逻辑已 sqlite 单测全覆盖、模型 by-construction 可移植）。**

### 修复
- 主内容区滚动逃逸为窗口级滚动（含图表页，命令观测最先暴露）：`web/src/components/Layout.tsx` 的 `<main>`（`overflow-y-auto` 滚动容器）为 `position: static`，其绝对定位后代（recharts 图表内部容器 / 状态瓷砖色条 / tooltip 等）锚定到**初始包含块（视口）**而非 `main`，撑大整个文档高度，导致滚动时**侧栏、页眉连同内容一起的整窗口滚动 + 窗口级滚动条**（浏览器实测文档溢出约 50px）。给 `<main>` 加 `relative` 使其成为这些后代的定位包含块，滚动重新被约束在 `main` 内（侧栏 / 页眉冻结）。全局生效，可观测看板等含图表页同受益；Layout 单测补 `main` 须含 `relative` 的结构护栏。
- 健康状态标签中文化（可观测看板图例 / 状态墙瓷砖 / 状态徽标）：`web/src/i18n/locales/zh-CN.ts` 中两处状态标签 i18n **值本身写成英文**——`dashboard.healthOnline/Degraded/Lost/Offline`（看板「集群状态总览条」图例，显示 `online 0 / degraded 0 / lost 0 / offline 0`）与顶层 `status.{online,lost,offline}`（被 `StatusTile` / `StatusBadge` 消费，且**缺 `degraded` 键**导致状态墙瓷砖回退英文原值）。改为中文（在线 / 亚健康 / 失联 / 离线）并补全 `status.degraded`。原 DashboardPage / StatusBadge 单测曾断言英文文案、把缺陷固化，一并改为断言中文并新增 StatusTile 中文状态文案用例。

## 0.15.0（2026-06-26）

### 新增
- 命令观测 / 审查面板（FR-104，feat，控制面 + 前端，无 agent 改动，增强 FR-17/FR-82，见 [docs/specs/command-observability.md](docs/specs/command-observability.md)）：把控制面↔agent **控制命令**（`agent_command`：`ingest-plugins`（含反向抓取 / 拓印 / 受管任务）/ `tail-logs` / `resync-config`）的**双向生命周期**（下发 `pending` → agent 拉取 `fetched` → 回执 `done`/`failed`/`expired`，`ready` 为拓印待确认中间态）做成专门的只读观测页。**① 后端两只读端点**（分层 `router→handler→service→repository`、handler 不碰 GORM、GORM 可移植占位符过滤无方言 + Go 侧日分桶，仿 FR-73）：`GET /admin/v1/commands`（按 `namespace`/`serverId`/`type`/`status`/`from`/`to` 过滤 + 分页、创建时间倒序；`type`/`status` 非法枚举→400；`size` 缺省 20 上限 200）；`GET /admin/v1/commands/analytics`（按 `namespace` + 时间窗聚合：总数 / 按状态 / 按类型 / 按服务器 top-10 / 命令量每日趋势[下发·完成·失败]；窗口缺省 30 天、上限 92 天超出 400）。`agent_command_repo` 新增 `CommandFilter`/`List`/`ScanForAnalytics`（复用既有 `idx_agent_command_lookup` 索引）。**② 安全：绝不返回瞬态 / 敏感内容字段**——repo 投影**显式排除** `imprint_content`/`log_content`/`payload`，仅返元数据 + 结果摘要 `resultDetail`（已是不含敏感的摘要）+ 派生 `ageSeconds`（单测断言响应体无敏感字段名 / 内容）。**③ 前端新「命令观测」页 `/commands`**（归可观测导航组，复用既有看板范式 + recharts + lucide，不引新依赖）：KPI（总命令数 + 按状态[待拉取·执行中·已完成·失败·过期]含健康色 + 按类型 / 按服务器分布）+ **实时队列逐条**（`pending`+`fetched`，commandId·实例·类型·状态·已等时长[客户端按 createdAt 算]·operator，React Query `refetchInterval` 5s 自动刷新，空态友好；**吸收原「控制面健康逐条队列明细」诉求**）+ 历史可过滤查询（serverId / 类型 / 状态 / 时间窗 + 分页 + 结果摘要）+ 命令量趋势图（下发·完成·失败三折线，时间窗切换）。命令 type/status 中文标签走 i18n（`commandObs.*`，不硬编码）；loading 用既有骨架。**只读 GET（full/readonly 皆可见、无 readonlyWriteGuard）**；区别于 FR-73 服务分析（聚合 admin 操作审计）与审计日志（人的操作流水）。范围纪律：只做观测、不写不改命令、不引新依赖、不动其它页。**真机逐项活（KPI / 实时队列自动刷新 / 历史过滤 / 趋势）待验。**
- 控制面更新出站代理 + 客户端工厂 + proxy-url 设置项 + 凭据脱敏（FR-98，feat，控制面，见 [ADR-0047](docs/adr/0047-update-outbound-proxy-and-secret-redaction.md)，扩展 [ADR-0038](docs/adr/0038-ops-settings-store-hot-reload.md)）：为后续控制面在线自更新（FR-97/FR-99）的公网出站铺底。**① 出站客户端工厂**：新增极薄包 `internal/httpx`，把「构造带代理 + 超时的 `*http.Client`」收口到单一小工厂 `NewClient(proxyURL, timeout)`——非空代理→`http.Transport{Proxy: http.ProxyURL(parsed)}`、空→直连；**只支持 http/https 正向代理**（标准库原生，不引 socks5 / 不引新依赖 / 不读 `*_PROXY` 环境变量，YAGNI），**明确不照搬 ADR-0005 的 agent transport 接口抽象**（那是 agent 防库冲突的约束，控制面用标准库即足）。**② 热改设置项 `update.proxy-url`**：设置 store 白名单（FR-61）新增该 string 项（归「网络代理」语义），值为代理地址（`http(s)://host:port`，可含 `user:pass`），**空=直连**；应用层校验 scheme∈{http,https} + host:port（与工厂 `ParseProxyURL` 同口径），`config.yml` 增首启 seed 默认空。**③ 作用域硬约束**：代理**仅作用于「更新相关出站」**，**不改 `internal/runtime/alert/webhook.go` 既有裸连行为**（向后兼容）；本批无更新消费者（FR-97 后续批），故只交付工厂 + store 项 + 脱敏 + 单测，不 wire 不存在的 updater、不动 webhook。**④ 凭据脱敏（最高风险）**：`update.proxy-url` 是 store 首个含凭据项，打破 ADR-0038「白名单不含密钥故 value 可明文记」前提——新增 Go URL 凭据脱敏纯函数 `httpx.RedactURLCredentials`（精确掩 userinfo 段，`http://user:pass@h`→`http://***:***@h`、仅用户名→`http://***@h`、无凭据不误掩、空串返空、解析失败宁严勿松整体掩 `***`，穷举单测），并在**审计 detail / slog 日志 / 前端回显**三处全脱敏、**落库存原值仅供运行**；前端「未改密码」语义=提交脱敏占位则后端保留原值不覆盖。**经代理真连 GitHub 的真机维度待 FR-97 接入后验。**
- 内置 launcher 监督进程（FR-96，feat，控制面，无 agent 改动，见 [ADR-0045](docs/adr/0045-builtin-launcher-supervisor.md) 与 [docs/specs/online-update.md](docs/specs/online-update.md)）：新增独立第二二进制 `beacon-launcher`（`cmd/beacon-launcher`，与主二进制同仓、版本经同一 `-ldflags -X internal/version.Version` 注入）作常驻监督进程，使控制面无需外部 systemd / docker 即**崩溃自动重启**。launcher **极薄**（仅标准库 `os/exec` + `os`、不连 DB、不碰业务、零第三方依赖）：以子进程方式启动同目录 `beacon[.exe]`（透传 `-config` 等参数与全部环境变量、继承 stdout/stderr/stdin），按**退出码协议**决策——退出码常量集中 `internal/exitcode`、主进程与 launcher **共享引用**（防魔法数字散落）：`0`=正常退出则 launcher 跟随退出不重启；`1` 及一切非零（含信号退出 `128+signum`，如 SIGINT=130/SIGKILL=137）=崩溃，按**固定间隔 3s 重启 + 连续失败上限 5 次**超限即停打 ERROR（不指数退避、不套 sysexits）；`70`=请求更新重启，用主进程落位的 pending 新二进制做**跨平台原子换二进制**后重启（**Windows** 旧 `beacon.exe` rename 为 `.old` 让位 → pending `beacon.new.exe` rename 就位 → 删旧，绕开运行中 exe 文件锁；**Linux** rename 直接覆盖；任一步失败 / pending 缺失则**保留旧二进制、按旧版重启并打 WARN**，回滚兜底）。端口**先退后起**（主进程 graceful shutdown 释放端口 → 退出 → launcher 重启新进程重新监听同端口），亚秒窗口由 agent fail-static 兜、玩家进服不受影响。主进程 `cmd/beacon` 侧把现有 `os.Exit(1)` 与正常返回纳入退出码协议常量，并**新增「请求更新重启」出口常量**（哨兵 `errRequestUpdateRestart` 映射到 `exitcode.RequestUpdateRestart`）——本批仅备好这条退出出口，实际更新逻辑（查 Release / 下载 / 校验 / 落位 pending）在 FR-97 实现；现有 SIGINT/SIGTERM 优雅关停段不变。**裸跑 `beacon`（不经 launcher）仍完全可用**，只退化为无自动重启（需手动重启），launcher 是可选监督外壳、非运行前提。被否方案：在 `main.go` 内 fork 自监督（Windows 运行中 exe 文件锁致自换必败，换文件必须由不被替换的进程做）。仅控制面、不涉 agent jar；Makefile / Dockerfile / release workflow 适配在 FR-102。
- 更新设置项 + 网络代理 / 更新设置子 tab UI（FR-101，feat，控制面 + 前端无 agent 改动，沿用 [ADR-0038](docs/adr/0038-ops-settings-store-hot-reload.md)/[ADR-0047](docs/adr/0047-update-outbound-proxy-and-secret-redaction.md)）：为后续控制面在线自更新（FR-99 消费）补更新渠道与自动检查旋钮，并把 FR-94 预留的两个空壳子 tab 填实。**① 后端 3 个新热改项**（设置 store 白名单，FR-61）：`update.channel`（string 枚举 `stable`/`rc`，默认 `stable`）、`update.auto-check-enabled`（bool，默认 `true`）、`update.check-interval-hours`（int，下界 1 上界 168，默认 6），归「更新设置」语义，经既有类型 / 枚举 / 范围校验 + 审计 `settings.update`（均非敏感、直记），`config.yml` 增三项首启 seed 默认。`UpdateConfig` 结构相应加 `Channel`/`AutoCheckEnabled`/`CheckIntervalHours` 字段。热改白名单 13→16 项。**② 前端两子 tab 填实**：把 FR-94 预留的系统设置块「网络代理」「更新设置」空壳子 tab 改为逐项编辑——网络代理子 tab 编辑 `update.proxy-url`（FR-98 脱敏回显口径：GET 回脱敏串、未改不回传覆盖原值，已由后端落实）、更新设置子 tab 编辑 channel/auto-check-enabled/check-interval-hours（channel 走固定枚举下拉 stable/rc）。**复用 FR-62/FR-77 既有逐项编辑控件 / 校验 / 草稿 / 批量保存范式**：把原 OpsSettingsBlock 内私有的 `SettingRow`/`SettingControl`/`ChangeSummary` 与集中草稿 + dirty + 批量保存逻辑上提为共享 `settingsEditing.tsx`（消除跨块复制），OpsSettingsBlock 与 SystemConfigBlock 各组合复用；网络代理 + 更新设置两子 tab **共享同一份草稿与块内统一批量保存条**（跨子 tab 统一保存不回归）。**范围纪律**：只做这 3 项设置 + 2 子 tab 编辑 UI，**不做自动下载 / 安装 / 触发**（属在线更新执行，是 FR-97/99/100）。三子 tab 功能 / 代理脱敏回显交互 / 命令面板深链待真机验。
- 控制面在线更新核心（FR-97，feat，控制面，依赖 FR-96/FR-98，见 [ADR-0044](docs/adr/0044-control-plane-online-self-update.md) 与 [docs/specs/online-update.md](docs/specs/online-update.md)）：在 FR-96 launcher 监督 + 退出码协议、FR-98 出站工厂之上实现主进程侧**更新核心**——**仅控制面单二进制**（含 `go:embed` 前端整体替换，agent jar 不在范围）。新增 `internal/update`：**① 按渠道查 Release**：渠道（`stable`/`rc`）作**入参**（不读 store——store 渠道项由 FR-101 加、FR-99 后续批读后传入；本批不依赖 FR-101），查 wcpe/Beacon GitHub Releases（仓址可配、默认此值），`stable`=最新非 prerelease、`rc`=最新 prerelease，与 `version.Version` 比较（**自写最小 semver 比较器**含 `-rc.N` 预发布序、**不引第三方 semver 库**；`dev` 哨兵视为未知不提示）。**② 下载资产**：按本平台 `runtime.GOOS/GOARCH` 选 `beacon-<ver>-<os>-<arch>[.exe]`（资产集 **5 平台** linux-amd64/arm64·windows-amd64·darwin-amd64/arm64，仅已发布平台可自更新）下载到运行目录旁临时文件，**超时 + 大小上限（`io.LimitReader`）+ 任何失败 `os.Remove` 临时文件**（资源泄露禁令），出站**经 `internal/httpx` 工厂**（带代理入参 + 超时，不裸用 `net/http`）。**③ SHA256 校验**：下载 release 的 `SHA256SUMS.txt` 比对实算 SHA256，不通过即中止、删临时文件、状态 `failed`、不替换、**进程不退**。**④ 原子落位**：校验通过的临时文件 `rename` 到 launcher 约定 pending 路径（运行二进制同目录 `beacon.new[.exe]`、同卷原子，[ADR-0045](docs/adr/0045-builtin-launcher-supervisor.md) 约定）。**⑤ 请求重启**：落位成功经进程内信号触发优雅关停，`cmd/beacon` 的 `run()` 返回 FR-96 已备的 `errRequestUpdateRestart` 哨兵 → `main()` 既有 `errors.Is` 以退出码 `70` 退出 → launcher 据约定换二进制重启（**FR-96 备好的退出出口本批接通**）。**⑥ 失败回滚**：任何阶段（查 Release / 下载 / 校验 / 落位）失败均保留旧二进制原样、进程不退、状态 `failed` 带原因（旧版继续服务）。**⑦ 进度内存态**（`idle`/`checking`/`downloading`/`verifying`/`staging`/`ready-restart`/`failed` + 百分比 + 目标版本 + 错误）线程安全、**不建数据库表**（瞬态走进程内存）。**⑧ 审计**：检查 / 应用 / 校验失败 / 落位完成各记一条（`internal/model/enums.go` 新增 `system.update-check`/`system.update-apply`/`system.update-failed` action 与 `system` TargetType，detail 含目标版本 / 结果摘要、不含敏感；前端 i18n 补三条中文映射 + #15 漂移守护清单同步）。被否方案：建 `update_history` 表（GitHub release + 审计已是真源）、引第三方 semver 库（窄格式自写足够）。**HTTP 触发入口（检查 / 状态 / 应用端点）属 FR-99**，本批提供 update 服务可调用方法（`CheckForUpdate`/`ApplyUpdate`/`Snapshot`）+ 退出接通，以 `httptest` mock release server **服务级测试**驱动「查 → 下载 → 校验 → 落位 → 请求重启」链路（含 semver 高/低/相等/rc 序/dev、SHA256 通过/失败、落位原子、failed 各分支、退出码交还）。**完整「真触发 → 换二进制 → launcher 重启 → 报新版」需 HTTP 触发（FR-99）+ Win/Linux 真机，待真机验。**
- 更新检查/状态/触发 API（FR-99，feat，控制面，依赖 FR-97/FR-98，沿用 [ADR-0044](docs/adr/0044-control-plane-online-self-update.md)）：把 FR-97 的在线更新核心接到 `/admin/v1` HTTP 面，作 FR-100 前端消费的**一份端点契约真源**。新增三端点：**① `GET /system/update-check`**（只读，full/readonly 皆可见）：按 store 当前渠道（`update.channel`，默认 stable）查 `wcpe/Beacon` 最新 release 与当前版本比对，返回 `status`(`ok`/`check-failed`)/`currentVersion`/`channel`/`hasUpdate`/`isDevBuild`/`latestVersion`/`releaseNotes`/`releaseUrl`/`publishedAt`/`checkedAt`/`cacheExpiresAt`。**服务端内存缓存**（TTL=`update.check-interval-hours`，FR-101）：缓存未过期且渠道未变则直接回缓存、**不再打 GitHub**；`?force=true` 绕缓存刷新（仍 GET、仅刷缓存不改业务）。**GitHub 不可达/限流/解析失败 → `status=check-failed`（仍 200、不阻断页面）**；`current=="dev"` → `isDevBuild=true` 且 `hasUpdate=false`（不提示）。**② `GET /system/update`**（状态）：读 FR-97 进度内存态（`phase`/`percent`/`targetVersion`/`error`），不查库、不打 GitHub。**③ `POST /system/update`**（触发应用，无请求体）：调 FR-97 `ApplyUpdate`（下载→SHA256→落位 pending→请求重启），成功 `202 {accepted:true}` 随后以退出码 70 交还 launcher、失败保留旧二进制不退回 `500`（原因记 `system.update-failed` 审计）；**写方法经既有 `readonlyWriteGuard`（readonly→403）+ 审计**（复用 `system.update-apply`，纳入 `coveredWriteRoutes` 避免兜底双记）。分层 `router→handler→service`：新增 `internal/service/UpdateService` 编排「读 store 渠道/代理 + 内存缓存 + 降级 check-failed」，包装更新核心（窄接口 `updateCore`）与设置 store 窄读口（`updateSettingsReader`），**handler 不构造 `http.Client`**（出站经 FR-97 内部、已走 FR-98 工厂带代理+超时）、不读 store；`internal/update` 核心仅极小改动（`CheckResult` 补 `IsDevBuild`/`PublishedAt`，`ghRelease` 增 `published_at` 透传字段，核心不读 store 不持缓存以保 FR-97「渠道作入参」约束）。**不做自动定时应用**（仅手动触发；自动检查开关/周期是 FR-101 的 store 项，前端据此轮询）。`POST` 细分失败（无更新/本平台无资产/校验不符）统一回 `500 INTERNAL`（原因入审计+日志、不含敏感），未做逐项 apperr 映射（守范围、不镀金）。**readonly 403 与经代理真连 GitHub 的检查/应用全链路 → 待真机验。**
- 发布产物适配 launcher + 原生矩阵扩 linux-arm64（FR-102，feat，构建/发布/容器，无代码改动，依赖 FR-96、沿用 [ADR-0045](docs/adr/0045-builtin-launcher-supervisor.md)）：把 FR-96 新增的 launcher 监督进程 `beacon-launcher` 纳入正式发布产物与容器入口。**① Makefile**：新增 `launcher` 构建目标（与 `build` 并列，`-trimpath` + 注入**同一** `internal/version.Version`，产出 `dist/beacon-launcher[.exe]`；极薄不内嵌前端故不依赖 `web`），`package` 目标改为 `build launcher agent` 一并产出 launcher——本地 `make package` 现产 `beacon` + `beacon-launcher` + 双端 jar、三者版本恒一致。**② release.yml**：构建矩阵**新增 `linux-arm64`**（GitHub 原生 arm64 runner `ubuntu-24.04-arm`，仍 **CGO=1 原生构建、非交叉编译**，与文件头「sqlite 经 go-sqlite3 需 CGO」注释一致），共 **5 平台**（linux-amd64 / linux-arm64 / windows-amd64 / darwin-amd64 / darwin-arm64，**明确不含 windows-arm64**）；每平台原生构建并上传 launcher（命名 `beacon-launcher-<ver>-<target>[.exe]` 与主二进制对齐，上传 glob `beacon-*` 自然覆盖、`SHA256SUMS.txt` 一并校验）。**③ Dockerfile / compose**：构建阶段同时产出 `beacon` 与 `beacon-launcher` 同放 `/usr/local/bin`（launcher 按 `os.Executable()` 同目录定位 `beacon`），镜像 **`ENTRYPOINT` 由 `beacon` 切到 `beacon-launcher`**（与裸跑统一为「launcher 监督主进程」两形态，容器内崩溃自动重启）；compose 经 `build` 复用该镜像、无需改动。**裸跑兼容**：不经 launcher 直接跑 `beacon` 仍完全可用，仅退化为无自动重启（手动重启）。**容器在线更新形态**：容器内换二进制临时有效，镜像不可变、容器重建即丢更新，**容器形态生产升级一律以重拉镜像为准**（文档写明）。本批**不做** rc 预发布渠道与可复用 workflow 重构（留 FR-103），不动 tag 触发 glob，不写新 ADR（沿用 ADR-0045）。**CI 多平台产物（含 linux-arm64 原生 runner）待推 tag 真触发验证。**
- CI rc 预发布渠道 + 抽公共可复用 workflow（FR-103，feat，构建/发布，无代码改动，关键文件 `.github/workflows` 已授权，见 [ADR-0046](docs/adr/0046-rc-prerelease-channel.md)，取代 [ADR-0007](docs/adr/0007-versioning-and-release-channels.md)「快照=滚动 latest」一条）：补齐 rc 预发布发布能力，与正式版并存。**① 抽公共可复用 workflow**：把原 `release.yml` 的「web 构建 / 5 平台原生矩阵（含 FR-102 的 linux-arm64）/ 双端 jar / 汇总 SHA256 / 建 Release」整套抽到新 `_build-release.yml`（`workflow_call`，入参 `prerelease` 布尔），`release.yml`（稳定）与新增 `prerelease.yml`（rc）各作**薄触发壳**调用之（DRY、单点维护，FR-102 的 5 平台矩阵与 launcher 上传不丢）。**② rc 触发与命名**：`prerelease.yml` 触发 glob `v[0-9]+.[0-9]+.[0-9]+-rc.[0-9]+`，与 `release.yml` 正式三段 glob **互斥不重叠**；push rc tag → 多平台产物 + 双端 jar + SHA256 + `softprops/action-gh-release` 置 `prerelease: true`；版本注入 `-ldflags` 用 tag 去 v 后完整串（含 `-rc.N`），故 rc 产物文件名 / 内嵌版本自带 rc 标识。**③ tag↔VERSION 校验放宽**：可复用 workflow 校验改为「tag 去 v 前缀、再剥 `-rc.<数字>` 后缀后 == 根 `VERSION`」，**严格只认 `-rc.<数字>`**（拒任意其它后缀防绕过），正式无后缀路径行为不变。**④ release notes**：prerelease 在 `generate_release_notes` 基础上前置固定中文头「⚠ 预发布版本（rc）：用于试用验证，可能不稳定，勿用于生产」，正式版 body 留空走自动。**⑤ 渠道判定（零自研端点）**：正式=GitHub API 最新非 prerelease release、预发布=最新 prerelease（FR-99 消费端行为，本批只保证 release 侧可被标准 API `prerelease` 布尔精确区分）。**不做** main 滚动 nightly / beta 通道（YAGNI）。同步 CONTRIBUTING（§8/§10/§10.1 把「main 推送滚动发 latest 快照」改述为 rc 预发布渠道）/ OPERATIONS（§2.2 rc tag 触发步骤 + 用途/回退）+ **标注全局技能 `sdd-publish-snapshot` 基于旧快照模型、与新 rc 模型冲突**（不擅改技能正文，待用户单独定）。**所有 workflow YAML 经 `yaml.safe_load` 解析通过；CI 真跑（推 vX.Y.Z-rc.N tag 真触发 prerelease + 5 平台产物 + prerelease 标志 + 渠道 API 区分）待真机验。**
- 页眉版本更新小红点 + 在线更新模态框（FR-100，feat，前端，无 agent / 无新 ADR，依赖 FR-99，见 [docs/specs/online-update.md](docs/specs/online-update.md)）：把 FR-99 的三端点（检查 / 进度 / 触发）接到管理台 UI。**① 版本徽章红点**：`SystemHeader` 版本徽章改为可点击按钮，`hasUpdate=true` 时叠右上角小红点；`hasUpdate=false` / `status=check-failed` / `isDevBuild=true` 时**无**红点（不误提示）。**② 独立低频更新检查 query**：新增 `useUpdateCheck` hook，**不复用 systemStatus 的 5s 健康轮询**（避免高频打爆 GitHub），独立 `useQuery(['update-check'])`，`refetchInterval` 与 store 的 `update.check-interval-hours`（默认 6h）对齐、`update.auto-check-enabled=false` 时禁用自动轮询仅手动；设置值复用既有 `['settings']` 查询去重，缺项 / 越界兜默认 + 下界保护。**③ 更新模态框**：点击徽章 / 红点弹出（复用 `ui/dialog`）——展示当前 / 可用版本 / 渠道（stable/rc）/ release 日志 / 发布时间 / 「查看 release 页」外链（`releaseUrl`）/ 「立即检查」（调 `?force=true` 绕服务端缓存强制刷新）/ 「立即更新」。**release 日志安全渲染**：`releaseNotes` 作纯文本子节点交由 React 转义（`whitespace-pre-wrap` 保留换行），**绝不用 `dangerouslySetInnerHTML` 注入原文**（防 XSS）。**④ 更新动作**：「立即更新」带**二次确认**（复用 FR-76 `DestructiveConfirmDialog`，提示控制面短暂重启 / 管理台不可用 / agent 按本地快照继续）→ `POST /system/update` → 轮询 `GET /system/update` 显示阶段 / 进度（phase/percent）→ 重启发生后复用 FR-78 `useConnectionStatus` 识别「掉线→重连」边沿、自动重连并回显新版本；触发失败回显 error。**⑤ 设置聚合页接入**：FR-94 预留的系统信息块「版本与更新」子 tab 由占位改为 `VersionInfoTab`（当前版本 / 渠道 / 更新状态 + 同一更新模态框入口）。**范围纪律**：只做 UI（红点 + 模态框 + 检查 / 触发 / 进度对接），更新执行机制（下载 / 校验 / 换二进制 / 重启）由 FR-97/96 实现、本 FR 只对接 FR-99 端点。补 zh-CN `systemHeader.*` / `updateModal.*` 文案（仅 zh-CN、无 en 包）。单元（vitest）覆盖红点各分支显隐、模态框字段渲染、releaseNotes 安全渲染（裸 HTML 不注入 DOM）、「立即检查」走 force、「立即更新」二次确认 + POST + 进度轮询、自动检查开关 / 周期派生。**构造高版本 release → 页眉红点 → 模态框展示日志 → 点更新走重启重连回显新版本的浏览器真机链路 → 待真机验。**

### 变更
- 侧栏导航层级化（FR-93，增强 FR-6/FR-21，纯前端，无新依赖，见 [ADR-0043](docs/adr/0043-admin-nav-grouping-and-settings-aggregation.md) 与 [docs/specs/admin-nav-and-settings-ia.md](docs/specs/admin-nav-and-settings-ia.md)）：管理台侧栏 15 项平铺导航收为 **5 组可折叠手风琴**（概览 / 配置管理 / 集群 / 可观测 / 系统）。命中当前路由的组按 `location.pathname` 前缀**自动展开**；用户手动展开 / 折叠态**持久化到前端偏好**（`web/src/state/preferences.ts` 新增 `navExpandedGroups` 字段 + setter + 逐字段校验，剔除未知组 id / 非数组回落空数组）。折叠交互用**原生 `<details>/<summary>`**，不引 radix accordion 等新依赖。新增 `web/src/lib/navModel.ts` 作侧栏导航**单一真源**（5 组分组树 + 扁平叶子 + 命中组判定），Layout 树形分组渲染、CommandPalette 取扁平叶子，消除原 `Layout.NAV_ITEMS` 与命令面板导航目标两份重复清单的漂移。i18n 补 `nav.group*` 5 组标题（仅 zh-CN）。
- 设置区聚合页骨架（FR-94，增强 FR-62/FR-77，纯前端，沿用 [ADR-0043](docs/adr/0043-admin-nav-grouping-and-settings-aggregation.md)）：`/settings` 升级为**聚合页**——三块顶层 tab（**运维设置 / 系统信息 / 系统设置**），每块再含子 tab。顶层三块用**嵌套子路由**（`/settings` 重定向 `/settings/ops`；三块为 `/settings/ops`、`/settings/system-info`、`/settings/system-config`），块内子 tab 用 **search param**（如 `?tab=health`），满足深链 / 刷新保持 / 命令面板可检索 / 浏览器后退。运维设置 6 域（health/metric/longpoll/alert/log/reverse-fetch）改 **6 个子 tab 呈现**，但**保留跨子 tab 统一草稿 + dirty 计算 + 页脚批量保存 + 逐项恢复默认**（草稿态仍在块顶层集中持有、不下沉进单个子 tab，不回归 FR-62/FR-77）。系统信息块预留「版本与更新 / 控制面健康」、系统设置块预留「网络代理 / 更新设置 / API 密钥 / 环境管理」**空壳子 tab 容器**（占位文案，内容待 FR-95/99/100/101 填）。一屏不滚动版式：顶层 tab 栏 + 子 tab 栏常驻、运维设置批量保存条改块内 sticky 底栏、内容卡片化局部滚动。
- 旧页折叠进设置子 tab + 旧路由重定向（FR-95，增强 FR-82/FR-42/FR-53，纯前端，沿用 [ADR-0043](docs/adr/0043-admin-nav-grouping-and-settings-aggregation.md)）：把三个原独立页作为面板复用嵌入 FR-94 预留的子 tab 容器——控制面健康（原 `/system`，FR-82）并入**系统信息块 /「控制面健康」子 tab**，API 密钥（原 `/api-keys`，FR-42）并入**系统设置块 /「API 密钥」子 tab**，环境管理（原 `/namespaces`，FR-53）并入**系统设置块 /「环境管理」子 tab**。三页为自包含默认导出组件，直接作子 tab content 渲染；**降级其内部重复的页级 `<h1>` 标题**（子 tab 标签即标题），保留新建 / 刷新指示等内容入口。非激活子 tab 依赖 **Radix Tabs 默认卸载**（不 forceMount），使控制面健康页 5s 轮询切走时随卸载自然停。`App.tsx` 把 `/system`、`/api-keys`、`/namespaces` 三条旧路由改 `<Navigate>` 重定向到对应子 tab 深链（`/settings/system-info?tab=health`、`/settings/system-config?tab=api-keys`、`/settings/system-config?tab=namespaces`，与既有 `/instances`→`/servers` 重定向风格一致）。`navModel`（侧栏 + 命令面板单一真源）的「系统」组补这三条子 tab 深链叶子，保证命令面板搜「密钥 / 环境 / 控制面健康」可达、侧栏可点达。
- 系统区 IA 拍平为扁平独立页（FR-94/FR-95 重做，纯前端，见 [ADR-0048](docs/adr/0048-flatten-system-nav-pages.md) 取代 [ADR-0043](docs/adr/0043-admin-nav-grouping-and-settings-aggregation.md) 的聚合/折叠/二级子 tab 部分）：真机否决「设置聚合页 + 旧页折叠 + 二级子 tab」两级 IA，改为「系统」组 **5 个扁平独立页**——**运维设置** `/settings`（回归**单页**：6 域一级 tab + 逐项编辑/恢复默认 + 跨域统一草稿/批量保存，update.* 移出）、**版本与更新** `/system/version`（**新独立页**，纵向分区合并版本信息/渠道选择 stable·rc 自由切热生效后重查/立即检查(force)/release 日志纯文本安全渲染/立即更新二次确认+进度+FR-78 重连回显/网络代理 proxy-url 脱敏回显表单/更新设置自动检查开关+周期 1-168）、**控制面健康** `/system`（恢复独立页 `SystemObservabilityPage`，DB 连接池/长轮询四通道/注册表按状态/命令队列按状态**逐项详细明细**取代原大数字卡片）、**密钥管理** `/api-keys`、**环境管理** `/namespaces`（均恢复独立路由独立页 + 页眉标题）。删除聚合/折叠/占位组件（`SettingsAggregate`/`SystemInfoBlock`/`SystemConfigBlock`/`OpsSettingsBlock`/`PlaceholderTab`/`VersionInfoTab`/`UpdateModal` 及测试）与 `/settings/ops|system-info|system-config` 嵌套子路由；`navModel` system 组改 5 独立路由、命令面板随之更新。页眉版本徽章（含小红点）点击改 `navigate('/system/version')`（不再弹模态框），低频更新检查轮询保留喂红点。同时修若干 UI：侧栏 `NavLink` 加 `end` 逐项精确高亮（杜绝 `/system` 前缀误命中 `/system/version`）、分组标题与子项排版层级协调（去 uppercase）、命令面板搜索框去暗色残留底框、主操作按钮统一 shadcn variant。
- 管理台主题视觉增强（纯前端，无新依赖 / 无新 ADR，改 `web/src/index.css` 设计 token + `ui/card`）：替掉 shadcn 出厂「零彩度中性灰」默认主题——引入**靛蓝品牌强调色**（primary / 选中 / focus ring / 侧栏 active 用 indigo，明暗双模式）、**中性微着冷色相**（hue≈277，消除「水泥灰」）、**图表分类色板**（chart-1~5 由灰阶改 靛蓝/蓝/紫/青/天蓝）、卡片加**极克制层次**（`shadow-xs` + ring）。纯 CSS token 全局生效、无业务 / 组件结构改动、可回滚；连接绿点等语义状态色不受影响。明暗两套主题真机验过。
- 侧栏导航与页眉布局重设计（纯前端，见 [ADR-0048](docs/adr/0048-flatten-system-nav-pages.md)）：**① 侧栏**由可折叠手风琴改 **5 组常驻分区导航**（分区标题不折叠、零点击全可见）+ **每项加 lucide 图标**（16 项各配语义图标）+ `transition-colors` hover、`NavLink end` 精确高亮当前页；删折叠死代码（`navExpandedGroups` 偏好 / `isGroupActive` / `NAV_GROUP_IDS`）。**② 页眉**由 7 指标平铺改**精简**：连接态药丸（已连接 / 已断开 / 不可达）+ 版本徽章（红点）+「运行 X · 在线 N」，首次加载显骨架（`animate-pulse`）不闪 `-`；**goroutine / Go 堆 / 进程 CPU / 采样器移到「控制面健康」页新增的「进程运行时」卡**（信息不丢、各项带标签说明）。明暗双模式真机验过。
- 侧栏 / 页眉结构调整（纯前端）：侧栏**冻结顶部品牌区与底部操作区、仅中间导航可滚动**；顶部「Beacon 管理台」改为**可点击块 → 可观测看板**（保留连接状态小灯）；**搜索入口移到右上角页眉**（命令面板触发，`Ctrl/Cmd+K` 不变）；**移除表格密度切换**（FR-92 密度部分，无实效且体验冗余——`preferences.density` 与 DataTable 密度消费一并清干净，暗色 / 大屏保留）。
- 可观测看板 / 控制面健康 / 大屏 三页重设计（纯前端，复用现有端点数据与 recharts、**无新依赖**）：统一抽可复用 `StatusTile`（服务器状态瓷砖）/`IconStat`（图标 KPI）/`GaugeRing`（阈值变色仪表环）/`HealthBar`/`MiniSparkline` + `health` 健康色工具（status/ratio/count 分级）。**① 可观测看板**：集群状态总览条（健康分段 + 在线/亚健康/失联计数 + 全局图标 KPI）+ **服务器状态墙**（每服瓷砖、健康色 + 角色图标，一眼看清集群）+ 分角色面板（子服/BC，图标 KPI + 内嵌 sparkline）+ 时序监控图（时间窗切换、图标标题 + tooltip 看某时间点值）。**② 控制面健康**：顶部子系统总览**仪表环行**（连接池/长轮询/命令队列/注册表，按阈值 green→amber→red 变色，吃紧项一眼可见）+ 明细卡逐项加图标与健康色（进程运行时卡保留）。**③ 大屏**：固定深色 NOC（巨号总览 + 放大状态墙 + 大趋势，纯只读守 FR-92 边界）。全程图标、密度大幅提升、缺数据（如无上限/无 CPU 样本/无实例）优雅降级不编造。增强 FR-32/FR-64/FR-65/FR-82/FR-92。三页明暗 + 空态真机验过。
- 全站前端体验打磨（纯前端，无新依赖）：① **隐藏侧栏/主内容滚动条**（`.scrollbar-hide` 工具类，保留可滚）；② **进入大屏整页统一固定深色 NOC**（顶栏 + 页底 + 按钮深色配色，原顶栏浅色不一致）；③ **主数据页加 loading 骨架**（服务器/配置中心/审计/服务分析/事件/可观测看板/控制面健康——`Skeleton` + `TableSkeleton`/`CardGridSkeleton`/`TileGridSkeleton`，替空白/裸 `-`，形状贴近真实内容）；④ **路由切换主内容克制淡入**（复用 tw-animate-css `animate-in fade-in`，无新库）；⑤ **按钮 variant/hover/disabled 统一**（修 ConfigsPage「清除目标」裸按钮 → `Button variant=link`，走主题 token）；⑥ **i18n 修补**：combobox 空态「无匹配候选」硬编码中文 key 化（`common.noMatchOption`），全 src `t()` 键审计无缺键。真机验侧栏无滚动条 + 大屏整页深色。

## 0.14.1（2026-06-25）

### 修复
- 批量端点加 ids 上限并修批量软删 / 置态的并发幽灵审计（修复 FR-74）：`POST /admin/v1/{configs,files}/batch` 的 `ids` 此前无数量上限，现加护栏 `MaxBatchIDs=2000`（与单次导入 `MaxImportFiles` 同口径），超限 `400 INVALID_PARAM`；批量内部此前逐项 `Get`（N+1），现去重后**一次** `WHERE id IN (?)` 批量预取（占位符无方言、可移植），预取数 < 去重 id 数即整批 `404`。同时修 TOCTOU 幽灵审计：repo `SoftDelete` / `SetEnabled`（config + file 两边）此前忽略 `RowsAffected`、命中 0 行仍返 nil——并发场景下预取通过但事务内目标已被另一请求软删时，会写一条「实际未发生」的审计且不回滚；现校验 `RowsAffected`、0 命中返 not-found，由 `batchMutate` 触发整批回滚（不提交、不写任何审计）。预取批量存在性 + 事务内 `RowsAffected` 双保险。末轮评审控制面 follow-up。
- 补 `instance.tail-logs` 审计动作中文映射 + 漂移守护清单（修复 FR-88 / #15）：FR-88「查看 agent 日志」每次会落一条 `instance.tail-logs` 审计，但 `web/src/i18n/locales/zh-CN.ts` 的 `audit.action` 缺该映射、且 #15 漂移守护清单（`auditActionCoverage.test.ts` 手工镜像 `enums.go`）也漏镜像该枚举——守护测试因此全绿却放行，审计日志页（FR-7）/ 服务分析页（FR-73）「动作」列对该动作显原始英文 `instance.tail-logs`。补中文映射「查看 agent 日志」并把 `instance.tail-logs` 纳入守护清单（守护用例 51→52）。运维体验优化程序末轮总评（前端 reviewer）发现；守护清单为手工镜像、仍存同类漂移风险，自动派生留作后续改进。
- 编辑器格式校验改 useMemo + 去抖，消除大 YAML 每击键卡顿（修复 FR-75）：`CodeEditor` 此前每次 render 同步跑一次完整 `js-yaml` 解析，编辑大 YAML 时每击键阻塞主线程。改为对去抖（250ms）后的内容用 `useMemo` 校验——编辑器内容仍即时显示、错误条延迟出现；去抖未落定窗口保守视为「校验中」、保存保持禁用，确保非法内容不漏过保存。末轮评审前端 follow-up。
- 批量导出改 `allSettled` 容部分失败 + 全选半选态（修复 FR-74）：配置批量导出此前用 `Promise.all`，任一项拉取失败即整体抛错、已成功项全丢、无文件下载；改为 `Promise.allSettled`，成功子集照常打包下载并对失败项提示「N 项导出失败」，仅全失败才不下载并报错。同时修表头全选框：部分选中时显 `indeterminate` 半选态（此前仅全选才勾选，与「已选 K 项」文案矛盾）。导出 / 审计导出的 `revokeObjectURL` 改 `setTimeout(…, 0)` 延后释放更稳。末轮评审前端 follow-up。
- agent 强制重同步在停机窗口诚实回传（修复 FR-91）：`AgentLifecycle.forceResyncNow` 改返回执行结果——当 agent 未运行 / 正在停机（resync 命令恰在 `shutdown` 置 `running=false` 后、命令 async 流仍在跑的极窄窗口）跳过重拉时，此前 `runResync` 仍回传 `ok=true` 误把命令标 `done`；现回传 `failed`（reason「agent 未运行/正在停机，跳过强制重同步」），控制面 CAS 转 `failed`、不再误报完成。末轮评审 agent follow-up。

## 0.14.0（2026-06-25）

### 新增
- 暗色模式 / NOC 大屏只读 / 紧凑密度（FR-92，feat，纯前端，无新 ADR / 无新依赖，见 [docs/specs/theme-wallboard-density.md](docs/specs/theme-wallboard-density.md)）：给管理台补三项纯前端呈现选项并**持久化偏好**。新增偏好 store `web/src/state/preferences.ts`（镜像 `state/auth.ts` 的 `useSyncExternalStore` + 监听者广播，`localStorage` 键 `beacon.preferences` 存 `{theme, density}`，读写 try/catch 兜隐私模式、非法值逐字段回落默认；**不引入 `next-themes` 避免双真源**），作为主题 / 密度的单一真源。**① 暗色主题**：页眉太阳 / 月亮按钮浅 ↔ 暗一键切换，复用 `index.css` 既有 `.dark` 变量；`main.tsx` 渲染前同步按持久化值给 `documentElement` 打 `.dark` 类避免首屏闪烁，`App.tsx` 订阅 store 运行期同步。**② 紧凑密度**：页眉密度开关（舒适 ↔ 紧凑），`DataTable` 直接读偏好——紧凑档收紧表头高度（`h-8`）与单元格内边距（`py-1`），所有走统一表格的列表页自动响应。**③ NOC 大屏只读看板**：新路由 `/wallboard`（极简无侧栏 `WallboardLayout` 承载 `WallboardPage`，页眉仅含退出大屏 + 主题切换），复用可观测看板的只读 `metricsSummary` / `listInstances` 与 `SummaryCards` / `BCPanel` / `StatCard` 组件，大字号大间距全屏呈现，**纯只读、不含任何下线 / drain / 改派 / 编辑 / 筛选入口**，零新增后端端点。页眉 `HeaderControls`（主题 / 密度切换 + 大屏入口，挂进 `SystemHeader`）复用既有 `lucide-react` 图标、未引入新图标 / 主题依赖。新增 `preferences.*` / `wallboard.*` 中文文案（仅 zh-CN）。
- 服务器行快捷操作 + 强制重同步（FR-91，增强 FR-65，全栈含 agent，复用 [ADR-0027](docs/adr/0027-reverse-fetch-channel-and-security.md) 命令队列、未引入新 ADR，见 [docs/specs/server-row-quick-actions.md](docs/specs/server-row-quick-actions.md)）：服务器页行操作收进单个「⋯」下拉菜单（保留下线 FR-76 二次确认 / drain·undrain / 改派），并补三入口——**agent 详情**（打开服务器详情 Sheet）、**查看日志**（打开详情 Sheet 并直达其日志区、复用 FR-88）、**强制重同步**。强制重同步令在线 agent 立即重拉控制面权威的有效配置/文件树/覆盖集并 apply（免等长轮询、免上机），是 `agent_command` 命令队列既有模式的**第三个命令类型**（`resync-config`，与 `ingest-plugins`/`tail-logs` 并列、空载荷、无内容回传）。**控制面**：`AgentCommandService.RequestResync` 事务内建 pending 命令 + `instance.resync` 审计（detail 仅 commandId/serverId）+ 唤醒 agent；新端点 `POST /beacon/v1/agent/commands/result` 收 agent 回传、`ReceiveResyncResult` CAS `fetched→done`（成功）/`failed`（失败）；admin 触发端点 `POST /admin/v1/instances/{serverId}/resync`（写 readonly→403，专项审计纳入 coveredWriteRoutes）。**agent-core**：`AgentLifecycle.forceResyncNow()` 依次复用既有 `fetchAndApply{Config,FileTree,Override}Once` 三条「以本地 md5 拉一次 → applier 幂等 apply」路径（已是最新则合法 no-op、**不读 plugins 树**、不做绕过幂等守卫的 force-apply）；`ReverseFetchExecutor` 加 `resync-config` 分支调注入回调并经 `uploadCommandResult` 回传；装配以延迟持有者打破 executor 先于 lifecycle 的构造顺序。**前端**：`triggerResync` + ServersPage 下拉菜单（下线确认弹窗提到菜单外层受控触发以保二次确认）+ ServerDetailSheet `focusLogs` 入口直达日志区。**改 agent-core → 双端 jar 重建重部**。

## 0.13.0（2026-06-25）

### 新增
- agent 版本/构建可见性（FR-86，增强 FR-34/FR-52，全栈含 agent，见 [ADR-0039](docs/adr/0039-agent-self-reported-version.md) 与 [docs/specs/agent-version-visibility.md](docs/specs/agent-version-visibility.md)）：治「装了过期 agent jar 却在 UI 不可见」的运维盲区。agent 注册时**自报自身构建版本**——注册 payload 新增可选 `agentVersion`（agent-core `AgentIdentity` 加字段，壳层 bukkit/bungee 经 TabooLib `pluginVersion` 注入，core 不碰平台/具体库守 [ADR-0005](docs/adr/0005-agent-transport-codec-abstraction.md)；与业务 `version` 语义不同，仅非空时拼键、旧 agent 缺键向后兼容）；控制面注册端点解析后存入内存注册表 `Instance.AgentVersion`、`InstanceView` 暴露 `agentVersion`（旧 agent 为空串），只读、不落 DB、不参与决策。管理台服务器页新增「agent 版本」列与单服详情字段，并按**环境（namespace）** 聚合多数版本、对版本与多数不同的实例打**黄标**提示运维去对齐（多数版本判定为纯前端展示派生 `lib/agentVersionConsistency.ts`，穷举单测；空版本显「未知」不打标）。双端 agent jar 需重建重部署才显真实版本——未升级者显「未知」正是本需求要暴露的信号。
- 反向抓取受管任务进度 + 错误回传（FR-87，增强 FR-58/FR-60，全栈含 agent，扩展 [ADR-0037](docs/adr/0037-reverse-fetch-managed-task.md) spec、无新 ADR，见 [docs/specs/reverse-fetch-task-progress.md](docs/specs/reverse-fetch-task-progress.md)）：治受管任务「卡在 scanning/fetching 不动、UI 无进度 / 无超时 / 无错误，只能翻磁盘日志才定位」的盲区。**① 进度·已用时长**：任务视图新增派生 `elapsedSec`（控制面渲染时刻 UTC 距 `updatedAt` 的秒数、≥0、不落库），管理台任务台显「已用时长」列，非终态停留超前端阈值（`STUCK_THRESHOLD_SEC=120s`，纯函数 `lib/reverseFetchProgress.ts` 穷举单测）的任务标**「疑似 agent 未响应」**警示。**② 错误回传**：agent 执行 scan/submit **读盘失败**时（此前只 agent 本地日志后静默放弃），经**新端点** `POST /beacon/v1/agent/files/error`（`{commandId, reason}`、agentToken 信任面、`BeaconApiClient.uploadError` 经适配器层守 [ADR-0005](docs/adr/0005-agent-transport-codec-abstraction.md)、async 不碰主线程、best-effort 不重试）主动回传错误；控制面据 commandId 反查所属任务（scan→`scanning` / submit→`fetching`），CAS 转既有终态 `failed`、写新字段 `last_error`、命令转 `failed`、清瞬态、解除互斥、记 `file.reverse-fetch-error` 审计（detail 不含文件内容），命令 / 任务态不符按 404/409 拒（幂等、不误终结无关任务）；管理台 `failed` 任务展示 `lastError`。`reverse_fetch_task` 加 `last_error` `VARCHAR` 列（可移植、与 `note` 结果摘要分立）。**改 agent-core → 双端 jar 重建重部**。
- 在线日志/诊断查看器（FR-88，feat，全栈含 agent，见 [ADR-0040](docs/adr/0040-agent-readonly-log-tail.md) 与 [docs/specs/agent-log-viewer.md](docs/specs/agent-log-viewer.md)）：治「agent 日志只在磁盘、排障必须上机器」的盲区，让运维在管理台「服务器详情」直接拉某在线 agent 的最近 N 行**自身**日志（脱敏后）。agent 是插件、无 HTTP server，故复用 [ADR-0027](docs/adr/0027-reverse-fetch-channel-and-security.md)/[ADR-0037](docs/adr/0037-reverse-fetch-managed-task.md) 的「命令-回传」周期（不给 agent 开端口、控制面不直连）。**agent-core**：`BufferingPlatformAdapter` 包裹壳层 adapter（壳日志零改动），所有 `info/warn/error` 旁路进线程安全、有界（默认 300 行）的 `AgentLogBuffer` 内存环形缓冲，**落缓冲那一刻即经 `LogRedactor` 脱敏**（token/password/secret/authorization/bootstrap-token 等键值掩码，纯函数穷举单测）；收到 `tail-logs` 命令即读缓冲快照经新端点 `POST /beacon/v1/agent/logs` 回传——**绝不读任何磁盘日志文件**，读快照 + HTTP 仍只在 async 线程。**控制面**：`agent_command` 加 `tail-logs` 类型与瞬态列 `log_content`；`AgentLogService` 编排触发（**单活跃限速**：进行中再触发→`409 AGENT_LOG_ACTIVE`，建 pending 命令 + `instance.tail-logs` 审计 detail 不含日志内容、唤醒 agent）/ 回传转存（CAS done）/ 查询；瞬态取一次后随命令过期清空、不落持久真源、不进审计 detail、不导出。admin 端点 `POST/GET /admin/v1/instances/{serverId}/logs`（触发写 readonly→403 + 查询读，从无命令→204）。**前端** 服务器详情 Sheet `LogsSection`：触发→轮询命令状态→展示脱敏日志（按级别着色）。**安全边界（ADR-0040）**：只 agent 自身日志、不读任意文件、落缓冲即脱敏、行数有界、限速、agentToken 信任面——即便控制面被攻破也只能看到 agent 自己脱敏后的近期日志。**改 agent-core → 双端 jar 重建重部**。
- 告警历史 / 事件信息流（FR-89，feat，控制面 + 前端无 agent 改动，见 [ADR-0041](docs/adr/0041-alert-event-persistence.md) 与 [docs/specs/alert-event-feed.md](docs/specs/alert-event-feed.md)）：治「FR-28 告警只往外推 webhook / 站内信、控制台无任何告警历史 / 信息流」的盲区。新增 `alert_event` **持久化实体**（`type`/`level` 落 `VARCHAR`+应用层校验、`detail` 落 `TEXT`、`created_at` UTC，可移植 GORM、`store.Open` AutoMigrate 注册）记录告警事件，与 FR-28 既有通道**并存**——通道是「往外推 / 进程内即时」，本表是「留痕 + UI 信息流」跨重启可查。落库接法是**新增一个 `PersistAlerter` 告警通道**（实现 ADR-0019 的 `Alerter`、经窄 `EventSink` 接口依赖 service 守循环依赖红线），复用既有 `Dispatcher` 扇出——健康流转触发点零改动即自动留痕，落库 IO 在注册表锁外、失败仅 WARN 不阻断扫描与其它通道。新增只读端点 `GET /admin/v1/alert-events?type=&level=&namespace=&from=&to=&page=&size=`（分页 + 过滤、时间倒序，分层 `router→handler→service→repository`、handler 不碰 GORM、仅占位符无方言）。**前端**新增「事件」页（`/alert-events`，侧栏导航）：信息流时间线（级别着色圆点 + Badge）+ 按类型 / 级别 / 环境 / 时间过滤 + 分页 + 详情弹窗。区别于审计日志（人对平台的操作）与负载看板（运行时负载），本页是系统健康事件历史留痕。范围纪律：只做「持久化既有告警事件 + 列表 + UI 信息流」，不新增告警规则 / 不改 FR-28 通道行为 / 不做告警确认工作流（ADR-0041 的「告警不落库」取代 ADR-0019 同款结论）。`publish-fail`/`backend-unreachable` 仅预置为类型枚举取值、当前无触发点（不凭空制造）。
- 脚本化 admin API token + 复制为 curl（FR-90，feat，纯前端，见 [ADR-0042](docs/adr/0042-admin-api-token.md) 与 [docs/specs/admin-api-token.md](docs/specs/admin-api-token.md)）：治「运维走 API/curl 自动化但缺上手辅助」的盲区。盘既有鉴权面确认 FR-42（[ADR-0026](docs/adr/0026-runtime-api-keys-and-readonly-role.md)）的 `bk_` 运行时 API 密钥**已是**脚本化 admin token——库内只存 SHA-256 哈希、可吊销（软删）、可到期（`expiresAt`，过期即 401）、`full`/`readonly` 角色（readonly 写端点一律 403）、`X-Beacon-Api-Key`/`Bearer` 调 `/admin/v1`、创建/吊销/重置入审计，区别于 agent 数据面共享 `X-Beacon-Token`（仅防误连）。故 FR-90 不新增并行凭据、零后端改动，**增量仅为前端「复制为 curl」自动化辅助**：在一次性明文展示弹窗增「复制为 curl」按钮，复制一条带认证头、指向只读样例端点 `GET /admin/v1/system/status` 的可粘贴命令。命令拼接为纯函数 `lib/curlCommand.ts`（含单引号 shell 安全转义，穷举单测），token 仅在浏览器内存拼接、不落库 / 不入日志。范围纪律：不做 OAuth/SSO/细粒度 ACL/多租户（ADR-0026 既定不做项）。

## 0.12.0（2026-06-24）

### 新增
- 健康流转原因展示（FR-81，增强健康，见 [docs/specs/health-status-reason.md](docs/specs/health-status-reason.md)）：实例视图（`GET /admin/v1/instances`、`.../instances/{serverId}`）新增 `lastHeartbeatAgeSec`（距上次心跳秒数，按控制面渲染时刻 UTC 算、负值归零）与 `healthReason`（触发当前状态的原因文案，如「35s 未心跳 > ttl 30s」；degraded/lost/offline 各显对应阈值、online 空串；阈值取当前生效健康阈值，与健康扫描判定同源，纯内存派生不落 DB）；管理台服务器页 / 看板 / 单服详情的状态徽标在原因非空时以悬浮提示展示，让运维一眼看懂「为何是这个状态」。原因文案纯函数 `runtime.HealthReason` 与状态机 `healthByAge` 同组阈值口径一致。
- 配置发布影响面预览（FR-79，增强 FR-22，见 [docs/specs/publish-impact-preview.md](docs/specs/publish-impact-preview.md)）：发布确认对话框新增「将影响 N 台在线服：serverId…」一行，治运维点保存时看不到本次改动会落到哪些在线子服、易误发到比预期更大范围的问题。后端新增只读端点 `GET /admin/v1/configs/impact?namespace=&scopeLevel=&group=&scopeTarget=`，按 `zone_assignment`（DB 权威归属，[ADR-0004](docs/adr/0004-zone-authority-control-plane.md)）解出该 scope 覆盖的子服集合、与内存注册表**可用集合**（online+degraded，与发现 / 拓扑 / 长轮询同口径，degraded 仍会收到变更）求交，返回 `{ namespace, scopeLevel, group, scopeTarget, affected: [serverId...], total }`（serverId 字典序）。覆盖语义与有效配置覆盖链对称（global 全量 / group 按大区 / zone 按大区+小区 / server 按 serverId，未指派回退 groupHint），与 agent 端 `Resolve` 同口径；一次拉全环境归属避免 N+1，纯读不落 DB、不参与发布决策。分层不破（handler 不碰 GORM / 注册表内部结构），可移植 GORM（仅复用既有归属查询、无方言）；前端对话框打开时拉端点、加载 / 0 台 / N 台三态纯展示、不阻断发布。
- 新服接入引导向导（FR-85，feat，纯前端，见 [docs/specs/server-onboarding-wizard.md](docs/specs/server-onboarding-wizard.md)）：服务器页加「添加服务器」分步向导——① 填环境 / serverId / 角色（bukkit·bungee）/ 大区 / 地址，进入下一步前按目标环境拉 `listInstances` 校验 serverId 不重复（撞名拦截并提示，早期反馈、真源唯一性仍由控制面注册把关）；② 按所填值生成可一键复制的 **agent `config.yml` identity 段**（含中文注释、显式不含 zone）+ **run 脚本 env 片段**（`BEACON_AGENT_IDENTITY_NAMESPACE/SERVER_ID/GROUP_HINT/ADDRESS`，FR-41 覆盖、优先于本地 yaml）；③ 可选预建 zone 指派（仅 bukkit，复用既有 `PUT /admin/v1/zones/assignments`，使新服上线即归属正确小区、不经「未分配」中间态；BC 代理不进 zone 指派、不展示该入口，与后端校验一致）。片段拼接为纯函数 `lib/agentOnboarding.ts`。**纯前端**、复用既有端点（查重 `listInstances`、指派 `assignZone`、环境下拉 `listNamespaces`），未新增后端 / 未改契约 / 未引入依赖。
- 审计全文检索 + 导出（FR-84，增强 FR-7，全栈，见 [docs/specs/audit-search-export.md](docs/specs/audit-search-export.md)）：审计页新增「详情关键字」检索框（`GET /admin/v1/audits` 加 `detailKeyword` 参数，对 `detail` 列做子串 LIKE 检索、与既有过滤 AND 叠加，`%`/`_` 转义当字面字符）+「导出 CSV / 导出 JSON」按钮；新增 `GET /admin/v1/audits/export?<同 audits 过滤>&format=csv|json`，复用 List 全部过滤（含 detailKeyword、不分页全量），按时间倒序**流式**输出（控制面 `repo.Stream` 游标分批边查边写、不一次性载入内存），CSV 带表头、JSON 为记录数组，均附 `Content-Disposition`；非法 format 写头前 `400 INVALID_PARAM`。分层不破（handler 不碰 GORM），LIKE 用占位符 + `ESCAPE ?`（转义字符避开反斜杠以兼容 MySQL/Postgres，集成测试逮出并修复方言 SQL 语法错），保可移植；前端导出走 `fetch` 带令牌取 Blob 下载、令牌不入 URL。
- per-server 有效配置变更时间线（FR-80，feat，全栈，见 [docs/specs/server-config-timeline.md](docs/specs/server-config-timeline.md)）：服务器详情 Sheet 新增「变更历史」区，回答「这台服的有效配置何时因哪次发布变过」。后端新增只读端点 `GET /admin/v1/instances/{serverId}/config-timeline?namespace=&group=`，按 `zone_assignment`（DB 权威，[ADR-0004](docs/adr/0004-zone-authority-control-plane.md)）解出该服当前 `(group, zone)`、未指派回退 groupHint，取其四层（global/group/zone/server）覆盖链涉及的 config 项后**一次按 itemID 集合拉全部 `config_revision`**（避免 N+1），每条标注其所属项的 scope，按 `createdAt` 倒序汇总，返回 `{ namespace, serverId, group, zone, items: [{ configItemId, dataId, scopeLevel, scopeTarget, version, md5, operator, comment, createdAt }] }`（含首发 / 发布 / 回滚，只读、不含 content、不落 DB）。分层 `router → handler → service(EffectiveService) → repository`（handler 不碰 GORM），可移植 GORM（`IN (?)` 占位 + 既有归属 / 候选查询、无方言）；前端 `ServerDetailSheet` 打开时拉时间线，列每条（dataId · 覆盖层中文 · v版本 · 时间 · 操作者 · 说明），加载 / 失败 / 空 / 列表四态。覆盖链按**当前**归属解析、不回溯历史区段；当前不分页。
- 控制面自观测页（FR-82，feat，全栈，见 [docs/specs/control-plane-self-observability.md](docs/specs/control-plane-self-observability.md)）：新「控制面健康」页（`/system`，侧栏导航项）+ 只读端点 `GET /admin/v1/system/observability`，补 FR-33 页眉条之外的控制面**进程内部运行态**——DB 连接池统计（`sql.DBStats`：上限 / 已建 / 使用中 / 空闲 / 累计等待次数 + 时长，database/sql 通用非方言）、长轮询四通道（配置 / 文件 / 拓扑 / 命令）当前挂起 waiter 数 + 合计、注册表规模（实例总数 + 按健康状态分布）、命令队列深度（`agent_command` 按状态计数，一次 GROUP BY）。回答「Beacon 自己卡不卡、连接池有没有耗尽、长轮询挂了多少、命令队列堆没堆」，与 FR-32 MC 负载看板 / FR-73 服务分析清晰区分（本页是控制面自身健康、只读）。**选新端点而非扩 FR-33 `system/status`**：status 被每页页眉 5s 高频轮询（含 FR-78 连通态派生），不宜把连接池 / 注册表遍历 / 命令队列 DB 计数压进去；自观测页只在打开时轮询。分层 `router → handler(ObservabilityHandler) → service(ObservabilityService) → registry/repository`（handler 不碰 GORM / 注册表内部结构，经只读快照），新建独立 service 不塞进 SystemService（避免上帝类）；新增 `Registry.StatusCounts()`（持读锁一次计数）与 `AgentCommandRepository.CountByStatus()`（可移植 GORM、无方言）；命令计数失败优雅降级为空、不阻断其余指标。StatCard 网格四组分区展示、短周期轮询刷新。
- 全局搜索 + 命令面板（FR-83，feat，纯前端，见 [docs/specs/command-palette.md](docs/specs/command-palette.md)）：管理台加全局命令面板——`Ctrl/Cmd+K` 任意页面唤起（侧栏亦有「搜索…」入口、提示 `Ctrl K`），单输入框即时聚合搜索、纯键盘可达（方向键上下选 / 回车跳转 / Esc 关）。结果按四组展示并深链跳转：**导航**（所有页面 → 对应路由，复用既有 `nav.*` 译名）、**配置 / 文件**（按 `dataId` / `path` 命中 → `/configs?dataId=` / `?path=`）、**服务器**（按 `serverId` 命中 → `/servers?serverId=`）、**审计动作**（高频动作快捷项 → `/audits?action=`）。空 query 只显导航 + 审计动作（避免一开就刷全量噪声），有输入才按子串（大小写无关、匹配 title+subtitle）过滤命中数据。搜索逻辑抽为纯函数 `lib/commandPalette.ts`（buildItems / filterItems / groupItems，穷举单测）；面板打开时一次性拉 `listConfigs/listFiles/listInstances`（无 namespace = 全部）客户端过滤，**拉取失败降级为只剩导航 + 审计动作、面板不被阻断**。**纯前端**，复用既有列表端点、未加后端 / 未改契约、**未引入 `cmdk` 依赖**（用既有 `radix-ui` Dialog 基元 + 自实现键盘导航）。深链查询参数为「尽力定位」，目标页当前不消费亦能正确导航、不报错。

### 修复
- 破坏性确认框复述比对忽略首尾空白（修复 FR-76）：高摩擦档手输复述用严格 `===` 比对，当 `confirmPhrase` 取的名称（如 API 密钥名）带前后空格时，用户照抄可见正文（无空格）也无法启用确认，导致吊销 / 删除被卡死。改为两侧 `trim()` 后比对（仍区分大小写以保留摩擦强度）；补该场景回归用例。v0.11.0 代码评审发现。

## 0.11.0（2026-06-24）

### 新增
- 运维设置页恢复默认 + 批量保存（FR-77，增强 FR-62，纯前端，见 [docs/specs/settings-page-enhance.md](docs/specs/settings-page-enhance.md)）：FR-62 运维设置页此前只能逐项编辑、逐项保存。现叠加两处批量体验——① 每项加「恢复默认」按钮（把该项编辑值一键置回其默认值，草稿已在默认值时禁用，仅改本地草稿、仍走保存落库）；② 页脚「保存全部变更（N）」把所有「已改未存」项一次性逐个 PUT（前端循环复用 FR-61 既有 `PUT /admin/v1/settings/{key}`，单项失败不阻断其余，完成后刷新列表回显热生效值并出「成功 M / 失败 K」汇总提示）；③ 顶部与页脚「改动摘要」逐脏项列出「key：旧值 → 新值」。草稿集中上提至页顶统一持有（列表刷新后仅同步非脏项、保留正在编辑的脏草稿）。**纯前端**，未加后端端点 / 未引入批量原子接口、未改 API 契约（部分成功是预期语义）。
- 控制面连接状态指示 + 自动重连（FR-78，feat，纯前端，见 [docs/specs/connection-status-indicator.md](docs/specs/connection-status-indicator.md)）：管理台全局加连接状态小灯（页眉品牌旁，绿=已连接 / 红=已断开 / 灰=连接中），控制面轮询请求失败时主内容列顶部弹横幅「控制面连接中断，正在重连…」、恢复后横幅自动消失并触发一次全量 `invalidateQueries` 刷新各页数据，治控制面重部（重启 beacon-cp）时 UI 静默掉线、须手动刷新才发现的问题。**连通态由既有 `system-status` 轮询查询的成功 / 失败派生**（管理台无面向浏览器的 SSE，唯一 SSE 是 agent↔控制面、不面向浏览器；新 `useConnectionStatus` hook 复用 `SystemHeader` 的 5s 心跳轮询、不另起传输通道 / 后端端点）。纯前端、未改后端 / 契约 / 依赖。
- 配置编辑器客户端格式校验（FR-75，增强 FR-1/FR-3，纯前端，见 [docs/specs/config-editor-lint.md](docs/specs/config-editor-lint.md)）：配置中心在页编辑此前不做任何客户端格式校验，语法非法（YAML Tab 缩进 / 引号·括号未闭合、JSON 多逗号 / 缺引号）的内容可一路点到「确认保存」、直到落到控制面 FR-27 服务端校验甚至下发 agent 才暴露。现给 Monaco 编辑器接**客户端格式校验**（纯函数 `lib/configLint.ts`）：`format=json` 用 `JSON.parse` 并尽力把错误位置映射到行号；`format=yaml` 用 **js-yaml** 做完整 YAML 1.2 解析（锚点 / 别名 / 多文档 / 深层流式集合皆覆盖，解析异常取 `mark.line` + `reason` 定位）；properties / plaintext 与空内容放行。解析失败时编辑器旁出**行内错误条**（行号 + 信息）、**保存按钮禁用**并拦 Ctrl+S 唤起的保存，合法才可发布。与 FR-27 服务端 schema 校验**互补不替代**（前端可绕，服务端仍是权威）；**纯前端**、未改后端 / 契约；引入 `js-yaml` 依赖（经用户确认）。
- 配置 / 文件批量操作（FR-74，增强 FR-38/FR-1，见 [docs/specs/config-file-bulk-ops.md](docs/specs/config-file-bulk-ops.md)）：治「逐个删」低效——配置中心列表加多选 + 批量操作栏（删除 / 禁用 / 启用 / 导出），空选禁用按钮、批量删除前轻量二次确认（FR-74 自带、不依赖 FR-76），导出为前端逐项拉选中内容打包 JSON 后 Blob 下载（best-effort、无新依赖）。后端新增批量端点 `POST /admin/v1/configs/batch`、`POST /admin/v1/files/batch`（`{action: delete|disable|enable, ids}`），把一组配置项 / 文件对象的删除 / 禁用（enabled=false）/ 启用（enabled=true）在**一个事务**内原子完成、每项各记一条领域审计（`config.disable/enable`、`file.disable/enable` 等），任一 id 不存在则整批回滚、提交后逐项唤醒长轮询；空 ids / 非法 action 400。分层不破（handler 不碰 GORM），MySQL 集成验批量事务可移植。

### 变更
- 破坏性写操作统一二次确认（FR-76，增强 FR-67，纯前端，见 [docs/specs/destructive-confirm.md](docs/specs/destructive-confirm.md)）：抽通用确认组件 `DestructiveConfirmDialog`（复用 `ui/alert-dialog`）——标题 + 破坏性动作描述 + **影响摘要**（脱链哪层 / 影响哪些服，调用方按上下文传入）+ 确认 / 取消，并提供可选「需输入复述」高摩擦档（参考 FR-71 改派手输 serverId）。接入 FR-74 不触碰的破坏性入口：环境删除（`NamespacesPage`，带影响摘要）、API 密钥重置（`ApiKeysPage`，带影响摘要）、API 密钥吊销（`ApiKeysPage`，带影响摘要 + 手输密钥名复述高摩擦档）；各入口确认才执行、取消不执行，消除原先各页手搓 `AlertDialog` 的复制粘贴。删配置 / 删文件 / 清小区默认入口当前无 UI 写入口故本期不接（待入口落地再纳入）。**纯前端**，未改后端 / API / 契约；后端守卫（环境删除 409、密钥软删）仍是唯一安全边界。

### 修复
- 补全审计动作中文映射并加 i18n 漂移守护测试（修复 FR-7/FR-73）：审计日志页 / 服务分析页的「动作」列对部分 `action` 枚举显原始英文 key——FR-74 新增的 `config/file.disable/enable`、以及历史遗留的 `override-set.*`、`reverse-fetch.ignore-rule-*`、`settings.update` 共 11 个 action 缺中文映射。补全 11 条；新增前端守护测试 `auditActionCoverage.test.ts`：以镜像 `internal/model/enums.go` 的 action 清单逐一断言每个 action 都有非空 `audit.action` 中文映射（并查无清单外多余 key），思路同后端 `coveredWriteRoutes` 漂移守护，从此「加了审计动作忘配中文」会被测试挡下。
- 控制面 GORM 时间戳统一 UTC（修复 FR-73 服务分析默认窗口漏掉最近活动）：GORM 默认 `NowFunc` 用 `time.Now()`（本地时区），在非 UTC 时区机器上 `autoCreateTime` 把 `audit_log.created_at` 等写成带本地偏移的时间（如 +08:00），而注册/健康等内存侧时间一律 UTC、FR-73 服务分析按 UTC 时间窗过滤审计——本地时间戳在 sqlite 字符串比较下被当成「未来若干小时」，使默认「近 30 天」窗口把最近约「时区偏移」小时内的活动错误排除（+08:00 真机默认视图丢最近约 8 小时）。`store.Open` 的 `gorm.Config` 设 `NowFunc` 恒返回 UTC，全表自动时间戳统一 UTC、与系统其余部分一致；补 store 层回归测试（强制本地时区 +08:00 建记录、断言 `CreatedAt` 为 UTC）。真机多服集群验收时暴露。

## 0.10.0（2026-06-24）

### 新增
- 写操作审计中间件兜底（FR-72，增强 FR-7，见 [docs/specs/audit-write-middleware.md](docs/specs/audit-write-middleware.md)）：在 `/admin/v1` 鉴权与只读闸之后挂一道审计中间件，对所有写方法（POST/PUT/DELETE）兜底记审计（操作者 + 动作 + 目标 + 结果 + 来源 IP，动作 / 目标由 chi `RoutePattern` 与 method 推导，**敏感内容不入 detail**）。语义为 **gap-filling**：仅对尚无专项审计的写端点补记，以集中常量清单标注已被既有 14 类专项审计覆盖的路由、命中即跳过，**不与既有专项审计重复双记**；既有专项审计全部保留。当前存量写端点均已带专项审计，故落地后对存量端点零新增审计行，价值在于对**未来新增写端点的结构性兜底**（新增「自带专项审计」的端点须同步登记进覆盖清单，否则会被弱重复补记一条）。审计落库失败仅 WARN、绝不阻断主响应。
- 运维设置 store + 热生效（FR-61，feat，[ADR-0038](docs/adr/0038-ops-settings-store-hot-reload.md) 扩展 FR-25「config.yml 即真源」，见 [docs/specs/ops-settings-store.md](docs/specs/ops-settings-store.md)）：控制面热改项的真源从 config.yml（启动期一次性读、改任何项都得重启）移到 DB 设置 store，运维改参免重启。新 `setting` key-value 单表（可移植 VARCHAR + `value_type` + 乐观锁，**列名 `setting_key`** 避开 MySQL 保留字 `key`）+ 设置 API（`GET /admin/v1/settings` 只读列全部热改项、`PUT /admin/v1/settings/{key}` full 角色改 + 审计 `settings.update`，非法值 / 白名单外 key 拒、readonly 403）。**热改项**（健康亚健康 / TTL / 离线宽限 / 扫描间隔、采样开关 / 间隔 / 保留、长轮询挂起上限、告警 webhook url / 超时、日志级别、反向抓取单文件上限）由各消费者**运行期从设置 service 读、热生效**（设置 service 持内存缓存 + Update 即刷新；健康 / 采样 ticker 变即重置；日志级别经 atomic-level slog handler 即时改；反向抓取 `overThreshold` 按设置 + agent 上报 size 重算，不改 agent），无观察者 / 事件总线（守"禁重型件"）。config.yml 对热改项**降为引导 + 首启 seed**（store 无该 key 才填，已 seed 后改 config.yml 不影响运行值）。**启动 / 安全项（http-addr、database.\*、auth 口令 / 签名密钥、agent-token、git-export 路径）铁留文件**——是安全边界，绝不进 store / API / UI、登录后不可见、不可读。
- 运维设置页（FR-62，feat 依赖 FR-61，纯前端）：新增管理台「运维设置」页（`/settings`），`GET /admin/v1/settings` 拉热改项按域分组（健康检查 / 指标 / 长轮询 / 告警 / 日志 / 反向抓取）展示每项中文说明 + 当前值 + 默认值，按类型逐项编辑（`int` 数字 / `bool` 开关 / `string` 文本，`log.level` 下拉枚举 ERROR/WARN/INFO/DEBUG），`PUT /admin/v1/settings/{key}` 逐项保存（值未变禁用、成功提示热生效、后端非法值 400 回显），并明示**启动 / 安全项在 config.yml、此处不可改不可见**。消费 FR-61 端点、未改后端。

### 变更
- 拓印审核台以关键字搜文件替代手输路径（FR-69，增强 FR-46，纯前端）：拓印触发此前需手输目标文件相对路径，易错且大树难定位。现按所选在线源实例的有效文件树（`GET /admin/v1/files/effective`）拉候选、复用可编辑下拉框做**客户端即时关键字过滤**（不每键打后端、大树不卡），并加使用提示；**保留手输自定义 path 兜底**，对未被 Beacon 追踪的文件仍可拓印。未新建后端端点、未改 API 契约。
- 启用环境名称并使各筛选下拉显示「编码 · 名称」（FR-70，fix + 增强 FR-6/FR-53/FR-51，纯前端）：环境（namespace）的显示名 `name` 此前在各处筛选下拉未被利用、只显示编码。现各页（看板 / 实例 / 代理 / 拓扑 / 审计 / 区分配 / 配置中心及其对话框）的环境下拉统一显示「编码 · 名称」。实现上增强 `Combobox` 支持「值 / 显示分离」的候选（`{value,label}`，**向后兼容既有 `string[]` 用法**），**筛选与提交的实际值仍是纯编码**（不采用拼串后再切分的脆弱方案），故 API 过滤值与空值聚合语义不受影响。
- 区分配改派安全化（FR-71，增强 FR-8/FR-35，[ADR-0036](docs/adr/0036-zone-reassign-safety-drain-gate.md) 扩展 [ADR-0004](docs/adr/0004-zone-authority-control-plane.md)，见 [docs/specs/zone-reassign-safety.md](docs/specs/zone-reassign-safety.md)）：归派看板此前「拖拽即改」无确认，把**在场有玩家**的服改区会热更其有效配置覆盖链、扰动玩家，且拖拽易手滑误触。现三管齐下——① **后端排空门硬闸**：目标服在线（`online`）且在场有玩家（`playerCount > 0`）时，凡会改变其区归属解析的操作（改派到不同区 / 取消指派 / 首次指派）一律 `409 ZONE_SERVER_ONLINE_NONEMPTY`（须先 drain 或等玩家离开排空再操作）；**同值指派 no-op**（不落库 / 不审计 / 不唤醒）；真正发生的变更仍入审计；**后端是唯一安全权威**（前端可绕、此硬拒绕不过）。② **前端高摩擦**：移除 @dnd-kit 拖拽归派 → 归派看板**默认只读**、须「解锁改派」开关显式开启，改派走对话框且要**手输目标 serverId 原样复述**方可提交（空服 / 离线服也要确认，像删库手打仓库名），取消指派亦须二次确认；被 409 拒时提示先排空。③ 面向用户「zone 分配」更名「**区分配**」、「zone」改「区」（纯 i18n 展示）。**REST 契约（路径 / 字段）、`zone_assignment` 表与唤醒机制、审计 action 枚举值、agent 行为一律不变**——只加安全前置与展示更名。
- 反向抓取升级为受管任务 + 两段式 scan/submit（FR-58，增强 FR-39，[ADR-0037](docs/adr/0037-reverse-fetch-managed-task.md) 取代 [ADR-0027](docs/adr/0027-reverse-fetch-channel-and-security.md) 决策5 / 扩展决策1，见 [docs/specs/reverse-fetch-managed-task.md](docs/specs/reverse-fetch-managed-task.md)）：反向抓取此前是一次性命令、**超限整批失败**——`plugins/` 下混入的运行时数据文件（>1MB 的 `.jsonl` 指标 / ServerProbe 落盘）单个就把整次抓取拖垮（真机 100% 失败）。现重构为**受管任务**（新 `reverse_fetch_task` 实体 + 状态机 `scanning→pending-review→fetching→ingesting→done/failed/cancelled/expired` + 进度，**单实例同时仅一个活跃任务**、再触发 `409 REVERSE_FETCH_TASK_ACTIVE`）+ **两段式命令**：① scan 阶段 agent 遍历 `plugins/` **只采元信息**（path / size / 是否文本 / 是否超阈值）**不读内容、永不因超限失败**，超限运行时文件在清单里**红标**而非拖垮扫描；② 人工选定后 submit 阶段 agent **仅回传选定 path 的内容** ingest 落库（复用 `FileService.Import`），超阈值文件**须显式确认才纳入**（只拒该文件、不拒整批）。改 agent-core（命令载荷加 `mode`/`selectedPaths`、scan 只 `stat` 不读内容、submit 按子集回传，**双端 jar 重建**），全程 async 不碰 MC 主线程、纯读不写、ADR-0027 安全边界（限 `plugins/`、禁逃逸、排除 `.jar`/二进制、双校验、detail 不含内容）一条不松。新增 admin 端点（建扫描任务 / 查任务 / 提交选定 / 取消）+ agent `POST /beacon/v1/agent/files/scan` 清单回传端点。FR-59（忽略规则 / 冲突 diff）、FR-60（审核台 / 任务台前端）在此底座上叠加。
- 反向抓取审核：持久忽略规则 + 冲突 diff 确认（FR-59，增强 FR-39 依赖 FR-58，沿用 [ADR-0037](docs/adr/0037-reverse-fetch-managed-task.md) + 复用 FR-46 范式，见 [docs/specs/reverse-fetch-review.md](docs/specs/reverse-fetch-review.md)）：在 FR-58 受管任务两段式底座上加审核——① **持久忽略规则**（新 `reverse_fetch_ignore_rule` 表，按 ns / 大区 / 实例，`exact` 单文件 / `prefix` 目录前缀；扫描清单返回时对命中当前任务作用域活跃规则的文件标 `ignoredByRule`，让运行时垃圾下次扫描自动可见可排除）；② 入库前**目标已有版本则进 `conflict-review` 状态**（暂存本次抓取内容、不立即落库），出逐文件 **diff**（抓取值 ⟷ 已有版本），用户逐冲突决定**保留哪份**——取抓取须 `reviewedMd5` 自审门（复用 FR-46 拓印自审、盲确认 `412`）、保留已有则跳过；resolve 后非冲突集 + 确认覆盖集**原子落库**（复用 `FileService.Import`）。忽略规则增删 / 冲突确认 / 提交入审计。**纯后端**（agent 不改）。新增端点：`ignore-rules` CRUD、`tasks/{id}/conflicts`、`conflicts/diff`、`resolve`。
- 反向抓取审核台 + 任务台前端（FR-60，增强 FR-46 依赖 FR-58/59，沿用 [ADR-0037](docs/adr/0037-reverse-fetch-managed-task.md) + 复用 FR-46 拓印审核台范式，见 [docs/specs/reverse-fetch-console.md](docs/specs/reverse-fetch-console.md)）：新增管理台「反向抓取」页（`/reverse-fetch`），把 FR-58/59 的受管任务工作流变可用——**任务台**（建扫描任务 选在线源 + 作用域[组/实例] + 目标；任务历史 + 状态机/进度 Badge + 取消）+ **审核台**（任务 `pending-review` 时全量列扫描清单逐文件 path/大小/是否文本/**超阈值红标**/`ignoredByRule`；超阈值文件须勾确认才纳入；逐项 / 目录前缀**忽略**[临时勾除 + 「保存为持久规则」调 `createIgnoreRule`]；选定后提交）+ **冲突审核**（任务 `conflict-review` 时列冲突 path、逐文件 Monaco DiffEditor 看「抓取值 ⟷ 已有版本」、勾「我已审阅」过自审门后逐文件「取新值(overwrite)/保留已有(keep)」、resolve 落库）+ **忽略规则管理**（列 / 建 / 删，`exact` 单文件 / `prefix` 目录前缀）。最大化复用 FR-46 拓印审核台的轮询 + Monaco DiffEditor + 自审门范式。**纯前端**，消费 FR-58/59 端点、未改后端 / 契约。
- 可观测看板瘦身为「集群粗览」（FR-64，增强 FR-32/FR-43，纯前端，见 [docs/specs/monitoring-restructure.md](docs/specs/monitoring-restructure.md)）：看板**删两张逐实例明细表**，收紧为一屏「集群粗览」——保留 总人数 / 在线服数 / 集群均值（TPS·内存·CPU）与 BC 维度（代理数 / 连接 / 线程 / 可达率 / 延迟）两组 KPI + 关键趋势（4 折线）+ **在线分角色摘要**（子服 N / BC 代理 M）+ **健康分布**（online/lost/offline 由 `listInstances` 按 status 前端计数）+「服务器详情 → /servers · 拓扑 → /topology」入口；逐服深数据移交 FR-65。环境筛选 + 一键清空（FR-63）保留。
- 服务器页：实例与健康 + 代理服管理合并（FR-65，增强 FR-52 + FR-5/FR-33/FR-49，纯前端，见 [docs/specs/monitoring-restructure.md](docs/specs/monitoring-restructure.md)）：「实例与健康」+「代理服管理」两页合并为统一「**服务器**」页（`/servers`，旧 `/instances`、`/proxies` 重定向至此）。统一列**全部 serverId（bukkit + bungee）**：角色 / 大区 / 小区（未分配黄高亮）/ 状态（健康 Badge）/ 地址 / 版本 + 角色相关深指标（bukkit 人数·TPS；bungee 连接·运行时长·后端可达）+ drain 态 + 最近心跳；筛选 ns / 组 / 区 / 角色 / 状态。单服详情 Sheet 按角色分区展双类深指标（bukkit 容量 / 权重 / appliedMd5 / 默认入口…；bungee 连接 / 线程 / 运行时长 / 后端可达·延迟 + 后端清单 + 所属小区默认入口）。操作：下线 / 取消下线（FR-49）、**drain / undrain**（前端首次接入 `scheduling/drains` 端点）、**区改派**（复用 FR-71 `ReassignDialog` 的排空门 + 手输确认，仅 bukkit 出该操作）。删 `InstancesPage` / `ProxiesPage`。复用 FR-52 已齐的逐服深指标、未改后端 / 契约。
- 配置变更审批化（FR-66 增强 FR-38 + FR-67 增强 FR-1/FR-3/FR-18，纯前端，见 [docs/specs/config-change-approval.md](docs/specs/config-change-approval.md)）：给配置上传与在页编辑加「提交前看一眼」的防误步。① **上传预览审批**（FR-66）：上传文件夹 / 多文件选完**不直接传**，先弹预览模态全量列待传文件（path / 大小 / 二进制·超大 Badge + 前端 `FileReader` 读文本内容预览·截断防卡），「我已审阅」确认才调 `importFiles` 入库、取消不入库（防误传）。② **在页编辑确认**（FR-67）：单文件在页改配置点保存**不直接发布**，先弹确认对话框展示配置三元组 + Monaco diff（编辑态 ⟷ 上一已保存版本）+ 备注，确认才 `publishConfig`、取消不发布（防误改）；批量 / 上传走 FR-66 预览审批。复用反向抓取审核清单 / 拓印自审闸 / CodeEditor diff 范式，**纯前端**、未改后端 / 契约、不引多人审批实体。
- 文件树预览全量 + 追踪态（FR-68，增强 FR-45 与 FR-58 共用扫描，纯前端，见 [docs/specs/file-tree-full-preview.md](docs/specs/file-tree-full-preview.md)）：文件树预览页（FR-45）此前只列「Beacon 管理的有效文件树」，看不见磁盘上有、Beacon 没管的文件。新增「全量预览（含未追踪）」态——对所选在线源复用 FR-58 受管扫描（`createScanTask` scope=server → 2s 轮询 `getReverseFetchTask` 至 `pending-review` → 读全量磁盘清单 path/大小 → 读完即 `cancelReverseFetchTask`，预览只读不 ingest），与有效树（`effectiveFiles`）交叉比对：清单文件 ∈ 有效树标 **追踪**（可点开复用 FR-45 合并卡片看合并结果 / 逐键来源）、∉ 有效树标 **未追踪**（磁盘有 Beacon 没管，仅列 path/大小 + 「去反向抓取纳管」入口跳 `/reverse-fetch`）；追踪 / 未追踪 Badge 清晰可分。从 FR-45 抽 `FileMergeCard` 供两态共用消重。**纯前端**，复用 FR-58/60 扫描客户端 + FR-45 有效树、未改后端 / 契约。
- 服务分析 / 平台用量看板（FR-73，依赖 FR-72，见 [docs/specs/service-analysis.md](docs/specs/service-analysis.md)）：新「服务分析」页（`/service-analysis`），把 FR-72 全量审计落库的 `audit_log` 聚合成**平台运维活动**视角——区别于 FR-32（MC 负载遥测）/FR-30（Prometheus），它看「人 / 系统对平台做了什么」。后端新增聚合端点 `GET /admin/v1/audits/analytics?namespace=&from=&to=`：按时间窗（缺省近 30 天、**上限 92 天**超出 400）+ 环境过滤，返窗口内总操作数 / 成功数 / 失败数 + 按动作分布（降序）+ 每日趋势（UTC 日）。**可移植 GORM**——repo 仅投影 `created_at/result/action` 行、**日分桶 / 计数 / 成功率全在 Go 侧 service 算**（禁 `DATE()`/`date_trunc` 方言函数，保 Postgres 可切），分层 router→handler→service→repository、handler 不碰 GORM。前端复用 FR-32 看板范式（环境 Combobox 可清回全部 + 时间窗 Tabs 近 7/30 天 + StatCard KPI 网格 + recharts 趋势折线 / 动作排行柱状），动作枚举复用 FR-7 审计页既有中文 i18n 映射。集成测试真连 MySQL 验聚合 / 过滤 / 窗口上限 / 空结果序列化。

### 修复
- 审计动作中文标签补全反向抓取受管子动作（修复 FR-7/FR-58）：审计日志页与服务分析页（FR-73）的「动作」列把 `file.reverse-fetch-scan/submit/ingest/cancel`（FR-58 受管任务两段式新增的写动作枚举）直接显原始英文 key——这几个枚举随 FR-58 落库但当时漏配 `audit.action.*` 中文映射（真机服务分析页动作分布暴露）。补 4 条映射（反向抓取·扫描 / 提交 / 落库 / 取消），审计 / 分析两页动作列恢复全中文。纯前端 i18n。
- 文件树有效预览页选服后整页白屏（修复 FR-45）：整文件来源（wholeFile，无键路径）的逐键来源 `path` 经 `toProvViews` 直传 nil 切片，序列化为 JSON `null`；而前端契约声明 `path` 为 `string[]`，`FileEffectivePreview` 的 `src.path.length` 对 `null` 抛 `TypeError` 致 React 整页白屏（真机选服即触发；前端单测此前用 `path:[]` 模拟数据，未覆盖后端真实下发的 `null`，故验证门漏掉）。控制面 `toProvViews` 把 nil path 归一为 `[]`（配置有效预览 FR-22 与文件树预览 FR-45 共用此转换，`sources` 与 `deletions` 的 path 一并受益）；补 `toProvViews` 序列化单测守护 `path` 恒为 `[]` 非 `null`。
- 可观测看板环境筛选可一键清回全部聚合（修复 FR-63，纯前端）：看板环境筛选选中某环境后无法清回「全部聚合」（空值 = 聚合全部）。为 `Combobox` 增加可选清空能力（值非空时显示清空按钮、点击置空），看板启用之；清空即把环境置空、指标按全部环境聚合刷新。

## 0.9.1（2026-06-23）

### 修复
- agent 文件树原子落盘在 Windows 上并发竞争致间歇异常（增强 FR-14 / FR-57，agent 侧，控制面不涉）：真机 E2E（Paper 1.20.1 + BeaconAgent 0.9.0）暴露——文件树落盘的「写临时文件 + 改名」原子写在 Windows 上间歇抛 `NoSuchFileException`（如 `file-tree.applied.json.tmp -> file-tree.applied.json`）异常栈、首次落盘可能失败（下个同步周期才自愈）。根因：`AppliedFileManifestStore` / `FileMirrorWriter` / `SnapshotStore` 三处各自用**固定临时文件名**（`*.tmp` / `*.beacon-tmp`）做原子写，而 `FileTreeApplier.apply` 可由文件树长轮询循环 / SSE `file-changed` / 运维 `resync` 三路并发触发——两轮落盘抢同一临时文件，一方 `Files.move` 走后另一方 `move` 找不到源即抛；且原子写未对 `ATOMIC_MOVE` 不支持 / 目标被杀软·索引器短暂占用做兜底，异常还直接逃逸到 Bukkit 调度器。修复：抽出统一原子写原语 `AtomicFileWriter`（**唯一 UUID 临时文件名**杜绝并发抢占、`ATOMIC_MOVE` 不支持时回退非原子 `REPLACE_EXISTING`、瞬时 `FileSystemException` 与多线程并发覆盖同一目标的 `AccessDeniedException`（Windows `MoveFileEx` 共享冲突）走**抖动退避**有限重试（抖动打散并发线程的重试对齐、避免反复撞同一目标锁窗口）、失败清理临时文件不残留、父目录 best-effort fsync），三处落盘器统一改走该原语（顺带补齐 [ADR-0010](docs/adr/0010-file-tree-hosting-blob-channel.md) 决策4 所记 `SnapshotStore` 落盘未 fsync 的缺口）；`FileTreeApplier.apply` 加锁**串行化**消除清单读改写竞态，末尾清单写入失败按 fail-static 兜住（保留既有镜像、下轮重试，不抛未捕获异常到调度器）。新增并发落盘单测（`FileMirrorWriterTest` / `FileTreeApplierConcurrencyTest`，旧实现下稳定复现、修复后 5 次重跑全绿）把此前仅真机暴露的竞态下沉为自动化回归。
- 看板「子服(bukkit)」区块「在线服务器数」错含 BC 代理（修复 FR-43）：`GET /admin/v1/metrics/summary` 的 `onlineServers` 此前取全部在线实例数，致子服区块显示的「在线服务器数」把 bungee 代理一并计入（如 1 子服 + 1 代理显示 2）。改为仅计 `role=bukkit` 子服（与该区块语义及平均 TPS·内存·CPU 口径一致；代理数另由 `bc.proxyCount` 表达），`API.md` 同步口径说明。
- 控制面看板 / BC 面板 / 趋势在配置稳态下负载指标全为 0（修复 FR-32 / FR-34，agent 侧）：agent 此前**仅在配置长轮询 / SSE 返回 200（配置 md5 变更）时**才上报一帧负载指标，稳态配置不变恒 304 → 采集供给（人数 / TPS / 内存 / CPU 与 BC 专属 proxy 指标）从不被调用 → 控制面内存注册表里每实例的负载指标恒为零值，采样器忠实地把这堆零值每 tick 落 `metric_sample`，致看板总览 / BC 面板 / 历史趋势全 0（仅在频繁改配置时偶现真值，且控制面重启后注册表清零即再不回填）。真机实测此缺陷下运行中实例的 `uptimeMs` / `threadCount` / `tps` 等恒为 0（JVM 运行时长不可能为 0，正是采集从未执行的铁证）。修复：`AgentLifecycle` 新增独立的**周期性指标上报循环**（与心跳同周期、但与配置变更解耦），注册成功后首跳即发（重连 / 重启后尽快点亮看板真值）、其后每心跳周期续杯，把当前一帧负载指标持续刷进控制面注册表；全程经 `runAsyncDelayed` 异步、绝不阻塞 MC 主线程，采集 / 上报失败均已回退（fail-static 不变）。新增「配置稳态 304 下周期循环仍持续上报真实指标」单测复现并守护（修复前该用例 `reportCalls` 恒 0）。

### 变更
- BC 后端可达性探测由 MC status-ping 改 TCP 连接（FR-34，[ADR-0035](docs/adr/0035-backend-reachability-tcp-connect.md) 修订 ADR-0025 决策1/3 的探测机制，见 [docs/specs/bc-proxy-metrics.md](docs/specs/bc-proxy-metrics.md)）：真机暴露——在线、玩家可正常连入的代理后端常因开启转发（bungeecord / 现代 proxy forwarding）而**不应答** MC server-list-ping（外部裸 status-ping 实测 TCP 握手成功但 status 请求 recv 超时），致 `ServerInfo.ping` 对可达后端**恒判不可达**（看板「后端可达性」恒 0/N，加大 ping 超时无效——后端根本不应答而非慢）。改为对代理目录里每个后端的 socket 地址并发发起一次带超时的 **TCP 连接探测**——端口可连即可达（RTT 取连接耗时）、连接被拒 / 超时即不可达；下沉为 core 平台无关纯 JDK `TcpBackendProbe`（与聚合纯函数 `BackendReachability` 同包、含真实 socket 单测），bungee 壳 `BungeeProxyMetricsCollector` 仅取各后端 `socketAddress` 委托、在守护线程池并发**不碰 MC 主线程**。可达性 / 延迟语义、上报契约、`metric_sample` 落库列、前端展示**零改动**（仅换探测实现）。另加 `[BC可达性]` 去重 WARN：探测异常 / 空目录时变化才打一条便于运维定位（不刷屏）。
- 管理台各页筛选统一为可编辑下拉框 + 进入即默认拉全部（增强 FR-51，纯前端）：实例与健康 / 代理服 / zone / 看板等页的环境 / 大区 / 小区筛选此前为裸文本框且需手动输入才出数据。现统一为带下拉箭头指示、候选来自系统（namespaces / instances / zone 汇总）的可编辑 `Combobox`，进入页面即以「全部」（留空聚合全部环境）默认拉取数据、不再要求先输入；候选复用既有 list 端点，无后端改动。

## 0.9.0（2026-06-23）

### 变更
- 文件树结构化深合并改无损（FR-57，增强 FR-44，[ADR-0034](docs/adr/0034-file-tree-lossless-merge.md) 取代 ADR-0029「值归一化可接受」一条，见 [docs/specs/file-tree-lossless-merge.md](docs/specs/file-tree-lossless-merge.md)）：通道B 多层结构化文件（`.yml`/`.yaml`/`.json`/`.properties`）的按键深合并此前复用配置中心 `merge.MergeDataID`，会 parse→reserialize **归一化叶子标量值并丢注释**（`007`→`7`、`1.10`→`1.1`、`2026-06-22`→时间戳、JSON 大整数失精度 `…678`→`…680`）——而通道B 托管的是第三方插件**死认文本**的磁盘配置，归一化是 bug。现改为**无损深合并**：`internal/merge` 新增 `MergeDataIDLossless`/`MergeDataIDLosslessWithProvenance`（**YAML 走 `yaml.v3` 的 `yaml.Node` 节点级递归合并、保叶子原文 token 与 Tag/Style 及头/行/脚注释；JSON 走 `json.Decoder`+`UseNumber()` 保大整数/浮点精度；properties 行式保 key 前置注释与原值文本**，不引新依赖），`internal/filetree` 的深合并分支（`Resolve` 与 `ResolveWithProvenance` 两处）改调无损版。**合并语义完全不变**（标量覆盖 / map 深合并 / list 整替 / 高层 `null` 删键 / 确定性键序与 md5 幂等，由「无损渲染再 parse 与 `MergeDataID` 类型模型逻辑相等」交叉测试钉死），**单层短路字节透传 / `wholeFileOverride` 豁免 / 坏内容回退整文件**三条不变（另：含锚点 / 别名 / `<<` 合并键的 YAML 走整文件回退最高层、不深合并，避免节点级合并产出悬空别名坏文件；properties 无删键、值 `null` 当普通字符串保留，均与有损语义对齐），`ResolveWithProvenance` 每文件 `content`/`md5` 仍与 `Resolve` 逐一致（FR-45 交叉测试守护）。**配置中心（通道A）维持 `MergeDataID` 有损不动**（类型化存储归一化可接受，且改它会让全集群配置首轮 md5 变→全量重拉，代价不可接受）。⚠️**升级 churn（一次性）**：多层结构化文件的合并后 md5 由有损渲染改为**无损渲染**（比 FR-44 又变一次），控制面升级后 agent 首轮一次性重取重写盘（内容更正确）；**单层文件 md5 不变**（仍字节透传）。

## 0.8.0（2026-06-22）

### 新增
- 文件树结构化深合并 + 按文件整文件豁免（FR-44，[ADR-0029](docs/adr/0029-file-tree-structured-deep-merge.md) 取代 ADR-0010 决策1，见 [docs/specs/file-tree-deep-merge.md](docs/specs/file-tree-deep-merge.md)）：通道B 文件树此前对每个 path 整文件覆盖，无法表达「一份基线 + 各层小增量」。现结构化文件（`.yml`/`.yaml`/`.json`/`.properties`）**当有 ≥2 层贡献时**跨 global/大区/小区/单服 四层**按键深合并**（复用 `internal/merge`：标量覆盖 / map 深合并 / list 整替 / 高层 `null` 删键 / 固定键序与 md5，与配置中心同一套语义与幂等），把通道A 的深合并能力带给「无法接入 agent API」的第三方插件——控制面渲染合并后整文件、agent 镜像落盘逻辑零改、第三方插件照旧从磁盘读到合并结果并热重载。**单层结构化文件字节原样透传**（不 parse/reserialize，杜绝 `007`→`7`/日期转时间戳/`1.10`→`1.1`/JSON 大整数精度丢失/纯注释清空等有损往返）。非结构化文件（脚本 / lang 等）维持整文件覆盖；`file_object` 新增 `whole_file_override` 标记（API `POST /admin/v1/files` 可传 `wholeFileOverride`、文件视图回显），**任一层标即整 path 强制整文件覆盖**（保注释、不被重渲染打乱）。结构化文件坏语法在 Create/Publish/Import 即被拒 `CONTENT_SCHEMA_INVALID`（与通道A 发布校验对齐）；运行期某层仍解析失败则该 path 回退整文件取最高层（兜底、一坏不拖垮整树）。manifest 的单文件 md5 改为**合并后整文件**的指纹。⚠️**向后不兼容**：**多层**结构化文件按键合并会经 parse→reserialize **归一化值**（前导零 / 日期 / 版本号 / JSON 大整数等，详见 ADR-0029 后果），升级后生效结果可能变、注释丢失；单层文件不受影响。现网升级前须复核**多层**结构化托管文件、对不宜合并者标 `wholeFileOverride`；升级首轮多层结构化文件会因 md5 语义变化一次性重取重写盘。
- 文件树有效预览 + 逐文件/逐键来源 provenance（FR-45，沿用 [ADR-0013](docs/adr/0013-admin-effective-config-preview-and-provenance.md) 模式扩展到 [ADR-0029](docs/adr/0029-file-tree-structured-deep-merge.md) 文件树合并，见 [docs/specs/file-tree-effective-preview.md](docs/specs/file-tree-effective-preview.md)）：把 FR-22 的有效配置预览 + 逐键来源扩展到通道B 文件树。新增 admin 只读端点 `GET /admin/v1/files/effective?namespace=&serverId=&group=&zone=`（形参对齐 `configs/effective`），预览某目标合并后的有效文件树——逐文件给出合并 `content`/`md5` + 来源：结构化非豁免文件按 `merge.MergeDataIDWithProvenance` 产出逐叶子键最终来源层（global/大区/小区/单服）与被高层 `null` 减量删除且最终不存在的键；非结构化 / 标 `wholeFileOverride` 豁免 / 坏内容回退的文件标 `wholeFile=true`、来源为单条空路径（= winner 层）。provenance 经 `filetree.ResolveWithProvenance` 平行纯函数计算（与 `Resolve` 同一套 per-path 分桶 + winner + 分流判定），**不改 `Resolve`/`merge` 这条 agent 下发热路径**；以「每个 path 的 `content`/`md5` 对任意候选集恒等于 `Resolve`」交叉测试钉死、防双实现漂移。端点不挂长轮询、不强制注册（同 FR-22 克制）。管理台新增只读「文件树预览」页（`/file-preview`，选服 → 列文件 → 看合并结果 + 逐键/整文件来源徽标 + 豁免与被删键标注），作为后续 FR-46 审核台 diff「期望合并值」一侧的数据源。
- git 单向导出镜像（FR-47，[ADR-0030](docs/adr/0030-git-export-mirror.md)，见 [docs/specs/git-export-mirror.md](docs/specs/git-export-mirror.md)）：在不动真源、不引重型件的前提下，把配置 / 文件树的**源层**（global/大区/小区/单服 各层原始内容，非合并后的有效配置）按目录结构**单向导出**到一个 git 仓——备份 / 灾备 / 外部可见、可 `git log` 翻历史。**git 仓是单向派生镜像、绝不作第二真源**：数据只从 MySQL 单向流向 git，永不回灌、不参与 agent 下发或有效配置解析（守架构不变量 #3）。发布 / 回滚 / 改派事务**提交成功后**、与 `ChangeNotifier` 长轮询唤醒**并列**触发导出（可选注入 `SetGitExporter`，未注入即 no-op），导出在**单 worker goroutine 串行异步 best-effort** 跑——发布请求线程只投信号立即返回、绝不做 git IO，git 任一步失败**仅 WARN、绝不回滚发布 / 绝不阻断主流程 / 绝不影响下发**。commit message 带审计信息（操作者 / 动作 / 对象 / 版本）。**敏感不泄密**：FR-20 标 `sensitive` 的配置项导 `enc:v1:` **密文**（导出源直读原始行、不解密，密钥不入 git）；`file_object` 新增 **`sensitive_excluded` path 级标记**（`POST /admin/v1/files` 可传 `sensitiveExcluded`），置真则该文件**整体不导出**到 git（库内保留、下发不变，防反向抓取来的第三方插件明文 DB 密码落 git）；远程推送凭据走 env（`BEACON_GIT_EXPORT_REMOTE_TOKEN`）不入库。新增 `internal/gitexport` 纯逻辑包（源层→快照 / 目录布局 / 敏感排除 / commit message，与 `merge`/`filetree` 平级、可穷举单测）+ `GitRepo` 端口接口隔离真正读写 git（与 ADR-0005 同构）。git 写入用 **go-git**（`github.com/go-git/go-git/v5`，纯 Go、契合单二进制 alpine、无需镜像装 git）经 `GoGitRepo` 适配实现。新增配置块 `git-export`（默认关）。灾备恢复走手动 / 脚本化重导入（保持单向、不引入入站同步 / 自动 restore）。
- 小区默认入口 + BC 默认服注入（FR-48，[ADR-0031](docs/adr/0031-zone-default-entry-and-bc-injection.md)，见 [docs/specs/zone-default-entry-bc-injection.md](docs/specs/zone-default-entry-bc-injection.md)）：修复「BC 动态注入子服却从不设默认/fallback 服 → 玩家加入报 `Could not connect to a default or fallback server`」。每个小区 `(group, zone)` 可在控制面唯一指定一个「默认入口」serverId（DB 权威、应用层校验须为已指派该 zone 的子服）。新增 `zone_default_entry` 表（GORM 可移植、`VARCHAR`+时间戳、`(namespace,group,zone)` 唯一、零方言）；新增 admin 端点 `GET/PUT/DELETE /admin/v1/zones/default-entry`（写端点 readonly→403），set/clear 在事务内连同审计（`zone.set-default-entry` / `zone.clear-default-entry`）原子完成、提交后唤醒拓扑 watch。发现（`/beacon/v1/agent/discovery`）与实例视图新增布尔字段 `zoneDefaultEntry`（命中默认入口的 bukkit 为 true、其余 false、bungee 恒 false；渲染时由 `ZoneService` 读 DB 标记、`InstanceService` 经注入解析器获取，handler 不碰仓库；旧 agent 忽略未知字段向后兼容）。BC agent 既有「同步子服目录」async 循环注入子服后，按纯逻辑 `DefaultEntrySelector` **只**据本代理 `config.yml` 的 `proxy.home-group`/`proxy.home-zone`（数据面路由配置，声明「本代理服务哪个小区」，非 zone 归属声明，不违反 [ADR-0004](docs/adr/0004-zone-authority-control-plane.md)）命中的在线默认入口选默认服——再把它置于每个 BungeeCord 监听器 `server-priority` 列表首位（公开 API、幂等去重、不反射）。**未配 home-zone / 该 zone 在 Beacon 未设默认入口 / 默认入口当前不在线 → BC 不设任何默认服，并打一条带 group/zone 上下文的中文 WARN**（去重不刷屏，告知运维去 Beacon 配默认入口）；玩家此时遇 BungeeCord 原生「无默认服」拒绝（明确信号），**绝不被静默落到非大厅服**（不再回退「取首个在线 bukkit」——静默落错服跳过大厅有风险）。多台 BC 配同一 home-zone 共享同一默认入口。注入子服 + 设默认服打 INFO 中文日志。agent-api `ServiceInstance` 加 `zoneDefaultEntry`（缺键 false，向后兼容）。
- 实例主动下线态（FR-49，见 [docs/adr/0032-instance-active-offline-state.md](docs/adr/0032-instance-active-offline-state.md) 与 [docs/specs/instance-active-offline-state.md](docs/specs/instance-active-offline-state.md)）：管理台「下线」此前只删内存条目，agent 下一跳即重连复活、日志刷屏。现做成**完整下线态**——新增 `server_offline` 拒绝表（与 `server_drain` 同构、软删可移植），主动下线事务内落 DB 拒绝态 + `instance.offline` 审计、提交后移出内存可用集；注册（register）前查拒绝表，命中返**专门错误码 `403 INSTANCE_OFFLINE_REJECTED`**（区别于 `404 NOT_REGISTERED` / `409 DUPLICATE_SERVER_ID`，重复 serverId 守卫不受影响），控制面重启仍生效。agent 收 `403` 进新生命周期态 `OFFLINE`：停止退避猛打、改按大间隔降频探测重注册、仅首次进入 WARN 一次不刷屏，**与 `DEGRADED`（控制面不可用）严格区分**、fail-static 不变（不清快照、不阻断玩家）。新增 `DELETE /admin/v1/instances/{serverId}/offline`（取消下线，软删 + `instance.online` 审计，无标记→`404 OFFLINE_NOT_FOUND`）与 `GET /admin/v1/instances/offline`（列下线标记）；下线/取消下线均为写方法（readonly→403）。**心跳热路径不查库**（下线在线实例移出内存→心跳 404→重注册被拒收敛，无每跳 DB IO）。**主动下线 ≠ drain（排空、仍可连）≠ 健康 TTL（自动衰退）**，三者职责分离。管理台「实例与健康」页下线改为**按行直接操作**（namespace 取自该行、不再强制先筛环境），并新增「已主动下线（拒绝接入）」区块支持取消下线。⚠️真机维度（真 agent 被拒后停止重连、取消后恢复）待真机验证。
- 按需拓印回写 + 前端审核台（FR-46，沿用 [ADR-0027](docs/adr/0027-reverse-fetch-channel-and-security.md) 命令通道 + [ADR-0013](docs/adr/0013-admin-effective-config-preview-and-provenance.md)/[ADR-0029](docs/adr/0029-file-tree-structured-deep-merge.md) 合并与来源，未引入新 ADR，见 [docs/specs/imprint-review-console.md](docs/specs/imprint-review-console.md)）：把 FR-39「在线实例反向抓取」从「抓上来即落库」升级为**可控审核台**。复用 FR-39 命令通道（`agent_command` + SSE `command-pending` + agent 读整棵 `plugins/` 树回传，**agent 零改动**），命令载荷加 `mode=imprint` + 目标 `path`：admin 选一台在线服 + 一个文件触发拓印 → 控制面收到回传时**不 ingest 落库**，而是从回传树取该 `path` 的磁盘原文**转存到命令瞬态列 `imprint_content`**、命令转新状态 `ready`（指定 path 不在回传树中即 `failed`）。admin 拉 `GET /admin/v1/imprints/{commandId}/diff?scope=&group=&zone=&target=` 看**本地实际内容 ⟷ 期望合并值**（期望侧复用 FR-45 `ResolveWithProvenance` 按并入层视角解出该 path 的覆盖链合并 `content`/`md5` + 逐键来源）；选并入层（单服/小区/大区/全局）+ 目标键。`POST /admin/v1/imprints/{commandId}/confirm` 带 `reviewedMd5` 过**单人自审门**——须等于命令转存内容 md5（看过 diff 才拿得到，盲确认 → 412 `IMPRINT_REVIEW_MISMATCH`），通过后复用 `FileService.Create`（该层 path 首次）/`Publish`（已存在）落为**该层整文件覆盖**、写 `file.imprint` 审计、命令转 `done` 并清空瞬态内容 → 走通道B 既有长轮询 / SSE 正常下发（控制面**零新增下发路径**）。命令状态可经 `GET /admin/v1/imprints/{commandId}` 轮询至 `ready`。触发记 `file.imprint-fetch`、确认落库记 `file.imprint`（detail 均**不含文件内容**，沿 ADR-0027 决策7）；瞬态内容确认 / 失败 / 过期即清（比 FR-39 永久落整棵树**暴露更少**）。**严守边界**：不做全自动 / 后台双向同步（改动必经控制面人确认，守架构不变量 #1）、不引入多人审批 / 变更请求实体（单人自审门即可）、不抓运行时数据文件（沿 FR-39 限 `plugins/` + 排除 `.jar`/二进制 + 上限 + 双校验）。管理台新增「拓印审核台」页（`/imprint`，选在线服 + 文件 → 触发 → 轮询至 ready → Monaco DiffEditor 展示期望 ⟷ 实际 + FR-45 逐键来源徽标 → 选并入层 + 预览 → 确认同步），复用 FR-23 既有 `CodeEditor` diff 模式（不扩重量级在线编辑）。
- 环境（namespace）增删改查补全（FR-53，增强 FR-6，未引入新 ADR，见 [docs/specs/namespace-crud.md](docs/specs/namespace-crud.md)）：环境此前只有列表 / 新建，补齐**改名**与**删除**。新增 `PUT /admin/v1/namespaces/{code}`（改显示名 `name`，`code` 为不可变身份键不改；环境不存在 `404 NAMESPACE_NOT_FOUND`）与 `DELETE /admin/v1/namespaces/{code}`（**删除守卫**：环境下有已注册实例→`409 NAMESPACE_HAS_INSTANCES`、有已指派 zone→`409 NAMESPACE_HAS_ASSIGNMENTS`、有配置→`409 NAMESPACE_HAS_CONFIGS`、有文件树→`409 NAMESPACE_HAS_FILES`、有覆盖集→`409 NAMESPACE_HAS_OVERRIDE_SETS`，各拒因清晰区分、命中即禁删且不审计；守卫全过才**硬删**——namespace 表无软删需求，删除仅在环境内已无在用数据时放行，无「同 code 软删后重建」诉求故不引软删列）；二者皆写方法，readonly 角色经 `readonlyWriteGuard` 403。改名 / 删除分别在事务内连同 `namespace.update` / `namespace.delete` 审计原子完成（operator 由认证态派生、detail 不含敏感数据）。守卫查在用数据复用既有能力：实例数读内存注册表（`Registry.CountByNamespace`）、zone 指派 / 配置项 / 文件树 / 覆盖集各读其仓库的 `CountByNamespace`（均按未软删计）。删除守卫含**文件树 / 覆盖集**——二者同属该环境的「配置数据」，且 `file_repo` 等纯按 `namespace_code` 字符串定位，若漏守卫硬删会留下孤儿行、运维同 code 重建环境后静默重新归属并下发，故纳入守卫以忠于 PRD「已有配置则禁删」之意图。管理台「环境管理」页在既有列表 / 新建上扩展每行「改名」（Dialog）与「删除」（二次确认 AlertDialog），守卫拒删的中文错误经消息提示。**边界**：不做级联删除、不改 `code`、不引 namespace 软删。
- 代理服管理页（FR-52，沿用 FR-34/FR-36/FR-48 既有决策，未引入新 ADR，见 [docs/specs/proxy-management-page.md](docs/specs/proxy-management-page.md)）：新建独立管理页 `/proxies`，集中、透明展示某环境下所有 BC（bungee 代理）运行态——状态 + 底层参数（在线连接数 / JVM 线程 / 运行时长 / 后端可达性·延迟，FR-34）、后端子服清单（FR-36）、所属小区默认入口（FR-48）、所属大区 / 小区，逐台一卡，让运维完整了解 BC 状态。复用既有端点：`GET /admin/v1/instances?role=bungee`（拉 BC 实例）+ `GET /admin/v1/zones/default-entry`（按 zone 索引默认入口）。配套把控制面**已采集、此前仅在 `metrics/summary.bc` 聚合暴露**的每台 BC `proxy` 指标补暴露到逐实例视图（`instanceView` 加 `proxy` 对象，仅 bc 非零、bukkit 恒零；加法且向后兼容、无新端点 / 新采集 / 新 DB 列）。纯只读呈现既有事实，不含玩家名单 / 身份，不做任何写操作 / 调度。所属小区默认入口按 **group+zone 复合键**匹配（默认入口唯一键为 `(namespace, group, zone)`、同名 zone 码在不同大区是不同小区），避免仅按 zone 索引时后写覆盖先写导致跨大区串值。⚠️浏览器目视维度待真机验证。

### 变更
- zone 指派表单改 API 拉取下拉并加校验（增强 FR-40）：`ZonesPage` 的「新增 zone / 指派」对话框此前环境 / serverId / 大区 / 小区全是手填文本框，易填错且无约束。现改为从系统拉取的下拉选择（环境来自 `listNamespaces`、大区 / 小区取 zone 汇总与实例列表并集、serverId 来自实例列表且仅列 bukkit 子服——与后端校验一致排除 BC 代理）；提交前校验必填项缺选与非法值（取值须落在 API 候选内），备注仍为自由文本。仅改输入方式，指派业务行为不变。
- 控制面状态页眉（FR-33）由横跨顶部的全宽页眉收进右侧主内容区顶部（侧边栏顶部保留「Beacon 管理台」品牌标题），纯 UI 重定位，指标内容与数据源不变。
- 可观测看板 BC / 子服双区块拆分（FR-43，扩展 [ADR-0023](docs/adr/0023-control-plane-observability-dashboard.md)，见 [docs/specs/dashboard-role-split.md](docs/specs/dashboard-role-split.md)）：完成 FR-32/FR-34 既定但未尽的角色分离。控制面把**平均内存**（`avgMemUsed` / `avgMemMax`）的口径由「÷全部在线实例」改为「仅 `role=bukkit`」，与平均 TPS·CPU 三者统一（消除 bc 堆字节混入子服内存均值的失真，无 bukkit 在线时内存均值为 0）；趋势 `Downsample` 桶内内存均值同步改为仅算 bukkit；`GET /admin/v1/metrics/summary` 的每服明细新增 `role` 字段（`bukkit` / `bungee`）。管理台 Dashboard 整体重组为「子服(bukkit)」与「BC 代理」两大区块——子服区为 bukkit 口径的总览卡片 + 趋势图 + 子服明细，BC 区为 bc 维度面板 + bc 明细，每服明细按角色分组呈现。仅聚合口径修正与展示重组，不新增指标 / 采集 / DB 列 / 端点，仍只展示负载数字、不含玩家名单 / 身份。
- agent `/beacon` 主命令帮助完善（FR-54，增强 FR-17，见 [docs/specs/beacon-command-help.md](docs/specs/beacon-command-help.md)）：双端壳新增 `help` 子命令（含权限提示的标题 + 用法首行 + 各子命令一行用法）、无参 `/beacon` 改打印完整用法（而非仅一行）、未知子命令 / 错参经 TabooLib 内置 `incorrectCommand` 回调回**中文**友好提示（回显出错片段 + 用法，取代默认中英双语 generic 文案），各子命令注册带 `description` 提升补全 / 帮助可发现性。全部帮助 / 提示文案仍单一收敛在 core 的 `OpsCommandText`（由 `Subcommand` 权威清单派生 `USAGE_LINES`/`HELP_LINES`，双端壳共用、防文案漂移，守 [ADR-0005](docs/adr/0005-agent-transport-codec-abstraction.md) core 不依赖平台库）；只补命令帮助 UX，不新增任何运维能力、不依赖远程下发（FR-11）。
- 维度输入统一可编辑下拉 combobox（FR-51，增强 FR-6/FR-37/FR-40，纯前端，见 [docs/specs/dimension-combobox.md](docs/specs/dimension-combobox.md)）：管理台「环境 / 大区 / 小区 / serverId」四类维度输入此前不一致——筛选框是裸文本框（无候选提示）、表单是原生 `<select>`（只能选不能输新值）。现统一为新增的 `Combobox` 组件（`web/src/components/ui/combobox.tsx`，基于既有 `radix-ui` Popover + Input 自实现、不引新依赖），按场景区分可编辑性：筛选框 / 可新建维度的表单为「可编辑」（候选来自 API 但允许键入列表外新值），纯选择处（zone 指派 / 反向抓取目标 / 配置 server 覆盖目标等须为已存在项）为「严格选」（键入仅过滤、不接受列表外值）。覆盖实例与健康页 / 审计页筛选、zone 指派表单、新建配置 / 导入到组 / 反向抓取对话框；集群拓扑页环境改为严格下拉并**默认选中第一个环境直接出图**（不再需手动输环境才出图）。候选来源复用既有 list 端点（namespaces / instances / zone 汇总），无后端改动、无新 ADR；role/status/format/覆盖层等枚举类下拉保持现状不动。
- zone 归派看板汇总区树形化（FR-55，增强 [FR-35](docs/PRD.md)，见 [docs/specs/zone-assignment-summary-tree.md](docs/specs/zone-assignment-summary-tree.md)）：`ZonesPage` 的 zone 汇总此前是页面**底部**一张把大区 / 小区拍平成同级行的扁平表格（大区 / 小区 / 服数 / 在线数）。现改为**页面上方**的「大区 → 小区 → 子服」三级**树形节点图**——大区为一级节点、小区为二级节点、子服为三级叶节点，集群归属层级一眼可读。服数 / 在线数仍**直取 `zoneSummary`（`ZoneStatView`）**、口径与原表格完全一致（服数 = DB 指派数、在线数 = 在线注册数），大区为其下小区合计；子服叶子复用既有看板模型 `buildKanbanModel` 的分桶结果（按 serverId 排序、BC 代理已排除），不另发请求。新增纯函数派生 `web/src/pages/zones/summaryTree.ts`（`buildSummaryTree`，计数取自 summary、子服来自模型并集，稳定排序，可穷举单测）+ 展示组件 `ZoneSummaryTree.tsx`（递归渲染、复用 `Badge` 与 ServerCard 同款在线状态点配色，零新依赖）。纯前端展现重组，**不动**拖拽指派 / 改派看板交互本体，后端零改动、无新 ADR。
- 前端 i18n 框架接入 + 全站文案 key 化（FR-50，增强 FR-6/FR-7/FR-21，[ADR-0033](docs/adr/0033-web-i18n-framework.md)，见 [docs/specs/web-i18n.md](docs/specs/web-i18n.md)）：管理台全部可见文案此前硬编码在各组件里，无单一真源、无法支撑多语言；审计 `action` 直接展示后端英文枚举（`config.publish` 等），运维不可读。现引入 **react-i18next + i18next** 完整框架（本期只交付 **zh-CN 全量**，框架就绪后加语言只需补一份资源文件、组件零改动），i18n **同步初始化 + 资源内联**（`lng`/`fallbackLng` 均 `zh-CN`，保证测试环境 `t()` 同步返回真实文案、不出裸 key）。全站硬编码中文（导航 / 标题 / 按钮 / 表头 / 占位符 / 空态 / 提示 / label / 对话框）搬到 `web/src/i18n/locales/zh-CN.ts` 经 `t('key')` 取用，key 分层（`nav.*`/`common.*`/各页域 + `status.*`/`role.*` label），同义文案归并 `common`（DRY）；zh-CN 值**逐字等于原文案**（等值迁移、渲染文本不变，既有断言中文的测试基本不动）。状态 / 角色 label 一并 key 化但**保留当前可见文本**（角色 `bungee→BC 代理`/`bukkit→子服` 中文不变；健康状态 `online`/`lost`/`offline` 等原本显示英文枚举的保留英文原值，不擅自改中文）。审计 action 经 `audit.action.<枚举>` 键族 + `defaultValue` 回退映射成中文（**后端不改、仍返英文枚举**），未知枚举回退原文不裸 key。zh-CN 资源成为前端文案单一真源。**纯前端、控制面零改动、未引入除 react-i18next/i18next 外的新依赖**。⚠️浏览器目视维度（各页文案正常、无裸 key）待真机验证。

### 修复
- 配置导入·上传 / 反向抓取含 agent 自身目录被整批拒绝（FR-38 / FR-39 归真，方案 D，见 [ADR-0028](docs/adr/0028-allow-hosting-agent-self-dir.md)）：真机 E2E 暴露——agent 反向抓取读盘必然带上自己的 `plugins/BeaconAgent/`（含 `config.yml` / 快照等），这些被 ingest 上传后命中控制面 `normalizePath` 的保留目录闸（commit `e7a0517` 引入），而 `FileService.Import` 是"任一不合法即整批拒绝"→ 整个 ingest `400 INVALID_PATH`、命令转 `failed`、零文件落库，**反向抓取对任何装了 agent 的在线服 100% 失效**；上传一份含自身目录的真实 `plugins/` 同样整批被拒。修复：**放开控制面 `normalizePath` 对 `BeaconAgent` / `BeaconAgentProxy` 顶段的拦截**（FR-41 env 注入已使 `config.yml` 非身份真源、托管自身目录无身份污染），自我保护下沉到 agent 侧唯一一道 observe-only 闸——`FileTreeApplier` 对自身目录顶段只观测不写回（不取 / 不写 / 不删，但写入 applied 清单视为已收敛避免 churn，commit `dcbbd94` 已在）；穿越 / 绝对 / 反斜杠 / 空仍硬拒（落盘逃逸边界不退化）。一处后端改动同修 FR-38 + FR-39，无需改 agent / 前端、无需重打 jar（详见 [docs/specs/file-tree-hosting.md](docs/specs/file-tree-hosting.md) §3.1）。
- zone 分配排除 BC 代理（FR-8/FR-35）：zone 是给 bukkit 子服的、BC 代理（role=bungee）不该有 zone，此前前后端零角色过滤、BC 可被误指派进 zone。现前端 zone 看板 `buildKanbanModel` 构建未指派池与 zone 桶时排除 `role==='bungee'`（BC 既不进未指派池、也不可拖入 zone 桶）；后端 `ZoneService.Assign` 做纵深防御——取注册表实例，确为 bungee 即拒为 `400 ZONE_NOT_ASSIGNABLE_TO_BC`（离线无角色事实可凭则沿用既有逻辑），bukkit 子服照常放行。
- 管理台主内容区滚动锁死：`Layout` 的 `<main>` 此前为 `overflow-hidden`，而它是定高 `h-screen` 列下的 `flex-1` 子项——普通堆叠页（看板 / 审计 / 实例 / 环境 / 拓扑 / zone）内容一旦超过视口高度即被整体裁在左上角、无法滚动看全。改为 `overflow-y-auto`：超高内容纵向可滚动；自管满屏页（配置中心 / 文件树预览 / 拓印审核台）以 `h-full` + 内部独立滚动适配、不会触发主区滚动条，行为不变。并修正配置落地页（`ConfigsPage` 根容器误用 `h-screen`=100vh，比 `<main>` 内容盒高约一截）改 `h-full` 消除主区多余滚动条与编辑器下方死滚动空间，与另两张满屏页一致。
- 可观测看板 KPI 卡片过大：子服 / BC 区顶部统计卡片（`StatCard`）此前 padding 偏大、主数值 `text-2xl`、图标 `size-5`、网格 `gap-4`，整体偏臃肿。现卡片改 `size=sm` 收紧内外边距、主数值降为 `text-xl`、图标降为 `size-4`、网格 `gap-3` 并收紧内部间距，视觉更紧凑协调；仅样式收紧，展示数据与口径不变。

### 安全
- 升级 `golang.org/x/crypto` 到 v0.52.0 + Go toolchain 到 1.26.4，清除 govulncheck 可达漏洞：FR-47 经 go-git 引入的 `golang.org/x/crypto/ssh` 系列（GO-2026-5017~5021 等，经 `GoGitRepo.push` 静态可达）+ go1.26.2 标准库项（`net/textproto`/`crypto/x509`/`net`/`net/http`，GO-2026-4918/4971/5037/5039）。`govulncheck ./...` 现报「0 vulnerabilities」、全量测试绿。**构建最低要求升至 go1.26.4。**

## 0.7.0（2026-06-22）

### 新增
- 配置导入·在线实例反向抓取（FR-39，见 [ADR-0027](docs/adr/0027-reverse-fetch-channel-and-security.md) 与 [docs/specs/config-import-reverse-fetch.md](docs/specs/config-import-reverse-fetch.md)）：在 FR-38「正向」上传导入之外做「反向」——运维可在管理台选一台**在线实例**为模板，命令其 agent 读取**当前真实落盘的 `plugins/` 文本配置**回传，控制面 ingest 入库为**组/实例级**文件树覆盖（复用 FR-38 通道B 整文件覆盖语义），免手工逐个上传。新建 **server→agent 命令通道**：新增 `agent_command` 表（GORM 可移植、`type`/`status` 落 `VARCHAR`、`payload`/`result_detail` 落 `TEXT`、零方言，真源属 DB——命令需持久/可审计/跨 SSE 断连重拉），命令生命周期 `pending → fetched → done/failed/expired` 经 CAS 迁移；复用 FR-24 SSE 流的 `command-pending` 事件（[ADR-0015](docs/adr/0015-sse-server-push-transport.md) 此前预留、现启用）唤醒目标 agent，agent 经 HTTP 拉命令详情、执行、回传。新增端点：admin `POST /admin/v1/instances/{serverId}/reverse-fetch?namespace=`（写操作 readonly→403，先校验目标在线→建 pending 命令 + `file.reverse-fetch` 审计→发 SSE，返回 202 命令视图）、agent `GET /beacon/v1/agent/commands`（拉最早待办并 CAS 标 fetched，无则 204）、agent `POST /beacon/v1/agent/files/ingest`（回传文件集，控制面入库前再校验后复用 `Import` 落覆盖）。**安全**：agent 读取限死真实 plugins 根内（`toRealPath` 容器校验 + 拒符号链接逃逸 + 纯字符串 path 守卫）、排除 `.jar`/二进制（NUL 字节 + 严格 UTF-8 探测）、单文件 1MB / 总量 64MB / 数量 2000 上限且**整批失败不留半截**，**agent 与控制面双校验**（控制面 `validateIngestFiles` 同口径再挡一道）；越界 path / jar → `400 INVALID_PATH`、超数量 → `422 TOO_MANY_FILES`、超总量 → `422 CONTENT_TOO_LARGE`、空集 → `400 INVALID_PARAM`（命令转 failed）。读盘只在 agent async 适配器线程、core 保持 TabooLib-free 且只经 `HttpTransport`/`JsonCodec` 抽象触达 HTTP/JSON（ADR-0005）。管理台配置中心新增「反向抓取」入口（选在线实例源 + 目标层/组/实例），触发即建命令、结果经命令状态/审计/文件树体现。读取限 plugins 内的文本配置事实、不读 jar/不碰玩家数据，守控制面只存事实边界。
- 管理面只读角色 + 运行时 API 密钥 + 密钥操作审计（FR-42）：引入 full（读写）/ readonly（只读）两级角色，外部服务可用一把**只读**密钥调 `/admin/v1/*` 读取拓扑/实例/zone 等事实、对任何写端点一律 403（"只读拒写"由鉴权中间件 `readonlyWriteGuard` 统一裁决，handler 不碰角色）。新增 `api_key` 表（GORM 可移植、**只存 SHA-256 哈希**、软删即吊销）、`internal/apikey` 叶子包（明文 `bk_` 前缀生成 + 哈希纯函数）、`/admin/v1/api-keys` 端点（创建/列出/吊销/重置）与管理台"密钥管理"页；密钥经独立头 `X-Beacon-Api-Key` 或 `Authorization: Bearer <bk_...>` 认证。明文仅创建/重置时一次性返回、**不可二次读取**（丢失只能重置轮换）；创建/吊销/重置写入既有 `audit_log`（operator=apikey:<名称>，明文不入 detail），复用审计页过滤可查。补充 [ADR-0009](docs/adr/0009-control-plane-auth-pulled-forward.md)（运行时密钥落库属新决策），不引 Redis/会话存储/鉴权框架（见 [ADR-0026](docs/adr/0026-runtime-api-keys-and-readonly-role.md) 与 [docs/specs/admin-readonly-role-and-api-keys.md](docs/specs/admin-readonly-role-and-api-keys.md)）。

### 变更
- 控制面 Go 模块路径由 `beacon` 改为 `github.com/wcpe/Beacon`（对齐仓库地址与 Go 社区惯例，便于将来被外部 import、规避与公共 `beacon` 模块潜在重名）：纯内部重构、运行时行为不变，仅源码 import 路径与构建版本注入路径（Makefile `VERSION_PKG` 与 release.yml ldflags `-X`）随之更新。

### 修复
- 文件树托管 / 配置导入硬化：拒绝 agent 自身 dataFolder 顶段（增强 FR-14 / FR-38）。两道闸闭环——控制面 `normalizePath` 把顶段为 `BeaconAgent` / `BeaconAgentProxy` 的 path 在 `/files` 与 `/files/import` 入库前拒为 `INVALID_PATH`；agent 侧 `FileTreeApplier` 接受壳层注入的 `protectedSegments`（bukkit 注入 `BeaconAgent`、bungee 注入 `BeaconAgentProxy`，core 不硬编码守 [ADR-0005](docs/adr/0005-agent-transport-codec-abstraction.md)），顶段命中即跳过该 path 不取/不写/不删并 WARN（守 [ADR-0010](docs/adr/0010-file-tree-hosting-blob-channel.md) 决策5 fail-static）。与 [FR-41](docs/PRD.md) env 注入身份相辅相成：env 兜身份事实跟机器走、保护路径兜本地 dataFolder 不被外部接管——一份 `plugins/` 同步整 zone 时，agent 自身 config / 快照不会被污染。严格顶段相等，`BeaconAgentX/foo` 不命中（详见 [docs/specs/file-tree-hosting.md](docs/specs/file-tree-hosting.md) §3.1）。

## 0.6.0（2026-06-21）

### 新增
- BC 代理专属指标与角色分流展示（FR-34，扩展 [ADR-0023](docs/adr/0023-control-plane-observability-dashboard.md)，见 [ADR-0025](docs/adr/0025-bc-proxy-metrics-and-netty-traffic.md)）：bc（bungee）agent 新增采集代理专属负载指标——在线连接数、JVM 线程数、运行时长、后端子服可达性（up/total）+ 到各后端平均 ping 延迟（`ServerInfo.ping` 异步探活，在 agent async 上报线程内有界等待汇总、绝不碰 MC 主线程），经 report 新增可选 `proxy` 子对象上报（仅 bc 填、bukkit/旧 agent 缺键向后兼容）。控制面 `runtime.Instance` 加 BC 字段（仅展示不参与决策），`metric_sample` 加 6 个可空列（`proxy_conn`/`thread_count`/`uptime_ms`/`backend_up`/`backend_total`/`backend_avg_latency_ms`，全基础类型 + `NOT NULL DEFAULT`、零方言、AutoMigrate 加列对既有行兼容、可切 Postgres），采样器一并落库；`GET /admin/v1/metrics/summary` 新增 `bc` 子对象（仅 `role=bungee` 聚合：代理数/连接/平均线程/后端可达性/平均延迟），既有 bukkit 聚合零改动无回归。管理台 Dashboard 新增「BC 代理」面板按角色分流展示上述 BC 指标，bukkit 视图不受影响。**网络吞吐入/出字节本期不采**——BungeeCord 公开 API 无干净 Netty pipeline 注入点（吞吐计数只能切进非公开实现 jar `PipelineUtils`），不做脆弱反射 hack、不引 BungeeCord 实现 jar、不留占位列/字段，标「待真机/待定」（详见 ADR-0025）。只采负载计数事实、不采玩家名单/身份（守看人边界 ADR-0022）。
- bc 后端归属事实上报：bc（bungee）agent 将其当前代理的后端子服 serverId 集合（取自 `ProxyServerDirectory`）经 register / report 附加可选 `backends` 字段上报，控制面存为实例只读内存事实（仅 bc 填、bukkit 恒空、旧 agent 缺键向后兼容），实例视图输出 `backends` 供集群拓扑 bc→bukkit 连线消费；只存事实不落 DB、不据它做调度决策（FR-36，见 ADR-0024）。
- 补齐 web 写操作审计（FR-7/FR-30）：新建环境（`namespace.create`）与管理面登录 / 登出（`auth.login` / `auth.logout`）此前未埋审计，现各产一条审计行——环境写入与审计同事务原子完成，operator 取登录认证身份，审计 `detail` 仅记必要字段、严禁含口令 / 令牌。新增登出端点 `POST /admin/v1/auth/logout`（令牌无状态不可吊销，登出仅留审计痕迹），管理台登出按钮先记审计再清本地登录态。
- 审计查询管理台新增「操作人」过滤输入（后端 `GET /admin/v1/audits` 的 `operator` 参数早已支持，FR-30），可按操作者检索审计。
- 控制面自身状态页眉（FR-33）：新增 `GET /admin/v1/system/status`（版本 / 运行时长 / DB 连通 / 在线实例数 / 采样器状态 + Go 运行时资源 goroutine·堆内存 + 进程 CPU%），管理台顶部新增页眉区实时展示控制面进程自身健康，区别于 FR-32 的 agent 网络聚合指标。DB 断开时端点仍返回 200 并反映为「已断开」；进程 CPU% 经 `gopsutil` 采集本进程占用（启动时预热基线、占比钳到 [0,100]），采集失败时优雅降级为「不可用」。新增后端依赖 `github.com/shirou/gopsutil/v4`。
- agent 配置环境变量覆盖（FR-41）：agent（数据面）配置读取新增一层环境变量覆盖（env 优先于 config.yml），变量名约定 BEACON_AGENT_ + 点分路径大写、点与连字符转下划线（如 identity.server-id → BEACON_AGENT_IDENTITY_SERVER_ID），覆盖全部标量与列表配置项（identity.metadata 动态键 map 暂不支持）。core 新增 `EnvOverridingConfigReader` 装饰器（env 以函数注入、不依赖具体环境读取、守 TabooLib-free），双端壳接线；E2E 改以 env 注入 agent 接入信息、删除手写 config.yml 生成。支持容器化用环境变量注入接入信息（见 [docs/specs/agent-config-env-override.md](docs/specs/agent-config-env-override.md)）。
- 配置导入（上传通道，FR-38）：新增 `POST /admin/v1/files/import`（admin 鉴权，`multipart/form-data`），运维可从管理台把一份本地目录 / 多文件批量上传到指定环境的某个「组」，落为组级（`scope=group`）文件树并全局复用，复用 FR-14 通道B 整文件覆盖语义（同 path 已存在则发布新版本、否则首发）。多文件在同一事务内原子落地、提交后唤醒文件长轮询，并记一条 `file.import` 审计（含目标组与文件数）；校验单文件 / 单次总字节 / 文件数上限与相对路径安全（拒绝绝对路径 / `..` 穿越 / 反斜杠）。管理台配置中心顶部新增「导入到组」入口：选环境 + 组、选目录（`webkitdirectory`）或多文件上传，成功后提示并刷新文件树。沿用 ADR-0010，无新 ADR。
- 集群拓扑可视化（FR-37，依赖 FR-36）：新增 `GET /admin/v1/topology?namespace=`（读内存注册表快照，返回节点 + bc→bukkit 真实连线 + 大区/zone 分组；只连当前在册可用的后端、不画悬挂边），管理台新增独立「集群拓扑」页用 ECharts graph 画 bc→bukkit 连线、按角色 / 大区 / zone 区分聚合、节点带在线状态色、React Query 轮询刷新；实例与健康页加角色徽标区分 BC 代理 / 子服。控制面只展示事实、不据它做调度决策、不落 DB。新增前端运行期依赖 `echarts`。

### 变更
- agent E2E 服务端/代理的下载与启动改用 jpenilla run-task（run-paper / run-waterfall 2.3.1，兼容当前 Gradle 8.5）：移除两处手写的 `PrepareMinecraftServerEnvTask` 下载 + `JavaExec` 启动任务，改由 run-paper 的 `runServer`（Paper）与自定义命名的 `RunWaterfall` 任务 `runBungee`（Waterfall）负责下载与运行；MC 版本经 `minecraftVersion` / `waterfallVersion` 指定（取代硬编码直链），可经 `-Pe2ePaperVersion` / `-Pe2eWaterfallVersion` 覆盖。任务名（`runServer` / `runBungee`）与 Go E2E 驱动入口不变。
- 管理台新建/复制配置流程改善（FR-40，增强 FR-1/FR-22）：新建配置对话框的环境/大区/小区/实例选项改为从 API 动态获取（环境取 `listNamespaces`、大区与小区由 zone 汇总与实例列表派生、实例取 `listInstances`），去掉原硬编码示例（prod、__GLOBAL__/server-a/server-b 等）；覆盖目标随覆盖层联动——`global` 隐藏覆盖目标，`group`/`zone`/`server` 切换为对应动态下拉，减少手填出错；配置编辑器新增「复制到实例」动作，把当前配置复制为某实例的 server 层覆盖（预填源内容、覆盖层定为 server、目标待选），进入编辑改 diff 后发布，复用既有创建/发布 API，优先级由既有覆盖链（实例>分组>全局）保证。仅前端改动，无后端新增端点。
- zone 分配页改为看板式归派（FR-35，纯 UI 增强 FR-8）：左侧未指派 server 卡片池 + 右侧按大区分桶的 zone 容器，拖卡到 zone 即指派、跨桶拖拽即改派、拖回未指派池即取消指派；卡片显示 serverId + 角色徽标（子服/BC）+ 在线状态点。复用既有 `PUT/DELETE /zones/assignments`，后端零改动；引入前端拖放库 `@dnd-kit`，onDragEnd 落点解析抽为可单测纯函数。
- agent `BeaconApiClient` 暴露连接失败原因：原 `exec()` 把连接级异常一律吞为 null，`AgentLifecycle` 只能拿到笼统「连接失败」四字日志，stale 旧 jar / DNS / TLS 等真因被诊断黑盒。现 catch 时把「类名: 消息」记入 ThreadLocal（per-thread 隔离，根除 5 条循环并发串台），5 处 `Failed("连接失败")` 改读 `connectFailReason()`；外行为不变（重试节奏、返回类型同），仅日志/Failed.reason 文案更具体。

### 修复
- 代理（bungee）侧跨服消息只起了玩家位置名册、未起完整消息模块，致代理无法收发业务消息（FR-26，首次真机暴露）：`BeaconAgentBungee` 仅装配 `BungeePlayerRosterBootstrap`（维护 `beacon:player-loc` 供子服按玩家寻址），未像子服那样起 `MessagingModule`——故代理不消费自身收件流 `beacon:msg:{proxyId}`、不分发 `on(type)` 处理器、`messaging().isAvailable()` 恒 false（真机实测：代理收件流堆积 6 条、无消费组）。这让所有依赖「代理接收消息」的下游能力失效：跨服踢出 / 跨服广播 fan-out / 跨服切服 / 跨服传送编排——子服把 `send(proxyId, …)` 投到代理收件流后无人消费。修复：新增 `BungeeMessagingBootstrap`（镜像 `BukkitMessagingBootstrap`）在代理启动完整消息模块（消费收件流 + `on` 分发 + RPC 回信 + 主题 `publish`/`subscribe`），接进 `BeaconAgentBungee` 的 enable / 配置变更重连 / disable；与玩家名册引导各持独立 Redis 连接、互不影响、与配置同步故障域隔离，启动失败仅降级。经真机集群（双 Paper 子服 + Waterfall 代理 + 真 Redis + mineflayer bot）验证：代理消息模块干净启动、收件流被消费，跨服踢出 / 广播 / 切服 / 坐标传送 / 传送后 kether 的玩家流程端到端全通。
- 跨服消息中间件启用后连真实 Redis 崩 `NoClassDefFoundError: org/apache/commons/pool2/impl/GenericObjectPoolConfig`（FR-26，首次真机 / 真 Redis 验证暴露的隐藏缺陷）：根因是 jedis 的 `@RuntimeDependency` 只 relocate 了 `redis.clients.jedis`，未把 jedis 内部引用、且本工程同样 relocate 的传递依赖 `org.apache.commons.pool2` / `com.google.gson` 一并声明 relocate。TabooLib 的 relocate 按依赖各自的 jar 生效，故运行期下载并重定位后的 jedis 仍引用原始包名 `org.apache.commons.pool2.*` / `com.google.gson.*`，而类路径只有重定位副本（`top.wcpe.beacon.agent.lib.*`）——`JedisPoolConfig` 加载其父类 `GenericObjectPoolConfig` 即抛 `NoClassDefFoundError`，致 bukkit 消息模块降级、bungee 玩家位置名册初始化失败，整条跨服消息链路不可用（此前单测用未重定位的 jedis 跑、打包 jar 的运行期重定位无覆盖，故绿却实机错）。修复：把 commons-pool2 / gson 的 relocate 规则补进 jedis 这条 `@RuntimeDependency`（`BeaconAgentBukkit` / `BeaconAgentBungee` 双端），使重定位后的 jedis 引用对齐隔离命名空间；slf4j 由平台（Paper / Bungee）提供，保持原始包名、不重定位。经真机集群（双 Paper 子服 + Waterfall 代理 + 真 Redis）验证：两端跨服消息模块与 proxy 玩家位置名册均干净启动、无类缺失。
- 指标看板历史趋势空环境查询报「参数错误」（FR-32）：趋势端点原强制 `namespace` 必填，管理台留空环境（聚合全部）时被后端拒为 `400 INVALID_PARAM`，历史趋势图报错。现 `namespace` 改为可选——为空时聚合全部环境的样本（与 summary 行为一致），repository 趋势查询 `namespace` 为空则不加该过滤。
- 指标看板平均 TPS / 平均 CPU 被 BC（bungee）拉低（FR-32）：聚合原对所有在线实例一视同仁，bungee 作纯代理 tps 恒为 0，计入分母致平均 TPS·CPU 失真偏低。现这两个平均**仅统计 `role=bukkit`**（总玩家数 / 在线服数 / 平均内存仍计全部）；`metric_sample` 新增 `role` 列（VARCHAR，零方言），采样器从注册表 `Instance.Role` 落库，趋势降采样据此排除 bungee。
- agent `/beacon resync` 命令空转（FR-17）：原 resync 子命令无视文件树托管是否启用，一律回占位文案「文件树子系统未启用」且不触发任何同步——文件树托管（FR-14）落地后该命令始终失效。现 `AgentLifecycle` 新增 `forceSyncFileTreeNow()`（与 `forcePollNow` 同形：以空 `fileTreeMd5` 旁路文件树长轮询 304、强制立刻重拉一次清单并由 `FileTreeApplier` 幂等差分落盘，不接管长轮询主循环、不阻塞 MC 主线程），双端壳 `/beacon resync` 改为调用之：文件树子系统启用时回「已触发文件树重新同步」并真正落盘，未启用时回提示开启 `file-tree.enabled`。

## 0.5.0（2026-06-20）

### 新增
- agent-api Discovery 门面新增玩家位置名册只读查询 roster() / rosterInZone(group, zone)，把 agent 侧 Redis 名册（谁在哪个服）只读暴露给业务插件，供跨服看人/人数/补全；控制面零改动、不连 Redis（FR-31，扩展 ADR-0016，见 ADR-0022）。
- 新增控制面可观测看板：补齐 agent 内存/CPU 采集与人数/TPS 真值上报，时序落 MySQL `metric_sample`（按间隔采样 + 保留期清理），新增指标聚合与历史趋势端点，管理台新增 Dashboard 页与趋势图；图表库引入前端运行期依赖 `recharts`（FR-32，见 ADR-0023）。
- 前端单元测试栈（FR-18 管理台）：引入 vitest + @testing-library/react + jsdom，新增 `DataTable` / `AsyncSection` / `StatusBadge` 组件单测与 `ConfigsPage` 关键路径（打开标签 / 切换视图 / Diff / 保存）冒烟测试，作为前端重构的回归安全网。`pnpm test` 运行；测试文件经 `tsconfig` 排除出生产 `tsc -b`，不影响 `go:embed` 内嵌构建。运行方式见 [docs/OPERATIONS.md](docs/OPERATIONS.md) §8。
- 控制面版本注入与启动日志暴露：版本号唯一源为仓库根 `VERSION`，经 `-ldflags -X` 注入控制面、运行时与启动日志可见，三组件（控制面 + 双 agent）版本恒一致（[ADR-0007](docs/adr/0007-versioning-and-release-channels.md)）。
- 工程化：新增 `Makefile` 一键打包（控制面单二进制内嵌前端 + 双 agent jar），CI 门禁（PR 跑控制面 `go build`/`go test` + golangci-lint/gofmt + agent 单测 + 前端构建）与 tag 触发的多平台原生 Release 工作流。

### 变更
- 管理台前端结构重构（纯结构，接口 / 列 / 交互 / 文案不变）：① 抽出 `DataTable`（列定义驱动表格 + 空态）与 `AsyncSection`（加载 / 错误三态）两个公共原语，环境 / 实例 / zone / 审计 / 文件 / 覆盖集六个列表页改用之，消除各页重复的表格骨架与状态分支；② 配置中心 `ConfigsPage` 从 779 行巨石组件拆为 `pages/configs/` 下编排层 + `useConfigTabs`（标签状态 hook）+ `ConfigTabBar` / `ConfigEditorPane` / `EffectivePreview` / `RevisionHistory` / `CreateConfigDialog` / `ConfigFileTree` / `TargetSelector` 等聚焦组件，并删除一直无人引用的死文件 `web/src/components/FileTree.tsx`。
- 管理台列表页「加载失败」提示统一移入卡片内（原部分页显示在卡片上方），并消除「加载失败」与「暂无数据」同时出现的双显（文件树托管页因平铺 / 文件树双视图共享错误态，保持原位）。

### 移除
- 删除已下线且不可达的管理台页面 `FilesPage` / `OverrideSetsPage` / `FileDetailPage`：文件树托管 / 文件覆盖集在 v0.3.0 已合入配置中心，路由重定向到 `/configs`、导航无入口、组件无任何引用方，属死代码。

### 修复
- 管理台「生效预览」整页崩溃（FR-22）：前端原读取后端并不存在的**顶层 `deletions`** 字段（后端实际按 dataId 维度在各 item 内返回 `sources` / `deletions`，见 `effectiveConfigItemView`），`undefined.length` 致 React 整页白屏。现 `EffectivePreview` 按 item 渲染来源与被删除的键、删除顶层读取，`EffectiveConfigView` / `EffectiveConfigItem` 类型对齐后端契约，并补 `EffectivePreview` 单测锁定。此前 dev 因 mock 未覆盖 effective deletions 而未暴露。
- 配置保存后历史修订面板不即时刷新：保存成功仅失效配置列表缓存、未失效历史修订查询，新版本需重开标签才出现；现保存后一并失效 `config-revisions`，历史面板即时刷新出新版本。
- 首启 `.env` 自动生成覆盖 `config.yml`（FR-25）：原首启在释放 `config.yml` 之外还自动生成一份 `.env`，而该 `.env` 模板含 `BEACON_HTTP_ADDR` / `BEACON_BOOTSTRAP_TOKEN` / `BEACON_ADMIN_USERNAME` 等**与 `config.yml` 重叠的字段**；因生效优先级 `.env` > `config.yml`，运维改了 `config.yml` 的这些项重启却不生效，被 `.env` 静默盖掉。现**不再自动生成 `.env`**：首启释放 `config.yml` 时用 `crypto/rand` 把留空的 `auth.password` / `auth.secret` **就地填入随机强值**（文件权限 0600、口令不入日志），`config.yml` 即开箱真源、无固定弱默认口令、仍开箱即跑（不 fail-fast）。`.env` 加载机制保留：运维手动放置的 `.env` 与真实环境变量仍按 `真实 env > .env > config.yml` 覆盖。鉴权强度不变（[ADR-0009](docs/adr/0009-control-plane-auth-pulled-forward.md)）。
- agent 默认 `bootstrap-token` 与控制面 `agent-token` 不一致致注册被拒：agent 两端（bukkit/bungee）默认令牌为 `beacon-bootstrap-2026`，而控制面模板 `config.example.yml` 与文档均为 `beacon-bootstrap-token`，开箱默认值对不上，agent 注册时 `X-Beacon-Token` 校验失败（401）。现把 agent 两端默认 `bootstrap-token` 对齐为 `beacon-bootstrap-token`，与控制面默认一致、开箱即连（该令牌仅防误连、非安全边界，[ADR-0009](docs/adr/0009-control-plane-auth-pulled-forward.md)）。

## 0.4.1（2026-06-19）

### 修复
- 配置发布前 schema 校验（FR-27）：YAML 非字符串顶层键（如 `1: a`、`2024-01-01: x`、`true: y`）原误判为"顶层必须是键值映射，不能是标量或列表"——消息事实错误（它本就是 map），现识别 yaml.v3 解析出的 `map[any]any` 并返回准确语义错误 `CONTENT_SCHEMA_INVALID`（配置键必须是字符串），仍属拒绝（merge 全链路只处理字符串键）。同时空键判定改用 `strings.TrimSpace`，覆盖全 Unicode 空白（原自实现仅识别 4 种空白）。
- 配置发布 / 回滚并发撞唯一键（`uk_revision_version`，并发发布同一目标版本）原透出 `gorm.ErrDuplicatedKey` 致 500，现映射为 409 `CONFIG_CONFLICT`（FR-9）。
- 灰度并发发布同一配置项死锁修复（FR-9）：「先软删后建」灰度发布事务在 InnoDB 高并发下会瞬时死锁（1213）/ 撞唯一键而透出 500。改用 `config_item.gray_version` 乐观锁——发布前以该版本做 CAS（仅当未被并发改动才 +1），抢到的那路才进「先软删后建」段、未抢到的重读版本重试；CAS 在 item 行上串行化（单行锁、无环），从源头消除 `uk_gray_item` 上的死锁。各路重试后最终都成功、恰留一条活跃灰度（重发即覆盖），不再以 409/500 拒绝（移除 `GRAY_CONFLICT`）。新增 `config_item.gray_version` 列（内部序列化令牌、不外泄、GORM 零方言）。
- 灰度 promote 走发布路径却未自增 `beacon_config_publish_total`（指标偏低，FR-30）：`ConfigGrayService` 注入 `PublishRecorder`（同 `ConfigService.SetMetrics` 模式，可选注入），promote 成功后计入发布计数。
- 跨服消息玩家名册退出泄漏（FR-26）：玩家整体断开时 Bungee `player.server` 为空 → 退出来源服为空串 → `shouldDeleteOnQuit` 对空串恒为 false → 名册项永不删、Redis `beacon:player-loc` 泄漏。现来源服为空时无条件删该玩家名册项（玩家已离线、无换服误删风险），非空仍按名册当前值比对（换服误删保护不变）。

## 0.4.0（2026-06-19）

### 新增
- 跨平台 E2E 编排 + CI 工作流：端到端验收从 Windows-only PowerShell 编排（`run-override-e2e.ps1` / `run-directory-e2e.ps1`，已删除）迁到**纯 Go、真跨平台**入口 `go test -tags=e2e -timeout=30m ./test/e2e/{override,directory}`（Windows/Linux/macOS 一致、由测试自管控制面 + 真 Paper/Waterfall 生命周期，`--no-daemon` + 进程树整体击杀，免按端口杀）；必填 `E2E_ADMIN_PASS`/`E2E_AUTH_SECRET`，可选 `E2E_DB_DRIVER`（默认 `sqlite`，无需 docker/MySQL；可选 `mysql` 配 `E2E_DB_DSN`）/`E2E_BEACON_URL`（默认 `http://localhost:8848`）。新增 GitHub Actions：`.github/workflows/ci.yml`（PR/push 轻量门禁——控制面 `go build`+`go test`、golangci-lint+gofmt/goimports、agent 单测、前端 pnpm build）与 `.github/workflows/e2e.yml`（手动 + nightly 触发，ubuntu 默认 sqlite 跑 directory/override 两条 E2E，口令/密钥经 secrets 或运行时随机注入、不硬编码）。在 Windows 真机 JDK21 + 真 Paper 1.20.4 + 真 Waterfall 上 directory/override 两套 E2E 全相位绿。运行方式见 [docs/OPERATIONS.md](docs/OPERATIONS.md) §7。
- 控制面首启脚手架 + .env 加载（FR-25，见 [docs/specs/control-plane-bootstrap-scaffold.md](docs/specs/control-plane-bootstrap-scaffold.md)）：单二进制首次启动自动把配置模板（`config.yml`，默认 sqlite 可直接跑）释放到当前目录、并在无 `.env` 时**生成 `.env`（0600）随即直接启动**（开箱即跑、不再 fail-fast）：`BEACON_ADMIN_PASSWORD`/`BEACON_AUTH_SECRET` 用 `crypto/rand` 随机（口令写入 `.env`、用户打开即见、可改，**不输出到日志**），`BEACON_BOOTSTRAP_TOKEN` 用固定默认 `beacon-bootstrap-token`（仅防误连、非安全边界，与 agent 样例开箱匹配，免逐机同步随机值）。并从 `.env` 加载环境变量（仅填补未设置项、真实 env 优先），免手工 `export`。鉴权仍强制——口令/密钥强随机 + env 注入、不入库、不用固定弱默认口令，不弱化 [ADR-0009](docs/adr/0009-control-plane-auth-pulled-forward.md)。默认配置文件改用 `.yml` 扩展名（对齐 `.claude/rules/config-files.md`），`config.example.yaml` 随之更名 `config.example.yml` 并补 `driver`、默认 sqlite（修正 v0.3.0 后遗留的 MySQL-only 模板漂移）。手写最小 `.env` 解析、不引第三方库；config 模板经根包 `//go:embed` 内嵌。生成的 `config.yml` 为运行时产物、经 `.gitignore` 排除不入库。新增 `internal/config` 的 `LoadDotEnv`/`EnsureFile`/`EnsureBootstrapEnv` 单测，并经空目录真机冒烟（首跑生成 `.env`+`config.yml` 并直接启动 sqlite、用生成口令登录 200、agent 端点带默认 token 不被 401、错 token 仍 401、已存在不覆盖、真实 env 优先）。
- Proxy 服务器目录注入（FR-4 服务发现延伸出口）：BeaconAgentProxy 注册成功后周期调用 discovery 同步同 namespace 在线 `role=bukkit` 子服，按 `serverId` 注入 Bungee `ServerInfo` 目录（仅管理 Beacon 创建的条目，同名手工配置 WARN 跳过不覆盖）；控制面失联时按本地已注入目录继续（fail-static）。配套 headless 真机 E2E（见 [docs/OPERATIONS.md](docs/OPERATIONS.md) §7.2）：新增 `agent-e2e-bungee` 的 `DirectoryE2EProbe`（周期快照 Bungee `ServerInfo` 目录与 `beacon` 命令注册态）、`test/e2e/directory` 跨平台 Go E2E（`go test -tags=e2e`），控制面用 SQLite（免 Docker）。在真 Paper 1.20.4 + 真 Waterfall 上两相位全绿：目录按 serverId 注入 + 手工服保留 + 命令注册、杀控制面后已注入目录不清空（fail-static）。
- agent↔控制面 server→agent 推送合并为单条 SSE 流（FR-24，见 [ADR-0015](docs/adr/0015-sse-server-push-transport.md) 与 [docs/specs/sse-server-push-transport.md](docs/specs/sse-server-push-transport.md)，取代 [ADR-0006](docs/adr/0006-rest-long-poll-push.md)、扩展 [ADR-0005](docs/adr/0005-agent-transport-codec-abstraction.md)）：控制面新增 `GET /beacon/v1/agent/stream`（`text/event-stream`，held-open）把 配置/文件树/覆盖集 三条长轮询合并为一条推送流——**只发变更通知**（`config-changed`/`file-changed`/`override-changed` + 新 md5，agent 收到用现有端点取内容并应用，blob 仍走 HTTP）、**连接即对账**（agent 上报各通道 md5 → 控制面比对当前 md5 对落后通道补发增量 → 发 `ready` → 转直播，复用长轮询「先注册后算」+「最小受影响 serverId 集合」唤醒，不丢更新）、无变更发 SSE 注释行（`: ping`）保活并带 `X-Accel-Buffering: no` 关反代缓冲。agent 侧扩展 ADR-0005 新增 `StreamTransport`/`StreamEvent` 端口 + 纯逻辑 `SseFrameParser`（按空行分帧、注释行心跳忽略），SSE 客户端 `OkHttpStreamTransport`（纯 HTTP 读流、无 netty/无重型件）只在适配器；`AgentLifecycle` 注入 `streamTransport` 时以单条 SSE 流循环取代三条长轮询循环（未注入则退回长轮询，迁移期兼容）、流断退避重连且重连即对账。**健康判活仍由独立心跳 + TTL 决定、与流活性解耦**，fail-static 不变。新增控制面 `internal/sse` 事件编码与 `DiffEvents`/`StreamService.Run` 单测（sqlite-backed 跑通连接即对账 + 直播热推 + 只发受影响）、SSE 集成测试（`-tags=integration`），agent `SseFrameParser`/`ChangedPayload`/`AgentLifecycleStream` 单测（启用 SSE 取代长轮询 + 对账 URL 携带 md5 + config-changed 取数据 apply + 流断重连）全绿；双端 build 全绿。远程命令与 [FR-29](docs/PRD.md) watch 作为消费者复用本流（各自独立 FR）。
- 配置发布前 schema/类型校验（FR-27，增强 FR-1/FR-3，见 [docs/specs/config-publish-schema-validation.md](docs/specs/config-publish-schema-validation.md)）：发布前（`Create`/`Publish`/`Rollback` 三条写路径）在既有「格式/大小/可解析」之后追加结构与类型校验——非空内容顶层必须是键值映射（拒裸标量/列表根，否则深合并会整体冲掉其它覆盖层、下发后目标服 apply 异常）、所有键须非空（递归进嵌套 map），不通过则拒绝发布并返回 `422 CONTENT_SCHEMA_INVALID`。校验为 `merge.ValidateSchema` 无副作用纯函数、由 service 层 `validateContent` 统一接入，handler 不碰校验细节、错误走统一 apperr。规则刻意保守，不引入按 dataId 的字段级 schema 注册表（需要时另立 FR）。穷举单测覆盖合法通过 / 顶层标量·列表被拦 / 顶层及嵌套空键被拦 / 空内容放行（merge 层纯函数单测 + service 层错误码映射白盒单测）。
- 健康分级 + 失联告警（FR-28，增强 FR-5，见 [ADR-0019](docs/adr/0019-health-alert-channel-abstraction.md) 与 [docs/specs/health-grading-and-alerting.md](docs/specs/health-grading-and-alerting.md)）：健康状态机在 `online → lost → offline` 之间引入 **degraded（亚健康）**，按心跳陈旧度推进 `online → degraded → lost → offline`（阈值 `degraded-after-sec < ttl-sec < offline-grace-sec` 可配，启动校验序关系、错序 fail-fast）；实例**进入异常态**（degraded/lost/offline）时主动告警、恢复 online 不告警。告警出口抽象为 `Alerter` 接口 + `Dispatcher` 扇出（逐通道兜错、某通道失败仅 WARN、不阻断健康扫描），第一版实现**站内信**（进程内环形缓存、独立锁不嵌套、`GET /admin/v1/alerts` 只读、重启清零）与 **webhook**（配置 `url` 非空才挂载、HTTP POST 告警 JSON、IO 在扫描循环不持注册表锁），新增通道只实现 `Alerter` 接入；告警不落库（健康事件派生，与"注册/健康真源在内存"一致）。穷举单测覆盖状态机 online→degraded→lost→offline 全程流转 + 任意异常态心跳恢复、告警仅异常态触发 + 多通道扇出兜错 + 站内信环形容量/快照隔离 + webhook 投递 JSON + 阈值序关系校验。
- 流量调度：落位均衡 + drain 标记（FR-10，P2，见 [ADR-0017](docs/adr/0017-traffic-scheduling-decision-vs-execution.md) 与 [docs/specs/traffic-scheduling-placement-drain.md](docs/specs/traffic-scheduling-placement-drain.md)）：控制面**只给调度决策（query-only），不执行玩家连接**。新增 admin API `GET /admin/v1/scheduling/placement?namespace=&group=&zone=`（某 zone 内落位候选，仅纳入 `online` 且未 drain 的实例、按 `weight` 降序→`capacity` 降序→`serverId` 升序确定性排序，空集/全 drain/全离线返回空候选不报错；**不读** agent 上报 `playerCount`/`tps`）与 drain 标记 `GET/PUT/DELETE /admin/v1/scheduling/drains`（drain 是运维决策，落 DB `server_drain` 表、与 zone 指派同软删模式、事务内写表+审计原子完成，跨控制面重启存活）。落位排序为无副作用纯函数 `RankPlacement`，穷举单测覆盖排序/drain 剔除/非在线剔除/空集/全忙边界；DB 侧 drain CRUD + 落位联动经集成测试（`-tags=integration` + `BEACON_TEST_DSN`）。**不做 canary 引流**（范围外，见 ADR-0017）；真正送人由数据面执行，控制面不碰玩家连接、不触发长轮询唤醒。
- 可观测性（FR-30，增强 FR-7，见 [ADR-0020](docs/adr/0020-prometheus-metrics-observability.md) 与 [docs/specs/observability-metrics-and-audit-query.md](docs/specs/observability-metrics-and-audit-query.md)）：① 控制面用标准 `prometheus/client_golang` 在同端口暴露免鉴权的 `GET /metrics`（Prometheus 文本，内网信任面），导出 `beacon_instances_registered{namespace,role}`/`beacon_instances_status{status}`（注册数与健康分布，pull 模型——自定义 collector 抓取时读内存注册表实时计数，写路径零侵入）与 `beacon_config_publish_total`/`beacon_push_notify_total`（配置发布与长轮询推送累计 counter，由 service/notifier 经窄接口可选注入自增，未注入即 no-op）；指标集中在新 `internal/metrics` 包持独立 registry、不污染全局 default。② 审计查询 `GET /admin/v1/audits` 新增 `operator` 过滤维度（按操作者检索，与既有 namespace/action/targetType/targetRef/from/to 过滤与分页叠加）。补 `internal/metrics` 单测（指标注册/暴露、注册数 gauge 反映注册表、counter 自增）与 `internal/repository` 审计 operator 过滤 sqlite 单测（红→绿），并补 server/service 集成测试覆盖 `/metrics` 免鉴权抓取与 operator 过滤的 HTTP 链路（DB 侧需 `BEACON_TEST_DSN`，未配则跳过）。
- 敏感配置 at-rest 加密（FR-20，自 FR-11 拆分、FR-26 前置，见 [ADR-0018](docs/adr/0018-config-encryption-at-rest.md) 与 [docs/specs/config-encryption-at-rest.md](docs/specs/config-encryption-at-rest.md)）：新建配置项可传 `sensitive: true`，其 `content` 以 **AES-256-GCM**（标准库 `crypto/aes`+`crypto/cipher`，不引第三方）加密落库——`config_item`/`config_revision` 的 `content` 列存 `enc:v1:` 前缀 base64 密文（TEXT、经 GORM 抽象不绑方言、可切 Postgres）。加解密只在新增 `internal/secret` 叶子包 + 两个配置仓库的写/读边界发生，**service 层始终只见明文**，md5 / scope 覆盖链合并 / 发布前 schema 校验全部基于解密后明文、与非敏感项行为一致；读取详情 / 历史版本 / 有效配置解析自动解密，**下发给 agent 的是明文**（数据面内网可信不变、agent 不持密钥）。密钥仅从 env `BEACON_CONFIG_ENCRYPTION_KEY`（base64 的 32 字节）读取，**绝不入库 / 不入仓 / 不打日志**；库中已有敏感项却未配置密钥 → 控制面 **fail-fast 拒绝启动**。配置项视图新增 `sensitive` 布尔标记，永不回吐密钥 / 密文。**不做** KMS / 信封加密 / 密钥轮换编排 / 按 key 加密（范围克制，仅做支撑 FR-26 的最小闭环）；不弱化 [ADR-0009](docs/adr/0009-control-plane-auth-pulled-forward.md) 鉴权。穷举单测覆盖加解密往返一致 / 错误密钥与篡改密文 GCM 校验失败 / 无密钥 fail-fast / 非敏感项不加密 / 敏感项密文 at-rest 而读出解密 / 加密项 md5 与有效配置解析正确（解密后再算），双端 build 与受影响包测试全绿。
- 配置灰度 / Beta（FR-9，增强 FR-1/FR-3，见 [ADR-0021](docs/adr/0021-config-gray-cohort-version-selection.md) 与 [docs/specs/config-gray-cohort.md](docs/specs/config-gray-cohort.md)）：某 `config_item` 可**先把新内容只灰度给一小撮目标 server**（显式 serverId 名单 cohort），观察无误再 **promote 晋升为全量稳定版**，或 **abort 中止丢弃**。灰度作用在"某 dataId 用哪个版本内容"的**版本选择**层、与 scope 覆盖链**正交叠加**（不新增覆盖层、不改 `merge` 纯函数）——解析时拉完四层候选后按 `ns + 候选项集合`一次性取活跃灰度（无 N+1），对"该项存在灰度且当前 `serverId` 在 cohort 内"的候选替换合并内容；**名单外 `serverId` 解析结果与无灰度时逐字节相同**，admin 预览与 agent 热路径共用同一叠加逻辑。新增 admin API `POST /admin/v1/configs/{id}/gray`（发布灰度）/`POST .../gray/promote`（晋升）/`DELETE .../gray`（中止）/`GET /admin/v1/configs/gray?namespace=`（列活跃灰度）；灰度落 DB `config_gray` 表（cohort 为 JSON 数组文本落 `TEXT`、软删哨兵、零方言、可切 Postgres），一个配置项至多一个活跃灰度（重发即覆盖）。灰度内容同样过发布前 schema 校验（FR-27），灰度项 `sensitive` 与所属项镜像、敏感走 FR-20 at-rest 加密（复用既有仓库加解密边界，service 只见明文）；`promote` 走既有发布路径（进版本历史、可回滚）。三操作均事务内写表 + 审计原子完成，提交后**只唤醒受影响 `serverId`**（发布 / abort 唤醒 cohort、promote 唤醒该项 scope ∪ cohort，复用既有长轮询 / SSE 唤醒集合）。**不做**百分比放量 / 金丝雀引流（属 FR-10，ADR-0017 已划外）/ 自动晋升 / 超时自动回滚（属 FR-12）。cohort 序列化纯函数（去重 / 去空白 / 字典序）单测全绿；灰度发布 / promote / abort / md5 / 校验 / 唤醒命中的集成测试（`-tags=integration` + `BEACON_TEST_DSN`）已就绪，需 MySQL 测试库执行。
- 发现接口过滤 + 拓扑 watch（FR-29，增强 FR-4/FR-16，复用 FR-24 SSE 推送流，见 [docs/specs/discovery-filter-and-topology-watch.md](docs/specs/discovery-filter-and-topology-watch.md)）：① 发现端点 `GET /beacon/v1/agent/discovery` 与 agent-api SDK 新增按自定义元数据 `tag.<key>=<value>` 过滤（可重复、多 tag 取交集，按实例 `metadata` 键值精确匹配，与既有 role/zone/group 维度叠加），`runtime.Filter` 增 `Tags`、`DiscoveryQuery` 增 `tag(k,v)`。② **拓扑 watch**：新增 `topology-changed` SSE 事件类型 + namespace 级唤醒 `topologyHub`，复用 FR-24 单条 SSE 推送流（不另起长轮询、不新开连接）——实例上线/下线（注册 / 手动下线 / 健康转 lost·offline）/ 改派 zone 四处变更点经 `ChangeNotifier.NotifyTopologyChange` 唤醒该 namespace 全部拓扑 waiter，`StreamService` 维护 namespace 拓扑摘要（`runtime.TopologyDigest`：对可用集合 online+degraded 按 `serverId|role|group|zone|status|address` 排序取 md5，运行指标不入摘要）连接即对账 + 直播「真变才推」（摘要未变不推）；事件仅携新摘要、不搬实例数据，agent 收到后重查发现端点取最新拓扑（守控制面/数据面边界）。agent-api `Discovery` 增 `watch(TopologyListener)` 订阅 API（注入推送流时注册到 `TopologyWatchHub`、返回可注销句柄；未启用流的回退态返回不可用 no-op 句柄）。穷举单测覆盖 role/zone/tag 过滤命中与排除（多 tag 交集、缺键排除）、TopologyDigest 幂等与拓扑变化敏感、StreamService 上线/下线/改派推与未变不推、discover tags 拼参、watch 注入态/回退态行为；双端测试全绿。真机/集成（compose 起 beacon+agent+bungee 观察目录随拓扑实时刷新）待真机验。
- agent 内置跨服消息中间件（FR-26，P3，见 [ADR-0016](docs/adr/0016-agent-cross-server-messaging-middleware.md) 与 [docs/specs/cross-server-messaging-middleware.md](docs/specs/cross-server-messaging-middleware.md)）：agent 内**独立可开关模块**（`messaging.enabled` 默认关），与配置同步/心跳**故障域隔离**（独立连接/线程），为业务插件提供与内容无关的通用服务器间传输——四种模式定向发送 / 请求-响应（RPC，关联ID + 超时）/ 主题发布订阅 / 按玩家所在服寻址。`agent-core` 新增 `messaging/`：消息信封 `Message`（type/version/correlationId/replyTo/source，演进「只增不改」）、传输端口 `MessageTransport`（遵循 [ADR-0005](docs/adr/0005-agent-transport-codec-abstraction.md)，core 不 import Jedis）、路由分发 + RPC Future/超时引擎 `MessageBus`、玩家寻址端口 `PlayerLocator`、对外门面 `MessagingView`/降级门面 `DisabledMessaging`/持有者 `MessagingHolder` 与编排 `MessagingModule`；`agent-api` 暴露 `Messaging`（send/call/publish/subscribe/sendToPlayer/on + isAvailable）经 `BeaconAgent.messaging()`。Redis 适配器 `agent-adapters/messaging`（`RedisMessageTransport`：Streams + 每服消费组 + MAXLEN 裁剪做可靠送达离线补消费，pub/sub 做主题与 RPC 回信通道；`RedisPlayerRoster` 维护玩家名册、换服误删保护、重启全量重建）只在适配器、**Jedis 经 TabooLib `@RuntimeDependencies` 运行期下载并 relocate 到隔离命名空间、不 shade、不经 CoreLib**（决策 14）。Redis 连接（host/port/db/password）由 **Beacon 配置中心下发**（决策 15，密码依赖 FR-20 加密先行），冷启动未取得配置时模块保持降级；双端壳层据下发配置启停/重连，proxy 经 Bungee 事件维护玩家名册。仅提供通用传输，**匹配/对战/存储/排行等业务功能不在范围**（属③层业务插件）。纯逻辑全单测覆盖：信封序列化往返、RPC 关联ID 配对与超时、迟到回信容错、四种模式闭环、可靠送达离线补投、降级与 close、玩家寻址解析与落空兜底、换服误删保护、Redis 信道命名与下发配置解析、消息门面/模块装配；双端 build 与受影响模块测试全绿、插件 jar relocate 通过（Jedis 引用已重写到隔离命名空间）。**真 Redis 连接（Streams/pub-sub 收发、离线补消费、RPC 回信、按玩家寻址）与 proxy/Bungee 事件联动待集成/真机验**（本环境无 Redis）。

## 0.3.0（2026-06-18）

### 新增
- 配置有效预览端点（FR-22，见 [ADR-0013](docs/adr/0013-admin-effective-config-preview-and-provenance.md)）：新增只读 `GET /admin/v1/configs/effective?namespace=&serverId=（可选 &group=&zone=）`，预览某目标按 scope 覆盖链合并后的有效配置，与 agent 端 `/beacon/v1/agent/config/effective` 同源、内容与 md5 一致，但不挂长轮询、不强制注册（可预览未注册/假定指派目标）。额外返回**逐键来源层 provenance**（每个叶子键最终来自 global/group/zone/server 哪层 + 被 `null` 减量删除的键），供管理台「服务器视角/文件覆盖矩阵」表达"100 台共用基线 + 某几台增量/减量"。provenance 经新增的 `merge.MergeDataIDWithProvenance` 平行纯函数计算，**不改 `DeepMerge`/`MergeDataID` 这条 agent 合并热路径**，并以"合并结果与 `MergeDataID` 逐一致"的交叉测试守护防双实现漂移；穷举单测覆盖增量来源/减量删除/嵌套/list 整替/删后重加/properties 含点键。落在既有覆盖链上，不引入灰度/流量调度等 P2/P3。
- 配置中心 VS Code 风格编辑器（FR-23，增强 FR-6/FR-18/FR-21）：配置中心页面改为 VS Code 风格——左侧资源管理器树形结构（配置文件 + 实例/分组两级选择器，点击过滤文件树）+ 右侧 Monaco 编辑器（yaml/json/properties 语法高亮、自动缩进、代码折叠、括号匹配、Ctrl+Z 撤销、Ctrl+S 保存）+ 底部历史修订面板（可折叠，点击条目联动 Diff 模式）+ 新增"生效预览"Tab（调用 `GET /admin/v1/configs/effective` 展示合并后配置 + 逐键来源 provenance + 被删除键）+ 保存按钮与 Ctrl+S 全局快捷键；页面整体固定（`h-screen overflow-hidden`），仅编辑器内容可滚动；移除旧文件树托管页和文件覆盖集页（路由重定向到 `/configs`）；新增 Monaco 依赖（`monaco-editor` + `@monaco-editor/react`）和 `gorm.io/driver/sqlite`（后端 SQLite 开发模式支持）
- 后端 SQLite 开发模式支持（见 [ADR-0012](docs/adr/0012-web-shadcn-ui-design-system.md) 相关）：`config.Database` 增加 `Driver` 字段（`mysql`/`sqlite`，默认 `sqlite`），`store/db.go` 根据 driver 选择 GORM Dialector，新增 `BEACON_DB_DRIVER` 环境变量；默认连接池改为 MaxOpenConns=1（SQLite 单连接）
- Mock API 层补齐（`web/src/api/mock/`）：新增 `data.ts`（8 条配置 + 5 个实例 + 3 个 zone 汇总 + 历史/diff 数据）、`handlers.ts`（10 个 API 端点 mock 路由）、`index.ts`（fetch 拦截器，开发模式自动启用）；补齐所有接口 mock（configs CRUD + revisions + diff + effective + instances + zones + files + override-sets + audits + namespaces + auth/login）
- 下游身份就绪等待 SDK 能力 + 身份来源方向反转（见 [ADR-0014](docs/adr/0014-downstream-identity-source-direction.md)）：`agent-api` 的 `BeaconAgent` 新增 `awaitRegistered(timeoutMillis)`（有界等待首次注册成功、zone 已按控制面应答回填——等待判据是「首次注册成功」而非「zone 非空」，未指派 zone 是合法终态；已就绪立即返回 true，超时返回 false，`<=0` 只查当前是否就绪），`agent-core` 以 `CountDownLatch` 在首次 `onRegisterSuccess` 放行实现；`agent-kit` 的 `BeaconAccess` 新增 `awaitIdentity(timeoutMillis)`（在场且就绪→含权威 zone 的身份，不在场或超时→空）。供下游（CoreLib）在启动阶段「优先取 Beacon 的 serverId/zone」用：agent 在场则持续等待至取得确定身份（zone 未指派则中止启动、不兜底），仅 agent 不在场才降级本地 config + 告警（ADR-0014）。据此修订 `docs/SDK.md`「身份走 CoreLib」纪律——普通业务插件身份仍经 CoreLib，仅 CoreLib 自身来源反转（**不推翻** [ADR-0004](docs/adr/0004-zone-authority-control-plane.md) 的 agent 自管身份与控制面 zone 权威）。新增 lifecycle 就绪等待并发单测（就绪前 false / 就绪后 true / 多线程并发等待），`agent-core` build 全绿。

### 变更
- 管理台前端全量改用 shadcn-ui 默认样式（FR-21，增强 FR-6/FR-18，见 [ADR-0012](docs/adr/0012-web-shadcn-ui-design-system.md)）：引入 Tailwind v4 + shadcn-ui（默认 neutral 主题、组件源码入库 `web/src/components/ui/`），统一替换原手写 CSS 的列表/表单/按钮/徽标/对话框；"查看详情"由原列表下方内联展开改为——配置中心 / 文件树托管走**独立路由详情页 + Tabs**（概览/发布/历史/对比，`/configs/:id`、`/files/:id` 仍可深链），文件覆盖集走 **Sheet 抽屉 + 发布 AlertDialog 二次确认**（取代原勾选门控），实例与健康 / 审计日志走 **Dialog**（实例可看完整 metadata、审计可看完整 detail），zone 分配 / 环境管理的表单收进 Dialog；操作反馈由消息条改为 sonner toast，确认操作由 `window.confirm` 改为 AlertDialog。纯 UI/交互改造，所有 API 调用、查询/分页/轮询/长轮询逻辑与行为零回归。

### 修复
- 三方覆盖 / 文件树镜像落盘目录重复 `plugins`（FR-14/FR-15）：TabooLib `getDataFolder()` 在真机返回相对路径（`plugins/<本插件>`）时，`PlatformAdapter.pluginsBaseFolder()` 取到相对 `File("plugins")`、其 `parentFile` 为 null，下游 `serverRoot` 回退成 `plugins` 本身，致 agent 把覆盖 / 文件树文件落到 `plugins/plugins/<目标>` 而非 `plugins/<目标>`——三方插件目录覆盖与文件树镜像在真机实际未落到正确目录（路径限定仍生效、文件仍在 `plugins/` 内，属落错位置非逃逸）。修复：`pluginsBaseFolder()` 先 `absoluteFile` 再取父级，使服务器根稳定解析；并在 `AgentAssembly` 增 fail-closed 守卫——解析出的 plugins 基目录名非 `plugins` 时关闭文件树与覆盖落盘（宁可不落、不落错）。本缺陷由 FR-15 命令执行真机 E2E 暴露。
- 三方覆盖集成员「内容只改、path 不变」时热更不传播（FR-15，关闭本段「已知项」缺口①）：控制面 `OverrideMD5` 指纹公式只含 `name|targetRoot|reloadCommand|memberPaths`、**不含成员内容指纹**，致成员文件仅改内容（path 不变）时 overrideMd5 不变 → agent 长轮询返回 304 → 不重取落盘（连显式对该集 Publish 也不下发）。修复：把每个成员 `file_object` 行上**按字节算定**的 `content_md5`（ADR-0011 决策 9）折入 overrideMd5 计算（新增 `EffectiveOverrideSet.MemberMD5s` 仅参与指纹、**不投递给 agent**，沿用 `fileTreeMd5` 的 `path:md5` 思路），使「内容改了」也改变 overrideMd5、触发 agent 重取落盘；内容不变时 md5 幂等（不无谓重推 / 不重复 reload）。成员指纹经同一 `ListByOverrideSet` 查询取齐、无额外回表。未弱化任一 ADR-0011 约束（禁 shell / Path 级路径限定 / 本地白名单 gate / 回滚不重放命令 / fail-static 不变），经一轮对抗式安全复审（无新攻击面、`MemberMD5s` 不泄露给 agent）。补 filetree 穷举单测（内容指纹敏感 + 幂等）与控制面集成测试（内容编辑后 overrideMd5 变 + override 长轮询被唤醒）。

### 安全
- FR-15 三方覆盖命令执行真机端到端验收落地并跑通取证（关闭 0.2.0「命令执行真机 E2E 未跑」已知项）：扩 `agent/agent-e2e` 验收插件（种原文件 + 注册受限重载命令 + 观测「文件被改 / 命令收到 + 命令时磁盘 md5」）+ `test/e2e/override` 跨平台 Go E2E（`go test -tags=e2e`），在真 Paper 1.20.4 + 控制面上验三条 ADR-0011 关键链路：① 放行白名单下「备份原文件 → 原子覆盖 → 落盘成功后才派发命令」次序（命令收到时磁盘已是覆盖后内容）；② 控制面回滚到无命令版本只还原事实、不重放命令（agent 内部回滚不重放由既有单测守）；③ **默认空白名单不派发任何命令（inert）**，控制面挂掉文件不动、命令不发（fail-static）。过程未弱化任一 ADR-0011 约束，并经一轮对抗式安全复审（路径绝对化修复 + fail-closed 守卫后，逃逸向量穷举无法逃出 `plugins/<plugin>/`、无 shell 派发、无本地白名单绕过）。
- 同批补 FR-14 文件树镜像与 FR-18 管理台前端的真机验收：文件树文件发布后 agent 镜像落盘到插件真实数据目录、验收插件读到镜像内容（与上述路径修复共同确证镜像落盘在真机生效）；管理台经浏览器自检登录 → 文件树页 → 覆盖集详情**发布前 dry-run 只读预览 + 二次确认门控**渲染正常。

### 已知项
- FR-15 覆盖集缺口（不阻断命令执行真机验收，已立工单后续处理）：控制面无成员挂载 admin API（覆盖集只能建空壳、成员仅能数据层写入），E2E 用数据层造成员绕过。（原「成员仅改内容、不变 path 时内容热更不传播」缺口已修，见上「修复」段。）

## 0.2.0（2026-06-17）

> **破坏性变更（pre-1.0，按 [ADR-0007](docs/adr/0007-versioning-and-release-channels.md) 在 0.y.z 内允许、于此标明）**：管理面 `/admin/v1/*`（登录端点除外）自本版本起需 Bearer 登录令牌（FR-11）——此前开放访问的 admin API 调用方须先 `POST /admin/v1/auth/login` 取令牌再调用；agent 侧 `X-Beacon-Token` 语义不变。

### 新增
- 管理面鉴权（FR-11，自 P2 前移，见 [ADR-0009](docs/adr/0009-control-plane-auth-pulled-forward.md)）：新增 `POST /admin/v1/auth/login`（单操作者凭据 → 无状态 HMAC 签名令牌）；`/admin/v1/*`（登录除外）挂登录令牌中间件，缺/错/过期令牌一律 401；写操作 operator 改以认证身份为准写入审计，取代前端手填值；凭据/密钥走 env（`BEACON_ADMIN_USERNAME`/`BEACON_ADMIN_PASSWORD`/`BEACON_AUTH_SECRET`）不落库、不引 Redis；agent 侧共享 token 语义不变。
- agent 本地运维命令（FR-17，仅本地）：双端壳注册 `/beacon`（权限 `beacon.admin`）含 `status`（生命周期 / 连接 / 有效配置 md5 / 心跳周期 / endpoint）、`reload`（`forcePollNow` 以 md5=null 强制重拉并经幂等守卫 apply，不等长轮询超时）、`reconnect`（`reconnectNow` 重置退避重连、不清空 store/快照保 fail-static）、`resync`（依赖文件树托管 FR-14 未启用，占位提示）；命令经 `adapter.runAsync` 不上 MC 主线程、core 控制方法不碰平台库（守 ADR-0005）。并修复注册多触发点（心跳 404 / 长轮询 404 / 退避重试 / reconnect）无单飞保护导致的瞬时双注册——用 `AtomicBoolean` 单飞门 + 注册代标识收口，保证任意时刻只有一条 register→loops 在飞（并发单测覆盖连续 reconnect、reconnect 与 poll 并发、register 单飞不变量）。远程下发依赖鉴权（FR-11），本期不做。
- 文件树托管（通道B，控制面侧）：新增 `file_object` / `file_revision` 两表（整文件 blob + scope 维度 + append-only 版本，唯一键含 `path`、`content` 落 TEXT 经 GORM size 抽象不绑方言、软删哨兵同 config_item）；`internal/filetree` 纯函数包做 scope **整文件覆盖**（取覆盖链最高层那份、不深合并、不碰 merge 包）+ manifest（path→md5）+ 独立 `fileTreeMd5`（path 名纳入哈希防碰撞）；FileService（建/发布/回滚/软删，事务内 object+revision+audit 原子）+ FileEffectiveService（解析 + 文件长轮询，持独立 Hub）；admin 文件 CRUD/发布/历史/回滚端点与 agent `files/manifest`（长轮询）/`files/content` 端点；长轮询配置与文件**唤醒集合独立**（zone 改派同时唤醒两通道）；path 校验拒绝绝对路径/`..` 穿越/反斜杠防落盘逃逸。filetree 穷举单测（scope 整文件覆盖 + fileTreeMd5 幂等/防碰撞/内容敏感）全绿。agent 侧文件同步器与原子落盘（含父目录 fsync）尚未实现。
- 文件树托管（通道B，agent 侧）：`BeaconApiClient` 增 `pollFileManifest`（带本地 `fileTreeMd5` 长轮询 manifest）/`fetchFileContent`（按 path 取整文件），HTTP/JSON 仍只经 `HttpTransport`/`JsonCodec` 接口；新增 `agent-core` 的 `filetree` 包——`FileSyncer`（manifest 增/改/删纯差分）、`FileMirrorWriter`（原子写：临时文件→`FileChannel.force` 含父目录 fsync→`ATOMIC_MOVE`，`RelativePathGuard` 拒绝绝对/`..`/反斜杠逃逸目标根）、`AppliedFileManifestStore`（本地已落盘清单原子读写）、`FileTreeApplier`（先文件后清单的增量同步编排）；`AgentLifecycle` 注册成功后并行启文件树长轮询循环（独立 gen/退避、复用单飞、`adapter.runAsync` 不上 MC 主线程），**fail-static 比配置更保守**：控制面不可用/取内容失败/首启无目标态一律不动既有镜像、不写清单、绝不臆测删文件；目标根来自 config.yml `file-tree` 段（镜像落插件 plugins 基目录）。新增单测覆盖差分增改删、原子写+无 tmp 残留+路径拒绝、fail-static 不删既有/不写清单、manifest/content 解析。`resync` 命令的实际接线本期仍占位未做。
- 三方插件文件覆盖兼容（FR-15，见 [ADR-0011](docs/adr/0011-third-party-file-override-and-restricted-reload-command.md)）：在通道B 之上为无法改源码的三方插件提供 override-set（目标插件目录 + 成员文件 + 一条重载命令）。控制面新增 `file_override_set` / `file_override_set_revision` 两表（VARCHAR 枚举 + 软删哨兵 + 事务内 object+revision+audit 原子）与 admin CRUD/发布/历史/回滚 + **dry-run 只读预览**端点（全挂鉴权中间件后，FR-11）；目标根 / 成员路径 / 重载命令早校验。agent 侧新增 `override` 包：覆盖前备份（**回滚只还原不重放命令**）、`CommandWhitelist`（agent 本地白名单、默认空、单条、注入字符拒绝）、`OverridePathSecurity`（Path 级 `plugins/<plugin>/` 限定 + 拒 `..`/绝对/盘符/UNC/`.jar`/server 文件 + Windows 保留名与**段尾点/空格**专项）、`ReloadCommandExecutor`（经 `PlatformAdapter.dispatchConsoleCommand` 派发、不上 MC 主线程同步等结果、**禁 shell**——core/适配器不引入任何进程执行 API）、`ManagedFileTracker`（受管文件标记 + 外部改动告警防震荡环）。安全单测全绿，经一轮对抗式安全审查（未发现可达 RCE/穿越/鉴权绕过）。**override 应用链已接入、命令执行随白名单生效**（接线见下条）。
- 三方覆盖集命令执行接线（FR-15 接线，见 [ADR-0011](docs/adr/0011-third-party-file-override-and-restricted-reload-command.md)）：把"已建未接"的 override 应用链接入运行期——命令执行（RCE 面）正式上线，受 agent 本地白名单（默认空 = 不派发）兜底。控制面新增 agent-facing 投递端点 `GET /beacon/v1/agent/override-sets`（长轮询，带 `overrideMd5`，返回适用覆盖集的目标根 + 受限重载命令 + 成员 path，不含内容）与 `GET /beacon/v1/agent/override-sets/content`（按 `set`+`path` 取成员整文件内容），均挂 agent token 防误连；`OverrideEffectiveService` 按 scope 覆盖链解析适用集（同名取最高层、复用 fileHub 唤醒集合），覆盖集成员（`override_set_id>0`）从通用文件树清单排除以免双写错误根；覆盖集建/发布/回滚/软删事务提交后按 scope 唤醒受影响 serverId。agent 侧 `BeaconApiClient` 增 `pollOverrideSets`/`fetchOverrideMember`，新增 `OverrideSyncApplier` 编排：逐集取齐成员 → 经 `OverrideApplier`（备份 → `TargetRootSecurity` 目标根 agent 侧最终校验 + `OverridePathSecurity` 成员路径校验 → 原子覆盖 → 受管标记）→ 全量落盘成功且命中本地白名单才经 `ReloadCommandExecutor` 派发命令；`AgentLifecycle` 注册成功后并行启 override 长轮询循环（独立 gen/退避、复用单飞、`adapter.runAsync` 不上 MC 主线程）；**fail-static**：控制面不可用 / 取成员失败 / 恶意目标根一律不动既有、不派发命令、不更新基准，下轮向目标态收敛重做；**回滚只还原不重放命令**。新增 `TargetRootSecurity`（防控制面被攻破下发逃逸 plugins 的恶意目标根，agent 为最终权威，决策 4）与 `OverrideSyncApplier` 单测（落盘 + 白名单派发 / 白名单空不派发 / 取内容失败 fail-static / 恶意目标根整集拒绝 / 同 md5 幂等 / 失败后恢复）、`BeaconApiClient` 投递端点契约单测、控制面 override 投递解析 + 成员排除 + 发布唤醒集成测试，全绿。
- 下游 SDK 接入包（FR-16，见 [ADR-0007](docs/adr/0007-versioning-and-release-channels.md)）：新增纯 Java8 零三方依赖的 `agent-kit` 便捷接入层（只依赖 `agent-api`）——`BeaconAccess` 封装下游样板：回退判据只看 `BeaconAgentProvider.isAvailable()`（绝不看 connected 防 split-brain）、读已合并配置 / 查发现便捷方法、配置订阅桥（注册即重放 + 由不可用转可用补注册重放）；非有状态静态单例、不碰线程调度，身份 / zone / ORM 仍归 CoreLib 不重复。`agent-kit` 随 `agent-api` 经 shadowed 打进 BeaconAgent / BeaconAgentProxy jar（下游 compileOnly、运行期由壳提供，免 NoClassDefFound）。`agent-api` 与 `agent-kit` 配 maven-publish（group `top.wcpe.beacon`、artifact `beacon-agent-api` / `beacon-agent-kit`、version 跟随根 `VERSION`，默认 mavenLocal、远程经 `beaconPublishUrl` property/env 可选注入，不硬编码 TabooLib 仓库）。首版随 0.y.z 不承诺向后兼容（ADR-0007）。
- 管理台前端增强（FR-18）：新增登录页 + `RequireAuth` 守卫 + 401 全局拦截，`operator` 改取登录态、`client` 单点注入 `Authorization` 头。新增文件树托管页（过滤 / 新建 / 列表 + 文件详情：编辑发布 / 历史 / 并排 diff / 回滚 / 软删）与三方覆盖集页（列表 + 详情：元数据 + **发布前 dry-run 只读预览**「将覆盖哪些文件 / 执行什么命令」+ 勾选确认门控发布 + 历史 / 回滚）。文本编辑用 `CodeEditor`（textarea + 行号，不引 CodeMirror / Monaco）；不引任何新运行时依赖；不做灰度向导 / 覆盖来源徽标等（轻档）。
- SDK 与 agent-api 接入文档（FR-19）：新增 [docs/SDK.md](docs/SDK.md)——SDK 组成（agent-api + agent-kit）、发布坐标与版本对齐矩阵、`compileOnly` 接入、最小接入示例、`BeaconAccess` / `BeaconAgent` API 参考、回退判据「只看 isAvailable 不看 connected」等接入纪律。

### 变更
- 文件树托管端点写操作 `operator` 改取认证身份（`auth.Operator(ctx)`）而非请求体，与 override-set 写操作一致——`POST /admin/v1/files`、`PUT /admin/v1/files/{id}` 请求体移除 `operator` 字段，后端以登录令牌身份写审计。
- 管理台前端各写操作（配置/文件/zone/实例下线 的新建/发布/回滚/软删/指派/取消指派）不再向请求体/查询发送 `operator`——后端已统一取认证身份并忽略手填值，前端发送即冗余；同时移除随之失效的 `useOperator` hook 与 `requireOperator` 空值校验（登录后身份恒在、未登录由 `RequireAuth` 守卫拦截），登录身份仅保留侧栏「当前操作人」展示用途，行为不变。

### 修复
- `file_object` 唯一键改用定长 `path_hash`：避免 `path varchar(512)` 入 utf8mb4 复合唯一键超 MySQL 3072 字节键长致 AutoMigrate 建表失败、拖垮整库迁移。
- agent 从仓库根 `VERSION` 注入 `project.version`（兑现 ADR-0007；此前为 `unspecified`，e2e jar 名解析成空版本）。
- bungee 壳显式 `compileOnly` 引入 `net.md-5:bungeecord-api`，修复 TabooLib `install(BungeeCord)` 未把 bungee API 上编译类路径致编译失败。
- override 反馈环读盘异常（目标为目录占位 / 不可读）改为跳过该文件 + 告警，避免单文件令 override 同步异步循环静默停摆。

### 安全
- 管理面鉴权（FR-11）：admin API 由开放访问改为需登录令牌（见上方破坏性变更）；写操作 `operator` 取认证身份、不可手填伪造。
- 三方覆盖命令执行（RCE 面）随 FR-15 接线正式上线，过专门对抗式安全审查（9 条 ADR-0011 约束接线后全成立、未发现可达 RCE / 路径穿越 / 鉴权绕过 / 主线程阻塞）；受 agent 本地白名单（默认空 = 不派发任何命令）兜底、控制面不下发白名单。**已知项**：命令执行的真机端到端（配置覆盖集 + 白名单 + 对真实插件派发重载命令）尚未单列 E2E（默认 inert），生产启用白名单前建议补跑。

## 0.1.0（2026-06-17）

### 新增
- 项目立项与第一期（MVP）设计定稿：确立"控制面（Go + 内嵌 React）/ 数据面（Bukkit/Bungee agent）"架构。
- 架构文档 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)：控制面/数据面切分、MySQL+GORM 六表数据模型、scope 覆盖链合并、REST 长轮询热更机制、docker-compose 单节点部署。
- REST 契约 [docs/API.md](docs/API.md)：agent 侧与 admin 侧端点。
- 架构决策记录 [docs/adr/](docs/adr/)：自研而非用 Nacos、Go+内嵌 React 栈、MVP 去 Redis、zone 由控制面权威指派、agent 传输/序列化抽象层、REST 长轮询推送。
- 文档治理：PRD 入库为活文档（[docs/PRD.md](docs/PRD.md)）、新增演进与维护指南（[docs/CONTRIBUTING.md](docs/CONTRIBUTING.md)）与文档同步规则（`.claude/rules/doc-sync.md`），确立"文档即代码、ADR 不可变只取代"的防漂移流程。
- 工程化补齐：版本来源与发布渠道（[ADR-0007](docs/adr/0007-versioning-and-release-channels.md) + 根 `VERSION`）、GitHub Flow 分支模型与 PR/Issue 模板、运维手册（[docs/OPERATIONS.md](docs/OPERATIONS.md)）与安全说明（[SECURITY.md](SECURITY.md)）、迭代技能补充（`publish-snapshot` / `hotfix` / `bump-dependencies`）。
- 可演进与静态检查：PRD 功能需求加"状态"列（计划 / 开发中 / 已交付@版本）作活路线图；CONTRIBUTING 增"文档如何长期演进"章节；新增代码静态检查规范（`.claude/rules/static-analysis.md` + 根 `.golangci.yml`）。
- 维护期操作手册：CONTRIBUTING 增"维护迭代周期"（工作项→技能路由 + 端到端循环）、ADR 实操指引（编号 / 何时写 / 取代示例）、文档冷热分层（高频 / 中频 / 低频 / 近乎不变）。
- 变更速查：CONTRIBUTING §10.1 加"一次变更各动哪些"表（feat/fix/重构/回滚/依赖/发版/快照/架构决策/开新阶段 → 动哪些文档与产物，含版本号 / ADR / 期数的变动频率），讲清"100 feat + 100 fix 也几乎不动期数"。
- 提交规范强化：git-commit 增两条强制约束——禁止阶段性词语（Phase/P0/MVP/Sprint/迭代，按功能点而非开发阶段描述）+ 最小提交粒度（独立可编译 / 只做一件事 / 不混 feat·fix·refactor），各附合格与不合格示例。
- 文档维护技能：新增 `update-docs`（纯文档工作：写 / 取代 ADR、原地更新架构 / API、修文档漂移、整理文档），并接入维护迭代周期路由表。
- 审计闭环修正：补 `.env.example` / `web/dist/.gitkeep`；新增 [ADR-0008](docs/adr/0008-config-soft-delete-and-effective-md5.md)（软删唯一键哨兵 + 有效配置 md5 取舍）；验证门权威判据改挂入库真源（PRD 验收 + 高风险区测试 + 组件测试绿），不再依赖不入库的实施计划；统一 agent 模块↔jar 命名；补测试分层、备份常态化与恢复演练、`govulncheck` 漏洞入口。
- 收尾：采用 [MIT 许可](LICENSE)；SECURITY 明确为内部项目、不对外接收漏洞报告；从 `.claude/rules` / `.claude/skills` 清除"M0 未落地"等过渡性措辞（稳态规则只陈述既定事实，过渡状态归 README 当前状态与 `.tmp` 计划）。
- ADR 导航：CONTRIBUTING §3.1 与 adr/README 补"ADR 保持稀少、现状看 ARCHITECTURE、取代修剪活跃集、不必通读、增长过快是滥写信号"说明。
- 功能规格：新增 `docs/specs/`（右尺寸 per-feature spec，单文件一功能 + `_template.md`）——非平凡功能开发前先写需求/设计/任务/验收；接入 `develop-feature`、CONTRIBUTING 文档地图与冷热分层（小改动免，PRD 与 spec 分工见 `docs/specs/README.md`）。
- PRD 分期去硬编码：§7 改为按主题描述各期 + 指向 §4「期」列为唯一来源，加 FR 不再需手改区间（与"状态列""ADR 编号"同理，消除双源）；并注明分期是少数粗粒度阶段、产品成熟后改按版本 + 功能组织，不会堆到上百期。
- 仓库骨架与最小可运行控制面落地：Go 控制面（chi + GORM）可起服连 MySQL、AutoMigrate、预置 prod/test 两环境并经 `GET /admin/v1/namespaces` 返回；分层 router→handler→service→repository，新增 render（统一响应/错误 + traceId）与 apperr（领域错误）两个叶子包；内嵌前端经根包 `//go:embed all:web/dist` + SPA 回退处理器提供。
- 前端骨架：Vite + React + TypeScript 空壳管理台 + apiClient（react-router + @tanstack/react-query）。
- 双端 agent 骨架：Kotlin/TabooLib 三模块 Gradle 工程（agent-core 纯 Kotlin、agent-bukkit 打包 BeaconAgent、agent-bungee 打包 BeaconAgentProxy），`gradlew build` 通过。
- 部署：多阶段 Dockerfile（node 构建前端 → go 内嵌编译 → 极小非 root 镜像）+ docker-compose（beacon + mysql，含健康检查与命名卷）+ `config.example.yaml`，`docker compose up` 可起全栈。
- 配置中心（无推送）：scope 覆盖链键级深合并内核（yaml/json/properties codec 键序稳定、标量覆盖/map 深合并/list 整替/null 删键、整体 md5 纳入 dataId 名）；config_item/config_revision/zone_assignment/audit_log 四表（软删唯一键用固定哨兵、content 经 GORM size 抽象不绑方言）；配置 CRUD/发布/历史/回滚/diff（事务内 item+revision+audit 原子，发布做格式/大小/解析与跨层 format 一致性校验），有效配置按覆盖链解析（收敛只看 md5）；`/admin/v1/configs` 全套端点；merge 穷举单测 + 真实 MySQL 全流程与四层合并集成测试。
- 注册/发现/健康 + zone 分配：`runtime.Registry`（内存 map+RWMutex、读返深拷贝、重复 serverId 按 lastHeartbeat 新鲜度守卫——故障换机不误杀）+ 单 goroutine 健康扫描（online→lost→offline，offline 保留）；agent 侧 register（解析回填 group/zone）/heartbeat/report/discovery（挂 X-Beacon-Token 中间件）；admin 侧实例列表/详情/下线、zone 指派 CRUD 与汇总（改派即时重算有效配置并刷新内存归属，长轮询唤醒留待 M3）；capacity/weight 顶层、metadata 自定义、无 canary；runtime 并发单测（-race）+ REST 与改派重算集成测试。
- 长轮询热更：`longpoll.Hub`（缓冲为 1 的 notify channel、按 serverId/namespace 唤醒）+ `config/effective` 长轮询入口"先注册 waiter 再算 md5、唤醒即重算比对"（变了 200、未变挂起、超时 304）；发布/回滚/软删/改派事务提交后按 scope 算最小受影响集合再唤醒（global→全 ns、group→查内存、zone→反查 DB、server/改派→单 serverId）；有效配置未分配回退 groupHint；Hub 并发单测 + 真实 MySQL 长轮询时序集成（立即返回/超时/唤醒/只唤醒受影响/改派热推）。
- 审计查询端点：`GET /admin/v1/audits`（按 namespace/action/targetType/targetRef/时间过滤 + 分页，时间倒序，返回 total+items），补齐管理台审计页所需后端；集成测试覆盖过滤/分页/排序。
- React 管理台：configs（过滤/新建/详情发布/历史/diff/回滚/软删）、instances（过滤 + 5 秒健康轮询 + 未分配高亮 + 下线）、zones（指派 CRUD + 汇总）、audits（过滤分页）、namespaces（列表/新建）；react-router 可深链 + @tanstack/react-query；纯 CSS 无新增依赖；经根包 `go:embed all:web/dist` + SPA 回退由单二进制同端口供 UI+API。深链刷新不 404、无头浏览器渲染确认 React 正常挂载。
- 双端 agent（Kotlin/TabooLib，五模块实现 ADR-0005）：agent-api（纯 Java8 只读 API：读有效配置 + 查发现）/ agent-core（零具体库依赖：HttpTransport·JsonCodec 接口 + BeaconApiClient 五调用 + 生命周期状态机 + 快照 + applier + 退避）/ agent-adapters（OkHttp + kotlinx，唯一碰具体库）/ bukkit·bungee 壳。生命周期 BOOTSTRAP→REGISTERING→RUNNING→DEGRADED 全异步不阻塞主线程；先点亮本地快照 fail-static、控制面挂不回退配置不阻断玩家；长轮询续杯（200 apply+report 续新 md5、304 续旧、连接失败退避重连）；插件主类 object+@Awake 不继承 JavaPlugin、身份缺失 fail-fast；okhttp/kotlinx 经 @RuntimeDependencies 运行期下载不打包、打包期 relocate 对齐其命名空间（产出 BeaconAgent / BeaconAgentProxy）。无 canary、有效配置无 version 代际号、register 的 capacity/weight 顶层、metadata 仅 map<string,string>。29 个单测（core 纯逻辑 + adapters 真实 codec 对假 transport）。真机 MC 端到端属 M6。
- 打包与端到端验收：多阶段 Dockerfile 全量构建 + `docker compose up` 起 beacon+mysql（M0/M4 已验）；新增 agent-e2e / agent-e2e-bungee 验收插件（以业务插件身份经 agent 纯 Java 只读 API `config().raw()/md5()/onChange()` 读配置并监听变更），用 TabooLib runServer/runBungee 自动下载并运行 Paper 1.20.4 + Waterfall 1.20（自动 EULA），双端跑通两条端到端时序——①首次接入（双端 instances online）②发布热更（业务插件经 API 读到 mode A→B→C，PUT 后约 3s 不重启 apply）——且审计可查（config.create/publish）。docs/OPERATIONS 增端到端验收跑法。

### 变更
- agent 包路径从 `com.beacon.agent` 迁移到 `top.wcpe.beacon.agent`（e2e 模块 `com.beacon.e2e` → `top.wcpe.beacon.e2e`）；Gradle group 同步为 `top.wcpe.beacon.agent`，第三方库经 `@RuntimeDependencies` 运行期下载不打包、其打包期/运行期 relocate 命名空间随之为 `top.wcpe.beacon.agent.lib.*`。**对 agent-api 消费方为破坏性变更**：业务插件需同步更新 `compileOnly` 坐标 group 与 `import`。并对齐 CoreLib 的 TabooLib 用法——bungee 改枚举式 `install`、双端 TabooLib 版本统一为 `6.3.0-afd75a7`、移除冗余的 `relocate("taboolib", …)`（jar 内 taboolib 命名空间不变）。
- 控制面默认 HTTP 端口由 `8080` 改为 `8848`（管理台与 agent 同端口）；web 开发代理、agent 默认 endpoint、`.env.example` / `docker-compose.yml` / `Dockerfile` 及运维文档同步收敛到 `8848`。
- 明确 P1 范围：心跳响应 `configDirty` 优化提示位有意不在 P1 实现、恒返 `false`（变更感知由长轮询负责，agent 不依赖），归档 P2；代码注释与 `docs/API.md` / `docs/PRD.md` 同步标注。
- 集成测试加 `//go:build integration` 标记与单测隔离：`go test ./...` 只跑单测、`go test -tags=integration ./...`（+ `BEACON_TEST_DSN`）才跑集成，杜绝集成被静默 `t.Skip` 误判"全绿"；运行方式见 `docs/OPERATIONS.md` §8，`testing-and-quality` 规则同步。

### 修复
- 审计来源 IP 恒空：config / zone / instance 三处审计此前未写 `client_ip`，现由 handler 提取请求来源 IP（X-Forwarded-For 首跳 → X-Real-IP → RemoteAddr）按既有显式传参约定透传至 service 审计写入，管理台"来源 IP"列可用（FR-7 / PRD §6⑧）。

> 第一期（MVP）首个正式版本：配置中心、服务注册/发现/健康/zone 分配、长轮询热更、React 管理台、双端 agent 全部落地并验收——集成测试真跑全 PASS（`-tags=integration` + MySQL），PRD §6 八条真机真集群逐条通过（秒级 apply / 回滚 / 三层合并 / zone 热推 / 健康 TTL / 杀控制面 fail-static + 重连 / 同 serverId 守卫 + 故障换机不误杀 / 审计可查），FR-1~8 已交付@v0.1.0。
