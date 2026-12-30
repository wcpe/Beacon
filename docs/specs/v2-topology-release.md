# 声明式拓扑发布与回读

## 1. 谁维护什么

| 事实 | 维护者 | 写入途径 |
|---|---|---|
| 期望物理区和虚拟大区 | GitOps 仓库 | 提交 `BeaconTopology` YAML |
| 发布内容、审批、重试、回滚选择 | JianManager | 固定 Git 提交、清单摘要和审批时的基线 |
| 已发布版本和映射 | Beacon | `topology/apply` 事务写入，`topology/current` 读取并核对 |
| 服务器身份、已有归属、入口和排空 | Beacon | 现有 v2 身份确认、分配、迁移和审批流程 |
| 端点、心跳、在线与健康 | Beacon Agent 和 Beacon | 现有注册与上报协议 |

管理台可展示 Git 期望和 Beacon 已发布状态的差异。环境变量只用于接入参数和密钥引用。发布后，Beacon 无须在线读取 Git 或依赖 JianManager 响应。当前功能覆盖控制面持久化和对账，不会自动变更代理选服、执行玩家数据合并或触发实例重启。

## 2. 数据库

- `topology_revision` 按 `namespace_id + revision` 唯一，保存规范 JSON、SHA-256 摘要、Git 提交和应用时间。成功时，旧版状态从 `applied` 变为 `superseded`。
- `bc_cluster → region → zone` 保存物理树。启动迁移先从历史名称补齐缺失的 `code`，再为缺失的 `zone.stable_id` 填入 `code`。已有稳定标识保留。调用常规 v2 新建小区时也会初始化稳定标识。
- `route_group + route_group_zone` 映射虚拟大区与小区。后端池使用 `topology_pool + topology_pool_member`，代理路由使用 `topology_route + topology_route_proxy`。这些表只维护发布管理的投影。漏列的池、路由和虚拟大区会归档，历史清单可重新激活它们。
- `server` 中已存在的行只校验。物理资产不会因回滚或漏列而删除或归档。不会写入 `zone_assignment`，也不会修改 Agent 绑定、运行端点、标签或健康信息。
- `audit_log` 在同一事务内记录 `topology.apply`、密钥主体标识、来源提交和前后版本摘要。明文密钥与清单正文不进入审计详情。

## 3. 首次接入与权限

先通过 Beacon 管理面创建相应 namespace。为发布控制器单独申请有期限的 `full` 管理密钥。人工操作者通过 `POST /admin/v1/api-keys` 提审，经现有审批流程执行成功后，由申请人使用 `POST /admin/v2/approval-requests/{requestId}/credential-secret/redeem` 一次性领取，保存至发布侧的密钥存储。密钥签发依赖 Beacon 已启用审批凭据加密。

发布请求使用 `X-Beacon-Api-Key` 或 `Authorization: Bearer bk_…`。当前角色是管理面通用权限，没有按 namespace 和调用方限制。密钥持有方有权直接调用发布接口。JianManager 负责核实审批和提交来源，Beacon 校验调用身份、清单、版本和映射，未独立验证 Git 提交或 JM 的审批凭据。人类登录态与只读密钥可回读，不能发布。

若已有服务器未分配小区，首次仅在 `spec.physical` 声明物理树、在 `spec.virtual.routeGroups` 声明映射。省略 `servers`、`pools`、`routes` 及各集群的 `proxies`。首次发布前应确认历史小区的 `code` 和 `stableId`，并在清单中原样引用。

## 4. 物理资产与合区边界

一个 namespace 内声明的每个小区编码和稳定标识必须唯一对应同一条物理路径，包括本版省略的存量资产。合区可将两个小区放入同一个 `zoneRefs`，拆区可将它们分别放入两个虚拟大区。物理路径、`stableId`、CoreLib 的 `zoneId` 及玩家数据保持原状。

如声明已有服务器，必须与该服务器的类型、实际归属、入口、排空状态一致。仅支持归属明确的活跃资产以及已经排空中的匹配引用。处于待审批归属、共享池、归档或墓碑状态的资产不允许接管。新服务器只允许在同一次发布中新建的目标上以 `active` 创建，并且不能已有 Agent 绑定。每个小区仅允许一个默认入口。创建资产不会确认 Agent，也不会保证新资产可调度。

受管节点的[发布排空](serving-maintenance.md)在声明为 `active` 且有未关闭、目标匹配的操作记录时视为临时维护。仅在回读投影中核对原始声明，发布不会清除排空或改变其所有权。手工排空仍须严格匹配。

后端可通过正整数 `spec.servers[].lobbyClusterId` 引用当前命名空间已有的入口大厅池。声明时须列全该池的活跃成员。每个成员只能归属这个大厅池，不能同时指定 `zoneRef`、`clusterRef`、`poolRefs`、`routeGroupRefs` 或成为小区默认入口，选服池也不能反向引用它。发布与回读会核对池所属的命名空间、成员和资产状态。发布不会创建大厅成员，也不会把后端移入或移出大厅。未声明此字段时沿用原有 JSON 和版本摘要。

## 5. API 契约

### GET /admin/v2/topology/current?namespace=test

返回 HTTP 200，响应禁止缓存。首次发布前的返回示意如下。

```json
{
  "namespaceId": 9,
  "namespace": "test",
  "revision": 0,
  "manifestDigest": "",
  "sourceCommit": "",
  "consistent": true,
  "manifest": null
}
```

发布后 `manifest` 是当前规范清单对象。快照损坏时可为 `null`。`consistent` 反映该快照的命名空间、提交格式、版本状态、摘要、声明的物理树和服务器引用、活跃虚拟大区、池、路由以及关联关系是否全部通过核对。检查不包含代理是否已消费这些映射、实时在线或端点状态。未声明的物理资产不构成漂移。

### POST /admin/v2/topology/apply

请求为单个 JSON 对象，最多 1 MiB，拒绝未知字段。以下字段必填。

| 字段 | 约束 |
|---|---|
| `namespaceId` | 活跃 namespace 的数据库 ID，须对应清单中的 `metadata.namespace` 和 `metadata.environment` |
| `expectedRevision`、`expectedDigest` | 审批冻结的上版序号和摘要，首版必须显式传入 `0` 和 `""` |
| `revision` | 恰为 `expectedRevision + 1` |
| `sourceCommit` | 40 或 64 位小写十六进制完整 Git 提交号 |
| `sourcePath` | 固定为 `environments/<namespace>/topology.yaml`，用于证明清单来自 GitOps 拓扑文件 |
| `manifest` | `beacon.wcpe.dev/v1alpha1` 的 `BeaconTopology` 对象。规范化后不超过 65535 字节，适配 MySQL TEXT |
| `manifestDigest` | 由同版本契约的 `Manifest.CanonicalDigest()` 返回，使用 Go 结构规范 JSON 的 SHA-256 小写十六进制 |

成功时返回 200，包含 `namespaceId`、`revision`、`sourcePath`、`manifestDigest`、`status: "applied"`、`applied` 和数量字段。新发布的 `applied` 为 `true`，相同基线、序号、来源路径、来源提交、摘要及内容的重试为 `false`，不会重复执行写入或生成成功审计。数据库内串行锁定目标 namespace，提交前按同一核对规则回读，任一步失败则整笔回滚。

| 状态 | 处理 |
|---|---|
| 400 | 检查必填字段、契约、规范摘要和目标 namespace |
| 401 / 403 | 核实密钥、有效期和角色 |
| 404 | 检查 namespace 是否存在 |
| 409 `TOPOLOGY_REVISION_CONFLICT` | 基线已变或版本跳跃，重新预览和审批 |
| 409 `TOPOLOGY_DRIFT` | 快照或已发布投影不一致，停止发布并核实修复 |
| 409 `TOPOLOGY_PLACEMENT_CONFLICT` | 清单与现有物理身份或资产状态冲突，请通过原有受控流程处理 |
| 409 `namespace_not_active` | 环境已归档或已设墓碑 |

## 6. 重试、回滚与验收

1. 发布前回读并冻结基线，只允许从 `consistent=true` 开始。
2. 发布后回读，逐项核对 namespace、序号、提交号、摘要、清单及一致性。请求超时后也先回读，必要时原样重试。禁止自动改用新基线。
3. 回滚时重新审批旧清单，用当前版本和摘要作基线，以新序号发布。首发前的空状态没有可重放清单。需要撤下映射时显式发布只保留物理树的新清单。
4. 运行 `go test ./apps/server/...`。HTTP 用例使用临时 SQLite 和真实密钥校验。服务层覆盖竞争发布、重试、回滚、漂移、资产保护与审计失败整笔回滚。
