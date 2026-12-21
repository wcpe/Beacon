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
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func TestMCPAssetDeliveryWithdraw(t *testing.T) {
	f := newAssetMCPFixture(t, false)
	id := f.seedOrder(t, f.nsID, "测试变更单", model.ChangeOrderStatusDraft, "")
	f.seedServer(t, f.nsID, "t-1")
	scope, version := model.ConfigScopeZone, uint(1)
	f.seed(t, &model.ChangeOrderItem{OrderID: id, Kind: model.ChangeItemKindConfigChange, ConfigScopeKind: &scope, ConfigScopeID: &f.zoneID, ConfigToVersionID: &version})
	view := f.ok(t, "beacon.delivery.order.submit", map[string]any{"orderId": id, "idempotencyKey": "submit-asset", "reason": "进入统一审批"})
	args := map[string]any{"namespaceId": f.dev, "orderId": id, "approvalRequestId": view["approvalRequestId"]}
	f.deny(t, deliveryWithdraw, args)
	args["namespaceId"] = f.ns
	other := auth.MCPPrincipal("another", "其他客户端", model.MCPClientProfileAutomation)
	if got := mustCallMCPTool(t, f.registry.NewMCPServer(other), deliveryWithdraw, args); !got.IsError {
		t.Fatal("不得撤回他人提交的变更单")
	}
	result := f.ok(t, deliveryWithdraw, args)
	if result["status"] != model.ChangeOrderStatusDraft || result["approvalStatus"] != model.ApprovalStatusWithdrawn || f.orderRow(t, id).Status != model.ChangeOrderStatusDraft {
		t.Fatal(result)
	}
	f.deny(t, deliveryWithdraw, args)
	f.auditCount(t, model.ActionDeliveryOrderWithdraw, 1)
}

func TestMCPAssetDeliveryOrderHistory(t *testing.T) {
	f := newAssetMCPFixture(t, false)
	id := f.seedOrder(t, f.nsID, "正文不可见", model.ChangeOrderStatusCompleted, "same")
	dev := f.seedOrder(t, f.devNSID, "另一环境", model.ChangeOrderStatusCompleted, "same")
	now := time.Now().UTC()
	later := now.Add(time.Minute)
	f.seed(t, &model.ChangeTarget{OrderID: id, ServerID: "t-1", Status: model.ChangeTargetStatusActivated, ActivatedAt: &now})
	f.seed(t, &model.ChangeTarget{OrderID: dev, ServerID: "t-1", Status: model.ChangeTargetStatusActivated, ActivatedAt: &later})
	in := map[string]any{"namespaceId": f.ns, "serverIds": []string{"t-1"}}
	if got := f.ok(t, deliveryVersions, in); !strings.Contains(fmt.Sprint(got), fmt.Sprint("orderId:", id)) {
		t.Fatal(got)
	}
	f.deny(t, deliveryVersions, map[string]any{"namespaceId": f.ns, "serverIds": []string{}})
	record := &model.ChangeRollbackRecord{OrderID: id, Kind: "targets", TargetCount: 1, Reason: "正文不可见", Operator: "发起人"}
	f.seed(t, record)
	f.seed(t, &model.ChangeRollbackRecordTarget{RecordID: record.ID, ServerID: "t-1", Result: "failed", Error: "正文不可见"})
	args := map[string]any{"namespaceId": f.ns, "orderId": id}
	if got := f.ok(t, deliveryRecords, args); got["total"] != float64(1) || !strings.Contains(fmt.Sprint(got), "failed") {
		t.Fatal(got)
	}
	f.seedServer(t, f.nsID, "t-1")
	f.file(t, f.nsID, "same", assetTestPath, "a")
	f.file(t, f.nsID, "t-1", assetTestPath, "b")
	path, action := assetTestPath, model.ChangeItemActionUpdate
	item := &model.ChangeOrderItem{OrderID: id, Kind: model.ChangeItemKindFileDiff, Path: &path, Action: &action}
	f.seed(t, item)
	if got := f.ok(t, deliveryFileItems, args); !strings.Contains(fmt.Sprint(got), fmt.Sprint("itemId:", item.ID)) {
		t.Fatal(got)
	}
	for _, name := range []string{deliveryRecords, deliveryFileItems} {
		f.deny(t, name, map[string]any{"namespaceId": f.dev, "orderId": id})
	}
	compare := maps.Clone(args)
	compare["itemId"], compare["serverId"] = item.ID, "t-1"
	if got := f.ok(t, deliveryFileDiff, compare); got["differs"] != true || got["sourcePresent"] != true || got["targetPresent"] != true {
		t.Fatal(got)
	}
	compare["serverId"] = "outside"
	f.deny(t, deliveryFileDiff, compare)
	var n int64
	if err := f.db.Model(&model.AgentCommand{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatal("交付差异摘要不应下发正文读取命令")
	}
}

func TestMCPAssetDeliveryNormalAndStaleTargets(t *testing.T) {
	for _, mode := range []string{"普通审批", "环境映射漂移", "执行开关关闭", "审计失败"} {
		t.Run(mode, func(t *testing.T) {
			f := newAssetMCPFixture(t, mode != "普通审批")
			args := map[string]any{"namespaceId": f.ns, "envId": f.env, "serverIds": []string{"same"}, "reason": "校准索引", "idempotencyKey": "once"}
			first := f.ok(t, assetRescan, args)
			id := first["approvalRequestId"]
			if first["status"] == model.ApprovalStatusSucceeded || id == nil || len(f.notified) != 0 {
				t.Fatal(first)
			}
			switch mode {
			case "普通审批":
				if first["status"] != model.ApprovalStatusPending || f.ok(t, assetRescan, args)["approvalRequestId"] != id {
					t.Fatal(first)
				}
				update := map[string]any{"patterns": []string{"**/protected.yml"}, "expectedVersion": 0, "confirmation": service.SettingAssetsSensitivePathPatterns, "reason": "替换规则", "idempotencyKey": "rules-pending"}
				if got := f.ok(t, assetRuleUpdate, update); got["status"] != model.ApprovalStatusPending {
					t.Fatal(got)
				}
			case "环境映射漂移":
				if err := f.db.Where("env_id = ?", f.envID).Delete(&model.EnvNamespace{}).Error; err != nil {
					t.Fatal(err)
				}
			case "执行开关关闭":
				f.adapters.SetFeatureGateEnabled(authz.FeatureConfigDelivery, false)
			case "审计失败":
				if err := f.db.Exec(`CREATE TRIGGER reject_rescan BEFORE INSERT ON audit_log WHEN NEW.action='asset.rescan' BEGIN SELECT RAISE(ABORT, '审计失败'); END`).Error; err != nil {
					t.Fatal(err)
				}
			}
			if mode != "普通审批" {
				if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil {
					t.Fatalf("执行失败应收敛：%d %v", n, err)
				}
				if result := f.ok(t, "beacon.approvals.own.get", map[string]any{"requestId": id}); result["status"] != model.ApprovalStatusFailed {
					t.Fatal(result)
				}
			}
			var n int64
			if err := f.db.Model(&model.AgentCommand{}).Count(&n).Error; err != nil || n != 0 || len(f.notified) != 0 {
				t.Fatal("不得产生下发和通知")
			}
			f.auditCount(t, model.ActionAssetRescan, 0)
		})
	}
}
