package server

import (
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	applog "github.com/wcpe/Beacon/apps/server/internal/pkg/log"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

func newDiagnosticsMCPFixture(t *testing.T) *alertMCPFixture {
	t.Helper()
	f, _ := newMCPOperationsFixture(t)
	t.Cleanup(func() { store.Close(f.db) })
	if err := f.db.AutoMigrate(&model.Notification{}); err != nil {
		t.Fatal(err)
	}
	f.registry.reads.audits = service.NewAuditService(f.audits)
	f.registry.notifications = service.NewNotificationService(f.db, repository.NewNotificationRepository(f.db), f.audits)
	f.registry.management.Invocations = service.NewMCPInvocationService(nil, repository.NewMCPInvocationRepository(f.db))
	return f
}

func seedDiagnosticsApproval(t *testing.T, f *alertMCPFixture, requestID, namespaceCode string) {
	t.Helper()
	var ns model.Namespace
	if err := f.db.Where("code = ?", namespaceCode).First(&ns).Error; err != nil {
		t.Fatal(err)
	}
	row := model.ApprovalRequest{
		RequestID: requestID, OperationKey: "settings.update.dangerous", OperationKind: "settings.update.dangerous",
		RiskLevel: "high", NamespaceID: &ns.ID, ResourceType: "settings", ResourceID: "health.ttl-sec",
		IdempotencyKey: "idem-" + requestID, RequestReason: "申请 token=raw-secret", Payload: "{}",
		Status: model.ApprovalStatusPending, RequesterType: "human", RequesterID: "admin", RequestedBy: "human:admin",
		Version: 1, CreatedAt: time.Now().UTC(),
	}
	if err := f.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
}

func seedDiagnosticsNotification(t *testing.T, f *alertMCPFixture, requestID, summary string, readAt *time.Time) {
	t.Helper()
	row := model.Notification{
		Type: model.NotificationTypeApprovalRequested, Level: model.NotificationLevelInfo,
		Summary: summary, Reason: "理由 token=raw-secret", RefType: model.NotificationRefTypeApprovalRequest, RefID: requestID,
		Detail: `{"risk":"high","token":"raw-secret"}`, ReadAt: readAt, CreatedAt: time.Now().UTC(),
	}
	if err := f.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
}

func TestMCPNotificationsScopedRedactedAndAudited(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	seedDiagnosticsApproval(t, f, "apr_prod_diag", f.prodCode)
	seedDiagnosticsApproval(t, f, "apr_dev_diag", f.devCode)
	seedDiagnosticsNotification(t, f, "apr_prod_diag", "生产通知 token=raw-secret", nil)
	seedDiagnosticsNotification(t, f, "apr_dev_diag", "开发通知", nil)
	server := f.server(t)

	rejected := mustCallMCPTool(t, server, "beacon.notifications.list", map[string]any{})
	if !rejected.IsError {
		t.Fatal("未填写查看理由时通知查询必须被拒绝")
	}
	scoped := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.notifications.list", map[string]any{
		"reason": "排查生产审批通知", "envId": f.envIDString(),
		"status": "unread", "page": 1, "pageSize": 20,
	}))
	items := mcpItems(t, scoped)
	if len(items) != 1 || items[0]["refId"] != "apr_prod_diag" {
		t.Fatalf("通知范围过滤应仅返回 env 内生产通知：%v", scoped)
	}
	summary, _ := items[0]["summary"].(string)
	if strings.Contains(summary, "raw-secret") || !strings.Contains(summary, "***") {
		t.Fatalf("通知摘要应脱敏凭据：%q", summary)
	}
	unscoped := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.notifications.list", map[string]any{
		"reason": "排查全部通知", "page": 1, "pageSize": 20,
	}))
	if len(mcpItems(t, unscoped)) != 2 {
		t.Fatalf("未限定范围时应返回全部通知：%v", unscoped)
	}
	unread := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.notifications.unread-count", map[string]any{
		"reason": "确认未读数", "envId": f.envIDString(),
	}))
	if unread["count"] != float64(1) {
		t.Fatalf("范围化未读数应为 1，实际 %v", unread)
	}
	var auditCount int64
	if err := f.db.Model(&model.AuditLog{}).Where("action = ?", model.ActionNotificationView).Count(&auditCount).Error; err != nil || auditCount != 3 {
		t.Fatalf("通知查看应写入 3 条 notification.view 审计，实际 %d，%v", auditCount, err)
	}
}

func TestMCPDiagnosticsLogsErrorsTasksRuntimeRequireReasonAndAudit(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	oldLogger := slog.Default()
	applog.Setup("DEBUG")
	t.Cleanup(func() {
		slog.SetDefault(oldLogger)
		applog.SetLevel("INFO")
	})
	keyword := "diagnostic-unique-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	slog.Warn("诊断验收专用告警 "+keyword, "password", "raw-secret")
	server := f.server(t)

	for _, name := range []string{
		"beacon.system.logs.recent", "beacon.system.errors.recent",
		"beacon.system.tasks.failures", "beacon.system.runtime.diagnostic",
	} {
		if res := mustCallMCPTool(t, server, name, map[string]any{}); !res.IsError {
			t.Fatalf("%s 未填写理由必须被拒绝", name)
		}
	}

	logs := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.system.logs.recent", map[string]any{
		"reason": "排查近期告警日志", "keyword": keyword, "level": "WARN", "limit": 10,
	}))
	logItems := mcpItems(t, logs)
	if len(logItems) != 1 || !strings.Contains(logItems[0]["message"].(string), keyword) {
		t.Fatalf("受控日志摘要应命中本次 WARN 事件：%v", logs)
	}
	attrs, _ := logItems[0]["attrs"].(string)
	if strings.Contains(attrs, "raw-secret") {
		t.Fatalf("日志属性摘要应脱敏：%q", attrs)
	}

	errorsView := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.system.errors.recent", map[string]any{
		"reason": "排查近期错误", "limit": 10,
	}))
	if _, ok := errorsView["failedAudits"]; !ok {
		t.Fatalf("近期错误摘要缺少失败审计段：%v", errorsView)
	}
	if _, ok := errorsView["failedMCPInvocations"]; !ok {
		t.Fatalf("近期错误摘要缺少失败调用段：%v", errorsView)
	}
	tasks := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.system.tasks.failures", map[string]any{
		"reason": "检查任务失败", "limit": 10,
	}))
	if _, ok := tasks["archiveJobs"]; !ok {
		t.Fatalf("任务失败摘要缺少归档任务段：%v", tasks)
	}
	runtimeView := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.system.runtime.diagnostic", map[string]any{
		"reason": "查看运行时诊断",
	}))
	if _, ok := runtimeView["status"]; !ok {
		t.Fatalf("运行时诊断缺少 status：%v", runtimeView)
	}
	if _, ok := runtimeView["observability"]; !ok {
		t.Fatalf("运行时诊断缺少 observability：%v", runtimeView)
	}
	if _, ok := runtimeView["flags"]; !ok {
		t.Fatalf("运行时诊断缺少 flags：%v", runtimeView)
	}

	var auditCount int64
	if err := f.db.Model(&model.AuditLog{}).Where("action = ?", model.ActionDiagnosticView).Count(&auditCount).Error; err != nil || auditCount != 4 {
		t.Fatalf("诊断查看应写入 4 条 diagnostic.view 审计，实际 %d，%v", auditCount, err)
	}
}

func TestMCPApprovalsGlobalReadRequiresReasonAndAudit(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	seedDiagnosticsApproval(t, f, "apr_global_diag", f.prodCode)
	server := f.server(t)

	if res := mustCallMCPTool(t, server, "beacon.approvals.list", map[string]any{}); !res.IsError {
		t.Fatal("全局审批清单未填写理由必须被拒绝")
	}
	list := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.approvals.list", map[string]any{
		"reason": "排查全局审批", "page": 1, "pageSize": 20,
	}))
	items := mcpItems(t, list)
	if len(items) != 1 || items[0]["approvalRequestId"] != "apr_global_diag" {
		t.Fatalf("全局审批清单应返回其他主体申请：%v", list)
	}
	detail := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.approvals.get", map[string]any{
		"reason": "查看审批详情", "requestId": "apr_global_diag",
	}))
	if detail["approvalRequestId"] != "apr_global_diag" || strings.Contains(detail["reason"].(string), "raw-secret") {
		t.Fatalf("全局审批详情投影异常：%v", detail)
	}
	var auditCount int64
	if err := f.db.Model(&model.AuditLog{}).Where("action = ?", model.ActionApprovalView).Count(&auditCount).Error; err != nil || auditCount != 2 {
		t.Fatalf("全局审批查看应写入 2 条 approval.view 审计，实际 %d，%v", auditCount, err)
	}
}

func (f *alertMCPFixture) envIDString() string {
	return strconv.FormatUint(uint64(f.envID), 10)
}

func TestMCPGlobalInvocationsRequiresReasonAndAudits(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	repo := repository.NewMCPInvocationRepository(f.db)
	now := time.Now().UTC()
	rows := []model.MCPInvocation{
		{
			InvocationID: store.NewUUIDv7(now.Add(-time.Minute).UnixMilli()), CreatedAt: now.Add(-time.Minute),
			ClientID: "other-client", Profile: "automation", ToolName: "beacon.audit.events.list",
			RiskLevel: "low", Result: "ok", TraceID: "trace-global-1", DurationMs: 5,
			ErrorSummary: "",
		},
		{
			InvocationID: store.NewUUIDv7(now.UnixMilli()), CreatedAt: now,
			ClientID: "third-client", Profile: "automation", ToolName: "beacon.messages.payload.view",
			RiskLevel: "high", Result: "fail", ErrorSummary: "失败 token=raw-secret", TraceID: "trace-global-2", DurationMs: 9,
		},
	}
	if _, err := repo.FlushDaily(rows); err != nil {
		t.Fatal(err)
	}
	server := f.server(t)

	if res := mustCallMCPTool(t, server, "beacon.invocations.list", map[string]any{}); !res.IsError {
		t.Fatal("全局调用流水未填写理由必须被拒绝")
	}
	list := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.invocations.list", map[string]any{
		"reason": "排查全局调用失败", "limit": 10,
	}))
	items := mcpItems(t, list)
	if len(items) != 2 {
		t.Fatalf("全局调用流水应返回全部客户端记录：%v", list)
	}
	for _, item := range items {
		if item["clientId"] == "third-client" {
			if summary, _ := item["errorSummary"].(string); strings.Contains(summary, "raw-secret") {
				t.Fatalf("调用错误摘要应脱敏：%q", summary)
			}
		}
	}
	if res := mustCallMCPTool(t, server, "beacon.invocations.get", map[string]any{
		"invocationId": rows[0].InvocationID,
	}); !res.IsError {
		t.Fatal("调用流水详情未填写理由必须被拒绝")
	}
	detail := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.invocations.get", map[string]any{
		"reason": "查看单次调用", "invocationId": rows[1].InvocationID,
	}))
	if detail["clientId"] != "third-client" {
		t.Fatalf("调用流水详情应返回目标记录：%v", detail)
	}
	if summary, _ := detail["errorSummary"].(string); strings.Contains(summary, "raw-secret") {
		t.Fatalf("调用流水详情错误摘要应脱敏：%q", summary)
	}
	var auditCount int64
	if err := f.db.Model(&model.AuditLog{}).Where("action = ?", model.ActionDiagnosticView).Count(&auditCount).Error; err != nil || auditCount != 2 {
		t.Fatalf("全局调用流水查看应写入 2 条 diagnostic.view 审计，实际 %d，%v", auditCount, err)
	}
}

func TestMCPMessagePayloadViewScopedReasonAndAudit(t *testing.T) {
	f := newDiagnosticsMCPFixture(t)
	var prod, dev model.Namespace
	if err := f.db.Where("code = ?", f.prodCode).First(&prod).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("code = ?", f.devCode).First(&dev).Error; err != nil {
		t.Fatal(err)
	}
	const payload = "payload-secret-value"
	messageID := store.NewUUIDv7(time.Now().UTC().UnixMilli())
	sum := sha256.Sum256([]byte(payload))
	now := time.Now().UTC()
	trace := model.MsgTrace{
		MessageID: messageID, NamespaceID: prod.ID, SourceServerID: "game-1", MsgType: "economy:sync",
		TargetKind: model.MsgTargetKindServer, TargetServerID: "game-2", ResolvedServerID: "game-2",
		CrossNamespace: false, Status: model.MsgStatusDelivered, CreatedAt: now, HopCount: 1, Hops: "[]",
		PayloadSize: len(payload), PayloadStored: true,
	}
	msgRepo := repository.NewMessageRepository(f.db)
	if _, err := msgRepo.FlushDaily([]model.MessageRecord{{
		Trace: trace,
		Payload: &model.MsgPayload{
			MessageID: messageID, Payload: payload, SHA256: hex.EncodeToString(sum[:]), Size: len(payload), CreatedAt: now,
		},
	}}); err != nil {
		t.Fatal(err)
	}
	msgSvc := service.NewMessagePayloadService(msgRepo, service.NewAuditService(f.audits))
	msgSvc.SetNamespaceRepository(repository.NewNamespaceRepository(f.db))
	f.registry.messages = msgSvc
	server := f.server(t)

	if res := mustCallMCPTool(t, server, "beacon.messages.payload.view", map[string]any{
		"messageId": messageID,
	}); !res.IsError {
		t.Fatal("消息正文查看未填写理由必须被拒绝")
	}
	if res := mustCallMCPTool(t, server, "beacon.messages.payload.view", map[string]any{
		"reason": "排查范围外消息", "messageId": messageID, "namespaceId": strconv.FormatUint(uint64(dev.ID), 10),
	}); !res.IsError {
		t.Fatal("观察范围外的消息正文查看必须被拒绝")
	}
	out := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.messages.payload.view", map[string]any{
		"reason": "排查消息正文", "messageId": messageID, "namespaceId": strconv.FormatUint(uint64(prod.ID), 10),
	}))
	if out["payload"] != payload || out["sha256"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("消息正文查看返回异常：%v", out)
	}
	var logs []model.AuditLog
	if err := f.db.Where("action = ?", model.ActionMessagePayloadView).Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].TargetRef != messageID || strings.Contains(logs[0].Detail, payload) || strings.Contains(logs[0].Detail, "排查消息正文") {
		t.Fatalf("消息正文查看应仅写入一条不含正文与原因文本的审计：%+v", logs)
	}
}
