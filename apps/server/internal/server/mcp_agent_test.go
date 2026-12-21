package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// 复用交付测试的双空间、单映射内存库；两个空间都注册同名实例以识别串服。
type agentMCPFixture struct {
	*deliveryWriteMCPFixture
	srv          *mcp.Server
	ns, dev, env string
}

func newAgentMCPFixture(t *testing.T, development bool) *agentMCPFixture {
	t.Helper()
	base := newDeliveryWriteMCPFixture(t)
	f := &agentMCPFixture{deliveryWriteMCPFixture: base, ns: fmt.Sprint(base.nsID), dev: fmt.Sprint(base.devNSID), env: fmt.Sprint(base.envID)}
	if err := f.db.AutoMigrate(&model.AgentEndpoint{}, &model.AgentSetting{}, &model.AgentCommand{}, &model.ServerOffline{},
		&model.AlertEvent{}, &model.ConfigItem{}, &model.ConfigRevision{}, &model.MCPOAuthClient{}); err != nil {
		t.Fatal(err)
	}
	reg := runtime.NewRegistry()
	for id, code := range map[uint]string{f.nsID: "prod", f.devNSID: "dev"} {
		f.seed(t, &model.Server{NamespaceID: id, ServerID: "same", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleActive})
		_, err := reg.Register(&runtime.Instance{Namespace: code, ServerID: "same", Role: "bukkit", Address: "192.0.2.1:25565",
			Metadata: map[string]string{"private": "正文不可见"}}, time.Minute, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
	}
	f.principal = auth.MCPPrincipal("agent-test", "实例管理", model.MCPClientProfileAutomation)
	approvalRegistry := authz.NewApprovalRegistry()
	if development {
		approvalRegistry.SetMCPDevelopmentPolicy(MCPDevelopmentOperationAllowed)
		f.seed(t, &model.MCPOAuthClient{ClientID: f.principal.ID, Profile: f.principal.Role, Status: model.MCPClientStatusActive})
	}
	settings := service.NewAgentSettingsService(f.db, repository.NewAgentSettingRepository(f.db), f.audits, repository.NewNamespaceRepository(f.db))
	service.RegisterAgentSettingsApprovalAdapter(approvalRegistry, settings)
	f.registry.approvals = service.NewApprovalService(f.db, repository.NewApprovalRequestRepository(f.db), f.audits, approvalRegistry)
	settings.SetApprovalService(f.registry.approvals)
	placement := repository.NewServerPlacementRepository(f.db)
	commands := repository.NewAgentCommandRepository(f.db)
	f.registry.commands = service.NewAgentCommandService(f.db, commands, nil, f.audits)
	f.registry.v2 = service.NewV2ControlPlaneService(f.db)
	f.registry.SetManagementServices(MCPManagementServices{
		AgentSettings: settings,
		Instances:     service.NewInstanceService(f.db, reg, placement, repository.NewServerOfflineRepository(f.db), f.audits, time.Second, time.Minute),
		AgentLog:      service.NewAgentLogService(f.db, commands, f.audits),
		Effective:     service.NewEffectiveService(repository.NewConfigItemRepository(f.db, nil), placement, nil, repository.NewConfigRevisionRepository(f.db, nil), nil),
	})
	f.srv = f.registry.NewMCPServer(f.principal)
	return f
}

func (f *agentMCPFixture) seed(t *testing.T, row any) {
	t.Helper()
	if err := f.db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
}

func (f *agentMCPFixture) ok(t *testing.T, name string, args map[string]any) map[string]any {
	t.Helper()
	res := mustCallMCPTool(t, f.srv, name, args)
	if res.IsError {
		t.Fatalf("%s 调用失败：%s", name, mcpResultText(res))
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"正文不可见", "192.0.2.", "tokenFingerprint", "bindingFingerprint", "serverWorkDir", "overrideAddress", "private-dir", "secret-command"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("%s 输出不应出现 %q", name, forbidden)
		}
	}
	return mcpStructuredMap(t, res)
}

func (f *agentMCPFixture) deny(t *testing.T, name string, args map[string]any) {
	t.Helper()
	if got := mustCallMCPTool(t, f.srv, name, args); !got.IsError {
		t.Fatalf("%s 应拒绝：%s", name, mcpResultText(got))
	}
}

func (f *agentMCPFixture) auditCount(t *testing.T, action string, want int64) {
	t.Helper()
	var n int64
	err := f.db.Model(&model.AuditLog{}).Where("action = ? AND operator = ?", action, f.principal.AuditRef()).Count(&n).Error
	if err != nil || n != want {
		t.Fatalf("%s 应有 %d 条原主体审计，实际 %d：%v", action, want, n, err)
	}
}

func TestMCPAgentDiscovery(t *testing.T) {
	f := newAgentMCPFixture(t, false)
	observer := auth.MCPPrincipal("observer", "观察者", model.MCPClientProfileObserver)
	read := listRegisteredTools(t, f.registry, observer)
	write := listRegisteredTools(t, f.registry, f.principal)
	for _, tc := range []struct {
		shared bool
		names  []string
	}{
		{true, []string{"identity.agent.list", "identity.agent.get", "agent.settings.get", "agent.instances.list", "agent.instances.get", "agent.offline.list", "agent.instances.config-timeline", "agent.commands.get", "agent.logs.get"}},
		{false, []string{"identity.agent.reject", "identity.agent.disable", "identity.agent.set-endpoint", "agent.settings.update", "agent.settings.update-dangerous", "agent.instances.offline", "agent.instances.online", "agent.logs.request", "agent.browse.request", "agent.browse.consume"}},
	} {
		for _, suffix := range tc.names {
			name := "beacon." + suffix
			if !containsMCPTool(write, name) || containsMCPTool(read, name) != tc.shared {
				t.Errorf("%s 的角色可见性错误", name)
			}
		}
	}
	if _, err := callMCPTool(t, f.registry.NewMCPServer(observer), "beacon.agent.instances.offline", map[string]any{"namespaceId": f.ns, "serverId": "same", "reason": "停服"}); err == nil {
		t.Fatal("观察者不可调用下线操作")
	}
	auth.SetMCPProductionMode(true)
	t.Cleanup(func() { auth.SetMCPProductionMode(false) })
	prod := listRegisteredTools(t, f.registry, f.principal)
	if containsMCPTool(prod, "beacon.agent.settings.update-dangerous") || !containsMCPTool(prod, "beacon.agent.settings.update") {
		t.Fatal("生产模式应隐藏高危配置入口而保留普通配置")
	}
}

func TestMCPAgentInstances(t *testing.T) {
	f := newAgentMCPFixture(t, false)
	list := f.ok(t, "beacon.agent.instances.list", map[string]any{"envId": f.env, "role": "bukkit", "pageSize": 1})
	if list["total"] != float64(1) || strings.Contains(fmt.Sprint(list), "dev") {
		t.Fatalf("分页前应先限定到生产空间：%v", list)
	}
	args := map[string]any{"envId": f.env, "namespaceId": f.ns, "serverId": "same"}
	if got := f.ok(t, "beacon.agent.instances.get", args); got["namespace"] != "prod" {
		t.Fatal(got)
	}
	bad := maps.Clone(args)
	bad["namespaceId"] = f.dev
	for _, name := range []string{"get", "config-timeline", "online"} {
		f.deny(t, "beacon.agent.instances."+name, bad)
	}
	bad["reason"] = "拒绝跨空间"
	f.deny(t, "beacon.agent.instances.offline", bad)
	for _, name := range []string{"beacon.agent.instances.list", "beacon.agent.offline.list"} {
		f.deny(t, name, map[string]any{"envId": f.env, "namespaceId": f.dev})
	}
	item := &model.ConfigItem{NamespaceCode: "prod", GroupCode: "__GLOBAL__", ScopeLevel: "global", DataID: "cfg.yml", Content: "正文不可见"}
	f.seed(t, item)
	f.seed(t, &model.ConfigRevision{ConfigItemID: item.ID, Version: 1, Content: "正文不可见", Comment: "正文不可见"})
	if got := f.ok(t, "beacon.agent.instances.config-timeline", args); got["total"] != float64(1) || !strings.Contains(fmt.Sprint(got), "cfg.yml") {
		t.Fatal(got)
	}
	offline := maps.Clone(args)
	offline["reason"] = "正文不可见"
	if got := f.ok(t, "beacon.agent.instances.offline", offline); got["offline"] != true {
		t.Fatal(got)
	}
	f.deny(t, "beacon.agent.instances.get", args)
	f.ok(t, "beacon.agent.instances.get", map[string]any{"namespaceId": f.dev, "serverId": "same"})
	if got := f.ok(t, "beacon.agent.offline.list", map[string]any{"namespaceId": f.ns}); got["total"] != float64(1) {
		t.Fatal(got)
	}
	if got := f.ok(t, "beacon.agent.instances.online", args); got["offline"] != false {
		t.Fatal(got)
	}
	f.deny(t, "beacon.agent.instances.online", args)
	f.deny(t, "beacon.agent.instances.get", args)
	f.auditCount(t, model.ActionInstanceOffline, 1)
	f.auditCount(t, model.ActionInstanceOnline, 1)
}

func TestMCPAgentIdentity(t *testing.T) {
	f := newAgentMCPFixture(t, false)
	active := &model.AgentIdentity{IdentityID: "12345678-1234-4123-8123-123456789abc", ServerID: "same", NamespaceID: f.nsID,
		Kind: "proxy", Status: model.AgentIdentityStatusActive, LastAddr: "192.0.2.1:25565", ServerWorkDir: "private-dir",
		ConflictPeers: `[{"bootId":"aaaaaaaa-1111-4111-8111-123456789abc","lastAddr":"192.0.2.1"},{"bootId":"正文不可见"}]`}
	pending := &model.AgentIdentity{IdentityID: "12345678-1234-4123-8123-123456789abd", NamespaceID: f.nsID, Kind: "backend", Status: model.AgentIdentityStatusPending}
	f.seed(t, active)
	f.seed(t, pending)
	f.seed(t, &model.AgentIdentity{IdentityID: "12345678-1234-4123-8123-123456789abe", ServerID: "same", NamespaceID: f.devNSID, Kind: "backend", Status: model.AgentIdentityStatusActive})
	ep := &model.AgentEndpoint{AgentIdentityID: active.ID, EndpointKey: "192.0.2.1:25565", Active: true, DetectedAddress: active.LastAddr, ReportedPort: 25565}
	f.seed(t, ep)
	list := f.ok(t, "beacon.identity.agent.list", map[string]any{"envId": f.env, "keyword": "same", "pageSize": 1})
	if list["total"] != float64(1) || !strings.Contains(fmt.Sprint(list), active.IdentityID) {
		t.Fatal(list)
	}
	f.deny(t, "beacon.identity.agent.list", map[string]any{"envId": f.env, "namespaceId": f.dev})
	args := map[string]any{"namespaceId": f.ns, "identityId": active.IdentityID}
	if got := f.ok(t, "beacon.identity.agent.get", args); !strings.Contains(fmt.Sprint(got), fmt.Sprint("endpointId:", ep.ID)) || !strings.Contains(fmt.Sprint(got), "aaaaaaaa-1111-4111-8111-123456789abc") {
		t.Fatal(got)
	}
	f.deny(t, "beacon.identity.agent.get", map[string]any{"namespaceId": f.dev, "identityId": active.IdentityID})
	edit := maps.Clone(args)
	edit["reason"], edit["endpointId"], edit["overrideAddress"], edit["action"] = "验证地址", ep.ID, "192.0.2.2:25565", "set"
	if got := f.ok(t, "beacon.identity.agent.set-endpoint", edit); got["overridden"] != true {
		t.Fatal(got)
	}
	edit["action"] = "clear"
	f.deny(t, "beacon.identity.agent.set-endpoint", edit)
	delete(edit, "overrideAddress")
	if got := f.ok(t, "beacon.identity.agent.set-endpoint", edit); got["overridden"] != false {
		t.Fatal(got)
	}
	edit["identityId"] = pending.IdentityID
	f.deny(t, "beacon.identity.agent.set-endpoint", edit)
	args["reason"] = "停用"
	args["namespaceId"] = f.dev
	f.deny(t, "beacon.identity.agent.disable", args)
	args["namespaceId"] = f.ns
	f.deny(t, "beacon.identity.agent.reject", args)
	if got := f.ok(t, "beacon.identity.agent.disable", args); got["status"] != model.AgentIdentityStatusDisabled {
		t.Fatal(got)
	}
	args["identityId"] = pending.IdentityID
	if got := f.ok(t, "beacon.identity.agent.reject", args); got["status"] != model.AgentIdentityStatusRejected {
		t.Fatal(got)
	}
	f.auditCount(t, model.ActionIdentityRejected, 1)
	f.auditCount(t, model.ActionIdentityDisabled, 1)
	f.auditCount(t, "identity.endpoint_override_changed", 2)
}

func TestMCPAgentEmptyScopeAndArchivedTargets(t *testing.T) {
	f := newAgentMCPFixture(t, false)
	empty := &model.Env{Code: "no-mapping", Name: "未映射"}
	f.seed(t, empty)
	id := &model.AgentIdentity{IdentityID: "12345678-1234-4123-8123-123456789abc", NamespaceID: f.nsID, ServerID: "same", Status: model.AgentIdentityStatusActive}
	f.seed(t, id)
	f.seed(t, &model.ServerOffline{NamespaceCode: "dev", ServerID: "blocked"})
	for _, action := range []string{"beacon.identity.agent.list", "beacon.agent.instances.list", "beacon.agent.offline.list"} {
		if got := f.ok(t, action, map[string]any{"envId": fmt.Sprint(empty.ID)}); got["total"] != float64(0) {
			t.Fatalf("空映射不能退回全量：%v", got)
		}
		f.deny(t, action, map[string]any{"page": 1_000_001})
	}
	if err := f.db.Model(&model.Server{}).Where("namespace_id = ? AND server_id = ?", f.nsID, "same").Update("lifecycle", model.ServerLifecycleArchived).Error; err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"namespaceId": f.ns, "serverId": "same"}
	for _, tool := range []string{"beacon.agent.logs.request", "beacon.agent.browse.request"} {
		f.deny(t, tool, args)
	}
	f.deny(t, "beacon.identity.agent.disable", map[string]any{"namespaceId": f.ns, "identityId": id.IdentityID, "reason": "已归档"})
	args["reason"] = "已归档"
	f.deny(t, "beacon.agent.instances.offline", args)
	args["confirmationScope"], args["values"] = "prod/same", map[string]any{agentSettingTimeout: "6000"}
	f.deny(t, agentSettingsUpdate, args)
	args["idempotencyKey"], args["values"] = "archived", map[string]any{agentSettingWhitelist: "secret-command"}
	f.deny(t, agentSettingsDangerous, args)
	f.auditCount(t, model.ActionInstanceOffline, 0)
	f.auditCount(t, model.ActionIdentityDisabled, 0)
	f.auditCount(t, model.ActionAgentSettingsUpdate, 0)
}

func TestMCPAgentAuditFailureRollsBack(t *testing.T) {
	f := newAgentMCPFixture(t, false)
	cmd := &model.AgentCommand{NamespaceCode: "prod", ServerID: "same", Operator: f.principal.AuditRef(), Type: model.CommandTypeFsBrowse,
		Payload: `{"op":"list"}`, Status: model.CommandStatusDone, BrowseResult: `{"type":"list","entries":[],"total":0}`}
	f.seed(t, cmd)
	// 在隔离内存库注入审计失败，验证强审计和消费动作同一事务回滚。
	if err := f.db.Exec(`CREATE TRIGGER reject_agent_audit BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, '审计写入失败'); END`).Error; err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"namespaceId": f.ns, "serverId": "same"}
	f.deny(t, "beacon.agent.logs.request", args)
	args["commandId"] = cmd.ID
	f.deny(t, "beacon.agent.browse.consume", args)
	var rows []model.AgentCommand
	if err := f.db.Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].BrowseResult == "" {
		t.Fatalf("命令下发或回执清理未回滚：%v", err)
	}
	f.deny(t, "beacon.agent.instances.offline", map[string]any{"namespaceId": f.ns, "serverId": "same", "reason": "主动下线"})
	f.ok(t, "beacon.agent.instances.get", map[string]any{"namespaceId": f.ns, "serverId": "same"})
	if got := f.ok(t, "beacon.agent.offline.list", map[string]any{"namespaceId": f.ns}); got["total"] != float64(0) {
		t.Fatal(got)
	}
	f.deny(t, agentSettingsUpdate, map[string]any{"namespaceId": f.ns, "values": map[string]any{agentSettingTimeout: "9000"}, "reason": "调整轮询周期", "confirmationScope": "prod"})
	var n int64
	if err := f.db.Model(&model.AgentSetting{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("配置写入未回滚：%v", err)
	}
}
