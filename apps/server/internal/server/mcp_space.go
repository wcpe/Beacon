package server

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

var mcpSpaceCatalog = []mcpToolSpec{
	{Name: "beacon.metadata.envs.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.metadata.envs.create", RiskLevel: MCPRiskLow, AutomationOnly: true},
	{Name: "beacon.metadata.envs.update", RiskLevel: MCPRiskLow, AutomationOnly: true},
	{Name: "beacon.metadata.envs.delete", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.metadata.envs.set-namespaces", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.metadata.namespaces.create", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.metadata.namespaces.update", RiskLevel: MCPRiskLow, AutomationOnly: true},
	{Name: "beacon.trust.namespace.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.trust.namespace.revoke", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.lifecycle.namespace.impact", RiskLevel: MCPRiskLow},
	{Name: "beacon.lifecycle.server.impact", RiskLevel: MCPRiskLow},
	{Name: "beacon.topology.server.update", RiskLevel: MCPRiskLow, AutomationOnly: true},
	{Name: "beacon.topology.server.tags.set", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.topology.server.tags.delete", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.topology.server.enable-draining", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.topology.server.resync-directory", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.topology.namespace.resync-directory", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.topology.proxy-links.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.topology.proxy-links.set", RiskLevel: MCPRiskCritical, AutomationOnly: true, OperationKind: authz.OperationTopologyProxyLink},
	{Name: "beacon.topology.lobby-clusters.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.topology.lobby-clusters.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.topology.shared-pools.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.topology.shared-pools.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.scheduling.placement.get", RiskLevel: MCPRiskLow},
	{Name: "beacon.scheduling.drains.list", RiskLevel: MCPRiskLow},
	{Name: "beacon.scheduling.drains.set", RiskLevel: MCPRiskHigh, AutomationOnly: true},
	{Name: "beacon.scheduling.drains.remove", RiskLevel: MCPRiskHigh, AutomationOnly: true, OperationKind: authz.OperationTopologyDrainingDisable},
}

func (r *MCPToolRegistry) registerSpaceManagement(srv *mcp.Server, p auth.Principal) {
	if r.management.Env != nil {
		mcpAddManagementTool(r, srv, p, "beacon.metadata.envs.list", "分页查环境及映射版本；指定 id 可另按 memberPage/memberPageSize 查成员，不能把单页当全量", r.spaceEnvs)
		mcpAddManagementTool(r, srv, p, "beacon.metadata.envs.create", "创建展示分组，不改变空间隔离", r.spaceEnvCreate)
		mcpAddManagementTool(r, srv, p, "beacon.metadata.envs.update", "按主键更新环境展示名或说明，不修改编码", r.spaceEnvUpdate)
		mcpAddManagementTool(r, srv, p, "beacon.metadata.envs.delete", "按主键解散环境及其映射，保留全部命名空间", r.spaceEnvDelete)
		mcpAddManagementTool(r, srv, p, "beacon.metadata.envs.set-namespaces", "整体替换环境的完整空间集合，空数组解散映射；建议传 expectedVersion 防止覆盖并发编辑", r.spaceEnvMapping)
	}
	if r.v2 != nil && r.reads.scope != nil {
		r.registerSpaceNamespace(srv, p)
		r.registerSpaceTopology(srv, p)
		r.registerProxyLinks(srv, p)
		if r.management.Scheduling != nil {
			r.registerSpaceScheduling(srv, p)
		}
	}
	if r.management.Namespace != nil {
		mcpAddManagementTool(r, srv, p, "beacon.metadata.namespaces.create", "按兼容接口创建空间并配套大厅与共享池，不签发接入令牌；接入前须在管理台人工轮换并领取", r.spaceNamespaceCreate)
	}
}

// 目录不消费观察条件作为写入目标；环境成员只有在精确指定环境时才按页输出。
type mcpSpaceEnvList struct {
	ID             *uint  `json:"id,omitempty"`
	Keyword        string `json:"keyword,omitempty"`
	Page           int    `json:"page,omitempty"`
	PageSize       int    `json:"pageSize,omitempty"`
	MemberPage     int    `json:"memberPage,omitempty"`
	MemberPageSize int    `json:"memberPageSize,omitempty"`
}

type mcpSpaceCreate struct {
	Code        string `json:"code"`
	DisplayName string `json:"displayName,omitempty"`
}

type mcpSpaceEnvCreate struct {
	mcpSpaceCreate
	Description string `json:"description,omitempty"`
}

type mcpSpaceEnvEdit struct {
	ID          uint    `json:"id"`
	DisplayName *string `json:"displayName,omitempty"`
	Description *string `json:"description,omitempty"`
}

type mcpSpaceMapping struct {
	ID              uint    `json:"id"`
	NamespaceIDs    []uint  `json:"namespaceIds"`
	ExpectedVersion *string `json:"expectedVersion,omitempty"`
}

func (r *MCPToolRegistry) registerProxyLinks(srv *mcp.Server, p auth.Principal) {
	type query struct {
		SourceClusterID uint `json:"sourceClusterId"`
	}
	mcpAddManagementTool(r, srv, p, "beacon.topology.proxy-links.list", "按来源集群查看下游代理引用及已同步的来源入口", func(_ context.Context, _ auth.Principal, in query) (map[string]any, error) {
		rows, err := r.v2.ProxyLinkViews(in.SourceClusterID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": rows}, nil
	})
	if r.approvals == nil || p.Role != "automation" {
		return
	}
	type change struct {
		Change         service.ProxyLinkChange `json:"change"`
		Reason         string                  `json:"reason"`
		IdempotencyKey string                  `json:"idempotencyKey"`
	}
	mcpAddApprovalTool(r, srv, p, &mcp.Tool{Name: "beacon.topology.proxy-links.set", Description: "提审下游代理引用。目标为代理行 ID，仅限已授予 proxy_link 的方向；新建 expectedRevision=0，关闭用原地址键和版本。"}, func(_ context.Context, caller auth.Principal, in change) (*mcp.CallToolResult, map[string]any, error) {
		ticket, err := r.v2.RequestProxyLink(in.Change, in.Reason, in.IdempotencyKey, caller)
		if err != nil {
			return mcpRejectedResult()
		}
		return &mcp.CallToolResult{}, mcpApprovalTicketView(ticket), nil
	})
}

func spacePageCheck(page, size int) error {
	if page < 0 || page > 1_000_000 || size < 0 {
		return apperr.ErrInvalidParam
	}
	return nil
}

func spaceEnvView(env service.EnvView) map[string]any {
	return map[string]any{"id": env.ID, "code": env.Code, "displayName": env.DisplayName,
		"namespaceCount": env.NamespaceCount, "mappingVersion": env.MappingVersion, "updatedAt": env.UpdatedAt}
}

func (r *MCPToolRegistry) spaceEnvs(_ context.Context, _ auth.Principal, in mcpSpaceEnvList) (map[string]any, error) {
	if spacePageCheck(in.Page, in.PageSize) != nil || spacePageCheck(in.MemberPage, in.MemberPageSize) != nil ||
		(in.ID == nil && (in.MemberPage != 0 || in.MemberPageSize != 0)) {
		return nil, apperr.ErrInvalidParam
	}
	page, err := r.management.Env.ListPage(service.EnvListParams{ID: in.ID, Keyword: in.Keyword, Page: in.Page, PageSize: normalizedMCPPageSize(in.PageSize)})
	if err != nil {
		return nil, err
	}
	views := make([]map[string]any, 0, len(page.Items))
	for _, env := range page.Items {
		view := spaceEnvView(env)
		if in.ID != nil {
			start, end := mcpPageBounds(in.MemberPage, in.MemberPageSize, len(env.Namespaces))
			view["namespaces"] = env.Namespaces[start:end]
			view["membershipComplete"] = start == 0 && end == env.NamespaceCount
		}
		views = append(views, view)
	}
	return map[string]any{"items": views, "total": page.Total}, nil
}

func (r *MCPToolRegistry) spaceEnvCreate(_ context.Context, caller auth.Principal, in mcpSpaceEnvCreate) (map[string]any, error) {
	env, err := r.management.Env.CreateWithParams(service.CreateEnvParams{Code: in.Code, DisplayName: in.DisplayName, Description: in.Description, Operator: caller.AuditRef(), ClientIP: "mcp"})
	if err != nil {
		return nil, err
	}
	return spaceEnvView(*env), nil
}

func (r *MCPToolRegistry) spaceEnvUpdate(_ context.Context, caller auth.Principal, in mcpSpaceEnvEdit) (map[string]any, error) {
	if in.Description == nil && in.DisplayName == nil {
		return nil, apperr.ErrInvalidParam
	}
	env, err := r.management.Env.UpdateWithParams(in.ID, nil, nil, in.DisplayName, in.Description, caller.AuditRef(), "mcp")
	if err != nil {
		return nil, err
	}
	return spaceEnvView(*env), nil
}

func (r *MCPToolRegistry) spaceEnvDelete(_ context.Context, caller auth.Principal, in mcpTopologyDeleteInput) (map[string]any, error) {
	if err := r.management.Env.Delete(in.ID, caller.AuditRef(), "mcp"); err != nil {
		return nil, err
	}
	return map[string]any{"id": in.ID, "deleted": true}, nil
}

func (r *MCPToolRegistry) spaceEnvMapping(_ context.Context, caller auth.Principal, in mcpSpaceMapping) (map[string]any, error) {
	if in.NamespaceIDs == nil || (in.ExpectedVersion != nil && *in.ExpectedVersion == "") {
		return nil, apperr.ErrInvalidParam
	}
	params := service.SetNamespacesParams{ID: in.ID, NamespaceIDs: in.NamespaceIDs, Operator: caller.AuditRef(), ClientIP: "mcp"}
	if in.ExpectedVersion != nil {
		params.ExpectedVersion = *in.ExpectedVersion
	}
	env, err := r.management.Env.SetNamespacesWithParams(params)
	if err != nil {
		return nil, err
	}
	return spaceEnvView(*env), nil
}

func (r *MCPToolRegistry) spaceNamespaceCreate(_ context.Context, caller auth.Principal, in mcpSpaceCreate) (map[string]any, error) {
	code, name := strings.TrimSpace(in.Code), strings.TrimSpace(in.DisplayName)
	if code == "" || utf8.RuneCountInString(code) > 64 || utf8.RuneCountInString(name) > 128 {
		return nil, apperr.ErrInvalidParam
	}
	ns, err := r.management.Namespace.Create(code, name, caller.AuditRef(), "mcp")
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": ns.ID, "code": ns.Code, "displayName": ns.Name, "requiresTokenIssuance": true}, nil
}
