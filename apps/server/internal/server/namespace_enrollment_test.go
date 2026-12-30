package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func TestMCPNamespaceEnrollmentSDK(t *testing.T) {
	t.Chdir(t.TempDir())
	fixture, registry := newDevelopmentMCPFixture(t)
	if err := fixture.db.AutoMigrate(&model.LobbyCluster{}, &model.SharedPool{}); err != nil {
		t.Fatal(err)
	}
	control := service.NewV2ControlPlaneService(fixture.db)
	control.SetApprovalService(fixture.registry.approvals)
	service.RegisterV2ControlPlaneApprovalAdapters(registry, control)
	fixture.registry.v2 = control
	server := fixture.server(t)
	const name = "beacon.metadata.namespaces.issue-initial-token"
	args := map[string]any{"namespaceId": fixture.devNSID, "confirmationCode": "dev", "reason": "首次接入", "idempotencyKey": "dev-first"}
	response := mustCallMCPTool(t, server, name, args)
	if response.IsError {
		t.Fatal(mcpResultText(response))
	}
	requestID, _ := mcpStructuredMap(t, response)["approvalRequestId"].(string)
	if requestID == "" {
		t.Fatal("没有申请编号")
	}
	if count, err := service.NewApprovalWorker(fixture.registry.approvals).RunOnce(); err != nil || count != 1 {
		t.Fatalf("执行失败：%v %d", err, count)
	}
	replay := mustCallMCPTool(t, server, name, args)
	result := mcpStructuredMap(t, replay)
	if result["approvalRequestId"] != requestID || result["status"] != model.ApprovalStatusSucceeded {
		t.Fatalf("重试应返回同一张已执行的票据：%s", mcpResultText(replay))
	}
	secret, err := os.ReadFile(fmt.Sprintf(".beacon-enrollment/namespace-%d.token", fixture.devNSID))
	if err != nil || len(secret) == 0 || mcpResultHasSecret(response, string(secret)) || mcpResultHasSecret(replay, string(secret)) {
		t.Fatal("交接或脱敏失败")
	}
}

func mcpResultHasSecret(result *mcp.CallToolResult, wanted string) bool {
	if result == nil || wanted == "" {
		return true
	}
	encoded, err := json.Marshal(result)
	return err != nil || bytes.Contains(encoded, []byte(wanted))
}

func TestMCPNamespaceEnrollment(t *testing.T) {
	old := auth.MCPProductionModeEnabled()
	defer auth.SetMCPProductionMode(old)
	const name = "beacon.metadata.namespaces.issue-initial-token"
	auth.SetMCPProductionMode(false)
	if !mcpToolDiscoverable(name) || !MCPDevelopmentOperationAllowed("namespace.issue_initial_token") {
		t.Fatal("未注册首签审批工具")
	}
	auth.SetMCPProductionMode(true)
	if mcpToolDiscoverable(name) || MCPDevelopmentOperationAllowed("namespace.issue_initial_token") {
		t.Fatal("生产模式必须禁用")
	}
}
