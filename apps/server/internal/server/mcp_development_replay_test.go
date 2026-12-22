package server

import (
	"strconv"
	"strings"
	"testing"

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
