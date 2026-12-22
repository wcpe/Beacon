package server

import (
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

func TestMCPToolCoverageFailsClosedForForbiddenOrGenericProxyTools(t *testing.T) {
	for _, profile := range []string{model.MCPClientProfileObserver, model.MCPClientProfileAutomation} {
		for _, name := range MCPToolNames(profile) {
			if name == "" || name == "beacon.permit.create" || name == "beacon.http.request" || name == "beacon.sql.query" || name == "beacon.files.proxy" || name == "beacon.internal.call" {
				t.Fatalf("MCP 工具目录含禁止或通用代理工具: profile=%s tool=%s", profile, name)
			}
		}
	}
}

func TestMCPToolCoverageObserverCannotWithdrawAndAutomationCanOnlyWithdrawOwn(t *testing.T) {
	observer := MCPToolNames(model.MCPClientProfileObserver)
	automation := MCPToolNames(model.MCPClientProfileAutomation)
	if containsMCPTool(observer, "beacon.approvals.own.withdraw") || !containsMCPTool(automation, "beacon.approvals.own.withdraw") {
		t.Fatalf("审批撤回工具的 profile 覆盖不符: observer=%v automation=%v", observer, automation)
	}
	// 审批决定工具默认不出现在清单（分权：机器主体不发现审批决定工具）。
	// 仅当部署显式开启 mcp.allow-approval-decide 时才纳入（FR-223）。
	if containsMCPTool(automation, "beacon.approvals.approve") || containsMCPTool(automation, "beacon.approvals.reject") {
		t.Fatalf("默认（开关关闭）时机器主体不得发现审批决定工具: %v", automation)
	}
}

// TestMCPToolCoverageApprovalDecideIsOptIn 验证 FR-223 的动态清单：
// 开关开启后才纳入审批决定工具，关闭后立即移除——保证清单与实际注册行为一致。
func TestMCPToolCoverageApprovalDecideIsOptIn(t *testing.T) {
	t.Cleanup(func() { auth.SetMCPApprovalDecide(false) })

	auth.SetMCPApprovalDecide(false)
	off := MCPToolNames(model.MCPClientProfileAutomation)
	if containsMCPTool(off, "beacon.approvals.approve") || containsMCPTool(off, "beacon.approvals.reject") {
		t.Fatalf("开关关闭时清单不应含审批决定工具: %v", off)
	}
	// observer 任何情况下都不得发现审批决定工具。
	if containsMCPTool(MCPToolNames(model.MCPClientProfileObserver), "beacon.approvals.approve") {
		t.Fatalf("observer 不得发现审批决定工具")
	}

	auth.SetMCPApprovalDecide(true)
	on := MCPToolNames(model.MCPClientProfileAutomation)
	if !containsMCPTool(on, "beacon.approvals.approve") || !containsMCPTool(on, "beacon.approvals.reject") {
		t.Fatalf("开关开启后清单应含审批决定工具: %v", on)
	}
	if containsMCPTool(MCPToolNames(model.MCPClientProfileObserver), "beacon.approvals.approve") {
		t.Fatalf("observer 在开关开启时仍不得发现审批决定工具")
	}
}

// TestMCPToolCoverageMessagePayloadToolsAreAutomationOnly 守住消息正文读取授权的 profile 覆盖：
// 敏感内容读取类工具仅 automation 可发现，observer 一个都不可见。
func TestMCPToolCoverageMessagePayloadToolsAreAutomationOnly(t *testing.T) {
	observer := MCPToolNames(model.MCPClientProfileObserver)
	automation := MCPToolNames(model.MCPClientProfileAutomation)
	for _, name := range []string{
		"beacon.messages.payload.request",
		"beacon.messages.payload.consume",
	} {
		if containsMCPTool(observer, name) || !containsMCPTool(automation, name) {
			t.Fatalf("消息正文读取工具的 profile 覆盖不符: tool=%s observer=%v automation=%v", name, observer, automation)
		}
	}
}

func TestMCPToolCoverageLifecycleRequestsAreAutomationOnly(t *testing.T) {
	observer := MCPToolNames(model.MCPClientProfileObserver)
	automation := MCPToolNames(model.MCPClientProfileAutomation)
	for _, name := range []string{
		"beacon.lifecycle.namespace.archive",
		"beacon.lifecycle.namespace.restore",
		"beacon.lifecycle.namespace.permanent-delete",
		"beacon.lifecycle.server.archive",
		"beacon.lifecycle.server.restore",
		"beacon.lifecycle.server.permanent-delete",
	} {
		if containsMCPTool(observer, name) || !containsMCPTool(automation, name) {
			t.Fatalf("生命周期审批工具的 profile 覆盖不符: tool=%s observer=%v automation=%v", name, observer, automation)
		}
	}
}

func containsMCPTool(names []string, target string) bool {
	for _, name := range names {
		if name == target {
			return true
		}
	}
	return false
}
