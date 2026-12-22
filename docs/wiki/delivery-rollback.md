# 回滚与交付版本（已退役）

> **本页面所述能力已从 Beacon 整体移除，本文仅作退役记录保留。**

原「交付历史 / 变更单整单回滚 / 目标级子集回滚 / 紧急终止 / 回滚动作记录」均属配置交付编排能力，已随配置能力移除从控制面与前端删除；管理台不再提供 `/changes`、`/changes/history` 页面，也没有适用的回滚接口。

- Beacon 仍保留的「回滚」相关能力仅限：控制面版本更新回滚（`/system/version`）与升级流程回滚（见 [运维手册](../OPERATIONS.md) §2 / §5），以及资源生命周期中的归档 / 恢复。
- 配置 / 文件的版本与回滚由 [JianManager](https://github.com/wcpe/JianManager) 或其他外部配置系统承担。

相关文档：[配置、文件与交付（已退役）](configuration-and-delivery.md) · [运维手册](../OPERATIONS.md)
