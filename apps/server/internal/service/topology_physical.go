package service

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/topology"
)

type topologyProjection struct {
	clusters    map[string]uint
	zones       map[string]uint
	servers     map[string]uint
	regionCount int
}

// 物理树只增不删。即使某个区没有列进最新版，它的 stableId 也不可复用。
// 已注册服务器只作引用，禁止按清单覆盖 v2 归属、入口、排空、归档或待审批状态。
func resolveTopology(tx *gorm.DB, namespaceID uint, spec topology.Spec, create bool) (*topologyProjection, error) {
	p := &topologyProjection{clusters: map[string]uint{}, zones: map[string]uint{}, servers: map[string]uint{}}
	newClusters, newZones := map[string]bool{}, map[string]bool{}
	lock := clause.Locking{Strength: "UPDATE"}
	for _, c := range spec.Physical.Clusters {
		var cluster model.BCCluster
		err := tx.Clauses(lock).Where("namespace_id = ? AND code = ?", namespaceID, c.Code).First(&cluster).Error
		if errors.Is(err, gorm.ErrRecordNotFound) && create {
			cluster = model.BCCluster{NamespaceID: namespaceID, Code: c.Code, Name: c.Code}
			err = tx.Create(&cluster).Error
			newClusters[c.Code] = true
		}
		if err != nil {
			return nil, err
		}
		if cluster.Code != c.Code {
			return nil, apperr.ErrTopologyPlacement
		}
		p.clusters[c.Code] = cluster.ID
		for _, r := range c.Regions {
			var region model.Region
			err := tx.Clauses(lock).Where("bc_cluster_id = ? AND code = ?", cluster.ID, r.Code).First(&region).Error
			if errors.Is(err, gorm.ErrRecordNotFound) && create {
				region = model.Region{BCClusterID: cluster.ID, Code: r.Code, Name: r.Code}
				err = tx.Create(&region).Error
			}
			if err != nil {
				return nil, err
			}
			if region.Code != r.Code {
				return nil, apperr.ErrTopologyPlacement
			}
			p.regionCount++
			for _, z := range r.Zones {
				var zones []model.Zone
				err := tx.Clauses(lock).Joins("JOIN region ON region.id = zone.region_id").
					Joins("JOIN bc_cluster ON bc_cluster.id = region.bc_cluster_id").
					Where("bc_cluster.namespace_id = ? AND (zone.code = ? OR zone.stable_id = ?)", namespaceID, z.Code, z.StableID).Limit(2).Find(&zones).Error
				if err != nil {
					return nil, err
				}
				if len(zones) == 0 && create {
					zone := model.Zone{RegionID: region.ID, Code: z.Code, StableID: z.StableID, Name: z.Code}
					if err := tx.Create(&zone).Error; err != nil {
						return nil, err
					}
					newZones[z.Code] = true
					p.zones[z.Code] = zone.ID
					continue
				}
				if len(zones) != 1 || zones[0].RegionID != region.ID || zones[0].Code != z.Code || zones[0].StableID != z.StableID {
					return nil, apperr.ErrTopologyPlacement
				}
				p.zones[z.Code] = zones[0].ID
			}
		}
	}
	if err := p.resolveServers(tx, namespaceID, spec.Servers, create, newClusters, newZones); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *topologyProjection) resolveServers(tx *gorm.DB, namespaceID uint, servers []topology.Server, create bool, newClusters, newZones map[string]bool) error {
	lock := clause.Locking{Strength: "UPDATE"}
	// 每个命名空间只有一个入口大厅池。声明入口时核对完整成员集合，不创建或迁移资产。
	var lobbyID uint
	lobbyMembers := 0
	for _, s := range servers {
		if s.LobbyClusterID != 0 {
			if lobbyID != 0 && lobbyID != s.LobbyClusterID {
				return apperr.ErrTopologyPlacement
			}
			lobbyID = s.LobbyClusterID
			lobbyMembers++
		}
	}
	if lobbyID != 0 {
		var pool model.LobbyCluster
		err := tx.Clauses(lock).Where("namespace_id = ? AND id = ?", namespaceID, lobbyID).First(&pool).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperr.ErrTopologyPlacement
		}
		if err != nil {
			return err
		}
		var members []model.Server
		if err := tx.Clauses(lock).Select("id").Where("namespace_id = ? AND lobby_cluster_id = ? AND lifecycle = ?", namespaceID, lobbyID, model.ServerLifecycleActive).Limit(lobbyMembers + 1).Find(&members).Error; err != nil {
			return err
		}
		if len(members) != lobbyMembers {
			return apperr.ErrTopologyPlacement
		}
	}
	for _, s := range servers {
		var server model.Server
		err := tx.Clauses(lock).Where("namespace_id = ? AND server_id = ?", namespaceID, s.ServerID).First(&server).Error
		if errors.Is(err, gorm.ErrRecordNotFound) && create {
			err = p.createServer(tx, namespaceID, s, newClusters, newZones, &server)
		}
		if err != nil {
			return err
		}
		// 发布维护只影响临时准入。核验操作所属服务器及未关闭状态，只在本地投影还原原始期望。
		if server.ServingOperationID != "" {
			if err := checkServingMaintenance(tx, server, s); err != nil {
				return err
			}
			server.Draining = false
		}
		if !p.matchesServer(server, s) {
			return apperr.ErrTopologyPlacement
		}
		if s.IsDefaultEntry {
			var others []model.Server
			if err := tx.Clauses(lock).Select("id").Where("zone_id = ? AND id <> ? AND is_default_entry = ?", *server.ZoneID, server.ID, true).Limit(1).Find(&others).Error; err != nil {
				return err
			}
			if len(others) > 0 {
				return apperr.ErrTopologyPlacement
			}
		}
		p.servers[s.ServerID] = server.ID
	}
	return nil
}

func (p *topologyProjection) createServer(tx *gorm.DB, namespaceID uint, s topology.Server, newClusters, newZones map[string]bool, server *model.Server) error {
	lock := clause.Locking{Strength: "UPDATE"}
	// 新建声明资产仅限同一次发布中新建的物理目标，不能给已有区添加入口。
	isProxy := s.Kind == model.ServerKindProxy
	if s.LobbyClusterID != 0 || s.DesiredState != "active" || (isProxy && !newClusters[s.ClusterRef]) || (!isProxy && !newZones[s.ZoneRef]) {
		return apperr.ErrTopologyPlacement
	}
	var identities []model.AgentIdentity
	if err := tx.Clauses(lock).Select("id").Where("namespace_id = ? AND server_id = ?", namespaceID, s.ServerID).Limit(1).Find(&identities).Error; err != nil {
		return err
	}
	if len(identities) != 0 {
		return apperr.ErrTopologyPlacement
	}
	*server = model.Server{NamespaceID: namespaceID, ServerID: s.ServerID, Kind: s.Kind, Lifecycle: model.ServerLifecycleActive, IsDefaultEntry: s.IsDefaultEntry}
	if isProxy {
		id := p.clusters[s.ClusterRef]
		server.BCClusterID = &id
	} else {
		id := p.zones[s.ZoneRef]
		server.ZoneID = &id
	}
	return tx.Create(server).Error
}

func (p *topologyProjection) matchesServer(row model.Server, s topology.Server) bool {
	if row.ServerID != s.ServerID || row.Kind != s.Kind || row.Lifecycle != model.ServerLifecycleActive ||
		row.PendingZoneID != nil || row.PendingBCClusterID != nil || row.SharedPoolID != nil ||
		row.IsDefaultEntry != s.IsDefaultEntry || (s.DesiredState != "active" && s.DesiredState != "draining") || row.Draining != (s.DesiredState == "draining") {
		return false
	}
	if s.LobbyClusterID != 0 {
		return row.Kind == model.ServerKindBackend && row.BCClusterID == nil && row.ZoneID == nil && !row.IsDefaultEntry &&
			row.LobbyClusterID != nil && *row.LobbyClusterID == s.LobbyClusterID
	}
	if row.LobbyClusterID != nil {
		return false
	}
	if row.Kind == model.ServerKindProxy {
		return row.ZoneID == nil && row.BCClusterID != nil && *row.BCClusterID == p.clusters[s.ClusterRef]
	}
	return row.BCClusterID == nil && row.ZoneID != nil && *row.ZoneID == p.zones[s.ZoneRef]
}

func checkServingMaintenance(tx *gorm.DB, server model.Server, desired topology.Server) error {
	if !server.Draining || server.Kind != model.ServerKindBackend || desired.DesiredState != "active" {
		return apperr.ErrTopologyPlacement
	}
	var op model.ServingOperation
	err := tx.Where("operation_id=? AND server_pk=? AND resumed_run_id=''", server.ServingOperationID, server.ID).Take(&op).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperr.ErrTopologyPlacement
	}
	if err != nil {
		return err
	}
	if op.Owner == "" || op.RequestRunID == "" {
		return apperr.ErrTopologyPlacement
	}
	return nil
}
