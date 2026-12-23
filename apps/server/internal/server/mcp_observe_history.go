package server

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/redact"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 热查询保留原来的整数游标；冷查询另传不透明游标，不能将解析失败的令牌退回第一页。
type mcpHistoryWindow struct {
	mcpScopeInput
	ServerID          string `json:"serverId,omitempty"`
	ServerNamespaceID uint   `json:"serverNamespaceId,omitempty"`
	Status            string `json:"status,omitempty"`
	FromMs            int64  `json:"fromMs,omitempty"`
	ToMs              int64  `json:"toMs,omitempty"`
	Cursor            int    `json:"cursor,omitempty"`
	Limit             int    `json:"limit,omitempty"`
	IncludeArchived   bool   `json:"includeArchived,omitempty"`
	ColdCursor        string `json:"coldCursor,omitempty"`
}

func (r *MCPToolRegistry) mcpHistoryWindowValid(in mcpHistoryWindow, scope service.ObservationScope) bool {
	if in.ServerNamespaceID != 0 && (in.ServerID == "" || !scope.Contains(in.ServerNamespaceID)) {
		return false
	}
	if in.IncludeArchived {
		return in.Cursor == 0 && r.mcpObserveColdRange(in.FromMs, in.ToMs)
	}
	return in.ColdCursor == "" && in.Cursor >= 0
}

type mcpConnectionsInput struct {
	mcpHistoryWindow
	CloseKind string `json:"closeKind,omitempty"`
}

type mcpConnectionDetailInput struct {
	mcpScopeInput
	ConnID string `json:"connId"`
}

func (r *MCPToolRegistry) mcpConnections(_ context.Context, _ auth.Principal, in mcpConnectionsInput) (map[string]any, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	if !r.mcpHistoryWindowValid(in.mcpHistoryWindow, scope) || !model.IsValidConnCloseKind(in.CloseKind) ||
		(in.Status != "" && in.Status != model.ConnStatusOpen && in.Status != model.ConnStatusClosed) {
		return nil, apperr.ErrInvalidParam
	}
	page, err := r.reads.connections.List(service.ListConnectionsParams{
		NamespaceIDs: scope.NamespaceIDs, Scoped: !scope.All, ServerID: in.ServerID, ServerNamespaceID: in.ServerNamespaceID,
		Status: in.Status, CloseKind: in.CloseKind, FromMs: in.FromMs, ToMs: in.ToMs, Cursor: in.Cursor,
		Limit: in.Limit, IncludeArchived: in.IncludeArchived, ColdCursor: in.ColdCursor,
	})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(page.Items))
	for _, row := range page.Items {
		items = append(items, mcpConnectionView(row))
	}
	return map[string]any{"items": items, "nextCursor": page.NextCursor, "includeArchived": in.IncludeArchived}, nil
}

func (r *MCPToolRegistry) mcpConnectionDetail(_ context.Context, _ auth.Principal, in mcpConnectionDetailInput) (map[string]any, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	item, err := r.reads.connections.DetailInScope(in.ConnID, scope)
	if err != nil {
		return nil, err
	}
	return mcpConnectionView(item), nil
}

func mcpConnectionView(item model.ConnDetail) map[string]any {
	return map[string]any{
		"connId": item.ConnID, "namespaceId": item.NamespaceID, "proxyServerId": item.ProxyServerID,
		"protocolVersion": item.ProtocolVersion, "openedAt": item.OpenedAt, "closedAt": item.ClosedAt,
		"durationMs": item.DurationMs, "status": item.Status, "closeKind": item.CloseKind,
		"firstBackendServerId": item.FirstBackendServerID, "lastBackendServerId": item.LastBackendServerID,
		"backendSwitchCount": item.BackendSwitchCount,
	}
}

func (r *MCPToolRegistry) mcpMessagePage(in mcpMessageHistoryInput, scope service.ObservationScope) (service.MsgPage, error) {
	if !r.mcpHistoryWindowValid(in.mcpHistoryWindow, scope) || (in.TargetKind != "" && !model.IsValidMsgTargetKind(in.TargetKind)) {
		return service.MsgPage{}, apperr.ErrInvalidParam
	}
	if in.CorrelationID != "" {
		// 关联直查绕过普通范围查询，只允许明确的直查参数；在投影前逐条核对请求和响应的归属。
		if len(in.CorrelationID) > 36 || in.IncludeArchived || in.ServerID != "" || in.Status != "" || in.TargetKind != "" || in.MsgType != "" || in.CrossNamespace != nil || in.FromMs != 0 || in.ToMs != 0 || in.Cursor != 0 {
			return service.MsgPage{}, apperr.ErrInvalidParam
		}
		page, err := r.reads.messages.List(service.ListMessagesParams{CorrelationID: in.CorrelationID})
		if err != nil {
			return service.MsgPage{}, err
		}
		page.Items = slices.DeleteFunc(page.Items, func(row model.MsgTrace) bool { return !scope.Contains(row.NamespaceID) })
		page.Items = mcpObservePage(page.Items, 1, in.Limit)
		return page, nil
	}
	return r.reads.messages.List(service.ListMessagesParams{
		ServerID: in.ServerID, ServerNamespaceID: in.ServerNamespaceID, NamespaceIDs: scope.NamespaceIDs, Scoped: !scope.All,
		FromMs: in.FromMs, ToMs: in.ToMs, Cursor: in.Cursor, Limit: in.Limit, Status: in.Status, MsgType: in.MsgType,
		TargetKind: in.TargetKind, CrossNamespace: in.CrossNamespace, IncludeArchived: in.IncludeArchived, ColdCursor: in.ColdCursor,
	})
}

func mcpObserveMessage(item model.MsgTrace) map[string]any {
	return map[string]any{
		"messageId": item.MessageID, "namespaceId": item.NamespaceID, "sourceServerId": item.SourceServerID,
		"msgType": item.MsgType, "targetKind": item.TargetKind, "targetServerId": item.TargetServerID,
		"resolvedServerId": item.ResolvedServerID, "status": item.Status, "failReason": redact.Desensitize(item.FailReason),
		"createdAt": item.CreatedAt.UTC().Format(time.RFC3339), "durationMs": item.DurationMs,
		"payloadSize": item.PayloadSize, "payloadStored": item.PayloadStored, "hopCount": item.HopCount,
		"dispatchedAt": item.DispatchedAt, "deliveredAt": item.DeliveredAt, "crossNamespace": item.CrossNamespace,
		"targetZone": item.TargetZone, "fanoutTotal": item.FanoutTotal, "deliveredCount": item.DeliveredCount,
		"failedCount": item.FailedCount, "expiredCount": item.ExpiredCount,
	}
}

type mcpMessageDetailInput struct {
	mcpScopeInput
	MessageID string `json:"messageId"`
}

// 链路只给顺序、事件与耗时，绝不透出内部节点、原始报错或消息正文。
type mcpMessageHop struct {
	Seq    int    `json:"seq"`
	Event  string `json:"event"`
	At     string `json:"at"`
	CostMs int64  `json:"costMs"`
}

func (r *MCPToolRegistry) mcpMessageDetail(_ context.Context, _ auth.Principal, in mcpMessageDetailInput) (map[string]any, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	data, err := r.reads.messages.DetailInScope(in.MessageID, scope)
	if err != nil {
		return nil, err
	}
	out := mcpObserveMessage(data.Trace)
	var hops []mcpMessageHop
	if json.Unmarshal([]byte(data.Trace.Hops), &hops) == nil && len(hops) > 0 {
		out["hops"] = mcpObservePage(hops, 1, 100)
	}
	if other := data.Correlated; other != nil && scope.Contains(other.NamespaceID) {
		out["correlated"] = map[string]any{"messageId": other.MessageID, "msgType": other.MsgType, "status": other.Status}
	}
	return out, nil
}

type mcpMessageStatsInput struct {
	mcpPageInput
	GroupBy string `json:"groupBy,omitempty"`
	FromMs  int64  `json:"fromMs,omitempty"`
	ToMs    int64  `json:"toMs,omitempty"`
}

func (r *MCPToolRegistry) mcpMessageStats(_ context.Context, _ auth.Principal, in mcpMessageStatsInput) (map[string]any, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	if in.ToMs == 0 {
		in.ToMs = time.Now().UnixMilli()
	}
	if in.FromMs == 0 {
		in.FromMs = in.ToMs - time.Hour.Milliseconds()
	}
	if in.FromMs <= 0 || in.FromMs > in.ToMs || in.ToMs-in.FromMs > (7*24*time.Hour).Milliseconds() ||
		(in.GroupBy != "" && in.GroupBy != "type" && in.GroupBy != "edge") {
		return nil, apperr.ErrInvalidParam
	}
	stats, err := r.reads.messages.Stats(service.MessageStatsParams{
		GroupBy: in.GroupBy, FromMs: in.FromMs, ToMs: in.ToMs, NamespaceIDs: scope.NamespaceIDs, Scoped: !scope.All,
	})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0)
	if stats.GroupBy == "type" {
		for _, row := range mcpObservePage(stats.Types, in.Page, in.PageSize) {
			items = append(items, map[string]any{"msgType": row.MsgType, "total": row.Total, "failed": row.Failed})
		}
		return map[string]any{"types": items, "total": len(stats.Types)}, nil
	}
	for _, row := range mcpObservePage(stats.Edges, in.Page, in.PageSize) {
		reasons := make([]map[string]any, 0, len(row.TopFailReasons))
		for _, entry := range row.TopFailReasons {
			reasons = append(reasons, map[string]any{"reason": redact.Desensitize(entry.Reason), "count": entry.Count})
		}
		items = append(items, map[string]any{
			"sourceServerId": row.SourceServerID, "resolvedServerId": row.ResolvedServerID, "total": row.Total,
			"failed": row.Failed, "expired": row.Expired, "failRatePercent": row.FailRatePercent,
			"p95DurationMs": row.P95DurationMs, "sampleMessageIds": row.SampleMessageIDs, "topFailReasons": reasons,
		})
	}
	return map[string]any{"edges": items, "total": len(stats.Edges)}, nil
}
