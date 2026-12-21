package server

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func TestMCPDevelopmentReplayAfterClosing(t *testing.T) {
	f, registry := newDevelopmentMCPFixture(t)
	args := map[string]any{"key": service.SettingHealthTTLSec, "value": "45", "reason": "调整超时", "idempotencyKey": "restart-ttl"}
	first := mcpStructuredMap(t, mustCallMCPTool(t, f.server(t), developmentSettingTool, args))
	worker := service.NewApprovalWorker(f.registry.approvals)
	if n, err := worker.RunOnce(); n != 1 || err != nil || f.registry.settings.GetInt(service.SettingHealthTTLSec) != 45 {
		t.Fatalf("未完成首次领域变更：%d，%v", n, err)
	}
	registry.SetMCPDevelopmentPolicy(nil)
	server := f.server(t)
	out := mcpStructuredMap(t, mustCallMCPTool(t, server, developmentSettingTool, args))
	if out["approvalRequestId"] != first["approvalRequestId"] || out["status"] != model.ApprovalStatusSucceeded || out["executionPolicy"] != model.ApprovalPolicyMCPDevelopment {
		t.Fatalf("关停后应只读返回原记录，不能重新冻结已改变的版本：%v", out)
	}
	args["value"] = "60"
	if got := mustCallMCPTool(t, server, developmentSettingTool, args); !got.IsError || !strings.Contains(mcpResultText(got), apperr.ErrIdempotencyKeyReused.Message) {
		t.Fatalf("关闭后同键异参必须保留冲突原因：%s", mcpResultText(got))
	}
	args["idempotencyKey"] = "ordinary-after-restart"
	ordinary := mcpStructuredMap(t, mustCallMCPTool(t, server, developmentSettingTool, args))
	if ordinary["status"] != model.ApprovalStatusPending || ordinary["executionPolicy"] != nil || ordinary["approvalRequestId"] == first["approvalRequestId"] {
		t.Fatalf("关停后新操作应走普通审批：%v", ordinary)
	}
	if n, err := worker.RunOnce(); n != 0 || err != nil || f.registry.settings.GetInt(service.SettingHealthTTLSec) != 45 {
		t.Fatalf("历史重放与新待办均不应再次执行：%d，%v", n, err)
	}
	args["value"], args["idempotencyKey"] = "45", "restart-ttl"
	auth.SetMCPProductionMode(true)
	t.Cleanup(func() { auth.SetMCPProductionMode(false) })
	if got := mustCallMCPTool(t, server, developmentSettingTool, args); !got.IsError || !strings.Contains(mcpResultText(got), mcpProductionModeRejectedReason) {
		t.Fatalf("历史开发票据也必须遵守当前生产门禁：%s", mcpResultText(got))
	}
}

func developmentDeliveryDraft(t *testing.T) (*deliveryWriteMCPFixture, *authz.ApprovalRegistry, map[string]any) {
	t.Helper()
	wasEnabled := ConfigDeliveryFeatureEnabled()
	t.Cleanup(func() { SetConfigDeliveryFeature(wasEnabled) })
	SetConfigDeliveryFeature(true)
	f, registry := newDevelopmentMCPFixture(t)
	id := f.seedOrder(t, f.nsID, "待办草稿", model.ChangeOrderStatusDraft, "")
	f.seedServer(t, f.nsID, "t-1")
	scope, version := model.ConfigScopeZone, uint(1)
	if err := f.db.Create(&model.ChangeOrderItem{OrderID: id, Kind: model.ChangeItemKindConfigChange, ConfigScopeKind: &scope, ConfigScopeID: &f.zoneID, ConfigToVersionID: &version}).Error; err != nil {
		t.Fatal(err)
	}
	return f, registry, map[string]any{"orderId": id, "reason": "确认操作", "idempotencyKey": "dev-snapshot"}
}

func assertDeliveryReplay(t *testing.T, first, replay map[string]any, status string) {
	t.Helper()
	if replay["status"] != status {
		t.Fatalf("重放状态应为 %s：%v", status, replay)
	}
	for _, key := range []string{"approvalRequestId", "orderId", "impactSummary", "operation", "executionPolicy"} {
		if first[key] == nil || !reflect.DeepEqual(replay[key], first[key]) {
			t.Fatalf("重放字段 %s 与原票据不一致：%v / %v", key, replay, first)
		}
	}
}

func TestMCPDevelopmentReplayDeletedDelivery(t *testing.T) {
	f, registry, args := developmentDeliveryDraft(t)
	const tool = "beacon.delivery.order.delete"
	server := f.server(t)
	first := mcpStructuredMap(t, mustCallMCPTool(t, server, tool, args))
	if summary, ok := first["impactSummary"].(map[string]any); !ok || summary["payloadConfigs"] != float64(1) {
		t.Fatalf("首次票据须含删除前的配置计数：%v", first)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil || len(f.auditClientIPs(t, model.ActionDeliveryOrderDelete)) != 1 {
		t.Fatalf("删除应实际生效一次：%d，%v", n, err)
	}
	for _, disabled := range []bool{false, true} {
		if disabled {
			registry.SetMCPDevelopmentPolicy(nil)
			server = f.server(t)
		}
		replay := mcpStructuredMap(t, mustCallMCPTool(t, server, tool, args))
		assertDeliveryReplay(t, first, replay, model.ApprovalStatusSucceeded)
	}
	other := auth.MCPPrincipal("other-client", "另一个自动化客户端", model.MCPClientProfileAutomation)
	if err := f.db.Create(&model.MCPOAuthClient{ClientID: other.ID, Profile: other.Role, Status: model.MCPClientStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	requestID, _ := first["approvalRequestId"].(string)
	if got := mustCallMCPTool(t, f.registry.NewMCPServer(other), tool, args); !got.IsError || strings.Contains(mcpResultText(got), requestID) {
		t.Fatal("其他已授权客户端也不能通过同键同参探知原申请结果")
	}
	registry.SetFeatureGateEnabled(authz.FeatureConfigDelivery, false)
	if got := mustCallMCPTool(t, server, tool, args); !got.IsError {
		t.Fatal("关闭领域后不可经旧票据绕过功能开关")
	}
	registry.SetFeatureGateEnabled(authz.FeatureConfigDelivery, true)
	if err := f.db.Model(&model.MCPOAuthClient{}).Where("client_id = ?", f.principal.ID).Update("status", model.MCPClientStatusRevoked).Error; err != nil {
		t.Fatal(err)
	}
	if got := mustCallMCPTool(t, server, tool, args); !got.IsError {
		t.Fatal("已吊销的主体不可再读取开发票据")
	}
}

func TestMCPDevelopmentConcurrentDeliverySubmit(t *testing.T) {
	f, _, args := developmentDeliveryDraft(t)
	const tool = "beacon.delivery.order.submit"
	// 两次独立 SDK 调用都先得到查无旧票据的结果，再竞争同一张草稿，稳定复现冻结窗口。
	ready := make(chan struct{})
	var lookups atomic.Int32
	if err := f.db.Callback().Query().After("gorm:query").Register("test:sync_initial_lookup", func(tx *gorm.DB) {
		if tx.Statement.Table != "approval_request" || !errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return
		}
		switch lookups.Add(1) {
		case 1:
			select {
			case <-ready:
			case <-time.After(5 * time.Second):
				t.Error("并发申请未同时到达首次查重")
			}
		case 2:
			close(ready)
		}
	}); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result *mcp.CallToolResult
		err    error
	}
	results := make(chan outcome, 2)
	for range 2 {
		session := connectMCPTestSession(t, f.server(t))
		go func() {
			out, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
			results <- outcome{out, err}
		}()
	}
	first, second := <-results, <-results
	if lookups.Load() < 2 || first.err != nil || second.err != nil || first.result.IsError || second.result.IsError {
		t.Fatalf("并发提交不能误判为状态冲突：%v %s / %v %s", first.err, mcpResultText(first.result), second.err, mcpResultText(second.result))
	}
	assertDeliveryReplay(t, mcpStructuredMap(t, first.result), mcpStructuredMap(t, second.result), model.ApprovalStatusExecuting)
	if len(f.auditClientIPs(t, model.ActionDeliveryOrderSubmit)) != 1 || len(f.auditClientIPs(t, model.ActionApprovalDevelopmentAccept)) != 1 {
		t.Fatal("同一草稿只允许一次冻结和一次策略受理")
	}
	args["reason"] = "不同原因"
	if got := mustCallMCPTool(t, f.server(t), tool, args); !got.IsError || !strings.Contains(mcpResultText(got), apperr.ErrIdempotencyKeyReused.Message) {
		t.Fatalf("同键异参必须保留冲突原因：%s", mcpResultText(got))
	}
	args["idempotencyKey"] = "second-submission"
	if got := mustCallMCPTool(t, f.server(t), tool, args); !got.IsError || !strings.Contains(mcpResultText(got), "状态") {
		t.Fatalf("新键触发的真实状态冲突不得被重放逻辑覆盖：%s", mcpResultText(got))
	}
}

func TestMCPDevelopmentReplayAgentScopeAndFailure(t *testing.T) {
	req := &model.ApprovalRequest{
		OperationKind: authz.OperationAgentSettingsDangerous, OperationKey: authz.OperationAgentSettingsDangerous,
		ResourceID: "prod/game-1", Status: model.ApprovalStatusFailed, FailureSummary: strings.Repeat("域校验未通过", 45),
		DeciderType: model.ApprovalDeciderMCPDevelopment, Payload: "不得回传配置正文",
	}
	result, view, err := mcpDevelopmentReplayResult(req)
	if err != nil || result.IsError || view["scopeLabel"] != req.ResourceID || view["failureSummary"] != req.FailureSummary || view["payload"] != nil {
		t.Fatalf("重放单条失败结果须保留原作用域和完整脱敏原因：%v，%v", view, err)
	}
}

func TestMCPDevelopmentReplayLifecyclePreservesOperationKey(t *testing.T) {
	f, registry := newDevelopmentMCPFixture(t)
	registry.Register(authz.OperationNamespaceArchive, authz.TransactionalAdapterFunc(func(*gorm.DB, authz.ApprovalRequest, authz.Permit) (func(), error) { return nil, nil }))
	server := newEmptyMCPServer()
	const tool = "beacon.lifecycle.namespace.archive"
	f.registry.registerLifecycleTool(server, tool, "提交命名空间归档审批申请", f.principal,
		func(id uint, p service.NamespaceLifecycleParams, principal auth.Principal, key string) (service.ApprovalTicketView, error) {
			req, err := f.registry.approvals.Request(authz.Operation{Kind: authz.OperationNamespaceArchive, Resource: model.TargetTypeNamespace,
				ResourceID: strconv.FormatUint(uint64(id), 10), Reason: p.Reason, IdempotencyKey: key}, map[string]any{"namespaceId": id}, principal, "mcp")
			return service.ApprovalTicketView{ApprovalRequestID: req.RequestID, Status: req.Status, OperationKey: req.OperationKey}, err
		}, func(in mcpLifecycleInput) uint { return in.NamespaceID }, "")
	args := map[string]any{"namespaceId": f.nsID, "serverRowId": 0, "confirmationCode": "", "confirmationServerId": "", "reason": "归档", "idempotencyKey": "archive"}
	first := mcpStructuredMap(t, mustCallMCPTool(t, server, tool, args))
	replay := mcpStructuredMap(t, mustCallMCPTool(t, server, tool, args))
	if replay["approvalRequestId"] != first["approvalRequestId"] || replay["operationKey"] != authz.OperationNamespaceArchive || replay["operationKey"] != first["operationKey"] {
		t.Fatalf("生命周期票据重放应保留原 operationKey：%v / %v", first, replay)
	}
}

func TestMCPDevelopmentReplayCenterTicket(t *testing.T) {
	for _, kind := range []string{authz.OperationConfigFileTrash, authz.OperationConfigFileRestore, authz.OperationConfigFilePurge, authz.OperationConfigVersionRollback} {
		req := model.ApprovalRequest{RequestID: "apr_test", OperationKind: kind, OperationKey: kind, ResourceID: "101", Status: model.ApprovalStatusSucceeded, DeciderType: model.ApprovalDeciderMCPDevelopment}
		first, err := mcpCenterApprovalTicket(req, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, replay, err := mcpDevelopmentReplayResult(&req)
		if err != nil {
			t.Fatal(err)
		}
		for key, want := range first {
			if replay[key] != want {
				t.Errorf("%s 重放时字段 %s 不相符：得到 %v，期望 %v", kind, key, replay[key], want)
			}
		}
	}
}
