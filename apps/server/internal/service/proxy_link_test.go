package service

import (
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"gorm.io/gorm"
)

func TestDirectoryWarmup(t *testing.T) {
	reg := runtime.NewRegistry()
	now := time.Now()
	gate := &DirectoryWarmup{registry: reg, until: now.Add(time.Minute), expected: map[string][]string{"prod": {"one", "two"}}}
	if !gate.Waiting("prod") || gate.Waiting("other") {
		t.Fatal("空注册表必须分空间预热")
	}
	for _, name := range []string{"one", "two"} {
		if _, err := reg.Register(&runtime.Instance{Namespace: "prod", ServerID: name}, 0, now); err != nil {
			t.Fatal(err)
		}
		if gate.Waiting("prod") != (name == "one") {
			t.Fatal("部分注册不得当作完整快照")
		}
	}
	gate.until = now
	gate.expected["prod"] = []string{"missing"}
	if gate.Waiting("prod") {
		t.Fatal("预热不得超期")
	}
}

type proxyLinkIsolationFixture struct {
	db       *gorm.DB
	svc      *v2ControlPlaneTestService
	clusters []model.BCCluster
	proxies  []model.Server
	identity agentauth.Identity
	input    ProxyLinkChange
}

func mustCreateProxyLink(t *testing.T, db *gorm.DB, row any) {
	t.Helper()
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
}

func newProxyLinkIsolationFixture(t *testing.T) proxyLinkIsolationFixture {
	t.Helper()
	db, svc := newV2ControlPlaneTestService(t)
	if err := db.AutoMigrate(&model.ProxyLink{}, &model.ApprovalRequest{}, &model.ApprovalExecutionReceipt{}); err != nil {
		t.Fatal(err)
	}
	reg := runtime.NewRegistry()
	svc.SetRuntimeRegistry(reg)
	var clusters []model.BCCluster
	var proxies []model.Server
	for _, code := range []string{"prod", "test", "other"} {
		space := model.Namespace{Code: code, Name: code}
		mustCreateProxyLink(t, db, &space)
		cluster := model.BCCluster{NamespaceID: space.ID, Code: code, Name: code}
		mustCreateProxyLink(t, db, &cluster)
		clusters = append(clusters, cluster)
		proxy := model.Server{NamespaceID: space.ID, ServerID: code + "-proxy", Kind: model.ServerKindProxy, BCClusterID: &cluster.ID}
		mustCreateProxyLink(t, db, &proxy)
		proxies = append(proxies, proxy)
		agent := model.AgentIdentity{IdentityID: code, NamespaceID: space.ID, ServerID: model.NullableServerID(proxy.ServerID), Kind: model.ServerKindProxy, Status: model.AgentIdentityStatusActive}
		mustCreateProxyLink(t, db, &agent)
		mustCreateProxyLink(t, db, &model.AgentEndpoint{AgentIdentityID: agent.ID, EndpointKey: "primary", DetectedAddress: "127.0.0.1:20090", Active: true})
		if _, err := reg.Register(&runtime.Instance{Namespace: code, ServerID: proxy.ServerID}, 0, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return proxyLinkIsolationFixture{
		db: db, svc: svc, clusters: clusters, proxies: proxies,
		identity: agentauth.Identity{NamespaceID: clusters[0].NamespaceID, Namespace: "prod", ServerID: "prod-proxy", Kind: model.ServerKindProxy, IdentityID: "prod"},
		input:    ProxyLinkChange{SourceClusterID: clusters[0].ID, TargetServerID: proxies[1].ID, Alias: "test-entry", EndpointKey: "primary", Enabled: true},
	}
}

func TestProxyLinkIsolation(t *testing.T) {
	fixture := newProxyLinkIsolationFixture(t)
	trust := testProxyLinkApprovalFlow(t, &fixture)
	testProxyLinkIsolationRules(t, &fixture, trust)
}

func testProxyLinkApprovalFlow(t *testing.T, fixture *proxyLinkIsolationFixture) model.NamespaceTrust {
	t.Helper()
	source, target := fixture.clusters[0], fixture.proxies[1]
	if _, err := fixture.svc.prepareProxyLink(fixture.input); err == nil {
		t.Fatal("无信任不应允许")
	}
	trust := model.NamespaceTrust{FromNamespaceID: source.NamespaceID, ToNamespaceID: target.NamespaceID, Capability: "proxy_link", Status: "active", GrantedAt: time.Now().UTC()}
	mustCreateProxyLink(t, fixture.db, &trust)
	registry := authz.NewApprovalRegistry()
	approval := NewApprovalService(fixture.db, repository.NewApprovalRequestRepository(fixture.db), repository.NewAuditLogRepository(fixture.db), registry)
	fixture.svc.SetApprovalService(approval)
	RegisterV2ControlPlaneApprovalAdapters(registry, fixture.svc.V2ControlPlaneService)
	ticket, err := fixture.svc.RequestProxyLink(fixture.input, "审批独立测试代理", "proxy-link", auth.MCPPrincipal("link", "自动化", "automation"))
	if err != nil {
		t.Fatal(err)
	}
	if before, err := fixture.svc.ProxyLinksFor(fixture.identity); err != nil || len(before.Links) != 0 {
		t.Fatal("审批前不应生效")
	}
	if _, err := approval.Approve(ticket.ApprovalRequestID, auth.HumanPrincipal("admin"), "local"); err != nil {
		t.Fatal(err)
	}
	if count, err := NewApprovalWorker(approval).RunOnce(); err != nil || count != 1 {
		t.Fatalf("worker %d %v", count, err)
	}
	snapshot, err := fixture.svc.ProxyLinksFor(fixture.identity)
	if err != nil || len(snapshot.Links) != 1 || snapshot.Links[0].Alias != "test-entry" || snapshot.Links[0].Address != "127.0.0.1:20090" {
		t.Fatalf("投影失败 %v %+v", err, snapshot)
	}
	fixture.svc.RecordProxyLinks(fixture.identity, snapshot, map[string]string{"test-entry": "127.0.0.1:20090"})
	views, err := fixture.svc.ProxyLinkViews(source.ID)
	if err != nil || len(views) != 1 || views[0].State != "synced" {
		t.Fatalf("实际同步状态未确认：%v %+v", err, views)
	}
	if _, err := fixture.svc.prepareProxyLink(fixture.input); err == nil {
		t.Fatal("旧版本不应覆盖已确认的引用")
	}
	return trust
}

func testProxyLinkIsolationRules(t *testing.T, fixture *proxyLinkIsolationFixture, trust model.NamespaceTrust) {
	t.Helper()
	identity, input := fixture.identity, fixture.input
	wrong := identity
	wrong.IdentityID = "other"
	if _, err := fixture.svc.ProxyLinksFor(wrong); err == nil {
		t.Fatal("错误身份可见引用")
	}
	input.Alias = "prod-proxy"
	if _, err := fixture.svc.prepareProxyLink(input); err == nil {
		t.Fatal("不可覆盖本地服务器")
	}
	input.SourceClusterID = fixture.clusters[1].ID
	input.TargetServerID = fixture.proxies[2].ID
	mustCreateProxyLink(t, fixture.db, &model.NamespaceTrust{FromNamespaceID: fixture.clusters[1].NamespaceID, ToNamespaceID: fixture.clusters[2].NamespaceID, Capability: "proxy_link", Status: "active", GrantedAt: time.Now().UTC()})
	if _, err := fixture.svc.prepareProxyLink(input); err == nil {
		t.Fatal("不能向第三层贯通")
	}
	if err := fixture.db.Model(&model.AgentEndpoint{}).Where("endpoint_key = ?", "primary").Update("detected_address", "0.0.0.0:20090").Error; err != nil {
		t.Fatal(err)
	}
	if next, err := fixture.svc.ProxyLinksFor(identity); err != nil || len(next.Links) != 0 {
		t.Fatal("通配地址必须拒绝")
	}
	if err := fixture.db.Model(&model.AgentEndpoint{}).Where("endpoint_key = ?", "primary").Update("detected_address", "127.0.0.1:20091").Error; err != nil {
		t.Fatal(err)
	}
	if next, err := fixture.svc.ProxyLinksFor(identity); err != nil || len(next.Links) != 1 || next.Links[0].Address != "127.0.0.1:20091" {
		t.Fatal("未刷新地址")
	}
	if err := fixture.svc.RevokeNamespaceTrust(trust.ID, "撤回下游代理", "admin"); err != nil {
		t.Fatal(err)
	}
	if next, err := fixture.svc.ProxyLinksFor(identity); err != nil || len(next.Links) != 0 {
		t.Fatal("撤销必须立即生效")
	}
	if err := fixture.db.Model(&trust).Update("status", "active").Error; err != nil {
		t.Fatal(err)
	}
	if next, err := fixture.svc.ProxyLinksFor(identity); err != nil || len(next.Links) != 0 {
		t.Fatal("重新授信不能自动恢复旧的逐目标授权")
	}
	after, err := fixture.svc.ProxyLinkViews(fixture.clusters[0].ID)
	if err != nil || len(after) != 1 || after[0].Revision != 2 || after[0].Enabled {
		t.Fatal("撤销必须关闭引用并作废待审批的旧版本")
	}
}
