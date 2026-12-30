package repository

import (
	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// HealthFact 是一台 server 的健康 / 调度判定事实（FR-147，§4.5 事实来源的 DB 读侧投影）。
// 由健康计算轮每轮锁外读取；lost / level 等运行态判定不在此结构（属内存计算）。
type HealthFact struct {
	NamespaceID       uint
	Namespace         string // namespace code（展示 / 视图用）
	ServerID          string
	Kind              string // proxy / backend
	ZoneID            uint   // 当前空间的小区主键，未分配时为 0
	ZoneName          string // 健康面板显示名
	ZoneCode          string // 小区路由代码
	ZoneCodeAmbiguous bool   // 空间内有同代码小区，禁止按代码路由
	// LobbyClusterID 是该 server 的大厅归属；0 表示不是大厅成员。
	LobbyClusterID uint
	// NamespaceLobbyClusterID 是该 namespace 唯一大厅集群，供空大厅候选快照保留 clusterId。
	NamespaceLobbyClusterID uint
	// SharedPoolID 是该 server 的共享游戏池归属（FR-281）；0 表示不是共享池成员。
	SharedPoolID uint
	// NamespaceSharedPoolID 是该 namespace 唯一共享游戏池，供空池候选快照保留 poolId。
	NamespaceSharedPoolID uint
	Unassigned            bool // backend 且未归属 zone / lobby_cluster（§4.5 unassigned 输入）
	Draining              bool // server.draining（v2-zone-authority §3.6 权威）
	// IdentityStatus 当前 agent 身份状态（agent_identity.status 权威）；无身份行为空串。
	IdentityStatus string
}

// HealthFactsRepository 批量读取健康计算所需的 DB 事实（server / zone / namespace / agent_identity），
// 按表批量取、内存拼装，禁循环内查库（N+1）。
type HealthFactsRepository struct {
	db *gorm.DB
}

// NewHealthFactsRepository 构造仓库。
func NewHealthFactsRepository(db *gorm.DB) *HealthFactsRepository {
	return &HealthFactsRepository{db: db}
}

// ListAll 返回 active 在册 server 的健康判定事实；归档记录保留在 DB，但不参与健康计算。
func (r *HealthFactsRepository) ListAll() ([]HealthFact, error) {
	var servers []model.Server
	if err := r.db.Where("lifecycle = ?", model.ServerLifecycleActive).Find(&servers).Error; err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return []HealthFact{}, nil
	}
	zones, err := r.loadZoneRoutes(servers)
	if err != nil {
		return nil, err
	}
	lobbyByNamespaceID, err := r.loadLobbyClusterIDs()
	if err != nil {
		return nil, err
	}
	sharedByNamespaceID, err := r.loadSharedPoolIDs()
	if err != nil {
		return nil, err
	}
	nsCodeByID, err := r.loadNamespaceCodes()
	if err != nil {
		return nil, err
	}
	statusByKey, err := r.loadIdentityStatuses()
	if err != nil {
		return nil, err
	}
	facts := make([]HealthFact, 0, len(servers))
	for i := range servers {
		s := &servers[i]
		fact := HealthFact{
			NamespaceID: s.NamespaceID, Namespace: nsCodeByID[s.NamespaceID],
			ServerID: s.ServerID, Kind: s.Kind,
			NamespaceLobbyClusterID: lobbyByNamespaceID[s.NamespaceID],
			NamespaceSharedPoolID:   sharedByNamespaceID[s.NamespaceID],
			Draining:                s.Draining,
			IdentityStatus: statusByKey[healthFactKey{
				namespaceID: s.NamespaceID, serverID: s.ServerID,
			}],
		}
		if s.LobbyClusterID != nil {
			fact.LobbyClusterID = *s.LobbyClusterID
		}
		if s.SharedPoolID != nil {
			fact.SharedPoolID = *s.SharedPoolID
		}
		if s.ZoneID != nil {
			zone, ok := zones[*s.ZoneID]
			if ok && zone.NamespaceID == s.NamespaceID && zone.Code != "" {
				fact.ZoneID, fact.ZoneName, fact.ZoneCode = zone.ID, zone.Name, zone.Code
				fact.ZoneCodeAmbiguous = zone.ambiguous
			}
		}
		fact.Unassigned = s.Kind == model.ServerKindBackend && fact.ZoneID == 0 &&
			s.LobbyClusterID == nil && s.SharedPoolID == nil
		facts = append(facts, fact)
	}
	return facts, nil
}

// loadSharedPoolIDs 一次读取 namespace 唯一共享游戏池（FR-281），避免健康计算中逐实例查库。
func (r *HealthFactsRepository) loadSharedPoolIDs() (map[uint]uint, error) {
	var pools []model.SharedPool
	if err := r.db.Select("id", "namespace_id").Find(&pools).Error; err != nil {
		return nil, err
	}
	byNamespaceID := make(map[uint]uint, len(pools))
	for i := range pools {
		byNamespaceID[pools[i].NamespaceID] = pools[i].ID
	}
	return byNamespaceID, nil
}

// loadLobbyClusterIDs 一次读取 namespace 唯一大厅集群，避免健康计算中逐实例查库。
func (r *HealthFactsRepository) loadLobbyClusterIDs() (map[uint]uint, error) {
	var clusters []model.LobbyCluster
	if err := r.db.Select("id", "namespace_id").Find(&clusters).Error; err != nil {
		return nil, err
	}
	byNamespaceID := make(map[uint]uint, len(clusters))
	for i := range clusters {
		byNamespaceID[clusters[i].NamespaceID] = clusters[i].ID
	}
	return byNamespaceID, nil
}

// healthFactKey 按 (namespace, serverId) 定位身份状态（serverId 仅 namespace 内唯一）。
type healthFactKey struct {
	namespaceID uint
	serverID    string
}

type healthZoneRoute struct {
	ID          uint
	NamespaceID uint
	Code        string
	Name        string
	ambiguous   bool
}

// loadZoneRoutes 按空间读取完整小区目录。代码只在大区内唯一，空小区也参与消歧。
func (r *HealthFactsRepository) loadZoneRoutes(servers []model.Server) (map[uint]healthZoneRoute, error) {
	spaces := make(map[uint]struct{})
	for i := range servers {
		if servers[i].ZoneID != nil {
			spaces[servers[i].NamespaceID] = struct{}{}
		}
	}
	if len(spaces) == 0 {
		return nil, nil
	}
	ids := make([]uint, 0, len(spaces))
	for id := range spaces {
		ids = append(ids, id)
	}
	var rows []healthZoneRoute
	err := r.db.Table("zone").
		Select("zone.id, zone.code, zone.name, bc_cluster.namespace_id").
		Joins("JOIN region ON region.id = zone.region_id").
		Joins("JOIN bc_cluster ON bc_cluster.id = region.bc_cluster_id").
		Where("bc_cluster.namespace_id IN ?", ids).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	type zoneKey struct {
		namespaceID uint
		code        string
	}
	count := make(map[zoneKey]int, len(rows))
	for _, zone := range rows {
		count[zoneKey{zone.NamespaceID, zone.Code}]++
	}
	byID := make(map[uint]healthZoneRoute, len(rows))
	for _, zone := range rows {
		zone.ambiguous = count[zoneKey{zone.NamespaceID, zone.Code}] > 1
		byID[zone.ID] = zone
	}
	return byID, nil
}

// loadNamespaceCodes 批量取 namespace code 映射。
func (r *HealthFactsRepository) loadNamespaceCodes() (map[uint]string, error) {
	var namespaces []model.Namespace
	if err := r.db.Select("id", "code").Find(&namespaces).Error; err != nil {
		return nil, err
	}
	byID := make(map[uint]string, len(namespaces))
	for i := range namespaces {
		byID[namespaces[i].ID] = namespaces[i].Code
	}
	return byID, nil
}

// loadIdentityStatuses 批量取每台 server 的当前身份状态：同键多行（历史换绑）取 status_changed_at 最新一行。
func (r *HealthFactsRepository) loadIdentityStatuses() (map[healthFactKey]string, error) {
	var idents []model.AgentIdentity
	if err := r.db.Select("namespace_id", "server_id", "status", "status_changed_at").
		Order("status_changed_at ASC").Find(&idents).Error; err != nil {
		return nil, err
	}
	byKey := make(map[healthFactKey]string, len(idents))
	for i := range idents {
		// 升序遍历后写覆盖先写 → 留下 status_changed_at 最新的状态。
		if idents[i].ServerID.Assigned() {
			byKey[healthFactKey{namespaceID: idents[i].NamespaceID, serverID: string(idents[i].ServerID)}] = idents[i].Status
		}
	}
	return byKey, nil
}
