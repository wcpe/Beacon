package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/topology"
)

func TestTopologyExistingLobbyProjection(t *testing.T) {
	db := topologyApplyDB(t)
	if err := db.AutoMigrate(&model.LobbyCluster{}); err != nil {
		t.Fatal(err)
	}
	svc := NewTopologyApplyService(db)
	first := topologyApplyManifest()
	previous, err := first.CanonicalDigest()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(t.Context(), ApplyTopologyParams{NamespaceID: 1, Revision: 1, Manifest: first, SourceCommit: strings.Repeat("a", 40), ManifestDigest: previous}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.LobbyCluster{ID: 30, NamespaceID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.LobbyCluster{ID: 31, NamespaceID: 2}).Error; err != nil {
		t.Fatal(err)
	}
	id := uint(30)
	next := first
	next.Spec.Servers = append(next.Spec.Servers, topology.Server{ServerID: "entry", InstanceRef: "public-entry", AgentRole: "bukkit", ServiceRole: "login", Kind: "backend", LobbyClusterID: id, DesiredState: "active"})
	apply := func() error {
		digest, err := next.CanonicalDigest()
		if err != nil {
			return err
		}
		_, err = svc.Apply(t.Context(), ApplyTopologyParams{NamespaceID: 1, ExpectedRevision: 1, ExpectedDigest: previous, Revision: 2, ManifestDigest: digest, SourceCommit: strings.Repeat("b", 40), Manifest: next})
		return err
	}
	if err := apply(); !errors.Is(err, apperr.ErrTopologyPlacement) {
		t.Fatalf("must not create lobby member: %v", err)
	}
	server := model.Server{NamespaceID: 1, ServerID: "entry", Kind: "backend", Lifecycle: "active", LobbyClusterID: &id}
	if err := db.Create(&server).Error; err != nil {
		t.Fatal(err)
	}
	next.Spec.Servers[2].LobbyClusterID = 31
	if err := apply(); !errors.Is(err, apperr.ErrTopologyPlacement) {
		t.Fatalf("unexpected cross-namespace lobby: %v", err)
	}
	checkedTopology(t, svc, 1)
	next.Spec.Servers[2].LobbyClusterID = id
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	got := checkedTopology(t, svc, 2)
	if len(got.Manifest.Spec.Servers) != 3 || got.Manifest.Spec.Servers[2].LobbyClusterID != id {
		t.Fatal("missing lobby")
	}
	if err := db.Model(&server).Update("lobby_cluster_id", 31).Error; err != nil {
		t.Fatal(err)
	}
	current, err := svc.Current(t.Context(), next.Metadata.Namespace)
	if err != nil || current.Consistent {
		t.Fatalf("moved member must invalidate current: %v", err)
	}
	if err := apply(); !errors.Is(err, apperr.ErrTopologyDrift) {
		t.Fatalf("replay must not repair placement: %v", err)
	}
}
