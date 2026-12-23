package server

import (
	"context"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpAgentInstancesInput struct {
	mcpPageInput
	Group  string `json:"group,omitempty"`
	Zone   string `json:"zone,omitempty"`
	Role   string `json:"role,omitempty"`
	Status string `json:"status,omitempty"`
}

type mcpAgentOfflineInput struct {
	mcpAgentTarget
	Reason string `json:"reason"`
}

type mcpAgentTimelineInput struct {
	mcpAgentTarget
	Group    string `json:"group,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"pageSize,omitempty"`
}

func (r *MCPToolRegistry) registerAgentInstances(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.agent.instances.list", "按观测范围与标签分页列出已注册实例，不含地址和自定义数据", r.agentInstancesList)
	mcpAddManagementTool(r, srv, p, "beacon.agent.instances.get", "读取指定实例运行状态、心跳和容量摘要", r.agentInstanceGet)
	mcpAddManagementTool(r, srv, p, "beacon.agent.offline.list", "分页列出观测范围内的主动下线标记，不返回自由文本原因", r.agentOfflineList)
	if r.v2 != nil {
		mcpAddManagementTool(r, srv, p, "beacon.agent.instances.offline", "主动下线并拒绝该实例重新注册，必填原因，直接执行并审计", r.agentInstanceOffline)
		mcpAddManagementTool(r, srv, p, "beacon.agent.instances.online", "取消主动下线并允许重新注册，不表示实例已在线", r.agentInstanceOnline)
	}
}

func mcpAgentInstanceView(inst *runtime.Instance) map[string]any {
	return map[string]any{
		"namespace": inst.Namespace, "serverId": inst.ServerID, "role": inst.Role,
		"group": inst.ResolvedGroup, "zone": inst.ResolvedZone, "assigned": inst.Assigned,
		"status": inst.Status, "capacity": inst.Capacity, "weight": inst.Weight,
		"playerCount": inst.PlayerCount, "tps": inst.TPS, "backendCount": len(inst.Backends),
		"lastHeartbeat": inst.LastHeartbeat, "registeredAt": inst.RegisteredAt,
	}
}

// 列表服务用空编码表示全量；合法空映射必须保持为空，不能把它和省略范围混淆。
func mcpAgentListNamespaces(scope service.ObservationScope) []string {
	if scope.All {
		return []string{""}
	}
	return scope.NamespaceCodes
}

func (r *MCPToolRegistry) agentInstancesList(_ context.Context, _ auth.Principal, in mcpAgentInstancesInput) (map[string]any, error) {
	scope, err := r.agentListScope(in.mcpPageInput)
	if err != nil {
		return nil, err
	}
	var rows []*runtime.Instance
	for _, namespace := range mcpAgentListNamespaces(scope) {
		rows = append(rows, r.management.Instances.List(runtime.Filter{
			Namespace: namespace, Role: in.Role, Status: in.Status, Zone: in.Zone, Group: in.Group,
		})...)
	}
	// 内存注册表按映射遍历；先稳定排序再分页，避免重复或漏行。
	slices.SortFunc(rows, func(a, b *runtime.Instance) int {
		if a.Namespace != b.Namespace {
			return strings.Compare(a.Namespace, b.Namespace)
		}
		return strings.Compare(a.ServerID, b.ServerID)
	})
	start, end := mcpPageBounds(in.Page, in.PageSize, len(rows))
	items := make([]map[string]any, 0, end-start)
	for _, row := range rows[start:end] {
		items = append(items, mcpAgentInstanceView(row))
	}
	return map[string]any{"items": items, "total": len(rows)}, nil
}

func (r *MCPToolRegistry) agentInstanceGet(_ context.Context, _ auth.Principal, in mcpAgentTarget) (map[string]any, error) {
	_, ns, err := r.agentTarget(in)
	if err != nil {
		return nil, err
	}
	inst, err := r.management.Instances.Get(ns, in.ServerID)
	if err != nil {
		return nil, err
	}
	view := mcpAgentInstanceView(inst)
	view["zoneDefaultEntry"] = r.management.Instances.DefaultEntrySet(ns)[in.ServerID]
	view["lobbyClusterMember"] = r.management.Instances.LobbyClusterMemberSet(ns)[in.ServerID]
	return view, nil
}

func (r *MCPToolRegistry) agentOfflineList(_ context.Context, _ auth.Principal, in mcpPageInput) (map[string]any, error) {
	scope, err := r.agentListScope(in)
	if err != nil {
		return nil, err
	}
	var rows []model.ServerOffline
	for _, namespace := range mcpAgentListNamespaces(scope) {
		markers, err := r.management.Instances.ListOffline(namespace)
		if err != nil {
			return nil, err
		}
		rows = append(rows, markers...)
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(rows))
	items := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		row := &rows[i]
		items = append(items, map[string]any{"namespace": row.NamespaceCode, "serverId": row.ServerID, "offline": true, "updatedAt": row.UpdatedAt})
	}
	return map[string]any{"items": items, "total": len(rows)}, nil
}

func (r *MCPToolRegistry) agentInstanceOffline(_ context.Context, caller auth.Principal, in mcpAgentOfflineInput) (map[string]any, error) {
	if err := mcpAgentReason(in.Reason); err != nil {
		return nil, err
	}
	return r.changeAgentOffline(caller, in.mcpAgentTarget, true, in.Reason)
}

func (r *MCPToolRegistry) agentInstanceOnline(_ context.Context, caller auth.Principal, in mcpAgentTarget) (map[string]any, error) {
	return r.changeAgentOffline(caller, in, false, "")
}

func (r *MCPToolRegistry) changeAgentOffline(caller auth.Principal, in mcpAgentTarget, offline bool, reason string) (map[string]any, error) {
	nsID, ns, err := r.agentTarget(in)
	if err != nil {
		return nil, err
	}
	if err := r.v2.CheckAgentTargetActive(nsID, in.ServerID); err != nil {
		return nil, err
	}
	if offline {
		err = r.management.Instances.Offline(ns, in.ServerID, reason, caller.AuditRef(), mcpClientIP)
	} else {
		err = r.management.Instances.Online(ns, in.ServerID, caller.AuditRef(), mcpClientIP)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "offline": offline}, nil
}

func (r *MCPToolRegistry) agentConfigTimeline(_ context.Context, _ auth.Principal, in mcpAgentTimelineInput) (map[string]any, error) {
	if err := mcpAgentPageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	_, ns, err := r.agentTarget(in.mcpAgentTarget)
	if err != nil {
		return nil, err
	}
	timeline, err := r.management.Effective.ConfigTimeline(ns, in.ServerID, in.Group)
	if err != nil {
		return nil, err
	}
	start, end := mcpPageBounds(in.Page, in.PageSize, len(timeline.Entries))
	items := make([]map[string]any, 0, end-start)
	for i := start; i < end; i++ {
		entry := &timeline.Entries[i]
		items = append(items, map[string]any{"configItemId": entry.ConfigItemID, "dataId": entry.DataID,
			"scopeLevel": entry.ScopeLevel, "scopeTarget": entry.ScopeTarget, "version": entry.Version, "createdAt": entry.CreatedAt})
	}
	return map[string]any{"namespace": ns, "serverId": in.ServerID, "group": timeline.Group, "zone": timeline.Zone, "items": items, "total": len(timeline.Entries)}, nil
}
