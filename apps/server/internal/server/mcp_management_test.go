package server

import (
	"context"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// 使用已经登记的读、直写工具验证统一分流；不触发任何真实管理操作。
func TestMCPManagementProfileDispatch(t *testing.T) {
	type input struct {
		Value string `json:"value"`
	}
	for _, role := range []string{model.MCPClientProfileObserver, model.MCPClientProfileAutomation} {
		principal := auth.MCPPrincipal("fixture", "角色校验", role)
		srv := newEmptyMCPServer()
		reg := newFullMCPToolRegistry()
		calls := 0
		invoke := func(_ context.Context, p auth.Principal, in input) (map[string]any, error) {
			calls++
			return map[string]any{"value": in.Value, "role": p.Role}, nil
		}
		const read = "beacon.metrics.health.list"
		const write = "beacon.alerts.events.handle"
		mcpAddManagementTool(reg, srv, principal, read, "只读测试", invoke)
		mcpAddManagementTool(reg, srv, principal, write, "直写测试", invoke)
		args := map[string]any{"value": "目标"}
		view := mcpStructuredMap(t, mustCallMCPTool(t, srv, read, args))
		if view["value"] != "目标" || view["role"] != role || calls != 1 {
			t.Fatalf("类型化调用没有保留原主体或参数：%v", view)
		}
		res, err := callMCPTool(t, srv, write, args)
		if role == model.MCPClientProfileObserver {
			if err == nil || calls != 1 {
				t.Fatal("观察者不应发现或调用写入工具")
			}
		} else if err != nil || res.IsError || calls != 2 {
			t.Fatalf("自动化角色应能直接调用授权工具：%v", err)
		}
	}
}

func TestMCPManagementReceiptReference(t *testing.T) {
	for _, decider := range []string{auth.PrincipalKindHuman, model.ApprovalDeciderMCPDevelopment} {
		req := &model.ApprovalRequest{DeciderType: decider, ResultRef: "agent-sensitive-operation/42/temporary-reference"}
		for _, view := range []map[string]any{mcpApprovalViewLightweight(req), mcpApprovalViewFull(req)} {
			if got := view["resultRef"]; got != "agent-sensitive-operation/42" {
				t.Errorf("审批视图仅应保留命令引用，决策类型 %s，实际为 %v", decider, got)
			}
		}
	}
}

// 将交付、生产过滤、审批决定交叉验证，检查超过一页的真实 SDK 结果。
func TestMCPManagementDiscoveryMatrix(t *testing.T) {
	production, decide := auth.MCPProductionModeEnabled(), auth.MCPApprovalDecideEnabled()
	t.Cleanup(func() {
		auth.SetMCPProductionMode(production)
		auth.SetMCPApprovalDecide(decide)
	})
	for _, delivery := range []bool{false, true} {
		withConfigDelivery(t, delivery, func() {
			for _, prod := range []bool{false, true} {
				for _, allow := range []bool{false, true} {
					auth.SetMCPProductionMode(prod)
					auth.SetMCPApprovalDecide(allow)
					checkManagementProfile(t, model.MCPClientProfileObserver)
					checkManagementProfile(t, model.MCPClientProfileAutomation)
				}
			}
		})
	}
}

func checkManagementProfile(t *testing.T, profile string) {
	t.Helper()
	principal := auth.MCPPrincipal("matrix", "组合验证", profile)
	actual := listRegisteredTools(t, newFullMCPToolRegistry(), principal)
	expected := MCPToolNames(profile)
	if !equalStringSets(actual, expected) {
		t.Errorf("角色=%s，声明 %d 项与实际 %d 项不符", profile, len(expected), len(actual))
	}
	for _, name := range actual {
		spec, ok := mcpToolSpecByName(name)
		if !ok || (!ConfigDeliveryFeatureEnabled() && isConfigDeliveryMCPTool(name)) ||
			(auth.MCPProductionModeEnabled() && spec.RiskLevel == MCPRiskCritical) ||
			(!auth.MCPApprovalDecideEnabled() && spec.RequireApprovalDecide) ||
			(profile == model.MCPClientProfileObserver && spec.AutomationOnly) {
			t.Errorf("角色=%s，意外出现 %s", profile, name)
		}
	}
}
