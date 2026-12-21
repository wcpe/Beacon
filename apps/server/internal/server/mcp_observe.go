package server

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 观测面复用已有摘要工具，额外提供受控详情、聚合与两项带强审计的直接操作。
var mcpObserveCatalog = []mcpToolSpec{
	{Name: "beacon.invocations.own.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.invocations.own.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.history.connections.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.history.connections.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.history.messages.stats", RiskLevel: MCPRiskLow},
	{Name: "beacon.history.messages.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.history.scheduling-decisions.summary", RiskLevel: MCPRiskLow},
	{Name: "beacon.history.scheduling-decisions.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.history.commands.analytics", RiskLevel: MCPRiskLow},
	{Name: "beacon.audit.events.analytics", RiskLevel: MCPRiskLow},
	{Name: "beacon.alerts.inbox.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.alerts.events.context", RiskLevel: MCPRiskLow},
	{Name: "beacon.alerts.events.set-level", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.metrics.legacy.summary", RiskLevel: MCPRiskLow},
	{Name: "beacon.metrics.legacy.trend", RiskLevel: MCPRiskLow},
	{Name: "beacon.metrics.health.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.metrics.health.snapshots", RiskLevel: MCPRiskLow},
	{Name: "beacon.metrics.health-weights.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.metrics.health-weights.update", RiskLevel: MCPRiskHigh, AutomationOnly: true},
}

func (r *MCPToolRegistry) registerObserveManagement(srv *mcp.Server, p auth.Principal) {
	if r.management.Invocations != nil {
		mcpAddManagementTool(r, srv, p, "beacon.invocations.own.list", "仅查询当前客户端自己的调用流水元数据，不返回参数、正文或来源地址", r.mcpOwnInvocations)
		mcpAddManagementTool(r, srv, p, "beacon.invocations.own.get", "仅查询当前客户端的单次调用及关联执行状态，不返回正文或凭据", r.mcpOwnInvocation)
	}
	if r.management.Weights != nil {
		mcpAddManagementTool(r, srv, p, "beacon.metrics.health-weights.get", "查询全局健康权重及分页版本历史", r.mcpHealthWeights)
		mcpAddManagementTool(r, srv, p, "beacon.metrics.health-weights.update", "完整替换全局健康权重并写入新版本和审计，下一轮计算生效", r.mcpUpdateHealthWeights)
	}
	if r.reads.scope == nil {
		return
	}
	if r.management.Inbox != nil {
		mcpAddManagementTool(r, srv, p, "beacon.alerts.inbox.list", "分页读取站内信的状态变化，不含地址或通知正文", r.mcpAlertInbox)
	}
	if r.alerts != nil {
		mcpAddManagementTool(r, srv, p, "beacon.alerts.events.context", "查询范围内告警关联的服务器状态和近期时间线", r.mcpAlertContext)
		mcpAddManagementTool(r, srv, p, "beacon.alerts.events.set-level", "调整范围内单条告警级别并写审计：info、warning 或 critical", r.mcpSetAlertLevel)
	}
	if r.management.Metrics != nil {
		mcpAddManagementTool(r, srv, p, "beacon.metrics.legacy.summary", "查询旧版实时负载汇总，服务器明细分页", r.mcpLegacySummary)
		mcpAddManagementTool(r, srv, p, "beacon.metrics.legacy.trend", "查询旧版采样趋势，window 为 1h、6h、24h 或指定时间范围", r.mcpLegacyTrend)
	}
	if r.reads.health != nil {
		mcpAddManagementTool(r, srv, p, "beacon.metrics.health.get", "查询单服健康分解，请指定唯一空间或使用 namespaceId:serverId", r.mcpHealthDetail)
		mcpAddManagementTool(r, srv, p, "beacon.metrics.health.snapshots", "分页查询单服健康快照，请指定唯一空间或使用 namespaceId:serverId", r.mcpHealthSnapshots)
	}
	if r.reads.connections != nil {
		mcpAddManagementTool(r, srv, p, "beacon.history.connections.list", "分页查询时间范围内的连接元数据，不返回玩家或地址", r.mcpConnections)
		mcpAddManagementTool(r, srv, p, "beacon.history.connections.get", "按连接标识查询会话状态和后端切换摘要", r.mcpConnectionDetail)
	}
	if r.reads.messages != nil {
		mcpAddManagementTool(r, srv, p, "beacon.history.messages.stats", "查询消息类型或链路聚合，groupBy 为 type 或 edge，默认近一小时", r.mcpMessageStats)
		mcpAddManagementTool(r, srv, p, "beacon.history.messages.get", "查询消息时序与关联记录，不含正文、玩家或原始节点信息", r.mcpMessageDetail)
	}
	if r.reads.scheduling != nil {
		mcpAddManagementTool(r, srv, p, "beacon.history.scheduling-decisions.summary", "查询调度成功率、失败原因和降级占比，窗口如 1h 或 24h", r.mcpSchedSummary)
		mcpAddManagementTool(r, srv, p, "beacon.history.scheduling-decisions.get", "按追踪号读取调度决策和分页候选排除摘要", r.mcpSchedDetail)
	}
	if r.reads.commands != nil {
		mcpAddManagementTool(r, srv, p, "beacon.history.commands.analytics", "聚合命令状态、类型、服务器与每日趋势，最长 92 天", r.mcpCommandAnalytics)
	}
	if r.reads.audits != nil {
		mcpAddManagementTool(r, srv, p, "beacon.audit.events.analytics", "聚合审计动作、结果和每日趋势，最长 92 天，不含详情", r.mcpAuditAnalytics)
	}
}

// 按已有工具的分页口径限制返回量，在乘页大小之前处理超大页码。
func mcpObservePage[T any](items []T, page, size int) []T {
	if page > len(items) {
		return []T{}
	}
	start, end := mcpPageBounds(page, size, len(items))
	return items[start:end]
}

type mcpOwnInvocationsInput struct {
	Tool       string `json:"tool,omitempty"`
	Result     string `json:"result,omitempty"`
	RiskLevel  string `json:"riskLevel,omitempty"`
	Reason     string `json:"reason,omitempty"`
	DangerOnly bool   `json:"dangerOnly,omitempty"`
	FromMs     int64  `json:"fromMs,omitempty"`
	ToMs       int64  `json:"toMs,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Cursor     int    `json:"cursor,omitempty"`
}

func (r *MCPToolRegistry) mcpOwnInvocations(_ context.Context, caller auth.Principal, in mcpOwnInvocationsInput) (map[string]any, error) {
	if caller.Kind != auth.PrincipalKindMCP || caller.ID == "" || in.Cursor < 0 || in.FromMs < 0 || in.ToMs < 0 {
		return nil, apperr.ErrInvalidParam
	}
	page, err := r.management.Invocations.List(service.MCPInvocationListParams{
		ClientID: caller.ID, ToolName: in.Tool, Result: in.Result, RiskLevel: in.RiskLevel, Reason: in.Reason,
		DangerOnly: in.DangerOnly, FromMs: in.FromMs, ToMs: in.ToMs, Cursor: in.Cursor, Limit: in.Limit,
	})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(page.Items))
	for _, row := range page.Items {
		// 即使数据库按不区分大小写的排序规则命中另一主体，也不返回其数据。
		if row.ClientID != caller.ID {
			return nil, apperr.ErrForbidden
		}
		items = append(items, mcpOwnInvocationView(row))
	}
	return map[string]any{"items": items, "nextCursor": page.NextCursor}, nil
}

type mcpOwnInvocationInput struct {
	InvocationID string `json:"invocationId"`
}

func (r *MCPToolRegistry) mcpOwnInvocation(_ context.Context, caller auth.Principal, in mcpOwnInvocationInput) (map[string]any, error) {
	if caller.Kind != auth.PrincipalKindMCP || caller.ID == "" || !caller.HasCapability(auth.CapabilityManagementRead) {
		return nil, apperr.ErrForbidden
	}
	detail, err := r.management.Invocations.DetailWithPrincipal(in.InvocationID, caller)
	if err != nil {
		return nil, err
	}
	if detail.Row.ClientID != caller.ID {
		return nil, apperr.ErrMCPInvocationNotFound
	}
	view := mcpOwnInvocationView(detail.Row)
	if detail.Approval != nil {
		view["executionStatus"], view["resultRef"] = detail.Approval.ExecutionStatus, detail.Approval.ResultRef
	}
	return view, nil
}

func mcpOwnInvocationView(row model.MCPInvocation) map[string]any {
	return map[string]any{
		"invocationId": row.InvocationID, "toolName": row.ToolName, "riskLevel": row.RiskLevel,
		"result": row.Result, "reason": row.Reason, "durationMs": row.DurationMs, "createdAt": row.CreatedAt,
		"traceId": row.TraceID, "approvalRequestId": row.ApprovalRequestID, "executionPolicy": row.ExecutionPolicy,
	}
}
