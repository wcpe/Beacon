# Beacon 架构设计（第二版）

> 本文是**第二版（0.20.x 起）架构真源**：面向 MC 集群的调度中间件控制面「怎么建」的总览与导航，与 [PRD.md](PRD.md)（要什么）、[ROADMAP.md](ROADMAP.md)（何时建）、[UX.md](UX.md)（前端交互）、[API.md](API.md)（REST 契约）、[specs/](specs/)（各域权威规格）、[adr/](adr/)（决策）配套。细节一律引用规格 / ADR，不在此复制表结构、端点表与状态机正文。
>
> **Legacy 边界**：`v0.1.0` – `v0.19.x` 为第一版探索期；其第一版架构描述以 git 历史与 Legacy ADR 追溯，本文不再维护第一版细节。
>
> **Legacy 前端已退役（FR-138）**：根级 `web/` 目录是第一版管理台，自 P1 起因「第二版二进制只嵌 `apps/web`」而冻结，此后不再演进；现已删除。其历史实现与 E2E 用例由 git 历史（`git log -- web/`）追溯，CI 与 E2E 不再为其保留门禁。
>
> **配置能力已移除**：配置中心 v1/v2、文件树与文件资产、交付变更单与编排、覆盖集、`features.config-delivery` 开关、配置导出与只读网关，以及连带的反向抓取、拓印、可逆操作与 git 导出配置镜像均已从控制面与前端删除（数据库表不自动 DROP）。相关历史规格与 ADR 保留可追溯，现状以本文与 [§1.1 的分层边界](#11-职责边界) 为准。

## 1. 定位与边界

Beacon 是**集群调度中间件的控制面（control plane）**：集中存储"事实"（身份、区服权威、健康、调度决策、消息追踪、审计），对外提供查询 / 下发与编排，**不写任何游戏逻辑**。BungeeCord 代理与 Bukkit / Paper 子服是**数据面（data plane）**：跑玩家与游戏逻辑，各接一个轻量 agent。

| | 控制面（Beacon） | 数据面（BC / Bukkit + agent） |
|---|---|---|
| 职责 | 身份确认、区服权威、健康值与调度决策、消息单跳中转、审计告警 | 跑游戏、采样上报、执行控制面下发的运维命令与文件同步、向业务插件提供本机 agent-api |
| 变更频率 | 低频（分钟级管理操作） | 高频（秒级采样与玩家行为） |
| 形态 | 独立 Go 进程 + 内嵌 React 管理台，单二进制 | Kotlin/TabooLib 插件 |
| 故障影响 | 管理与调度决策暂不可用，**玩家照常进服**（agent fail-static） | 玩家受影响（真正的入口单点） |

四条硬边界（PRD §3，违反即架构漂移，见 [.claude/rules/architecture-invariants.md](../.claude/rules/architecture-invariants.md)）：

- **fail-static**：agent 持本地快照（候选缓存、心跳与身份），控制面不可用时按快照降级继续，绝不阻断玩家进服、绝不阻塞 MC 主线程。
- **业务插件只走本机 agent-api**：调度候选、健康事实、跨服消息一律经 agent 本机门面获取；直连 Beacon HTTP 不作为契约、随时可变（[API.md](API.md)「agent-api」节）。门面**对 zone 只读**——唯一写面是节点[自声明](adr/0086-agent-self-declaration-narrow-write-surface.md)的窄入口（只能声明**自己节点**的容量与键值标签，改 zone / 写他人不可达，见 [FR-243](PRD.md) 与 [规格](specs/agent-self-declaration-runtime-refresh.md)）；该声明的标签同时是调度**准入作用域**（[FR-244](PRD.md)）的判定输入——只读接入、不新增第二真源，细节见[规格](specs/sched-admission-scope.md)与 [ADR-0087](adr/0087-scheduling-admission-scope-over-self-declared-labels.md)。
- **namespace 强隔离**：注册 / 调度 / 消息 / Agent 操作四个面默认禁止跨 namespace，跨域仅经后台显式单向信任关系（capability 级）开放并额外审计（[v2-namespace-isolation.md](specs/v2-namespace-isolation.md) §4）。
- **首次接入人工确认**：新 agent 注册后处于待确认态，未确认、未分配区服前不可调度（[v2-agent-identity.md](specs/v2-agent-identity.md)）。

### 1.1 职责边界（FR-286）

多系统并存时，「这个功能该放哪」必须有标准答案，否则会缓慢长出两套并行真源。2026-10 定案的分层如下（退役记录见 [spec](specs/config-delivery-feature-gate/spec.md)）：

```
Beacon（本仓库）= 集群路由控制面
  唯一职责：回答「玩家该去哪个服」
  包含：拓扑权威 / 调度决策 / 跨服消息 / 健康 / agent 身份 / 审计 / 告警
  不含：配置下发（已迁出，见 JianManager）、业务语义（永不做）

JianManager = 基础设施 + 通道层 + 配置中心
  唯一职责：管理机器上的内容与进程
  包含：实例生命周期 / 文件 / 配置（真源）/ 制品 / 快照 / 业务通道
  不含：集群路由、业务语义

ServerProbe = 数据面中介
  唯一职责：插件与平台之间的路由
  不含：任何具体业务实现

业务台（独立）= 业务语义持有者
  包含：活动、经济、背包、匹配等全部玩法规则
```

**判定规则**——一个问题就能判断：

> 需要知道「**玩家 / 区服 / 路由**」→ 放 Beacon；
> 需要知道「**文件 / 进程 / 配置内容**」→ 放 JianManager；
> 需要知道「**业务规则**（活动、经济、背包）」→ 放业务台。

举证三个易混场景：

| 场景 | 归属 | 理由 |
|---|---|---|
| 玩家该连哪台子服 | Beacon | 需要玩家 + 区服 + 在线名册 |
| 某服 `plugins/Foo/config.yml` 的内容 | JianManager | 只需要文件内容与进程 |
| 「周三 20 点开双倍经验」 | 业务台 | 需要业务规则，不需要路由也不需要文件 |

**Beacon 仅集群路由控制面，配置 / 文件 / 交付由 JianManager 或其他外部配置系统承担。**

历史上 Beacon 曾内置配置中心、文件资产、交付变更单与覆盖集，并以 `features.config-delivery` 开关默认关闭（FR-284/285/286）。现该能力已**整体移除**：配置中心 v1/v2、文件树与文件资产、交付变更单与编排、覆盖集、开关本身、配置导出与只读网关，以及连带的反向抓取、拓印、可逆操作与 git 导出配置镜像均已从代码与前端删除。**路由、MCP 工具、前端入口全部不再存在**（不是关闭态，而是没有该能力），也没有重新开启的开关。数据库旧表与历史数据**不自动 DROP**，需要迁移或归档时由部署方自行处理；退役记录见 [config-delivery-feature-gate](specs/config-delivery-feature-gate/spec.md)。

### 1.2 声明式拓扑

GitOps 仓库保存期望拓扑。JianManager 固定提交、审批和发布，Beacon 保管已发布版本和实际映射，Agent 持续提供在线事实。[拓扑发布协议](specs/v2-topology-release.md)提供原子写入和回读核对。现有服务器身份和归属仍由 Beacon 的确认及审批流程维护。

### 1.3 受管节点的发布排空

业务插件在本机提供就绪和入口状态。Agent 通过既有身份渠道回报本节点事实。控制面只维护临时准入和安全回读条件，发布控制器承担授权、进程核验及停服动作。接入登记、序号游标和排空归属持久化，业务快照留在内存。健康视图读取时叠加准入，调度和候选路径均不查库。详见[受管发布与安全停服](specs/serving-maintenance.md)。

## 2. 仓库布局与模块

### 2.1 monorepo 工作区布局（随 P1 · 0.21.x 落地，FR-173）

pnpm workspace + Turborepo，`turbo run lint / test / build` 全仓一键：

```
apps/
  server/      Go 控制面（cmd/ + internal/ 已迁入；go:embed、Makefile、CI、脚本同步适配）
  agent/       Kotlin/TabooLib agent
  web/         第二版管理台（栈见 §6；发布二进制只嵌它。注意是 apps/web，与已退役的根级 web/ 无关）
  ui-wiki/     UI 控件博物馆（每个 @beacon/ui 导出控件必有展示页，覆盖率进 CI 门禁，FR-175）
packages/
  ui/          @beacon/ui 通用控件包（新管理台组件一律取自此，禁止页面私建通用控件）
  contracts/   @beacon/contracts 对外响应契约类型（纯 type-only，无运行时依赖；apps/web 与 devmock 共同依赖）
  devmock/     MSW handlers 按 API 域组织，浏览器与测试双端共享（P2 全量 mock 底座）；反向依赖 contracts
  eslint-config/ typescript-config/   共享工程配置（静态检查最严档三线，FR-176）
```

当前物理现状：Go 控制面在 `apps/server/`，agent 在 `apps/agent/`，管理台在 `apps/web/`，UI 包与控件博物馆已提升到 `packages/ui` 与 `apps/ui-wiki`；第一版前端（根级 `web/`）已退役删除（FR-138）。布局与栈的决策见 [ADR-0060](adr/0060-monorepo-layout-and-v2-frontend-stack.md)（monorepo 与第二版前端栈）、[ADR-0061](adr/0061-strictest-static-analysis-three-lines.md)（静态检查最严档三线）。

### 2.2 控制面（Go）分层原则（沿用）

单 Go module、单二进制，分层 `router → handler → service → repository` 依赖单向向下；handler 不碰 GORM 与内存结构；进程内可变运行态单列 `runtime` 域（注册表 / 健康 / 长轮询 hub 等），由 main 装配注入 service，锁独立不嵌套、DB IO 一律在锁外；合并 / 校验 / 脱敏等纯逻辑做成无副作用叶子包便于穷举单测。多表写在 DB 事务内原子完成，**事务提交成功后**才触发长轮询 / SSE 唤醒。

### 2.3 agent（Kotlin）五模块抽象（沿用 [ADR-0005](adr/0005-agent-transport-codec-abstraction.md)）

`agent-api`（纯 Java8 契约，业务插件 compileOnly；对 zone 只读（原配置只读面已随配置能力移除），本机自声明涵盖容量、标签与可选的业务状态，见 [ADR-0102](adr/0102-agent-serving-provider.md) 和 [ADR-0086](adr/0086-agent-self-declaration-narrow-write-surface.md)）/ `agent-core`（平台无关核心，零具体库依赖，transport·codec 只依赖接口）/ `agent-adapters`（OkHttp + kotlinx 适配器，唯一碰具体库）/ `agent-bukkit` / `agent-bungee` / `agent-velocity`（各平台独立打包）。两种代理通过 `agent-proxy` 共享源码装配生命周期、消息、连接上报和指标；平台壳仅接入对应公开 API。Velocity 以 `beaconagentproxy` 加载，沿用 `role=bungee`（v2 `kind=proxy`）而不引入新角色；同一逻辑代理只运行一个平台。下游插件声明对该 ID 的依赖，仅编译期引用 `agent-api` / `agent-kit`，由代理壳提供唯一门面。首次选服只改 `PlayerChooseInitialServerEvent`，已连接后端的掉线回退只处理 `KickedFromServerEvent`，不干预业务转服。agent 自管身份文件，不依赖 CoreLib；阻塞 IO 一律 TabooLib async，绝不上 MC 主线程。

#### Agent 依赖加载

三端复用 `AgentRuntimeLibraries` 的 `@RuntimeDependencies` 清单。源包名通过 `!` 保留，目标包名由 TabooLib Gradle 插件随调用方映射。共享模式跟随 Provider，内嵌模式跟随当前构建的 Kotlin 版本。带库模块直接复用对应平台的编译输出，通过同一套打包规则携带运行库。已有类命中注解中的探测条件后，框架跳过对应依赖下载。各模式的选用见 [Agent 接入](../README.md#2-接入-agent)。

#### 受管业务状态

后端 Agent 只上报本机采集的就绪与在途事实。提供方在游戏侧关闭新准入，Agent 不发起进程操作。控制面先核对运行标识与报告时效，发布方再对照守护进程代次。详见[维护协议](specs/serving-maintenance.md#本机业务提供方)。

#### Agent 定时任务

心跳和兼容旧版的资产扫描只在定时回调里核对运行状态并投递任务，阻塞式 HTTP、文件遍历和锁等待由后台工作线程承担。工作线程执行前再次核对当前代次，停机或重连前排队的过期任务不发请求。

现行控制面已移除周期资产清单。Agent 默认关闭该扫描，只有对接仍提供清单接口的旧控制面且显式开启 `assets.legacy-manifest` 与 `assets.enabled` 时才启用。旧模板只设置 `assets.enabled` 不会恢复扫描。

## 3. 领域模型（概览）

权威表结构统一定义在 [v2-zone-authority.md](specs/v2-zone-authority.md) §3（**全仓建表约定 + 权威实体表**），其余规格按表名 / 字段引用、不得复制另定。

**建表约定要点**（zone-authority §3.1）：表名单数 snake_case（GORM 显式 `TableName()`）；主键 `id` BIGINT 自增经 GORM 抽象；**不建 DB 级外键**，引用完整性由 service 层事务校验；枚举落 VARCHAR + 应用层校验、json 落 TEXT、时间 UTC；禁 MySQL 专有特性（ENUM/SET/JSON 列、分区表语法），必须可切 Postgres；v2 内容指纹统一 sha256。

| 实体 | 一句话职责 | 状态机 / 枚举权威 |
|---|---|---|
| `namespace` | 强隔离边界；持接入 token 哈希（明文仅创建 / 轮换时一次性返回）；旧 DELETE 已迁移为 `namespace_delete_migrated`，不再提供硬删旁路 | [v2-namespace-isolation.md](specs/v2-namespace-isolation.md) |
| `namespace_trust` | 单向互通信任行（from → to + capability），收回 / 复活复用同一行 | capability / status 枚举归 namespace-isolation §3 |
| `env` + `env_namespace` | 纯展示 / 过滤维度，一环境映射 0..N 个命名空间，单个空间最多归一个环境；不参与隔离、调度与作用域链。环境保存 `mapping_version` 用于条件替换，版本检查、映射修改和审计在同一事务内；失效范围不得回退全量 | zone-authority §4.1、FR-297 |
| `bc_cluster` / `region` / `zone` | 区服结构三层（BC 集群 → 大区 → 小区）；zone 是调度单元，名在 namespace 内唯一 | zone-authority §4.6 |
| `server` | 子服 / BC 节点；kind 双挂归属（proxy→bc_cluster、backend→zone），含默认入口与排空标记；**归属只由控制面指派**（[ADR-0004](adr/0004-zone-authority-control-plane.md) 延续，agent 不声明 zone） | zone-authority §3.6 / §4 |
| `agent_identity` | agent 首启身份与 `namespace + serverId` 的绑定；列形态锁在 zone-authority，状态机在身份域 | [v2-agent-identity.md](specs/v2-agent-identity.md) §4.3 |

其余各域实体（指标批 / 健康快照 / 调度决策、连接 / 消息、归档任务、文件同步任务等）由各自规格 §3 权威定义。配置中心、文件资产、交付变更单与覆盖集相关的实体已随配置能力移除，不再建表或对外提供；历史表保留在既有数据库中等待部署方自行处置。

### 空空间首签

初次接入沿用审批注册表、执行回执和空间摘要。执行前检查当前身份及服务器记录，拒绝覆盖已有凭据。明文只写入服务端限权目录，详见 [ADR-0099](adr/0099-namespace-enrollment.md)。

## 4. 存储架构

- **MySQL + GORM 可移植**（沿用）：遵 §3 建表约定，禁一切方言专有；MySQL 与 sqlite（E2E 基线）行为一致，可切 Postgres。
- **热库 / 归档库双 database**（[v2-hot-cold-archive.md](specs/v2-hot-cold-archive.md)）：热库存近期数据；到保留期由进程内归档器（goroutine 定时器，无外部调度组件）**先归档、行数 + 抽样哈希校验通过后、才删热库**。归档落同 MySQL 实例独立 database `beacon_archive`（同名同构建表）；归档库不可达仅降级归档能力、不阻断控制面启动。冷查询默认只查热库，显式 `includeArchived=true` 才跨热 / 冷合并（挂各查询域端点）。
- **日期后缀分表**：大流量时序数据一律 `<基名>_YYYYMMDD` 日表、首写当日按需建表（禁分区表语法）——指标域 `metric_sample` / `health_snapshot` / `sched_decision`（[v2-metrics-health-scheduling.md](specs/v2-metrics-health-scheduling.md) §3），连接消息域 `conn_detail` / `msg_trace` / `msg_payload`（[v2-connection-message-storage.md](specs/v2-connection-message-storage.md) §3.1，payload 与元数据分表、可按不同保留期归档）、MCP 域 `mcp_invocation`（[mcp-invocation-audit.md](specs/mcp-invocation-audit.md) §3.2）。跨表查询映射为日表集合逐表游标合并，强制时间窗 / 精确 ID 防全量扫描；低频小表不分表、不归档。`metric_sample_v2` 唯一键为 `(namespace_id, server_id, bucket_start_ms)`（FR-287）：serverId 仅 namespace 内唯一，旧键缺 namespace 会让跨 namespace 同名服同刻样本互相覆盖；升级靠日表新建即生效、零迁移。读链路（series/snapshots/messages/connections）支持复合身份字面量 `<namespaceId>:<serverId>` 精确选服，裸 serverId 维持跨 namespace 合流旧语义。
- **真源切分**（沿用）：注册 / 在线 / 健康实时态的真源 = Go 进程内存（健康周期快照另入库仅供回放）；身份、区服权威、指标批、调度决策、连接消息、审计等事实真源 = MySQL。两者不互为权威、不互相阻塞。
- **写入纪律**：agent 批量上报走「请求线程只校验入有界内存队列即回 202、后台 worker 批量入库」，队列满 429 退避；禁请求主线程长耗时（PRD NFR）。
- **告警与诊断（FR-299～302）**：健康扫描只推进异常状态，恢复由注册或心跳触发。事件持久化保留每次失联状态转换，重复提醒仅在即时通道合并。连接批的代理发送时刻只用于诊断，分片仍按连接建立日。两项热阈值走[运维设置](specs/ops-settings-store.md)，连接池大小只在启动时读取。MCP 诊断窗口在各数据源统计和分页前生效，运行时累计量与窗口量分开。

## 5. 通信架构

base path 分面与跨域通用约定（认证、错误体、分页、命名风格）的权威真源在 [API.md](API.md)「第二版契约草案 · 通用约定」，端点明细在各规格 §5（全域索引亦见 API.md）：

| 面 | base path | 机制基调 |
|---|---|---|
| 管理面 | `/admin/v2/*` | 登录令牌 / API 密钥（full / readonly）；任务实时进度可用 SSE（如文件同步事件） |
| agent 面 | `/beacon/v2/agent/*` | `X-Beacon-Token`（namespace 级）+ `X-Beacon-Identity`（注册期另带 `X-Beacon-Boot`）；身份确认前仅可调 register / registration |
| v1 数据面（Legacy） | `/beacon/v1/agent/*` | 数据面要求 namespace access token + DB 权威已确认身份（`X-Beacon-Identity`，`X-Beacon-Boot` 供冲突检测与陈旧 boot 识别），自报 namespace / serverId 仅作待校验声明、归属不符 `404`；注册与机器注册通道仍以共享 token 判定受信内部调用方（[ADR-0094](adr/0094-v1-agent-data-plane-authoritative-identity.md)） |

- **agent 面 REST + 长轮询基调**（沿用 [ADR-0006](adr/0006-rest-long-poll-push.md)）：状态长轮询无变化 304（身份 registration）、队列长轮询无消息 204（消息 poll）；agent 命令下发沿用既有长轮询命令通道，v2 各域只登记新命令类型（如 `bc-directory-resync`、日志拉取与目录浏览）、不另建通道，命令 payload 与审计 detail 绝不携带正文内容。
- **跨服消息经控制面单跳中转**（[v2-connection-message-storage.md](specs/v2-connection-message-storage.md) §4）：上行 REST `messages/send`、下行长轮询 `messages/poll` + `ack` 回执，不引入 Redis / MQ。此决策由 **[ADR-0063](adr/0063-cross-server-message-control-plane-relay.md) 取代 Legacy [ADR-0016](adr/0016-agent-cross-server-messaging-middleware.md)**（其 Redis 通道与第二版禁 Redis 冲突）落地；玩家名册权威随之迁至控制面 `conn_detail` 内存快照。
- **配置交付数据面已移除**：原先的 `/beacon/v2/stream/delivery/*`、变更单编排与 blob 中转通道随配置能力移除，控制面不再承担配置 / 文件交付的流式传输与灰度生效。保留的文件同步走专用 file-sync 通道。
- **控制面不直连 agent**：管理面一切对 agent 的动作（强制重同步、取日志、目录浏览）经命令通道 + agent 面回传端点完成，agent 不开端口、控制面不反向连接。

同一进程内，广播主题按注册顺序向全部订阅者派发，每次注册拥有独立的注销句柄。首个订阅者接通传输层，最后一个注销时解除订阅。派发使用开始时的快照，回调内的增删从下一条消息生效。某个处理器异常时仍调用其他处理器，HTTP 中转按接收节点返回一份失败回执。定向消息及 RPC 的按类型分派保持不变。

## 6. 前端架构（apps/web，随 P1 建立）

- **技术栈**：Vite + React Router + TanStack Query（服务器状态）+ Zustand（客户端状态）+ react-i18next + MSW（经 `packages/devmock`，浏览器与测试共享 handlers）。服务器态 / 客户端态归属边界写入规范（FR-174）。
- **UI 供给**：组件一律取自 `packages/ui`（@beacon/ui）；每个导出控件在 apps/ui-wiki 有展示页，覆盖率检查进 CI 门禁（FR-175）。开发期启动 / 覆盖率 / 新增控件流程见 [UI-WIKI.md](UI-WIKI.md)。
- **契约类型独立**：对外响应契约类型（各域 HTTP 响应形状 + 枚举构件 + 通用壳 `Paged` / `MockErrorBody`）的真源在 `packages/contracts`（@beacon/contracts，纯 type-only、无运行时依赖）；`apps/web` 生产代码只 `import type` 自 contracts、不再类型层依赖 mock 包，`packages/devmock` 反向依赖 contracts 并以 handler 的 `satisfies XxxResponse` 锚定契约防漂移。依赖方向与迁移决策见 [ADR-0062](adr/0062-frontend-contract-types-package.md)（FR-155 前置）。
- **页眉资源采样（FR-272）**：控制面状态端点采集控制面进程 CPU 与 Go 堆内存，页眉以独立的 8 秒周期轮询展示；CPU 与堆使用率超过 80% 时呈警告色，采集失败显示占位符并保留上次成功值。
- **mock-first 交付**：P2 以演示模式做出全量 mock 管理台（FR-159 / FR-172），页面数据形状只依赖 API 契约草案、mock 覆盖空态 / 常规 / 超大量 / 异常四形态、逐页过 mockup 评审门拍板；P3 起后端按域落地时**同阶段把对应页面从 mock 切真并真机验收**，禁止攒到最后统一联调（[ROADMAP](ROADMAP.md) §4）。开发期 `pnpm --filter @beacon/web dev` 恒为演示模式（免登录 + MSW）；常规 `vite build` 不注册 mock。devmock 的四态场景与数据量 / 延时独立持久化，统一 handler 包装层注入延时；数据量覆盖拓扑、审批与 MCP 流水，空态 / 异常优先且 huge 保留旧基线；Mock 开发工具由 demo 条件动态导入，常规 build 剔除。
- **信息架构**：顶层运维总览 + 全局审批 + 集群 / 可观测 / 接入与自动化 / 系统四大域，页面清单、唯一职责与全局交互契约以 [UX.md](UX.md) §2 / §4 为真源；评审门规则见 [.claude/rules/ux-spec.md](../.claude/rules/ux-spec.md)。

## 7. 关键时序（简要）

- **agent 首次接入（人工确认）**：agent 首启生成并持久化身份文件 → 携 token + identityId 注册 → 控制面落待确认、出现在 `/servers` 待确认列表 → 管理员 approve（可同时落区）/ reject → agent 经 registration 长轮询秒级感知 → 确认且分配后方可调度。冲突 / 禁用 / 解绑同一状态机（[v2-agent-identity.md](specs/v2-agent-identity.md) §4）。
- **换区工单**：已分配服改归属必须解绑 + 重新人工确认——`server-rezones` 整批事务解绑、清归属、记预填目标 → agent 自动重入待确认（换区中不可调度）→ 管理员重确认按预填落区 → 调度候选 / 拓扑按分配变更契约重算（原配置作用域重算已随配置能力移除）（[v2-zone-authority.md](specs/v2-zone-authority.md) §4.7 / §4.5）。
- **配置发布已移除**：配置中心、文件资产、交付变更单与覆盖集已整体从控制面删除；配置 / 文件 / 交付的编辑、灰度与回滚由 JianManager 或其他外部配置系统承担，Beacon 不再提供对应链路。
- **危险凭据审批与一次性领取**：API 密钥创建/轮换先冻结审批申请，worker 在同一领域事务内安装哈希、写执行回执并持久化独立密钥加密的临时明文；仅原申请 human 可对成功请求 CAS 兑换一次，审批表、审计和日志均不保存明文或哈希（[identity-credential-trust-and-topology-dangerous-operations.md](specs/identity-credential-trust-and-topology-dangerous-operations.md) §4.2）。
- **审批中心读模型**：统一审批请求持久化安全 targetRef 与可选 namespaceId；列表只在数据库安全字段上分页筛选。详情由已登记领域 adapter 以 targetRef 读取当前脱敏事实，失败显式标记不可用；前端只消费该 API 的证据和服务端权限字段，不从冻结载荷或领域页面拼接状态。
- 审批详情内的关联信息查询是独立的只读辅助视图。以已验证的资源标识复用对应领域的读取接口，服务器按 `(namespaceId, serverId)` 定位。仅投影必要摘要，不把查询结果写回审批记录、证据、漂移判定或决策权限。
- **在线文件正文与敏感内容读取（ADR-0093）**：指定日志、受限目录浏览、消息 payload 统一按 `content.read + management.read + direct` 执行，machine principal 可经管理面读取；service 在返回正文前写专项审计，detail 仅含目标、哈希、大小/行数等元数据。日志只暴露 agent 脱敏环形缓冲；目录结果读取后清理。旧 approval-request/grant REST 路径保留为直读兼容别名，不再签发或校验审批 grant。敏感路径仍要求原因，但审计不保存原因文本或正文。原配置敏感明文、反向抓取、拓印与变更单 file-diff 等审批链已随配置能力移除。
- **服务器归档生命周期**：`server` 的 `active ↔ archived` 只能由统一审批 worker 持许可执行；执行 adapter 在同一数据库事务写生命周期、强审计和执行回执。归档不改写身份绑定、BC/Zone/Lobby 归属、排空或默认入口事实，运行侧统一按 active 谓词排除归档资产。
- **观测范围**：管理面只读查询在 handler 入口经唯一 `ObservationScopeResolver` 将 `envId`/`namespaceId` 冻结为 namespace 集合；列表、聚合、冷热查询与详情在各自的分页或汇总前消费该集合。该范围不参与任何 mutation 的目标推导。
- **消息追踪链路**：业务插件经 agent-api `send` / `call` → agent 面上行 → 控制面内存中转维护状态机与 hops（请求 goroutine 不碰 DB）→ 目标 agent 长轮询取走、`ack` 回执 → 终态（delivered/failed/expired）时同事务一次性写 `msg_trace`（+ 可选 `msg_payload`）→ 管理台按 messageId 追链路；payload 查看必须权限 + 填原因 + 先审计（[v2-connection-message-storage.md](specs/v2-connection-message-storage.md) §4）。

## 8. 架构块 → 阶段映射（对齐 [ROADMAP.md](ROADMAP.md) §1）

| 架构块 | 阶段 · 版本线 |
|---|---|
| §2.1 monorepo 布局、apps/web 脚手架、UI 博物馆、静态检查三线、Legacy 前端冻结；§3 权威实体落库 + 身份确认 / namespace 隔离 / 区服权威基础闭环 | P1 · 0.21.x |
| §6 全量 mock 管理台（当时的四域 IA + 演示模式，逐页拍板；其中「交付」域已随配置能力移除，现行 IA 为四大域） | P2 · 0.22.x |
| 集群管理页接真深化：`/servers` `/zones` `/namespaces` 接入 P1 v2 API，补齐换区工单、冲突处置、zone-tree 与 env 映射体验 | P3 · 0.23.x |
| 指标采样入库、健康值、调度决策、本机 agent-api（接真 `/dashboard` `/service-analysis`） | P4 · 0.24.x |
| §5 消息单跳中转（[ADR-0063](adr/0063-cross-server-message-control-plane-relay.md) 取代 ADR-0016）、连接明细日表、payload 审计（接真 `/topology` 与可观测页） | P5 · 0.25.x |
| §4 热冷归档双库、冷查询、归档清理（接真系统设置页） | P6 · 0.26.x |
| 配置中心 V2 / 文件资产 V2 / 交付编排 V2（P7–P9）：相关能力与对应 FR 已随配置能力移除，仅保留历史记录 | ~~P7–P9 · 0.27.x–0.29.x~~ 已移除 |
| 通用 RC/GA 发布、同 commit GitHub 产品资产原样晋级、SDK Maven 双坐标发布 | 按目标版本执行 `vX.Y.Z-rc.N → vX.Y.Z` |

发布流程遵循 [ADR-0074](adr/0074-simple-rc-ga-release-flow.md) 与 [ADR-0082](adr/0082-rc-ga-sdk-maven-publication.md)：RC 是不可变 prerelease，固定一个目标 commit 和一次构建出的 GitHub 产品资产；资产或候选内容变化时必须创建新的 RC。GA 只从最终 RC 原样复制 GitHub 产品资产，先逐项核对文件名、大小和 SHA-256，再创建正式 tag；GitHub 产品资产不重新编译、打包或替换。RC/GA 分别发布 `agent-api` 与 `agent-kit` 的 `X.Y.Z-rc.N` / `X.Y.Z` Maven 坐标，GA 的 Maven 制品仅在 GitHub 资产晋级成功后为不同正式坐标重新生成。在线更新只自动消费严格匹配 `vX.Y.Z` 的 GA，RC 和开发产物须显式安装。发布检查统一通过 `make release-test`、`make release-check`、`make release-verify-rc` 与 `make release-verify-ga` 执行。

FR-210 的危险系统操作由统一审批 worker 直接调用领域适配器；升级冻结 GA 资产和 SHA-256，回滚冻结 `.old` manifest，危险设置按元数据和版本 CAS 执行。系统执行记录与审批 receipt 同事务持久化；自替换包只发进程内成功事件，启动对账和异步失败共同写入数据库。

## 9. 关键裁决与不做项

- 不引入 Redis / MQ / DI 框架 / 分布式一致性组件（[ADR-0003](adr/0003-no-redis-in-mvp.md) 精神延续）；编排推进由控制面进程内驱动 + 状态落 MySQL。
- 不建插件制品库，不做自动依赖解析与蓝绿切换（PRD §1.3）。
- 不用命令通道传大文件；不做跨 namespace 的 Agent 操作。
- 控制面不实现游戏玩法（经济 / 匹配 / 传送 / 跨服看人 UI），只做决策、编排与事实存储。
- 技术栈锁定：Go + chi + GORM、React（Vite + TS）内嵌单二进制、agent Kotlin/TabooLib；换栈 / 换框架走新 ADR（[ADR-0002](adr/0002-go-react-embedded-stack.md) 延续）。

MCP 保持在同一 Go + chi 进程：受信反向代理完成 TLS，后端只校验固定转发头与配置后提供 metadata、token 和 Streamable HTTP resource。OAuth client、pending change、短期 token 与审批 receipt 都在权威库；MCP 工具只能调用 application service。`observer` 与 `automation` 共同发现的元数据、拓扑、指标、历史和审计工具只接应用查询服务，并在 MCP 边界投影为脱敏 DTO：不透传 token hash、地址、玩家标识、payload、实时正文、命令结果正文或审计 detail（告警列表同理不透传 `detail`）。受控排障工具例外：`beacon.messages.payload.view`（`high`，automation-only）在观测范围内、必填 `reason` 并写 `message.payload.view` 审计后直读消息正文；通知/日志/错误/任务/运行时/全局调用与审批排障视图同样只读、范围化与脱敏，必填 `reason` 并写 `notification.view` / `diagnostic.view` / `approval.view` 审计，不开放原始日志或 pprof。原 `automation` 的配置删除/批量操作、文件创建/导入/批量操作及覆盖集变更工具（含资产 / 反向抓取 / 拓印相关申请与消费）已随配置能力移除；保留的消息等敏感内容申请/消费工具沿用原申请主体、冻结目标和一次性 grant 校验，但不把正文写入 MCP 响应。告警处置（`beacon.alerts.events.handle` / `.batch-handle`）与管理台同语义，风险等级 `high`（关掉告警会让故障信号从运维视野消失），但作为「管理台可直执」的动作**直接执行并同事务写审计、不创建审批申请**；两者都按调用者观测范围收敛（批量注入筛选条件，单条先读目标再按其 `namespace` 判定，范围外即拒且零写），批量只影响 `status='open'` 的行（幂等），且必填处理说明。`observer` 不可发现这些工具；不存在通用 HTTP/SQL/文件代理或 permit 构造入口。决定工具仅由 FR-223 独立开关按部署允许，开发模式不授予此能力。**工具风险分级**是 MCP 发现的唯一真源（FR-236）：`mcpToolCatalog` 以工具名为键登记风险等级（`low` / `high` / `critical`）、可见 profile 与对应 operation kind，`MCPToolNames` 与运行时注册 helper（`mcpAddTool`）共用同一判定函数，故「清单声明」与「真实注册」不可能漂移；有 operation kind 的工具其 MCP 面等级**不得低于**既有 descriptor（MCP 面只比人类管理台更严，提级不改 descriptor）。**生产模式**（FR-237，`mcp.production-mode` 启动项，默认关闭）开启时隐藏 `critical` 档——即不可逆（墓碑化删除）、影响控制面自身（自更新 / 系统设置）与可提权（凭据签发轮换、机器自批审批）的工具对客户端**完全不可发现**（表现为「不存在」而非「执行被拒」）；隐藏范围由目录驱动，新增工具无需改代码。该开关与 `allow-approval-decide` 正交但优先。

客户端生命周期在管理台 `/mcp-clients` 运维，复用与 MCP 协议端点在**同一套** `/admin/v2/mcp-clients*` 管理服务：创建 / 轮换 / 启用仍是「提审」语义（202 + 审批票据，明文 secret 只在首次响应出现一次，服务端只存哈希与前缀），吊销是直接止损动作；管理台不引入第二套业务端点，其人工审批要求不会因 MCP 开发模式而改变。MCP 入口的部署配置（启用状态、公网基址、可信代理网段、内网直连、生产模式、开发模式与审批决定 / 机器注册开关）是**启动项**，经只读的 `GET /admin/v2/mcp/config` 暴露给管理台供运维判断「外部 Agent 为何连不上」，不提供写入路径、不回显任何凭据；该端点的直连判定必须与 `MCPProxyPolicy` 保持同一口径。

代理引用与普通发现分离。受信的来源 BC 集群只能投影显式批准的下游代理监听端点，不能枚举下层子服或改变大厅候选。两个代理端共用带租期的目录协调器。重启窗口以注册表和健康视图共同判断就绪，回执重试与执行隔离。详见 [ADR-0100](adr/0100-proxy-links-continuity.md)。

Agent 的 SSE 重连退避到期后，定时回调只向平台异步工作线程提交连接任务，不在定时器上阻塞读流。投递和执行时都检查生命周期与连接代号，避免占住 Folia 的心跳调度线程或在停用后重新连入。

**MCP 开发部署策略**（[FR-288](PRD.md)、[mcp-development-mode.md](specs/mcp-development-mode.md)、[ADR-0097](adr/0097-mcp-development-mode-and-approval-bypass.md)）：项目级顶层 `development-mode` 是 YAML 启动项，默认 `false`，由 `BEACON_DEVELOPMENT_MODE` 在存在时覆盖（包括显式 `false`）；非法值或与 `mcp.production-mode` 同时为真时启动失败，MCP 未启用时只读配置中的 `developmentMode` 为 `false`。开发免审只对已认证且具备对应 capability 的 `mcp` Principal、具体 operation descriptor 和资源范围同时匹配的调用生效，不能由参数自报；observer 仍只读，开发模式不授予 `approval.decide`、批准或拒绝能力，FR-223 的独立开关语义保持不变，也不注册通用执行工具。原需审批的调用仍经 `ApprovalService` 规范化、冻结、审计和既有数据库 worker / `ApprovalRegistry` 执行，保留 `approvalRequestId` 与领域回执；开发记录的 `approval_request.mcp_input_sha256` 仅用于在领域状态变化后识别同一主体同一操作的同参幂等重放（启动时新增可空列，普通与历史记录不回填），异参同键拒绝，不以该摘要替代执行阶段的冻结校验，worker 在认领、重启恢复和真正执行前复核主体、模式、功能开关、冻结目标/版本、租约/CAS 与领域不变量。模式关闭时未开始任务终止并留原因，已有领域回执按原回执收敛，不重复执行；普通人工审批、REST、API key、system principal 和既有敏感内容 / 配置禁区不因开发策略改变。

**控制台接入与追踪**（FR-295～298）：MCP 调用方与集群节点身份分开。管理台从工具目录读取两种角色的实际可见数；流水按调用发生时的服务端结果只保存关联单号与执行策略，详情再核对请求者和读取权限，从审批真源投影最终状态、结果引用和脱敏错误。未知不推断，授权引用不进入公共视图。旧流水日表跨日按缺省值兼容，当日旧表写入前补列，归档比较按同一缺省值归一。危险筛选（被拒或关键风险）在各日表分页前应用。免审受理和终态分别由事务审计记录，不能用异步流水代替。环境与命名空间目录支持按主键回查、服务端筛选、稳定分页与信任聚合；管理表单显式绑定写入目标，不自动使用第一条记录。

**领域工具**（[FR-289～294](specs/mcp-management-coverage.md)）：按域显式注册类型化工具。`MCPManagementServices` 由主程序一次性装配既有应用服务；工具目录合并各域声明，发现、执行、部署模式与角色约束共用。既有配置交付门控覆盖配置中心、文件、覆盖集、资产和变更单，独立的同步/拓印及 Agent 本身的运行设置不归该开关。配置中心回收、恢复、彻底清理、版本回退、资产重扫与规则更新、归档重试在 MCP 面分别登记审批适配器，冻结目标并在执行前复核，提交后才触发外部动作；不改变已有管理台是否提审的契约。

### Agent 消息恢复

所有跨服消息通过 Beacon 的 HTTP 接口投递。网络异常时关闭出站通道，取消挂起的请求，使用退避探测恢复。业务监听保留，代理重新读取权威目录。Agent 不会因为消息服务断开而断开已有玩家连接。

[通道配置与演练](wiki/message-recovery.md) · [代理命令](wiki/bc-agent-full-config.md)
