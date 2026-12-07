# Beacon FR-284 / FR-285 / FR-286 配置能力开关关闭与分层收口

> 状态：草拟 · 优先级：P1 · 分支：dev-jm
> 关联：JM FR-529~533（配置能力迁入）

## 1. 背景

分层定位（2026-10 定案）：**Beacon 只做集群路由控制面**（拓扑 / 调度 / 消息 / 健康 / 身份 / 审计 / 告警），配置下发迁入 JM。

但存在两类用户：

- **只用 Beacon 的人**：没有 JM，需要 Beacon 的配置能力才能运维
- **两者都用的团队**：配置应只有一个真源，避免双写

因此不是删除代码，而是**提供默认关闭的开关**。

## 2. 目标

- 配置相关能力可通过一个开关整体关闭，关闭时彻底不可达
- 关闭时提供一次性数据导出，供迁移
- 文档明确两系统边界，防止功能再次长回来

## 3. 非目标

- 不删除代码（保留可开启能力）
- 不做自动迁移（导出后由 JM 侧导入）
- 不影响六项核心能力（拓扑/调度/消息/健康/身份/审计/告警）

---

# FR-284 配置下发总开关

## 4. 配置项

```yaml
features:
  config-delivery:
    enabled: false        # 默认关闭
```

**启动项，非热改** —— 改动需重启。理由：路由挂载与前端资源在启动期确定，热切换会引入大量条件分支。

## 5. 开关覆盖范围

开关 `enabled=false` 时，以下**四组能力**全部关闭：

| 组 | 后端路由 | 前端入口 | MCP 工具 |
|---|---|---|---|
| 配置中心 | `/admin/v2/configs/*` | 配置页 | `config_*` |
| 文件资产 | `/admin/v2/file-assets/*`、`files_*` | 资产页 | `files_*` |
| 交付变更单 | `/admin/v2/delivery/*` | 交付页 | `delivery_*` |
| 覆盖集 | `/admin/v2/override-sets/*` | 无（已无入口） | `override-sets_*` |

### 5.1 关闭时的行为

| 层 | 行为 |
|---|---|
| 路由 | **不注册**（返回 404，不是 403——403 会暴露"这里曾有东西"） |
| 前端 | 菜单项不渲染，路由不注册，打包时相关 chunk 不加载 |
| MCP | 工具不注册（工具列表里不出现） |
| Agent 侧 | 不下发 `delivery_push` / `delivery_activate` / config 相关指令 |
| 数据 | 表结构与数据保留，只读查询可开（见 FR-285） |

### 5.2 必须保留的能力

关闭配置不影响以下六项：

- 拓扑权威（BC 集群 / 大区 / 小区 / server）
- 调度决策
- 跨服消息
- 健康采样与健康分
- agent 身份确认
- 审计与告警

**验收要点**：关闭后跑一遍拓扑/调度/消息的端到端用例，全部通过。

## 6. 实现方式

### 6.1 路由层

```go
if cfg.Features.ConfigDelivery.Enabled {
    configHandler.RegisterRoutes(adminV2)
    fileAssetHandler.RegisterRoutes(adminV2)
    deliveryHandler.RegisterRoutes(adminV2)
    overrideSetHandler.RegisterRoutes(adminV2)
}
```

### 6.2 MCP 工具层

现有工具注册用白名单机制，在注册前按开关过滤：

```go
if !cfg.Features.ConfigDelivery.Enabled {
    registry.Exclude(featureSetConfigDelivery)
}
```

### 6.3 前端

构建期通过环境变量或运行时通过 `/admin/v1/system/status` 读取开关，决定菜单渲染。**推荐运行时**，避免同一二进制需要两套构建产物。

## 7. 验收

1. `enabled=false` 时四组路由返回 404（不是 403）
2. `enabled=false` 时 MCP 工具列表不含相关工具
3. `enabled=false` 时前端无配置/资产/交付入口
4. `enabled=false` 时拓扑/调度/消息/健康/身份/审计/告警全部正常
5. `enabled=true` 时行为与现状完全一致
6. 切换开关需重启（热改无效，有明确提示）

---

# FR-285 数据导出与只读保留

## 8. 背景

开关关闭后，已有数据怎么办？直接删会丢失审计追溯能力。

## 9. 设计

### 9.1 导出接口

开关关闭时提供一个**独立于业务路由**的导出端点（管理员权限，审计留痕）：

```http
POST /admin/v1/export/config-delivery
Authorization: Bearer <admin>

{
  "include": ["config", "file-assets", "delivery", "override-sets"],
  "format": "bundle"     // bundle | ndjson
}
```

响应：流式下载一个 tar.gz，内含：

```
manifest.json          # 元信息：导出时间、版本、条数统计
config/
  config_file.ndjson
  config_layer_version.ndjson
  （+ 每个文件的原始内容，按 sha256 命名）
file-assets/
  file_asset.ndjson
delivery/
  change_order.ndjson
  change_order_item.ndjson
  delivery_config_artifact.ndjson
override-sets/
  *.ndjson
```

### 9.2 导出内容要求

| 要求 | 说明 |
|---|---|
| 完整版本链 | 不只当前 head，包含全部历史版本 |
| 审计引用 | 保留 `created_by` / `created_at`，便于追溯 |
| 内容寻址 | 原始内容按 sha256 存，避免重复 |
| 敏感值 | **原样导出**（这是迁移不是展示），但导出操作本身入审计 |
| 一致性 | 导出期间加只读锁，避免边导边改 |

### 9.3 只读保留

导出后**不删表**，保留只读查询能力：

- 开关关闭时，`GET` 类端点可选开放（由 `features.config-delivery.read-only-gateway` 控制，默认 `true`）
- 所有 `POST/PUT/DELETE` 一律 404
- 前端只显示"历史查看"入口

**为什么保留只读**：审计追溯需要。半年后查"这个配置当时是谁改的"仍要能查。

## 10. 验收

1. 导出包含完整版本链（不只有 head）
2. 导出内容按 sha256 去重
3. 导出期间并发写入被阻止或有明确快照语义
4. 导出操作入审计
5. 关闭状态下只读查询可用
6. 关闭状态下写操作一律 404
7. 导出格式能被 JM 侧无损导入（需 JM 侧配合验证）

---

# FR-286 分层边界文档化与入口收敛

## 11. 目标

让"这个功能该放哪"有标准答案，不再靠记忆。

## 12. 文档要求

### 12.1 `ARCHITECTURE.md` 增加「职责边界」章节

内容要点：

```
Beacon = 集群路由控制面
  唯一职责：回答"玩家该去哪个服"
  包含：拓扑权威 / 调度决策 / 跨服消息 / 健康 / agent 身份 / 审计 / 告警
  不含：配置下发（已迁出，见 JM）、业务语义（永不做）

JianManager = 基础设施 + 通道层 + 配置中心
  唯一职责：管理机器上的内容与进程
  包含：实例生命周期 / 文件 / 配置（真源）/ 制品 / 快照 / 业务通道
  不含：集群路由、业务语义

ServerProbe = 数据面中介
  唯一职责：插件与平台之间的路由
  不含：任何具体业务实现

业务台（独立）= 业务语义持有者
```

### 12.2 判定规则（给后续开发者）

> **一个问题就能判断**：如果这个功能需要知道「玩家/区服/路由」，放 Beacon；
> 如果需要知道「文件/进程/配置内容」，放 JM；
> 如果需要知道「业务规则（活动、经济、背包）」，放业务台。

### 12.3 `README.md` 更新

- 特性列表移除配置相关条目（或标注"可选，默认关闭"）
- 增加一段说明与 JM 的关系

## 13. 前端 IA 收敛

关闭配置能力后：

| 现状 | 收敛后 |
|---|---|
| 主导航含「配置」「交付」「资产」 | 全部隐藏 |
| 页面可直达 URL | 路由不注册，直接访问 404 |
| 打包产物含相关 chunk | 按需加载，关闭时不下载 |

## 14. 验收

1. 新读者读 `ARCHITECTURE.md` 能回答「配置该放哪」「消息该放哪」
2. 判定规则足以覆盖常见场景
3. README 不再把配置列为必备特性
4. 关闭配置后主导航无相关入口
5. 直接访问配置页 URL 返回 404 或明确提示

---

## 15. 待定

1. 开关关闭时，`read-only-gateway` 默认开还是关（倾向开，便于追溯）
2. 导出格式是否需要 JM 侧先定义好导入格式（建议 JM 侧 spec 先定）
3. 是否需要「开关关闭时禁用 agent 侧的 delivery 通道」——agent 是独立进程，需要它感知开关
4. 前端菜单收敛是按开关运行时判断还是构建期裁剪（推荐运行时）
