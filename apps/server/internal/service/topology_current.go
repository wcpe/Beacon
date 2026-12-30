package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/topology"
)

// TopologyCurrent 是同一个事务内读取的已发布快照和投影核对结果。
type TopologyCurrent struct {
	NamespaceID    uint               `json:"namespaceId"`
	Namespace      string             `json:"namespace"`
	Revision       uint64             `json:"revision"`
	ManifestDigest string             `json:"manifestDigest"`
	SourcePath     string             `json:"sourcePath"`
	SourceCommit   string             `json:"sourceCommit"`
	Consistent     bool               `json:"consistent"`
	Manifest       *topology.Manifest `json:"manifest"`
	previousDigest string
}

func (s *TopologyApplyService) Current(ctx context.Context, namespace string) (TopologyCurrent, error) {
	var state TopologyCurrent
	if s == nil || s.db == nil || strings.TrimSpace(namespace) == "" {
		return state, apperr.ErrInvalidParam
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ns, err := lockTopologyNamespace(tx, "code = ?", namespace)
		if err != nil {
			return err
		}
		if ns.Code != namespace {
			return apperr.ErrTopologyNamespaceMismatch
		}
		state, err = currentTopology(tx, ns)
		return err
	})
	return state, err
}

func currentTopology(tx *gorm.DB, ns model.Namespace) (TopologyCurrent, error) {
	state := TopologyCurrent{NamespaceID: ns.ID, Namespace: ns.Code}
	var latest []model.TopologyRevision
	if err := tx.Where("namespace_id = ?", ns.ID).Order("revision DESC").Limit(2).Find(&latest).Error; err != nil {
		return state, err
	}
	var spec topology.Spec
	if len(latest) > 0 {
		if err := state.loadRevision(tx, ns, latest); err != nil {
			if errors.Is(err, apperr.ErrTopologyDrift) {
				return state, nil
			}
			return state, err
		}
		spec = state.Manifest.Spec
	}
	projection, err := resolveTopology(tx, ns.ID, spec, false)
	if errors.Is(err, apperr.ErrTopologyPlacement) || errors.Is(err, gorm.ErrRecordNotFound) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = projection.checkRoutes(tx, ns.ID, state.Revision, spec)
	if errors.Is(err, apperr.ErrTopologyDrift) {
		return state, nil
	}
	state.Consistent = err == nil
	return state, err
}

// 已存内容损坏或版本不连续属于漂移。读库错误仍返回调用方，避免把读失败解释为首次发布。
func (state *TopologyCurrent) loadRevision(tx *gorm.DB, ns model.Namespace, latest []model.TopologyRevision) error {
	row := latest[0]
	state.Revision, state.ManifestDigest, state.SourceCommit = row.Revision, row.ManifestDigest, row.SourceCommit
	state.SourcePath = row.SourcePath
	if state.SourcePath == "" {
		state.SourcePath = canonicalTopologySourcePath(ns.Code)
	}
	if row.Status != model.TopologyRevisionApplied || row.Revision == 0 || row.AppliedAt == nil || !topologyCommit.MatchString(row.SourceCommit) || state.SourcePath != canonicalTopologySourcePath(ns.Code) {
		return apperr.ErrTopologyDrift
	}
	if row.Revision > 1 {
		if len(latest) != 2 || latest[1].Revision != row.Revision-1 || latest[1].Status != model.TopologyRevisionSuperseded {
			return apperr.ErrTopologyDrift
		}
		state.previousDigest = latest[1].ManifestDigest
	}
	var count int64
	if err := tx.Model(&model.TopologyRevision{}).Where("namespace_id = ? AND status <> ?", ns.ID, model.TopologyRevisionSuperseded).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return apperr.ErrTopologyDrift
	}
	var m topology.Manifest
	if json.Unmarshal([]byte(row.ManifestJSON), &m) != nil || m.Metadata.Namespace != ns.Code {
		return apperr.ErrTopologyDrift
	}
	digest, err := m.CanonicalDigest()
	if err != nil || digest != row.ManifestDigest {
		return apperr.ErrTopologyDrift
	}
	canonical, err := json.Marshal(m)
	if err != nil || string(canonical) != row.ManifestJSON {
		return apperr.ErrTopologyDrift
	}
	state.Manifest = &m
	return nil
}

// 与物理资产不同，这三类表仅由发布维护。多出一条 active 映射也视为漂移。
func (p *topologyProjection) checkRoutes(tx *gorm.DB, ns uint, rev uint64, spec topology.Spec) error {
	active := func(dst any) error {
		return tx.Where("namespace_id = ? AND lifecycle = ?", ns, "active").Find(dst).Error
	}
	var groups []model.RouteGroup
	if err := active(&groups); err != nil {
		return err
	}
	if len(groups) != len(spec.Virtual.RouteGroups) {
		return apperr.ErrTopologyDrift
	}
	groupRefs := map[string][]string{}
	for _, g := range spec.Virtual.RouteGroups {
		groupRefs[g.Code] = g.ZoneRefs
	}
	for _, g := range groups {
		refs, ok := groupRefs[g.Code]
		if !ok || g.Revision != rev {
			return apperr.ErrTopologyDrift
		}
		if err := checkTopologyRefs(tx.Model(&model.RouteGroupZone{}).Where("route_group_id = ?", g.ID), "zone_id", refs, p.zones); err != nil {
			return err
		}
	}
	var pools []model.TopologyPool
	if err := active(&pools); err != nil {
		return err
	}
	if len(pools) != len(spec.Pools) {
		return apperr.ErrTopologyDrift
	}
	poolIDs := map[string]uint{}
	for _, pool := range pools {
		declared, ok := spec.Pools[pool.Code]
		if !ok || pool.Revision != rev {
			return apperr.ErrTopologyDrift
		}
		if err := checkTopologyRefs(tx.Model(&model.TopologyPoolMember{}).Where("pool_id = ?", pool.ID), "server_pk", declared.Members, p.servers); err != nil {
			return err
		}
		poolIDs[pool.Code] = pool.ID
	}
	var routes []model.TopologyRoute
	if err := active(&routes); err != nil {
		return err
	}
	if len(routes) != len(spec.Routes) {
		return apperr.ErrTopologyDrift
	}
	declaredRoutes := map[string]topology.Route{}
	for _, r := range spec.Routes {
		declaredRoutes[r.Code] = r
	}
	for _, r := range routes {
		declared, ok := declaredRoutes[r.Code]
		if !ok || r.Revision != rev || r.TargetPoolID != poolIDs[declared.TargetPool] {
			return apperr.ErrTopologyDrift
		}
		if err := checkTopologyRefs(tx.Model(&model.TopologyRouteProxy{}).Where("route_id = ?", r.ID), "server_pk", declared.ProxyRefs, p.servers); err != nil {
			return err
		}
	}
	return nil
}

func checkTopologyRefs(query *gorm.DB, column string, refs []string, ids map[string]uint) error {
	var rows []uint
	if err := query.Pluck(column, &rows).Error; err != nil {
		return err
	}
	if len(rows) != len(refs) {
		return apperr.ErrTopologyDrift
	}
	want := map[uint]bool{}
	for _, ref := range refs {
		want[ids[ref]] = true
	}
	for _, id := range rows {
		if !want[id] {
			return apperr.ErrTopologyDrift
		}
		delete(want, id)
	}
	return nil
}
