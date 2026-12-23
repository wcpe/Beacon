# 配置、文件与交付（已退役）

> **本页面所述能力已从 Beacon 整体移除，本文仅作退役记录保留。**

Beacon 定位为**集群路由控制面**（拓扑权威 / 调度决策 / 跨服消息 / 健康 / agent 身份 / 审计 / 告警）。原配置中心 v1/v2、文件树与文件资产、交付变更单与编排、覆盖集、`features.config-delivery` 开关、配置导出与只读网关，以及连带的反向抓取、拓印、可逆操作与 git 导出配置镜像均已从控制面与前端删除。

- 管理台不再提供 `/configs`、`/assets`、`/changes`、`/changes/history` 等页面与入口，对应 HTTP 端点全部不再注册。
- 数据库旧表与历史数据**不自动 DROP**，需要迁移或归档时由部署方按自身运维流程处理。
- 配置 / 文件 / 交付由 [JianManager](https://github.com/wcpe/JianManager) 或其他外部配置系统承担。

相关文档：

- [架构边界与职责划分](https://github.com/wcpe/Beacon/blob/master/docs/ARCHITECTURE.md) §1.1
- [退役规格](../specs/config-delivery-feature-gate/spec.md)
- [回滚与交付版本（已退役）](delivery-rollback.md)
