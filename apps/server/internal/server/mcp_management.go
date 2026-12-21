package server

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/redact"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// MCPManagementServices 只在启动时装配，复用管理面的领域服务，不向工具暴露路由或存储。
type MCPManagementServices struct {
	Inbox             *service.MCPObserveInbox
	AgentLog          *service.AgentLogService
	Namespace         *service.NamespaceService
	Env               *service.EnvService
	AgentSettings     *service.AgentSettingsService
	Instances         *service.InstanceService
	Scheduling        *service.SchedulingService
	Metrics           *service.MetricService
	Weights           *service.HealthWeightsService
	Archive           *service.ArchiveService
	System            *service.SystemService
	Observability     *service.ObservabilityService
	Invocations       *service.MCPInvocationService
	ConfigCenter      *service.ConfigCenterService
	Gray              *service.ConfigGrayService
	Effective         *service.EffectiveService
	Impact            *service.ImpactService
	FileEffective     *service.FileEffectiveService
	OverrideEffective *service.OverrideEffectiveService
	Reversible        *service.ReversibleOperationService
	AssetIndex        *service.AssetService
	FileSync          *service.FileSyncService
	ReverseFetch      *service.ReverseFetchTaskService
	IgnoreRules       *service.ReverseFetchIgnoreRuleService
}

// SetManagementServices 在启动完成前一次注入跨域工具的附加服务。
func (r *MCPToolRegistry) SetManagementServices(s MCPManagementServices) { r.management = s }

// mcpAddManagementTool 将各领域的固定类型输入与安全结果投影接到现有目录和审批链。
// 操作和调用主体均由注册处提供，不从客户端参数选择方法，也不以风险等级推测审批要求。
func mcpAddManagementTool[In any](r *MCPToolRegistry, srv *mcp.Server, p auth.Principal, name, description string,
	invoke func(context.Context, auth.Principal, In) (map[string]any, error),
) {
	spec, ok := mcpToolSpecByName(name)
	if !ok {
		mcpRecordUnregisteredAttempt(name)
		return
	}
	if p.Kind != auth.PrincipalKindMCP || !p.HasCapability(auth.CapabilityManagementRead) || spec.RequireApprovalDecide {
		return
	}
	if spec.AutomationOnly && (p.Role != model.MCPClientProfileAutomation || !p.HasCapability(auth.CapabilityManagementDirect)) {
		return
	}
	tool := &mcp.Tool{Name: name, Description: description}
	call := func(ctx context.Context, caller auth.Principal, in In) (*mcp.CallToolResult, map[string]any, error) {
		view, err := invoke(ctx, caller, in)
		if err != nil {
			var domain *apperr.Error
			if errors.As(err, &domain) {
				return mcpRejectedResultWithReason(redact.Desensitize(domain.Message))
			}
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, view, nil
	}
	if spec.OperationKind != "" {
		if spec.AutomationOnly && p.HasCapability(auth.CapabilityApprovalRequest) {
			mcpAddApprovalTool(r, srv, p, tool, call)
		}
		return
	}
	mcpAddTool(srv, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, map[string]any, error) {
		return call(ctx, p, in)
	})
}
