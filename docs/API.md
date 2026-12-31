# Beacon REST 契约 · 第二版（现行）

> 本文是**第二版（现行）契约**（2026-10-01 自原合并文档拆出）。
> 第一版（Legacy，维护态冻结）契约见 [API-v1-legacy](API-v1-legacy.md)。


> 第二版 REST 与 agent-api 契约的入口文档。**端点明细契约（请求 / 响应体、状态机、错误码）的单一真源在各 `docs/specs/v2-*.md` 规格的「§5 API 契约」章节，本文不复制**——本文只承载三样：跨域通用约定（本文为权威真源）、按域端点索引（方法 / 路径 / 一句话用途 + 指回权威规格）、契约治理规则。

## 通用约定（本章为权威真源）

各 v2 规格的端点必须遵守以下约定；规格与本章冲突时以本章裁决为准并回改规格（见文末「契约治理」）。

### base path 分面

| 面 | base path | 说明 |
|---|---|---|
| 管理面 | `/admin/v2/*` | 管理台 / 脚本 / 外部服务；归档域挂 `/admin/v2/archive/*` |
| agent 面 | `/beacon/v2/agent/*` | agent 控制通道（注册 / 上报 / 调度 / 消息 / 运行参数），沿用 Legacy `/beacon/v1/agent` 前缀惯例 |

### 认证

- **管理面**：沿用第一版机制——登录令牌（`Authorization: Bearer`）或 API 密钥（`bk_` 前缀，`full` / `readonly` 两级角色，readonly 拒写）。
- **agent 面**：namespace 级接入 token 头 `X-Beacon-Token`（token↔namespace 一致性校验，规则见 [v2-namespace-isolation](specs/v2-namespace-isolation.md)）+ 绑定身份头 `X-Beacon-Identity`（注册期另带 `X-Beacon-Boot`）；身份确认前 agent 仅可调 register / registration 两端点，其余端点一律 403（细则见 [v2-agent-identity](specs/v2-agent-identity.md) §5.1）。

### 错误体 / 时间 / 状态码惯例

- 统一错误体 `{ "code": "...", "message": "...", "traceId": "..." }`；`message` 为脱敏后的真实原因（打码凭据、保留运维上下文），沿用 [ADR-0057](adr/0057-surface-desensitized-errors.md)。
- 时间一律 UTC（ISO-8601）；毫秒时间戳字段以 `...Ms` 后缀显式标注。
- 惯例状态码：批量异步上报受理 `202`（入队即回，写入队列满 `429` + 退避提示）；状态类长轮询无变化 `304`、队列类长轮询无消息 `204`；非法状态迁移 / 占用冲突 `409`；批量操作逐条结果用 207 风格（HTTP 200/207 + 响应体逐条 ok/code）。

### 分页

- 列表端点统一 query `page` / `pageSize`（+ 可选 `keyword`），响应 `{ "items": [...], "total": N }`。
- 例外：连接 / 消息明细查日期分表，用**游标分页 + 强制时间范围或精确 ID**（查询防护，[v2-connection-message-storage](specs/v2-connection-message-storage.md) §5.2）。
- 冷查询跨域参数 `includeArchived` / `from` / `to` 挂在各查询域自己的端点上，契约见 [v2-hot-cold-archive](specs/v2-hot-cold-archive.md) §4.4。

### 长轮询 / SSE / 命令通道

- **状态长轮询**（agent 面）：`GET /beacon/v2/agent/registration?wait=<sec>`，状态无变化超时 `304`（身份域）。
- **队列长轮询**（agent 面）：`POST /beacon/v2/agent/messages/poll`（`waitSec`），无消息超时 `204`（消息域）。挂起时长参数命名以各域规格为准。
- **SSE**（管理面实时进度）：文件同步等任务事件流（如 `GET /admin/v2/file-sync/tasks/{id}/events`），断线后轮询可恢复。
- **agent 命令下发**沿用既有长轮询命令通道机制（ADR-0006 一脉），v2 各域只登记新命令类型（如 `bc-directory-resync`、日志拉取与目录浏览），不另建通道；命令 payload 与审计 detail 不携带正文内容。

### 命名风格（含裁决记录）

- **路径**：kebab-case 复数资源名（`agent-identities`、`namespaces`、`zones`）；子动作用 `/{id}/<动词>` 路径段（`/approve`、`/rollback`、`/token/rotate`），**不用 `:verb` 冒号风格**。
- **query 参数与 JSON 字段**：一律 camelCase（`namespaceId`、`pageSize`、`includeArchived`）。
- **枚举值 / 错误码等字段值**：snake_case 小写（`pending_approval`、`zone_not_found`、`cross_namespace`），不受 camelCase 约束；审计事件名用点分小写（`identity.approve`、`cross_namespace.*`）。
- **管理面 namespace 过滤参数**：统一 `namespaceId`（值为 namespace 主键）。观测端点可附加 `envId`：服务端将其解析为冻结的 namespace 集合；`envId` 与 `namespaceId` 同传时后者必须属于该 env，非法值为 `400 invalid_observation_scope`，失效或不匹配为 `409 observation_scope_stale`，不会回退全量。
- **观测 SSE 边界**：当前文件同步 SSE 是任务事件流，`/beacon/v1/agent/stream` 是数据面流；它们不属于 env/namespace 观测查询，不接受观测范围参数。新增管理面观测 SSE 时必须冻结 scope fingerprint，并在 env 映射漂移后发送 `observation-scope-stale` 后断开。
- **内容指纹**：v2 统一 `sha256`（全新通道，不沿用 Legacy md5）。

> 裁决记录：以上为各规格收口时的**多数派**用法。起草期少数规格用了 snake_case 参数（zone-authority / namespace-isolation 的 §5 表、hot-cold 的 `include_archived`）、`:verb` 冒号路径（namespace-isolation 的 `token:rotate` / `{id}:revoke`）与 `namespace` 过滤参数（metrics 的 sched-decisions），均已按本裁决回改对应规格；**DB 列名仍为 snake_case，不受本约定约束**。

### agent-api（业务插件本机接口）

业务插件**禁止直连 Beacon HTTP**（直连不作为契约、随时可变），唯一入口是 agent 本机 `BeaconAgentApi` 门面（Kotlin；HTTP / JSON 只存在于适配器，[ADR-0005](adr/0005-agent-transport-codec-abstraction.md) 延续；fail-static 降级语义随门面，绝不阻塞 MC 主线程）：

- 调度 / 健康门面 `BeaconScheduling`（`acquireCandidate` / `candidatesInZone` / `healthOf` / `selfHealth` / `dataSource`）：真源 [v2-metrics-health-scheduling](specs/v2-metrics-health-scheduling.md) §5.3。
- **准入作用域（FR-244）**：`BeaconScheduling` 新增 `acquireCandidate(zone, purpose, scope)` / `candidatesInZone(zone, scope)` 两条 `default` 重载（缺省抛「不支持」，**绝不静默忽略作用域**），作用域类型为 `AdmissionScope`（OR 备选 / 备选内 AND / 逐项精确相等；本仓**不解释**任何 key 的语义，也**不**解释值结构）；结论三态由 `ScheduleResult.state()`（`CHOSEN` / `NO_CANDIDATE` / `UNAVAILABLE`）给出，`admissionExcludedCount()` 回报「因作用域被排除」的台数；候选视图经 `CandidateView.labels()` 带出该节点**自己声明**的标签。既有三个方法与两个构造器签名**一字未动**（接入方是反射调用；本次以 `javap` 人工逐条比对，仓内暂无自动化二进制兼容门禁）。语义细节见 [sched-admission-scope](specs/sched-admission-scope.md)（线上键名与三态），决策见 [ADR-0087](adr/0087-scheduling-admission-scope-over-self-declared-labels.md)（取代 ADR-0086 决策 4 的「不进入调度决策」一条）。
- 消息门面（`send` / `call` / `on` / `isAvailable`）：真源 [v2-connection-message-storage](specs/v2-connection-message-storage.md) §5.1。
- 节点自声明门面 `SelfDeclaration`（`declare`）仅能刷新自身容量与标签。Agent 会在同身份重注册成功后异步补报当前运行期的声明，容量和标签按字段保留。停机和换绑会清空缓存。详见 [节点自声明规格](specs/agent-self-declaration-runtime-refresh.md) §3.3 和 [ADR-0086](adr/0086-agent-self-declaration-narrow-write-surface.md)。
- 后端业务状态由 `BeaconAgent.bindServing` 绑定，参数和字段见[本机业务提供方](specs/serving-maintenance.md#本机业务提供方)。不支持该接口时默认抛出 `UnsupportedOperationException`。
- 声明 / 标签的**读回**：发现门面返回的实例值对象 `ServiceInstance` 暴露 `capacity()` 与 `metadata()`（不可变副本，旧控制面缺键 → 空 map）。标签是**节点声明的只读事实**，门面**不解释任何 key 的语义**；键值上限对齐 FR-227（`key ≤ 32` / `value ≤ 128` / 单节点 `≤ 20`）。

## 端点索引（按域）

> 每域一表，只列方法 / 路径 / 一句话用途；请求响应体、错误码、状态机**以「权威规格」列为准，不在此复制**。阶段与版本线对齐 [ROADMAP](ROADMAP.md) §1 与 [PRD](PRD.md) §4 FR 表。P1 行仅列当前基础闭环已接端点，完整规格剩余端点在 P3 接真深化补齐。

| 域 | 阶段 | 对应 FR | 权威规格 | 端点数 |
|---|---|---|---|---|
| Agent 身份 | P1 · 0.21.x | FR-139/140/141 | [v2-agent-identity.md](specs/v2-agent-identity.md) §5 | 12 |
| namespace 隔离 | P1 · 0.21.x | FR-142 | [v2-namespace-isolation.md](specs/v2-namespace-isolation.md) §5 | 8 |
| 区服权威 | P1 · 0.21.x | FR-142/143 | [v2-zone-authority.md](specs/v2-zone-authority.md) §5 | 25 |
| 指标健康调度 | P4 · 0.24.x | FR-144/146/147/148 | [v2-metrics-health-scheduling.md](specs/v2-metrics-health-scheduling.md) §5 | 14 |
| 连接消息存储 | P5 · 0.25.x | FR-145/149/150 | [v2-connection-message-storage.md](specs/v2-connection-message-storage.md) §5 | 14 |
| 热冷归档 | P6 · 0.26.x | FR-151/152/153 | [v2-hot-cold-archive.md](specs/v2-hot-cold-archive.md) §5 | 6 |
| 审批中心 | P10 RC · v1.1.0 | FR-207/212 | [dangerous-operation-approval-core.md](specs/dangerous-operation-approval-core.md) §7 | 13 |
| 生命周期：归档 / 永久删除 | P10 RC · v1.1.0 | FR-216/217/218 | [namespace-archive-and-restore.md](specs/namespace-archive-and-restore.md) §3.4 等 | 3 |
| 大厅集群 | P10 RC · v1.1.0 | FR-199 | [lobby-cluster-authority.md](specs/lobby-cluster-authority.md) §3.4 | 2 |
| BC 受管目录重同步 | P10 RC · v1.1.0 | FR-201 | [bc-managed-directory-resync.md](specs/bc-managed-directory-resync.md) §3.2 | 2 |
| 业务准入与排空 | 未发布 | FR-309 | [受管发布与安全停服](specs/serving-maintenance.md) | 4 |

当前表内合计 103 个端点（按各域小节登记的端点条数计，含 env / 标签 / 大厅迁移等子表）；原表 157 个中已移除配置中心 17 / 文件资产 14 / 交付编排 27，共 58 个端点（配置文件、文件资产、变更单、覆盖集等相关路由均已删除，不再对外提供）。P1 基础三段（Agent 身份 / namespace 隔离 / 区服权威）共 45 个，第二版全量规划仍以各规格为准。

### 业务准入与排空

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/beacon/v2/agent/serving/report` | 已挂载的后端提交本轮状态并获取当前排空意图 |
| GET | `/admin/v2/serving/status` | 以命名空间与服务器名回读运行代、排空状态和停服条件 |
| POST | `/admin/v2/serving/drain` | 使用管理写密钥登记发布操作并排空当前运行代 |
| POST | `/admin/v2/serving/resume` | 核验当前运行代和原操作所有权后恢复入口 |

使用 V2 身份的后端缺少新鲜人数时会在 `/beacon/v1/agent/report` 中省略 `playerCount`，不提供停服凭据。字段、错误码和恢复流程见[受管发布与安全停服](specs/serving-maintenance.md)。

### Agent 身份（P1 · 0.21.x，真源 [v2-agent-identity.md](specs/v2-agent-identity.md) §5）

agent 面：

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/beacon/v2/agent/register` | 携 identityId 注册 / 重注册，返回绑定状态 |
| GET | `/beacon/v2/agent/registration` | 长轮询当前身份状态（确认 / 拒绝秒级感知） |

管理面：

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/agent-identities` | 身份分页列表（状态 / namespace / 关键字筛选）；每条带 `tokenFingerprint`——由该 namespace 接入 token 摘要派生的 8 位短标识（不可逆、不能认证、不含明文；token 轮换后随之改变，无 token 的旧 namespace 为 `null`） |
| GET | `/admin/v2/agent-identities/{identityId}` | 单条身份详情（附 `conflictPeers` 与换区 `rezonePrefill` 预填目标、`bindingFingerprint`、`tokenFingerprint`） |
| POST | `/admin/v2/agent-identities/{identityId}/approve` | 确认接入（Q3 占用冲突须显式强制解绑；首次确认只创建未分配 server；换区中按预填 / 指定 `target` 落区或 `target:null` 暂不分配） |
| POST | `/admin/v2/agent-identities/{identityId}/reject` | 拒绝接入（原因必填） |
| POST | `/admin/v2/agent-identities/{identityId}/allow-reapply` | 申请恢复被拒身份的重新申请资格；返回 `202 + approvalRequestId` |
| POST | `/admin/v2/agent-identities/{identityId}/disable` | 禁用（摘除调度与指令下发） |
| POST | `/admin/v2/agent-identities/{identityId}/enable` | 恢复禁用身份 |
| POST | `/admin/v2/agent-identities/{identityId}/unbind` | 解绑（换 serverId / namespace 的前置） |
| POST | `/admin/v2/agent-identities/{identityId}/resolve-conflict` | 并发身份冲突处置（FR-177）：body `keepBootId`（保留哪个实例）+ `reason`（必填）；保留方恢复 active、落败方后续持续 409 并指引；非 conflict → 409、`keepBootId` 不在冲突双方 → 400 |
| PUT | `/admin/v2/agent-identities/{identityId}/endpoints/{endpointKey}` | 逐 listener 覆盖地址（FR-204）：body `{overrideAddress,reason}`；`overrideAddress=null` 清除覆盖并恢复探测值；地址须为单个 host:port（port 1..65535，IPv6 用方括号输出），非 active endpoint 只可清除旧覆盖、不得新增 |

> 逐 listener 覆盖契约（探测值 / 覆盖值 / 生效值及来源）真源为 [agent-address-detection-and-proxy-listeners.md](specs/agent-address-detection-and-proxy-listeners.md) §8.2（FR-204）；身份详情 `endpoints[]` additive 返回，旧 `lastAddr` 继续返回兼容地址。

### namespace 隔离（P1 · 0.21.x，真源 [v2-namespace-isolation.md](specs/v2-namespace-isolation.md) §5）

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/namespaces` | 命名空间目录，可按 `id`、`keyword`、`lifecycleStatus`、`envId`、`unassigned=true` 或 `occupiedByOtherThan=<环境 ID>` 筛选；包括所属环境与生效信任入向/出向统计 |
| POST | `/admin/v2/namespaces` | 创建 namespace（返回一次性明文接入 token） |
| DELETE | `/admin/v2/namespaces/{id}` | 旧删除入口已迁移，统一返回 `410 namespace_delete_migrated`，不触发任何硬删、副作用或隐式审批 |
| PATCH | `/admin/v2/namespaces/{id}` | 更新 namespace 展示名与描述（唯一可写字段 `displayName` / `description`；`code` 为稳定标识不可改，改则 `400 IMMUTABLE_IDENTIFIER`）（FR-239） |
| POST | `/admin/v2/namespaces/{id}/token/rotate` | 轮换接入 token（FR-238）：新明文仅本次响应返回一次；旧 token 即刻失效，该域 agent 换用前一律 401 |
| GET | `/admin/v2/namespace-trusts` | 单向信任目录；`namespaceId` 查任一端，`fromNamespaceId`、`toNamespaceId` 限定方向，支持 `status`、`capability` |
| POST | `/admin/v2/namespace-trusts` | 授予单向信任（新增或复活，原因必填） |
| POST | `/admin/v2/namespace-trusts/{id}/revoke` | 收回信任（原因必填，即时生效） |

MCP 的 `beacon.metadata.namespaces.issue-initial-token` 仅提交空空间的首次签发申请。需提供空间编号、稳定代码、原因和幂等键。凭据只在控制面本机交接，返回值不含明文。生产模式禁用。详见[首签规格](specs/namespace-initial-enrollment.md)。

### 区服权威（P1 · 0.21.x，真源 [v2-zone-authority.md](specs/v2-zone-authority.md) §5）

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/admin/v2/bc-clusters` | 新建 BC 集群 |
| PATCH | `/admin/v2/bc-clusters/{id}` | 改 BC 集群展示信息（局部更新 `displayName` / `description`；`code` 不可改） |
| DELETE | `/admin/v2/bc-clusters/{id}` | 删集群（204；含大区或已分配代理 → 409，不产生副作用） |
| POST | `/admin/v2/regions` | 新建大区 |
| PATCH | `/admin/v2/regions/{id}` | 改大区展示信息（局部更新；`code` 不可改） |
| DELETE | `/admin/v2/regions/{id}` | 删大区（204；含小区 → 409） |
| POST | `/admin/v2/zones` | 新建小区 |
| PATCH | `/admin/v2/zones/{id}` | 改小区展示信息（局部更新；`code` 不可改） |
| DELETE | `/admin/v2/zones/{id}` | 删小区（204；挂 server → 409） |

拓扑建树三个创建端点（`/bc-clusters`、`/regions`、`/zones`）的请求体约定，真源 [stable-business-identifiers-and-display-names.md](specs/stable-business-identifiers-and-display-names.md)：

- **父级字段**：统一别名 `parentId` 与各端点原有字段**都接受**（`/bc-clusters` 旧字段 `namespaceId`、`/regions` 旧字段 `bcClusterId`、`/zones` 旧字段 `regionId`）。`parentId` 与 MCP 建树工具（`beacon.topology.bc-clusters.create` / `regions.create` / `zones.create`，入参统一为 `parentId`）同名同义，照 MCP 文档写 HTTP 调用可直接对上；只给其一时取该值，两者都给且不一致 → `400 INVALID_PARAM`（点名冲突的两个字段），两者都缺省 → `400 INVALID_PARAM`（点名应传 `parentId` 及对应旧字段名）。
- **标识与展示名**：`code` 是稳定业务标识（创建后不可改），`displayName` 是可改展示名；`name` 为兼容旧调用方的历史字段，**取值必须与 `code` 完全相同**，展示名请用 `displayName`。只传 `code`（或只传 `name`）时以该值同时初始化 `code` 与 `displayName`；同时给 `name` 与 `code` 且不一致 → `400 AMBIGUOUS_IDENTIFIER`（错误信息直接说明 `name` 须等于 `code`、展示名改用 `displayName`）。

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/topology/current?namespace=` | [当前发布版本、已发布清单和数据库映射一致性](specs/v2-topology-release.md) |
| POST | `/admin/v2/topology/apply` | [管理面 full 密钥按前版序号和摘要发布声明式拓扑](specs/v2-topology-release.md) |
| GET | `/admin/v2/zone-tree?namespaceId=` | 区服结构树只读聚合（BC 集群 → 大区 → 小区，各节点带计数，附未分配计数） |
| GET | `/admin/v2/servers` | server 分页列表（富化视图：含归属名 / 默认入口 / 在线摘要；`assigned=false` 即未分配篮；`zoneAssigned=true` 专筛小区成员）；`lifecycleStatus=active\|archived\|all`，默认 `active` |
| GET | `/admin/v2/servers/{id}/lifecycle-impact?action=archive\|restore` | 读取有界脱敏影响预览；当前状态不满足动作前置条件返回 `409 server_not_active` 或 `server_not_archived`，不产生副作用 |
| PATCH | `/admin/v2/servers/{id}` | 更新 server 展示名（唯一可写字段 `displayName`；serverId 仍由身份确认流程创建并确定） **【FR-205】** |
| POST | `/admin/v2/server-assignments` | 批量分配申请（**经统一审批**：`202` + 票据 `{approvalRequestId,status,operationKey,secretReturned}`）。`target` 为对象即首次分配（仅未分配 server；`kind` 取 `zone` / `bc_cluster`，未分配→Zone 之外的组合仍走对应流程），`target` 显式 `null` 解除分配（原因必填）。**`target.kind=lobby_cluster` 直接受理大厅成员分配**：逐台转发到单服迁移入口（无需改调 `/server-placement-transfers`），响应为 `202` + `{approvalRequestId,status,operationKey,secretReturned,tickets:[{serverId,approvalRequestId,status,operationKey,secretReturned}]}`（`operationKey=topology.lobby_member.move`，`tickets` 按请求顺序逐台给票）；该路径 `isDefaultEntry` 必须为空/`false`（大厅成员不能是默认入口），`serverIds` 为空或含无效 id → `400 INVALID_PARAM` 并带修正指引。已分配服改归属须走换区工单 |
| POST | `/admin/v2/server-rezones` | 批量发起换区工单（已分配、同 namespace 同 kind）：单事务解绑清归属 + 写预填目标 + 身份重入 pending；未分配台 400 `not_assigned`，整批原子回滚 |
| PUT | `/admin/v2/servers/{serverId}/draining` | 设置 `draining=true` 为直接止损：立即写强审计并返回富化视图；设置 `draining=false` 为恢复调度，必须携带原因与 `Idempotency-Key`，返回 `202` 审批票据，批准 worker 执行后才恢复 |
| PUT | `/admin/v2/servers/{id}/default-entry` | 更新默认入口标记（路径为 server 行 id）；未分配小区 → 409 `not_assigned` |

服务器键值标签（FR-227，真源 [server-key-value-tags.md](specs/server-key-value-tags.md) §3）：`key=value` 单 key 单值，与 FR-29 发现过滤**同源**（`tag.<key>=<value>` 直读同一标签表）；低风险直执 + 强审计，不驱动调度 / 分配，不做继承，无自由文本标签。

| 方法 | 路径 | 用途 |
|---|---|---|
| PUT | `/admin/v2/servers/{serverId}/tags` | 按 key 增改标签（重复 key 即覆盖；**未出现的既有 key 保留**，故不能借本端点删标签，删除请用下一条；空 `tags` → 400；key 有格式与数量上限） |
| DELETE | `/admin/v2/servers/{serverId}/tags/{key}` | 删除单个标签（增 / 删 / 覆盖均写 `server.tag_updated` 类审计，含 key 与新旧值） |

大厅归属迁移（FR-199，真源 [lobby-cluster-authority.md](specs/lobby-cluster-authority.md) §3.4.2）：

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/admin/v2/server-placement-transfers` | 申请变更 server 归属（**经统一审批**：`202` + 票据，批准后由 worker 原子落库）：body `{serverId,target:{kind,id}\|null,reason}`，`target.kind` 仅 `lobby_cluster` / `zone`，`target:null` 解除大厅归属转未分配；只受理「未分配→大厅」「Zone→大厅」「大厅→Zone」「大厅→未分配」四种，Zone→Zone 仍走既有换区工单、未分配→Zone 仍走首次分配，集合外 → 409。**这是大厅归属的单服入口**（一次一台、`serverId` 为业务字符串）；批量场景可继续用 `POST /admin/v2/server-assignments` 的 `target.kind=lobby_cluster`，该端点会把数字 `serverIds` 逐台转发到这里，两者语义与审计口径完全一致 |

env 展示维度（FR-178 · P8 · 0.28.x）：纯展示 / 过滤维度，不参与隔离 / 调度；映射整体替换、一个 namespace 至多属一个 env。

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/envs` | 支持 `id`、`keyword`，含成员的稳定编码与展示名、完整映射和 `mappingVersion` |
| POST | `/admin/v2/envs` | 创建 env（name 全局唯一，撞名 409 `ENV_CONFLICT`） |
| PATCH | `/admin/v2/envs/{id}` | 改 env 名 / 描述（局部更新；撞名 409，不存在 404 `ENV_NOT_FOUND`） |
| DELETE | `/admin/v2/envs/{id}` | 删 env（映射级联删除，204；只影响过滤视图、不动权威数据） |
| PUT | `/admin/v2/envs/{id}/namespaces` | 整体替换 env→namespace 映射（幂等；被其他 env 占用的 namespace → 409 `ENV_NAMESPACE_CONFLICT` 指明冲突方；不存在 namespace → 400 `ENV_NAMESPACE_NOT_FOUND`） |

**目录查询与并发编辑（FR-297）**：环境、命名空间和信任列表保留无参旧调用；显式查询支持 `page`、`pageSize`，先按条件过滤再分页，`total` 是匹配总量。用于管理的目录筛选不修改操作者权限。`PUT` 请求携带完整 `namespaceIds`；新客户端同时提交读取到的 `expectedVersion`（即 `mappingVersion`），映射已变化时返回 409，须刷新核对差异后再提交，不能用当前页候选覆盖整份成员。

### 指标健康调度（P4 · 0.24.x，真源 [v2-metrics-health-scheduling.md](specs/v2-metrics-health-scheduling.md) §5）

agent 面：

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/beacon/v2/agent/metrics/report` | 5s 批量上报 5s 桶聚合指标（兼活性信号，顺带回传自身健康）**【已实现·FR-144，`self` 已接真实健康视图·FR-147】** |
| GET | `/beacon/v2/agent/schedule/candidates` | 拉取本 namespace 各 zone 调度候选快照 **【已实现·FR-146 服务端】** |
| POST | `/beacon/v2/agent/schedule/decide` | 请求控制面做一次调度决策（产生 traceId）**【已实现·FR-146 服务端】** |
| POST | `/beacon/v2/agent/schedule/report-local` | 降级期本地决策恢复后补报（幂等）**【已实现·FR-146 服务端】** |

小区调度 `POST /beacon/v2/agent/schedule/decide` 默认使用 `scope=zone`。调用方可发送 `{"zoneId":13}` 或沿用 `{"zone":"game-zone-1"}`。

- `zoneId` 取 Beacon 小区的正整数主键，独立于 `stableId` 和玩家角色数据的分区键。服务端只在请求方所在空间内解析。决策记录的 `zoneName` 保存 `id:13` 这样的原始编号，便于区分使用相同代码的小区。
- `zone` 使用稳定代码。显示名修改只影响健康面板。代码在本空间内重复时，即使有同代码的空小区，服务端也会从候选快照中移除该代码。按有歧义的代码调度或未找到目标时返回 404 `zone_not_found`。
- 同时指定两种目标、编号非正整数，或在 `lobby`、`shared_pool` 作用域指定小区目标，均返回 400。

> **FR-244 准入作用域（已实现）**：`POST /beacon/v2/agent/schedule/decide` 新增可选请求键 `admissionScope`（`[{k:v,...}, ...]`，备选之间 OR / 备选之内 AND / 逐项精确相等，不 trim 不折叠大小写），在生成候选的那一刻按「候选节点自己声明过的标签」收窄候选；响应新增可选键 `admissionExcludedCount`（`omitempty`，只计因作用域被排除的台数），`failReason` 新增 `no_candidate_in_scope`（仅当全部候选都因作用域被排除；「部分作用域 + 部分健康」仍为 `no_candidate`），新增 `503 admission_unavailable`（作用域非空但本进程没有标签读取真源——判不了、可重试，**不忽略作用域、不报成没有候选**），决策明细 `excluded` 新增原因码 `admission_scope_mismatch`（先于健康原因）。`GET /beacon/v2/agent/schedule/candidates` 每台候选新增可选键 `labels`（对象），**缺键 = 真源未装配 / 空对象 = 该节点没声明过标签**：这是版本信号，调用方不得把缺键读成"没有声明"。真源只有一处（FR-243 声明端点写进注册表的那一份），**不新增第二真源**；语义与上限见 [sched-admission-scope](specs/sched-admission-scope.md) §3，决策见 [ADR-0087](adr/0087-scheduling-admission-scope-over-self-declared-labels.md)。

> **FR-281 两个池（已实现）**：入口大厅（`LobbyCluster`）与共享游戏池（`SharedPool`）拆成两个 namespace 唯一的池，成员归属四选一互斥（`zoneId` / `lobbyClusterId` / `sharedPoolId` / 无归属）。`POST /beacon/v2/agent/schedule/decide` 的 `scope` 新增取值 `shared_pool`（与 `lobby` 一样**要求 zone 为空**，否则 400）。`GET /beacon/v2/agent/schedule/candidates` 响应新增 `shared` 段（`{poolId, ready, candidates}`），与既有 `lobby` 段（`{clusterId, ready, candidates}`）结构对齐、成员集合互不重叠；**两段都可缺省**——某段缺失表示本帧来源没有该池模型（"看不到"），不得读成"池里没有机器"。管理面新增 `GET /admin/v2/shared-pools` 与 `GET /admin/v2/shared-pools/{id}`（摘要与成员分页，形状同 `lobby-clusters`）。规格见 [shared-game-pool-scheduling](specs/shared-game-pool-scheduling.md)，决策见 [ADR-0096](adr/0096-split-lobby-cluster-and-shared-game-pool.md)。

> **FR-144 采样入库已实现**：`POST /beacon/v2/agent/metrics/report` 挂 token↔namespace + identity 鉴权中间件（未确认身份 403），接收端只做校验 + 更 60s 内存窗口 + 非阻塞入队即回 `202 {accepted, deduplicated, self}`（请求 goroutine 不碰 DB），后台写入池攒批事务批插当日 `metric_sample_YYYYMMDD` 日表（唯一键 `(server_id,bucket_start_ms)` 幂等去重、跨日自动拆表、队列满回 `429 metrics_ingest_busy`、时钟偏移 >5min 回 `400 clock_skew_too_large`）。`samples[]` 为 agent 端已按 5s 桶聚合的批（含 `bucketStartMs`/`sampleCount`/各 `*Avg`/`*Max`/`*Min` 字段）。
>
> **FR-147 健康值模型已实现**：`self` 回传 `{score, level, schedulable, reasons[]}`（无视图时仍 `null`）；健康计算轮每 5s 锁外读 DB 事实 + 聚合 60s 内存窗口整批替换健康视图，>30s 无批判 `lost`；每 30s 全量视图经异步通道落 `health_snapshot_YYYYMMDD`。**FR-146 调度决策服务端已实现**：`decide` 在健康视图上纯内存 highest_score 决策（同分优先容量占用率低者再随机）、决策行异步落 `sched_decision_YYYYMMDD`（trace_id 唯一键幂等）；`report-local` 按 localTraceId 幂等补报（≤100 条/批）；候选与决策全程请求 goroutine 零 DB。**agent 侧客户端与 `BeaconScheduling` 门面（FR-148）已实现**：agent-api 纯 Java 8 门面 + core `SchedulingView`（连接级失败走本地快照 highest_score 降级、future 不异常完成不阻塞玩家链路）+ `SchedulingRefresher`（10s 拉候选刷缓存 + 原子落盘 `candidates-snapshot.json`、恢复后 report-local 补报）+ `selfHealth` 消费 metrics 响应 self 段；真机 fail-static e2e 见 [OPERATIONS](OPERATIONS.md) §7.6。

管理面：

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/metrics/summary` | 集群聚合概览（分角色 / level 分布 / schedulable 计数）**【已实现·FR-147】** |
| GET | `/admin/v2/metrics/series` | 单服 / 多服指标时序（服务端聚合，serverId 必填、跨日并表）**【已实现·FR-147】**；serverId 列表元素支持复合字面量 `<namespaceId>:<serverId>` 精确选服，裸 serverId 保持跨 namespace 合流旧语义（FR-287） |
| GET | `/admin/v2/health` | 全部服务器当前健康列表（内存实时）**【已实现·FR-147】** |
| GET | `/admin/v2/health/{serverId}` | 单服健康详情（因子分解 + 权重版本）**【已实现·FR-147】**；路径段支持复合字面量 `<namespaceId>:<serverId>`（FR-287） |
| GET | `/admin/v2/health/snapshots` | 健康快照回放（查询侧不隐式建日表）**【已实现·FR-147】**；serverId 支持复合字面量（FR-287，同 metrics/series） |
| GET | `/admin/v2/sched-decisions` | 调度决策记录分页查询（from/to 必填、跨日并表）**【已实现·FR-146】** |
| GET | `/admin/v2/sched-decisions/{traceId}` | 单条决策详情（候选 / 排除原因 / 选择）**【已实现·FR-146】** |
| GET | `/admin/v2/sched-decisions/summary` | 决策概览（成功率 / 失败原因 Top / 降级占比）**【已实现·FR-146】** |
| GET | `/admin/v2/settings/health-weights` | 当前健康权重配置 + 历史 rev **【已实现·FR-147】** |
| PUT | `/admin/v2/settings/health-weights` | 全量替换健康权重（校验 → 镜像 + 新 rev + 审计 → 热更下轮生效）**【已实现·FR-147】** |

> agent-api 本机接口（`BeaconScheduling`）见其 §5.3；排空切换端点已收编至区服权威域（上表 `/servers/{serverId}/draining`），不重复。

### 连接消息存储（P5 · 0.25.x，真源 [v2-connection-message-storage.md](specs/v2-connection-message-storage.md) §5）

agent 面：

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/beacon/v2/agent/connections/batch` | proxy 批量上报连接 open / close；可选 `agentTimeMs` 为本次尝试发送时的 UTC 毫秒，仅用于时间差提示，重试时刷新。缺失时兼容旧代理，不用登录时刻推算钟差。超过热保留期的匹配退出只摘名册，不写旧表、不计入 `accepted`。分片与长连接续报见[连接规格](specs/v2-connection-message-storage.md)（FR-145 / FR-300） |
| GET | `/beacon/v2/agent/player-roster` | 玩家位置名册只读查询（FR-31）：返回 `{namespace, count, players}`，**按鉴权身份只返回本域玩家**（强隔离；空名册为 `{}` 而非 404）；名册权威在控制面、由连接明细驱动 **【已实现·ADR-0063 决策 4】** |
| POST | `/beacon/v2/agent/messages/send` | 发送跨服消息（server / player / **broadcast** 寻址，广播可选 `targetZone` 按本空间唯一的小区代码定向，找不到或有歧义时不投递）；payload 接受 object / array / string / number / boolean / null；Agent 先按 JSON 编码后的 UTF-8 字节数执行 64KB 前置校验，控制面再按中转 / 保存文本执行 64KB 硬校验；`msgType` 非空且 UTF-8 编码 ≤64 字节（冒号合法）。响应 `200 {messageId, status}` 的 `accepted` 仅表示**已受理入队**（送达与否以 `msg_trace` 终态行为准：目标未启用 messaging / 离线 → 限时内落 `expired`）。`messageId` 应为规范 UUIDv7；非 UUIDv7 仍受理（服务端只校验可解析性、不校验版本位，UUIDv4 合法），但终态行改按控制面接收时刻定日表（记 WARN），按 ID 直查走有界回退 **【已实现·FR-149/180】** |
| POST | `/beacon/v2/agent/messages/poll` | 长轮询拉取本服待投消息（无消息 204）；payload 往返保持 JSON 类型，string 保持业务原文且不做二次 JSON 编码，object / array / number / boolean 以 JSON 文本中转，null 表示无 payload **【已实现·FR-149】** |
| POST | `/beacon/v2/agent/messages/ack` | 批量回执投递结果 **【已实现·FR-149/150】** |

管理面：

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/connections` | 连接明细查询（强制精确 ID 或过滤 + 时间范围） **【已实现·FR-145】**；选服精确复合身份用伴随参数 `serverNamespaceId`（仅与 serverId 同现有效，单独出现/非法 400；FR-287） |
| GET | `/admin/v2/connections/{connId}` | 单连接详情 **【已实现·FR-145】** |
| GET | `/admin/v2/connections/stats` | 连接 / 玩家流时间桶聚合 **【已实现·FR-145】** |
| GET | `/admin/v2/messages` | 消息元数据检索（**永不含 payload**；支持 `targetKind` 过滤，广播行输出 fan-out 聚合字段 `fanoutTotal`/`deliveredCount`/`failedCount`/`expiredCount`/`targetZone`）；`messageId` / `correlationId` 直查在首选日表未命中时按最近**真实**日表有界回退（约 8 个真实日表，晚于当前的未来日表不入窗口；覆盖 `message_id` 非规范 UUIDv7 的消息），未投递消息的终态（`expired` / `failed` + `failReason`）据此可查 **【已实现·FR-149/180】**；选服精确复合身份用伴随参数 `serverNamespaceId`（FR-287，同 connections） |
| GET | `/admin/v2/messages/{messageId}` | 消息详情 + hops 链路（payload 仅元信息） **【已实现·FR-149】** |
| POST | `/admin/v2/messages/{messageId}/payload` | 直接读取 payload；需 `management.read` 与原因，service 先记仅含 messageId/哈希/大小的审计再返回正文 **【FR-209/ADR-0093】** |
| GET | `/admin/v2/messages/stats` | 异常链路聚合（拓扑页数据源；`groupBy=edge\|type`，独立 bucket 维度无契约与消费方、暂未提供） **【已实现·FR-149/156】** |
| POST | `/admin/v2/messages/{messageId}/payload/approval-requests` | 兼容旧路径名的 direct payload 读取入口（body `{reason}`），返回正文与哈希/大小，不创建审批 **【FR-209/ADR-0093】** |
| POST | `/admin/v2/sensitive-access-grants/{grantId}/consume` | 兼容旧 grant 路径的 direct payload 读取入口（body `{messageId,reason}`）；`grantId` 不作授权依据，仍需 `management.read` **【FR-209/ADR-0093】** |

> 本节 payload 读取直执与审计细则见 [ADR-0093](adr/0093-direct-sensitive-content-reads.md)；审批申请、执行许可和其他敏感操作仍以 [agent-command-and-sensitive-content-approval.md](specs/agent-command-and-sensitive-content-approval.md) 为准。

### 热冷归档（P6 · 0.26.x，真源 [v2-hot-cold-archive.md](specs/v2-hot-cold-archive.md) §5）

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/archive/overview` | 归档总览（目标库 / 各域水位与保留期） **【已实现·FR-151/153】** |
| POST | `/admin/v2/archive/jobs` | 创建归档任务（dry-run / 执行；有 running 409） **【已实现·FR-153】** |
| GET | `/admin/v2/archive/jobs` | 任务列表（status/mode/trigger 过滤 + 分页） **【已实现·FR-153】** |
| GET | `/admin/v2/archive/jobs/{id}` | 任务详情（逐域 item 进度与校验结果） **【已实现·FR-153】** |
| POST | `/admin/v2/archive/jobs/{id}/retry` | 失败任务断点续跑（仅 failed 否则 409） **【已实现·FR-153】** |
| POST | `/admin/v2/archive/jobs/{id}/cancel` | 取消任务（仅 pending/running 否则 409） **【已实现·FR-153】** |

#### `/admin/v2/archive/overview` 的有界读口径

该端点的每一次 DB 读都有上界，不会因归档库异常而无限期阻塞：

| 读 | 预算 | 依据 |
|---|---|---|
| 归档库可达性探测（Ping） | 5s，**调用侧** | `ArchiveService.reachable` → `ping` 的 `archivePingBudget`。之所以在 store 预算之外再加一层：`store.NewBoundedPinger` 在连接池包装层未启用时会回退原生池（无兜底期限），调用侧统一给一层后，「探测永不挂起」与注入了哪种池无关 |
| 热库统计（`hotRows` / `expiredRows`） | 5s，**store 层**单条语句预算 | `config.DefaultDatabaseCallTimeoutMs`（默认 5000ms），可由 `database.call-timeout-ms` 调整、显式传负值关闭 |
| 归档库统计（`archiveRows`） | 同上（与热库同口径） | 归档连接同样在 `store.OpenArchive` 里收紧到运行期预算；**注意**此预算同时约束单条语句执行，故归档库上的大表 `COUNT(*)` 也受它限制 |

降级行为——**归档库不可达**与**单域统计失败**这两种情形下端点仍返回 200，不整页失败：

- 归档库不可达 → `target.reachable=false` 且**跳过**归档侧计数（`archiveRows=0`），热库水位照常返回；
- 单个域统计失败（含触达预算上限）→ 该域 `*Rows=0` 并记 WARN，其余域不受影响。

热库侧的读取失败（如 `RecentJobs` 查任务表出错）仍按统一错误体返回，不在此降级范围内。

> 保留期等设置走运维设置域端点（`archive.*` 键已入 `/admin/v1/settings` 白名单，≥7 天守卫，**【已实现·FR-151】**）；冷查询参数 `includeArchived=true`（强制时间范围 ≤ `archive.cold-query-max-days` 默认 31、归档不可达 503、应用层归并去重保热侧；**归档侧读取按次绑定 30 分钟期限**——归档连接带秒级运行期预算，冷查询是无 LIMIT 的全区间读、必须豁免，否则「可能较慢」的承诺会被秒级掐断）已挂各查询域端点 `/audits`、`/admin/v2/{metrics/series,sched-decisions,health/snapshots,connections,messages}`（§4.4 跨域契约，**【已实现·FR-152】**），均不在 `/archive/*` 下。归档到同实例独立 database `beacon_archive`（或独立 DSN）走双连接应用层搬运 + sha256 校验门（[ADR-0066](adr/0066-hot-cold-archive-dual-connection.md)）。前端页面接真（归档清理块 / 冷查询「包含归档」勾选 / 设置页归档策略）随后续版本。

### 已移除域：配置中心 / 文件资产 / 交付编排（含覆盖集）

配置中心 V1 与 V2（配置文件、作用域覆盖链、版本与回收站、有效配置预览、敏感配置明文）、文件树与文件资产（清单上报、检索、比对、预览与差异、敏感规则、`asset-rescan` / `asset-read`）、交付变更单与编排（变更单、批次灰度、观察窗、回滚记录、已交付版本、`/beacon/v2/agent/delivery/*`、`/beacon/v2/stream/delivery/*`）以及覆盖集，已随配置能力移除**整体从控制面删除**。

- 以上路由全部不再注册，请求返回 404（不是开关关闭态的只读保留，而是没有该能力，也没有重新开启的开关）。
- 对应的 agent 命令类型（`asset-rescan` / `asset-read` / `delivery_push` / `delivery_activate` 等）与 MCP 工具（`beacon.config.*` / `beacon.files.*` / `beacon.assets.*` / `beacon.delivery.*` / `beacon.override-sets.*`）同步移除。
- 连带的反向抓取、拓印、可逆操作与 git 导出配置镜像也已移除。
- 数据库旧表不自动 DROP；配置 / 文件 / 交付由 JianManager 或其他外部配置系统承担，历史接口契约见各历史规格（仅作追溯）。

### 审批中心（P10 RC · v1.1.0，真源 [dangerous-operation-approval-core.md](specs/dangerous-operation-approval-core.md) §7 + [approval-center.md](specs/approval-center.md) §3.1）

危险操作的申请、决定与追溯统一走本域，`/approvals` 页面只消费这些端点、不保存第二份状态真源。两组路径由同一组处理器实现同一契约（`/approvals*` 用 `{id}`、`/approval-requests*` 用 `{requestId}`，指同一个路径参数）：

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/approval-requests` | 申请服务端筛选 / 排序 / 分页（状态 / operation / 风险 / namespace / 主体 / 时间；`namespaceId=global` 只查无 namespace 操作，machine 只看自己的申请）；`status=pending&pageSize=1` 的 total 供导航徽标 |
| GET | `/admin/v2/approval-requests/{requestId}` | 申请详情：脱敏快照、adapter 只读实时证据与 snapshot/current diff、决定与执行状态、`resultRef`、timeline 与领域链接、**集中脱敏后的冻结载荷对象 `frozenPayload`**（机器参数原样透出，敏感键替换为 sha256 前 12 位摘要标记，超长/超深/超 2KB 按形状清洗；列表接口不输出该字段）；`canApprove` / `canReject` / `canWithdraw` 只由服务端按当前主体计算 |
| POST | `/admin/v2/approval-requests` | 提交申请：body `{operationKey,parameters,reason}` + `Idempotency-Key`；仅已登记 adapter 可规范化并冻结，未知 operation fail-closed，成功 `202` + Location |
| POST | `/admin/v2/approval-requests/{requestId}/approve` | human 批准并自动执行（`{reason?}`；CAS pending→executing 返回 `202`），领域动作由持久 worker 携执行许可完成，页面不再调领域 execute/start |
| POST | `/admin/v2/approval-requests/{requestId}/reject` | human 拒绝（`reason` 必填；pending→rejected） |
| POST | `/admin/v2/approval-requests/{requestId}/withdraw` | 仅申请人撤回自己的 pending 申请（`{reason?}`；pending→withdrawn） |
| POST | `/admin/v2/approval-requests/{requestId}/credential-secret/redeem` | 仅原申请 human 一次性领取凭据明文（仅 succeeded 的凭据变更；其他情形 `410 credential_secret_lost`） |
| GET | `/admin/v2/approvals` | 申请筛选 / 分页（等价路径族，契约同上表第一行） |
| GET | `/admin/v2/approvals/{id}` | 申请详情（同上表第二行） |
| POST | `/admin/v2/approvals/{id}/approve` | 批准并执行（同上表第四行） |
| POST | `/admin/v2/approvals/{id}/reject` | 拒绝（同上表第五行） |
| POST | `/admin/v2/approvals/{id}/withdraw` | 撤回（同上表第六行） |
| POST | `/admin/v2/approvals/{id}/credential-secret/redeem` | 一次性领取凭据明文（同上表第七行） |

> 各领域入口不再自行执行高危动作：旧危险写路由作为兼容申请入口返回 `202`，旧 GET 不隐式建申请、返回 `409 operation_requires_approval` 并指向 `requestEndpoint`；machine principal 无 approve / reject 能力（服务层拒绝，页面隐藏按钮仅为体验）。

### 生命周期：归档 / 永久删除（P10 RC · v1.1.0，真源 [namespace-archive-and-restore.md](specs/namespace-archive-and-restore.md) §3.4、[namespace-permanent-deletion-and-tombstone.md](specs/namespace-permanent-deletion-and-tombstone.md) §3.4、[server-permanent-deletion-and-tombstone.md](specs/server-permanent-deletion-and-tombstone.md) §3.4）

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/namespaces/{id}/lifecycle-impact?action=archive\|restore` | namespace 归档 / 恢复的有界脱敏影响预览（子树有效停用范围），不产生副作用 |
| GET | `/admin/v2/namespaces/{id}/permanent-deletion-impact` | namespace 永久删除影响预览：分类计数 + 分页样本 + 冻结所需版本，不产生副作用 |
| GET | `/admin/v2/servers/{id}/permanent-deletion-impact` | server 永久删除影响预览：读取当前脱敏影响快照，不产生副作用 |

> 生命周期动作**没有直接执行端点**：归档 / 恢复与永久删除均经统一审批申请（`namespace.archive` / `namespace.restore` / `namespace.permanent_delete` / `server.permanent_delete`，内核见 [dangerous-operation-approval-core.md](specs/dangerous-operation-approval-core.md) §7；批准后由领域 adapter 携执行许可在单事务内落墓碑或恢复），旧 `DELETE /admin/v2/namespaces/{id}` 统一返回 `410 namespace_delete_migrated`。server 归档 / 恢复的 impact 端点（[server-archive-and-restore.md](specs/server-archive-and-restore.md) §3.4，FR-215）现挂「区服权威」域 `/admin/v2/servers/{id}/lifecycle-impact`，本表不重复。

### 大厅集群（P10 RC · v1.1.0，真源 [lobby-cluster-authority.md](specs/lobby-cluster-authority.md) §3.4）

每个 namespace 唯一一个独立 LobbyCluster，成员仅限同 namespace Bukkit 且与大区 / 小区归属互斥；`ready=true` 当且仅当当前至少一个成员 `schedulable=true`（运行态派生展示，不落表）。

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/admin/v2/lobby-clusters` | 集群列表（`namespaceId` / `ready` 筛选 + 分页；每项含 namespace 名、成员数、可调度计数、`ready` 与 `updatedAt`） |
| GET | `/admin/v2/lobby-clusters/{id}` | 集群摘要 + 成员分页（成员含 serverId、地址、在线 / 健康 / 容量 / 调度状态与原因；服务端分页，禁止为 1000+ server 一次加载全量） |

> 成员归属变更不在此域：未分配→大厅、Zone→大厅、大厅→Zone、大厅→未分配走「区服权威」域的 `POST /admin/v2/server-placement-transfers`（本规格 §3.4.2），Zone→Zone 仍走既有换区工单。

### BC 受管目录重同步（P10 RC · v1.1.0，真源 [bc-managed-directory-resync.md](specs/bc-managed-directory-resync.md) §3.2）

两个端点都是写操作（`readonly` 403）；控制面只负责下发与记录，不在命令载荷内复制目录（载荷固定空对象，BC 执行时从受管目录权威端点取最新快照，避免排队期间拓扑变化被旧载荷覆盖）。

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/admin/v2/namespaces/{id}/bc-directory-resyncs` | namespace 级重同步：对触发时刻注册表快照内的全部 BC 逐个求值（离线 / 角色异常 / 已有活跃同类命令只回拒绝项，不做整批回滚）；至少一台受理 `202 {namespaceId,requested,accepted,rejected,results}`，全部被拒 `409 NO_ELIGIBLE_BC`，无 BC 目标 `409 NO_BC_TARGETS`；不分页 |
| POST | `/admin/v2/servers/{id}/bc-directory-resyncs` | 单 BC 定点重试（路径 `id` 为 server 数字主键）；`202 {serverId,accepted,commandId,status}`（被拒时含 `code` / `message`） |

> 命令历史与后续状态查询复用 Legacy `GET /admin/v1/commands?namespace=&serverId=&type=bc-directory-resync&status=`（[API-v1-legacy](API-v1-legacy.md)），响应投影不含 `payload`。

### 配置下发数据导出与只读网关（已移除）

原 `POST /admin/v1/export/config-delivery` 导出端点与 `features.config-delivery.read-only-gateway` 只读网关已随配置能力移除整体删除；`features.config-delivery.*` 开关本身也已不存在。历史数据如需迁移或归档，由部署方按自身运维流程处理，数据库旧表不自动 DROP。详见[退役记录](specs/config-delivery-feature-gate/spec.md)。

## 契约治理

- **P0 冻结**：本章通用约定 + 各 v2 规格 §5 端点表构成第二版契约草案基线，随 P0 出口冻结（[ROADMAP](ROADMAP.md) §3 / §5）。
- **P2 mock 只依赖本草案**：全量 mock 管理台（FR-172）的页面数据形状只依赖本草案（含各规格 §5 的请求 / 响应形状），不接真后端。
- **此后契约变更按 ADR 管理**：改语义、删字段、改路径、改错误码等破坏性变更，**必须**先写新 ADR 决策，并**同步已拍板的 mock 页面**；纯新增端点 / 新增可选字段类小改可不立 ADR，但仍须同一变更内更新对应规格 §5 与本章索引（doc-sync）。**禁止后端实现随手改契约**（ROADMAP §5 尾部约定）。
- **漂移处置**：端点索引与规格 §5 不一致时，以规格为准并回补本章索引；通用约定与规格冲突时，以本章裁决为准并回改规格。

## MCP OAuth 公网入口

MCP resource 固定为 `/admin/v2/mcp`，token 固定为 `POST /admin/v2/oauth/token`；仅接受 Client Credentials 表单请求和 metadata 发布的精确 audience。客户端创建、轮换、启用分别通过 `/admin/v2/mcp-clients` 的审批申请端点完成，吊销是直接止损动作。MCP bearer 不可调用普通管理 REST。

token 端点按 RFC 6749 §5.2 回写错误码，且与 `mcp.token.denied` 审计记录的原因一致——三类失败各自成码，不合并成 `invalid_client`：缺 `client_id`/`client_secret`/`audience` 回 `400 invalid_request`（缺必填参数）；`scope` 超出该客户端 profile 允许范围回 `400 invalid_scope`；凭证错误、客户端不存在或已吊销统一回 `401 invalid_client`，且不区分内部原因以防枚举探测。

### MCP bearer 的两类形态：access token 与客户端凭据直连

> 本节的 `GET` / `POST /admin/v2/mcp` 与 `POST /admin/v2/oauth/token` 属 **MCP 协议端点**，**不纳入上面的「端点索引（按域）」**（该索引只登记管理面业务端点）；本节即它们的登记处。

`/admin/v2/mcp` 的 `Authorization: Bearer` 接受两类凭据，按前缀区分：

| 凭据 | 前缀 | 来源 |
|---|---|---|
| access token | `mct_` | `POST /admin/v2/oauth/token` 以 Client Credentials 换取，短期且 audience-bound |
| 客户端 secret（**客户端凭据直连**） | `mcs_` | 客户端创建 / 轮换响应中**仅出现一次**的 `clientSecret`，直接当 bearer 使用 |

**客户端凭据直连**面向长驻客户端（常驻 Agent 运行时、MCP 客户端进程）：它不必再自行实现 15 分钟 access token 的续期循环，因而也不再需要外部桥接进程代持与刷新凭据——把 `clientSecret` 原样放进 `Authorization: Bearer` 即可，凭据可反复使用。

与 token 路径的差异：

- **无 15 分钟窗口**：直连凭据不消费 token 表、也不签发 token，每次请求按 `secret_hash` 现查现比；access token 的 15 分钟有效期语义不变。
- **仍不签发 refresh token**：规范约束不变，两类形态都不引入 refresh token。
- **吊销 / 轮换即时生效**：吊销（client 转 `revoked`）在下一次请求即被拒；轮换改写 `secret_hash` 并递增 `secret_version` 后，旧 secret 立即不可用、只有新 secret 生效，无需任何额外的失效或缓存清理逻辑。
- **不参与 audience 校验**：直连凭据只证明客户端身份，端点固定为 `/admin/v2/mcp`；audience 精确比对只存在于 token 路径。
- **校验失败口径一致**：前缀不合规、secret 不匹配、客户端已吊销一律回 `401` 且不区分内部原因（防枚举探测）。
- **生产必须 HTTPS**：直连模式下 secret 本身即长期凭据（不再有 15 分钟自然过期），泄露即可长期使用，故**生产环境必须经 HTTPS 反向代理**；`mcp.allow-insecure-internal: true` 的明文直连仅限内网 / 回环部署（见 [OPERATIONS](OPERATIONS.md) §9）。

当前 `automation` profile 还可发现显式审批工具（如消息正文读取申请等）。原配置删除 / 批量删除与启停、文件创建 / 导入 / 发布 / 回滚 / 删除 / 批量操作、覆盖集发布 / 回滚 / 删除、资产预览，以及反向抓取与拓印相关 MCP 工具已随配置能力移除整体删除。常规模式下，需审批的工具只创建审批申请并返回 `{approvalRequestId,status}`；不会直接执行领域操作、构造 permit 或代理文件路径。保留的敏感正文消费工具仍核验原申请主体、冻结目标和一次性 grant，但响应固定只返回消费状态，绝不回吐敏感正文。`observer` 不可发现这些工具。

**管理领域工具（FR-289～294）**：在完整装配下，`tools/list` 按角色、功能开关和生产策略给出实际可见工具与类型化参数，获取完整清单必须读取所有游标页；不以首 100 条作为全集。按[覆盖清单](specs/mcp-management-coverage.md)核对管理方法、工具及明确受限原因。`beacon.invocations.own.*` 和 `beacon.approvals.own.*` 默认只查询当前客户端本人的记录；排障专用的全局只读工具 `beacon.invocations.list/get`、`beacon.approvals.list/get` 仅对 `automation` 开放，必须填写 `reason` 并写审计，只返回脱敏投影，不代替管理台完整记录。`beacon.metadata.envs.*` 只管理展示分组，`beacon.trust.namespace.*` 才处理跨空间授权。目标按稳定主键、编码及服务器复合身份定位，不能使用显示名，也不会使用管理台页眉的隐式状态。

`beacon.agent.settings.get` 给出目标确认串和配置来源；普通整批写用 `beacon.agent.settings.update`，涉及危险键时整批走 `beacon.agent.settings.update-dangerous`，不能下发接入地址、身份或凭据。`beacon.transfer.*` 只保留受控的文件同步任务（反向抓取与拓印工具已随配置能力移除）；查询不透传文件内容、日志、消息正文或一次性授权。原 `beacon.config.files.*`、`beacon.config.versions.*` 等配置与文件资产工具已整体删除。回收、恢复、彻底清理在 MCP 中使用独立的审批操作，常规模式先冻结目标；开发模式仍复核同一批事实。

**自有审批视图两档投影（FR-249）**：`beacon.approvals.own.list` / `own.get` 投影审批申请（`own.withdraw` 与 `approve` / `reject` 沿用列表档）。**列表档**为轻量：`{approvalRequestId, status, operation, resultRef, createdAt, expiresAt, failureSummary, finishedAt}`，其中失败摘要按 **200 字符**截断（列表一次可能回多行）。**详情档**（`own.get`）在列表档之上补完整失败摘要、`rejectReason`、`decisionReason`、`approvedBy`、`decidedAt`、`approvedAt`、`executedAt`、`finishedAt`——各时间字段**有值即返**（无值回空串），不组装数组，由客户端按字段名自行解读时序。失败摘要取自 `FailureSummary`（缺失时退回 `FailureReason`），已按 [ADR-0057](adr/0057-surface-desensitized-errors.md) 脱敏，原样透出。两档都**不投影**审批申请的 `impactSummary` / `safeSummary` 文本列，避免与领域票据同名两型。机器主体仍只可见自己创建的申请（服务端强制注入 `RequesterType` / `RequesterID`）。

**拓扑建树工具（FR-221）**：`automation` 另可发现九个低风险结构写工具——`beacon.topology.bc-clusters.create/update/delete`、`beacon.topology.regions.create/update/delete`、`beacon.topology.zones.create/update/delete`，语义与既有 `/admin/v2` HTTP 端点逐一对齐。与分配/换区等高风险动作**刻意不同**：建树按 FR-220 的「低风险按能力直执」原则**直接执行并写审计**，不产生审批票据。删除非空节点（大区下含小区、小区下含服务器、集群下含大区或已分配代理）按既有约束拒绝。`regions.create` 须 `parentId` = 所属 BC 集群 id，`zones.create` 须 `parentId` = 所属大区 id。`observer` 不可发现写工具。

**审批决定工具（FR-223，归真项）**：`beacon.approvals.approve` / `beacon.approvals.reject`（拒绝须给理由）**仅当 `mcp.allow-approval-decide=true` 时**对 `automation` profile 暴露，默认关闭——关闭时审批决定权归人类，保持原分权设计；内网单操作者部署可显式开启以打通自动化闭环。批准与拒绝均写强审计，批准后由 approval worker 执行领域动作。`observer` 任何情况下不可发现审批决定工具。该开关只影响这两个工具，不影响 FR-221 建树工具等其他能力。

**开发模式（FR-288）**：顶层 `development-mode=true`（及 `GET /admin/v1/system/status` 的 `developmentMode=true`）时，已授权的 MCP 新调用不需人工批准；`GET /admin/v2/mcp/config` 的 `developmentMode` 表示 MCP 实际生效条件（全局开发模式、MCP 启用且未开生产模式），未启用 MCP 时为 `false`。原直执工具不变；原申请工具复用相同输入和返回字段，新受理的记录为 `status=executing`，不产生人工待办。请以 `approvalRequestId` 调用 `beacon.approvals.own.get` 查询终态与 `resultRef` 或 `failureSummary`，不要追加 `approve`，也不要把工具调用成功当作业务已经执行成功。开发免审记录在首次受理和自查时附带 `executionPolicy=mcp.development-mode`，不填造人工批准人或批准时间。仅当原调用方持有有效的开发模式敏感授权时，`own.get` 才额外返回 `sensitiveAccessGrant.grantId` 用于原有消费流程，不返回正文。相同幂等键与相同输入重放不改变记录状态；同键异参拒绝。该策略不处理存量待审单，不影响管理台、API 密钥或观察者权限，详见[开发免审规格](specs/mcp-development-mode.md)。

**生产模式（FR-237）**：`mcp.production-mode=true` 时，`automation` 面隐藏 `critical` 风险等级的工具——`beacon.approvals.approve` / `.reject`、`beacon.credentials.api-key.create` / `.rotate`、`beacon.lifecycle.namespace.permanent-delete`、`beacon.lifecycle.server.permanent-delete`、`beacon.system.update.apply` / `.rollback`、`beacon.system.settings.update-dangerous`（原 `beacon.delivery.order.rollback` 已随配置能力移除）。被收敛工具对客户端表现为**「工具不存在」**（`tools/call` 返回 `unknown tool`，错误码 `-32602`）而非执行被拒；`low` / `high` 档不受影响，`observer` 集合不变。该开关与 `mcp.allow-approval-decide` 正交但**优先**——生产模式下即使开启审批决定开关，`approve` / `reject` 仍不可发现。工具风险分级与隐藏范围由 `mcpToolCatalog` 单一真源驱动（新增工具无需改代码即自动纳入），详见 [mcp-tool-risk-grading](specs/mcp-tool-risk-grading.md) 与 [mcp-production-mode-gate](specs/mcp-production-mode-gate.md)。

`observer` 与 `automation` 均可发现 `beacon.metadata.namespaces.list`、`beacon.topology.snapshot.get`、`beacon.metrics.health.list`、`beacon.metrics.summary.get`、`beacon.metrics.series.query`、`beacon.history.messages.list`、`beacon.history.connections.stats`、`beacon.history.commands.list`、`beacon.history.scheduling-decisions.list`、`beacon.alerts.events.list` 与 `beacon.audit.events.list`。列表均分页或受时间窗约束；消息不返回 payload、玩家标识或 hop 原文，连接仅返回受控元数据或聚合，命令不返回结果正文，告警不返回 detail，审计不返回 detail 与客户端地址。

**通知与诊断排障工具（automation-only，只读 + 必填理由 + 审计）**：`automation` 另可发现 11 个受控查看工具。`beacon.notifications.list` / `beacon.notifications.unread-count` 按观测范围（`envId` / `namespaceId` 可选）及 `type` / `level` / `status` 过滤，返回脱敏通知摘要与未读数，不提供已读状态写入；`beacon.system.logs.recent`、`beacon.system.errors.recent`、`beacon.system.tasks.failures`、`beacon.system.runtime.diagnostic` 仅返回最近 WARN/ERROR 日志摘要（脱敏截断）、失败审计 / 失败 MCP 调用 / 严重通知汇总、归档失败摘要、控制面运行状态与观测快照，不开放原始日志文件或 pprof；`beacon.invocations.list/get` 与 `beacon.approvals.list/get` 提供全局脱敏排障视图；`beacon.messages.payload.view`（`high`）仅在观测范围内受控直读消息正文。全部工具必须填写 `reason`（去空白非空、最多 256 字符；消息正文服务沿用既有 255 字符上限）；成功查看后写审计：通知查询记 `notification.view`，系统诊断与调用流水记 `diagnostic.view`，全局审批记 `approval.view`，消息正文由消息服务记 `message.payload.view`（该既有审计不落正文与原因文本，查看失败不写成功审计）。`observer` 不可发现这些工具。凭据明文、MCP 客户端凭据创建 / 轮换 / 吊销、命名空间 token 签发、一次性 secret 兑换，以及配置下发 / 交付（config delivery）域均不提供新的 MCP 工具。

**近期与历史（FR-301）**：`beacon.system.logs.recent`、`beacon.system.errors.recent` 和 `beacon.system.tasks.failures` 接受 `lookbackMinutes`（缺省 60，1～10080，0 查保留历史），响应 `window` 标明查询窗口。`window.fromMs` / `toMs` 是 UTC 毫秒闭区间，0 分钟时下界为 `null`。先按时间筛选，再统计和限条。日志 `total`（错误摘要中的 `logTotal`）仅指当前进程有限缓冲内的匹配数。`failedMCPInvocations` 保留混合列表，`mcpInvocations.fail` 和 `mcpInvocations.rejected` 单独限条。任务按归档结束时间筛选，旧记录回退到创建或更新时间；每项 `failureTime`、`timeSource` 指明取值和来源。`beacon.system.runtime.diagnostic` 和 `beacon.system.observability.get` 的 `dbPool` 增加 `sampledAt`、`waitScope=process_lifetime`、`avgWaitMs`，均值基于累计等待统计，不代表当前积压量。

**MCP 侧审计来源口径**：机器主体经 MCP 调用高危工具时，审计的来源地址列固定记 **`mcp`**（冻结 payload 同样使用该值）。MCP 工具拿不到调用方的网络地址，该列在 MCP 面表达的是**来源类别**（机器主体经 MCP 直执），而非 IP；人类管理台操作仍记真实来源地址，两者因此可在审计里区分。

**告警处置工具（直接执行 + 同事务写审计）**：`automation` 另可发现 `beacon.alerts.events.handle`（单条处理）与 `beacon.alerts.events.batch-handle`（按筛选批量处理），二者风险等级均为 `high`，语义与 HTTP 面 `POST /admin/v1/alert-events/{id}/handle` / `POST /admin/v1/alert-events/handle` 一致，**直接执行并写审计、不产生审批票据**（`mcpToolCatalog` 的 `OperationKind` 留空）。约束：目标状态仅 `acknowledged` / `resolved`（其余含空值拒绝）；处理说明 `note` 必填、去空白后为空即拒绝；**单条与批量都受调用者观测范围约束**——批量把范围解析成筛选条件后注入（不越界改行），单条没有筛选条件可注入，故先按 `id` 读出目标再按其 `namespace` 判定，范围外即拒且零写；单条的范围外目标与不存在的目标返回**同一条**拒绝文案（`告警不存在或不在观察范围内`，不泄露目标是否存在）；范围参数缺省即全局范围、范围解析失败即拒（`观察范围无效`）；批量只影响 `status='open'` 的行（与审计同事务，故重复调用幂等，第二次 `affected=0`）；单条返回 `{id,status,handledBy,handledAt}`，批量返回 `{affected}`。`observer` 不可发现这两个工具（只能读 `beacon.alerts.events.list`）。

公网入口只有在 `mcp.enabled=true`、`mcp.public-base-url` 为无路径 HTTPS 基址且 `mcp.trusted-proxy-cidrs` 已配置时才挂载；请求必须来自受信代理，并携带与基址一致的 `X-Forwarded-Proto: https`、`X-Forwarded-Host` 和 Host。详见 [built-in-admin-v2-mcp-and-oauth.md](specs/built-in-admin-v2-mcp-and-oauth.md)。

### 下游代理与重启连续性（FR-304 / FR-305）

- `beacon.trust.namespace.grant` 增加单向 `proxy_link` 能力，与消息、调度和运维能力独立。随后用 `beacon.topology.proxy-links.set` 提审。参数为 `change`、`reason`、`idempotencyKey`。其中 `change` 包含 `sourceClusterId`、`targetServerId`（目标代理数据库行 ID，不是展示名）、`endpointKey`、`alias`、`enabled`、`expectedRevision`。首次版本为 0，后续必须带当前版本。关闭时保留原目标和端点键。
- `GET /admin/v2/bc-clusters/{id}/proxy-links` 与 `beacon.topology.proxy-links.list`（`sourceClusterId`）返回 `items`。各行列出版本、配置和 `synced` 来源入口列表。状态包括 configured、warming、synced、unavailable、revoked。来源代理实际核对后在下一轮上报，未收齐不能判定已同步。
- `POST /beacon/v2/agent/proxy-links/snapshot` 走现有 Agent 身份校验，来源从绑定推导。请求 `{"version":1,"applied":{"别名":"已实际应用的地址"}}`，响应 `{version,leaseMs,links:[{alias,address}],warming:[别名]}`，租期最长 30 秒。预热条目不延长旧授权，空数组表示撤回。无权限或旧端不支持时不安装。普通发现、调度和大厅不展开该目录。
- 冷启动时 `GET /beacon/v1/agent/discovery` 与 `GET /beacon/v2/agent/schedule/candidates` 对未就绪空间返回 503 `registry_warming` 和 `Retry-After`。预热上限为心跳 TTL，之后以正常的成功响应（包括空集合）为准。
- 目录重同步命令领取响应增加可选 `deadlineMs`。原 `POST /beacon/v1/agent/commands/result` 对同领取身份、同命令和相同规范化终态的回执重复返回 200，不重新执行。冲突、错误身份和超时的未完成命令拒绝。网络失败、408、429 和临时 5xx 最多追加 6 次尝试，队列上限 128 项，保留最多 30 秒且不晚于业务截止。
- `Messaging.sendIdempotent(targetServerId,type,payload,ttlMillis)` 是可选的幂等单向发送，使用 `POST /beacon/v2/agent/messages/send-idempotent`，沿用原始信封并增加 `expiresAtMs`，只接受固定服务器目标、1 至 30000 毫秒有效期。轮询结果携带原截止时刻。接收端与中转端各保留最多 4096 条内存记录，不跨进程保证去重。仅在双方都升级并且业务可幂等时使用；旧控制面拒绝时不降级成普通发送。普通发送、RPC 和广播语义不变。

### MCP 客户端管理端点

管理面（`/admin/v2` 组内，走登录令牌 / API 密钥鉴权）提供 MCP OAuth 客户端生命周期：

| 方法 | 路径 | 语义 |
|---|---|---|
| GET | `/admin/v2/mcp-clients` | 无参兼容原全量列表；`keyword` 按名称、ID 或凭据前缀查找，`profile`、`status` 精确筛选，`page`、`pageSize` 分页，返回 `{items, total}`；返回 `clientId`、`displayName`、`secretPrefix`、`profile`、`status`、`secretVersion` 与 `createdBy` / `createdAt` / `updatedAt` / `revokedAt`（未吊销时省略）。不含 secret 哈希或明文 |
| GET | `/admin/v2/mcp-clients/{clientId}` | 单个客户端脱敏视图（字段同上） |
| POST | `/admin/v2/mcp-clients` | 申请创建客户端（`displayName` / `profile` / `reason`），202 + `{approvalRequestId, clientId, clientSecret, status}`；`clientSecret` 仅本次响应出现一次 |
| POST | `/admin/v2/mcp-clients/{clientId}/rotate` | 申请轮换 secret（`reason`），202 + 同形票据 |
| POST | `/admin/v2/mcp-clients/{clientId}/enable` | 申请重新启用已吊销客户端（`reason`），202 + 同形票据 |
| POST | `/admin/v2/mcp-clients/{clientId}/revoke` | 立即吊销（止损，不等待审批），200 + `{ok:true}` |
| GET | `/admin/v2/mcp/config` | MCP 入口部署配置只读视图（见下） |
| GET | `/admin/v2/mcp/invocations` | MCP 工具调用流水（FR-240）：`tool` / `clientId` / `result` / `riskLevel` / `reason` / `from` / `to` 过滤，`dangerOnly=true` 与其余条件求交（先筛被拒或关键风险，再游标分页） + `limit` / `cursor` 游标分页，返回 `{items, nextCursor}`（空串 = 末页）。参数只存脱敏摘要，正文不入库 |
| GET | `/admin/v2/mcp/invocations/{invocationId}` | 单条流水详情（UUIDv7 直定日表，未命中或非法 ID 一律 404）。存在关联时按权限返回 `approvalRequestId`、`executionPolicy`、`executionStatus`、`resultRef`、`failureSummary`，不将工具成功等同于操作成功 |

三个申请端点的硬约束：

- 必须携带 `Idempotency-Key` 头，缺失返回 `400 idempotency_key_required`；`reason` 必填，缺失返回 `400 reason_required`；仅人类主体可提审，机器主体返回 `403 human_only_operation`。三类失败给出**可区分的错误码**而非泛化 403——它们的处置方向完全不同（补请求头 / 补原因 / 换主体）。
- 同键重放返回既有票据，此时 `clientSecret` **不返回**（明文只在首次生成时出现一次，遗失只能重新申请轮换）。
- `readonly` 角色被写守卫拒绝。
- 轮换批准后旧 secret 与已签发 token 即时失效（直连模式下旧 secret 同样立即不可用）；吊销后该客户端无法再换取 token，其直连 secret 与已签发 token 立即失效。

`GET /admin/v2/mcp/config` 返回 MCP 入口的部署事实，**任何启用状态下都返回 200**（未启用时 `enabled=false`，供管理台展示配置指引而非报错）：

```json
{
  "enabled": true,
  "publicBaseUrl": "https://beacon.example.com",
  "trustedProxyCidrs": ["10.0.0.0/8"],
  "allowInsecureInternal": false,
  "allowedHosts": [],
  "allowApprovalDecide": false,
  "allowMachineRegister": false,
  "productionMode": false,
  "developmentMode": false,
  "toolCounts": { "observer": 69, "automation": 155 },
  "directMode": false
}
```

`developmentMode` 表示实际生效的 MCP 免审策略，由全局 `development-mode` 派生，未启用 MCP 时为 `false`，与 `productionMode` 互斥。`toolCounts` 由当前可发现的工具目录按角色计算（示例数字不固定，入口关闭时均为零）。部署配置全部是**启动项**（改后须重启控制面），因此只提供读取、不提供写入端点。响应**绝不回显任何凭据**（如 agent 共享 token）；`directMode` 表示内网明文直连（无 TLS 反代），与 `MCPProxyPolicy` 的判定一致，未启用时恒为 `false`；`productionMode` 开启时 MCP 面隐藏 `critical` 风险等级的工具（不可逆 / 影响控制面自身 / 可提权），工具对客户端表现为「不存在」而非「执行被拒」，详见 [mcp-production-mode-gate](specs/mcp-production-mode-gate.md)。
