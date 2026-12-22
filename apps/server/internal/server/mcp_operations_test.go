package server

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/config"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
	"github.com/wcpe/Beacon/apps/server/internal/update"
)

// 所有网络相关方法都由内存替身截住；版本检查和诊断均不得触发真实下载、回滚或外部请求。
type operationsFakeUpdate struct {
	checks int
	fail   bool
}

func (u *operationsFakeUpdate) CheckForUpdate(_ context.Context, ch update.Channel, _, _, _ string) (update.CheckResult, error) {
	u.checks++
	if u.fail || ch != update.ChannelStable {
		return update.CheckResult{}, errors.New(observeSecret)
	}
	return update.CheckResult{CurrentVersion: "v1.0.0", LatestVersion: "v2.0.0", HasUpdate: true, ReleaseURL: observeSecret, ReleaseNotes: observeSecret}, nil
}

func (*operationsFakeUpdate) ApplyUpdate(context.Context, update.Channel, string, string, string) error {
	panic("测试禁止触发真实更新")
}

func (*operationsFakeUpdate) Snapshot() update.Progress {
	return update.Progress{Phase: update.PhaseIdle, Error: observeSecret}
}

func (u *operationsFakeUpdate) TestProxy(context.Context, string) error {
	if u.fail {
		return errors.New(observeSecret)
	}
	return nil
}

func (*operationsFakeUpdate) RollbackAvailable() bool { return true }
func (*operationsFakeUpdate) Rollback(string, string) error {
	panic("测试禁止触发回滚")
}

type operationsWaiters struct{}

func (operationsWaiters) WaiterCount() int { return 1 }

func newMCPOperationsFixture(t *testing.T) (*alertMCPFixture, *operationsFakeUpdate) {
	t.Helper()
	f := newAlertMCPFixture(t)
	if err := f.db.AutoMigrate(&model.Setting{}, &model.APIKey{}, &model.AgentCommand{}, &model.ArchiveJob{}, &model.ArchiveJobItem{},
		&model.ApprovalRequest{}, &model.ApprovalExecutionReceipt{}, &model.MCPOAuthClient{}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{service.SettingUpdateProxyURL, service.SettingAlertWebhookURL} {
		if err := f.db.Create(&model.Setting{Key: key, Value: "https://example.invalid/" + observeSecret, ValueType: model.SettingValueTypeString, Version: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	settings, err := service.NewSettingsService(f.db, repository.NewSettingRepository(f.db), f.audits)
	if err != nil {
		t.Fatal(err)
	}
	db, err := f.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	reg := runtime.NewRegistry()
	core := &operationsFakeUpdate{}
	r := f.registry
	r.settings, r.updates = settings, service.NewUpdateService(core, settings)
	r.apiKeys = service.NewAPIKeyService(f.db, repository.NewAPIKeyRepository(f.db), f.audits)
	r.management.System = service.NewSystemService("v1.0.0", time.Now(), db, reg, nil, nil)
	w := operationsWaiters{}
	r.management.Observability = service.NewObservabilityService(db, reg, w, w, w, w, repository.NewAgentCommandRepository(f.db))
	cold, err := store.Open(config.DatabaseConfig{Driver: "sqlite", DSN: "file:operations_cold_" + t.Name() + "?mode=memory&cache=shared", MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close(cold) })
	r.management.Archive = service.NewArchiveService(f.db, cold, store.ArchiveInfo{Mode: store.ArchiveModeSameInstance, DSNMasked: observeSecret, Database: observeSecret}, repository.NewArchiveJobRepository(f.db), settings, f.audits)
	registry := authz.NewApprovalRegistry()
	service.RegisterMCPArchiveApproval(registry, r.management.Archive)
	r.approvals = service.NewApprovalService(f.db, repository.NewApprovalRequestRepository(f.db), f.audits, registry)
	r.updates.SetApprovalService(r.approvals)
	return f, core
}

func TestMCPOperationsSettingsAndCredentials(t *testing.T) {
	f, _ := newMCPOperationsFixture(t)
	key := &model.APIKey{Name: "自动化", KeyHash: observeSecret, KeyPrefix: observeSecret, Role: "readonly"}
	if err := f.db.Create(key).Error; err != nil {
		t.Fatal(err)
	}
	srv := f.server(t)
	keys := observeOK(t, srv, "credentials.api-key.list", map[string]any{})
	if items := mcpItems(t, keys); len(items) != 1 || items[0]["status"] != "active" || items[0]["id"] != float64(key.ID) {
		t.Fatalf("密钥清单状态不正确：%v", keys)
	}
	observeRejected(t, srv, "credentials.api-key.list", map[string]any{"page": -1})
	observeOK(t, srv, "credentials.api-key.revoke", map[string]any{"id": key.ID})
	observeRejected(t, srv, "credentials.api-key.revoke", map[string]any{"id": key.ID})
	keys = observeOK(t, srv, "credentials.api-key.list", map[string]any{})
	if mcpItems(t, keys)[0]["status"] != "revoked" || f.auditTotal(t, model.ActionAPIKeyRevoke) != 1 {
		t.Fatal("吊销后应立即不可用且只审计一次")
	}
	items := mcpItems(t, observeOK(t, srv, "system.settings.list", map[string]any{"pageSize": 100}))
	masked := 0
	for _, item := range items {
		if item["key"] == service.SettingAlertWebhookURL || item["key"] == service.SettingUpdateProxyURL {
			if item["value"] != nil || item["configured"] != true || item["default"] != nil {
				t.Fatalf("含凭据或地址的设置只能提供是否已配置：%v", item)
			}
			masked++
		}
	}
	if masked != 2 {
		t.Fatal("两项含地址的设置都应提供受控元数据")
	}
	for _, key := range []string{service.SettingHealthTTLSec, service.SettingDeliveryApproverSeparationEnabled, "development-mode", service.SettingUpdateProxyURL} {
		observeRejected(t, srv, "system.settings.update", map[string]any{"key": key, "value": "false"})
	}
	observeOK(t, srv, "system.settings.update", map[string]any{"key": service.SettingMetricEnabled, "value": "false"})
	if f.registry.settings.GetBool(service.SettingMetricEnabled) || f.auditTotal(t, model.ActionSettingsUpdate) != 1 {
		t.Fatal("普通设置必须写入并审计，其他请求不得生效")
	}
	observeRejected(t, srv, "system.settings.list", map[string]any{"page": -1})
}

// 验证新增提醒阈值走现有高影响设置链路，提审本身不改变消费者读到的值。
func TestMCPOperationsWarningSettings(t *testing.T) {
	f, _ := newDevelopmentMCPFixture(t)
	settings := f.registry.settings
	if err := settings.SeedFromConfig(config.Default()); err != nil {
		t.Fatal(err)
	}
	srv := f.server(t)
	rows := mcpItems(t, observeOK(t, srv, "system.settings.list", map[string]any{"pageSize": 100}))
	worker := service.NewApprovalWorker(f.registry.approvals)
	for _, key := range []string{"alert.health-repeat-interval-sec", "connection.clock-skew-warn-sec"} {
		index := slices.IndexFunc(rows, func(row map[string]any) bool { return row["key"] == key })
		if index < 0 || rows[index]["dangerous"] != true || rows[index]["directAllowed"] != false {
			t.Fatalf("%s 应在高影响设置中展示且禁止直写", key)
		}
		observeRejected(t, srv, "system.settings.update", map[string]any{"key": key, "value": "90"})
		view := observeOK(t, srv, "system.settings.update-dangerous", map[string]any{
			"key": key, "value": "90", "reason": "调整告警阈值", "idempotencyKey": "warn-" + key,
		})
		if view["status"] != model.ApprovalStatusExecuting || settings.GetInt(key) != 300 {
			t.Fatalf("%s 在执行前应沿用默认值", key)
		}
		if n, err := worker.RunOnce(); err != nil || n != 1 || settings.GetInt(key) != 90 {
			t.Fatalf("%s 提交后设置缓存未更新：%d，%v", key, n, err)
		}
	}
	if got := len(f.auditClientIPs(t, model.ActionSettingsUpdate)); got != 2 {
		t.Fatalf("两项设置变更应恰好记录两条审计，实际 %d", got)
	}
}

func TestMCPOperationsSystemAndUpdates(t *testing.T) {
	f, core := newMCPOperationsFixture(t)
	srv := f.server(t)
	if status := observeOK(t, srv, "system.status.get", map[string]any{}); status["version"] != "v1.0.0" {
		t.Fatal(status)
	}
	if data := observeOK(t, srv, "system.observability.get", map[string]any{}); data["longpoll"].(map[string]any)["total"] != float64(4) {
		t.Fatal(data)
	}
	if out := observeOK(t, srv, "system.update.status", map[string]any{}); out["phase"] != "idle" || out["rollbackAvailable"] != true {
		t.Fatal(out)
	}
	for range 2 {
		if out := observeOK(t, srv, "system.update.check", map[string]any{}); out["hasUpdate"] != true || out["latestVersion"] != "v2.0.0" {
			t.Fatal(out)
		}
	}
	if core.checks != 1 {
		t.Fatal("检查版本须优先复用缓存")
	}
	if out := observeOK(t, srv, "system.update.proxy-test", map[string]any{}); out["ok"] != true {
		t.Fatal(out)
	}
	core.fail = true
	if out := observeOK(t, srv, "system.update.check", map[string]any{"force": true}); out["status"] != "check-failed" {
		t.Fatal(out)
	}
	if out := observeOK(t, srv, "system.update.proxy-test", map[string]any{}); out["ok"] != false {
		t.Fatal(out)
	}
	if out := observeOK(t, srv, "system.update.cancel", map[string]any{}); out["cancelRequested"] != false {
		t.Fatal("空闲时取消应是无副作用的空操作")
	}
	for _, tool := range []string{"system.status.get", "system.observability.get", "system.update.check", "system.update.status", "system.update.proxy-test", "system.update.cancel"} {
		observeRejected(t, srv, tool, map[string]any{"url": "https://example.invalid"})
	}
}

func TestMCPOperationsArchiveSDK(t *testing.T) {
	f, _ := newMCPOperationsFixture(t)
	srv := f.server(t)
	info := observeOK(t, srv, "archive.overview.get", map[string]any{})
	if info["target"].(map[string]any)["reachable"] != true {
		t.Fatalf("应返回归档库的可达状态：%v", info)
	}
	observeRejected(t, srv, "archive.overview.get", map[string]any{"dsn": "invalid"})
	observeRejected(t, srv, "archive.jobs.create", map[string]any{"mode": "execute", "domains": []string{}})
	observeRejected(t, srv, "archive.jobs.create", map[string]any{"mode": "execute", "domains": []string{"invalid"}})
	args := map[string]any{"mode": "dry_run", "domains": []string{"mcp_invocation"}}
	job := observeOK(t, srv, "archive.jobs.create", args)
	if job["status"] != "pending" || f.auditTotal(t, model.ActionArchiveJobCreate) != 1 {
		t.Fatalf("创建仅为受理：%v", job)
	}
	observeRejected(t, srv, "archive.jobs.create", args)
	observeRejected(t, srv, "archive.jobs.list", map[string]any{"mode": "invalid"})
	page := observeOK(t, srv, "archive.jobs.list", map[string]any{"mode": "dry_run", "pageSize": 1})
	if page["total"] != float64(1) || mcpItems(t, page)[0]["id"] != job["id"] {
		t.Fatalf("任务分页错误：%v", page)
	}
	byID := map[string]any{"id": job["id"]}
	observeRejected(t, srv, "archive.jobs.get", map[string]any{"id": 0})
	if detail := observeOK(t, srv, "archive.jobs.get", byID); detail["status"] != "pending" || detail["total"] != float64(0) {
		t.Fatal(detail)
	}
	retry := map[string]any{"id": job["id"], "idempotencyKey": "mcp-retry", "reason": "续跑"}
	observeRejected(t, srv, "archive.jobs.retry", retry)
	if cancelled := observeOK(t, srv, "archive.jobs.cancel", byID); cancelled["status"] != "cancelled" || f.auditTotal(t, model.ActionArchiveJobCancel) != 1 {
		t.Fatal(cancelled)
	}
	observeRejected(t, srv, "archive.jobs.cancel", byID)
	failed := &model.ArchiveJob{Status: model.ArchiveJobFailed, Mode: model.ArchiveModeExecute, Trigger: model.ArchiveTriggerManual, Domains: `["metric_sample"]`, Error: observeSecret}
	if err := f.db.Create(failed).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.ArchiveJobItem{JobID: failed.ID, Domain: "metric_sample", TargetTable: "metric_sample_20261201", Phase: model.ArchiveItemFailed, Error: observeSecret, Cursor: observeSecret}).Error; err != nil {
		t.Fatal(err)
	}
	failedDetail := observeOK(t, srv, "archive.jobs.get", map[string]any{"id": failed.ID})
	if failedDetail["hasError"] != true || len(mcpItems(t, failedDetail)) != 1 {
		t.Fatalf("失败任务需要可定位进度：%v", failedDetail)
	}
	retry["id"] = failed.ID
	approval := observeOK(t, srv, "archive.jobs.retry", retry)
	if approval["status"] != "pending" || approval["approvalRequestId"] == "" || f.auditTotal(t, model.ActionArchiveJobRetry) != 0 {
		t.Fatalf("恢复任务需先审批：%v", approval)
	}
}

func TestMCPOperationsArchiveDevelopment(t *testing.T) {
	f, _ := newMCPOperationsFixture(t)
	registry := authz.NewApprovalRegistry()
	registry.SetMCPDevelopmentPolicy(MCPDevelopmentOperationAllowed)
	service.RegisterMCPArchiveApproval(registry, f.registry.management.Archive)
	f.registry.approvals = service.NewApprovalService(f.db, repository.NewApprovalRequestRepository(f.db), f.audits, registry)
	if err := f.db.Create(&model.MCPOAuthClient{ClientID: f.principal.ID, Profile: f.principal.Role, Status: model.MCPClientStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	job := &model.ArchiveJob{Status: model.ArchiveJobFailed, Mode: model.ArchiveModeDryRun, Domains: `["mcp_invocation"]`, Trigger: model.ArchiveTriggerManual}
	if err := f.db.Create(job).Error; err != nil {
		t.Fatal(err)
	}
	srv := f.server(t)
	retry := map[string]any{"id": job.ID, "idempotencyKey": "mcp-retry", "reason": "续跑原任务"}
	first := observeOK(t, srv, "archive.jobs.retry", retry)
	if first["status"] != "executing" || first["executionPolicy"] != model.ApprovalPolicyMCPDevelopment || f.auditTotal(t, model.ActionArchiveJobRetry) != 0 {
		t.Fatalf("开发模式仅免人工步骤，仍须等待执行器：%v", first)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil {
		t.Fatalf("任务未执行：%d，%v", n, err)
	}
	again := observeOK(t, srv, "archive.jobs.retry", retry)
	if again["approvalRequestId"] != first["approvalRequestId"] || again["status"] != "succeeded" || again["resultRef"] == "" || f.auditTotal(t, model.ActionArchiveJobRetry) != 1 {
		t.Fatalf("重放只能返回原回执：%v", again)
	}
	if out := observeOK(t, srv, "archive.jobs.get", map[string]any{"id": job.ID}); out["status"] != "running" {
		t.Fatalf("恢复执行成功不等同归档成功：%v", out)
	}
	retry["reason"] = "不同请求"
	observeRejected(t, srv, "archive.jobs.retry", retry)
}

func TestMCPOperationsEffectiveSettingsPolicy(t *testing.T) {
	f, _ := newMCPOperationsFixture(t)
	old := auth.MCPProductionModeEnabled()
	t.Cleanup(func() { auth.SetMCPProductionMode(old) })
	for _, tc := range []struct {
		profile            string
		production, direct bool
	}{
		{model.MCPClientProfileObserver, false, false},
		{model.MCPClientProfileAutomation, true, false},
		{model.MCPClientProfileAutomation, false, true},
	} {
		auth.SetMCPProductionMode(tc.production)
		srv := f.registry.NewMCPServer(auth.MCPPrincipal("test", "测试", tc.profile))
		items := mcpItems(t, observeOK(t, srv, "system.settings.list", map[string]any{"pageSize": 100}))
		seen := false
		for _, row := range items {
			if row["key"] == service.SettingMetricEnabled {
				seen = true
				if row["directAllowed"] != tc.direct {
					t.Errorf("主体 %s，生产=%v，直写标记应为 %v", tc.profile, tc.production, tc.direct)
				}
			}
		}
		if !seen {
			t.Fatal("应返回采样开关元数据")
		}
	}
}

func TestMCPOperationsProfileAndProduction(t *testing.T) {
	old := auth.MCPProductionModeEnabled()
	t.Cleanup(func() { auth.SetMCPProductionMode(old) })
	for _, mode := range []bool{false, true} {
		auth.SetMCPProductionMode(mode)
		for _, profile := range []string{model.MCPClientProfileObserver, model.MCPClientProfileAutomation} {
			names := MCPToolNames(profile)
			for _, tool := range mcpOperationsCatalog {
				want := (!tool.AutomationOnly || profile == model.MCPClientProfileAutomation) && (!mode || tool.RiskLevel != MCPRiskCritical)
				if slices.Contains(names, tool.Name) != want {
					t.Fatalf("工具 %s 与角色 %s、生产模式 %v 不匹配", tool.Name, profile, mode)
				}
			}
		}
	}
}
