package server

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/longpoll"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

const (
	assetSearch       = "beacon.assets.index.search"
	assetScans        = "beacon.assets.scan-status.list"
	assetCompare      = "beacon.assets.index.compare"
	assetRescan       = "beacon.assets.index.rescan"
	assetReceipt      = "beacon.assets.rescan.get"
	assetRules        = "beacon.assets.sensitive-rules.get"
	assetRuleUpdate   = "beacon.assets.sensitive-rules.update"
	assetPreview      = "beacon.assets.preview.summary"
	assetDiff         = "beacon.assets.diff.summary"
	assetTestPath     = "plugins/Example/config.yml"
	deliveryVersions  = "beacon.delivery.versions.list"
	deliveryRecords   = "beacon.delivery.rollback.records"
	deliveryWithdraw  = "beacon.delivery.order.withdraw"
	deliveryFileItems = "beacon.delivery.file-items.list"
	deliveryFileDiff  = "beacon.delivery.file-diff.get"
)

type assetMCPFixture struct {
	*agentMCPFixture
	adapters *authz.ApprovalRegistry
	notified []string
}

type mcpAssetNotice func(string, string)

func (fn mcpAssetNotice) NotifyCommand(ns, serverID string) { fn(ns, serverID) }

func newAssetMCPFixture(t *testing.T, development bool) *assetMCPFixture {
	t.Helper()
	before := ConfigDeliveryFeatureEnabled()
	SetConfigDeliveryFeature(true)
	t.Cleanup(func() { SetConfigDeliveryFeature(before) })
	f := &assetMCPFixture{agentMCPFixture: newAgentMCPFixture(t, false), adapters: authz.NewApprovalRegistry()}
	if err := f.db.AutoMigrate(&model.Setting{}, &model.ChangeRollbackRecord{}, &model.ChangeRollbackRecordTarget{}); err != nil {
		t.Fatal(err)
	}
	if development {
		f.adapters.SetMCPDevelopmentPolicy(MCPDevelopmentOperationAllowed)
		f.seed(t, &model.MCPOAuthClient{ClientID: f.principal.ID, Profile: f.principal.Role, Status: model.MCPClientStatusActive})
	}
	f.adapters.SetFeatureGateEnabled(authz.FeatureConfigDelivery, true)
	reg := runtime.NewRegistry()
	if _, err := reg.Register(&runtime.Instance{Namespace: "prod", ServerID: "same", Role: "bukkit"}, time.Minute, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	commands := repository.NewAgentCommandRepository(f.db)
	assets := repository.NewFileAssetRepository(f.db)
	scans := repository.NewFileAssetScanRepository(f.db)
	index := service.NewAssetService(f.db, reg, assets, scans, commands, f.audits)
	index.SetNotifier(mcpAssetNotice(func(ns, serverID string) { f.notified = append(f.notified, ns+"/"+serverID) }))
	f.registry.management.AssetIndex = index
	// 内存模拟器只回传刚创建的读取命令，不访问文件系统。
	notify := mcpAssetNotice(func(ns, sid string) {
		cmd, err := f.registry.commands.FetchPending(ns, sid)
		if err != nil || cmd == nil || cmd.Type != model.CommandTypeAssetRead {
			t.Errorf("读取命令领取失败：%v", err)
			return
		}
		if err := f.registry.assets.ReceiveContent(ns, sid, cmd.ID, service.AssetContentPayload{Content: "正文不可见"}); err != nil {
			t.Errorf("回传失败：%v", err)
		}
	})
	f.registry.assets = service.NewAssetPreviewService(f.db, commands, assets, repository.NewSettingRepository(f.db), f.audits,
		longpoll.NewHub(), notify, f.registry.management.Instances)
	service.RegisterMCPAssetApprovalAdapters(f.adapters, index, f.registry.assets)
	service.RegisterDeliveryApprovalAdapter(f.adapters, f.orders, f.registry.delivery)
	f.registry.approvals = service.NewApprovalService(f.db, repository.NewApprovalRequestRepository(f.db), f.audits, f.adapters)
	f.orders.SetApprovalService(f.registry.approvals)
	f.srv = f.registry.NewMCPServer(f.principal)
	return f
}

func (f *assetMCPFixture) file(t *testing.T, nsID uint, id, path, digit string) {
	t.Helper()
	var srv model.Server
	if err := f.db.Where("namespace_id = ? AND server_id = ?", nsID, id).First(&srv).Error; err != nil {
		t.Fatal(err)
	}
	f.seed(t, &model.FileAsset{NamespaceID: nsID, ServerID: srv.ID, Path: path, Ext: "yml", IsText: true, SHA256: strings.Repeat(digit, 64), Size: 14, ScannedAt: time.Now().UTC()})
}

func TestMCPAssetDeliveryGates(t *testing.T) {
	f := newAssetMCPFixture(t, false)
	observer := auth.MCPPrincipal("observer", "观察者", model.MCPClientProfileObserver)
	reads := listRegisteredTools(t, f.registry, observer)
	writes := listRegisteredTools(t, f.registry, f.principal)
	SetConfigDeliveryFeature(false)
	hidden := listRegisteredTools(t, f.registry, f.principal)
	SetConfigDeliveryFeature(true)
	for _, name := range []string{assetSearch, assetCompare, assetScans, assetRules, assetRescan, assetRuleUpdate, assetPreview, assetDiff,
		assetReceipt, deliveryVersions, deliveryRecords, deliveryFileItems, deliveryFileDiff, deliveryWithdraw} {
		writeOnly := containsMCPTool([]string{assetRescan, assetRuleUpdate, assetPreview, assetDiff, deliveryWithdraw, assetReceipt}, name)
		if containsMCPTool(reads, name) == writeOnly || !containsMCPTool(writes, name) || containsMCPTool(hidden, name) {
			t.Errorf("角色或配置交付门禁不符：%s", name)
		}
	}
	auth.SetMCPProductionMode(true)
	t.Cleanup(func() { auth.SetMCPProductionMode(false) })
	if prod := listRegisteredTools(t, f.registry, f.principal); containsMCPTool(prod, assetRuleUpdate) || !containsMCPTool(prod, assetRescan) {
		t.Fatal("生产模式须隐藏可关闭敏感保护的操作")
	}
}

func TestMCPAssetDeliveryIndexAndSummaries(t *testing.T) {
	f := newAssetMCPFixture(t, false)
	f.file(t, f.nsID, "same", assetTestPath, "a")
	f.file(t, f.devNSID, "same", assetTestPath, "b")
	f.file(t, f.nsID, "same", "plugins/Example/secret.yml", "c")
	f.file(t, f.nsID, "same", "unmanaged/private-dir/data.yml", "c")
	f.seedServer(t, f.nsID, "other")
	var row model.Server
	if err := f.db.Where("namespace_id = ? AND server_id = ?", f.nsID, "same").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	f.seedAssetScan(t, f.nsID, row.ID)
	scope := map[string]any{"namespaceId": f.ns, "envId": f.env}
	for _, name := range []string{assetSearch, assetScans} {
		f.deny(t, name, map[string]any{"namespaceId": f.dev, "envId": f.env})
		args := maps.Clone(scope)
		args["pageSize"] = 1
		if page := f.ok(t, name, args); page["total"] == float64(0) || strings.Contains(fmt.Sprint(page), strings.Repeat("b", 64)) {
			t.Fatal(page)
		}
	}
	f.deny(t, assetSearch, map[string]any{"namespaceId": f.ns, "name": "config"})
	compare := maps.Clone(scope)
	compare["path"] = assetTestPath
	if got := f.ok(t, assetCompare, compare); got["missingCount"] != float64(1) || got["groupCount"] != float64(1) {
		t.Fatal(got)
	}
	compare["serverIds"] = []string{"same"}
	compare["zoneId"] = f.zoneID
	f.deny(t, assetCompare, compare)
	preview := maps.Clone(scope)
	preview["serverId"] = "same"
	for _, path := range []string{"unmanaged/private-dir/data.yml", "plugins/../server.properties", "plugins/Example/secret.yml", "plugins/unknown.yml"} {
		preview["path"] = path
		f.deny(t, assetPreview, preview)
	}
	preview["path"] = "plugins/Example/secret.yml"
	preview["reason"] = "测试敏感路径审计"
	if got := f.ok(t, assetPreview, preview); got["sensitive"] != true || got["size"] != float64(14) {
		t.Fatal(got)
	}
	diff := maps.Clone(scope)
	diff["left"] = map[string]any{"serverId": "same", "path": assetTestPath}
	diff["right"] = map[string]any{"serverId": "same", "path": "plugins/Example/secret.yml"}
	f.deny(t, assetDiff, diff)
	diff["reason"] = "比对两侧"
	if got := f.ok(t, assetDiff, diff); got["identical"] != false {
		t.Fatal(got)
	}
	// 旧命令只能定位本客户端、同空间且已完成的目标；仍重新执行敏感路径校验。
	legacy := map[string]any{"namespaceId": f.ns, "serverId": "same", "commandId": 1}
	f.deny(t, assetPreview, legacy)
	legacy["reason"] = "核对历史定位"
	f.ok(t, assetPreview, legacy)
	legacy["namespaceId"] = f.dev
	f.deny(t, assetPreview, legacy)
	legacy["namespaceId"] = f.ns
	other := auth.MCPPrincipal("other", "另一客户端", model.MCPClientProfileAutomation)
	if got := mustCallMCPTool(t, f.registry.NewMCPServer(other), assetPreview, legacy); !got.IsError {
		t.Fatal("不得按其他客户端命令定位文件")
	}
	f.auditCount(t, model.ActionAssetPreview, 2)
	f.auditCount(t, model.ActionAssetDiff, 1)
	if err := f.db.Exec(`CREATE TRIGGER reject_asset_read BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, '审计失败'); END`).Error; err != nil {
		t.Fatal(err)
	}
	f.deny(t, assetPreview, preview)
}

func (f *assetMCPFixture) apply(t *testing.T, name string, args map[string]any, want string) string {
	t.Helper()
	first := f.ok(t, name, args)
	id, _ := first["approvalRequestId"].(string)
	if id == "" || first["status"] != model.ApprovalStatusExecuting || len(f.notified) > 0 {
		t.Fatalf("无有效受理或过早通知：%v", first)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil {
		t.Fatalf("审批执行失败：%d %v", n, err)
	}
	if replay := f.ok(t, name, args); replay["approvalRequestId"] != id || replay["status"] != want {
		t.Fatalf("重放结果不符：%v", replay)
	}
	return id
}

func TestMCPAssetDeliveryRescan(t *testing.T) {
	f := newAssetMCPFixture(t, true)
	f.seedServer(t, f.nsID, "other")
	args := map[string]any{"namespaceId": f.ns, "envId": f.env, "serverIds": []string{"same", "unknown"}, "force": true, "reason": "校准索引", "idempotencyKey": "scan-v1"}
	f.deny(t, assetRescan, args)
	args["serverIds"] = []string{"same", "other"}
	id := f.apply(t, assetRescan, args, model.ApprovalStatusSucceeded)
	if fmt.Sprint(f.notified) != "[prod/same]" {
		t.Fatal(f.notified)
	}
	args["force"] = false
	f.deny(t, assetRescan, args)
	in := map[string]any{"namespaceId": f.ns, "approvalRequestId": id}
	view := f.ok(t, assetReceipt, in)
	if view["dispatched"] != float64(1) || view["offline"] != float64(1) || !strings.Contains(fmt.Sprint(view), "commandId:1") {
		t.Fatal(view)
	}
	other := auth.MCPPrincipal("another", "其他客户端", model.MCPClientProfileAutomation)
	if got := mustCallMCPTool(t, f.registry.NewMCPServer(other), assetReceipt, in); !got.IsError {
		t.Fatal("不可读取其他主体的重扫回执")
	}
	in["namespaceId"] = f.dev
	f.deny(t, assetReceipt, in)
	f.auditCount(t, model.ActionAssetRescan, 1)
}

func TestMCPAssetDeliveryRules(t *testing.T) {
	f := newAssetMCPFixture(t, true)
	got := f.ok(t, assetRules, map[string]any{})
	if got["version"] != float64(0) {
		t.Fatal(got)
	}
	args := map[string]any{"patterns": []string{"**/protected.yml"}, "expectedVersion": 0, "confirmation": "错误确认", "reason": "敏感规则复核", "idempotencyKey": "rules-v1"}
	f.deny(t, assetRuleUpdate, args)
	args["confirmation"] = service.SettingAssetsSensitivePathPatterns
	f.apply(t, assetRuleUpdate, args, model.ApprovalStatusSucceeded)
	if got := f.ok(t, assetRules, map[string]any{}); got["version"] != float64(1) || !strings.Contains(fmt.Sprint(got), "protected.yml") {
		t.Fatal(got)
	}
	args["idempotencyKey"] = "rules-v2"
	f.deny(t, assetRuleUpdate, args)
	args["expectedVersion"], args["patterns"] = 1, []string{}
	pending := f.ok(t, assetRuleUpdate, args)
	if _, err := f.registry.assets.PutSensitiveRules([]string{"**/concurrent.yml"}, "其他运维", "local"); err != nil {
		t.Fatal(err)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil {
		t.Fatalf("执行器未结算冲突：%d %v", n, err)
	}
	if result := f.ok(t, "beacon.approvals.own.get", map[string]any{"requestId": pending["approvalRequestId"]}); result["status"] != model.ApprovalStatusFailed {
		t.Fatal(result)
	}
	if got := f.ok(t, assetRules, map[string]any{}); !strings.Contains(fmt.Sprint(got), "concurrent.yml") {
		t.Fatal("审批不得覆盖其他人更新的规则")
	}
	f.auditCount(t, model.ActionAssetSensitiveRuleUpdate, 1)
}

func TestMCPAssetDeliveryManuallyApprovedReplay(t *testing.T) {
	f := newAssetMCPFixture(t, false)
	args := map[string]any{"patterns": []string{"**/protected.yml"}, "expectedVersion": 0, "confirmation": service.SettingAssetsSensitivePathPatterns, "reason": "敏感规则复核", "idempotencyKey": "manual-v1"}
	first := f.ok(t, assetRuleUpdate, args)
	id, _ := first["approvalRequestId"].(string)
	if first["status"] != model.ApprovalStatusPending || id == "" {
		t.Fatal(first)
	}
	if _, err := f.registry.approvals.Approve(id, auth.HumanPrincipal("审核员"), "local"); err != nil {
		t.Fatal(err)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil {
		t.Fatalf("审批执行异常：%d %v", n, err)
	}
	if got := f.ok(t, assetRuleUpdate, args); got["approvalRequestId"] != id || got["status"] != model.ApprovalStatusSucceeded {
		t.Fatalf("普通模式显式幂等重放应返回原票据：%v", got)
	}
	args["patterns"] = []string{}
	f.deny(t, assetRuleUpdate, args)
	f.auditCount(t, model.ActionAssetSensitiveRuleUpdate, 1)
}

func TestMCPAssetDeliveryRuleAuditRollback(t *testing.T) {
	f := newAssetMCPFixture(t, true)
	if err := f.db.Exec(`CREATE TRIGGER reject_rules BEFORE INSERT ON audit_log WHEN NEW.action='asset.sensitive_rule_update' BEGIN SELECT RAISE(ABORT, '审计失败'); END`).Error; err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"patterns": []string{}, "expectedVersion": 0, "confirmation": service.SettingAssetsSensitivePathPatterns, "reason": "验证审计", "idempotencyKey": "clear-v1"}
	id := f.apply(t, assetRuleUpdate, args, model.ApprovalStatusFailed)
	got := f.ok(t, assetRules, map[string]any{})
	if got["version"] != float64(0) || !strings.Contains(fmt.Sprint(got), "**/*secret*") {
		t.Fatal("审计失败时不得清空默认保护")
	}
	var n int64
	if err := f.db.Model(&model.ApprovalExecutionReceipt{}).Where("request_id = ?", id).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("失败动作不得记录成功回执：%d %v", n, err)
	}
}
