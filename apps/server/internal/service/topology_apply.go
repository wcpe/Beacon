package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/topology"
)

// TopologyApplyService persists the declarative physical topology and virtual
// route groups. Runtime endpoints, health and agent leases remain outside this
// path. The revision/digest pair is the compare-and-swap boundary for GitOps.
type TopologyApplyService struct {
	db *gorm.DB
}

func NewTopologyApplyService(db *gorm.DB) *TopologyApplyService {
	return &TopologyApplyService{db: db}
}

type ApplyTopologyParams struct {
	NamespaceID      uint
	ExpectedRevision uint64
	ExpectedDigest   string
	Operator         string
	ClientIP         string
	Revision         uint64
	SourcePath       string
	SourceCommit     string
	ManifestDigest   string
	Manifest         topology.Manifest
}

type TopologyApplyResult struct {
	NamespaceID     uint   `json:"namespaceId"`
	Revision        uint64 `json:"revision"`
	ManifestDigest  string `json:"manifestDigest"`
	SourcePath      string `json:"sourcePath"`
	Status          string `json:"status"`
	Applied         bool   `json:"applied"`
	ClusterCount    int    `json:"clusterCount"`
	RegionCount     int    `json:"regionCount"`
	ZoneCount       int    `json:"zoneCount"`
	RouteGroupCount int    `json:"routeGroupCount"`
}

var topologyCommit = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func canonicalTopologySourcePath(namespace string) string {
	return "environments/" + namespace + "/topology.yaml"
}

// prepare 在进入写事务前冻结来源并验证摘要。旧客户端可省略外层路径，声明的路径仍必须一致。
func (p *ApplyTopologyParams) prepare() ([]byte, error) {
	if p.Manifest.Metadata.Namespace == "" {
		return nil, apperr.ErrTopologyInvalid
	}
	if p.SourcePath == "" {
		p.SourcePath = canonicalTopologySourcePath(p.Manifest.Metadata.Namespace)
	}
	if p.SourcePath != canonicalTopologySourcePath(p.Manifest.Metadata.Namespace) ||
		(p.Manifest.Spec.Source.Path != "" && p.Manifest.Spec.Source.Path != p.SourcePath) {
		return nil, apperr.ErrTopologyInvalid
	}
	digest, err := p.Manifest.CanonicalDigest()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", apperr.ErrTopologyInvalid, err)
	}
	if p.ManifestDigest != digest {
		return nil, apperr.ErrTopologyDigestMismatch
	}
	if p.Revision != p.ExpectedRevision+1 {
		return nil, apperr.ErrTopologyRevisionConflict
	}
	manifestJSON, err := json.Marshal(p.Manifest)
	if err != nil || len(manifestJSON) > 65535 { // MySQL TEXT 按字节计，上限与 SQLite 一致。
		return nil, apperr.ErrTopologyInvalid
	}
	return manifestJSON, nil
}

// 只允许精确重放成功的请求。回滚也以新版本发布，不能回退序号。
func (s *TopologyApplyService) Apply(ctx context.Context, p ApplyTopologyParams) (TopologyApplyResult, error) {
	if s == nil || s.db == nil || p.NamespaceID == 0 || p.Revision == 0 || !topologyCommit.MatchString(p.SourceCommit) {
		return TopologyApplyResult{}, apperr.ErrInvalidParam
	}
	manifestJSON, err := p.prepare()
	if err != nil {
		return TopologyApplyResult{}, err
	}
	digest := p.ManifestDigest
	result := TopologyApplyResult{NamespaceID: p.NamespaceID, Revision: p.Revision, ManifestDigest: digest, SourcePath: p.SourcePath, Status: model.TopologyRevisionApplied}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先锁 namespace，即使还没有 revision 行，两个首发请求也按顺序执行。
		ns, err := lockTopologyNamespace(tx, "id = ?", p.NamespaceID)
		if err != nil {
			return err
		}
		if ns.Code != p.Manifest.Metadata.Namespace {
			return apperr.ErrTopologyNamespaceMismatch
		}
		state, err := currentTopology(tx, ns)
		if err != nil {
			return err
		}
		if !state.Consistent {
			return apperr.ErrTopologyDrift
		}
		if state.Revision == p.Revision && state.ManifestDigest == digest && state.SourcePath == p.SourcePath && state.SourceCommit == p.SourceCommit && state.previousDigest == p.ExpectedDigest {
			return nil
		}
		if state.Revision != p.ExpectedRevision || state.ManifestDigest != p.ExpectedDigest {
			return apperr.ErrTopologyRevisionConflict
		}
		projection, err := resolveTopology(tx, ns.ID, p.Manifest.Spec, true)
		if err != nil {
			return err
		}
		if err := applyTopologyRoutes(tx, p, projection); err != nil {
			return err
		}
		if err := storeTopologyRevision(tx, p, state, manifestJSON); err != nil {
			return err
		}
		after, err := currentTopology(tx, ns)
		if err != nil {
			return err
		}
		if !after.Consistent || after.Revision != p.Revision || after.ManifestDigest != digest || after.SourcePath != p.SourcePath || after.SourceCommit != p.SourceCommit {
			return apperr.ErrTopologyDrift
		}
		result.Applied = true
		result.ClusterCount = len(projection.clusters)
		result.RegionCount = projection.regionCount
		result.ZoneCount = len(projection.zones)
		result.RouteGroupCount = len(p.Manifest.Spec.Virtual.RouteGroups)
		return createAudit(tx, model.AuditLog{
			NamespaceCode: ns.Code, Operator: p.Operator, ClientIP: p.ClientIP,
			Action: "topology.apply", TargetType: "topology", TargetRef: fmt.Sprintf("%s/%d", ns.Code, p.Revision),
			Detail: auditJSON(map[string]any{"revision": p.Revision, "manifestDigest": digest, "sourcePath": p.SourcePath, "sourceCommit": p.SourceCommit,
				"expectedRevision": p.ExpectedRevision, "expectedDigest": p.ExpectedDigest}),
		})
	})
	if err != nil {
		return TopologyApplyResult{}, err
	}
	return result, nil
}

func applyTopologyRoutes(tx *gorm.DB, p ApplyTopologyParams, projection *topologyProjection) error {
	serverPKs, zones := projection.servers, projection.zones
	poolPKs, err := applyPools(tx, p.NamespaceID, p.Revision, serverPKs, p.Manifest.Spec.Pools)
	if err != nil {
		return err
	}
	if err := supersedePools(tx, p.NamespaceID, p.Revision, p.Manifest.Spec.Pools); err != nil {
		return err
	}
	if err := applyRoutes(tx, p.NamespaceID, p.Revision, serverPKs, poolPKs, p.Manifest.Spec.Routes); err != nil {
		return err
	}
	if err := supersedeRoutes(tx, p.NamespaceID, p.Revision, p.Manifest.Spec.Routes); err != nil {
		return err
	}
	if err := applyRouteGroups(tx, p.NamespaceID, p.Revision, zones, p.Manifest.Spec.Virtual.RouteGroups); err != nil {
		return err
	}
	if err := supersedeRouteGroups(tx, p.NamespaceID, p.Revision, p.Manifest.Spec.Virtual.RouteGroups); err != nil {
		return err
	}
	return nil
}

func storeTopologyRevision(tx *gorm.DB, p ApplyTopologyParams, state TopologyCurrent, manifestJSON []byte) error {
	if state.Revision != 0 {
		retired := tx.Model(&model.TopologyRevision{}).
			Where("namespace_id = ? AND status = ? AND revision = ? AND manifest_digest = ?", p.NamespaceID, model.TopologyRevisionApplied, state.Revision, state.ManifestDigest).
			Update("status", model.TopologyRevisionSuperseded)
		if retired.Error != nil {
			return retired.Error
		}
		if retired.RowsAffected != 1 {
			return apperr.ErrTopologyRevisionConflict
		}
	}
	now := time.Now().UTC()
	if err := tx.Create(&model.TopologyRevision{
		NamespaceID: p.NamespaceID, Revision: p.Revision, SourcePath: p.SourcePath, SourceCommit: p.SourceCommit,
		ManifestDigest: p.ManifestDigest, ManifestJSON: string(manifestJSON), Status: model.TopologyRevisionApplied, AppliedAt: &now,
	}).Error; err != nil {
		return err
	}
	return nil
}

func lockTopologyNamespace(tx *gorm.DB, query string, value any) (model.Namespace, error) {
	var ns model.Namespace
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(query, value).First(&ns).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ns, apperr.ErrNamespaceNotFound
	}
	if err == nil && ns.Lifecycle != model.NamespaceLifecycleActive {
		return ns, apperr.ErrNamespaceNotActive
	}
	return ns, err
}

func applyPools(tx *gorm.DB, namespaceID uint, revision uint64, serverPKs map[string]uint, pools map[string]topology.Pool) (map[string]uint, error) {
	poolPKs := make(map[string]uint, len(pools))
	for code, declared := range pools {
		var pool model.TopologyPool
		err := tx.Where("namespace_id = ? AND code = ?", namespaceID, code).First(&pool).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			pool = model.TopologyPool{NamespaceID: namespaceID, Code: code}
			if err := tx.Create(&pool).Error; err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
		if err := tx.Model(&pool).Updates(map[string]any{"lifecycle": "active", "revision": revision}).Error; err != nil {
			return nil, err
		}
		if err := tx.Where("pool_id = ?", pool.ID).Delete(&model.TopologyPoolMember{}).Error; err != nil {
			return nil, err
		}
		for _, member := range declared.Members {
			serverPK, ok := serverPKs[member]
			if !ok {
				return nil, fmt.Errorf("pool %q member %q: %w", code, member, apperr.ErrTopologyInvalid)
			}
			if err := tx.Create(&model.TopologyPoolMember{PoolID: pool.ID, ServerPK: serverPK}).Error; err != nil {
				return nil, err
			}
		}
		poolPKs[code] = pool.ID
	}
	return poolPKs, nil
}

func supersedePools(tx *gorm.DB, namespaceID uint, revision uint64, pools map[string]topology.Pool) error {
	keep := make(map[string]struct{}, len(pools))
	for code := range pools {
		keep[code] = struct{}{}
	}
	var existing []model.TopologyPool
	if err := tx.Where("namespace_id = ? AND lifecycle = ?", namespaceID, "active").Find(&existing).Error; err != nil {
		return err
	}
	for _, pool := range existing {
		if _, ok := keep[pool.Code]; ok {
			continue
		}
		if err := tx.Model(&pool).Updates(map[string]any{"lifecycle": "archived", "revision": revision}).Error; err != nil {
			return err
		}
	}
	return nil
}

func applyRoutes(tx *gorm.DB, namespaceID uint, revision uint64, serverPKs, poolPKs map[string]uint, routes []topology.Route) error {
	for _, declared := range routes {
		poolID, ok := poolPKs[declared.TargetPool]
		if !ok {
			return fmt.Errorf("route %q target pool %q: %w", declared.Code, declared.TargetPool, apperr.ErrTopologyInvalid)
		}
		var route model.TopologyRoute
		err := tx.Where("namespace_id = ? AND code = ?", namespaceID, declared.Code).First(&route).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			route = model.TopologyRoute{NamespaceID: namespaceID, Code: declared.Code}
			if err := tx.Create(&route).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err := tx.Model(&route).Updates(map[string]any{"target_pool_id": poolID, "lifecycle": "active", "revision": revision}).Error; err != nil {
			return err
		}
		if err := tx.Where("route_id = ?", route.ID).Delete(&model.TopologyRouteProxy{}).Error; err != nil {
			return err
		}
		for _, proxy := range declared.ProxyRefs {
			serverPK, ok := serverPKs[proxy]
			if !ok {
				return fmt.Errorf("route %q proxy %q: %w", declared.Code, proxy, apperr.ErrTopologyInvalid)
			}
			if err := tx.Create(&model.TopologyRouteProxy{RouteID: route.ID, ServerPK: serverPK}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func supersedeRoutes(tx *gorm.DB, namespaceID uint, revision uint64, routes []topology.Route) error {
	keep := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		keep[route.Code] = struct{}{}
	}
	var existing []model.TopologyRoute
	if err := tx.Where("namespace_id = ? AND lifecycle = ?", namespaceID, "active").Find(&existing).Error; err != nil {
		return err
	}
	for _, route := range existing {
		if _, ok := keep[route.Code]; ok {
			continue
		}
		if err := tx.Model(&route).Updates(map[string]any{"lifecycle": "archived", "revision": revision}).Error; err != nil {
			return err
		}
	}
	return nil
}

func applyRouteGroups(tx *gorm.DB, namespaceID uint, revision uint64, zones map[string]uint, groups []topology.RouteGroup) error {
	for _, declared := range groups {
		var group model.RouteGroup
		err := tx.Where("namespace_id = ? AND code = ?", namespaceID, declared.Code).First(&group).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			group = model.RouteGroup{NamespaceID: namespaceID, Code: declared.Code}
			if err := tx.Create(&group).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err := tx.Model(&group).Updates(map[string]any{
			"lifecycle": "active", "revision": revision,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("route_group_id = ?", group.ID).Delete(&model.RouteGroupZone{}).Error; err != nil {
			return err
		}
		for _, zoneCode := range declared.ZoneRefs {
			zoneID, ok := zones[zoneCode]
			if !ok {
				return fmt.Errorf("route group %q zone %q: %w", declared.Code, zoneCode, apperr.ErrTopologyInvalid)
			}
			if err := tx.Create(&model.RouteGroupZone{RouteGroupID: group.ID, ZoneID: zoneID}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func supersedeRouteGroups(tx *gorm.DB, namespaceID uint, revision uint64, groups []topology.RouteGroup) error {
	keep := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		keep[group.Code] = struct{}{}
	}
	var existing []model.RouteGroup
	if err := tx.Where("namespace_id = ? AND lifecycle = ?", namespaceID, "active").Find(&existing).Error; err != nil {
		return err
	}
	for _, group := range existing {
		if _, ok := keep[group.Code]; ok {
			continue
		}
		if err := tx.Model(&group).Updates(map[string]any{"lifecycle": "archived", "revision": revision}).Error; err != nil {
			return err
		}
	}
	return nil
}
