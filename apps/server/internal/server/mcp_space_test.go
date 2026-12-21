package server

import (
	"encoding/json"
	"fmt"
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

type spaceMCPFixture struct {
	*deliveryWriteMCPFixture
	srv      *mcp.Server
	runtime  *runtime.Registry
	prod     string
	dev      string
	env      string
	first    model.Server
	second   model.Server
	lobby    model.LobbyCluster
	pool     model.SharedPool
	relation model.NamespaceTrust
}

func newSpaceMCPFixture(t *testing.T) *spaceMCPFixture {
	t.Helper()
	base := newDeliveryWriteMCPFixture(t)
	f := &spaceMCPFixture{deliveryWriteMCPFixture: base, prod: fmt.Sprint(base.nsID), dev: fmt.Sprint(base.devNSID), env: fmt.Sprint(base.envID), runtime: runtime.NewRegistry()}
	if err := f.db.AutoMigrate(&model.NamespaceTrust{}, &model.LobbyCluster{}, &model.SharedPool{}, &model.ServerTag{}, &model.ServerDrain{}, &model.ZoneAssignment{}, &model.AgentCommand{}); err != nil {
		t.Fatal(err)
	}
	f.first = model.Server{NamespaceID: f.nsID, ServerID: "same", Kind: model.ServerKindBackend}
	f.second = model.Server{NamespaceID: f.devNSID, ServerID: "same", Kind: model.ServerKindBackend}
	f.lobby = model.LobbyCluster{NamespaceID: f.nsID}
	f.pool = model.SharedPool{NamespaceID: f.nsID}
	f.relation = model.NamespaceTrust{FromNamespaceID: f.nsID, ToNamespaceID: f.devNSID, Status: "active", Capability: "message", Note: "不可返回正文", GrantedBy: "admin", GrantedAt: time.Now().UTC()}
	f.seed(t, &f.first, &f.second, &f.lobby, &f.pool, &model.SharedPool{NamespaceID: f.devNSID}, &model.LobbyCluster{NamespaceID: f.devNSID}, &f.relation)
	f.registry.v2 = service.NewV2ControlPlaneService(f.db)
	f.registry.v2.SetRuntimeRegistry(f.runtime)
	f.registry.v2.SetDirectoryResyncCommandPort(repository.NewAgentCommandRepository(f.db), nil)
	adapters := authz.NewApprovalRegistry()
	service.RegisterV2ControlPlaneApprovalAdapters(adapters, f.registry.v2)
	f.registry.approvals = service.NewApprovalService(f.db, repository.NewApprovalRequestRepository(f.db), f.audits, adapters)
	f.registry.v2.SetApprovalService(f.registry.approvals)
	f.registry.reads.v2, f.registry.reads.topology = f.registry.v2, service.NewTopologyService(f.runtime)
	nsRepo := repository.NewNamespaceRepository(f.db)
	scheduling := service.NewSchedulingService(f.db, repository.NewServerDrainRepository(f.db), f.audits, f.runtime)
	f.registry.v2.SetLegacySchedulingService(scheduling)
	f.registry.SetManagementServices(MCPManagementServices{
		Env:        service.NewEnvService(f.db, repository.NewEnvRepository(f.db), nsRepo, f.audits),
		Namespace:  service.NewNamespaceService(f.db, nsRepo, nil, nil, nil, nil, f.runtime, f.audits),
		Scheduling: scheduling,
	})
	f.srv = f.registry.NewMCPServer(f.principal)
	return f
}

func (f *spaceMCPFixture) seed(t *testing.T, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func (f *spaceMCPFixture) ok(t *testing.T, name string, input map[string]any) map[string]any {
	t.Helper()
	result := mustCallMCPTool(t, f.srv, "beacon."+name, input)
	if result.IsError {
		t.Fatalf("%s 应成功：%s", name, mcpResultText(result))
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"不可返回正文", "192.0.2.", "accessToken", "AccessTokenHash", "access_token_hash", "bindingFingerprint", "serverWorkDir"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("%s 不应返回 %q", name, forbidden)
		}
	}
	return mcpStructuredMap(t, result)
}

func (f *spaceMCPFixture) deny(t *testing.T, name string, input map[string]any) {
	t.Helper()
	result := mustCallMCPTool(t, f.srv, "beacon."+name, input)
	if !result.IsError {
		t.Fatalf("%s 应拒绝：%v", name, result.StructuredContent)
	}
}

func TestMCPSpaceProfileAndEnvironment(t *testing.T) {
	f := newSpaceMCPFixture(t)
	observer := auth.MCPPrincipal("reader", "观察者", model.MCPClientProfileObserver)
	reader := listRegisteredTools(t, f.registry, observer)
	writer := listRegisteredTools(t, f.registry, f.principal)
	for _, name := range []string{"metadata.envs.list", "trust.namespace.list", "lifecycle.namespace.impact", "lifecycle.server.impact", "topology.lobby-clusters.list", "topology.lobby-clusters.get", "topology.shared-pools.list", "topology.shared-pools.get", "scheduling.placement.get", "scheduling.drains.list"} {
		if !containsMCPTool(reader, "beacon."+name) || !containsMCPTool(writer, "beacon."+name) {
			t.Errorf("两种角色均须可读取 %s", name)
		}
	}
	for _, name := range []string{"metadata.envs.create", "metadata.envs.update", "metadata.envs.delete", "metadata.envs.set-namespaces", "metadata.namespaces.create", "metadata.namespaces.update", "trust.namespace.revoke", "topology.namespace.resync-directory", "topology.server.resync-directory", "topology.server.update", "topology.server.tags.set", "topology.server.tags.delete", "topology.server.enable-draining", "scheduling.drains.set", "scheduling.drains.remove"} {
		if containsMCPTool(reader, "beacon."+name) || !containsMCPTool(writer, "beacon."+name) {
			t.Errorf("只有自动化角色可发现 %s", name)
		}
	}
	if _, err := callMCPTool(t, f.registry.NewMCPServer(observer), "beacon.metadata.envs.create", map[string]any{"code": "forbidden"}); err == nil {
		t.Fatal("观察者不得调用写工具")
	}
	created := f.ok(t, "metadata.envs.create", map[string]any{"code": "empty", "displayName": "空环境"})
	id := created["id"]
	f.deny(t, "metadata.envs.create", map[string]any{"code": "empty"})
	f.deny(t, "metadata.envs.list", map[string]any{"page": -1})
	f.deny(t, "metadata.envs.update", map[string]any{"id": id, "displayName": ""})
	f.ok(t, "metadata.envs.update", map[string]any{"id": id, "displayName": "新环境"})
	if got := f.ok(t, "metadata.envs.list", map[string]any{"keyword": "新环境", "pageSize": 1}); got["total"] != float64(1) {
		t.Fatal(got)
	}
	for _, tool := range []string{"metadata.namespaces.list", "trust.namespace.list", "topology.lobby-clusters.list", "topology.shared-pools.list"} {
		if got := f.ok(t, tool, map[string]any{"envId": fmt.Sprint(id)}); got["total"] != float64(0) {
			t.Fatalf("空环境不能回落全量：%s %v", tool, got)
		}
	}
	args := map[string]any{"id": id, "namespaceIds": []uint{f.devNSID}, "expectedVersion": created["mappingVersion"]}
	updated := f.ok(t, "metadata.envs.set-namespaces", args)
	if updated["namespaceCount"] != float64(1) || updated["mappingVersion"] == created["mappingVersion"] {
		t.Fatal(updated)
	}
	f.deny(t, "metadata.envs.set-namespaces", args)
	f.deny(t, "metadata.envs.set-namespaces", map[string]any{"id": id, "namespaceIds": []uint{f.nsID}})
	f.ok(t, "metadata.envs.delete", map[string]any{"id": id})
	f.deny(t, "metadata.envs.delete", map[string]any{"id": id})
	if got := f.ok(t, "metadata.namespaces.list", map[string]any{"namespaceId": f.dev}); got["total"] != float64(1) {
		t.Fatal("解散分组不能删除空间")
	}
}
