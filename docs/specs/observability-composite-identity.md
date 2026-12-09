# 功能规格：观测读链路复合身份贯穿

> 状态：已实现 · 关联 PRD：FR-287 · 分支：feature/composite-identity-read-paths

## 1. 背景与目标

`serverId` 只在 namespace 内唯一，跨 namespace 同名服（如生产/测试各有一台 `lobby-1`）普遍存在。#193 已把观测范围的 namespace 过滤贯穿到指标/快照查询，但当观测范围跨多个 namespace 时，同名服数据仍混读：读取链路的查询条件只有裸 `serverId`。此外发现一个参数撞车缺陷：前端把 `namespaceId` 当「所选服的复合身份」发给后端，后端的观测范围解析器（`observation_scope.go`）却把同一个参数当「用户收窄范围到该 namespace」消费——连接页目前靠这个巧合得到近似正确的结果，消息页则既丢精度又语义错乱。

目标：series/snapshots/messages/connections 四个读链路支持精确复合身份 `(namespaceId, serverId)` 选服，同名服数据不再混读；同时修复 ingest 侧 `metric_sample_v2` 唯一键缺 namespace 导致的跨 namespace 同刻样本互相覆盖隐患。

## 2. 需求（要什么）

- 范围内：
  - 四个读链路 API 契约升级：除原有裸 `serverId` 外，接受伴随参数 `serverNamespaceId`（单服场景）或 `serverIds` 列表内的复合字面量 `<namespaceId>:<serverId>`（多服场景）。
  - 裸 `serverId`（无 namespace 伴随）保持既有语义：匹配观测范围内所有 namespace 的同名服——向后兼容，外部调用方（MCP、脚本）零破坏。
  - messages 选服精确匹配：源侧按 `(source_server_id, namespace_id)`、投递侧按 `(resolved_server_id/target_server_id, target_namespace_id)` 复合匹配。
  - 前端：选服产出复合身份的组件（ServerFilterSelect/选服器）对接新契约，停止使用 `namespaceId` 参数（该参数回归纯观测范围语义）；service-analysis 选服持久化升级为复合键。
  - ingest：`metric_sample_v2` 唯一键升级为 `(namespace_id, server_id, bucket_start_ms)`。
  - 同名服跨 namespace 回归测试覆盖四条链路 + ingest 不覆盖。
- 不做（范围外）：
  - 观测范围语义本身不变更（范围=消息来源 namespace 的既有口径保持不变，仅修复精度）。
  - 历史已混写的 ingest 数据不做回填修复（不可分辨，见 §7）。
  - 调度/健康打分等写路径不改。

## 3. 设计（怎么做）

### 契约（docs/API.md 同步）

- `GET /admin/v2/metrics/series` 与 `/health/snapshots` 多服参数：`serverIds` 列表元素接受两种形态：裸 `serverId` 或复合 `<namespaceId>:<serverId>`（namespaceId 为纯数字前缀，冒号分隔；serverId 本身不含冒号，由注册侧约束保证——需在 serverId 校验处核实并补测试）。
- `GET /admin/v2/connections` 与 `/messages` 单服参数：新增 `serverNamespaceId`（可选正整数），仅在 `serverId` 同时出现时生效；单独出现或非法值按 `400 INVALID_PARAM`。
- 复合与裸形态混用时逐元素独立解析；非法复合字面量（非数字前缀、空段）`400 INVALID_PARAM`。

### 后端

- 解析层：新增 `parseServerKeys`（裸/复合混排解析为 `[]{serverID, namespaceID uint, pinned bool}`），四个 handler 共用。
- 查询层：指标/快照仓库在现有 scope namespace 过滤之上叠加逐键条件——pinned 键 `(namespace_id = ? AND server_id = ?)`，裸键 `server_id = ?`，多键 OR；scope 过滤对全部分支依旧生效（AND）。
- messages 仓库：选服查询改造为复合——`((source_server_id = X AND namespace_id = A) OR ((resolved_server_id = X OR target_server_id = X) AND target_namespace_id = A))`；裸选服时退化为现状三 OR；观测范围过滤（来源 namespace）与之前完全一致叠加。
- connections：行本身带 proxy 的 `namespace_id`，pinned 时直接 `namespace_id = A AND server_id = X`（与现状靠巧合的语义一致化）。
- 前端停用 `namespaceId` 传参后，`observation_scope.go` 的该参数恢复纯范围语义，无需改动。

### ingest 唯一键

- `metric_sample_v2` 模型复合唯一索引改为 `(namespace_id, server_id, bucket_start_ms)`。日表按 UTC 日新建，新表即生效，无迁移成本；当日已存在的旧表在当日 24 小时内仍按旧键去重——同日跨 namespace 同刻样本在切换日内仍有覆盖风险，属可接受窗口（文档注明）。
- ingest 写入路径不改（模型行已带 namespace_id）。

### 前端

- service-analysis 选服持久化 `serviceAnalysisSelected` 升级为复合键 `ns:id` 存储；旧裸键存档自动视为裸语义加载（不丢用户选择），首次重新挑选后自然升级。
- 选服器（ServerPicker/ServerFilterSelect）产出的 namespaceId 一并编码进持久键与查询参数。
- connections/messages 改发 `serverNamespaceId`；series/snapshots 用复合字面量编码进 `serverIds`。
- 深链 `?serverIds=` 兼容两种形态（首页下钻产出的链接不改格式——首页从健康列表可拿到 namespaceId，直接产出复合键更精确）。

## 4. UX / 交互

- 用户任务：运维在跨 namespace 同名服场景下精确查看单台服的指标/快照/连接/消息。
- 进入路径与操作闭环均不变——本 FR 是精度修复，不新增页面、不改动 IA。
- 状态设计：选服器在同名跨 namespace 服并列展示时须显示 namespace 后缀（已有 namespace 徽标，核实可辨识即可）。
- IA 挂载：无新增，不涉及 mockup 评审门。

## 5. 任务拆分

- [ ] 契约与解析层（parseServerKeys + 四个 handler 接入 + 400 校验）
- [ ] 指标/快照仓库逐键过滤 + sqlite 回归
- [ ] messages 仓库复合匹配 + sqlite 回归
- [ ] connections pinned 过滤 + 回归
- [ ] ingest 唯一键升级 + 跨 namespace 同刻不覆盖回归
- [ ] 前端选服复合化（持久化升级、四链路参数对接、深链兼容）
- [ ] 同名服跨 namespace 全链路回归测试（后端 sqlite + 前端单测）
- [ ] 文档同步：PRD 状态、ARCHITECTURE、API、CHANGELOG

## 6. 验收标准

- devmock 注入同名跨 namespace 服（如 lobby-1@ns1 与 lobby-1@ns2），真机起 server + web：
  - 指标/快照页精确选中 lobby-1@ns1 时曲线与快照只含 ns1 数据（特征值区分断言）。
  - 消息页精确选中时列表不含 ns2 同名服的收发消息；投递进 ns1 服的跨 namespace 消息在范围未收窄时可见。
  - 连接页精确选中时只含 ns1 行。
  - ingest：两台同名服同刻上报指标，各自样本都落库不互相覆盖（唯一键切换后新表）。
- 裸 serverId 调用（不带 namespace）行为与改造前一致（回归锁测试）。
- 非法复合字面量返回 400，非法 `serverNamespaceId` 返回 400。
- 全部既有测试不删不改语义通过；CI/OCR/Devin Review 门禁收敛。

## 7. 风险 / 待定

- **serverId 字符约束**：复合字面量用冒号分隔要求 serverId 本身不含冒号。需核实注册校验；若现网允许冒号，改用 `ns:id` 之外的编码（如并行数组或 `ns=1,id=x` 对）。实现任务第一项即核实，若受阻回到本段更新设计。
- **历史混写数据**：唯一键升级前已被覆盖的旧样本不可恢复，不做回填；文档显式说明。
- **messages 范围语义**：观测范围=来源 namespace 口径维持不变（既有决策），跨 namespace 投递在范围收窄到目标 namespace 时仍不可见——这是既有产品语义，本 FR 不变更，如需调整另立 FR。
- **当日旧表窗口**：唯一键切换当天旧表仍按旧键去重，跨 namespace 同刻覆盖风险最长残留 24 小时，接受。
