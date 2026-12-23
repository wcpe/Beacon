package server

import (
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

var mcpAgentCatalog = []mcpToolSpec{
	{Name: "beacon.identity.agent.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.identity.agent.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.identity.agent.reject", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.identity.agent.disable", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.identity.agent.set-endpoint", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.agent.instances.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.agent.instances.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.agent.instances.config-timeline", RiskLevel: MCPRiskLow},
	{Name: "beacon.agent.offline.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.agent.instances.offline", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.agent.instances.online", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.agent.settings.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.agent.settings.update", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	// 命令白名单能扩大重载权限，生产部署不开放危险批次入口。
	{Name: "beacon.agent.settings.update-dangerous", RiskLevel: MCPRiskCritical, AutomationOnly: true, OperationKind: authz.OperationAgentSettingsDangerous},
	{Name: "beacon.agent.commands.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.agent.logs.get", RiskLevel: MCPRiskLow},
	// 下发诊断命令及消费一次性结果有副作用；保留内容服务的专项审计而不重启旧审批流程。
	{Name: "beacon.agent.logs.request", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.agent.browse.request", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.agent.browse.consume", RiskLevel: MCPRiskHigh, AutomationOnly: true},
}

func (r *MCPToolRegistry) registerAgentManagement(srv *mcp.Server, p auth.Principal) {
	if r.reads.scope == nil {
		return
	}
	if r.v2 != nil {
		r.registerAgentIdentities(srv, p)
	}
	if r.management.AgentSettings != nil {
		r.registerAgentSettings(srv, p)
	}
	if r.management.Instances != nil {
		r.registerAgentInstances(srv, p)
	}
	if r.management.Effective != nil {
		mcpAddManagementTool(r, srv, p, "beacon.agent.instances.config-timeline", "分页查看指定实例覆盖链的配置版本时间线，不返回配置内容或备注", r.agentConfigTimeline)
	}
	r.registerAgentDiagnostics(srv, p)
}

// 所有单目标操作显式携带命名空间主键，不能从环境的第一个映射或裸实例名推测目标。
type mcpAgentNamespace struct {
	EnvID       string `json:"envId,omitempty"`
	NamespaceID string `json:"namespaceId" jsonschema:"命名空间数值主键的字符串形式，不是空间编码"`
}

type mcpAgentTarget struct {
	mcpAgentNamespace
	ServerID string `json:"serverId"`
}

func (r *MCPToolRegistry) agentNamespace(in mcpAgentNamespace) (uint, string, error) {
	if in.NamespaceID == "" {
		return 0, "", apperr.ErrInvalidObservationScope
	}
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return 0, "", err
	}
	if len(scope.NamespaceIDs) != 1 || len(scope.NamespaceCodes) != 1 || scope.NamespaceCodes[0] == "" {
		return 0, "", apperr.ErrObservationScopeStale
	}
	return scope.NamespaceIDs[0], scope.NamespaceCodes[0], nil
}

func (r *MCPToolRegistry) agentTarget(in mcpAgentTarget) (uint, string, error) {
	if in.ServerID == "" || in.ServerID != strings.TrimSpace(in.ServerID) || utf8.RuneCountInString(in.ServerID) > 128 {
		return 0, "", apperr.ErrInvalidParam
	}
	return r.agentNamespace(in.mcpAgentNamespace)
}

func (r *MCPToolRegistry) agentListScope(in mcpPageInput) (service.ObservationScope, error) {
	if err := mcpAgentPageCheck(in.Page, in.PageSize); err != nil {
		return service.ObservationScope{}, err
	}
	return r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
}

func mcpAgentPageCheck(page, size int) error {
	// 页大小由公共分页器限制到 100，另给页码设上限以防计算偏移溢出。
	if page < 0 || page > 1_000_000 || size < 0 {
		return apperr.ErrInvalidParam
	}
	return nil
}

func mcpAgentReason(reason string) error {
	if strings.TrimSpace(reason) == "" || utf8.RuneCountInString(reason) > 512 {
		return apperr.New(400, "INVALID_REASON", "请填写不超过 512 字的操作原因")
	}
	return nil
}
