# Beacon 配置能力移除记录（原 FR-284 / FR-285 / FR-286）

> 状态：**已废弃 / 已移除** · 本文仅作退役记录保留，不再代表现行行为。

## 结论

Beacon 的唯一职责是**集群路由控制面**：拓扑权威、调度决策、跨服消息、健康、agent 身份、审计与告警。配置 / 文件 / 交付的单一真源由 [JianManager](https://github.com/wcpe/JianManager) 或其他外部配置系统承担。

原 FR-284（配置下发功能总开关 `features.config-delivery.enabled`）、FR-285（导出端点与只读网关）与 FR-286（分层边界文档化与入口收敛）所描述的「开关默认关闭 + 只读保留 + 导出迁移」方案已不再适用。**配置能力已整体从 Beacon 移除**，不再保留开关：

- 配置中心 v1/v2（配置文件、作用域覆盖链、版本、回收站、有效配置、敏感配置明文）
- 文件树与文件资产（清单、预览、差异、敏感规则、`asset-rescan` / `asset-read`）
- 交付变更单与编排（变更单、批次灰度、观察窗、回滚、已交付版本、`/beacon/v2/agent/delivery/*`、`/beacon/v2/stream/delivery/*`）
- 覆盖集、`features.config-delivery` 开关、配置导出端点与只读网关
- 连带的反向抓取、拓印、可逆操作与 git 导出配置镜像

## 保留项

- Beacon 启动配置（`config.yml`）与 Agent 运行参数下发（`/beacon/v2/agent/settings`）
- Agent 身份、拓扑、调度、健康、消息、审批、通知、审计、告警
- 文件同步中心（file-sync）、受限目录浏览（browse）、agent logs、agent-settings

## 数据与兼容

- 路由、MCP 工具与前端入口全部不再注册；请求 404，不是 403 或 405。
- 数据库旧表与历史数据**不自动 DROP**，需要迁移或归档时由部署方按自身运维流程处理。
- 历史 FR 编号保留在 [PRD](../../PRD.md) 并标注「已移除（配置能力移除）」，仅用于追溯。
- 关联历史规格与已接受 ADR 保留在仓库中，正文不修改。
