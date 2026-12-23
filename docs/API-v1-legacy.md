# Beacon REST 契约 · 第一版（Legacy，维护态）

> **配置能力已移除**：本文记载的配置中心（`configs`）、文件树（`files`）、覆盖集（`override-sets`）、文件资产、反向抓取（`reverse-fetch`）、拓印（`imprints`）、可逆操作（`reversible-operations`）、配置时间线与交付编排等相关端点均已从控制面删除，不再注册；本文仅作 Legacy 历史契约追溯，保留的身份 / 拓扑 / 调度 / 健康 / 消息 / 命令 / 审计 / 告警 / 文件同步等核心端点以 [API.md](API.md) 为准。

> 本文是**第一版契约的独立文档**（2026-10-01 自 [API](API.md) 拆出，便于与现行的第二版契约分开查阅）。
> 第一版代码已进入**维护态冻结**（只修缺陷、不扩能力），其端点在第二版各域接真后逐步被取代；现行契约见 [API](API.md)（第二版）。

> 各端对齐的硬契约。Base：`/beacon/v1`（agent 侧）、`/admin/v1`（admin/UI 侧）。内容类型 `application/json; charset=utf-8`。以下各节（通用约定 ～ 三、字段对齐速查）均属 Legacy 契约。

## 通用约定

- 统一错误体：`{ "code": "<业务码>", "message": "<中文说明>", "traceId": "<可选>" }`。领域错误返回其业务码与安全文案；**非预期内部错误（`code:"INTERNAL"`）的 `message` 为脱敏后的真实原因**（打码凭据：URL 账密 / token / password / secret / api-key / Bearer·Basic 令牌；保留内网地址 / 路径等运维上下文），而非笼统「内部错误」——让运维看得见失败原因又不泄露凭据（FR-122，[ADR-0057](adr/0057-surface-desensitized-errors.md)）；完整未脱敏错误仍记服务端日志，可凭 `traceId` 对账。
- HTTP 状态：400 参数错 / 401 缺 token 或登录令牌 / **403 已认证但无权（只读密钥写）** / 404 不存在 / 409 冲突 / 422 校验失败 / 500 内部错；**304 仅用于长轮询无变更超时**。
- 鉴权：admin 端需登录令牌**或 API 密钥**（见下「管理面鉴权」，自 P2 前移本批，见 [ADR-0009](adr/0009-control-plane-auth-pulled-forward.md)、[ADR-0026](adr/0026-runtime-api-keys-and-readonly-role.md)）；agent 端分两档：注册与机器注册通道用共享 `X-Beacon-Token` 判定「受信内部调用方」；**其余数据面端点（心跳 / 上报 / 声明 / 发现 / 配置与文件读取 / 命令拉取 / 各类回传）要求该 token 为其所属命名空间的 access token，并携带 `X-Beacon-Identity`；`X-Beacon-Boot` 用于双实例冲突检测与陈旧 boot 识别（v1 数据面经身份分支的请求必须携带）**，服务端据 DB 权威绑定校验身份、再把请求自报的 namespace / serverId 与身份比对（归属不符一律 `404 COMMAND_NOT_FOUND`，与「不存在」同码，避免被用作探测）。规则见 [ADR-0094](adr/0094-v1-agent-data-plane-authoritative-identity.md)。
- 时间统一 UTC；内容指纹 `md5` 为小写 hex。

---

## 一、agent 侧 `/beacon/v1/agent/*`

### 1. 数据面挂载 `POST /beacon/v1/agent/data-plane/attach`

> **FR-233 更名**：本端点原为 `POST /beacon/v1/agent/register`。因它与 `POST /beacon/v2/agent/register`（**身份状态机**，见 [v2-agent-identity.md](specs/v2-agent-identity.md)）**同名却不同职责**、真实造成过接入误判，现更名为 `data-plane/attach` 以显式化为「**挂载数据面**」而非「注册身份」。旧路径 `POST /beacon/v1/agent/register` 保留为**兼容别名**（一个版本周期），响应额外回带 `Deprecation: true` 与 `Link: </beacon/v1/agent/data-plane/attach>; rel="successor-version"`；本端点是**机器注册直落**的落点（见下方 FR-222 段），v2 端点不承担该职责。

请求（**只报 serverId；capacity/weight 为顶层一等字段；metadata 仅自定义 `map<string,string>`；无 canary**）：
```json
{
  "namespace": "prod",
  "serverId": "lobby-1",
  "role": "bukkit",
  "groupHint": "area1",
  "address": "10.0.0.7:25565",
  "version": "1.4.2",
  "capacity": 200,
  "weight": 100,
  "metadata": { "region": "cn-east" }
}
```
- `backends`（可选，`string[]`）：**仅 bc（`role=bungee`）上报**本代理当前代理的后端子服 serverId 集合，控制面存为只读事实供拓扑 bc→bukkit 连线消费（FR-36，[ADR-0024](adr/0024-bc-backend-membership-as-fact.md)）。bukkit / 旧 agent 不发即缺键，向后兼容；只存内存、随注册/上报刷新、不落 DB。
- `agentVersion`（可选，`string`）：**agent 自身构建版本**（FR-86，[ADR-0039](adr/0039-agent-self-reported-version.md)），agent 注册时自报（取自其插件 manifest，非运维手填的业务 `version`），控制面存为只读事实供管理台逐台展示 + 集群版本不一致黄标。旧 agent 不发即缺键 → 控制面存空串，向后兼容；只存内存、随注册刷新、不落 DB、不参与任何决策。
响应：
```json
{
  "instanceKey": "prod/lobby-1",
  "resolvedGroup": "area1",
  "resolvedZone": "zoneA",
  "heartbeatIntervalSec": 10,
  "ttlSec": 30,
  "assigned": true
}
```
- `resolvedZone` 未分配时为 `null`，`assigned=false`（实例仍可注册运行，有效配置只含 global/group 层，管理台高亮待指派）。
- **重复 serverId 守卫**：同 `(namespace, serverId)` 已有**仍新鲜**（`lastHeartbeat` 在心跳周期内）的另一 address 在线实例 → `409 DUPLICATE_SERVER_ID` + 写 fail 审计。旧条目已超期视为僵尸 → 允许新 address 顶替并告警（故障换机不被误杀）。同 address 重连幂等覆盖。
- **主动下线拒绝（FR-49）**：注册前查 `server_offline`，命中 → `403 INSTANCE_OFFLINE_REJECTED` + 写 fail 审计（区别于 `409` 重复 / `404` 未注册）。agent 据此进入 `OFFLINE` 态、停止猛重连、不刷日志，取消下线后经降频探测恢复（见 agent §生命周期）。**心跳不查库**：下线在线实例时同步移出内存，其心跳 `404 NOT_REGISTERED` → 重注册 → 在此被拒。
- 身份缺失（serverId/namespace 空）→ `400 IDENTITY_REQUIRED`。
- **机器注册通道（FR-222，见 [internal-trust-channel.md](specs/internal-trust-channel.md)）**：默认关闭。开启 `mcp.allow-machine-register` 后，请求经本端点所在组的共享 token 中间件分支（`X-Beacon-Token` = 部署的 `agent-token`）者被判定为**受信内部调用方**，注册时直接创建 `active` 身份并绑定请求的 serverId（响应回带 `machineRegistered: true`、`identityId`、`boundAt`）；其余调用方（含 agent 自持身份、v2 注册端点）行为逐字不变。分支依据是中间件对共享 token 的比对结果，**不读请求体字段**，调用方无法伪造。开启时 `agent-token` 必须为强随机值（启动校验拒绝默认值 / 留空，否则拒绝启动）；无论开关状态，受信调用方的机器注册意图都写 `identity.machine_registered` 审计（含 serverId、lastAddr 与调用来源 IP；开启记 `active`，关闭记 `pending` 已提交待审批）。该通道**只覆盖注册**：分配、换区、默认入口仍走各自审批。

### 2. 心跳 `POST /beacon/v1/agent/heartbeat`
请求：`{ "namespace": "prod", "serverId": "lobby-1" }`
响应：`{ "ok": true, "ttlSec": 30, "configDirty": false }`
- 刷新内存 `lastHeartbeat=now`、状态 `online`；`configDirty` 为可选优化提示位，**P1 恒 `false`**（变更感知由长轮询负责，agent 不依赖它；提示位归档 P2）。未注册 → `404 NOT_REGISTERED`。

### 2.5 单条推送流 `GET /beacon/v1/agent/stream`（SSE，FR-24）

server→agent 单向推送流，**合并配置/文件树/覆盖集三条长轮询为一条**（见 [ADR-0015](adr/0015-sse-server-push-transport.md)，取代 [ADR-0006](adr/0006-rest-long-poll-push.md)）。`Content-Type: text/event-stream`，连接 held-open。

查询参数：`?namespace=&serverId=&configMd5=<本地配置md5>&fileMd5=<本地fileTreeMd5>&overrideMd5=<本地overrideMd5>&topologyMd5=<本地拓扑摘要>`（无该通道内容时传空串；agent 不本地维护拓扑摘要，`topologyMd5` 恒传空让控制面补一次，FR-29）。未注册 → `404 NOT_REGISTERED`。

行为：
- **连接即对账**：建连时按上报的各通道 md5 与服务端当前 md5 比对，对**落后通道**立即补发 `*-changed` 事件（补齐断线期间落下的增量），再发一条 `ready` 标记，随后转入直播。
- **直播**：配置/文件/覆盖集发布后，按 scope 算最小受影响 serverId 集合（复用长轮询唤醒集合），仅向受影响连接推 `*-changed`；未受影响连接不推。
- **只发变更通知、不搬数据**：事件载荷仅含新 md5，agent 收到后**用现有 HTTP 端点（§3/§6/§8）取内容并应用**。
- **保活**：无变更时按间隔发 SSE 注释行（`: ping`）维持连接、穿透反代空闲超时；agent 解析时跳过。

事件帧（SSE 标准：`event:` 行 + `data:` 行 + 空行）：
```
event: config-changed
data: {"md5":"ab12...ef"}

event: ready
data: {}
```
事件类型：`config-changed` / `file-changed` / `override-changed`（各携带对应通道新 md5）、`topology-changed`（[FR-29](PRD.md)：namespace 内实例上线/下线/改派 zone 时推送，`data` 携带新拓扑摘要——**通知式、不含实例数据**，agent 收到后重查 §5 发现端点取最新拓扑）、`ready`（首轮对账完成）、`command-pending`（[FR-39](PRD.md) 反向抓取：控制面给某 serverId 建了待办命令时推送，**通知式、不含命令数据**，agent 收到后经 §10 拉命令详情执行，见 [ADR-0027](adr/0027-reverse-fetch-channel-and-security.md)）。

> **健康判活与流活性解耦**：online/lost/offline（[FR-5](PRD.md)）仍由独立心跳 + TTL 判定，**不**用「SSE 断开」判失联。流断时 agent 按本地快照继续（fail-static），带退避重连、重连即对账。
> **反代/Docker**：经 nginx 等反代须关闭响应缓冲（响应头已带 `X-Accel-Buffering: no`）、调长读超时，见 [OPERATIONS](OPERATIONS.md)。

### 3. 拉有效配置 `GET /beacon/v1/agent/config/effective`
> 自 FR-24 起变更感知由 §2.5 SSE 流负责；本端点退化为「按 md5 取内容」：md5 不同立即 200、相同挂起到超时 304。SSE 收到 `config-changed` 后 agent 调本端点取内容。长轮询挂起语义保留（迁移期兼容，未注入流传输时仍可单独续杯）。

查询参数：`?namespace=&serverId=&md5=<当前md5>&timeoutMs=30000`（首拉 `md5` 传空/0）。
返回时机三选一：① 当前 md5 ≠ 请求 md5 → 立即 200；② 挂起期间被唤醒且重算后变化 → 200；③ 到超时无变化 → `304`（空体），agent 即续杯。
200 响应：
```json
{
  "namespace": "prod", "serverId": "lobby-1",
  "group": "area1", "zone": "zoneA",
  "md5": "ab12...ef",
  "items": [
    { "dataId": "mysql.yml",        "format": "yaml", "md5": "9f...c1", "content": "url: jdbc:...\npool: 20\n" },
    { "dataId": "merge-zones.json", "format": "json", "md5": "77...0a", "content": "{\"area1\":[\"zoneA\",\"zoneB\"]}" }
  ]
}
```
- `items` 为**已按覆盖链合并后的有效配置文本**，agent 直接使用。zone 未分配时只含 global/group 合并结果。未注册 → `404 NOT_REGISTERED`。

### 4. 上报状态 `POST /beacon/v1/agent/report`
请求：`{ "namespace", "serverId", "appliedMd5", "playerCount", "tps", "memUsed", "memMax", "cpuLoad" }`（负载数字 **仅展示，不参与任何决策**；`memUsed/memMax/cpuLoad` 为附加字段，旧 agent 缺键 → 内存缺省 0、`cpuLoad` 缺省 -1.0 不可用，FR-32）。响应：`{ "ok": true }`。
- `backends`（可选，`string[]`）：**仅 bc 上报**本代理当前代理的后端子服 serverId 集合，随上报刷新控制面内存事实（FR-36，[ADR-0024](adr/0024-bc-backend-membership-as-fact.md)）。**缺键与显式空集语义不同**：bukkit / 旧 agent 缺键 → 控制面保留原集合不动；bc 显式上报（含空集即清空）才刷新。向后兼容。
- `proxy`（可选，对象）：**仅 bc（`role=bungee`）上报**的代理专属负载指标（FR-34，[ADR-0025](adr/0025-bc-proxy-metrics-and-netty-traffic.md)），仅展示不参与决策。子对象字段：`onlineConnections`（代理在线连接数）、`threadCount`（JVM 线程数）、`uptimeMs`（JVM 运行毫秒数）、`backendUp`/`backendTotal`（后端子服可达/总数）、`backendAvgLatencyMs`（到可达后端的平均 ping 延迟毫秒，`-1` 表示无可达后端不可用）。**缺键不刷新**：bukkit / 旧 agent 不发即缺键，控制面保留实例原 BC 字段不动；bc 上报才刷新。向后兼容。网络吞吐入/出字节本期不采（BungeeCord 无干净 Netty 注入点，见 ADR-0025）。

### 4.5 节点自声明刷新 `POST /beacon/v1/agent/declaration`（FR-243，见 [ADR-0086](adr/0086-agent-self-declaration-narrow-write-surface.md)）

节点在**运行期**刷新自己声明的容量与自定义键值标签（此前只能在注册那一刻写入一次）。请求：`{ "namespace", "serverId", "capacity"?, "labels"? }`——`capacity` 缺键即不刷新、`0` 为合法值（与「缺键」可区分）；`labels` 缺键即不刷新、提供即**整体替换**（`{}` 即清空），约束与 FR-227 **同一组**（`key ≤ 32` / `value ≤ 128` / 单节点 `≤ 20` 个）；两个声明字段**都缺** → `400`。响应**回带生效值**：`{ "ok": true, "capacity", "labels" }`。

- **幂等**：重复上报 = 刷新，不产生第二条记录；**只写自己**——改配置 / 改 zone / 写他人均不可达（[ADR-0086](adr/0086-agent-self-declaration-narrow-write-surface.md)）。
- **两类失败可区分**：`401 UNAUTHORIZED`（凭据）/ `404 NOT_REGISTERED`（尚未挂载数据面或未在册，可重试）与 `400 INVALID_PARAM`（格式非法 / 超界，稳定事实，改正后重报）。
- **只读事实**：声明**不进入**调度、健康与 `?tag.*=` 过滤的既有真源（`server_tag` 归 FR-227 不变）；读回走 §5 发现视图的既有字段 `capacity` / `metadata`。规格真源：[agent-self-declaration-runtime-refresh](specs/agent-self-declaration-runtime-refresh.md)。

### 5. 服务发现 `GET /beacon/v1/agent/discovery`
查询：`?namespace=&group=&zone=&role=`，外加可选的自定义元数据过滤 `&tag.<key>=<value>`（可重复，多 tag 取交集；按实例 `metadata` 键值精确匹配，FR-29）。返回按条件过滤的**可用**实例列表（`online`+`degraded`，归 agent 前缀 + agent token）。无匹配返回 `{ "instances": [] }`。BeaconAgentProxy 用它周期同步同 namespace 下 `role=bukkit` 的可用子服，按 `serverId` 注入 Bungee `ServerInfo` 目录（仅管理 Beacon 创建的条目，同名手工配置不覆盖；FR-4 延伸出口）。

> **拓扑 watch（FR-29）**：要实时感知拓扑变化，不必轮询本端点——订阅 §2.5 SSE 流的 `topology-changed` 事件即可（实例上线/下线/改派时即时通知），收到后重查本端点取最新结果。SDK 经 `discovery().watch(listener)` 暴露（未启用推送流时句柄不可用、回退周期 `query`）。

> **玩家位置名册只读查询（FR-31，仅 SDK 门面，无新增 HTTP 端点）**：业务插件经 `discovery().roster()` 取全量名册 `Map<玩家名, serverId>`（单一全局名册 `beacon:player-loc`，不按 namespace 分区，单 BC 前提下即全量），`discovery().rosterInZone(group, zone)` 取某 zone 过滤后名册（zone 集 ∩ 名册，zone 权威来自控制面发现结果）。数据源为 FR-26 的 agent 侧 Redis 名册（`beacon:player-loc`），**控制面不参与、无名册端点**；Redis 不可用 / 模块未开 / 名册空时返回空 Map。仅暴露名册事实，「看人」业务归③层业务插件（见 [ADR-0022](adr/0022-agent-roster-read-api.md)）。

### 6. 长轮询拉文件清单 `GET /beacon/v1/agent/files/manifest`（通道B）
查询参数：`?namespace=&serverId=&md5=<当前fileTreeMd5>&timeoutMs=30000`（首拉 `md5` 传空）。
返回时机同 §3：① 当前 `fileTreeMd5` ≠ 请求 md5 → 立即 200；② 挂起期间被唤醒且重算后变化 → 200；③ 到超时无变化 → `304`（空体）。**与配置长轮询唤醒集合独立**（见 ADR-0010）。
200 响应（仅 `manifest`，**不含内容**）：
```json
{
  "namespace": "prod", "serverId": "lobby-1",
  "group": "area1", "zone": "zoneA",
  "fileTreeMd5": "c4...9b",
  "files": [
    { "path": "ui-components/main.allin", "md5": "9f...c1" },
    { "path": "scripts/hello.js",          "md5": "77...0a" }
  ]
}
```
- `files` 为**已按覆盖链解析后的有效文件清单**（path→md5）；结构化文件（`.yml`/`.yaml`/`.json`/`.properties`）跨层**深合并**、非结构化文件整文件覆盖、标 `wholeFileOverride` 的文件强制整文件覆盖（FR-44，[ADR-0029](adr/0029-file-tree-structured-deep-merge.md)）。`md5` 为**合并后整文件**的指纹。agent 比对本地已落盘 manifest，仅取/删变更文件。未注册 → `404 NOT_REGISTERED`。

### 7. 取单个文件内容 `GET /beacon/v1/agent/files/content`（通道B）
查询：`?namespace=&serverId=&path=<相对路径>`。返回该 `path` 按覆盖链解析后的**整文件内容**（结构化文件为跨层深合并后的渲染结果，非结构化 / 豁免文件为最高层整文件，FR-44）：
```json
{ "path": "ui-components/main.allin", "md5": "9f...c1", "content": "...整文件文本..." }
```
- 该 `path` 不在有效文件树 → `404 FILE_NOT_FOUND`。未注册 → `404 NOT_REGISTERED`。

### 8. 长轮询拉适用覆盖集 `GET /beacon/v1/agent/override-sets`（FR-15 投递）
查询参数：`?namespace=&serverId=&md5=<当前overrideMd5>&timeoutMs=30000`（首拉 `md5` 传空）。
返回时机同 §3/§6：① 当前 `overrideMd5` ≠ 请求 md5 → 立即 200；② 挂起期间被唤醒且重算后变化 → 200；③ 到超时无变化 → `304`（空体）。与文件长轮询**复用同一唤醒集合**（同属通道B，覆盖集发布按 scope 唤醒受影响 serverId），但 `overrideMd5` 与配置 md5、`fileTreeMd5` **相互独立**（见 [ADR-0011](adr/0011-third-party-file-override-and-restricted-reload-command.md)）。`overrideMd5` 指纹覆盖目标根 / 重载命令 / 成员 path 清单 **+ 各成员内容指纹**（复用 `file_object.content_md5`、按字节算，ADR-0011 决策 9）——故成员文件「内容只改、path 不变」也会改变 `overrideMd5`、触发 agent 重取落盘（成员内容经 §9 取）；该成员内容指纹**仅参与 md5 计算、不在本端点响应体下发**。
200 响应（仅"目标根 + 受限重载命令 + 成员 path"，**不含成员内容**）：
```json
{
  "namespace": "prod", "serverId": "lobby-1",
  "group": "area1", "zone": "zoneA",
  "overrideMd5": "ab...ef",
  "sets": [
    { "name": "AllinCore", "targetRoot": "plugins/AllinCore", "reloadCommand": "allin reload",
      "members": ["config.yml", "scripts/hello.js"] }
  ]
}
```
- `sets` 为按覆盖链解析后**适用本 server** 的覆盖集（同名取覆盖链最高层那份）；`targetRoot` 限定 `plugins/<plugin>/` 内（agent 再做最终校验，控制面被攻破兜底）；`reloadCommand` 可为 `""`（不下发命令），是否真正派发由 **agent 本地白名单**把关（控制面不下发白名单，默认空即不派发）。成员内容走 §9 取。未注册 → `404 NOT_REGISTERED`。

### 9. 取覆盖集成员内容 `GET /beacon/v1/agent/override-sets/content`（FR-15 投递）
查询：`?namespace=&serverId=&set=<覆盖集名>&path=<相对目标根的成员路径>`。返回该 `(set, path)` 按覆盖链解析后的**整文件内容**：
```json
{ "set": "AllinCore", "path": "config.yml", "md5": "9f...c1", "content": "...整文件文本..." }
```
- agent 据 §8 清单逐个取成员内容，经 `OverrideApplier`（备份 → 路径安全 → 原子覆盖 → 受管标记）落到该集 `targetRoot`，全量成功且命中本地白名单才派发 `reloadCommand`。该 `set` 不适用本 server / 该成员不存在 → `404 FILE_NOT_FOUND`。未注册 → `404 NOT_REGISTERED`。

### 10. 拉待办命令 `GET /beacon/v1/agent/commands`（FR-39 反向抓取 / FR-46 拓印 / FR-58 受管任务两段式 / FR-88 取日志）
查询：`?namespace=&serverId=`。返回该 agent 最早一条待办命令并即时 CAS 标记为已取（`pending → fetched`，避免并发重复取）；**无待办返回 `204 No Content`**。命令体：
```json
{ "id": 1287, "type": "ingest-plugins", "payload": { "mode": "scan", "scope": "group", "group": "area1", "target": "" } }
```
- agent 收到 §2.5 SSE `command-pending` 事件、或连接 `ready` 后即拉一次（覆盖断连期间入队的命令）。`type=ingest-plugins` 始终读其真实 `plugins/` 目录（**限死 plugins 内、排除 jar/二进制、相对 path 安全**），落库 vs 行为由 `payload.mode` 区分：
  - `mode` 缺省 / `land`：FR-39 一次性整批读内容回传，经 §11 落库。
  - `mode=imprint`：FR-46 按需拓印，回传整树后取 `payload.path` 单文件转存待审（不落库）。
  - `mode=scan`（**FR-58**）：受管任务两段式·扫描——**只 `stat` 取元信息**（path/size/UTF-8 文本判定/是否超单文件阈值），**绝不读内容、绝不因任何文件超限而失败**，经 §12 回传清单。
  - `mode=submit`（**FR-58**）：受管任务两段式·提交——**仅读取并回传 `payload.selectedPaths` 子集内容**（不再整树），经 §11 回传落库。
- `payload.scope ∈ {group, server}`：`group` 落组级覆盖（只用 `group`）、`server` 落实例级覆盖（`group` + `target`=目标 serverId）。见 [ADR-0027](adr/0027-reverse-fetch-channel-and-security.md) / [ADR-0037](adr/0037-reverse-fetch-managed-task.md)。
- `type=tail-logs`（**FR-88**，见 [ADR-0040](adr/0040-agent-readonly-log-tail.md)）：取日志命令（payload 空对象）。agent **读自身日志内存环形缓冲快照**（已脱敏、有界、**绝不读任何磁盘文件**）经 §14 回传，不触碰 plugins 树。
- `type=fs-browse`（**FR-110**，见 [ADR-0049](adr/0049-agent-fs-browse.md)）：只读文件浏览命令，payload `{ op, path, offset?, limit?, maxDepth? }`（`op ∈ {list, tree, file}`）。agent 按 `op` 调只读浏览原语（**限死 plugins 根内、强校验 path traversal、排除 jar/二进制、纯只读不写盘、async**）经 §16 回传结果，区别于 `ingest-plugins` 的一次性整批 scan。

### 11. 回传文件集 `POST /beacon/v1/agent/files/ingest`（FR-39 落库 / FR-46 拓印 / FR-58 submit）
请求体：`{ "commandId": 1287, "files": [ { "path": "plugin-a/config.yml", "content": "...整文件文本..." } ] }`。控制面据命令 `mode` 分路：
- `land` / 缺省（FR-39）：**入库前再校验**（双保险：数量/总量上限、排除 `.jar`、相对 path 安全），通过则复用 FR-38 通道B `Import` 落目标层文件树覆盖（事务内 + `file.import` 审计），命令转 `done`。返回 `{ "created": 2, "updated": 1 }`。
- `imprint`（FR-46）：取目标 path 单文件转存待审，命令转 `ready`，不落库。
- `submit`（**FR-58 / FR-59**）：转交受管任务编排——逐文件查目标层是否已有版本（`FindByIdentity`）：**无冲突**沿原路 `fetching → ingesting`，仅落选定集（双保险校验：数量/总量上限、排除 `.jar`），复用 `Import` 落库（`file.reverse-fetch-ingest` 审计），任务转 `done`、命令转 `done`；**有冲突**（FR-59）暂存全部回传内容到任务 `submit_content` 瞬态 + 记冲突 path 集，任务转 `conflict-review`（**不落库**，待 admin 逐文件 diff 确认），命令转 `done`。
- 命令须存在且处 `fetched`（未拉取/已完成/失败/过期均 `404 COMMAND_NOT_FOUND`）。含 `.jar` 或越界 path → `400 INVALID_PATH`；超数量 → `422 TOO_MANY_FILES`；超总量 → `422 CONTENT_TOO_LARGE`；空文件集 → `400 INVALID_PARAM`（命令/任务一并转 `failed`，不留半截）。

### 12. 回传扫描清单 `POST /beacon/v1/agent/files/scan`（FR-58 受管任务·扫描）
请求体（**无 content**）：`{ "commandId": 1290, "files": [ { "path": "AllinCore/config.yml", "size": 1234, "isText": true, "overThreshold": false }, ... ] }`。agent 已排除 `.jar`/二进制/不安全路径；**超单文件阈值的文件 `overThreshold:true` 仍列出（红标，不剔除）**。控制面把清单 + 计数（总数/超阈值数）存入任务 `manifest`、任务转 `pending-review`、扫描命令转 `done`。**scan 永不失败**（不受单文件/总量/数量上限约束）。
- 命令须存在且处 `fetched`、`mode=scan`，且其所属任务处 `scanning`（否则 `404 COMMAND_NOT_FOUND` / `409 REVERSE_FETCH_TASK_STATE`）。返回 `{ "ok": true }`。见 [ADR-0037](adr/0037-reverse-fetch-managed-task.md)。

### 13. 回传执行错误 `POST /beacon/v1/agent/files/error`（FR-87 受管任务·错误回传）
请求体：`{ "commandId": 1290, "reason": "读 plugins 目录失败：IOException: permission denied" }`（无文件内容）。agent 执行 scan/submit **读盘失败**（IO 错 / 异常）时回传，使任务不再静默卡在非终态等过期清理。控制面据 `commandId` 反查所属任务（scan 命令→`scan_command_id`/任务 `scanning`、submit 命令→`submit_command_id`/任务 `fetching`），把任务转 `failed`、写 `last_error`、扫描 / 提交命令转 `failed`、记 `file.reverse-fetch-error` 审计（detail 不含文件内容）。
- 命令须存在且处 `fetched`、`mode ∈ {scan, submit}`，且其所属任务处对应非终态（否则 `404 COMMAND_NOT_FOUND` / `409 REVERSE_FETCH_TASK_STATE`，幂等：重复回传 / 终态任务不二次终结、不误终结无关任务）。回传 best-effort 不重试。返回 `{ "ok": true }`。见 [ADR-0037](adr/0037-reverse-fetch-managed-task.md) 与 [docs/specs/reverse-fetch-task-progress.md](specs/reverse-fetch-task-progress.md)。

### 14. 回传 agent 自身日志 `POST /beacon/v1/agent/logs`（FR-88 取日志）
请求体：`{ "commandId": 1330, "lines": [{ "level": "INFO", "text": "已应用有效配置 md5=abc" }, { "level": "WARN", "text": "bootstrap-token=***" }] }`。agent 收到 §10 的 `type=tail-logs` 命令后，读自身日志内存环形缓冲快照（**已在 agent 侧落缓冲那一刻脱敏**、行数由缓冲容量天然有界、**绝不读任何磁盘日志文件**）回传。控制面把日志行存为该命令的**瞬态**（`log_content`，取一次后过期清理清空，不落持久真源、不进审计 detail、不导出）并 CAS `fetched → done`。
- 命令须存在且处 `fetched`、`type=tail-logs`（否则 `404 COMMAND_NOT_FOUND`）。token 须为该命名空间的 access token，另需 `X-Beacon-Identity`（`X-Beacon-Boot` 用于冲突检测与陈旧 boot 识别，经身份分支必须携带），服务端校验权威身份并把命令归属与该身份比对（不符一律 `404`）。返回 `{ "ok": true }`。见 [ADR-0040](adr/0040-agent-readonly-log-tail.md) 与 [docs/specs/agent-log-viewer.md](specs/agent-log-viewer.md)。

### 15. 回传命令执行结果 `POST /beacon/v1/agent/commands/result`（FR-91 强制重同步）
请求体：`{ "commandId": 1450, "ok": true, "reason": "" }`。agent 收到 §10 的 `type=resync-config` 命令后，重拉控制面权威的有效配置/文件树/覆盖集并 apply（各 applier md5 幂等守卫兜底，已是最新则合法 no-op、**不读 plugins 树**），再回传执行结果。控制面据此 CAS `fetched → done`（`ok=true`）或 `fetched → failed`（`ok=false`，`reason` 为原因摘要、无敏感内容）。
- 命令须存在且处 `fetched`、`type=resync-config`（否则 `404 COMMAND_NOT_FOUND`）。token 须为该命名空间的 access token，另需 `X-Beacon-Identity`（`X-Beacon-Boot` 用于冲突检测与陈旧 boot 识别，经身份分支必须携带）并校验权威身份与命令归属（不符一律 `404`）；无内容回传、仅推进命令生命周期。返回 `{ "ok": true }`。复用命令队列（见 [ADR-0027](adr/0027-reverse-fetch-channel-and-security.md)），不新增 ADR；见 [docs/specs/server-row-quick-actions.md](specs/server-row-quick-actions.md)。

### 16. 回传文件浏览结果 `POST /beacon/v1/agent/files/browse-result`（FR-110 只读文件浏览，见 [ADR-0049](adr/0049-agent-fs-browse.md)）
请求体：`{ "namespace": "prod", "serverId": "lobby-1", "commandId": 1500, "ok": true, "result": { ... } }`（命中）或 `{ ..., "ok": false, "reason": "目标不存在或不可读" }`（原语拒读：越权 / 非目录 / 非文本 / 未启用浏览，**不携任何内容**）。agent 收到 §10 的 `type=fs-browse` 命令后，按 `op` 调只读浏览原语读盘，把结构化结果回传。`result` 按 `op` 形状不同：`list` → `{ type:"list", path, entries:[{name,relPath,dir,size,text}], offset, limit, total, hasMore }`；`tree` → `{ type:"tree", name, relPath, dir, size, text, children:[...递归], truncated }`；`file` → `{ type:"file", path, content, truncated }`。控制面把结果存为该命令**瞬态**（`browse_result`，命令或 grant 过期即清空，不落持久真源、**不进审计 detail**、不导出）；成功回传时在同一事务内 CAS `fetched → done` 并绑定结果 SHA-256 激活 pending grant，失败则 CAS `fetched → failed` 并撤销该 grant。正文只能由原申请主体通过浏览 grant 一次消费。
- 命令须存在且处 `fetched`、`type=fs-browse`（否则 `404 COMMAND_NOT_FOUND`）。token 须为该命名空间的 access token，另需 `X-Beacon-Identity`（`X-Beacon-Boot` 用于冲突检测与陈旧 boot 识别，经身份分支必须携带），服务端校验权威身份并把命令归属与该身份比对（不符一律 `404`）。返回 `{ "ok": true }`。见 [docs/specs/control-plane-fs-browse.md](specs/control-plane-fs-browse.md)。

---

## 二、admin / UI 侧 `/admin/v1/*`

### 管理面鉴权（操作者认证 + 写操作授权）

> 单操作者模型（非 RBAC）。凭据来源走配置/环境变量（`BEACON_ADMIN_USERNAME` / `BEACON_ADMIN_PASSWORD` / `BEACON_AUTH_SECRET`），禁硬编码。令牌为无状态 HMAC-SHA256 签名串，无需落库/Redis。

| 端点 | 说明 |
|---|---|
| `POST /admin/v1/auth/login` | 登录：`{ username, password }` → `{ token, operator }`，并记一条 `auth.login` 审计。**本端点自身不需令牌。** |
| `POST /admin/v1/auth/logout` | 登出：仅记一条 `auth.logout` 审计 → `204`。令牌为无状态 HMAC、服务端无会话可吊销，前端清本地令牌即登出；本端点需令牌（取认证身份入审计）。 |

- 除登录外，`/admin/v1/*` 一律需请求头 `Authorization: Bearer <token>`。缺失或非 `Bearer ` 前缀 → `401 ADMIN_UNAUTHORIZED`；令牌签名不符 / 结构非法 / 过期 → 同样 `401 ADMIN_UNAUTHORIZED`。
- 登录凭据错误 → `401 BAD_CREDENTIALS`。
- **操作者身份以认证态为准**：所有写操作（新建/发布/回滚/软删/改派/取消指派/手动下线/建环境）的 `operator` 由登录令牌派生写入 `audit_log`，**忽略请求体/查询里手填的 operator**（手填值不再生效）。
- 登录 / 登出审计的 `detail` 仅记操作者，**严禁含口令 / 令牌等敏感数据**。
- **写操作审计兜底（FR-72，增强 FR-7）**：`/admin/v1/*` 下所有写方法（POST/PUT/DELETE）经一道兜底审计中间件——对**尚无专项审计**的写端点统一补记一条 `audit_log`（`operator` 取认证态、`action`/`targetType`/`targetRef` 由路由模式与路径参数推导、`result` 按响应状态 2xx=ok 否则 fail、`clientIp` 取来源 IP）。已带专项审计的端点（配置/文件/zone/实例/环境/密钥/调度等）**不重复双记**；兜底审计 `detail` **绝不含请求体**（敏感豁免）；审计落库失败不阻断主响应（旁路）。意义在于"任何写操作都有迹可循"是结构性保证，新增写端点即使忘补专项审计也会被自动兜底。
- 令牌有效期由配置 `auth.token-ttl-sec` 决定（默认 86400 秒）；过期需重新登录。
- 登录操作者恒为 `full`（读写）角色。
- **消费方**：Legacy `web/` 与第二版管理台 `apps/web`（自 FR-179 起）均消费本组端点——登录存令牌、请求注入 `Authorization: Bearer`、任意 `/admin/*` 遇 `401` 清令牌跳登录、登出清本地令牌。第二版无 API-key 登录 / RBAC / 记住我 / 2FA；demo 模式免登录（前端路由守卫放行，不发这些请求）。

### 管理面 API 密钥与只读角色（FR-42，见 [ADR-0026](adr/0026-runtime-api-keys-and-readonly-role.md)）

> 在登录令牌之外，`/admin/v1/*` 还接受 **API 密钥**，供外部服务（如业务管理后端）接入。两级角色：`full`（读写，等同操作者）/ `readonly`（只读）。

- **密钥认证头**（二选一）：独立头 `X-Beacon-Api-Key: <bk_...>`，或 `Authorization: Bearer <bk_...>`（密钥以 `bk_` 前缀与登录令牌区分）。缺失 / 错误 / 已吊销 / 已过期 → `401 ADMIN_UNAUTHORIZED`。
- **只读拒写（统一中间件裁决）**：`readonly` 角色访问任何写方法端点（POST/PUT/PATCH/DELETE）→ `403 FORBIDDEN`；读方法（GET）放行。`full` 角色不受限。
- **密钥只存哈希、明文一次性**：创建 / 重置先返回审批申请，批准 worker 才生成 `bk_` 明文、安装哈希并加密保存待领取副本；仅原申请 human 可经审批兑换端点领取一次，之后不可二次读取（丢失只能重置轮换）；列表 / 详情绝不含明文、哈希或待领取密文。
- **审计**：密钥发起的写操作 `operator` 记为 `apikey:<名称>`；密钥创建 / 吊销 / 重置写 `audit_log`（动作 `apikey.create` / `apikey.revoke` / `apikey.reset`，对象类型 `apikey`，**detail 不含明文 / 哈希**），复用审计页按 `action` / `targetType` 过滤可查。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/api-keys` | 列出全部密钥（含已吊销，显示状态）：`{ items: [{ id, name, role, keyPrefix, status, createdAt, expiresAt, lastUsedAt }] }`，**无明文 / 哈希**。`status ∈ {active, expired, revoked}` |
| `POST /admin/v1/api-keys` | 创建审批：`{ name, role: "full"\|"readonly", expiresAt?: RFC3339, reason }` → `202 { approvalRequestId, status }`，不返回明文。`role` 非法 / `name` 空 / `expiresAt` 已过 → `400 INVALID_PARAM`（operator 由认证态派生） |
| `DELETE /admin/v1/api-keys/{id}` | 吊销（软删，不可逆）→ `{ ok: true }`；不存在 / 已吊销 → `404 API_KEY_NOT_FOUND` |
| `POST /admin/v1/api-keys/{id}/reset` | 重置审批：`{reason}` → `202 { approvalRequestId, status }`，批准成功前旧明文保持有效；不存在 / 已吊销 → `404 API_KEY_NOT_FOUND` |

`POST /admin/v2/approval-requests/{requestId}/credential-secret/redeem`：仅原申请的 human 且审批已 `succeeded` 时返回一次 `{secret:"bk_..."}`。非申请人、机器主体、非成功请求、重复兑换或密文失效均返回 `410 credential_secret_lost`；明文不进入审批详情、审计或日志。

`GET /admin/v2/approval-requests` 支持 `status`、`operationKey`、`riskLevel`、`requesterType`、`requesterId`、`namespaceId`、`keyword`、`createdFrom`、`createdTo`、`expiresFrom`、`expiresTo`、`page`、`pageSize`；`namespaceId=global` 只返回无 namespace 的操作。审批中心不提供通用创建端点；申请必须由对应领域入口冻结权威目标和执行参数。排序固定为 pending 按过期时间升序，其余按创建时间降序。详情响应只含安全快照、同源 timeline、适配器脱敏实时证据及服务端计算的 `canApprove`/`canReject`/`canWithdraw`；证据不可读时 `evidenceStatus=unavailable`，不返回 frozen payload、token、secret、凭据 hash 或内容正文。对已成功的一次性敏感内容审批，详情只向原申请主体额外投影 `{sensitiveAccessGrant:{grantId}}`，供调用对应消费端点；非申请主体和已消费/失效授权不返回该字段。

> 密钥管理端点本身受只读拒写约束：`readonly` 密钥对创建 / 吊销 / 重置一律 `403`（只读不能管密钥）。范围外（不做）：细粒度 / 字段级权限、按端点 scope、自动轮换、速率限制、多租户。

> **脚本化 admin API token（FR-90，见 [ADR-0042](adr/0042-admin-api-token.md)）**：上述 `bk_` API 密钥**即**供脚本 / curl 调 `/admin/v1` 的「admin API token」——库存哈希、可吊销 / 到期、`full`/`readonly` 角色，区别于 agent 数据面的 `X-Beacon-Token`（注册阶段作共享 token 判定受信内部调用方；数据面须为所属命名空间的 access token，并叠加权威身份校验）。FR-90 **无新增端点**，仅在管理台一次性明文展示弹窗增「复制为 curl」自动化辅助：复制一条带 `X-Beacon-Api-Key` 头、指向只读样例端点 `GET /admin/v1/system/status` 的可粘贴命令，便于运维上手 API 自动化。

### 配置管理
| 端点 | 说明 |
|---|---|
| `GET /admin/v1/configs?namespace=&group=&dataId=&scopeLevel=` | 列出配置项 |
| `GET /admin/v1/configs/{id}` | 非敏感项取当前内容 + 元数据；敏感项返回 `409 operation_requires_approval` |
| `POST /admin/v1/configs/{id}/plaintext/approval-requests` | 敏感配置正文读取申请：`{reason}` + `Idempotency-Key` → `202 {requestId,status}`；冻结当前版本和 SHA-256，不保存正文 |
| `POST /admin/v1/configs/{id}/plaintext/grants/{grantId}/consume` | 原申请主体在审批成功后一次性消费当前冻结版本的正文；版本或哈希漂移、非本人、过期或重复消费均拒绝 |
| `POST /admin/v1/configs` | 新建（首次发布）：三元组 + scopeLevel/scopeTarget + format + content + comment + 可选 `sensitive`（默认 false；true 则 content 加密入库，密钥来源见 [ADR-0081](adr/0081-local-persistent-encryption-key-files.md)，算法见 [ADR-0018](adr/0018-config-encryption-at-rest.md)）（operator 由认证态派生） |
| `PUT /admin/v1/configs/{id}` | 发布新版本：content + comment + reason，创建审批 ticket（202）；批准后才 version+1（operator 由认证态派生） |
| `DELETE /admin/v1/configs/{id}` | 软删：reason + 可选 comment，创建审批 ticket（202）；批准后该层才从合并链脱落并触发唤醒（operator 由认证态派生） |
| `POST /admin/v1/configs/batch` | 批量操作：`{ action: "delete"\|"disable"\|"enable", ids: [int...], reason }`，创建审批 ticket（202）。提审时按 ID 去重排序，拒绝跨 namespace；安全详情公开 namespace、排序 ID、版本/启用状态摘要，密文载荷冻结完整目标。批准 worker 在一个事务内原子删除 / 禁用 / 启用、逐项写领域审计与执行回执。任一目标漂移或不存在即整批失败，不产生部分变更；提交后逐项唤醒长轮询。 |
| `GET /admin/v1/configs/{id}/revisions` | 历史版本列表 |
| `GET /admin/v1/configs/{id}/revisions/{version}` | 取某历史版本内容 |
| `POST /admin/v1/configs/{id}/rollback` | 回滚：`{ toVersion, comment }`（= 读旧版内容作新版发布；operator 由认证态派生） |
| `GET /admin/v1/configs/{id}/diff?from=&to=` | 返回两版本文本供前端 diff |
| `GET /admin/v1/configs/effective?namespace=&serverId=&group=&zone=` | 只读预览某目标合并后的有效配置 + 逐键来源（FR-22，见 [ADR-0013](adr/0013-admin-effective-config-preview-and-provenance.md)） |
| `GET /admin/v1/configs/impact?namespace=&scopeLevel=&group=&scopeTarget=` | 只读预览某条 scope 的发布影响面（FR-79）：按 `zone_assignment` + 注册表算此刻会收到本次变更的在线子服集合，返回 `{ namespace, scopeLevel, group, scopeTarget, affected: [serverId...], total }` |
| `POST /admin/v1/configs/{id}/gray` | 发布灰度：`{ content, cohort: [serverId...], comment }` → cohort 内 server 解析到灰度内容、名单外仍解析稳定版（FR-9，见 [ADR-0021](adr/0021-config-gray-cohort-version-selection.md)；operator 由认证态派生） |
| `POST /admin/v1/configs/{id}/gray/promote` | 晋升灰度为全量稳定版：`{ comment }` → 灰度内容作为新版本发布（version+1）并清空灰度，返回新 `version`/`md5`（operator 由认证态派生） |
| `DELETE /admin/v1/configs/{id}/gray?comment=` | 中止灰度：丢弃灰度，cohort 成员回到稳定版本，稳定指针不动（operator 由认证态派生） |
| `GET /admin/v1/configs/gray?namespace=` | 列出某环境当前活跃灰度（`configItemId`/`md5`/`cohort`/`sensitive` 等，不回吐 content） |

**敏感内容访问授权的错误码（`*/grants/{grantId}/consume` 系列）**：这类端点的失败判定分两层，本轮**只迁移了其中一层**，勿按「系列已统一」理解。

- **授权服务层判定的失败**（授权是否存在 / 是否可用 / 冻结事实是否漂移）已按性质回可区分错误码。该系列的各个消费入口都经过这一层，故下列错误码在该系列内一致：`410 sensitive_access_not_found`（授权不存在）、`410 sensitive_access_expired`（已过期）、`410 sensitive_access_consumed`（已消费）、`403 sensitive_access_wrong_principal`（非原申请主体）、`409 sensitive_access_target_drift`（审批后目标 / 哈希漂移，须重新提审）、`400 INVALID_PARAM`（服务层必填参数缺失）。
- **各端点自身的前置校验**（缺 `commandId`、命令未就绪或类型不符、配置项非敏感、授权组不完整、单文件预览正文尚未回传等）本轮**未迁移**，仍返回既有泛化 `403`「只读密钥无权执行写操作」。仅资产双侧读取消费端点 `POST /admin/v2/assets/pair-read/grants/{grantId}/consume` 另做了入口级迁移：`400 INVALID_PARAM`（缺 `commandId`）、`409 sensitive_access_not_consumed`（正文尚未由 Agent 回传，顺序不对）、`500 INTERNAL`（服务端装配缺失）。其余同类入口（单文件预览 `/admin/v2/assets/preview/...`、日志 `/admin/v1/instances/{serverId}/logs/...`、浏览 `/admin/v1/instances/{serverId}/browse/...`、消息正文 `/admin/v2/sensitive-access-grants/...`、拓印 `/admin/v1/imprints/{commandId}/diff/...`、反向抓取 `/admin/v1/reverse-fetch/tasks/{id}/conflicts/...`、配置覆盖集 `/admin/v1/configs/{id}/plaintext/...`）**未做入口级迁移**，其自身的上述前置校验仍旧回 `403`，区分它们属后续切片。
- `410 sensitive_access_not_found` 与 `410 sensitive_access_expired` 的 HTTP 状态码相同（对外语义都是「该凭据不可用」），但响应体 `code` 原样回写，调用方可据 `code` 区分处置方向；`grantId` 为 12 字节随机值且该系列端点均需管理员鉴权，无实际枚举风险。

**配置灰度 / Beta（FR-9，见 [ADR-0021](adr/0021-config-gray-cohort-version-selection.md)）**：灰度作用在"某 dataId 用哪个版本内容"的**版本选择**层，与 scope 覆盖链正交叠加（不新增覆盖层）。发布灰度需给 `content` + **非空** `cohort`（显式 serverId 名单，去重 / 去空白）；灰度内容同样过发布前 schema 校验（FR-27），灰度项 `sensitive` 与所属配置项镜像（敏感则灰度 content 加密落库，FR-20）。cohort 内 `serverId` 解析到灰度内容，**名单外解析结果与无灰度时逐字节相同**。`promote` 把灰度内容晋升为全量稳定版（走既有发布路径、进版本历史、可回滚）；`abort` 丢弃灰度。两操作提交后只唤醒受影响 `serverId`（发布 / abort 唤醒 cohort、promote 唤醒该配置项 scope ∪ cohort）。一个配置项**至多一个活跃灰度**（重复发布即覆盖）。错误：无活跃灰度时 promote/abort 返 `404 GRAY_NOT_FOUND`；空 cohort 返 `400 EMPTY_COHORT`；灰度内容非法同发布（`422 CONTENT_INVALID` / `422 CONTENT_SCHEMA_INVALID`）。

`GET /admin/v1/configs/effective`：只读预览某目标按覆盖链合并后的有效配置，与 agent 端 `/beacon/v1/agent/config/effective` 同源、内容与 `md5` 一致，但**不挂长轮询、不强制注册**，可预览未注册/假定指派的目标。参数：`namespace` 必填；`serverId` 与 `group` 至少给一个（给 `serverId` 时按 `zone_assignment` 解出 group/zone，未指派则用传入的 `group`/`zone`）。返回：

```json
{
  "namespace": "prod", "serverId": "srv-031", "group": "cn-east", "zone": "z3",
  "md5": "ab12cd34...",
  "items": [
    {
      "dataId": "config.yml", "format": "yaml", "md5": "...", "content": "已合并的有效配置文本",
      "sources": [ { "path": ["server","max-players"], "scope": "global" }, { "path": ["view-distance"], "scope": "server" } ],
      "deletions": [ { "path": ["whitelist"], "scope": "server" } ]
    }
  ]
}
```

- `sources`：每个叶子键的最终来源覆盖层（`global`/`group`/`zone`/`server`），`path` 为嵌套键路径（properties 扁平键即单段、可能含 `.`）。
- `deletions`：被某层写 `null` 减量删除、且最终确实不存在的键。
- 来源由服务端权威计算（平行纯函数，不改 agent 合并热路径），前端直接用，避免前后端两份合并实现漂移。

`GET /admin/v1/configs/impact`（FR-79）：发布前只读预览某条配置 scope 此刻会落到哪些**在线**子服，供发布确认展示「将影响 N 台在线服」。归属真源 = `zone_assignment`（DB 权威，见 [ADR-0004](adr/0004-zone-authority-control-plane.md)）；在线真源 = 内存注册表**可用集合**（`online`+`degraded`，与发现 / 拓扑同口径，degraded 仍会收到变更）。覆盖语义与有效配置覆盖链对称：`global` 覆盖该环境全部可用实例；`group` 覆盖解析大区 == `group` 的子服；`zone` 覆盖大区 == `group` 且小区 == `scopeTarget` 的子服；`server` 覆盖 `serverId == scopeTarget` 的那一台（在线才计入）。未指派的实例按 `groupHint` 回退（zone 为空），与 agent 端 `Resolve` 同口径。参数：`namespace` 必填、`scopeLevel` 必填且须为 `global`/`group`/`zone`/`server`；`group` 层需 `group`、`zone` 层需 `group`+`scopeTarget`、`server` 层需 `scopeTarget`，缺失返 `400 INVALID_PARAM`。`affected` 按 serverId 字典序、`total = len(affected)`，纯读、不落 DB、不参与发布决策。

**敏感配置 at-rest 加密（FR-20，密钥来源见 [ADR-0081](adr/0081-local-persistent-encryption-key-files.md)，算法见 [ADR-0018](adr/0018-config-encryption-at-rest.md)）**：新建配置项传 `sensitive: true` 时，其 `content` 以 AES-256-GCM 加密落库（DB 列存 `enc:v1:` 前缀的 base64 密文）。控制面首次启动在数据目录同级 `secrets/config-encryption.key` 安全生成并持久化 32 字节密钥，之后只从该文件读取；目录、权限或文件内容异常时 **fail-closed 拒绝启动**。控制面仅在有效配置解析与下发时自动解密——agent 拿到的是**明文**（数据面内网可信不变，agent 不持密钥）；管理面详情、历史版本、差异与有效预览不直出敏感正文：当前配置正文只能经 `config.sensitive_plaintext_read` 的审批申请与一次性授权消费取得，其余敏感视图保持失败关闭。配置项视图回吐 `sensitive` 布尔标记，但**永不回吐密钥或密文**。md5 / 有效配置解析始终基于解密后明文，与非敏感项行为一致。

错误：配置不存在 `404 CONFIG_NOT_FOUND`；回滚目标不存在 `404 REVISION_NOT_FOUND`；同标识重复建 `409 CONFIG_CONFLICT`；内容超长（> 256KB）`422 CONTENT_TOO_LARGE`；发布内容解析失败 `422 CONTENT_INVALID`；发布内容结构/类型/必填项校验不通过（顶层非键值映射、含空键等）`422 CONTENT_SCHEMA_INVALID`；覆盖层/目标键不合法 `400 INVALID_SCOPE`；同一 dataId 跨层格式不一致 `422 FORMAT_INCONSISTENT`。批量端点（`/configs/batch`）另有：空 `ids` / `ids` 超上限（> 2000）/ 非法 `action`（非 delete/disable/enable）`400 INVALID_PARAM`；批中含不存在 id 整批回滚并返 `404 CONFIG_NOT_FOUND`（重复 id 去重后再判存在性）。

### 文件树托管（通道B）
整文件 blob，scope **整文件覆盖**（不深合并），版本/回滚同配置思路（见 [ADR-0010](adr/0010-file-tree-hosting-blob-channel.md)）。
| 端点 | 说明 |
|---|---|
| `GET /admin/v1/files?namespace=&group=&path=&scopeLevel=` | 列出文件对象 |
| `GET /admin/v1/files/effective?namespace=&serverId=&group=&zone=` | 只读预览某目标合并后的有效文件树 + 逐文件/逐键来源（FR-45，见 [ADR-0013](adr/0013-admin-effective-config-preview-and-provenance.md) 模式扩展到 [ADR-0029](adr/0029-file-tree-structured-deep-merge.md) 文件树合并） |
| `GET /admin/v1/files/{id}` | 取当前整文件内容 + 元数据（含 `wholeFileOverride`，FR-44；List/Get 视图均回显） |
| `POST /admin/v1/files` | 提交新建审批：`{ namespace, group, path, scopeLevel, scopeTarget, content, comment, reason, wholeFileOverride?, sensitiveExcluded? }` + `Idempotency-Key` → `202 { approvalRequestId, changeId, status }`；批准 worker 才首次发布、唤醒同步并触发 git 导出。 |
| `POST /admin/v1/files/import` | 提交目录导入审批（FR-38，`multipart/form-data`）：字段 `namespace`、`group`、`reason`、可选 `comment` + 多个 `files` 文件部件 + 与之等长一一对应的 `paths`。内容仅存加密待执行记录；批准 worker 才按 path 原子首发或发布新版本。返回 `202` 审批申请。 |
| `PUT /admin/v1/files/{id}` | 提交发布审批：`{ content, comment, reason }` + `Idempotency-Key` → `202 { approvalRequestId, changeId, status }`；内容仅保存于加密待执行记录，批准 worker 自动发布 |
| `DELETE /admin/v1/files/{id}` | 提交软删审批：query `reason`、可选 `comment` + `Idempotency-Key` → `202` 审批申请；批准后该层从覆盖链脱落并唤醒文件同步 |
| `POST /admin/v1/files/batch` | 提交批量删除 / 禁用 / 启用审批：`{ action: "delete"\|"disable"\|"enable", ids: [int...], reason }` + `Idempotency-Key` → `202` 审批申请；批准 worker 在一个事务内应用冻结目标。 |
| `GET /admin/v1/files/{id}/revisions` | 历史版本列表 |
| `GET /admin/v1/files/{id}/revisions/{version}` | 取某历史版本内容 |
| `POST /admin/v1/files/{id}/rollback` | 提交回滚审批：`{ toVersion, comment, reason }` + `Idempotency-Key` → `202` 审批申请 |

错误：文件不存在 `404 FILE_NOT_FOUND`；回滚目标不存在 `404 REVISION_NOT_FOUND`；同标识重复建 `409 FILE_CONFLICT`；路径不合法（空 / 绝对路径 / 含 `..` 穿越 / 含反斜杠）`400 INVALID_PATH`（agent 自身目录 `BeaconAgent` / `BeaconAgentProxy` 顶段**不再拦截**、可托管，自我保护由 agent observe-only 兜底，见 [ADR-0028](adr/0028-allow-hosting-agent-self-dir.md)）；内容超长（> 1MB）`422 CONTENT_TOO_LARGE`；**结构化文件（yml/json）语法错误 `422 CONTENT_SCHEMA_INVALID`**（FR-44，Create/Publish/Import 发布前 `merge.Parse` 解析校验，拒坏内容入库）；覆盖层/目标键不合法 `400 INVALID_SCOPE`。导入（`/files/import`）另有：缺 `namespace`/`group`/文件，或 `paths` 与 `files` 数量不一致 `400 INVALID_PARAM`（说明会带上两者各自的**实际数量**）；目标组非法（如填全局组）`400 INVALID_SCOPE`；单次文件数超上限（**上限 2000 个文件**，说明带实际上限数字）`422 TOO_MANY_FILES`；单文件或累计总字节超上限 `422 CONTENT_TOO_LARGE`。该端点的 multipart 解析失败（非 `multipart/form-data`、boundary 缺失、请求体超上限等）同回 `400 INVALID_PARAM` 但说明带底层原因；另有两道**流式解析自建护栏**同回 `400 INVALID_PARAM` 且说明带实际上限：部件总数超 `2 × 2000 + 16`（每个文件占 `files`、`paths` 两个部件）、单个文本字段超 4KiB。批量端点（`/files/batch`）另有：空 `ids` / `ids` 超上限（> 2000）/ 非法 `action` `400 INVALID_PARAM`；批中含不存在 id 整批回滚并返 `404 FILE_NOT_FOUND`（重复 id 去重后再判存在性）。

`GET /admin/v1/files/effective`（FR-45，见 [ADR-0013](adr/0013-admin-effective-config-preview-and-provenance.md) 模式 + [ADR-0029](adr/0029-file-tree-structured-deep-merge.md) 文件树合并）：只读预览某目标按覆盖链解析后的有效文件树，逐文件给出合并结果 + 来源，与 agent 经 `files/content` 拿到的逐一致，但**不挂长轮询、不强制注册**，可预览未注册/假定指派的目标。参数同 `configs/effective`：`namespace` 必填；`serverId` 与 `group` 至少给一个（给 `serverId` 时按 `zone_assignment` 解出 group/zone，未指派则用传入的 `group`/`zone`）。响应 `zone` 在未指派时为 JSON `null`（文件树族端点 manifest/content/override/effective 的既有约定；配置族 `configs/effective` 对应字段为空串 `""`，两族沿各自既有约定不互改、消费方按 `string | null` 容忍）。返回：

```json
{
  "namespace": "prod", "serverId": "srv-031", "group": "cn-east", "zone": "z3",
  "fileTreeMd5": "ab12cd34...",
  "files": [
    {
      "path": "plugins/Demo/config.yml", "md5": "...", "content": "已合并的有效整文件文本",
      "wholeFile": false,
      "sources": [ { "path": ["server","max-players"], "scope": "global" }, { "path": ["view-distance"], "scope": "server" } ],
      "deletions": [ { "path": ["whitelist"], "scope": "server" } ]
    },
    {
      "path": "plugins/Demo/start.allin", "md5": "...", "content": "整文件取最高层的原文",
      "wholeFile": true,
      "sources": [ { "path": [], "scope": "server" } ],
      "deletions": []
    }
  ]
}
```

- `wholeFile`：`true` 表示该文件走整文件覆盖（非结构化后缀 / 标 `wholeFileOverride` 豁免 / 结构化内容解析失败回退），`content` 为覆盖链最高层那一整份；`false` 表示结构化按键深合并。
- `sources`：结构化文件为每个叶子键的最终来源覆盖层（`global`/`group`/`zone`/`server`，`path` 为嵌套键路径，properties 扁平键即单段、可能含 `.`）；整文件模式为**单条空路径**来源（`path: []`），即整文件来自的 winner 层。
- `deletions`：被某层写 `null` 减量删除、且最终确实不存在的键（整文件模式恒为空）。
- 来源由服务端权威计算：`filetree.ResolveWithProvenance` 平行纯函数与 `Resolve`（下发口径）共用同一 per-path 分流判定、复用 `merge.MergeDataIDWithProvenance`，**不改 agent 下发热路径**；以「每个 `path` 的 `content`/`md5` 恒等于 `Resolve`」交叉测试防双实现漂移。

### 实例与健康

> **注意：下表 `logs` / `browse` 六条端点的读取语义已变更**。按 [ADR-0093](adr/0093-direct-sensitive-content-reads.md)，实时日志与受限目录浏览改为 `content.read` + `management.read` **直接执行**并强制专项审计：不再创建审批申请、不再签发或消费一次性授权，旧 `GET` 也不再固定返回 `409 operation_requires_approval`。旧 `grants/{grantId}/consume` 仅作 REST 兼容定位器（`grantId` 不作授权依据）。下文各端点描述已按新行为改写；反向抓取、拓印与敏感配置明文等未列入 `content.read` 的入口仍走审批。规格见 [agent-command-and-sensitive-content-approval](specs/agent-command-and-sensitive-content-approval.md)。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/instances?namespace=&group=&zone=&role=&status=` | 按标签过滤（读内存注册表）；`status` 可取 `online`/`degraded`/`lost`/`offline`。实例视图含 `backends`（`string[]`，仅 bc 非空——本代理当前代理的后端子服 serverId 集合，bukkit 恒空；供拓扑连线消费，FR-36）与 `proxy`（对象，bc 专属负载指标 `onlineConnections`/`threadCount`/`uptimeMs`/`backendUp`/`backendTotal`/`backendAvgLatencyMs`，仅 bc 非零、bukkit 恒零——把控制面已采的 BC 事实补暴露在逐实例视图，供代理服管理页逐台展示底层参数，FR-34/FR-52；`backendAvgLatencyMs<0` 表示无可达后端不可用）。另含 `lastHeartbeatAgeSec`（`int`，距上次心跳秒数，按控制面渲染时刻 UTC 算、负值归零）与 `healthReason`（`string`，触发当前状态的原因文案，如 `35s 未心跳 > ttl 30s`；`online` 时空串；阈值取当前生效健康阈值与扫描判定同源，纯内存派生不落 DB，FR-81）。另含 `agentVersion`（`string`，agent 自身构建版本，agent 注册自报、旧 agent 为空串；仅展示，与业务 `version` 语义不同，FR-86，[ADR-0039](adr/0039-agent-self-reported-version.md)；管理台据此逐台展示并对同环境内版本不一致者打黄标） |
| `GET /admin/v1/instances/{serverId}?namespace=` | 单实例详情（同含 `backends`/`proxy`/`lastHeartbeatAgeSec`/`healthReason`/`agentVersion`） |
| `GET /admin/v1/instances/{serverId}/config-timeline?namespace=&group=` | per-server 有效配置变更时间线（FR-80）：返回该子服**当前**覆盖链涉及的全部 config 项的发布历史（含首发 / 发布 / 回滚），按时间倒序。`namespace` 必填（缺失返 `400 INVALID_PARAM`）；`group` 可选 groupHint（未指派时定位 group 层）。返回 `{ namespace, serverId, group, zone, items: [{ configItemId, dataId, scopeLevel, scopeTarget, version, md5, operator, comment, createdAt }] }`，只读、不含 content、不落 DB |
| `GET /admin/v1/instances/offline?namespace=` | 列出当前主动下线标记（FR-49）：`{ items: [{ namespace, serverId, reason }] }`（已下线实例不在上面的注册表列表出现，前端据此展示「已下线（可取消）」） |
| `POST /admin/v1/instances/{serverId}/offline?namespace=` | 主动下线（FR-49）：事务内落 DB 拒绝态 `server_offline` + `instance.offline` 审计，提交后移出内存可用集；该实例**重注册被拒**（见 agent register `403`）。body 可选 `{reason}`（空体也允许）；operator 由认证态派生；写操作 readonly→403。允许对不在册实例预先下线。**区别于 drain（排空、仍可连）与健康 TTL（自动衰退）**。提交后另自动消解该实例未处理告警（FR-232，note「实例已主动下线，自动消解」；消解失败不回滚下线） |
| `DELETE /admin/v1/instances/{serverId}/offline?namespace=` | 取消主动下线（FR-49）：软删 `server_offline` + `instance.online` 审计，使实例可重新接入；无下线标记返 `404 OFFLINE_NOT_FOUND`。清除后不主动复活（等 agent 降频探测重连或运维 reconnect）。**不做任何告警动作**（取消下线 ≠ 实例已恢复在线，其告警留待真正回 `online` 时由既有路径消解） |
| `POST /admin/v1/instances/{serverId}/reverse-fetch?namespace=` | 反向抓取扫描审批申请入口。body `{scope,group,target,reason}` + `Idempotency-Key`，返回 `202` 票据；批准 worker 同一事务创建任务（`scanning`）、`mode=scan` 命令、审计与 execution receipt，提交后才唤醒 Agent。|
| `POST /admin/v1/instances/{serverId}/logs?namespace=` | 取日志入口（直执）：body `{reason}` + `Idempotency-Key`，直接创建 `agent.command.tail_logs` 命令并返回 `202 {commandId,status}`，不创建审批申请；命令创建写专项审计。Agent 离线等前置问题按实例在线校验失败返回 |
| `GET /admin/v1/instances/{serverId}/logs?namespace=` | 直接返回该实例最近一次日志读取命令的脱敏结果（`namespace` 必填，缺则 `400`）；要求 `management.read`，正文返回前先写专项审计（只记命令状态与行数，不含日志行）。不再返回 `409 operation_requires_approval` |
| `POST /admin/v1/instances/{serverId}/logs/grants/{grantId}/consume` | 兼容路径：`grantId` **仅作定位器、不作授权依据**。body `{commandId}`，按命令直接返回该次脱敏日志并写专项审计；不校验原申请主体 |
| `GET /admin/v1/instances/{serverId}/browse?commandId=` | 按 `commandId` 直接读取该次受限浏览结果（读过即清，结果另有 5 分钟独立有效期）；要求 `management.read`，返回前先写专项审计。**本端点不再创建或启动浏览**，缺少或非法 `commandId` 返回 `400 INVALID_PARAM`，未完成或已清理返回 `404 COMMAND_NOT_FOUND` / `410 sensitive_access_consumed`；创建命令统一由 `POST /browse` 承担 |
| `POST /admin/v1/instances/{serverId}/browse` | 浏览入口（直执）：body `{namespace,op,path?,offset?,limit?,maxDepth?,reason}`，直接创建 `fs-browse` 命令并返回 `202 {commandId,status:"pending"}`，不创建审批申请；提交后才经 SSE 唤醒 Agent |
| `POST /admin/v1/instances/{serverId}/browse/grants/{grantId}/consume` | 兼容路径：`grantId` **仅作定位器、不作授权依据**。body `{commandId}`，按命令直接读取浏览结果并在同一事务内清空瞬态正文、写专项审计；不校验原申请主体 |
| `POST /admin/v1/instances/{serverId}/resync?namespace=` | **触发该 agent 强制重同步**（FR-91，写操作 readonly→403，复用 [ADR-0027](adr/0027-reverse-fetch-channel-and-security.md) 命令队列、不新增 ADR）。先校验目标在线（不在册→`404 INSTANCE_NOT_FOUND`）→ 事务内建 `resync-config` 命令（`pending`，空载荷）+ `instance.resync` 审计（detail 仅 commandId/serverId、无内容）→ 经 SSE `command-pending` 唤醒 agent（见 agent §10、§15）。agent 重拉有效配置/文件树/覆盖集并 apply（幂等，已是最新则 no-op），回传命令结果。返回 `202` + 命令视图。见 [docs/specs/server-row-quick-actions.md](specs/server-row-quick-actions.md) |
| `GET /admin/v1/alerts` | 健康告警站内信：最近告警列表（最新在前），`{ items: [{ namespace, serverId, address, prevStatus, status, at }] }`（FR-28，进程内、控制面重启清零） |
| `GET /admin/v1/alert-events?type=&level=&namespace=&from=&to=&page=&size=` | 告警历史 / 事件信息流（FR-89，见 [ADR-0041](adr/0041-alert-event-persistence.md)）：**持久化**的告警事件分页列表（时间倒序），返回 `total` + `items:[{ id, type, level, serverId, namespace, message, detail, createdAt, status, handledBy, handledAt, handleNote }]`（status 族为处理工作流字段，FR-157 见 [ADR-0064](adr/0064-alert-event-handling-workflow.md)；未处理时 handled* 为 `null`）。与 `/alerts`（站内信、进程内重启清零）互补——本端点跨重启留存、可过滤回看。`type`（`health-transition`/`publish-fail`/`backend-unreachable`，当前真实触发仅健康流转）、`level`（`info`/`warning`/`critical`）、`namespace` 精确过滤；`from`/`to` 为 RFC3339 时间窗；`page` 从 1 起、`size` 缺省 20 上限 200。区别于 `audit_log`（人对平台的操作）：本表记系统健康事件 |
| `POST /admin/v1/alert-events/{id}/handle` | **告警事件处理**（FR-157，见 [ADR-0064](adr/0064-alert-event-handling-workflow.md)；写操作 readonly→403）：入参 `{status: acknowledged\|resolved, note?}`（兼容等价措辞 `{action, handleNote}`），更新处理状态 / 处理人（取登录身份）/ 处理时刻 / 处置说明并**写审计**（`alert-event.acknowledge` / `alert-event.resolve`）。事件不存在 `404`、动作非法 `400`。健康分 `alert` 因子按当前 `status=open` 计数取真值（activeAlerts） |

错误：实例不存在 `404 INSTANCE_NOT_FOUND`。内容读取另有：缺 `management.read` 能力 `403`；浏览缺 `commandId` `400 INVALID_PARAM`；命令不存在 / 不属于该 serverId / 未到 `done` `404 COMMAND_NOT_FOUND`；浏览结果已被读过或已过期清理 `410 sensitive_access_consumed`。

`GET /admin/v1/instances/{serverId}/config-timeline`（FR-80）：服务器详情「变更历史」用，回答「这台服的有效配置何时因哪次发布变过」。覆盖链解析与有效配置 `Resolve` 同口径——按 `zone_assignment`（DB 权威，见 [ADR-0004](adr/0004-zone-authority-control-plane.md)）解出 `(group, zone)`、未指派回退 `groupHint`/空；取该链四层（global/group/zone/server）候选 config 项后，一次按 itemID 集合拉全部 `config_revision`（避免 N+1），每条标注其所属项的 `scopeLevel`/`scopeTarget`，按 `createdAt` 倒序汇总。只给元信息不含 content（要看内容走 `GET /configs/{id}/revisions/{version}` 或 diff）。覆盖链按**当前**归属解析、不回溯历史区段；当前不分页。

### 反向抓取受管任务（FR-58 / FR-59，见 [ADR-0037](adr/0037-reverse-fetch-managed-task.md)）

把 FR-39「一次性整批抓取、超限整批失败」升级为**受管任务 + 两段式（先扫清单、再抓选定）**：状态机 `scanning → pending-review → fetching → ingesting → done`，旁出 `failed`/`cancelled`/`expired`；**FR-59 加 `conflict-review` 态**（介于 `fetching` 与 `ingesting`：选定内容与目标已有版本冲突时暂存待人工 diff 确认）。scan 只列元信息清单（**永不失败**），人工审核选定后只抓选定集；超单文件阈值的运行时垃圾在清单里红标可见而非拖垮整批。每 `(namespace, serverId)` 同时**至多一个非终态任务**（互斥，`conflict-review` 仍占活跃）。任务是真源、`agent_command` 是其执行手段（两次下发 scan/submit 命令）。

**任务视图字段**：`{ id, namespace, serverId, scope, group, target, status, scanCommandId, submitCommandId, totalFiles, selectedCount, overThresholdCount, skippedCount, files: [{path,size,isText,overThreshold,ignoredByRule}], selectedPaths: [string], operator, note, lastError, createdAt, updatedAt, elapsedSec }`（`files` 为扫描清单展开、`pending-review` 起非空；`ignoredByRule` 仅 `GET tasks/{id}` 详情即时算——命中当前任务作用域活跃忽略规则的文件为 `true`，纯展示标记不改 manifest 存储，FR-59；`selectedPaths` 提交后非空；**`lastError`**（FR-87）失败原因明细——agent 回传 scan/submit 错误或控制面入库失败时非空、供 `failed` 任务展示，与 `note`（结果 / 取消摘要）分立；**`elapsedSec`**（FR-87）控制面渲染时刻 UTC 距 `updatedAt`〔最近一次状态迁移〕的秒数〔≥0〕——表达「当前态已停留多久」，供任务台显时长 + 非终态超阈值前端标「疑似 agent 未响应」，纯派生不落库）。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/reverse-fetch/tasks?namespace=&serverId=&status=` | 任务历史列表（最新在前，供任务台）：`{ items: [任务视图] }`。三个过滤参数均可选 |
| `GET /admin/v1/reverse-fetch/tasks/{id}` | 任务详情（状态 / 清单 / 计数 / 命令引用，供进度轮询与审核台）。不存在→`404 REVERSE_FETCH_TASK_NOT_FOUND` |
| `POST /admin/v1/reverse-fetch/tasks/{id}/submit` | 提交选定集审批申请。body `{selectedPaths, confirmOverThreshold?, reason}` + `Idempotency-Key`；申请时规范化路径并冻结当前 manifest SHA256，批准执行前重读并比对，漂移失败关闭。通过后同一事务下发 `mode=submit` 命令、任务转 `fetching`、创建 pending grant、写审计与含 `commandId + grantId` 的 receipt，返回 `202` 票据。 |
| `POST /admin/v1/reverse-fetch/tasks/{id}/cancel` | 取消（写操作 readonly→403）：非终态任务转 `cancelled`、清空清单/暂存瞬态、记 `file.reverse-fetch-cancel` 审计、解除互斥占位。终态再取消→`409 REVERSE_FETCH_TASK_STATE`。返回 `200` + 任务视图 |
| `GET /admin/v1/reverse-fetch/tasks/{id}/conflicts` | 冲突清单（**FR-59**）：任务须 `conflict-review`（否则 `409 REVERSE_FETCH_TASK_STATE`）。返回 `{ conflicts: [path] }` |
| `GET /admin/v1/reverse-fetch/tasks/{id}/conflicts/diff?path=` | 旧正文入口固定返回 `409 operation_requires_approval`；不得直接返回抓取或已有版本正文。 |
| `POST /admin/v1/reverse-fetch/tasks/{id}/conflicts/grants/{grantId}/consume` | 仅原 submit 审批申请主体一次消费已回传的完整冲突 diff 包，返回 `{items:[{path,fetchedContent,fetchedMd5,existingContent,existingMd5,version}]}`。submit 命令回传冲突后才以 `submit_content` SHA-256 激活 grant；一次只返回冲突路径、不含非冲突正文，过期、转让、重放或哈希漂移均失败关闭。 |
| `POST /admin/v1/reverse-fetch/tasks/{id}/resolve` | 冲突审核落库审批申请（**FR-59**，写操作 readonly→403）。须由已一次消费冲突正文的原 submit 申请主体调用。body `{decisions: [{path, action: "overwrite"\|"keep", reviewedMd5?}], reason}` + `Idempotency-Key`：冲突集每项须恰有一个决定；`overwrite` 须带 `reviewedMd5`=该文件抓取 md5（**自审门**，盲确认→`412 REVERSE_FETCH_REVIEW_MISMATCH`），`keep` 保留已有跳过。冻结任务、manifest、暂存输出及冲突目标版本/hash；批准 worker 在同一事务内落库、任务转 `done`、清空暂存瞬态、记 `file.reverse-fetch-ingest` 审计和 execution receipt。返回 `202` 票据；任一冻结事实漂移则审批失败关闭。 |

- 生命周期：任务可查 / 可取消 / **会过期**（创建超期仍非终态——含 `conflict-review`——由后台清理器转 `expired` 并清空清单 / 暂存瞬态、解除互斥）。
- 审计（detail 均不含文件内容，沿 ADR-0027 决策7）：建任务 `file.reverse-fetch-scan`、提交 `file.reverse-fetch-submit`、入库 `file.reverse-fetch-ingest`（直落与冲突审核 resolve 共用）、取消 `file.reverse-fetch-cancel`、错误回传 `file.reverse-fetch-error`（FR-87，agent 回传执行错误致任务 `failed`）。
- 边界：本期 submit 选定集 / 冲突决定由 API 直接给（前端审核台交互挑选 / diff 面板属 FR-60）；ADR-0027 安全边界（限 `plugins/`、排除 `.jar`/二进制、path 安全、full 角色 + 审计）一条不松。

错误：任务不存在 `404 REVERSE_FETCH_TASK_NOT_FOUND`；状态不符 `409 REVERSE_FETCH_TASK_STATE`；活跃互斥 `409 REVERSE_FETCH_TASK_ACTIVE`；超阈值未确认 `400 OVER_THRESHOLD_NOT_CONFIRMED`；冲突文件缺失 `404 REVERSE_FETCH_CONFLICT_NOT_FOUND`；冲突自审不符 `412 REVERSE_FETCH_REVIEW_MISMATCH`；目标不在线 `404 INSTANCE_NOT_FOUND`。

### 反向抓取持久忽略规则（FR-59，见 [ADR-0037](adr/0037-reverse-fetch-managed-task.md)）

把运行时垃圾等下次扫描该排除的文件 / 目录登记成**持久忽略规则**：扫描清单返回（`GET tasks/{id}`）时对命中当前任务作用域活跃规则的文件标 `ignoredByRule=true`（FR-60 前端默认排除、可见）。规则按 **ns / 大区(group) / 实例(scope=server 时的 serverId)** 维度，类型 **exact（单文件精确，`path==pattern`）/ prefix（目录前缀，`HasPrefix(path, pattern)`）**；prefix 模式归一为以 `/` 结尾的目录前缀。「临时忽略」（不选即排除）是前端行为属 FR-60；后端只管持久规则，「保存为持久规则」= 建一条规则。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/reverse-fetch/ignore-rules?namespace=&scope=&group=&target=` | 列活跃规则（过滤参数均可选）：`{ items: [{id, namespace, scope, group, target, ruleType, pattern, comment, operator, createdAt}] }` |
| `POST /admin/v1/reverse-fetch/ignore-rules` | 建规则（写操作 readonly→403）。body `{namespace, scope, group, target?, ruleType, pattern, comment?}`：`scope ∈ {group, server}`（server 须带 `target`=serverId）；`ruleType ∈ {exact, prefix}`；非法入参→`400 INVALID_PARAM` / `400 INVALID_SCOPE`；同标识活跃规则已存在→`409 CONFIG_CONFLICT`。记 `reverse-fetch.ignore-rule-add` 审计。返回 `201` + 规则视图 |
| `DELETE /admin/v1/reverse-fetch/ignore-rules/{id}` | 软删规则（写操作 readonly→403）：不存在 / 已删→`404 CONFIG_NOT_FOUND`。记 `reverse-fetch.ignore-rule-remove` 审计。软删哨兵释放唯一键占位，同标识可再建。返回 `200` |

- 作用域叠加：`scope=server` 任务的扫描清单同时受**该大区 group 层规则**与**本实例 server 层规则**约束；`scope=group` 任务仅受 group 层规则约束。

### 多级灰度文件同步中心（FR-129 / FR-131，见 [ADR-0058](adr/0058-controlled-large-file-sync-channel.md)）

本模块把文件同步任务、批次、目标和日志作为 DB 真源：选择在线 `role=bukkit` 源服 + 服务器根内相对目录，规划一组在线 bukkit 目标，执行开始 / 暂停 / 继续 / 终止等控制动作，并通过管理台 SSE 回放持久日志与实时状态。管理台 `/file-sync` 是 5 步向导：源与目录 → 目标范围 → 灰度策略 → 安全检查 → 预览与启动；本轮“预览”指启动前的规划预览（源清单状态、目标集合、批次与风险摘要），由 `create + plan` 持久化后展示，确认后才调用 `start`。本轮不实现目标端 dry-run 扫描协议或文件级差异分页接口。`agent_command` 只承载 taskId / batchId / targetId / directory 等编排控制；文件内容通过 agent 侧流式 HTTP 上传到控制面本地 blob 缓存，再由目标 agent 流式下载。文件内容不得进入审计 detail、命令 payload 或 JSON ingest。

**任务详情视图字段**：`{ id, namespace, sourceServerId, directory, status, sourceReady, sourceFileCount, sourceTotalBytes, batchSize, intervalSec, failureThresholdPercent, operator, totalTargets, plannedTargets, succeededTargets, failedTargets, skippedTargets, currentBatch, totalBatches, lastError, batches, logs, targets, createdAt, updatedAt, startedAt, finishedAt }`。`sourceReady` 表示源清单和可启动所需缓存已就绪；`sourceFileCount` / `sourceTotalBytes` 来自源 manifest 汇总，用于刷新后恢复规划预览。`batches` 元素为 `{ id, taskId, batchNo, status, plannedCount, successCount, failedCount }`；`logs` 元素为 `{ id, taskId, batchNo, serverId, level, message, createdAt }`；`targets` 元素为 `{ taskId, batchNo, serverId, namespace, group, zone, status, backupPath, currentFileCount, changedFileCount, skippedFileCount, bytesTotal, bytesDone, error, updatedAt }`。

| 端点 | 说明 |
|---|---|
| `POST /admin/v1/file-sync/tasks` | 创建文件同步任务（写操作 readonly→403）。body `{namespace,sourceServerId,directory,batchSize,intervalSec,failureThresholdPercent}`。源实例必须在线且 `role=bukkit`，`directory` 必须是服务器根内相对目录（拒绝空、`..`、绝对路径、盘符 / UNC、反斜杠、Windows 保留名）。成功后任务为 `scanning`，事务内写 `file-sync.create` 审计 / 持久日志，并下发源扫描命令。返回 `201` + 任务视图。 |
| `GET /admin/v1/file-sync/tasks?namespace=&status=` | 列同步任务历史（最新在前）：`{ items: [任务视图] }`。 |
| `GET /admin/v1/file-sync/tasks/{id}` | 查询任务详情，返回任务详情视图（含源清单就绪字段、批次、已规划 targets 与日志尾部）。不存在→`404 FILE_SYNC_TASK_NOT_FOUND`。 |
| `POST /admin/v1/file-sync/tasks/{id}/plan` | 规划目标（写操作 readonly→403）。body `{targetServerIds:[string...]}`；服务端去重、排除源服、逐个校验在线 bukkit，空目标→`400 FILE_SYNC_NO_TARGETS`，非 bukkit / 离线目标→`400 FILE_SYNC_TARGET_INVALID`。按任务 `batchSize` 写入批次和目标，任务转 `planned`，旧规划会被重建。返回任务详情视图，作为 `/file-sync` 最后一步的持久规划预览。 |
| `POST /admin/v1/file-sync/tasks/{id}/start` | 启动任务控制态：`planned → running`，要求已完成规划预览且 `sourceReady=true`；写 `startedAt`、审计 `file-sync.start`、持久日志并推 SSE，随后按当前 / 首个 pending 批次向目标下发 apply 命令。 |
| `POST /admin/v1/file-sync/tasks/{id}/pause` | 暂停后续批次：`running → paused`，不影响已完成目标。 |
| `POST /admin/v1/file-sync/tasks/{id}/resume` | 继续后续批次：`paused → running`。 |
| `POST /admin/v1/file-sync/tasks/{id}/terminate` | 紧急终止：`draft/scanning/cached/planned/running/paused → terminated`，写 `finishedAt`。 |
| `GET /admin/v1/file-sync/tasks/{id}/events?afterLogId=` | 管理台 SSE。连接先按 `afterLogId` 回放持久日志尾部，随后推送 `task` / `log` 事件；浏览器可用 `fetch + ReadableStream` 携带 Authorization 订阅，禁止短轮询替代实时进度。 |

**批次推进语义**：批次内所有目标回执后，控制面先更新目标与批次计数；若失败率达到熔断阈值，任务进入 `circuit-broken` 并保持后续目标不再下发。未熔断且仍有 pending 批次时，按任务 `intervalSec` 调度下一批；没有后续 pending 批次时任务进入 `succeeded`。`pause` 只阻止下一批启动，不回滚已完成目标；`resume` 从下一批 pending 批次继续。

**agent 侧数据面端点（均挂 `/beacon/v1/agent` + `X-Beacon-Token`）**：

| 端点 | 说明 |
|---|---|
| `POST /file-sync/{taskId}/manifest` | 源 agent 回传扫描清单。body `{ commandId, files:[{path,size,hash}] }`；须为**该任务的源实例**（身份校验，不符 `404`），且命令归属与 URL `taskId` 均须与命令载荷一致；控制面校验命令状态与 path/hash 后写 `file_sync_file`，任务进入可规划 / 可启动状态。 |
| `PUT /file-sync/{taskId}/blobs/{sha256}` | 源 agent 流式上传某文件 blob。请求体为 `application/octet-stream`；**仅任务源实例可上传**（身份校验先于读请求体），控制面边读边算 sha256，摘要不匹配拒绝，匹配后落本地 blob 缓存。 |
| `GET /file-sync/{taskId}/blobs/{sha256}` | 目标 agent 流式下载某文件 blob。**仅该任务计划内目标可下载**（源实例亦被拒，避免源扩权读缓存），且身份须属任务所在命名空间；响应 `application/octet-stream` + `Content-Length`，不把内容包进 JSON。 |
| `POST /file-sync/{taskId}/targets/result` | 目标 agent 回传执行结果。body `{ commandId, ok, reason, backupPath, currentFileCount, changedFileCount, skippedFileCount, bytesTotal, bytesDone }`；须为**该任务的目标实例**，命令归属与 URL `taskId` 须与命令载荷一致；控制面推进目标、批次和熔断状态。 |

错误：任务不存在 `404 FILE_SYNC_TASK_NOT_FOUND`；状态不符 `409 FILE_SYNC_TASK_STATE`；源非法 `400 FILE_SYNC_SOURCE_INVALID`；目标非法 `400 FILE_SYNC_TARGET_INVALID`；目标为空 `400 FILE_SYNC_NO_TARGETS`；路径非法 `400 INVALID_PATH`。

### 配置操作级撤回（FR-116，见 [ADR-0051](adr/0051-config-operation-undo.md) 与 [docs/specs/config-operation-undo.md](specs/config-operation-undo.md)）

把工作台「撤回 / 回滚 / 操作日志」落成真实后端能力：清单内三类大操作（下发 `push` / 发布 `publish` / 反向抓取 ingest `fetch`）落地时连同反向快照记一条**可逆操作账目**，撤回 = 读账目按反向指令在一个 DB 事务内把控制面配置 / 纳管真源改回操作前，并经既有长轮询按需重推。撤回是受审计的写操作，幂等 + 并发安全 + 过期 / 被覆盖双闸。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/reversible-operations?namespace=&opType=&status=&limit=` | 列可逆操作账目（最新在前，供工作台操作日志）：`{ items: [可逆操作视图] }`。四个过滤参数均可选（`opType ∈ {push,publish,fetch}`、`status ∈ {reversible,reversed,expired,superseded}`、`limit` 缺省服务端默认）。**只读 GET，full / readonly 皆可见**。视图字段（小驼峰）：`id`/`namespace`/`opType`/`scope`/`scopeTarget`/`status`/`summary`（无敏感人类可读摘要）/`operator`/`reversedBy`/`createdAt`/`reversible`（是否仍可撤回=`status==reversible`，前端据此置灰按钮）。**绝不返回 `inversePayload` 反向快照瞬态** |
| `POST /admin/v1/reversible-operations/{id}/undo` | 撤回一条可逆操作（**写操作，full 角色，readonly→403**；**幂等**）。无请求体。`{id}` 非法 / 为 0→`400 INVALID_PARAM`；账目不存在→`404 REVERSIBLE_OP_NOT_FOUND`；已过期→`409 REVERSIBLE_OP_EXPIRED`；已被后续操作覆盖→`409 REVERSIBLE_OP_SUPERSEDED`；状态不允许撤回 / 反向快照损坏→`409 REVERSIBLE_OP_STATE`。**已撤回（`reversed`）重复撤回返回 `200` 幂等成功**（不再二次回滚）。撤回成功则单事务内回滚真源（undo publish/push=回滚到操作前版本指针；undo fetch=软删该次 ingest 新建的受管项 + 回滚被覆盖更新项到 ingest 前版本，不删磁盘文件）+ 写 `config.undo-push`/`-publish`/`-fetch` 审计（detail 仅记可逆操作 id / 类型 / scope，不含文件内容），**提交成功后**唤醒受影响长轮询按需重推。返回 `200` + 可逆操作视图（同上字段，`status=reversed`） |

- **可撤回窗口**：`reversible` 账目创建超过 `undo.window-hours`（运维设置项，默认 24 小时，经设置 store 热改）后由后台清理器置 `expired`、清空反向快照瞬态，不可撤回。
- **被覆盖**：同一被操作对象（`forward_ref`）上发生后续操作时，旧 `reversible` 账目置 `superseded`、不可撤回（撤回已被覆盖的旧操作会抹掉后续操作，属脏撤回，禁止）。
- 审计 action：`config.undo-push` / `config.undo-publish` / `config.undo-fetch`，`targetType=reversible-op`、`targetRef`=可逆操作 id。

### 按需拓印回写（FR-46）

把 FR-39 反向抓取升级为「diff + 单人自审 + 同步」审核台：拓印某在线服某文件的**磁盘当前内容**（事实），与**期望合并值**（FR-45 解析）做 diff，admin 选并入层 + 过单人自审门后落为该层文件覆盖。复用 FR-39 命令通道与 agent 既有能力（**agent 零改动**，仍读整棵 `plugins/` 树回传，落库 vs 转存待审由载荷 `mode` 区分），沿用 [ADR-0027](adr/0027-reverse-fetch-channel-and-security.md)/[ADR-0013](adr/0013-admin-effective-config-preview-and-provenance.md)/[ADR-0029](adr/0029-file-tree-structured-deep-merge.md)，未引入新 ADR。

| 端点 | 说明 |
|---|---|
| `POST /admin/v1/instances/{serverId}/imprint?namespace=` | 提交对该**在线实例**某文件的拓印审批。body `{path,reason}`，请求头必带 `Idempotency-Key`；目标不在线→`404 INSTANCE_NOT_FOUND`。返回 `202` 审批票据，批准 worker 才建 `mode=imprint` 命令与 `file.imprint-fetch` 审计并唤醒 Agent。回传后仅转存目标文件原文、命令转 `ready`，不落库。|
| `GET /admin/v1/imprints/{commandId}` | 取拓印命令状态视图（供前端轮询至 `ready`）；仅命令状态、不含瞬态磁盘内容。命令非 imprint 模式或不存在→`404 COMMAND_NOT_FOUND` |
| `GET /admin/v1/imprints/{commandId}/diff?scope=&group=&zone=&target=` | 旧正文 diff 入口固定返回 `409 operation_requires_approval`，不得直接返回拓印或期望正文。|
| `POST /admin/v1/imprints/{commandId}/diff/grants/{grantId}/consume?scope=&group=&zone=` | 仅原审批申请主体可一次性消费已回传的拓印 diff。命令须 `ready`，grant 须由 `agent.command.imprint` 批准链创建且仍绑定该命令与内容哈希；成功返回 `{path, actualContent, actualMd5, expectedContent, expectedMd5, expectedWholeFile, expectedSources, expectedDeletions, differs}`。`actual*` 为拓印源磁盘当前内容与 md5；`expected*` 为按所选并入层视角解出的覆盖链合并值与来源。消费后 grant 失效，重复、越权、过期或目标漂移均失败关闭。`scope=global` 不带 group hint，`scope=zone` 带 `group`+`zone`，`scope=server` 带 `group`。|
| `POST /admin/v1/imprints/{commandId}/confirm` | 提交拓印确认审批（写操作 readonly→403）。body `{scope,group,zone,target,reviewedMd5,reason}`，请求头必带 `Idempotency-Key`。命令须 `ready`，且 `reviewedMd5` 必须匹配瞬态内容；通过后返回 `202` 审批票据，不落库、不改变命令。human 批准后 worker 在同一事务重验命令和 md5，再写目标层文件版本、`file.imprint` 审计、命令 `done`、清空瞬态内容与 receipt；结果从既有只读文件/命令端点查询。|

- 审计：触发记 `file.imprint-fetch`、确认落库记 `file.imprint`（operator / 目标层 / path / md5，**detail 均不含文件内容**，沿 ADR-0027 决策7）。
- 边界：不做全自动 / 后台双向同步（改动必经控制面人确认）；不引入多人审批 / 变更请求实体（单人自审门即可）；不抓运行时数据文件（沿 FR-39 限 `plugins/` + 排除 `.jar`/二进制 + 上限 + 双校验）。瞬态拓印内容确认 / 失败 / 过期即清。

错误：命令不存在或非 imprint 模式 `404 COMMAND_NOT_FOUND`；命令未就绪 `409 IMPRINT_NOT_READY`；自审 md5 不符 `412 IMPRINT_REVIEW_MISMATCH`；目标不在线 `404 INSTANCE_NOT_FOUND`。

### 集群拓扑（FR-37）
| 端点 | 说明 |
|---|---|
| `GET /admin/v1/topology?namespace=` | 读内存注册表快照，返回该 namespace 的集群拓扑（bc→bukkit 真实连线）。`namespace` 必填，缺失返 `400 INVALID_PARAM` |

仅纳入**可用集合**（`online`+`degraded`，与发现 / 拓扑摘要同口径）。返回体：

```json
{
  "namespace": "prod",
  "nodes": [
    { "serverId": "bc-1", "role": "bungee", "group": "area1", "zone": null, "status": "online", "address": "10.0.0.1:25577" },
    { "serverId": "lobby-1", "role": "bukkit", "group": "area1", "zone": "z1", "status": "online", "address": "10.0.0.2:25565" }
  ],
  "edges": [
    { "source": "bc-1", "target": "lobby-1" }
  ],
  "groups": [
    { "group": "area1", "zone": null, "members": ["bc-1"] },
    { "group": "area1", "zone": "z1", "members": ["lobby-1"] }
  ]
}
```

- `nodes`：各在线实例（`serverId`/`role`/`group`/`zone`/`status`/`address`；未分配 zone 时 `zone=null`）。
- `edges`：bc→bukkit 连线，由 bc 的 `backends` 事实（FR-36，[ADR-0024](adr/0024-bc-backend-membership-as-fact.md)）生成；**只连当前在册可用的后端**，已离线后端不画悬挂边。
- `groups`：按 `(group, zone)` 聚合的 serverId 分组，供前端分簇展示。
- 各列表按 serverId / (group,zone) 字典序稳定排序；空拓扑返回空数组（非 null）。
- 控制面**只展示该事实、不据它做任何调度 / 连接决策**（守「只存事实」边界）；只读、不落 DB、不挂长轮询。前端 `/topology` 页轮询刷新（要实时可订阅 agent 侧 SSE 流 `topology-changed`，FR-29）。

### zone 分配
| 端点 | 说明 |
|---|---|
| `GET /admin/v1/zones/assignments?namespace=&group=&zone=` | 列出 serverId→zone 指派（只读，仍可用；归属的权威真源是第二版的 `server.zone_id`） |
| `PUT /admin/v1/zones/assignments` | **已迁移**：恒返回 `410 zone_assignment_migrated`，不再改归属——请改用第二版 `POST /admin/v2/server-assignments`（首次分配，`target.kind=zone` / `bc_cluster`；大厅成员分配用 `target.kind=lobby_cluster`）或 `POST /admin/v2/server-rezones`（换区） |
| `DELETE /admin/v1/zones/assignments?namespace=&serverId=&reason=` | **已迁移**：恒返回 `410 zone_assignment_migrated`——请改用第二版 `POST /admin/v2/server-assignments` 的解除分配能力（`target: null`；仅大厅归属的解除走 `POST /admin/v2/server-placement-transfers`） |
| `GET /admin/v1/zones?namespace=&group=` | zone 维度汇总（每 zone 服数/在线数） |

错误：指派不存在 `404 ASSIGNMENT_NOT_FOUND`。**排空门**：目标服在注册表 `online` 且 `playerCount>0`，而本次（首次指派 / 改到不同区 / 取消指派）会改变其区归属解析时，`PUT` 与 `DELETE` 一律返回 `409 ZONE_SERVER_ONLINE_NONEMPTY`（不落库 / 不审计 / 不唤醒），须先排空（drain 或等玩家离开）后再操作；指派到与现有完全相同的 `(group, zone)` 为同值 no-op，幂等返回现有记录、不落库不审计（先于排空门）。详见 ADR-0036。改派的长轮询唤醒在 M3 长轮询热更落地（M2 已即时重算有效配置、刷新内存归属）。

#### 小区默认入口（FR-48）

每个小区唯一指定一个「默认入口」serverId（指向已分配该小区的 bukkit），经发现下发给该 zone 下的 BC agent 设为 BungeeCord 默认/fallback 服（修复「动态注入子服但无默认服 → 玩家加入报 Could not connect to a default or fallback server」）。**真源为 v2 `server.is_default_entry` 列**（[ADR-0067](adr/0067-default-entry-v2-authority.md) 取代 ADR-0031 的存储决策）：写操作走 v2 分配勾选（`POST /admin/v2/server-assignments` 的 `isDefaultEntry`）与 `PUT /admin/v2/servers/{id}/default-entry`；v1 写端点（原 `PUT/DELETE /admin/v1/zones/default-entry`）**已移除**（从未有 UI 调用者，写的 `zone_default_entry` 表无人消费即静默失效陷阱，该表已一并删除）。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/zones/default-entry?namespace=&group=` | 列出小区默认入口（只读，Legacy 消费；由 v2 真源解析，`group`/`zone` 取大区名/小区名）：`{ items: [{ namespace, group, zone, defaultServerId, updatedAt }] }` |

校验与审计在 v2 写端点：未分配小区置默认入口 `409 not_assigned`；审计动作 `zone.set-default-entry` / `zone.clear-default-entry`（v2 service 事务内自记）。

下发：发现（`GET /beacon/v1/agent/discovery`）与实例视图（`GET /admin/v1/instances`、`.../instances/{serverId}`）的每个 bukkit 实例新增布尔字段 `zoneDefaultEntry`（被指定为其小区默认入口为 true，其余 false；bungee 恒 false；旧 agent 忽略未知字段，向后兼容）。BC agent 用自身 `config.yml` 的 `proxy.home-group` / `proxy.home-zone`（数据面路由配置，非 zone 归属声明）挑出命中 home-zone 的在线默认入口设默认服；未配 / 该 zone 未设默认入口 / 默认入口不在线时**不设任何默认服 + 打一条 WARN**，绝不回退到任意在线 bukkit（避免静默把玩家落到非大厅服）。

### 流量调度（FR-10）

控制面**只给调度决策（query-only），不执行玩家连接**：落位建议是基于权威事实（在线状态 / 容量 / 权重）的推荐，drain 是排空 / 维护标记；真正把玩家送到目标服由数据面执行（见 [ADR-0017](adr/0017-traffic-scheduling-decision-vs-execution.md)）。本期只做落位均衡 + drain，**不做 canary 引流**。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/scheduling/placement?namespace=&group=&zone=` | 某 zone 内落位候选（按推荐优先级排序）。仅纳入 `online` 且未 drain 的实例，按 weight 降序 → capacity 降序 → serverId 升序。`namespace`/`zone` 必填，`group` 可选 |
| `GET /admin/v1/scheduling/drains?namespace=` | 列出当前 drain 标记 |
| `PUT /admin/v1/scheduling/drains` | 标记 drain：`{ namespace, serverId, reason }`（幂等；operator 由认证态派生） |
| `DELETE /admin/v1/scheduling/drains?namespace=&serverId=&reason=` | 取消 drain 兼容审批申请，返回 `202 + approvalRequestId`；批准后软删（operator 由认证态派生） |

`placement` 返回 `{ "candidates": [ { "serverId", "address", "weight", "capacity", "drained" }, ... ] }`；zone 内无可用候选（空集 / 全部 drain / 全部离线）返回空 `candidates`（`200`，不报错），由数据面兜底。落位**不读** agent 上报的 `playerCount`/`tps`（二者仅展示、不参与决策）。错误：参数缺失 `400 INVALID_PARAM`；取消不存在的 drain `404 DRAIN_NOT_FOUND`。

### 指标看板（FR-32）

控制面自带的可观测看板（负载指标 + 历史趋势），与外部抓取的 `/metrics`（FR-30）并存不冲突——前者是 Beacon 内自带可视化、采样持久化到 MySQL，后者供外部监控系统 pull（见 [ADR-0023](adr/0023-control-plane-observability-dashboard.md)）。**只展示负载指标（健康事实），不含玩家名单 / 身份**（看人归③层业务插件）。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/metrics/summary?namespace=` | 当前快照聚合统计（从内存注册表实时计算，不读库）。`namespace` 可选，空=聚合全部环境 |
| `GET /admin/v1/metrics/trend?namespace=&serverId=&window=&from=&to=` | 历史时序趋势（查 `metric_sample` 表）。`namespace` 可选，空=聚合全部环境；`serverId` 可选过滤；`window` 取预设窗口 `1h`/`6h`/`24h`，或用 `from`/`to`（RFC3339）自定义时间窗；聚合粒度由服务端按窗长自动降采样（约 120 点），无需传步长 |

`GET /admin/v1/metrics/summary`：返回全集群总玩家数、在线服务器数、每服在线人数列表（`serverId` + `role` + `playerCount`）、全集群平均 TPS·内存·CPU，数据源为内存注册表（与发现 / 健康同源、实时计算）。内存为**字节**（`int64`）；`avgCpuLoad` 为 [0,1]，`-1` 表示无可用 CPU 样本，`cpuSampleCount` 为参与平均的可用样本数。**平均 TPS·内存·CPU 三者口径统一为仅统计 `role=bukkit` 子服**（bungee 作纯代理 tps 恒为 0、bc 堆字节口径与子服不可比，计入会失真，FR-43；无 bukkit 在线时三者均为 0 / CPU 为 -1）；总玩家数仍计全部在线实例，**在线服务器数（`onlineServers`）仅计 `role=bukkit` 子服**（与「子服」区块语义一致、与平均口径同源，bungee 代理数另由 `bc.proxyCount` 表达，FR-43；无 bukkit 在线时为 0）。每服明细 `role` 为 `bukkit` / `bungee`，供管理台按角色拆「子服 / BC 代理」两大区块分组（bungee 行的 `playerCount` 即代理在线连接维度）。`bc` 子对象为 **bc（bungee 代理）维度聚合（仅 `role=bungee` 实例统计，FR-34，[ADR-0025](adr/0025-bc-proxy-metrics-and-netty-traffic.md)）**：`proxyCount`（在线 bc 代理数）、`totalConnections`（bc 连接合计）、`avgThreadCount`（bc 平均 JVM 线程数）、`backendUp`/`backendTotal`（bc 可达/总后端合计）、`avgBackendLatencyMs`（bc 平均后端延迟毫秒，`-1` 表示无可用样本）；无 bc 实例时各计数为 0、平均延迟为 `-1`。**仅负载数字，不含玩家名单 / 身份**。返回：
```json
{
  "totalPlayers": 312,
  "onlineServers": 6,
  "servers": [
    { "serverId": "lobby-1", "role": "bukkit", "playerCount": 84 },
    { "serverId": "pvp-2",   "role": "bukkit", "playerCount": 56 },
    { "serverId": "proxy-1", "role": "bungee", "playerCount": 312 }
  ],
  "avgTps": 19.6,
  "avgMemUsed": 1929379840,
  "avgMemMax": 4294967296,
  "avgCpuLoad": 0.42,
  "cpuSampleCount": 6,
  "bc": {
    "proxyCount": 2,
    "totalConnections": 312,
    "avgThreadCount": 56,
    "backendUp": 6,
    "backendTotal": 6,
    "avgBackendLatencyMs": 9.0
  }
}
```

`GET /admin/v1/metrics/trend`：按时间窗查询 `metric_sample`，服务端按窗长自动降采样，返回**时间序列点**（`sampledAt` + 各指标聚合值），用于 Dashboard 趋势图（近 1h / 6h / 24h）。内存为**字节**，`avgCpuLoad` 为 [0,1]（`-1` 表示该点无可用 CPU 样本）。**仅聚合数字，不含玩家名单 / 身份**。返回：
```json
{
  "points": [
    { "sampledAt": "2026-06-20T08:00:00Z", "totalPlayers": 80, "avgTps": 19.8, "avgMemUsed": 1572864000, "avgMemMax": 4294967296, "avgCpuLoad": 0.30 },
    { "sampledAt": "2026-06-20T08:05:00Z", "totalPlayers": 84, "avgTps": 19.9, "avgMemUsed": 1593835520, "avgMemMax": 4294967296, "avgCpuLoad": 0.31 }
  ]
}
```
- 不传 `namespace` 时聚合**全部环境**的趋势；不传 `serverId` 时返回该范围的聚合趋势（服务端按窗长自动降采样汇总在线实例）；传 `serverId` 时返回单服趋势。
- 各点的**平均 TPS·内存·CPU 仅统计 `role=bukkit`**（与 summary 一致，bungee 不进这三个平均的分母，FR-43）；总玩家数仍按全部样本求和。
- 保留期外的样本已被采样器滚动清理，超出保留期的时间窗只返回现存样本（见 [ADR-0023](adr/0023-control-plane-observability-dashboard.md) 与 ARCHITECTURE §7.1）。
- 错误：时间窗非法 `400 INVALID_PARAM`。

### 控制面自身状态（FR-33）

控制面**进程自身**的健康快照，供管理台顶部页眉实时展示——区别于上面「指标看板（FR-32）」的 agent 网络聚合指标（那是被管服的负载，这里是 Beacon 自己的健康）。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/system/status` | 控制面自身状态：版本 / 运行时长 / DB 连通 / 在线实例数 / 采样器状态 + 进程 CPU / Go 运行时资源 |

`GET /admin/v1/system/status`：实时采集一次。`startedAt` 为进程启动时间（UTC），`uptimeSeconds` 为运行时长（秒）；`db.connected` 经底层连接池 `Ping` 探测，断开时 `db.connected=false` 且带 `db.error`（端点仍返回 `200`，以反映状态而非报错）；`onlineInstances` 取自内存注册表的在线实例数；`samplerEnabled` 为负载指标采样器（FR-32）是否启用；`runtime` 为 Go 运行时资源，`heapAlloc`/`heapSys` 为**字节**。进程 CPU% 经 [gopsutil](https://github.com/shirou/gopsutil) 采集本进程占用：`cpuAvailable=true` 时 `cpuPercent` 为自上次采集以来的占比（[0,100]，钳顶后保留 1 位小数；该占比不按核心数归一，多核满载会先到 100 再被钳）；采集失败时优雅降级为 `cpuAvailable=false`（`cpuPercent` 此时无意义、恒 `0`）。返回：
```json
{
  "version": "v0.7.0",
  "startedAt": "2026-06-20T08:00:00Z",
  "uptimeSeconds": 12345,
  "db": { "connected": true },
  "onlineInstances": 6,
  "samplerEnabled": true,
  "runtime": { "goroutines": 42, "heapAlloc": 134217728, "heapSys": 268435456 },
  "cpuAvailable": true,
  "cpuPercent": 23.4
}
```

### 控制面自观测（FR-82）

控制面**进程内部运行态**的只读自观测——补 FR-33 页眉条之外的内部指标，供「控制面健康」页（`/system`）展示。区别于上面 FR-33 页眉（版本 / 运行时长等）与「指标看板（FR-32）」的 agent 网络负载：这里看的是 Beacon 自己卡不卡（连接池有没有耗尽、长轮询挂了多少、命令队列堆没堆）。**只读、不参与决策、不落 DB。**

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/system/observability` | 控制面内部运行态快照：DB 连接池统计 / 长轮询挂起 / 注册表规模（按健康状态）/ 命令队列深度（按状态） |

`GET /admin/v1/system/observability`：实时采集一次。`dbPool` 取自 `sql.DBStats`（database/sql 通用、**非方言**）——`maxOpenConnections`（连接池上限，`0` 表示无限）、`openConnections`（已建 = 使用中 + 空闲）、`inUse`、`idle`、`waitCount`（累计等待连接次数，进程起算）、`waitDurationMs`（累计等待总时长毫秒，进程起算）；`longpoll` 为配置 / 文件 / 拓扑 / 命令四条长轮询通道当前挂起 waiter 数 + `total` 合计（读各 Hub 内存计数）；`registryByStatus` 为内存注册表按健康状态计数（`online`/`degraded`/`lost`/`offline`，**无某状态则该键缺省、不返回 0**），`registryTotal` 为实例总数；`commandByStatus` 为 `agent_command` 表按状态计数（一次 GROUP BY，`pending`/`fetched`/`ready`/`done`/`failed`/`expired`，缺省键不返回；DB 不可用时降级为空对象、不阻断其余指标）。返回：
```json
{
  "dbPool": { "maxOpenConnections": 20, "openConnections": 5, "inUse": 2, "idle": 3, "waitCount": 0, "waitDurationMs": 0 },
  "longpoll": { "config": 3, "file": 1, "topology": 0, "command": 2, "total": 6 },
  "registryByStatus": { "online": 6, "degraded": 1 },
  "registryTotal": 7,
  "commandByStatus": { "pending": 1, "done": 4 }
}
```

### 命令观测 / 审查（FR-104，增强 FR-17/FR-82）

观测控制面↔agent **控制命令**（`agent_command`：`ingest-plugins`（含反向抓取 / 拓印 / 受管任务）/ `tail-logs` / `resync-config`）的双向生命周期——下发 `pending` → agent 拉取 `fetched` → 回执 `done`/`failed`/`expired`（`ready` 为拓印待确认中间态）。供「命令观测」页（`/commands`）展示 KPI / 实时队列逐条 / 历史过滤查询 / 命令量趋势，吸收原「控制面健康逐条队列明细」诉求。**只读、不写不改命令**；区别于 FR-73 服务分析（聚合 admin 操作审计）与审计日志（人的操作流水）。**绝不返回瞬态 / 敏感内容字段**（`imprintContent` / `logContent` / `payload`），仅元数据 + 结果摘要（`resultDetail`，已是不含敏感的摘要）。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/commands?namespace=&serverId=&type=&status=&from=&to=&page=&size=` | 分页命令元数据（创建时间倒序），返回 `total` + `items`。`type`/`status` 非法枚举→`400 INVALID_PARAM`；`from`/`to` 为 RFC3339。**实时队列**复用此端点（`status=pending` / `status=fetched` 各拉一次合并）。`size` 缺省 20、上限 200 |
| `GET /admin/v1/commands/analytics?namespace=&from=&to=` | 窗口内命令活动聚合：`namespace` 可空（全部环境）；`from`/`to` 为 RFC3339，缺省 `to`=当前、`from`=`to`-30 天，**窗口上限 92 天**（超出 `400 INVALID_PARAM`）。日聚合在 Go 侧做（不用方言日期函数，保 Postgres 可移植，仿 FR-73） |

列表 `items` 元素（小驼峰）：`commandId` / `namespace` / `serverId` / `type` / `status` / `resultDetail` / `operator` / `createdAt` / `updatedAt` / `ageSeconds`（= 当前 - `createdAt`，秒，供实时队列「已等时长」；前端也可按 `createdAt` 自算）。

`GET /admin/v1/commands/analytics` 返回 `{from, to, total, byStatus:[{status,count}]按 count 降序, byType:[{type,count}]按 count 降序, byServer:[{serverId,count}]top-10 按 count 降序, byDay:[{date:"YYYY-MM-DD", issued, done, failed}]按 UTC 日升序}`；`byDay` 中 `issued`=该日下发（创建）数、`done`=终态完成数、`failed`=终态 `failed`+`expired` 数；空窗口各数组为 `[]`。

### 控制面在线更新（FR-99，见 [ADR-0044](adr/0044-control-plane-online-self-update.md)）

把控制面在线自更新核心（FR-97）接到 admin HTTP 面：检查有无可用更新（只读、服务端缓存）/ 读更新进度 / 触发应用更新。按 [ADR-0074](adr/0074-simple-rc-ga-release-flow.md)，标准在线更新只使用 `stable`：候选必须是非 draft、非 prerelease 且 tag 严格匹配 `vX.Y.Z` 的 GA Release，各数字段除 `0` 外不得有前导零；RC、开发产物、build metadata、Release name 回退均不进入候选。选择器使用 GitHub `page`/`per_page=100` 协议逐页扫描全部候选并取最高语义版本，不依赖返回顺序；遇短页停止，持续满页超过 100 页则失败，且每页保留响应大小限制。版本判新只比较正式 `X.Y.Z` 三段。历史 `update.channel=prerelease` 或其他旧值在读取 / 首次种子时自动持久化归一为 `stable`，响应 `channel` 继续保留并固定为 `stable`。出站代理从设置 store 读取并热生效（`update.proxy-url`，FR-98），经 [ADR-0047](adr/0047-update-outbound-proxy-and-secret-redaction.md) 工厂带代理与超时。**一份端点契约真源（FR-100 前端消费）。**

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/system/update-check` | 检查有无可用更新（只读，full / readonly 皆可见） |
| `GET /admin/v1/system/update` | 读更新进度内存态（只读、不查库、不打 GitHub） |
| `GET /admin/v1/system/proxy-test` | 用已配 `update.proxy-url` 试连 GitHub（只读诊断，full/readonly 皆可），回 `{ ok, message? }`（FR-124） |
| `POST /admin/v1/system/update` | 冻结确定 GA 资产后创建审批申请，返回 `202` 审批票据 |
| `POST /admin/v1/system/update/cancel` | 取消进行中的更新下载（写方法，readonly→`403`，下载中断记 `system.update-cancel`，FR-125） |
| `POST /admin/v1/system/rollback` | 冻结 `.old` 备份 manifest 后创建审批申请，返回 `202` 审批票据 |

`GET /admin/v1/system/update-check`：按固定 `stable` 渠道查 `wcpe/Beacon` 最新合法 GA Release 与当前正式版本比对。**服务端内存缓存**：TTL 取 `update.check-interval-hours`（`int [1,168]`，默认 6），缓存未过期则直接回缓存、**不再打 GitHub**；`?force=true` 绕缓存刷新（仍 `GET`，仅刷缓存不改业务）。管理台仅在 `update.auto-check-enabled=true` 时按该周期低频轮询，关闭后不轮询；手动“立即检查”始终使用 `force=true`。**GitHub 不可达 / 限流 / 解析失败 → `status=check-failed`（仍 `200`、不阻断页面）**，此时可选字段 `failureReason` 返回经 `internal/redact` 脱敏的真实原因，代理 URL userinfo、token 等凭据不得明文返回；`currentVersion`/`channel`/时间字段继续回显，其余业务字段为空。`current=="dev"`（直接 `go run` 未打包）→ `isDevBuild=true` 且 `hasUpdate=false`（不提示）。检查状态与下载 / 校验 / 落位进度隔离，检查请求不会覆盖进行中的更新进度。返回：
```json
{
  "status": "ok",
  "currentVersion": "v0.10.0",
  "channel": "stable",
  "hasUpdate": true,
  "isDevBuild": false,
  "latestVersion": "v0.11.0",
  "releaseNotes": "## 变更\n- ...",
  "releaseUrl": "https://github.com/wcpe/Beacon/releases/tag/v0.11.0",
  "publishedAt": "2026-06-20T08:00:00Z",
  "checkedAt": "2026-06-25T10:00:00Z",
  "cacheExpiresAt": "2026-06-25T16:00:00Z"
}
```
`status ∈ {ok, check-failed}`。`failureReason?: string` 仅在 `check-failed` 时返回脱敏后的检查失败原因；成功响应省略该字段。`releaseNotes` 为 release 正文原文（前端须安全渲染）；`publishedAt`/`checkedAt`/`cacheExpiresAt` 为 RFC3339（UTC）。

`GET /admin/v1/system/update`：读更新核心进度快照（进程内瞬态、不落库）。返回：
```json
{ "phase": "downloading", "percent": 42, "targetVersion": "v0.11.0", "error": "", "rollbackAvailable": true }
```
`phase ∈ {idle, checking, downloading, verifying, staging, ready-restart, failed}`；`percent` 仅下载阶段有意义；`error` 仅 `failed` 非空；`rollbackAvailable` 表示是否存在可回退的上一版本（`.old` 备份，FR-120，前端据此显隐回滚按钮）。

`POST /admin/v1/system/update`：请求体 `{ "reason": "..." }`，冻结确定 GA 资产名与 SHA-256 后只创建审批申请，返回 `202 { "approvalRequestId", "status", "operationKey" }`；不得下载、落位或替换二进制。human 在审批中心批准后，worker 才启动冻结资产的下载、校验和自替换。审批记录的 `succeeded` 仅表示已持久受理执行；最终结果以关联的系统执行记录为准，稳定验证成功、自动回退或失败均会留下脱敏对账结果。写方法 readonly→`403`。

`GET /admin/v1/system/proxy-test`（FR-124，只读诊断）：用已保存的 `update.proxy-url` 构造出站 client 发一个轻量 GitHub release 列表请求，连通且 2xx → `200 { "ok": true }`；网络 / 代理失败或非 2xx → `200 { "ok": false, "message": "<脱敏原因>" }`（非服务端错误，前端行内回显；失败原因经脱敏，不泄露代理账密）。让运维配代理后即时验证能否连通 GitHub，而非等更新时才发现卡住。full / readonly 皆可调（只读、无副作用、不改状态）。

`POST /admin/v1/system/update/cancel`（无请求体，FR-125）：取消进行中的更新下载。有进行中→取消其下载 context 回 `202 { "cancelled": true }`（核心于下载中断时进度回 `idle`、记 `system.update-cancel` 审计，留干净可重试态而非「失败」）；无进行中→幂等回 `200 { "cancelled": false }`（非错误）。写方法 readonly→`403`。注：进程关停（Ctrl+C / SIGTERM）经同一可取消 context 一并中断在途下载（fix-b）。

`POST /admin/v1/system/rollback`：请求体 `{ "reason": "..." }`，读取并冻结 `.old` 备份 manifest 的版本与 SHA-256 后只创建审批申请，返回 `202` 审批票据；批准执行时备份不存在或哈希变化即失败，不猜测其它历史版本。写方法 readonly→`403`。回退可用性经上面 `GET /system/update` 的 `rollbackAvailable` 回显。

### 运维设置（FR-61，见 [ADR-0038](adr/0038-ops-settings-store-hot-reload.md)）
热改项真源由 `config.yml` 移到 DB 设置 store；改设置即热生效、免重启。**启动 / 安全项绝不出现在此 API**（`http-addr` / `database.*` / `auth.*` / `agent-token` / `git-export.*` 仍以文件 + env 为真源）。

| 端点 | 说明 |
|---|---|
| `GET /admin/v1/settings` | 列全部热改项当前值 + 类型 + 默认 + 说明：`{ items: [{ key, value, valueType, default, desc, isStartup, dangerous }] }`。`valueType ∈ {int,bool,string}`；`isStartup` 恒 `false`（白名单内皆热改项）。读对 full / readonly 都开。**含凭据项（`update.proxy-url`）的 `value` 回显脱敏**：userinfo 段掩为 `***`（如 `http://***:***@h:port`），落库存原值仅供运行（FR-98，见 [ADR-0047](adr/0047-update-outbound-proxy-and-secret-redaction.md)） |
| `PUT /admin/v1/settings/{key}` | 改单个热改项：请求体 `{ "value": "<字符串化值>", "reason": "..." }`。低风险 key 直接返回 `{ ok: true }`；登记为高影响（`dangerous=true`）的 key 必须提交非空 `reason` 和 `Idempotency-Key` 请求头，只创建审批申请并返回 `202` 审批票据。写方法 readonly→`403`；白名单外 `key` → `400 SETTING_KEY_NOT_ALLOWED`；类型 / 范围 / 枚举校验不过 → `400 SETTING_VALUE_INVALID`。高影响设置在批准时按冻结 version CAS，漂移即失败且不覆盖当前值。每次实际改动入审计 `settings.update`（detail 仅记 `key` + 新值，**绝不含任何密钥 / 口令**；含凭据项的新值脱敏后再记，FR-98）。**含凭据项「未改密码」语义**：若提交的 `value` 仍是当前值的脱敏占位（如原样回传 `http://***:***@h`），后端**保留原值不覆盖**、不入审计 |

热改 key 白名单共 **44 项**，以服务端 `settingsWhitelist` 为契约真源：

- 健康判定（4）：`health.degraded-after-sec`、`health.ttl-sec`、`health.offline-grace-sec`、`health.scan-interval-sec`。
- 指标采样（3）：`metric.enabled`、`metric.sample-interval-sec`、`metric.retention-hours`。
- 长轮询（1）：`longpoll.max-hold-ms`。
- 告警（4）：`alert.health-repeat-interval-sec`（同次失联的提醒间隔，0～86400 秒，默认 300；0 恢复逐次提醒）、`alert.webhook-url`、`alert.webhook-timeout-ms`、`alert.orphan-timeout-hours`（失联孤儿告警自动关闭阈值，`int [1,8760]` 小时，默认 24；登记为高影响设置，改动走审批 + 审计）。
- 连接（1）：`connection.clock-skew-warn-sec`（批次发送与接收时差的警告阈值，1～86399 秒，默认 300）。
- 诊断（1）：`debug.lock-db-guard-enabled`（持锁访问数据库的诊断守卫）。
- 日志（1）：`log.level`，枚举 `ERROR|WARN|INFO|DEBUG`。
- 反向抓取（1）：`reverse-fetch.max-file-bytes`，默认 1 MiB；控制面据此结合 agent 上报 size 重算 `overThreshold`，不信任 agent 标记。
- 在线更新（4）：`update.proxy-url`、`update.channel`、`update.auto-check-enabled`、`update.check-interval-hours`。`update.proxy-url` 接受含可选 `user:pass` 的 `http(s)://host:port`，空值表示直连，仅作用于控制面更新检查 / 下载出站，凭据在回显、审计和日志中脱敏（FR-98，见 [ADR-0047](adr/0047-update-outbound-proxy-and-secret-redaction.md)）；`update.channel` 为兼容保留字段，唯一合法值与响应值均为 `stable`，历史 `prerelease` / 非法旧值启动时自动持久化归一为 `stable`（FR-185，见 [ADR-0074](adr/0074-simple-rc-ga-release-flow.md)）；`update.auto-check-enabled` 默认 `true`；`update.check-interval-hours` 为 `int [1,168]`，默认 6。
- 配置撤回（1）：`undo.window-hours`，默认 24 小时。
- 身份冲突（1）：`identity.conflict-window-sec`，默认 600 秒。
- 交付编排与数据面（7）：`delivery.min-agent-version`、`delivery.approver-separation-enabled`、`delivery.blob-retention-days`、`delivery.blob-capacity-bytes`、`delivery.upload-concurrency`、`delivery.download-concurrency`、`delivery.cleanup-interval-minutes`。
- 热冷归档（15）：`archive.retention-days.metric-sample`、`archive.retention-days.health-snapshot`、`archive.retention-days.sched-decision`、`archive.retention-days.conn-detail`、`archive.retention-days.msg-trace`、`archive.retention-days.msg-payload`、`archive.retention-days.audit`、`archive.retention-days.mcp-invocation`、`archive.retention-days.alert-event`（告警事件表归档保留期，默认 180 天；**只归档已处理 `status=resolved` 的行**，未处理告警是运维待办、始终留在热库）、`archive.auto-enabled`、`archive.schedule-hour-utc`、`archive.batch-rows`、`archive.batch-interval-ms`、`archive.verify-sample-size`、`archive.cold-query-max-days`。

`config.yml` 仅为有对应配置项的设置提供**首启种子**；纯 store 设置使用服务端默认值。store 缺 key 时才写入默认值，已 seed 后修改配置文件不影响运行值。

### 审计与环境
| 端点 | 说明 |
|---|---|
| `GET /admin/v1/audits?namespace=&operator=&action=&targetType=&targetRef=&detailKeyword=&result=&from=&to=&page=&size=` | 分页审计（时间倒序），返回 `total` + `items`；`operator` 按操作者过滤（FR-30）；`detailKeyword` 对 `detail` 列做子串 LIKE 检索（与其它过滤 AND 叠加，`%`/`_` 已转义当字面字符，可移植 GORM 不用方言函数，FR-84）；`result` 按操作结果过滤，仅接受 `ok` / `fail`（缺省不过滤，其它取值 `400 INVALID_PARAM`），与导出 / 冷查询同口径 |
| `GET /admin/v1/audits/export?<同 audits 过滤>&format=csv\|json` | 审计导出（FR-84，增强 FR-7）：复用 `GET /audits` 全部过滤（含 `detailKeyword` / `result`，**不分页、全量导出**），`format` 缺省 `csv`；按时间倒序**流式**输出（控制面按游标分批边查边写、不一次性载入内存）。`csv`→`Content-Type: text/csv` 首行表头（id,namespace,operator,action,targetType,targetRef,detail,result,clientIp,createdAt）+ 命中行；`json`→`Content-Type: application/json` 命中记录数组（小驼峰字段，同 audits items）；均带 `Content-Disposition: attachment`（文件名含 UTC 时间戳）。`format` 非 csv/json → `400 INVALID_PARAM`（写出响应头前拒绝） |
| `GET /admin/v1/audits/analytics?namespace=&from=&to=` | 窗口内审计活动聚合（FR-73）：`namespace` 可空（全部环境）；`from`/`to` 为 RFC3339，缺省 `to`=当前、`from`=`to`-30 天，**窗口上限 92 天**（超出 `400 INVALID_PARAM`）。返回 `{from, to, total, okCount, failCount, byAction:[{action,count}]按 count 降序, byDay:[{date:"YYYY-MM-DD",count}]按 UTC 日升序}`；空窗口各数组为 `[]`。日聚合在 Go 侧做（不用方言日期函数，保 Postgres 可移植）。同端点也**校验** `result` 参数（非法值 `400`），但聚合口径不受其影响——返回结构自身即按 `ok` / `fail` 拆分统计，按结果过滤会让另一个计数恒为 0 |
| `GET /admin/v1/namespaces` / `POST /admin/v1/namespaces` | 环境列表 / 新建（建环境记一条 `namespace.create` 审计，operator 由认证态派生） |
| `PUT /admin/v1/namespaces/{code}` | 改环境显示名（请求体 `{ "name": "新显示名" }`，`code` 不可变；记 `namespace.update` 审计；环境不存在 `404 NAMESPACE_NOT_FOUND`；写方法 readonly→403，FR-53） |
| `DELETE /admin/v1/namespaces/{code}` | 旧删除入口已迁移，统一返回 `410 namespace_delete_migrated`，不触发任何硬删、副作用或隐式审批；readonly API key 仍先由 `readonlyWriteGuard` 拒绝为 `403` |

### 运维指标
| 端点 | 说明 |
|---|---|
| `GET /metrics` | Prometheus 文本格式运行指标，免管理台鉴权。**不在本文档的 v1 端口上**：已迁到独立监听（默认 `127.0.0.1:8849`，可选 Bearer 鉴权，见 [ADR-0090](adr/0090-metrics-endpoint-dedicated-listener.md)；原同端口暴露由该 ADR 取代 [ADR-0020](adr/0020-prometheus-metrics-observability.md) 的对应两条） |

暴露指标：`beacon_instances_registered{namespace,role}`（注册实例数，gauge）、`beacon_instances_status{status}`（健康状态分布 online/degraded/lost/offline，gauge）、`beacon_config_publish_total`（配置发布累计，counter）、`beacon_push_notify_total`（推送/长轮询唤醒累计，counter）、`beacon_http_requests_total{method,route,status}`（HTTP 请求累计，counter）、`beacon_http_request_duration_seconds{method,route}`（HTTP 请求耗时分布，histogram，单位秒，显式分桶 1ms→60s）。另有 Go 运行时（`go_*`）与进程级（`process_*`）、控制面自身健康（`beacon_self_*`）三组指标——**完整清单与读法以 [OPERATIONS](OPERATIONS.md) §3.2 的指标表为单一真源**，此处不重复枚举以免两处各自漂移。注册/健康为 pull 模型，抓取时读内存注册表实时计数。两个 HTTP 指标为**接口 RED 口径**：由全局中间件逐请求观测，`route` 取 **chi 路由模板**（如 `/admin/v2/config-files/{id}`）而非真实路径，未命中统一为 `unmatched`，鉴权 / 只读拒写被组内中间件短路时停在 `/admin/v2/*` 这类组级模板（见 [ADR-0089](adr/0089-http-layer-red-metrics.md)）。

---

## 三、字段对齐速查

| 概念 | 字段 | 类型 | 取值 |
|---|---|---|---|
| 环境 | `namespace` | string | prod / test |
| 大区 | `group` | string | 业务大区；global 层占位 `__GLOBAL__` |
| 小区 | `zone` | string | zone 编码 |
| 子服身份 | `serverId` | string | agent 上报，环境内唯一 |
| 覆盖层 | `scopeLevel` | string | global / group / zone / server |
| 配置名 | `dataId` | string | 如 mysql.yml |
| 格式 | `format` | string | yaml / properties / json |
| 指纹 | `md5` | string(32) | 小写 hex |
| 版本 | `version` | int64 | 单调递增，回滚也 +1 |
| 角色 | `role` | string | bukkit / bungee |
| 健康 | `status` | string | online / degraded / lost / offline |
