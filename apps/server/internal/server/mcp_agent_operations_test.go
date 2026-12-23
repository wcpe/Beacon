package server

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

const (
	agentSettingsGet       = "beacon.agent.settings.get"
	agentSettingsUpdate    = "beacon.agent.settings.update"
	agentSettingsDangerous = "beacon.agent.settings.update-dangerous"
	agentSettingTimeout    = "timing.poll-timeout-ms"
	agentSettingWhitelist  = "override.command-whitelist"
)

func TestMCPAgentSettingsScopes(t *testing.T) {
	f := newAgentMCPFixture(t, false)
	f.seed(t, &model.AgentSetting{NamespaceID: f.nsID, Key: "identity.legacy", Value: "正文不可见"})
	f.seed(t, &model.AgentSetting{NamespaceID: f.nsID, Key: "proxy.home-zone", Value: "正文不可见"})
	ns := map[string]any{"namespaceId": f.ns}
	if got := f.ok(t, agentSettingsGet, ns); got["scopeLabel"] != "prod" || strings.Contains(fmt.Sprint(got), "identity.legacy") {
		t.Fatal(got)
	}
	f.deny(t, agentSettingsGet, map[string]any{"envId": f.env, "namespaceId": f.dev})
	args := map[string]any{"namespaceId": f.ns, "confirmationScope": "prod", "values": map[string]any{agentSettingTimeout: "6000"}, "reason": "调整轮询周期"}
	f.ok(t, agentSettingsUpdate, args)
	read := map[string]any{"namespaceId": f.ns, "serverId": "same"}
	expect := func(value, source string) {
		t.Helper()
		got := f.ok(t, agentSettingsGet, read)
		if got["scopeLabel"] != "prod/same" {
			t.Fatal(got)
		}
		items, _ := got["items"].([]any)
		for _, row := range items {
			item, _ := row.(map[string]any)
			if item["key"] == agentSettingTimeout && item["value"] == value && item["source"] == source {
				return
			}
		}
		t.Fatalf("期望 %s 来自 %s：%v", value, source, got)
	}
	expect("6000", service.AgentSettingSourceNamespace)
	args["serverId"] = "same"
	args["values"] = map[string]any{agentSettingTimeout: "9000"}
	f.deny(t, agentSettingsUpdate, args)
	args["confirmationScope"] = "prod/same "
	f.deny(t, agentSettingsUpdate, args)
	args["confirmationScope"] = "prod/same"
	f.ok(t, agentSettingsUpdate, args)
	expect("9000", service.AgentSettingSourceServer)
	args["values"] = map[string]any{agentSettingTimeout: nil}
	f.ok(t, agentSettingsUpdate, args)
	expect("6000", service.AgentSettingSourceNamespace)
	for _, key := range []string{"identity.server-id", "beacon.endpoints", "beacon.bootstrap-token", "unknown", agentSettingWhitelist} {
		args["values"] = map[string]any{agentSettingTimeout: "12000", key: "secret-command"}
		f.deny(t, agentSettingsUpdate, args)
	}
	f.auditCount(t, model.ActionAgentSettingsUpdate, 3)
	expect("6000", service.AgentSettingSourceNamespace)
	var approvals int64
	if err := f.db.Model(&model.ApprovalRequest{}).Count(&approvals).Error; err != nil || approvals != 0 {
		t.Fatalf("普通工具不能为危险键建单：%d，%v", approvals, err)
	}
}

func TestMCPAgentSettingsApproval(t *testing.T) {
	for _, dev := range []bool{false, true} {
		t.Run(fmt.Sprintf("开发免审=%v", dev), func(t *testing.T) {
			f := newAgentMCPFixture(t, dev)
			args := map[string]any{"namespaceId": f.ns, "serverId": "same", "confirmationScope": "prod/same", "reason": "更新重载白名单", "idempotencyKey": "explicit-agent-key"}
			for _, values := range []map[string]any{
				{agentSettingTimeout: "9000"},
				{agentSettingWhitelist: "secret-command", "identity.server-id": nil},
				{agentSettingWhitelist: "secret-command", "beacon.endpoints": "正文不可见"},
			} {
				args["values"] = values
				f.deny(t, agentSettingsDangerous, args)
			}
			args["values"] = map[string]any{agentSettingWhitelist: "secret-command", agentSettingTimeout: "9000"}
			bad := maps.Clone(args)
			bad["idempotencyKey"] = ""
			f.deny(t, agentSettingsDangerous, bad)
			bad = maps.Clone(args)
			bad["confirmationScope"] = "prod"
			f.deny(t, agentSettingsDangerous, bad)
			got := f.ok(t, agentSettingsDangerous, args)
			id, _ := got["approvalRequestId"].(string)
			wantStatus := model.ApprovalStatusPending
			if dev {
				wantStatus = model.ApprovalStatusExecuting
			}
			replayed := f.ok(t, agentSettingsDangerous, args)
			if id == "" || got["status"] != wantStatus || got["scopeLabel"] != "prod/same" || replayed["approvalRequestId"] != id || replayed["scopeLabel"] != got["scopeLabel"] {
				t.Fatalf("审批受理或幂等回放不符：%v", got)
			}
			var ticket model.ApprovalRequest
			if err := f.db.Where("request_id = ?", id).First(&ticket).Error; err != nil || ticket.IdempotencyKey != "explicit-agent-key" || ticket.OperationKind != authz.OperationAgentSettingsDangerous || ticket.ResourceID != "prod/same" || ticket.RequesterID != f.principal.ID {
				t.Fatalf("票据主体、幂等键或目标不符：%v", err)
			}
			var count int64
			if err := f.db.Model(&model.AgentSetting{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("受理阶段不得写入任何键：%d，%v", count, err)
			}
			bad = maps.Clone(args)
			bad["values"] = map[string]any{agentSettingWhitelist: "another-command"}
			f.deny(t, agentSettingsDangerous, bad)
			if !dev {
				f.ok(t, "beacon.approvals.own.withdraw", map[string]any{"requestId": id})
				if replay := f.ok(t, agentSettingsDangerous, args); replay["approvalRequestId"] != id || replay["status"] != model.ApprovalStatusWithdrawn {
					t.Fatal("显式幂等键重放不能悄悄派生新票")
				}
				return
			}
			if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); err != nil || n != 1 {
				t.Fatalf("原执行器未消费申请：%d，%v", n, err)
			}
			if err := f.db.Model(&model.AgentSetting{}).Where("namespace_id = ? AND server_id = ?", f.nsID, "same").Count(&count).Error; err != nil || count != 2 {
				t.Fatalf("应原子落地普通键和危险键：%d，%v", count, err)
			}
			if replay := f.ok(t, agentSettingsDangerous, args); replay["approvalRequestId"] != id || replay["status"] != model.ApprovalStatusSucceeded || replay["scopeLabel"] != "prod/same" {
				t.Fatalf("执行后应返回原票：%v", replay)
			}
			f.ok(t, agentSettingsGet, map[string]any{"namespaceId": f.ns, "serverId": "same"})
			f.auditCount(t, model.ActionAgentSettingsUpdate, 2)
		})
	}
}

func TestMCPAgentDiagnosticReceipts(t *testing.T) {
	f := newAgentMCPFixture(t, false)
	agent := agentauth.Identity{Namespace: "prod", NamespaceID: f.nsID, ServerID: "same"}
	args := map[string]any{"namespaceId": f.ns, "serverId": agent.ServerID}
	for _, kind := range []string{"logs", "browse"} {
		request := "beacon.agent." + kind + ".request"
		f.deny(t, request, map[string]any{"namespaceId": f.ns, "serverId": "missing"})
		got := f.ok(t, request, args)
		if got["status"] != model.CommandStatusPending {
			t.Fatal(got)
		}
		cmd, err := f.registry.commands.FetchPending(agent.Namespace, agent.ServerID)
		if err != nil || cmd == nil || fmt.Sprint(cmd.ID) != fmt.Sprint(got["commandId"]) || cmd.Operator != f.principal.AuditRef() {
			t.Fatalf("未领取原主体下发的命令：%v", err)
		}
		read := maps.Clone(args)
		read["commandId"] = cmd.ID
		if state := f.ok(t, "beacon.agent.commands.get", read); state["status"] != model.CommandStatusFetched {
			t.Fatal(state)
		}
		other := maps.Clone(read)
		other["namespaceId"] = f.dev
		f.deny(t, "beacon.agent.commands.get", other)
		if kind == "logs" {
			lines := []service.AgentLogLine{{Level: "WARN", Text: "正文不可见"}, {Level: "正文不可见", Text: "192.0.2.1"}}
			if err := f.registry.management.AgentLog.ReceiveLogs(agent, cmd.ID, lines, "mcp"); err != nil {
				t.Fatal(err)
			}
			f.deny(t, "beacon.agent.logs.get", other)
			for _, target := range []map[string]any{args, read} {
				if summary := f.ok(t, "beacon.agent.logs.get", target); summary["lineCount"] != float64(2) || summary["status"] != model.CommandStatusDone {
					t.Fatal(summary)
				}
			}
			continue
		}
		if strings.Contains(cmd.Payload, "path") || !strings.Contains(cmd.Payload, `"op":"list"`) {
			t.Fatalf("目录诊断只能列受限根目录：%s", cmd.Payload)
		}
		listing := `{"type":"list","entries":[{"name":"private-dir","dir":true},{"name":"正文不可见","dir":false}],"total":2,"hasMore":false}`
		if err := f.registry.commands.ReceiveBrowseResult(agent, cmd.ID, true, listing, ""); err != nil {
			t.Fatal(err)
		}
		f.deny(t, "beacon.agent.browse.consume", other)
		stranger := auth.MCPPrincipal("other", "另一客户端", model.MCPClientProfileAutomation)
		if got := mustCallMCPTool(t, f.registry.NewMCPServer(stranger), "beacon.agent.browse.consume", read); !got.IsError {
			t.Fatal("其他客户端不得消费一次性目录结果")
		}
		if got := f.ok(t, "beacon.agent.browse.consume", read); got["directories"] != float64(1) || got["files"] != float64(1) {
			t.Fatal(got)
		}
		f.deny(t, "beacon.agent.browse.consume", read)
	}
	f.auditCount(t, model.ActionInstanceTailLogsRead, 2)
	f.auditCount(t, model.ActionFileBrowseRead, 1)
	f.auditCount(t, model.ActionFileBrowse, 1)
	f.auditCount(t, model.ActionInstanceTailLogs, 1)
	if got, err := callMCPTool(t, f.srv, "beacon.agent.browse.request", map[string]any{"namespaceId": f.ns, "serverId": "same", "path": "private-dir"}); err == nil && !got.IsError {
		t.Fatal("不允许传入路径")
	}
}
