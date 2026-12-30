package service

import (
	"errors"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/identitycontract"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

func identityContractFor(ns, serverID string) *identitycontract.Contract {
	return &identitycontract.Contract{
		ContractVersion: identitycontract.Version,
		Namespace:       ns,
		ServerID:        serverID,
		Role:            "bukkit",
		JMInstanceID:    "jm-test",
		Physical: identitycontract.PhysicalIdentity{
			BCCluster: "bc-a", Region: "area-a", Zone: "zone-a",
		},
		CoreLib:       identitycontract.CoreLibIdentity{ServerID: serverID, ZoneID: "zone-a"},
		IdentityEpoch: 1,
		ObservedAt:    time.Now().UTC(),
	}
}

func TestRegisterIdentityContractLegacyAndVerified(t *testing.T) {
	svc, reg, db := newOfflineTestStack(t)
	ns := &model.Namespace{Code: "prod", Name: "prod", Lifecycle: model.NamespaceLifecycleActive}
	if err := db.Create(ns).Error; err != nil {
		t.Fatal(err)
	}
	bc := &model.BCCluster{NamespaceID: ns.ID, Code: "bc-a", Name: "bc-a"}
	if err := db.Create(bc).Error; err != nil {
		t.Fatal(err)
	}
	region := &model.Region{BCClusterID: bc.ID, Code: "area-a", Name: "area-a"}
	if err := db.Create(region).Error; err != nil {
		t.Fatal(err)
	}
	zone := &model.Zone{RegionID: region.ID, Code: "zone-a", Name: "zone-a"}
	if err := db.Create(zone).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Server{NamespaceID: ns.ID, ServerID: "game-legacy", Kind: model.ServerKindBackend, ZoneID: &zone.ID, Lifecycle: model.ServerLifecycleActive}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(RegisterParams{Namespace: "prod", ServerID: "game-legacy", Role: "bukkit", Address: "legacy:25565"}); err != nil {
		t.Fatalf("legacy agent should register: %v", err)
	}
	if got := reg.Get("prod", "game-legacy"); got.IdentityStatus != identitycontract.StatusLegacy {
		t.Fatalf("missing contract should be legacy, got %+v", got)
	}

	if err := db.Create(&model.Server{NamespaceID: ns.ID, ServerID: "game-1", Kind: model.ServerKindBackend, ZoneID: &zone.ID, Lifecycle: model.ServerLifecycleActive}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(RegisterParams{Namespace: "prod", ServerID: "game-1", Role: "bukkit", Address: "game:25565", Identity: identityContractFor("prod", "game-1")}); err != nil {
		t.Fatalf("valid identity contract should register: %v", err)
	}
	got := reg.Get("prod", "game-1")
	if got.IdentityStatus != identitycontract.StatusVerified || got.IdentityEpoch != 1 {
		t.Fatalf("valid contract should be verified, got %+v", got)
	}
	var server model.Server
	if err := db.Where("namespace_id = ? AND server_id = ?", ns.ID, "game-1").First(&server).Error; err != nil {
		t.Fatal(err)
	}
	views, err := enrichServers(db, reg, []model.Server{server})
	if err != nil || len(views) != 1 || views[0].IdentityStatus != identitycontract.StatusVerified || views[0].IdentityEpoch != 1 {
		t.Fatalf("v2 server view should expose verified identity observation, views=%+v err=%v", views, err)
	}
}

func TestIdentityContractDriftRejectedOnRegisterAndHeartbeat(t *testing.T) {
	svc, reg, db := newOfflineTestStack(t)
	ns := &model.Namespace{Code: "prod", Name: "prod", Lifecycle: model.NamespaceLifecycleActive}
	if err := db.Create(ns).Error; err != nil {
		t.Fatal(err)
	}
	bc := &model.BCCluster{NamespaceID: ns.ID, Code: "bc-a", Name: "bc-a"}
	if err := db.Create(bc).Error; err != nil {
		t.Fatal(err)
	}
	region := &model.Region{BCClusterID: bc.ID, Code: "area-a", Name: "area-a"}
	if err := db.Create(region).Error; err != nil {
		t.Fatal(err)
	}
	zone := &model.Zone{RegionID: region.ID, Code: "zone-a", Name: "zone-a"}
	if err := db.Create(zone).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Server{NamespaceID: ns.ID, ServerID: "game-1", Kind: model.ServerKindBackend, ZoneID: &zone.ID, Lifecycle: model.ServerLifecycleActive}).Error; err != nil {
		t.Fatal(err)
	}
	valid := identityContractFor("prod", "game-1")
	valid.IdentityEpoch = 2
	if _, err := svc.Register(RegisterParams{Namespace: "prod", ServerID: "game-1", Role: "bukkit", Address: "game:25565", Identity: valid}); err != nil {
		t.Fatal(err)
	}
	bad := identityContractFor("prod", "game-1")
	bad.Physical.Zone = "zone-other"
	bad.IdentityEpoch = 100
	if _, err := svc.Register(RegisterParams{Namespace: "prod", ServerID: "game-1", Role: "bukkit", Address: "other:25565", Identity: bad}); !errors.Is(err, apperr.ErrIdentityContractMismatch) {
		t.Fatalf("drifted register should be rejected, got %v", err)
	}
	if _, err := svc.HeartbeatWithIdentity("prod", "game-1", bad); !errors.Is(err, apperr.ErrIdentityContractMismatch) {
		t.Fatalf("drifted heartbeat should be rejected, got %v", err)
	}
	if got := reg.Get("prod", "game-1"); got.IdentityEpoch != valid.IdentityEpoch {
		t.Fatal("rejected observation changed epoch")
	}
	if _, err := svc.HeartbeatWithIdentity("prod", "game-1", valid); err != nil {
		t.Fatalf("valid heartbeat must recover: %v", err)
	}
	stale := identityContractFor("prod", "game-1")
	if _, err := svc.HeartbeatWithIdentity("prod", "game-1", stale); !errors.Is(err, apperr.ErrIdentityContractMismatch) {
		t.Fatalf("stale epoch should be rejected, got %v", err)
	}
	if got := reg.Get("prod", "game-1"); got.IdentityStatus != identitycontract.StatusMismatch || got.IdentityReason == "" {
		t.Fatalf("rejected drift should expose mismatch reason, got %+v", got)
	}
}

func TestRegisteredProxyChecksStoredClusterAndKind(t *testing.T) {
	svc, reg, db := newOfflineTestStack(t)
	ns := model.Namespace{Code: "dev", Name: "dev", Lifecycle: model.NamespaceLifecycleActive}
	if err := db.Create(&ns).Error; err != nil {
		t.Fatal(err)
	}
	bc := model.BCCluster{NamespaceID: ns.ID, Code: "edge", Name: "edge"}
	if err := db.Create(&bc).Error; err != nil {
		t.Fatal(err)
	}
	srv := model.Server{NamespaceID: ns.ID, ServerID: "entry", Kind: model.ServerKindProxy, BCClusterID: &bc.ID, Lifecycle: model.ServerLifecycleActive}
	if err := db.Create(&srv).Error; err != nil {
		t.Fatal(err)
	}
	c := identityContractFor(ns.Code, srv.ServerID)
	c.Physical = identitycontract.PhysicalIdentity{BCCluster: "other"}
	c.Role = "bungee"
	p := RegisterParams{Namespace: ns.Code, ServerID: srv.ServerID, Role: c.Role, Address: "edge.example:25565", Identity: c}
	if _, err := svc.Register(p); !errors.Is(err, apperr.ErrIdentityContractMismatch) {
		t.Errorf("wrong proxy cluster accepted: %v", err)
	}
	if reg.Get(ns.Code, srv.ServerID) != nil {
		t.Error("rejected proxy entered registry")
	}
	c.Physical.BCCluster = bc.Code
	c.Role = "bukkit"
	p.Role = c.Role
	if _, err := svc.Register(p); !errors.Is(err, apperr.ErrIdentityContractMismatch) {
		t.Errorf("wrong asset kind accepted: %v", err)
	}
	c.Role = "bungee"
	p.Role = c.Role
	result, err := svc.Register(p)
	if err != nil || result.Assigned || result.IdentityStatus != identitycontract.StatusVerified {
		t.Fatalf("valid proxy registration did not preserve semantics: %v", err)
	}
	c.Physical.BCCluster = "other"
	if _, err := svc.HeartbeatWithIdentity(ns.Code, srv.ServerID, c); !errors.Is(err, apperr.ErrIdentityContractMismatch) {
		t.Errorf("heartbeat accepted stale placement: %v", err)
	}
}
