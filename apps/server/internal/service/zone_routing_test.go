package service

import (
	"errors"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/metricwindow"
)

// 同一代码在别的空间可以复用。在本空间，即使另一小区没有在册服务器也必须消歧。
func TestZoneRoutesFollowDirectory(t *testing.T) {
	db, _ := newV2ControlPlaneTestService(t)
	create := func(rows ...any) {
		t.Helper()
		for _, row := range rows {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	ns := model.Namespace{Code: "alpha", Name: "甲"}
	other := model.Namespace{Code: "beta", Name: "乙"}
	create(&ns, &other)
	cluster := model.BCCluster{NamespaceID: ns.ID, Code: "entry"}
	remote := model.BCCluster{NamespaceID: other.ID, Code: "entry"}
	create(&cluster, &remote)
	first := model.Region{BCClusterID: cluster.ID, Code: "east"}
	second := model.Region{BCClusterID: cluster.ID, Code: "west"}
	third := model.Region{BCClusterID: remote.ID, Code: "east"}
	create(&first, &second, &third)
	zone := model.Zone{RegionID: first.ID, Code: "arena", Name: "竞技场"}
	foreign := model.Zone{RegionID: third.ID, Code: zone.Code}
	create(&zone, &foreign)
	server := model.Server{NamespaceID: ns.ID, ServerID: "game-a", Kind: model.ServerKindBackend, ZoneID: &zone.ID}
	create(&server)

	repo := repository.NewHealthFactsRepository(db)
	store := healthview.NewStore()
	sched := newSchedServiceForTest(store, 1)
	msg := &MessageService{views: store}
	id := agentauth.Identity{NamespaceID: ns.ID, Namespace: ns.Code, ServerID: "client"}
	read := func() repository.HealthFact {
		t.Helper()
		facts, err := repo.ListAll()
		if err != nil || len(facts) != 1 {
			t.Fatalf("读取健康事实失败，得到 %d 行，错误 %v", len(facts), err)
		}
		return facts[0]
	}
	weights := HealthWeightsSnapshot{Rev: 1, Config: DefaultHealthWeightsConfig()}
	samples := []metricwindow.Sample{healthSampleAt(1000, 10)}
	initial := freshView(read(), samples, 0, 1000, weights)
	if initial.ZoneName != zone.Name {
		t.Errorf("健康面板应保留显示名，得到 %q", initial.ZoneName)
	}
	store.ReplaceAll([]healthview.View{initial})
	if out, err := sched.Decide(id, zone.Code, "", ""); err != nil || out.ChosenServerID != server.ServerID {
		t.Fatalf("外部空间同代码不应干扰当前空间，得到 %+v %v", out, err)
	}

	empty := model.Zone{RegionID: second.ID, Code: zone.Code}
	create(&empty)
	fact := read()
	for _, view := range []healthview.View{freshView(fact, samples, 0, 1000, weights), carriedView(fact, &initial)} {
		store.ReplaceAll([]healthview.View{view})
		if _, err := sched.Decide(id, zone.Code, "", ""); !errors.Is(err, apperr.ErrSchedZoneNotFound) {
			t.Errorf("同代码空区仍应阻止按代码调度，得到 %v", err)
		}
		if len(sched.Candidates(id).Zones) != 0 || len(msg.resolveBroadcastTargets(ns.ID, zone.Code)) != 0 {
			t.Error("歧义代码泄漏到候选或定向广播")
		}
		target := SchedTarget{Scope: SchedScopeZone, ZoneID: &zone.ID}
		if out, err := sched.DecideTarget(id, target, "", "", nil); err != nil || out.ChosenServerID != server.ServerID {
			t.Errorf("编号调度应保持可用，得到 %+v %v", out, err)
		}
	}
	store.ReplaceAll([]healthview.View{lostView(fact, 32000, 1)})
	if _, err := sched.Decide(id, zone.Code, "", ""); !errors.Is(err, apperr.ErrSchedZoneNotFound) {
		t.Errorf("失联时不得忽略代码歧义，得到 %v", err)
	}

	if err := db.Model(&server).Update("zone_id", foreign.ID).Error; err != nil {
		t.Fatal(err)
	}
	misbound := carriedView(read(), &initial)
	store.ReplaceAll([]healthview.View{misbound})
	target := SchedTarget{Scope: SchedScopeZone, ZoneID: &foreign.ID}
	if _, err := sched.DecideTarget(id, target, "", "", nil); !errors.Is(err, apperr.ErrSchedZoneNotFound) {
		t.Errorf("误绑到外部空间的小区不得按编号寻址，得到 %v", err)
	}
	if misbound.Schedulable || misbound.ZoneID != 0 || len(msg.resolveBroadcastTargets(ns.ID, zone.Code)) != 0 {
		t.Error("跨空间归属必须从小区路由剔除")
	}

	// 两个空间都有在册服务器时，目录中会同时出现本地和外部小区。
	create(&model.Server{NamespaceID: other.ID, ServerID: "game-a", Kind: model.ServerKindBackend, ZoneID: &foreign.ID})
	facts, err := repo.ListAll()
	if err != nil || len(facts) != 2 {
		t.Fatalf("预期两个空间的健康事实，得到 %d 行，错误 %v", len(facts), err)
	}
	for _, f := range facts {
		if f.NamespaceID == ns.ID && (f.ZoneID != 0 || !f.Unassigned) {
			t.Error("加载外部小区后仍应拒绝跨空间误绑定")
		}
		if f.NamespaceID == other.ID && (f.ZoneID != foreign.ID || f.ZoneCodeAmbiguous || f.Unassigned) {
			t.Error("外部空间内的有效归属不应受到误绑定或同代码的影响")
		}
	}
}
