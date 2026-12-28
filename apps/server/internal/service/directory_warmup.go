package service

import (
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
)

type DirectoryWarmup struct {
	Views    *healthview.Store
	registry *runtime.Registry
	expected map[string][]string
	until    time.Time
}

func NewDirectoryWarmup(db *gorm.DB, registry *runtime.Registry, ttl time.Duration) (*DirectoryWarmup, error) {
	var rows []struct{ Code, ServerID string }
	err := db.Table("server AS srv").Select("ns.code, srv.server_id").
		Joins("JOIN namespace AS ns ON ns.id = srv.namespace_id").
		Joins("JOIN agent_identity AS ai ON ai.namespace_id = srv.namespace_id AND ai.server_id = srv.server_id").
		Where("srv.lifecycle = ? AND ns.lifecycle = ? AND srv.kind = ? AND ai.status = ?", model.ServerLifecycleActive, model.NamespaceLifecycleActive, model.ServerKindBackend, model.AgentIdentityStatusActive).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	warmup := &DirectoryWarmup{registry: registry, expected: make(map[string][]string), until: time.Now().Add(ttl)}
	for _, row := range rows {
		warmup.expected[row.Code] = append(warmup.expected[row.Code], row.ServerID)
	}
	return warmup, nil
}

func (gate *DirectoryWarmup) WaitingCandidates(namespace string, id uint) bool {
	if gate == nil || !time.Now().Before(gate.until) {
		return false
	}
	if gate.Views == nil {
		return gate.Waiting(namespace)
	}
	for _, serverID := range gate.expected[namespace] {
		instance := gate.registry.Get(namespace, serverID)
		view, ok := gate.Views.Get(id, serverID)
		if instance == nil || !ok || view.ComputedAtMs < instance.RegisteredAt.UnixMilli() {
			return true
		}
	}
	return false
}

func (gate *DirectoryWarmup) Waiting(namespace string) bool {
	if gate == nil || !time.Now().Before(gate.until) {
		return false
	}
	for _, serverID := range gate.expected[namespace] {
		if gate.registry.Get(namespace, serverID) == nil {
			return true
		}
	}
	return false
}
