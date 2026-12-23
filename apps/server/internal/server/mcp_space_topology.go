package server

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func (r *MCPToolRegistry) registerSpaceTopology(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.topology.server.update", "按空间和服务器行主键修改展示名，不改变业务标识", r.spaceServerEdit)
	mcpAddManagementTool(r, srv, p, "beacon.topology.server.tags.set", "在指定空间按业务服务器名增改标签，保留未传键", r.spaceSetTags)
	mcpAddManagementTool(r, srv, p, "beacon.topology.server.tags.delete", "在指定空间按业务服务器名删除单个标签，未命中也幂等成功", r.spaceDeleteTag)
	mcpAddManagementTool(r, srv, p, "beacon.topology.server.enable-draining", "立即排空指定空间内服务器；取消需走独立审批工具", r.spaceStartDraining)
	mcpAddManagementTool(r, srv, p, "beacon.topology.namespace.resync-directory", "触发指定空间全部在线 BC 重同步目录，返回受理统计和有界命令摘要", r.spaceResyncNamespace)
	mcpAddManagementTool(r, srv, p, "beacon.topology.server.resync-directory", "按空间和服务器行主键触发单台 BC 重同步目录，返回受理命令号", r.spaceResyncServer)
	mcpAddManagementTool(r, srv, p, "beacon.topology.lobby-clusters.list", "按观察范围及就绪状态分页读取大厅池", r.spacePoolList(r.v2.ListLobbyClusters))
	mcpAddManagementTool(r, srv, p, "beacon.topology.shared-pools.list", "按观察范围及就绪状态分页读取共享游戏池", r.spacePoolList(r.v2.ListSharedPools))
	mcpAddManagementTool(r, srv, p, "beacon.topology.lobby-clusters.get", "在观察范围内查大厅摘要、按关键词和状态分页读取成员", r.spacePoolDetail(r.v2.GetLobbyCluster))
	mcpAddManagementTool(r, srv, p, "beacon.topology.shared-pools.get", "在观察范围内查共享游戏池摘要、按关键词和状态分页读取成员", r.spacePoolDetail(r.v2.GetSharedPool))
}

type mcpSpaceRow struct {
	mcpSpaceTarget
	ServerRowID uint `json:"serverRowId"`
}

type mcpSpaceServerEdit struct {
	mcpSpaceRow
	DisplayName string `json:"displayName"`
}

type mcpSpaceServer struct {
	mcpSpaceTarget
	ServerID string `json:"serverId"`
}

type mcpSpaceSetTags struct {
	mcpSpaceServer
	Tags map[string]string `json:"tags"`
}

type mcpSpaceDeleteTag struct {
	mcpSpaceServer
	Key string `json:"key"`
}

type mcpSpaceDrain struct {
	mcpSpaceServer
	Reason string `json:"reason"`
}

type mcpSpacePoolList struct {
	mcpPageInput
	Ready *bool `json:"ready,omitempty"`
}

type mcpSpacePoolDetail struct {
	mcpScopeInput
	ID             uint   `json:"id"`
	MemberPage     int    `json:"memberPage,omitempty"`
	MemberPageSize int    `json:"memberPageSize,omitempty"`
	Keyword        string `json:"keyword,omitempty"`
	Status         string `json:"status,omitempty"`
}

func (r *MCPToolRegistry) spaceServerEdit(_ context.Context, caller auth.Principal, in mcpSpaceServerEdit) (map[string]any, error) {
	id, _, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	row, err := r.v2.UpdateServerDisplayName(service.UpdateServerDisplayNameParams{ID: in.ServerRowID, NamespaceID: id, DisplayName: &in.DisplayName, Operator: caller.AuditRef(), ClientIP: "mcp"})
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespaceId": id, "serverRowId": row.ID, "serverId": row.ServerID, "displayName": row.DisplayName}, nil
}

func (r *MCPToolRegistry) spaceSetTags(_ context.Context, caller auth.Principal, in mcpSpaceSetTags) (map[string]any, error) {
	id, _, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	row, err := r.v2.SetServerTags(service.SetServerTagsParams{NamespaceID: id, ServerID: in.ServerID, Tags: in.Tags, Operator: caller.AuditRef(), ClientIP: "mcp"})
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespaceId": id, "serverRowId": row.ID, "serverId": row.ServerID, "updated": true, "tagCount": len(row.Tags)}, nil
}

func (r *MCPToolRegistry) spaceDeleteTag(_ context.Context, caller auth.Principal, in mcpSpaceDeleteTag) (map[string]any, error) {
	id, _, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	row, err := r.v2.DeleteServerTag(service.DeleteServerTagParams{NamespaceID: id, ServerID: in.ServerID, TagKey: in.Key, Operator: caller.AuditRef(), ClientIP: "mcp"})
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespaceId": id, "serverRowId": row.ID, "serverId": row.ServerID, "key": strings.TrimSpace(in.Key), "present": false, "tagCount": len(row.Tags)}, nil
}

func (r *MCPToolRegistry) spaceStartDraining(_ context.Context, caller auth.Principal, in mcpSpaceDrain) (map[string]any, error) {
	id, _, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, apperr.ErrInvalidParam
	}
	row, err := r.v2.SetServerDraining(service.SetServerDrainingParams{NamespaceID: id, ServerID: in.ServerID, Draining: true, Reason: in.Reason, Operator: caller.AuditRef(), ClientIP: "mcp"})
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespaceId": id, "serverRowId": row.ID, "serverId": row.ServerID, "draining": row.Draining}, nil
}

func spaceCommandView(id uint, cmd service.DirectoryResyncResult) map[string]any {
	return map[string]any{"namespaceId": id, "serverId": cmd.ServerID, "commandId": cmd.CommandID, "accepted": cmd.Accepted, "status": cmd.Status, "code": cmd.Code}
}

func (r *MCPToolRegistry) spaceResyncServer(_ context.Context, caller auth.Principal, in mcpSpaceRow) (map[string]any, error) {
	id, _, err := r.spaceTarget(in.mcpSpaceTarget)
	if err != nil {
		return nil, err
	}
	cmd, err := r.v2.RequestServerDirectoryResyncInNamespace(id, in.ServerRowID, caller.AuditRef(), "mcp")
	if err != nil {
		return nil, err
	}
	return spaceCommandView(id, cmd), nil
}

func (r *MCPToolRegistry) spaceResyncNamespace(_ context.Context, caller auth.Principal, in mcpSpaceTarget) (map[string]any, error) {
	id, _, err := r.spaceTarget(in)
	if err != nil {
		return nil, err
	}
	result, err := r.v2.RequestNamespaceDirectoryResync(id, caller.AuditRef(), "mcp")
	if err != nil {
		return nil, err
	}
	limit := min(len(result.Results), normalizedMCPPageSize(100))
	items := make([]map[string]any, 0, limit)
	for _, cmd := range result.Results[:limit] {
		items = append(items, spaceCommandView(id, cmd))
	}
	return map[string]any{"namespaceId": id, "requested": result.Requested, "accepted": result.Accepted, "rejected": result.Rejected, "results": items, "truncated": limit < len(result.Results)}, nil
}

// 只复用同一服务响应契约，查询函数在注册时固定，客户端不能选择后端操作。
func (r *MCPToolRegistry) spacePoolList(list func(service.ListLobbyClustersParams) (*service.LobbyClusterListView, error)) func(context.Context, auth.Principal, mcpSpacePoolList) (map[string]any, error) {
	return func(_ context.Context, _ auth.Principal, in mcpSpacePoolList) (map[string]any, error) {
		if err := spacePageCheck(in.Page, in.PageSize); err != nil {
			return nil, err
		}
		scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
		if err != nil {
			return nil, err
		}
		result, err := list(service.ListLobbyClustersParams{Scope: &scope, Ready: in.Ready, Page: in.Page, PageSize: normalizedMCPPageSize(in.PageSize)})
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": result.Items, "total": result.Total}, nil
	}
}

func (r *MCPToolRegistry) spacePoolDetail(get func(uint, service.LobbyClusterDetailParams) (*service.LobbyClusterDetailView, error)) func(context.Context, auth.Principal, mcpSpacePoolDetail) (map[string]any, error) {
	return func(_ context.Context, _ auth.Principal, in mcpSpacePoolDetail) (map[string]any, error) {
		if err := spacePageCheck(in.MemberPage, in.MemberPageSize); err != nil {
			return nil, err
		}
		scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
		if err != nil {
			return nil, err
		}
		if scope.Empty() {
			return nil, apperr.ErrInstanceNotFound
		}
		result, err := get(in.ID, service.LobbyClusterDetailParams{Scope: &scope, MemberPage: in.MemberPage, MemberPageSize: normalizedMCPPageSize(in.MemberPageSize), Keyword: in.Keyword, Status: in.Status})
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": result.ID, "namespaceId": result.NamespaceID, "summary": result.LobbyClusterSummaryView, "members": result.Members, "memberTotal": result.MemberTotal}, nil
	}
}
