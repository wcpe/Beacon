package server

import (
	"context"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpAgentIdentityListInput struct {
	mcpPageInput
	Status  string `json:"status,omitempty"`
	Keyword string `json:"keyword,omitempty"`
}

type mcpAgentIdentityInput struct {
	mcpAgentNamespace
	IdentityID string `json:"identityId"`
}

type mcpAgentIdentityDetailInput struct {
	mcpAgentIdentityInput
	Page     int `json:"page,omitempty" jsonschema:"监听端点页码"`
	PageSize int `json:"pageSize,omitempty" jsonschema:"每页端点数量，上限 100"`
}

type mcpAgentTransitionInput struct {
	mcpAgentIdentityInput
	Reason string `json:"reason"`
}

type mcpAgentEndpointInput struct {
	mcpAgentTransitionInput
	EndpointID      uint   `json:"endpointId" jsonschema:"从身份详情取得的端点主键，不是序号"`
	Action          string `json:"action" jsonschema:"set 设置覆盖地址，clear 清除覆盖"`
	OverrideAddress string `json:"overrideAddress,omitempty" jsonschema:"仅 set 时必填，主机名或地址加端口"`
}

func (r *MCPToolRegistry) registerAgentIdentities(srv *mcp.Server, p auth.Principal) {
	mcpAddManagementTool(r, srv, p, "beacon.identity.agent.list", "按观测范围、状态及关键词分页查询 Agent 身份，不返回凭据和地址", r.agentIdentityList)
	mcpAddManagementTool(r, srv, p, "beacon.identity.agent.get", "查询身份、冲突候选和端点 ID，端点按页返回且隐藏地址", r.agentIdentityGet)
	mcpAddManagementTool(r, srv, p, "beacon.identity.agent.set-endpoint", "按身份和端点 ID 设置或清除可达地址覆盖，直接生效并审计", r.agentEndpointSet)
	mcpAddManagementTool(r, srv, p, "beacon.identity.agent.reject", "直接拒绝待确认的 Agent 身份，必填原因", r.agentTransition(r.v2.RejectAgentIdentity))
	mcpAddManagementTool(r, srv, p, "beacon.identity.agent.disable", "直接禁用已确认的 Agent 身份，必填原因", r.agentTransition(r.v2.DisableAgentIdentity))
}

func mcpAgentIdentityView(id *model.AgentIdentity) map[string]any {
	return map[string]any{
		"namespaceId": id.NamespaceID, "identityId": id.IdentityID, "serverId": string(id.ServerID),
		"kind": id.Kind, "status": id.Status, "bindingSource": id.BindingSource, "bindingClosed": id.AssetBindingClosedAt != nil,
		"statusChangedAt": id.StatusChangedAt, "boundAt": id.BoundAt, "pendingExpiresAt": id.PendingExpiresAt,
	}
}

func (r *MCPToolRegistry) agentIdentityList(_ context.Context, _ auth.Principal, in mcpAgentIdentityListInput) (map[string]any, error) {
	scope, err := r.agentListScope(in.mcpPageInput)
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(in.Keyword) > 128 || len(in.Status) > 16 {
		return nil, apperr.ErrInvalidParam
	}
	rows, total, err := r.v2.ListScopedAgentIdentities(scope, service.ListAgentIdentitiesParams{
		Status: in.Status, Keyword: in.Keyword, Page: normalizedMCPPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize),
	})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		items = append(items, mcpAgentIdentityView(&rows[i]))
	}
	return map[string]any{"items": items, "total": total}, nil
}

func (r *MCPToolRegistry) scopedAgentIdentity(in mcpAgentIdentityInput) (*model.AgentIdentity, *service.RezonePrefillView, error) {
	nsID, _, err := r.agentNamespace(in.mcpAgentNamespace)
	if err != nil {
		return nil, nil, err
	}
	id, target, err := r.v2.GetAgentIdentity(in.IdentityID)
	if err != nil {
		return nil, nil, err
	}
	if id.NamespaceID != nsID {
		return nil, nil, apperr.ErrInstanceNotFound
	}
	return id, target, nil
}

func (r *MCPToolRegistry) agentIdentityGet(_ context.Context, _ auth.Principal, in mcpAgentIdentityDetailInput) (map[string]any, error) {
	if err := mcpAgentPageCheck(in.Page, in.PageSize); err != nil {
		return nil, err
	}
	id, target, err := r.scopedAgentIdentity(in.mcpAgentIdentityInput)
	if err != nil {
		return nil, err
	}
	endpoints, total, err := r.v2.AgentEndpointRefs(id.ID, normalizedMCPPage(in.Page), normalizedMCPPageSize(in.PageSize))
	if err != nil {
		return nil, err
	}
	view := mcpAgentIdentityView(id)
	view["endpoints"], view["endpointTotal"] = endpoints, total
	if target != nil {
		view["rezoneTarget"] = map[string]any{"kind": target.TargetKind, "id": target.TargetID}
	}
	peers := service.ParseConflictPeers(id.ConflictPeers)
	// 正常启动号由 Agent 生成 UUID；旧数据可能含任意上报文本，不能原样回显。
	const maxPeers = 100
	candidates := make([]map[string]any, 0, min(len(peers), maxPeers))
	for _, peer := range peers {
		if len(candidates) == maxPeers {
			break
		}
		if len(peer.BootID) == 36 && uuid.Validate(peer.BootID) == nil {
			candidates = append(candidates, map[string]any{"bootId": peer.BootID, "lastSeenAt": peer.LastSeenAt})
		}
	}
	view["conflictPeers"], view["conflictPeerTotal"] = candidates, len(peers)
	return view, nil
}

func (r *MCPToolRegistry) writableAgentIdentity(in mcpAgentTransitionInput) (*model.AgentIdentity, error) {
	if err := mcpAgentReason(in.Reason); err != nil {
		return nil, err
	}
	id, _, err := r.scopedAgentIdentity(in.mcpAgentIdentityInput)
	if err != nil {
		return nil, err
	}
	if err := r.v2.CheckAgentTargetActive(id.NamespaceID, string(id.ServerID)); err != nil {
		return nil, err
	}
	return id, nil
}

type mcpAgentTransition func(string, service.IdentityTransitionParams) (*model.AgentIdentity, error)

func (r *MCPToolRegistry) agentTransition(apply mcpAgentTransition) func(context.Context, auth.Principal, mcpAgentTransitionInput) (map[string]any, error) {
	return func(_ context.Context, caller auth.Principal, in mcpAgentTransitionInput) (map[string]any, error) {
		id, err := r.writableAgentIdentity(in)
		if err != nil {
			return nil, err
		}
		changed, err := apply(id.IdentityID, service.IdentityTransitionParams{Operator: caller.AuditRef(), ClientIP: mcpClientIP, Reason: in.Reason})
		if err != nil {
			return nil, err
		}
		return mcpAgentIdentityView(changed), nil
	}
}

func (r *MCPToolRegistry) agentEndpointSet(ctx context.Context, caller auth.Principal, in mcpAgentEndpointInput) (map[string]any, error) {
	id, err := r.writableAgentIdentity(in.mcpAgentTransitionInput)
	if err != nil {
		return nil, err
	}
	p := service.AgentEndpointOverrideParams{Reason: in.Reason, Operator: caller.AuditRef(), ClientIP: mcpClientIP, TraceID: render.TraceID(ctx)}
	switch {
	case in.Action == "set" && in.OverrideAddress != "" && len(in.OverrideAddress) <= 320:
		p.OverrideAddress = &in.OverrideAddress
	case in.Action == "clear" && in.OverrideAddress == "":
		// 只有显式清除才允许向领域服务传空覆盖。
	default:
		return nil, apperr.ErrInvalidParam
	}
	ep, err := r.v2.SetAgentEndpointByID(id, in.EndpointID, p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"identityId": id.IdentityID, "namespaceId": id.NamespaceID, "endpointId": in.EndpointID,
		"active": ep.Active, "overridden": ep.OverrideAddress != nil, "source": ep.Source}, nil
}
