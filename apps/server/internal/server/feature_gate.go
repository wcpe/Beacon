package server

import (
	"strings"
	"sync/atomic"
)

// 功能开关门禁（FR-284，见 docs/specs/config-delivery-feature-gate/spec.md）。
//
// 分层定位（2026-10 定案）：Beacon 只做集群路由控制面（拓扑 / 调度 / 消息 / 健康 / 身份 / 审计 / 告警），
// 配置下发迁入 JianManager。但「只用 Beacon」的部署仍需自带配置能力，故不删代码、只按开关决定是否挂载。
//
// 本文件是「配置下发能力开关」的**唯一真源**：HTTP 路由挂载、MCP 工具发现与注册三处都读它。
// 为什么不分别传参：路由装配在 NewRouter，MCP 工具注册在 mcpAddTool（本包 78 处调用点），
// 两处若各持一份取值，一旦某处漏传就会形成「管理面已关、MCP 还能调」的半开状态——
// 而这类半开恰恰是安全评审里最难发现的那类。全局单一真源让这种漂移在结构上不可能发生。
//
// 与既有两处同类开关（auth.SetMCPApprovalDecide / auth.SetMCPProductionMode）形态一致：
// 进程启动时按配置写入一次，之后只读。**启动项、非热改**——运行期改配置不影响已装配的路由。

// configDeliveryRuntime 标记配置下发能力是否开启。
//
// 零值 = 关闭，与 config.ConfigDeliveryFeature.Enabled 的默认值（false）一致：
// 开关写错或忘记注入时，配置下发能力不出现、六项核心能力照常工作（fail-closed）；
// 反过来（忘注入而全开）才会出现「本应关闭的能力意外可达」。
var configDeliveryRuntime atomic.Bool

// SetConfigDeliveryFeature 设置配置下发能力开关（进程启动时按配置调用一次）。
func SetConfigDeliveryFeature(enabled bool) { configDeliveryRuntime.Store(enabled) }

// ConfigDeliveryFeatureEnabled 报告配置下发能力当前是否开启。
func ConfigDeliveryFeatureEnabled() bool { return configDeliveryRuntime.Load() }

// configDeliveryMCPToolPrefixes 是四组配置下发能力对应的 MCP 工具名前缀。
//
// 与 spec §5 的表格一一对应：
//   - beacon.config.*        配置中心
//   - beacon.files.*         文件树托管（v1 /admin/v1/files 的 MCP 对应面）
//   - beacon.assets.*        文件资产（清单索引 / 预览 / diff）
//   - beacon.delivery.*      交付变更单（含灰度编排与回滚）
//   - beacon.override-sets.* 覆盖集
//
// 用前缀而非逐条名单：新增同域工具时只要命名守约定就自动被开关覆盖，
// 不会出现「新工具漏挂开关、关了还能调」的缺口。
var configDeliveryMCPToolPrefixes = []string{
	"beacon.config.",
	"beacon.files.",
	"beacon.assets.",
	"beacon.delivery.",
	"beacon.override-sets.",
}

// isConfigDeliveryMCPTool 判定工具名是否属于配置下发能力（关闭时应从发现与注册两侧一并消失）。
func isConfigDeliveryMCPTool(name string) bool {
	for _, prefix := range configDeliveryMCPToolPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// configDeliveryReadOnlyRuntime 标记「关闭态只读网关」是否开启（FR-285，spec §9.3）。
//
// 只在 configDeliveryRuntime 为 false 时才有意义：能力整体开启时所有端点本来就在，
// 多一个「只读网关」概念只会让路由装配出现两条都能命中的路径。
//
// 零值 = 关闭，与 config.ConfigDeliveryFeature.ReadOnlyGateway 的默认值（true）**不一致**，
// 这是刻意的、且方向安全：忘记注入时读端点不出现（最多少一个历史查询入口），
// 而不是意外多出一批不该存在的读路径。
var configDeliveryReadOnlyRuntime atomic.Bool

// SetConfigDeliveryReadOnlyGateway 设置关闭态只读网关开关（进程启动时按配置调用一次）。
func SetConfigDeliveryReadOnlyGateway(enabled bool) { configDeliveryReadOnlyRuntime.Store(enabled) }

// ConfigDeliveryReadOnlyGatewayEnabled 报告关闭态只读网关是否开启。
func ConfigDeliveryReadOnlyGatewayEnabled() bool { return configDeliveryReadOnlyRuntime.Load() }

// configDeliveryReadOnlyActive 报告「当前是否处于关闭态 + 只读网关开启」。
//
// 单独成函数而不是让调用点各写一遍 `!enabled && readOnly`：这个组合的语义是
// 「配置能力不可写、但历史可查」，散落在多处判断时最容易被改错成 `!enabled || readOnly`，
// 而那会让能力开启时也走只读分支（写端点全丢）。
func configDeliveryReadOnlyActive() bool {
	return !ConfigDeliveryFeatureEnabled() && ConfigDeliveryReadOnlyGatewayEnabled()
}
