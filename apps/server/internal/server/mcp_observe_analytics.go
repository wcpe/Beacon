package server

import (
	"context"
	"encoding/json"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/redact"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 字段显式提供但无法解析时拒绝，不把错误的时间范围扩成无界查询。
func mcpObserveTimes(rawFrom, rawTo string) (time.Time, time.Time, error) {
	from, to := mcpParseTime(rawFrom), mcpParseTime(rawTo)
	if (rawFrom != "" && from.IsZero()) || (rawTo != "" && to.IsZero()) || (!to.IsZero() && from.After(to)) {
		return time.Time{}, time.Time{}, apperr.ErrInvalidParam
	}
	return from, to, nil
}

type mcpAnalyticsInput struct {
	mcpScopeInput
	Namespace string `json:"namespace,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
}

func (r *MCPToolRegistry) mcpCommandAnalytics(_ context.Context, _ auth.Principal, in mcpAnalyticsInput) (map[string]any, error) {
	scope, err := r.mcpObserveScope(in.mcpScopeInput, in.Namespace)
	if err != nil {
		return nil, err
	}
	from, to, err := mcpObserveTimes(in.From, in.To)
	if err != nil {
		return nil, err
	}
	data, err := r.reads.commands.Analytics(repository.CommandFilter{NamespaceCodes: scope.NamespaceCodes, Scoped: !scope.All, From: from, To: to})
	if err != nil {
		return nil, err
	}
	statuses := make([]map[string]any, 0, len(data.ByStatus))
	for _, item := range data.ByStatus {
		statuses = append(statuses, map[string]any{"status": item.Status, "count": item.Count})
	}
	types := make([]map[string]any, 0, len(data.ByType))
	for _, item := range data.ByType {
		types = append(types, map[string]any{"type": item.Type, "count": item.Count})
	}
	servers := make([]map[string]any, 0, len(data.ByServer))
	for _, item := range data.ByServer {
		servers = append(servers, map[string]any{"serverId": item.ServerID, "count": item.Count})
	}
	days := make([]map[string]any, 0, len(data.ByDay))
	for _, day := range data.ByDay {
		days = append(days, map[string]any{"date": day.Date, "issued": day.Issued, "done": day.Done, "failed": day.Failed})
	}
	return map[string]any{
		"from": data.From, "to": data.To, "total": data.Total,
		"byStatus": statuses, "byType": types, "byServer": servers, "byDay": days,
	}, nil
}

func (r *MCPToolRegistry) mcpAuditAnalytics(_ context.Context, _ auth.Principal, in mcpAnalyticsInput) (map[string]any, error) {
	scope, err := r.mcpObserveScope(in.mcpScopeInput, in.Namespace)
	if err != nil {
		return nil, err
	}
	from, to, err := mcpObserveTimes(in.From, in.To)
	if err != nil {
		return nil, err
	}
	data, err := r.reads.audits.Analytics(repository.AuditFilter{NamespaceCodes: scope.NamespaceCodes, Scoped: !scope.All, From: from, To: to})
	if err != nil {
		return nil, err
	}
	actions := make([]map[string]any, 0, len(data.ByAction))
	for _, item := range data.ByAction {
		actions = append(actions, map[string]any{"action": item.Action, "count": item.Count})
	}
	days := make([]map[string]any, 0, len(data.ByDay))
	for _, day := range data.ByDay {
		days = append(days, map[string]any{"date": day.Date, "count": day.Count})
	}
	return map[string]any{
		"from": data.From, "to": data.To, "total": data.Total, "okCount": data.OKCount,
		"failCount": data.FailCount, "byAction": actions, "byDay": days,
	}, nil
}

func (r *MCPToolRegistry) mcpAuditPage(in mcpAuditListInput) (map[string]any, error) {
	scope, err := r.mcpObserveScope(in.mcpScopeInput, in.Namespace)
	if err != nil {
		return nil, err
	}
	from, to, err := mcpObserveTimes(in.From, in.To)
	if err != nil || (in.Result != "" && in.Result != model.ResultOK && in.Result != model.ResultFail) {
		return nil, apperr.ErrInvalidParam
	}
	filter := repository.AuditFilter{
		NamespaceCodes: scope.NamespaceCodes, Scoped: !scope.All, Action: in.Action, TargetType: in.TargetType,
		Operator: in.Operator, Result: in.Result, TargetRef: in.TargetRef, From: from, To: to,
		Page: normalizedMCPPage(in.Page), Size: normalizedMCPPageSize(in.PageSize),
	}
	if in.IncludeArchived {
		if !r.mcpObserveColdRange(from.UnixMilli(), to.UnixMilli()) {
			return nil, apperr.ErrQueryGuardViolation
		}
		page, err := r.reads.audits.ListCold(filter, in.ColdCursor, filter.Size)
		if err != nil {
			return nil, err
		}
		return mcpObserveColdPage(mcpAuditHistoryView(page.Items, 0), page.NextCursor), nil
	}
	items, total, err := r.reads.audits.List(filter)
	if err != nil {
		return nil, err
	}
	return mcpAuditHistoryView(items, total), nil
}

func (r *MCPToolRegistry) mcpSchedulingPage(in mcpSchedulingHistoryInput, scope service.ObservationScope) (map[string]any, error) {
	filter := service.ListSchedDecisionsParams{
		NamespaceIDs: scope.NamespaceIDs, Scoped: !scope.All, FromMs: in.FromMs, ToMs: in.ToMs, ServerID: in.ServerID,
		Result: in.Result, Zone: in.Zone, FailReason: in.Reason, Page: in.Page, PageSize: in.PageSize,
		IncludeArchived: in.IncludeArchived, ColdCursor: in.ColdCursor,
	}
	if in.IncludeArchived {
		if !r.mcpObserveColdRange(in.FromMs, in.ToMs) {
			return nil, apperr.ErrQueryGuardViolation
		}
		page, err := r.reads.scheduling.ListCold(filter)
		if err != nil {
			return nil, err
		}
		return mcpObserveColdPage(mcpSchedulingHistoryView(page.Items, 0), page.NextCursor), nil
	}
	items, total, err := r.reads.scheduling.List(filter)
	if err != nil {
		return nil, err
	}
	return mcpSchedulingHistoryView(items, total), nil
}

// 冷热合并查询只返回游标，绝不用本页条数充当总数。
func mcpObserveColdPage(view map[string]any, cursor string) map[string]any {
	delete(view, "total")
	view["nextCursor"], view["includeArchived"] = cursor, true
	return view
}

type mcpSchedSummaryInput struct {
	mcpScopeInput
	Window string `json:"window,omitempty"`
}

type mcpSchedDetailInput struct {
	mcpPageInput
	TraceID string `json:"traceId"`
}

func (r *MCPToolRegistry) mcpSchedSummary(_ context.Context, _ auth.Principal, in mcpSchedSummaryInput) (map[string]any, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	stats, err := r.reads.scheduling.SummaryInScope(in.Window, scope)
	if err != nil {
		return nil, err
	}
	top := make([]map[string]any, 0, len(stats.FailReasonTop))
	for _, item := range stats.FailReasonTop {
		top = append(top, map[string]any{"reason": redact.Desensitize(item.Reason), "count": item.Count})
	}
	return map[string]any{
		"window": stats.Window, "total": stats.Total, "successCount": stats.SuccessCount,
		"successRatePercent": stats.SuccessRatePercent, "failReasonTop": top, "localFallbackPercent": stats.LocalFallbackPercent,
	}, nil
}

func mcpObserveDecision(item model.SchedDecisionV2) map[string]any {
	return map[string]any{
		"traceId": item.TraceID, "tsMs": item.TsMs, "namespaceId": item.NamespaceID, "requesterServerId": item.RequesterServerID,
		"zoneName": item.ZoneName, "strategy": item.Strategy, "source": item.Source, "candidateCount": item.CandidateCount,
		"chosenServerId": item.ChosenServerID, "chosenScore": item.ChosenScore, "failReason": redact.Desensitize(item.FailReason),
		"durationMs": item.DurationMs, "weightsRev": item.WeightsRev, "crossNamespace": item.CrossNamespace,
	}
}

func (r *MCPToolRegistry) mcpSchedDetail(_ context.Context, _ auth.Principal, in mcpSchedDetailInput) (map[string]any, error) {
	scope, err := r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
	if err != nil {
		return nil, err
	}
	item, err := r.reads.scheduling.DetailInScope(in.TraceID, scope)
	if err != nil {
		return nil, err
	}
	var excluded []service.SchedExcluded
	if item.Excluded != "" && json.Unmarshal([]byte(item.Excluded), &excluded) != nil {
		return nil, apperr.ErrInvalidParam
	}
	view := mcpObserveDecision(item)
	view["excludedCount"] = len(excluded)
	page := mcpObservePage(excluded, in.Page, in.PageSize)
	for i := range page {
		page[i].Reason = redact.Desensitize(page[i].Reason)
	}
	view["excluded"] = page
	return view, nil
}
