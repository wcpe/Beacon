package repository

import (
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

func TestHealthFactsKeepRouteWhenZoneLabelChanges(t *testing.T) {
	db := openRepoSQLite(t, "zone_routing_identity")
	ns := model.Namespace{Code: "prod", Name: "生产"}
	if err := db.Create(&ns).Error; err != nil {
		t.Fatal(err)
	}
	cluster := model.BCCluster{NamespaceID: ns.ID, Code: "proxy", Name: "代理"}
	if err := db.Create(&cluster).Error; err != nil {
		t.Fatal(err)
	}
	region := model.Region{BCClusterID: cluster.ID, Code: "region", Name: "大区"}
	if err := db.Create(&region).Error; err != nil {
		t.Fatal(err)
	}
	zone := model.Zone{RegionID: region.ID, Code: "game-zone-1", Name: "一区"}
	if err := db.Create(&zone).Error; err != nil {
		t.Fatal(err)
	}
	server := model.Server{NamespaceID: ns.ID, ServerID: "game-1", Kind: model.ServerKindBackend,
		Lifecycle: model.ServerLifecycleActive, ZoneID: &zone.ID}
	if err := db.Create(&server).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewHealthFactsRepository(db)
	for _, label := range []string{"一区", "新一区"} {
		if err := db.Model(&zone).Update("name", label).Error; err != nil {
			t.Fatal(err)
		}
		facts, err := repo.ListAll()
		if err != nil || len(facts) != 1 || facts[0].ZoneID != zone.ID || facts[0].ZoneCode != zone.Code || facts[0].ZoneName != label {
			t.Fatalf("修改显示名 %q 后路由身份不应改变：%+v err=%v", label, facts, err)
		}
	}
}

// TestHealthFactsListAllExcludesArchivedServers 确保健康事实只投影 active server。
func TestHealthFactsListAllExcludesArchivedServers(t *testing.T) {
	db := openRepoSQLite(t, "health_facts_active_servers")
	namespace := &model.Namespace{Code: "prod", Name: "生产"}
	if err := db.Create(namespace).Error; err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	servers := []model.Server{
		{NamespaceID: namespace.ID, ServerID: "active-1", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleActive},
		{NamespaceID: namespace.ID, ServerID: "archived-1", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleArchived},
	}
	if err := db.Create(&servers).Error; err != nil {
		t.Fatalf("创建 server 失败: %v", err)
	}

	facts, err := NewHealthFactsRepository(db).ListAll()
	if err != nil {
		t.Fatalf("读取健康事实失败: %v", err)
	}
	if len(facts) != 1 || facts[0].ServerID != "active-1" {
		t.Fatalf("健康事实应仅投影 active server，实际 %+v", facts)
	}
}

// TestHealthFactsLobbyMemberIsAssigned 确保大厅成员不被健康计算误判为未分配 backend。
func TestHealthFactsLobbyMemberIsAssigned(t *testing.T) {
	db := openRepoSQLite(t, "health_facts_lobby_member")
	namespace := &model.Namespace{Code: "prod", Name: "生产"}
	if err := db.Create(namespace).Error; err != nil {
		t.Fatalf("创建 namespace 失败: %v", err)
	}
	lobby := &model.LobbyCluster{NamespaceID: namespace.ID}
	if err := db.Create(lobby).Error; err != nil {
		t.Fatalf("创建大厅集群失败: %v", err)
	}
	if err := db.Create(&model.Server{
		NamespaceID: namespace.ID, ServerID: "lobby-1", Kind: model.ServerKindBackend, LobbyClusterID: &lobby.ID,
	}).Error; err != nil {
		t.Fatalf("创建大厅成员失败: %v", err)
	}

	facts, err := NewHealthFactsRepository(db).ListAll()
	if err != nil {
		t.Fatalf("读取健康事实失败: %v", err)
	}
	if len(facts) != 1 {
		t.Fatalf("应返回一条健康事实，实际 %d", len(facts))
	}
	if facts[0].Unassigned {
		t.Fatalf("大厅成员已归属 LobbyCluster，不应判为未分配：%+v", facts[0])
	}
	if facts[0].LobbyClusterID != lobby.ID || facts[0].NamespaceLobbyClusterID != lobby.ID {
		t.Fatalf("健康事实必须携带大厅归属及 namespace 大厅集群，实际 %+v", facts[0])
	}
}
