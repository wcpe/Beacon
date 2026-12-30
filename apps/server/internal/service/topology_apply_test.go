package service

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/topology"
)

func topologyApplyDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:topology_apply_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(
		&model.AuditLog{}, &model.AgentIdentity{},
		&model.Namespace{}, &model.BCCluster{}, &model.Region{}, &model.Zone{}, &model.Server{},
		&model.TopologyRevision{}, &model.RouteGroup{}, &model.RouteGroupZone{},
		&model.TopologyPool{}, &model.TopologyPoolMember{}, &model.TopologyRoute{}, &model.TopologyRouteProxy{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.Create(&model.Namespace{ID: 1, Code: "prod", Name: "prod"}).Error; err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	if err := db.Create(&model.Server{NamespaceID: 1, ServerID: "old-1", Kind: "backend", Lifecycle: "active"}).Error; err != nil {
		t.Fatalf("create old server: %v", err)
	}
	return db
}

func topologyApplyManifest() topology.Manifest {
	return topology.Manifest{
		APIVersion: topology.APIVersion,
		Kind:       topology.Kind,
		Metadata:   topology.Metadata{Name: "prod-routing", Namespace: "prod", Environment: "prod"},
		Spec: topology.Spec{
			Physical: topology.Physical{Clusters: []topology.Cluster{{
				Code: "prod-proxy", Kind: "proxy", Proxies: []string{"edge-north"},
				Regions: []topology.Region{{Code: "main", Zones: []topology.Zone{{Code: "zone-1", StableID: "zone-1"}}}},
			}}},
			Virtual: topology.Virtual{RouteGroups: []topology.RouteGroup{{Code: "prod-main", ZoneRefs: []string{"zone-1"}}}},
			Pools:   map[string]topology.Pool{"lobby": {Members: []string{"entry-east"}}},
			Servers: []topology.Server{
				{ServerID: "edge-north", InstanceRef: "prod-edge-north", Kind: "proxy", ServiceRole: "proxy", AgentRole: "bungee", ClusterRef: "prod-proxy", DesiredState: "active"},
				{ServerID: "entry-east", InstanceRef: "prod-entry-east", Kind: "backend", ServiceRole: "login", AgentRole: "bukkit", ZoneRef: "zone-1", PoolRefs: []string{"lobby"}, RouteGroupRefs: []string{"prod-main"}, IsDefaultEntry: true, DesiredState: "active"},
			},
			Routes:     []topology.Route{{Code: "default-entry", ProxyRefs: []string{"edge-north"}, TargetPool: "lobby"}},
			Allocation: topology.Allocation{Strategy: "least-loaded", RequireHealthy: true},
		},
	}
}

func TestTopologyApplyPersistsProjectionAndIsIdempotent(t *testing.T) {
	db := topologyApplyDB(t)
	manifest := topologyApplyManifest()
	digest, err := manifest.CanonicalDigest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	svc := NewTopologyApplyService(db)
	first, err := svc.Apply(t.Context(), ApplyTopologyParams{NamespaceID: 1, Revision: 1, SourceCommit: strings.Repeat("a", 40), ManifestDigest: digest, Manifest: manifest})
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if !first.Applied || first.Status != model.TopologyRevisionApplied {
		t.Fatalf("first apply result: %+v", first)
	}
	if first.SourcePath != "environments/prod/topology.yaml" {
		t.Fatalf("source path must be canonical: %+v", first)
	}
	var revisions int64
	if err := db.Model(&model.TopologyRevision{}).Count(&revisions).Error; err != nil || revisions != 1 {
		t.Fatalf("revision count: %d, %v", revisions, err)
	}
	var revision model.TopologyRevision
	if err := db.First(&revision).Error; err != nil || revision.ManifestJSON == "" {
		t.Fatalf("manifest snapshot missing: %v", err)
	}
	var zones int64
	if err := db.Model(&model.RouteGroupZone{}).Count(&zones).Error; err != nil || zones != 1 {
		t.Fatalf("route group zones: %d, %v", zones, err)
	}
	var poolMembers, routeProxies int64
	if err := db.Model(&model.TopologyPoolMember{}).Count(&poolMembers).Error; err != nil || poolMembers != 1 {
		t.Fatalf("pool members: %d, %v", poolMembers, err)
	}
	if err := db.Model(&model.TopologyRouteProxy{}).Count(&routeProxies).Error; err != nil || routeProxies != 1 {
		t.Fatalf("route proxies: %d, %v", routeProxies, err)
	}
	var login model.Server
	if err := db.Where("server_id = ?", "entry-east").First(&login).Error; err != nil || login.ZoneID == nil || !login.IsDefaultEntry {
		t.Fatalf("server projection: %+v, %v", login, err)
	}
	var old model.Server
	if err := db.Where("server_id = ?", "old-1").First(&old).Error; err != nil || old.Lifecycle != "active" {
		t.Fatalf("unmanaged server must stay active: %+v, %v", old, err)
	}

	repeat, err := svc.Apply(t.Context(), ApplyTopologyParams{NamespaceID: 1, Revision: 1, SourceCommit: strings.Repeat("a", 40), ManifestDigest: digest, Manifest: manifest})
	if err != nil {
		t.Fatalf("repeat apply: %v", err)
	}
	if repeat.Applied {
		t.Fatalf("same revision and digest must be a no-op: %+v", repeat)
	}
}

func TestTopologyApplyRejectsNonGitOpsSourcePath(t *testing.T) {
	db := topologyApplyDB(t)
	manifest := topologyApplyManifest()
	digest, err := manifest.CanonicalDigest()
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewTopologyApplyService(db).Apply(t.Context(), ApplyTopologyParams{
		NamespaceID: 1, Revision: 1, SourcePath: "docs/topology.yaml", SourceCommit: strings.Repeat("a", 40),
		ManifestDigest: digest, Manifest: manifest,
	})
	if err == nil {
		t.Fatal("non-GitOps source path must be rejected")
	}
}

func TestTopologyApplyRejectsConflictingDeclaredSource(t *testing.T) {
	svc := NewTopologyApplyService(topologyApplyDB(t))
	m := topologyApplyManifest()
	m.Spec.Source.Path = "environments/other/topology.yaml"
	req := topologyRequest(t, m, TopologyCurrent{})
	req.SourcePath = "environments/prod/topology.yaml"
	if _, err := svc.Apply(t.Context(), req); !errors.Is(err, apperr.ErrTopologyInvalid) {
		t.Fatalf("conflicting declaration: %v", err)
	}
	checkedTopology(t, svc, 0)
}

func TestTopologyApplyRejectsRevisionGapAndDigestMismatch(t *testing.T) {
	db := topologyApplyDB(t)
	manifest := topologyApplyManifest()
	svc := NewTopologyApplyService(db)
	if _, err := svc.Apply(t.Context(), ApplyTopologyParams{NamespaceID: 1, Revision: 2, SourceCommit: strings.Repeat("b", 40), ManifestDigest: "bad", Manifest: manifest}); err == nil {
		t.Fatal("digest mismatch should be rejected")
	}
	digest, err := manifest.CanonicalDigest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if _, err := svc.Apply(t.Context(), ApplyTopologyParams{NamespaceID: 1, Revision: 2, SourceCommit: strings.Repeat("b", 40), ManifestDigest: digest, Manifest: manifest}); err == nil {
		t.Fatal("revision gap should be rejected")
	}
}

func topologyRequest(t *testing.T, m topology.Manifest, prior TopologyCurrent) ApplyTopologyParams {
	t.Helper()
	digest, err := m.CanonicalDigest()
	if err != nil {
		t.Fatal(err)
	}
	return ApplyTopologyParams{NamespaceID: 1, Revision: prior.Revision + 1, ExpectedRevision: prior.Revision, ExpectedDigest: prior.ManifestDigest,
		Manifest: m, ManifestDigest: digest, SourceCommit: strings.Repeat("a", 40), Operator: "api_key:7"}
}

func checkedTopology(t *testing.T, svc *TopologyApplyService, rev uint64) TopologyCurrent {
	t.Helper()
	state, err := svc.Current(t.Context(), "prod")
	if err != nil || !state.Consistent || state.Namespace != "prod" || state.NamespaceID != 1 || state.Revision != rev {
		t.Fatalf("current revision %d: %+v, %v", rev, state, err)
	}
	return state
}

func TestTopologyApplyCASAndRollback(t *testing.T) {
	db := topologyApplyDB(t)
	svc := NewTopologyApplyService(db)
	empty := checkedTopology(t, svc, 0)
	if empty.Manifest != nil || empty.ManifestDigest != "" || empty.SourceCommit != "" {
		t.Fatal("initial state must have no snapshot")
	}
	first := topologyRequest(t, topologyApplyManifest(), empty)
	if _, err := svc.Apply(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	prior := checkedTopology(t, svc, 1)
	if !reflect.DeepEqual(*prior.Manifest, first.Manifest) || prior.SourceCommit != first.SourceCommit || prior.ManifestDigest != first.ManifestDigest {
		t.Fatal("readback differs from upload")
	}
	var login model.Server
	if err := db.Where("server_id = ?", "entry-east").First(&login).Error; err != nil {
		t.Fatal(err)
	}
	// 本版只声明物理区和虚拟区，上一版包含的服务器保留所有属性。
	next := topologyApplyManifest()
	next.Spec.Servers, next.Spec.Pools, next.Spec.Routes = nil, nil, nil
	next.Spec.Physical.Clusters[0].Proxies = nil
	next.Spec.Virtual.RouteGroups[0].Code = "merged"
	second := topologyRequest(t, next, prior)
	for _, bad := range []ApplyTopologyParams{first, second} {
		bad.ExpectedDigest = strings.Repeat("x", 64)
		if _, err := svc.Apply(t.Context(), bad); !errors.Is(err, apperr.ErrTopologyRevisionConflict) {
			t.Fatalf("stale digest accepted: %v", err)
		}
	}
	otherSource := first
	otherSource.SourceCommit = strings.Repeat("b", 40)
	if _, err := svc.Apply(t.Context(), otherSource); !errors.Is(err, apperr.ErrTopologyRevisionConflict) {
		t.Fatalf("different source replay: %v", err)
	}
	if _, err := svc.Apply(t.Context(), second); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.Apply(t.Context(), second); err != nil || res.Applied {
		t.Fatalf("retry: %+v %v", res, err)
	}
	if _, err := svc.Apply(t.Context(), first); !errors.Is(err, apperr.ErrTopologyRevisionConflict) {
		t.Fatalf("stale release: %v", err)
	}
	var unchanged model.Server
	if err := db.First(&unchanged, login.ID).Error; err != nil || !reflect.DeepEqual(login, unchanged) {
		t.Fatalf("server changed: %+v %v", unchanged, err)
	}
	rollback := topologyRequest(t, *prior.Manifest, checkedTopology(t, svc, 2))
	if _, err := svc.Apply(t.Context(), rollback); err != nil {
		t.Fatal(err)
	}
	last := checkedTopology(t, svc, 3)
	if last.ManifestDigest != prior.ManifestDigest {
		t.Fatal("rollback did not restore the desired topology")
	}
	var audits []model.AuditLog
	if err := db.Find(&audits).Error; err != nil || len(audits) != 3 {
		t.Fatalf("unexpected audit count: %d %v", len(audits), err)
	}
	for _, a := range audits {
		if a.Action != "topology.apply" || a.Operator != first.Operator || a.NamespaceCode != "prod" || strings.Contains(a.Detail, "entry-east") {
			t.Fatalf("bad audit: %+v", a)
		}
	}
}

func TestTopologyApplyRefusesDriftEvenOnRetry(t *testing.T) {
	for name, query := range map[string]string{
		"snapshot":         "UPDATE topology_revision SET manifest_json = '{}'",
		"zone":             "UPDATE zone SET stable_id = 'different'",
		"draining":         "UPDATE server SET draining = true WHERE server_id = 'entry-east'",
		"group membership": "DELETE FROM route_group_zone",
		"pool membership":  "UPDATE topology_pool_member SET server_pk = 999",
		"route target":     "UPDATE topology_route SET target_pool_id = 999",
		"proxy membership": "DELETE FROM topology_route_proxy",
		"extra route":      "INSERT INTO topology_route (namespace_id,code,target_pool_id) VALUES (1,'other',1)",
	} {
		t.Run(name, func(t *testing.T) {
			db := topologyApplyDB(t)
			svc := NewTopologyApplyService(db)
			req := topologyRequest(t, topologyApplyManifest(), TopologyCurrent{})
			if _, err := svc.Apply(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			next := topologyRequest(t, req.Manifest, checkedTopology(t, svc, 1))
			if err := db.Exec(query).Error; err != nil {
				t.Fatal(err)
			}
			current, err := svc.Current(t.Context(), "prod")
			if err != nil || current.Consistent || current.Revision != 1 {
				t.Fatalf("drift not detected: %+v, %v", current, err)
			}
			for _, p := range []ApplyTopologyParams{req, next} {
				if _, err := svc.Apply(t.Context(), p); !errors.Is(err, apperr.ErrTopologyDrift) {
					t.Fatalf("expected drift conflict: %v", err)
				}
			}
		})
	}
}

func TestTopologyApplyPreservesUnassignedAndProtectedAssets(t *testing.T) {
	for name, modify := range map[string]func(*model.Server){
		"unassigned":     func(*model.Server) {},
		"archived":       func(s *model.Server) { s.Lifecycle = model.ServerLifecycleArchived },
		"tombstoned":     func(s *model.Server) { s.Lifecycle = model.ServerLifecycleTombstoned },
		"pending":        func(s *model.Server) { s.PendingZoneID = new(uint(7)) },
		"lobby":          func(s *model.Server) { s.LobbyClusterID = new(uint(7)) },
		"sharedPool":     func(s *model.Server) { s.SharedPoolID = new(uint(7)) },
		"existing entry": func(s *model.Server) { s.ZoneID = new(uint(1)) },
		"draining":       func(s *model.Server) { s.Draining = true },
	} {
		t.Run(name, func(t *testing.T) {
			db := topologyApplyDB(t)
			svc := NewTopologyApplyService(db)
			server := model.Server{NamespaceID: 1, ServerID: "entry-east", Kind: model.ServerKindBackend}
			modify(&server)
			if err := db.Create(&server).Error; err != nil {
				t.Fatal(err)
			}
			var before, after model.Server
			if err := db.First(&before, server.ID).Error; err != nil {
				t.Fatal(err)
			}
			req := topologyRequest(t, topologyApplyManifest(), TopologyCurrent{})
			if _, err := svc.Apply(t.Context(), req); !errors.Is(err, apperr.ErrTopologyPlacement) {
				t.Fatalf("expected placement conflict: %v", err)
			}
			if err := db.First(&after, server.ID).Error; err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("existing server changed")
			}
			checkedTopology(t, svc, 0)
			for _, table := range []any{&model.AuditLog{}, &model.Zone{}, &model.BCCluster{}} {
				var n int64
				if err := db.Model(table).Count(&n).Error; err != nil || n != 0 {
					t.Fatalf("partial mutation %T: %v", table, err)
				}
			}
		})
	}
}

func TestTopologyApplySerializesFirstRelease(t *testing.T) {
	db := topologyApplyDB(t)
	svc := NewTopologyApplyService(db)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, name := range []string{"first", "second"} {
		m := topologyApplyManifest()
		m.Metadata.Name = name
		p := topologyRequest(t, m, TopologyCurrent{})
		go func() { <-start; _, err := svc.Apply(t.Context(), p); results <- err }()
	}
	close(start)
	a, b := <-results, <-results
	if a == nil {
		a, b = b, a
	}
	if !errors.Is(a, apperr.ErrTopologyRevisionConflict) || b != nil {
		t.Fatalf("expected one success and one conflict: %v/%v", a, b)
	}
	checkedTopology(t, svc, 1)
}

func TestTopologyApplyNamespaceAndStableIDGuards(t *testing.T) {
	db := topologyApplyDB(t)
	svc := NewTopologyApplyService(db)
	req := topologyRequest(t, topologyApplyManifest(), TopologyCurrent{})
	if err := db.Create(&model.Namespace{ID: 2, Code: "dev"}).Error; err != nil {
		t.Fatal(err)
	}
	wrong := req
	wrong.NamespaceID = 2
	if _, err := svc.Apply(t.Context(), wrong); !errors.Is(err, apperr.ErrTopologyNamespaceMismatch) {
		t.Fatalf("wrong namespace: %v", err)
	}
	if _, err := svc.Apply(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	prior := checkedTopology(t, svc, 1)
	for _, field := range []string{"stableId", "parent", "code"} {
		m := topologyApplyManifest()
		switch field {
		case "stableId":
			m.Spec.Physical.Clusters[0].Regions[0].Zones[0].StableID = "changed"
		case "parent":
			m.Spec.Physical.Clusters[0].Regions[0].Code = "other"
		case "code":
			m.Spec.Physical.Clusters[0].Regions[0].Zones[0].Code = "zone-2"
			m.Spec.Virtual.RouteGroups[0].ZoneRefs[0] = "zone-2"
			m.Spec.Servers[1].ZoneRef = "zone-2"
		}
		if _, err := svc.Apply(t.Context(), topologyRequest(t, m, prior)); !errors.Is(err, apperr.ErrTopologyPlacement) {
			t.Fatalf("changed zone %s: %v", field, err)
		}
		checkedTopology(t, svc, 1)
	}
	if err := db.Model(&model.Namespace{}).Where("id = ?", 1).Update("lifecycle", model.NamespaceLifecycleArchived).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(t.Context(), req); !errors.Is(err, apperr.ErrNamespaceNotActive) {
		t.Fatalf("replay on archived namespace: %v", err)
	}
	if _, err := svc.Current(t.Context(), "prod"); !errors.Is(err, apperr.ErrNamespaceNotActive) {
		t.Fatalf("read on archived namespace: %v", err)
	}
}

func TestTopologyApplyRollsBackIfAuditFails(t *testing.T) {
	db := topologyApplyDB(t)
	svc := NewTopologyApplyService(db)
	if err := db.Migrator().DropTable(&model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(t.Context(), topologyRequest(t, topologyApplyManifest(), TopologyCurrent{})); err == nil {
		t.Fatal("accepted unlogged release")
	}
	checkedTopology(t, svc, 0)
	var n int64
	if err := db.Model(&model.Server{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("partial server mutation %d, %v", n, err)
	}
}
