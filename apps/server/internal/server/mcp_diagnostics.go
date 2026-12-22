package server

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	applog "github.com/wcpe/Beacon/apps/server/internal/pkg/log"
	"github.com/wcpe/Beacon/apps/server/internal/redact"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 新增的受控查看类 MCP 工具按自动化排障角色暴露，保留 observer 只读目录不变。

// mcpViewReason 校验查看类 MCP 工具必填的理由字段（与人类敏感查看接口同口径）。
func mcpViewReason(raw string) (string, error) {
	reason := strings.TrimSpace(raw)
	if reason == "" {
		return "", apperr.ErrApprovalReasonRequired
	}
	if utf8.RuneCountInString(reason) > 256 {
		return "", apperr.ErrInvalidParam
	}
	return reason, nil
}

// recordViewAudit 记录受控查看审计（含必填理由与筛选条件摘要，不记录查看内容本身）。
func (r *MCPToolRegistry) recordViewAudit(caller auth.Principal, action, targetType, targetRef, reason string, detail map[string]any) error {
	if r == nil || r.reads.audits == nil {
		return apperr.ErrInternal
	}
	payload := map[string]any{"reason": reason, "operator": caller.AuditRef()}
	for k, v := range detail {
		payload[k] = v
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return apperr.ErrInvalidParam
	}
	return r.reads.audits.Create(&model.AuditLog{
		Operator: caller.AuditRef(), Action: action, TargetType: targetType, TargetRef: targetRef,
		Detail: string(raw), Result: model.ResultOK, ClientIP: mcpClientIP,
	})
}

func (r *MCPToolRegistry) notificationScope(in mcpScopeInput) (service.ObservationScope, error) {
	if r == nil || r.reads.scope == nil {
		return service.ObservationScope{}, apperr.ErrInternal
	}
	return r.reads.scope.Resolve(in.EnvID, in.NamespaceID)
}

func mcpNotificationLevelValid(level string) bool {
	return level == "" || level == model.NotificationLevelInfo || level == model.NotificationLevelWarning || level == model.NotificationLevelCritical
}

func mcpNotificationView(n model.Notification) map[string]any {
	view := map[string]any{
		"id": n.ID, "type": n.Type, "level": n.Level,
		"summary": mcpClampRunes(redact.Desensitize(n.Summary), 512),
		"reason":  mcpClampRunes(redact.Desensitize(n.Reason), 512),
		"refType": n.RefType, "refId": n.RefID,
		"detail":    mcpClampRunes(redact.Desensitize(n.Detail), 2048),
		"read":      n.ReadAt != nil,
		"createdAt": n.CreatedAt.UTC().Format(time.RFC3339),
	}
	if n.ReadAt != nil {
		view["readAt"] = n.ReadAt.UTC().Format(time.RFC3339)
	} else {
		view["readAt"] = nil
	}
	return view
}

type mcpNotificationListInput struct {
	mcpScopeInput
	Reason   string `json:"reason" jsonschema:"查看通知的原因（必填，最多 256 字符）"`
	Status   string `json:"status,omitempty" jsonschema:"all、unread 或 read"`
	Type     string `json:"type,omitempty"`
	Level    string `json:"level,omitempty" jsonschema:"info、warning 或 critical"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"pageSize,omitempty"`
}

type mcpNotificationUnreadInput struct {
	mcpScopeInput
	Reason string `json:"reason" jsonschema:"查询未读通知数的原因（必填，最多 256 字符）"`
	Type   string `json:"type,omitempty"`
	Level  string `json:"level,omitempty" jsonschema:"info、warning 或 critical"`
}

func (r *MCPToolRegistry) notificationList(_ context.Context, caller auth.Principal, in mcpNotificationListInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if r.notifications == nil {
		return nil, apperr.ErrInternal
	}
	scope, err := r.notificationScope(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = repository.NotificationStatusAll
	}
	if status != repository.NotificationStatusAll && status != repository.NotificationStatusUnread && status != repository.NotificationStatusRead {
		return nil, apperr.ErrInvalidParam
	}
	level := strings.TrimSpace(in.Level)
	if !mcpNotificationLevelValid(level) || in.Page < 0 || in.PageSize < 0 {
		return nil, apperr.ErrInvalidParam
	}
	filter := repository.NotificationListFilter{
		Status: status, Type: strings.TrimSpace(in.Type), Level: level,
		Scoped: !scope.All, NamespaceIDs: scope.NamespaceIDs,
		Page: normalizedMCPPage(in.Page), Size: normalizedMCPPageSize(in.PageSize),
	}
	items, total, err := r.notifications.List(filter)
	if err != nil {
		return nil, err
	}
	views := make([]map[string]any, 0, len(items))
	for _, item := range items {
		views = append(views, mcpNotificationView(item))
	}
	if err := r.recordViewAudit(caller, model.ActionNotificationView, model.TargetTypeNotification, "notifications", reason, map[string]any{
		"tool": "beacon.notifications.list", "status": status, "type": filter.Type, "level": level, "scoped": !scope.All,
		"namespaceCount": len(scope.NamespaceIDs), "returned": len(views), "total": total,
	}); err != nil {
		return nil, err
	}
	return map[string]any{"items": views, "total": total}, nil
}

func (r *MCPToolRegistry) notificationUnread(_ context.Context, caller auth.Principal, in mcpNotificationUnreadInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if r.notifications == nil {
		return nil, apperr.ErrInternal
	}
	scope, err := r.notificationScope(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	level := strings.TrimSpace(in.Level)
	if !mcpNotificationLevelValid(level) {
		return nil, apperr.ErrInvalidParam
	}
	filter := repository.NotificationListFilter{
		Type: strings.TrimSpace(in.Type), Level: level,
		Scoped: !scope.All, NamespaceIDs: scope.NamespaceIDs,
	}
	count, err := r.notifications.UnreadCountFiltered(filter)
	if err != nil {
		return nil, err
	}
	if err := r.recordViewAudit(caller, model.ActionNotificationView, model.TargetTypeNotification, "notifications/unread-count", reason, map[string]any{
		"tool": "beacon.notifications.unread-count", "type": filter.Type, "level": level, "scoped": !scope.All,
		"namespaceCount": len(scope.NamespaceIDs),
	}); err != nil {
		return nil, err
	}
	return map[string]any{"count": count}, nil
}

const mcpDiagnosticLogSource = "process_buffer"

// 同一次诊断共用一个 UTC 闭区间。零分钟仅省略下界，仍排除采样之后的记录。
type mcpDiagnosticWindow struct {
	minutes  int
	from, to time.Time
}

func newMCPDiagnosticWindow(lookback *int) (mcpDiagnosticWindow, error) {
	minutes := 60
	if lookback != nil {
		minutes = *lookback
	}
	if minutes < 0 || minutes > 7*24*60 {
		return mcpDiagnosticWindow{}, apperr.ErrInvalidParam
	}
	w := mcpDiagnosticWindow{minutes: minutes, to: time.Now().UTC()}
	if minutes > 0 {
		// 流水按毫秒存储；下界对齐该毫秒起点，上界保留精度避免漏掉刚写入的日志。
		w.from = w.to.Truncate(time.Millisecond).Add(-time.Duration(minutes) * time.Minute)
	}
	return w, nil
}

func (w mcpDiagnosticWindow) view() map[string]any {
	var fromMs any
	if !w.from.IsZero() {
		fromMs = w.from.UnixMilli()
	}
	return map[string]any{"lookbackMinutes": w.minutes, "fromMs": fromMs, "toMs": w.to.UnixMilli()}
}

// 扫描完整的有界进程样本，而非先截取前几条再过滤。总数指样本中命中的条数。
func (w mcpDiagnosticWindow) logs(level, keyword string, limit int) ([]map[string]any, int) {
	items := make([]map[string]any, 0, limit)
	total := 0
	for _, entry := range applog.Recent(applog.RecentLogCapacity) {
		if entry.Time.Before(w.from) || entry.Time.After(w.to) || (level != "" && entry.Level != level) {
			continue
		}
		if keyword != "" && !strings.Contains(strings.ToLower(entry.Message+" "+entry.Attrs), keyword) {
			continue
		}
		total++
		if len(items) < limit {
			items = append(items, map[string]any{
				"time": entry.Time.UTC().Format(time.RFC3339), "level": entry.Level,
				"message": entry.Message, "attrs": entry.Attrs,
			})
		}
	}
	return items, total
}

type mcpLogsRecentInput struct {
	Reason          string `json:"reason" jsonschema:"查看控制面日志摘要的原因（必填，最多 256 字符）"`
	Level           string `json:"level,omitempty" jsonschema:"WARN 或 ERROR；省略则不筛选"`
	Keyword         string `json:"keyword,omitempty"`
	Limit           int    `json:"limit,omitempty"`
	LookbackMinutes *int   `json:"lookbackMinutes,omitempty" jsonschema:"回溯分钟数，默认 60，1 至 10080；0 查全部保留样本"`
}

func (r *MCPToolRegistry) logsRecent(_ context.Context, caller auth.Principal, in mcpLogsRecentInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	level := strings.ToUpper(strings.TrimSpace(in.Level))
	if level != "" && level != "WARN" && level != "WARNING" && level != "ERROR" && level != "SEVERE" {
		return nil, apperr.ErrInvalidParam
	}
	if level == "WARNING" {
		level = "WARN"
	}
	if level == "SEVERE" {
		level = "ERROR"
	}
	window, err := newMCPDiagnosticWindow(in.LookbackMinutes)
	if err != nil {
		return nil, err
	}
	limit := normalizedMCPPageSize(in.Limit)
	items, total := window.logs(level, strings.ToLower(strings.TrimSpace(in.Keyword)), limit)
	if err := r.recordViewAudit(caller, model.ActionDiagnosticView, model.TargetTypeSystem, "logs/recent", reason, map[string]any{
		"tool": "beacon.system.logs.recent", "level": level, "keyword": in.Keyword, "limit": limit, "returned": len(items),
		"window": window.view(), "total": total,
	}); err != nil {
		return nil, err
	}
	return map[string]any{
		"items": items, "total": total, "limit": limit, "window": window.view(),
		"logSource": mcpDiagnosticLogSource, "logCapacity": applog.RecentLogCapacity,
	}, nil
}

func mcpDiagnosticInvocationView(row model.MCPInvocation) map[string]any {
	return map[string]any{
		"invocationId": row.InvocationID, "clientId": row.ClientID, "profile": row.Profile,
		"toolName": row.ToolName, "riskLevel": row.RiskLevel, "result": row.Result, "reason": row.Reason,
		"approvalRequestId": row.ApprovalRequestID, "executionPolicy": row.ExecutionPolicy,
		"argKeys": row.ArgKeys, "durationMs": row.DurationMs, "traceId": row.TraceID,
		"errorSummary": mcpClampRunes(redact.Desensitize(row.ErrorSummary), 255),
		"createdAt":    row.CreatedAt.UTC().Format(time.RFC3339),
	}
}

type mcpErrorsRecentInput struct {
	Reason          string `json:"reason" jsonschema:"查看近期错误摘要的原因（必填，最多 256 字符）"`
	Limit           int    `json:"limit,omitempty"`
	LookbackMinutes *int   `json:"lookbackMinutes,omitempty" jsonschema:"回溯分钟数，默认 60，1 至 10080；0 查全部保留历史"`
}

func (r *MCPToolRegistry) errorsRecent(_ context.Context, caller auth.Principal, in mcpErrorsRecentInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	window, err := newMCPDiagnosticWindow(in.LookbackMinutes)
	if err != nil {
		return nil, err
	}
	limit := normalizedMCPPageSize(in.Limit)
	logs, logTotal := window.logs("", "", limit)
	failedAudits := make([]map[string]any, 0)
	auditTotal := int64(0)
	if r.reads.audits != nil {
		items, total, listErr := r.reads.audits.List(repository.AuditFilter{
			Result: model.ResultFail, From: window.from, To: window.to, Page: 1, Size: limit,
		})
		if listErr != nil {
			return nil, listErr
		}
		auditTotal = total
		for _, item := range items {
			failedAudits = append(failedAudits, map[string]any{
				"id": item.ID, "namespace": item.NamespaceCode, "action": item.Action,
				"targetType": item.TargetType, "targetRef": item.TargetRef, "result": item.Result,
				"createdAt": item.CreatedAt.UTC().Format(time.RFC3339),
			})
		}
	}
	invocations, err := r.diagnosticInvocations(window, limit)
	if err != nil {
		return nil, err
	}
	criticalNotifications := make([]map[string]any, 0)
	notifTotal := int64(0)
	if r.notifications != nil {
		items, total, listErr := r.notifications.List(repository.NotificationListFilter{
			Level: model.NotificationLevelCritical, From: window.from, To: window.to, Page: 1, Size: limit,
		})
		if listErr != nil {
			return nil, listErr
		}
		notifTotal = total
		for _, item := range items {
			criticalNotifications = append(criticalNotifications, mcpNotificationView(item))
		}
	}
	if err := r.recordViewAudit(caller, model.ActionDiagnosticView, model.TargetTypeSystem, "errors/recent", reason, map[string]any{
		"tool": "beacon.system.errors.recent", "window": window.view(), "limit": limit, "logCount": len(logs), "auditTotal": auditTotal,
		"invocationCount": len(invocations.combined), "criticalNotificationTotal": notifTotal,
		"failCount": len(invocations.Fail), "rejectedCount": len(invocations.Rejected),
	}); err != nil {
		return nil, err
	}
	return map[string]any{
		"window": window.view(), "logs": logs, "logTotal": logTotal,
		"logSource": mcpDiagnosticLogSource, "logCapacity": applog.RecentLogCapacity,
		"failedAudits":   map[string]any{"items": failedAudits, "total": auditTotal},
		"mcpInvocations": invocations, "failedMCPInvocations": invocations.combined,
		"criticalNotifications": map[string]any{"items": criticalNotifications, "total": notifTotal},
	}, nil
}

type mcpDiagnosticInvocations struct {
	Fail     []map[string]any `json:"fail"`
	Rejected []map[string]any `json:"rejected"`
	combined []map[string]any
}

// 分开取两类样本，避免业务拒绝挤掉执行失败。旧字段仍按时间合并两类并共用一次限额。
func (r *MCPToolRegistry) diagnosticInvocations(window mcpDiagnosticWindow, limit int) (mcpDiagnosticInvocations, error) {
	out := mcpDiagnosticInvocations{Fail: []map[string]any{}, Rejected: []map[string]any{}, combined: []map[string]any{}}
	if r.management.Invocations == nil {
		return out, nil
	}
	params := service.MCPInvocationListParams{ToMs: window.to.UnixMilli(), Limit: limit}
	if !window.from.IsZero() {
		params.FromMs = window.from.UnixMilli()
	}
	items := make([]model.MCPInvocation, 0, limit*2)
	for _, result := range []string{model.MCPInvocationResultFail, model.MCPInvocationResultRejected} {
		params.Result = result
		page, err := r.management.Invocations.List(params)
		if err != nil {
			return out, err
		}
		items = append(items, page.Items...)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	for i, item := range items {
		view := mcpDiagnosticInvocationView(item)
		if item.Result == model.MCPInvocationResultRejected {
			out.Rejected = append(out.Rejected, view)
		} else {
			out.Fail = append(out.Fail, view)
		}
		if i < limit {
			out.combined = append(out.combined, view)
		}
	}
	return out, nil
}

type mcpTaskFailuresInput struct {
	Reason          string `json:"reason" jsonschema:"查看任务失败摘要的原因（必填，最多 256 字符）"`
	Limit           int    `json:"limit,omitempty"`
	LookbackMinutes *int   `json:"lookbackMinutes,omitempty" jsonschema:"回溯分钟数，默认 60，1 至 10080；0 查全部保留历史"`
}

func (r *MCPToolRegistry) taskFailures(_ context.Context, caller auth.Principal, in mcpTaskFailuresInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	window, err := newMCPDiagnosticWindow(in.LookbackMinutes)
	if err != nil {
		return nil, err
	}
	limit := normalizedMCPPageSize(in.Limit)
	archiveItems := make([]map[string]any, 0)
	archiveTotal := int64(0)
	if r.management.Archive != nil {
		page, listErr := r.management.Archive.ListJobs(repository.ArchiveJobFilter{
			Status: model.ArchiveJobFailed, FinishedFrom: window.from, FinishedTo: window.to, Page: 1, PageSize: limit,
		})
		if listErr != nil {
			return nil, listErr
		}
		archiveTotal = page.Total
		for _, job := range page.Items {
			errText := ""
			if job.Error != nil {
				errText = mcpClampRunes(redact.Desensitize(*job.Error), 1024)
			}
			failureTime, source := job.CreatedAt, "createdAt"
			if job.FinishedAt != nil {
				failureTime, source = *job.FinishedAt, "finishedAt"
			}
			archiveItems = append(archiveItems, map[string]any{
				"id": job.ID, "mode": job.Mode, "trigger": job.Trigger, "status": job.Status,
				"domains": job.Domains, "error": errText, "createdAt": job.CreatedAt,
				"startedAt": job.StartedAt, "finishedAt": job.FinishedAt,
				"failureTime": failureTime, "timeSource": source,
			})
		}
	}
	reverseItems := make([]map[string]any, 0)
	reverseTotal := int64(0)
	if r.management.ReverseFetch != nil {
		tasks, total, listErr := r.management.ReverseFetch.ListFailed(window.from, window.to, limit)
		if listErr != nil {
			return nil, listErr
		}
		reverseTotal = total
		for _, task := range tasks {
			failureTime, source := task.ActiveAt, "activeAt"
			if !failureTime.After(model.SoftDeleteSentinel) {
				failureTime, source = task.UpdatedAt, "updatedAt"
			}
			reverseItems = append(reverseItems, map[string]any{
				"id": task.ID, "namespace": task.NamespaceCode, "serverId": task.ServerID,
				"scope": task.Scope, "group": task.GroupCode, "target": task.ScopeTarget,
				"status": task.Status, "error": mcpClampRunes(redact.Desensitize(task.LastError), 1024),
				"createdAt": task.CreatedAt.UTC().Format(time.RFC3339), "updatedAt": task.UpdatedAt.UTC().Format(time.RFC3339),
				"failureTime": failureTime.UTC().Format(time.RFC3339), "timeSource": source,
			})
		}
	}
	if err := r.recordViewAudit(caller, model.ActionDiagnosticView, model.TargetTypeSystem, "tasks/failures", reason, map[string]any{
		"tool": "beacon.system.tasks.failures", "limit": limit, "archiveTotal": archiveTotal,
		"window": window.view(), "reverseFetchTotal": reverseTotal,
	}); err != nil {
		return nil, err
	}
	return map[string]any{
		"window":            window.view(),
		"archiveJobs":       map[string]any{"items": archiveItems, "total": archiveTotal, "timeField": "finishedAt"},
		"reverseFetchTasks": map[string]any{"items": reverseItems, "total": reverseTotal, "timeField": "activeAt"},
	}, nil
}

type mcpRuntimeDiagnosticInput struct {
	Reason string `json:"reason" jsonschema:"查看运行时诊断视图的原因（必填，最多 256 字符）"`
}

func (r *MCPToolRegistry) runtimeDiagnostic(_ context.Context, caller auth.Principal, in mcpRuntimeDiagnosticInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if r.management.System != nil {
		status := r.management.System.Status()
		out["status"] = map[string]any{
			"version": status.Version, "startedAt": status.StartedAt.UTC().Format(time.RFC3339),
			"uptimeSeconds": status.UptimeSeconds, "onlineInstances": status.OnlineInstances,
			"samplerEnabled": status.SamplerEnabled, "cpuAvailable": status.CPUAvailable, "cpuPercent": status.CPUPercent,
			"configDeliveryEnabled": status.ConfigDeliveryEnabled, "configDeliveryReadOnly": status.ConfigDeliveryReadOnly,
			"developmentMode": status.DevelopmentMode,
			"db":              map[string]any{"connected": status.DB.Connected, "error": mcpClampRunes(redact.Desensitize(status.DB.Error), 512)},
			"runtime":         map[string]any{"goroutines": status.Runtime.Goroutines, "heapAlloc": status.Runtime.HeapAlloc, "heapSys": status.Runtime.HeapSys},
		}
	}
	sampledAt := time.Now().UTC()
	logs := applog.Recent(applog.RecentLogCapacity)
	if r.management.Observability != nil {
		snap := r.management.Observability.Snapshot()
		out["observability"] = map[string]any{
			"dbPool": mcpDBPoolView(snap.DBPool, sampledAt),
			"longpoll": map[string]any{
				"config": snap.Longpoll.Config, "file": snap.Longpoll.File, "topology": snap.Longpoll.Topology,
				"command": snap.Longpoll.Command, "total": snap.Longpoll.Total,
			},
			"registryTotal": snap.RegistryTotal, "registryByStatus": snap.RegistryByStatus,
			"commandByStatus": snap.CommandByStatus, "metricWriteDiscarded": snap.MetricWriteDiscarded,
		}
	}
	if r.management.Invocations != nil {
		out["mcpInvocationDropped"] = r.management.Invocations.Dropped()
	}
	warn, errs := 0, 0
	var latest string
	for _, entry := range logs {
		switch entry.Level {
		case "WARN":
			warn++
		case "ERROR":
			errs++
		}
		if latest == "" {
			latest = entry.Time.UTC().Format(time.RFC3339)
		}
	}
	out["logSummary"] = map[string]any{
		"warn": warn, "error": errs, "total": len(logs), "latestAt": latest,
		"source": mcpDiagnosticLogSource, "capacity": applog.RecentLogCapacity, "sampledAt": sampledAt.Format(time.RFC3339Nano),
	}
	out["flags"] = map[string]any{
		"productionMode": auth.MCPProductionModeEnabled(), "approvalDecide": auth.MCPApprovalDecideEnabled(),
		"configDelivery": ConfigDeliveryFeatureEnabled(),
	}
	if err := r.recordViewAudit(caller, model.ActionDiagnosticView, model.TargetTypeSystem, "runtime/diagnostic", reason, map[string]any{
		"tool": "beacon.system.runtime.diagnostic",
	}); err != nil {
		return nil, err
	}
	return out, nil
}

type mcpMessagePayloadViewInput struct {
	mcpScopeInput
	MessageID string `json:"messageId"`
	Reason    string `json:"reason" jsonschema:"查看消息正文的用途与理由（必填，最多 256 字符）"`
}

func (r *MCPToolRegistry) messagePayloadView(_ context.Context, caller auth.Principal, in mcpMessagePayloadViewInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	messageID := strings.TrimSpace(in.MessageID)
	if messageID == "" || r.messages == nil {
		return nil, apperr.ErrInvalidParam
	}
	scope, err := r.notificationScope(in.mcpScopeInput)
	if err != nil {
		return nil, err
	}
	result, err := r.messages.View(service.ViewPayloadParams{
		MessageID: messageID, Reason: reason, Operator: caller.AuditRef(), ClientIP: mcpClientIP,
		NamespaceIDs: scope.NamespaceIDs, Scoped: !scope.All,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"messageId": messageID, "payload": result.Payload, "sha256": result.SHA256, "size": result.Size}, nil
}

type mcpInvocationListInput struct {
	Reason     string `json:"reason" jsonschema:"查看全局 MCP 调用流水的原因（必填，最多 256 字符）"`
	ClientID   string `json:"clientId,omitempty"`
	Tool       string `json:"tool,omitempty"`
	Result     string `json:"result,omitempty"`
	RiskLevel  string `json:"riskLevel,omitempty"`
	ReasonCode string `json:"reasonCode,omitempty"`
	DangerOnly bool   `json:"dangerOnly,omitempty"`
	FromMs     int64  `json:"fromMs,omitempty"`
	ToMs       int64  `json:"toMs,omitempty"`
	Cursor     int    `json:"cursor,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

func (r *MCPToolRegistry) invocationsList(_ context.Context, caller auth.Principal, in mcpInvocationListInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if r.management.Invocations == nil || in.Cursor < 0 || in.FromMs < 0 || in.ToMs < 0 {
		return nil, apperr.ErrInvalidParam
	}
	page, err := r.management.Invocations.List(service.MCPInvocationListParams{
		ToolName: in.Tool, ClientID: in.ClientID, Result: in.Result, RiskLevel: in.RiskLevel,
		Reason: in.ReasonCode, DangerOnly: in.DangerOnly, FromMs: in.FromMs, ToMs: in.ToMs,
		Cursor: in.Cursor, Limit: in.Limit,
	})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(page.Items))
	for _, row := range page.Items {
		items = append(items, mcpDiagnosticInvocationView(row))
	}
	if err := r.recordViewAudit(caller, model.ActionDiagnosticView, model.TargetTypeSystem, "invocations/list", reason, map[string]any{
		"tool": "beacon.invocations.list", "clientId": in.ClientID, "toolFilter": in.Tool, "result": in.Result,
		"returned": len(items),
	}); err != nil {
		return nil, err
	}
	return map[string]any{"items": items, "nextCursor": page.NextCursor}, nil
}

type mcpInvocationGetInput struct {
	Reason       string `json:"reason" jsonschema:"查看 MCP 调用流水详情的原因（必填，最多 256 字符）"`
	InvocationID string `json:"invocationId"`
}

func (r *MCPToolRegistry) invocationsGet(_ context.Context, caller auth.Principal, in mcpInvocationGetInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if r.management.Invocations == nil || strings.TrimSpace(in.InvocationID) == "" {
		return nil, apperr.ErrInvalidParam
	}
	row, err := r.management.Invocations.Detail(in.InvocationID)
	if err != nil {
		return nil, err
	}
	if err := r.recordViewAudit(caller, model.ActionDiagnosticView, model.TargetTypeSystem, "invocations/get", reason, map[string]any{
		"tool": "beacon.invocations.get", "invocationId": in.InvocationID,
	}); err != nil {
		return nil, err
	}
	return mcpDiagnosticInvocationView(row), nil
}

type mcpApprovalListInput struct {
	Reason        string `json:"reason" jsonschema:"查看全局审批队列的原因（必填，最多 256 字符）"`
	Status        string `json:"status,omitempty"`
	Operation     string `json:"operation,omitempty"`
	RiskLevel     string `json:"riskLevel,omitempty"`
	RequesterType string `json:"requesterType,omitempty"`
	RequesterID   string `json:"requesterId,omitempty"`
	Keyword       string `json:"keyword,omitempty"`
	NamespaceID   *uint  `json:"namespaceId,omitempty"`
	GlobalOnly    bool   `json:"globalOnly,omitempty"`
	Page          int    `json:"page,omitempty"`
	PageSize      int    `json:"pageSize,omitempty"`
}

type mcpApprovalGetInput struct {
	Reason    string `json:"reason" jsonschema:"查看全局审批详情的原因（必填，最多 256 字符）"`
	RequestID string `json:"requestId"`
}

func mcpOperatorApprovalView(req model.ApprovalRequest) map[string]any {
	view := map[string]any{
		"approvalRequestId": req.RequestID, "status": req.Status, "operation": req.OperationKey,
		"riskLevel": req.RiskLevel, "requesterType": req.RequesterType, "requesterId": req.RequesterID,
		"resourceType": req.ResourceType, "resourceId": req.ResourceID,
		"reason":         mcpClampRunes(redact.Desensitize(req.RequestReason), 512),
		"failureSummary": mcpClampRunes(redact.Desensitize(req.FailureSummary), 1024),
		"resultRef":      req.ResultRef,
		"createdAt":      req.CreatedAt.UTC().Format(time.RFC3339),
	}
	if req.NamespaceID != nil {
		view["namespaceId"] = *req.NamespaceID
	} else {
		view["namespaceId"] = nil
	}
	if req.ExpiresAt != nil {
		view["expiresAt"] = req.ExpiresAt.UTC().Format(time.RFC3339)
	} else {
		view["expiresAt"] = nil
	}
	if req.FinishedAt != nil {
		view["finishedAt"] = req.FinishedAt.UTC().Format(time.RFC3339)
	} else {
		view["finishedAt"] = nil
	}
	if req.ApprovedBy != nil {
		view["approvedBy"] = *req.ApprovedBy
	} else {
		view["approvedBy"] = nil
	}
	if req.DeciderType != "" {
		view["deciderType"] = req.DeciderType
	}
	if req.DeciderType == model.ApprovalDeciderMCPDevelopment {
		view["executionPolicy"] = model.ApprovalPolicyMCPDevelopment
	}
	return view
}

func (r *MCPToolRegistry) approvalsList(_ context.Context, caller auth.Principal, in mcpApprovalListInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if r.approvals == nil || in.Page < 0 || in.PageSize < 0 {
		return nil, apperr.ErrInvalidParam
	}
	items, total, err := r.approvals.ListPageForOperator(service.ApprovalListFilter{
		Status: in.Status, OperationKey: in.Operation, RiskLevel: in.RiskLevel,
		RequesterType: in.RequesterType, RequesterID: in.RequesterID, NamespaceID: in.NamespaceID,
		GlobalOnly: in.GlobalOnly, Keyword: in.Keyword,
		Page: normalizedMCPPage(in.Page), PageSize: normalizedMCPPageSize(in.PageSize),
	})
	if err != nil {
		return nil, err
	}
	views := make([]map[string]any, 0, len(items))
	for i := range items {
		views = append(views, mcpOperatorApprovalView(items[i]))
	}
	if err := r.recordViewAudit(caller, model.ActionApprovalView, model.TargetTypeApprovalRequest, "approvals", reason, map[string]any{
		"tool": "beacon.approvals.list", "status": in.Status, "operation": in.Operation, "requesterType": in.RequesterType,
		"returned": len(views), "total": total,
	}); err != nil {
		return nil, err
	}
	return map[string]any{"items": views, "total": total}, nil
}

func (r *MCPToolRegistry) approvalsGet(_ context.Context, caller auth.Principal, in mcpApprovalGetInput) (map[string]any, error) {
	reason, err := mcpViewReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if r.approvals == nil || strings.TrimSpace(in.RequestID) == "" {
		return nil, apperr.ErrInvalidParam
	}
	req, err := r.approvals.DetailForOperator(strings.TrimSpace(in.RequestID))
	if err != nil {
		return nil, err
	}
	if err := r.recordViewAudit(caller, model.ActionApprovalView, model.TargetTypeApprovalRequest, req.RequestID, reason, map[string]any{
		"tool": "beacon.approvals.get", "operation": req.OperationKey,
	}); err != nil {
		return nil, err
	}
	return mcpOperatorApprovalView(req), nil
}

func (r *MCPToolRegistry) registerDiagnosticsAndNotifications(srv *mcp.Server, p auth.Principal) {
	if r.approvals != nil {
		mcpAddManagementTool(r, srv, p, "beacon.approvals.list", "分页查看全局审批队列（脱敏投影，需填写查看理由并写审计）", r.approvalsList)
		mcpAddManagementTool(r, srv, p, "beacon.approvals.get", "按公开 ID 查看全局审批详情（脱敏投影，需填写查看理由并写审计）", r.approvalsGet)
	}
	if r.notifications != nil {
		mcpAddManagementTool(r, srv, p, "beacon.notifications.list", "分页读取范围化、脱敏的通知摘要（需填写查看理由并写审计）", r.notificationList)
		mcpAddManagementTool(r, srv, p, "beacon.notifications.unread-count", "读取范围化未读通知数（需填写查看理由并写审计）", r.notificationUnread)
	}
	mcpAddManagementTool(r, srv, p, "beacon.system.logs.recent", "读取进程内有界的 WARN/ERROR 日志样本（脱敏截断，需填写查看理由并写审计）", r.logsRecent)
	mcpAddManagementTool(r, srv, p, "beacon.system.errors.recent", "汇总日志样本、失败审计、严重通知和 MCP 调用；mcpInvocations 区分失败与拒绝，旧字段合并两类（需填写查看理由并写审计）", r.errorsRecent)
	mcpAddManagementTool(r, srv, p, "beacon.system.tasks.failures", "按归档收尾时间和反向抓取终结时间汇总失败；缺失时分别回退创建、更新时间，见 timeSource（需填写查看理由并写审计）", r.taskFailures)
	mcpAddManagementTool(r, srv, p, "beacon.system.runtime.diagnostic", "读取控制面运行状态、观测指标、日志缓冲与开关；连接池等待为进程内累计量，不代表当前积压（需填写查看理由并写审计）", r.runtimeDiagnostic)
	if r.messages != nil {
		mcpAddManagementTool(r, srv, p, "beacon.messages.payload.view", "在观察范围内直读消息正文，需填写理由并写审计（受控敏感读取）", r.messagePayloadView)
	}
	if r.management.Invocations != nil {
		mcpAddManagementTool(r, srv, p, "beacon.invocations.list", "分页查询全局 MCP 调用流水元数据（需填写查看理由并写审计）", r.invocationsList)
		mcpAddManagementTool(r, srv, p, "beacon.invocations.get", "按调用号查询全局 MCP 调用流水详情（需填写查看理由并写审计）", r.invocationsGet)
	}
}
