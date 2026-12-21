package server

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 目标必须由调用方明确给出；环境只能作为附加校验，不能拿首个映射推导命名空间。
type mcpSpaceTarget struct {
	NamespaceID string `json:"namespaceId" jsonschema:"命名空间数字主键的字符串形式"`
	EnvID       string `json:"envId,omitempty"`
}

func (r *MCPToolRegistry) spaceTarget(in mcpSpaceTarget) (uint, string, error) {
	if in.NamespaceID == "" || r.reads.scope == nil {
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

// 老工具允许省略空间，此时由领域服务拒绝重名服务器。显式无效值绝不能被当成省略。
func (r *MCPToolRegistry) optionalSpaceTarget(namespaceID *string) (uint, error) {
	if namespaceID == nil {
		return 0, nil
	}
	id, _, err := r.spaceTarget(mcpSpaceTarget{NamespaceID: *namespaceID})
	return id, err
}

type mcpSpaceNamespaceEdit struct {
	mcpSpaceTarget
	Code        *string `json:"code,omitempty"`
	DisplayName *string `json:"displayName,omitempty"`
	Description *string `json:"description,omitempty"`
}

type mcpSpaceTrustList struct {
	mcpPageInput
	FromNamespaceID *uint  `json:"fromNamespaceId,omitempty"`
	ToNamespaceID   *uint  `json:"toNamespaceId,omitempty"`
	Status          string `json:"status,omitempty"`
	Capability      string `json:"capability,omitempty"`
}

type mcpSpaceRevoke struct {
	ID     uint   `json:"id"`
	Reason string `json:"reason"`
}

type mcpSpaceImpact struct {
	mcpSpaceTarget
	Action string `json:"action" jsonschema:"archive、restore 或 permanent-delete"`
}

type mcpSpaceServerImpact struct {
	mcpSpaceImpact
	ServerRowID uint `json:"serverRowId"`
}

func (r *MCPToolRegistry) registerSpaceNamespace(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.metadata.namespaces.update", "按空间主键改展示名或说明，可附稳定编码核验，归档后拒写", r.spaceNamespaceEdit)
	mcpAddManagementTool(r, srv, p, "beacon.trust.namespace.list", "分页查单向信任，支持任一端、来源、目标、状态和能力，不返回备注正文", r.spaceTrusts)
	mcpAddManagementTool(r, srv, p, "beacon.trust.namespace.revoke", "按信任行主键立即收回单向信任，必须填写原因", r.spaceTrustRevoke)
	mcpAddManagementTool(r, srv, p, "beacon.lifecycle.namespace.impact", "预览命名空间归档、恢复或永久删除的影响，不执行变更", r.spaceNamespaceImpact)
	mcpAddManagementTool(r, srv, p, "beacon.lifecycle.server.impact", "按命名空间和服务器行主键预览归档、恢复或永久删除影响", r.spaceServerImpact)
}

func (r *MCPToolRegistry) spaceNamespaceEdit(_ context.Context, caller auth.Principal, in mcpSpaceNamespaceEdit) (map[string]any, error) {
	id, _, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	if in.DisplayName == nil && in.Description == nil {
		return nil, apperr.ErrInvalidParam
	}
	ns, err := r.v2.UpdateNamespace(service.UpdateDisplayResourceParams{ID: id, Code: in.Code, DisplayName: in.DisplayName, Description: in.Description, Operator: caller.AuditRef(), ClientIP: "mcp"})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": ns.ID, "code": ns.Code, "displayName": ns.Name, "updatedAt": ns.UpdatedAt}, nil
}

func (r *MCPToolRegistry) spaceTrusts(_ context.Context, _ auth.Principal, in mcpSpaceTrustList) (map[string]any, error) {
	if err := spacePageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	page, err := r.v2.ListNamespaceTrustsPage(service.NamespaceTrustListParams{Scope: &scope, FromNamespaceID: in.FromNamespaceID, ToNamespaceID: in.ToNamespaceID,
		Capability: in.Capability, Status: in.Status, Page: in.Page, PageSize: normalizedMCPPageSize(in.PageSize)})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(page.Items))
	for _, trust := range page.Items {
		items = append(items, map[string]any{
			"id": trust.ID, "fromNamespaceId": trust.FromNamespaceID, "toNamespaceId": trust.ToNamespaceID,
			"fromNamespaceName": trust.FromNamespaceName, "toNamespaceName": trust.ToNamespaceName,
			"capability": trust.Capability, "status": trust.Status, "grantedAt": trust.GrantedAt, "revokedAt": trust.RevokedAt,
		})
	}
	return map[string]any{"items": items, "total": page.Total}, nil
}

func (r *MCPToolRegistry) spaceTrustRevoke(_ context.Context, caller auth.Principal, in mcpSpaceRevoke) (map[string]any, error) {
	if err := r.v2.RevokeNamespaceTrust(in.ID, strings.TrimSpace(in.Reason), caller.AuditRef()); err != nil {
		return nil, err
	}
	return map[string]any{"id": in.ID, "status": model.NamespaceTrustStatusRevoked}, nil
}

func (r *MCPToolRegistry) spaceNamespaceImpact(_ context.Context, _ auth.Principal, in mcpSpaceImpact) (map[string]any, error) {
	id, _, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	impact, err := r.v2.GetNamespaceLifecycleImpact(id, in.Action)
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespaceId": id, "action": in.Action, "impact": impact}, nil
}

func (r *MCPToolRegistry) spaceServerImpact(_ context.Context, _ auth.Principal, in mcpSpaceServerImpact) (map[string]any, error) {
	id, _, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	if in.ServerRowID == 0 {
		return nil, apperr.ErrInvalidParam
	}
	impact, err := r.v2.ServerImpactInNamespace(id, in.ServerRowID, in.Action)
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespaceId": id, "serverRowId": in.ServerRowID, "action": in.Action, "impact": impact}, nil
}
