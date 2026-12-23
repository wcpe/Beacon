package server

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
)

// 旧版调度维护标记与第二版服务器排空列是两套不同事实，不能互相冒充已经生效。
func (r *MCPToolRegistry) registerSpaceScheduling(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.scheduling.placement.get", "按空间和小区读取旧版调度候选，按推荐顺序分页，不返回网络地址", r.spacePlacement)
	mcpAddManagementTool(r, srv, p, "beacon.scheduling.drains.list", "按观察范围分页列出旧版调度排空标记，不含原因正文", r.spaceDrains)
	mcpAddManagementTool(r, srv, p, "beacon.scheduling.drains.set", "为指定空间的服务器设置旧版排空标记，立即生效", r.spaceDrain)
	mcpAddManagementTool(r, srv, p, "beacon.scheduling.drains.remove", "申请取消旧版排空标记，返回审批号及当前状态", r.spaceUndrain)
}

type mcpSpacePlacement struct {
	mcpSpaceTarget
	Group    string `json:"group,omitempty"`
	Zone     string `json:"zone"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"pageSize,omitempty"`
}

type mcpSpaceUndrain struct {
	mcpSpaceDrain
	IdempotencyKey string `json:"idempotencyKey"`
}

func (r *MCPToolRegistry) spacePlacement(_ context.Context, _ auth.Principal, in mcpSpacePlacement) (map[string]any, error) {
	if err := spacePageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	id, code, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	rows, err := r.management.Scheduling.Placement(code, in.Group, in.Zone)
	if err != nil {
		return nil, err
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(rows))
	items := make([]map[string]any, 0, end-start)
	for _, row := range rows[start:end] {
		items = append(items, map[string]any{"serverId": row.ServerID, "weight": row.Weight, "capacity": row.Capacity, "drained": row.Drained})
	}
	return map[string]any{"namespaceId": id, "candidates": items, "total": len(rows)}, nil
}

func (r *MCPToolRegistry) spaceDrains(_ context.Context, _ auth.Principal, in mcpPageInput) (map[string]any, error) {
	if err := spacePageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	rows, total, err := r.management.Scheduling.ListDrainsPage(scope, in.Page, normalizedMCPPageSize(in.PageSize))
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{"namespace": row.NamespaceCode, "serverId": row.ServerID, "updatedAt": row.UpdatedAt})
	}
	return map[string]any{"items": items, "total": total}, nil
}

func (r *MCPToolRegistry) spaceDrainTarget(in mcpSpaceDrain) (string, error) {
	if strings.TrimSpace(in.Reason) == "" {
		return "", apperr.ErrInvalidParam
	}
	id, code, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return "", err
	}
	if err := r.v2.ValidateManagementServer(id, in.ServerID); err != nil {
		return "", err
	}
	return code, nil
}

func (r *MCPToolRegistry) spaceDrain(_ context.Context, caller auth.Principal, in mcpSpaceDrain) (map[string]any, error) {
	code, err := r.spaceDrainTarget(in)
	if err != nil {
		return nil, err
	}
	row, err := r.management.Scheduling.Drain(code, in.ServerID, in.Reason, caller.AuditRef(), "mcp")
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespace": row.NamespaceCode, "serverId": row.ServerID, "drained": true}, nil
}

func (r *MCPToolRegistry) spaceUndrain(_ context.Context, caller auth.Principal, in mcpSpaceUndrain) (map[string]any, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return nil, apperr.ErrInvalidParam
	}
	code, err := r.spaceDrainTarget(in.mcpSpaceDrain)
	if err != nil {
		return nil, err
	}
	ticket, err := r.v2.RequestLegacyUndrain(code, in.ServerID, in.Reason, caller.AuditRef(), "mcp", in.IdempotencyKey, caller)
	if err != nil {
		return nil, err
	}
	return mcpApprovalTicketView(ticket), nil
}
