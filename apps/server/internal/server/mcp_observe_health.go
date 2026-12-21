package server

import (
	"context"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

type mcpObservePageInput struct {
	Page     int `json:"page,omitempty"`
	PageSize int `json:"pageSize,omitempty"`
}

type mcpHealthWeightsInput struct {
	Config service.HealthWeightsConfig `json:"config"`
}

func (r *MCPToolRegistry) mcpHealthWeights(_ context.Context, _ auth.Principal, in mcpObservePageInput) (map[string]any, error) {
	if in.Page < 0 || in.PageSize < 0 {
		return nil, apperr.ErrInvalidParam
	}
	view, err := r.management.Weights.Overview()
	if err != nil {
		return nil, err
	}
	return map[string]any{"current": view.Current, "history": mcpObservePage(view.History, in.Page, in.PageSize), "total": len(view.History)}, nil
}

func (r *MCPToolRegistry) mcpUpdateHealthWeights(_ context.Context, caller auth.Principal, in mcpHealthWeightsInput) (map[string]any, error) {
	if err := r.management.Weights.Update(in.Config, caller.AuditRef(), mcpClientIP); err != nil {
		return nil, err
	}
	current := r.management.Weights.Current()
	return map[string]any{"rev": current.Rev, "config": current.Config}, nil
}

func (r *MCPToolRegistry) mcpAlertInbox(_ context.Context, _ auth.Principal, in mcpPageInput) (map[string]any, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	items := r.management.Inbox.List(scope)
	return map[string]any{"items": mcpObservePage(items, in.Page, in.PageSize), "total": len(items)}, nil
}

type mcpObserveAlertInput struct {
	mcpScopeInput
	ID uint `json:"id"`
}

type mcpAlertLevelInput struct {
	mcpObserveAlertInput
	Level string `json:"level"`
}

// 告警归属不可变。范围外与不存在的目标按同一种未命中处理。
func (r *MCPToolRegistry) mcpObserveAlert(in mcpObserveAlertInput) (*model.AlertEvent, service.ObservationScope, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, scope, err
	}
	item, err := r.alerts.Get(in.ID)
	if err != nil {
		return nil, scope, err
	}
	if !mcpAlertInScope(scope, item.Namespace) {
		return nil, scope, apperr.ErrAlertEventNotFound
	}
	return item, scope, nil
}

func (r *MCPToolRegistry) mcpSetAlertLevel(_ context.Context, caller auth.Principal, in mcpAlertLevelInput) (map[string]any, error) {
	if _, _, err := r.mcpObserveAlert(in.mcpObserveAlertInput); err != nil {
		return nil, err
	}
	item, err := r.alerts.OverrideAlertLevel(in.ID, in.Level, caller.AuditRef(), mcpClientIP)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": item.ID, "namespace": item.Namespace, "level": item.Level, "severityOverride": item.SeverityOverride, "overriddenAt": item.OverriddenAt}, nil
}

func (r *MCPToolRegistry) mcpAlertContext(_ context.Context, _ auth.Principal, in mcpObserveAlertInput) (map[string]any, error) {
	item, scope, err := r.mcpObserveAlert(in)
	if err != nil {
		return nil, err
	}
	// 在全局或多空间视图也必须按这条事件的空间查询健康，否则同名服可能遮蔽真实目标。
	scope, err = r.reads.scope.NarrowToCode(scope, item.Namespace)
	if err != nil {
		return nil, err
	}
	data, err := r.alerts.Context(in.ID, scope)
	if err != nil {
		return nil, err
	}
	timeline := make([]map[string]any, 0, len(data.Timeline))
	for _, row := range data.Timeline {
		timeline = append(timeline, map[string]any{
			"id": row.ID, "type": row.Type, "namespace": row.Namespace, "serverId": row.ServerID,
			"level": row.Level, "severityOverride": row.SeverityOverride, "status": row.Status,
			"createdAt": row.CreatedAt, "lastAt": row.LastAt, "occurrenceCount": row.OccurrenceCount,
		})
	}
	return map[string]any{
		"id": in.ID, "server": data.Server, "timeline": timeline,
		"timelineWindowHours": data.TimelineWindowHours, "timelineLimit": data.TimelineLimit,
	}, nil
}

type mcpLegacyMetricsInput struct {
	mcpPageInput
	Namespace string `json:"namespace,omitempty"`
}

type mcpLegacyTrendInput struct {
	mcpScopeInput
	Namespace string `json:"namespace,omitempty"`
	ServerID  string `json:"serverId,omitempty"`
	Window    string `json:"window,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
}

func (r *MCPToolRegistry) mcpObserveScope(in mcpScopeInput, code string) (service.ObservationScope, error) {
	if r.reads.scope == nil {
		return service.ObservationScope{}, apperr.ErrInvalidObservationScope
	}
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return service.ObservationScope{}, err
	}
	return r.reads.scope.NarrowToCode(scope, code)
}

func (r *MCPToolRegistry) mcpLegacySummary(_ context.Context, _ auth.Principal, in mcpLegacyMetricsInput) (map[string]any, error) {
	scope, err := r.mcpObserveScope(in.mcpScopeInput, in.Namespace)
	if err != nil {
		return nil, err
	}
	view := r.management.Metrics.SummaryInScope(scope)
	servers := make([]map[string]any, 0)
	for _, row := range mcpObservePage(view.Servers, in.Page, in.PageSize) {
		servers = append(servers, map[string]any{"serverId": row.ServerID, "role": row.Role, "playerCount": row.PlayerCount})
	}
	return map[string]any{
		"totalPlayers": view.TotalPlayers, "onlineServers": view.OnlineServers, "servers": servers, "total": len(view.Servers),
		"avgTps": view.AvgTPS, "avgMemUsed": view.AvgMemUsed, "avgMemMax": view.AvgMemMax,
		"avgCpuLoad": view.AvgCPULoad, "cpuSampleCount": view.CPUSampleCount,
		"bc": map[string]any{
			"proxyCount": view.BC.ProxyCount, "totalConnections": view.BC.TotalConnections, "avgThreadCount": view.BC.AvgThreadCount,
			"backendUp": view.BC.BackendUp, "backendTotal": view.BC.BackendTotal, "avgBackendLatencyMs": view.BC.AvgBackendLatencyMs,
		},
	}, nil
}

func (r *MCPToolRegistry) mcpLegacyTrend(_ context.Context, _ auth.Principal, in mcpLegacyTrendInput) (map[string]any, error) {
	scope, err := r.mcpObserveScope(in.mcpScopeInput, in.Namespace)
	if err != nil {
		return nil, err
	}
	from, to, err := mcpObserveTimes(in.From, in.To)
	if err != nil {
		return nil, err
	}
	rows, err := r.management.Metrics.TrendInScope(scope, service.TrendQuery{ServerID: in.ServerID, Window: in.Window, From: from, To: to})
	if err != nil {
		return nil, err
	}
	points := make([]map[string]any, 0, len(rows))
	for _, pt := range rows {
		points = append(points, map[string]any{
			"sampledAt": pt.SampledAt, "totalPlayers": pt.TotalPlayers, "avgTps": pt.AvgTPS,
			"avgMemUsed": pt.AvgMemUsed, "avgMemMax": pt.AvgMemMax, "avgCpuLoad": pt.AvgCPULoad,
		})
	}
	return map[string]any{"points": points}, nil
}

type mcpObserveHealthInput struct {
	mcpScopeInput
	ServerID string `json:"serverId"`
}

type mcpObserveSnapshotsInput struct {
	mcpObserveHealthInput
	mcpObservePageInput
	FromMs          int64 `json:"fromMs,omitempty"`
	ToMs            int64 `json:"toMs,omitempty"`
	IncludeArchived bool  `json:"includeArchived,omitempty"`
}

func (r *MCPToolRegistry) mcpHealthScope(in mcpObserveHealthInput) (service.ObservationScope, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return scope, err
	}
	key, err := service.ParseServerKey(in.ServerID)
	if err != nil || (!key.Pinned && len(scope.NamespaceIDs) != 1) {
		return scope, apperr.ErrInvalidParam
	}
	if key.Pinned && !scope.Contains(key.NamespaceID) {
		return scope, apperr.ErrInstanceNotFound
	}
	return scope, nil
}

func (r *MCPToolRegistry) mcpHealthDetail(_ context.Context, _ auth.Principal, in mcpObserveHealthInput) (map[string]any, error) {
	scope, err := r.mcpHealthScope(in)
	if err != nil {
		return nil, err
	}
	view, err := r.reads.health.HealthDetailInScope(in.ServerID, scope)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"serverId": view.ServerID, "namespaceId": view.NamespaceID, "kind": view.Kind, "zoneName": view.ZoneName,
		"score": view.Score, "level": view.Level, "schedulable": view.Schedulable, "reasons": view.Reasons,
		"sampledAtMs": view.SampledAtMs, "factors": view.Factors, "weightsRev": view.WeightsRev,
	}, nil
}

func (r *MCPToolRegistry) mcpHealthSnapshots(_ context.Context, _ auth.Principal, in mcpObserveSnapshotsInput) (map[string]any, error) {
	scope, err := r.mcpHealthScope(in.mcpObserveHealthInput)
	if err != nil {
		return nil, err
	}
	if in.IncludeArchived && !r.mcpObserveColdRange(in.FromMs, in.ToMs) {
		return nil, apperr.ErrQueryGuardViolation
	}
	items, err := r.reads.health.HealthSnapshotsInScope(in.ServerID, scope, in.FromMs, in.ToMs, in.IncludeArchived)
	if err != nil {
		return nil, err
	}
	return map[string]any{"serverId": in.ServerID, "items": mcpObservePage(items, in.Page, in.PageSize), "total": len(items), "includeArchived": in.IncludeArchived}, nil
}

// 冷查询须有明确的有序区间，并遵循热更配置的跨度上限；未装配时不回退到热查询。
func (r *MCPToolRegistry) mcpObserveColdRange(from, to int64) bool {
	return r.settings != nil && from > 0 && from <= to && to-from <= int64(r.settings.GetInt(service.SettingArchiveColdQueryMaxDays))*(24*time.Hour).Milliseconds()
}
