package repository

import (
	"errors"

	"gorm.io/gorm"
)

// ServerPlacement 是实例区服归属的解析结果（新真源 = server 表）。
// GroupCode 是大区 code（server.zone_id → zone.region_id → region.code），
// ZoneCode 是小区 code（server.zone_id → zone.code）。
// 两者与 config_item / file_object 的 (group_code, scope_target) 书写口径一致，
// 即 v1 时代 zone_assignment.group_code / zone_code 的同一个业务含义。
type ServerPlacement struct {
	ServerKind    string
	BCClusterCode string
	GroupCode     string
	ZoneCode      string
}

// ServerPlacementRepository 从新真源（server 表的 zone_id）解析实例归属。
// 取代已退役的 ZoneAssignmentRepository：旧 zone_assignment 表仅由 v1 写路径写入，
// 生产上恒 0 行，读它会把所有实例的归属解析成「未分配」（见 assignment_repo.go）。
type ServerPlacementRepository struct {
	db *gorm.DB
}

// NewServerPlacementRepository 构造仓库。
func NewServerPlacementRepository(db *gorm.DB) *ServerPlacementRepository {
	return &ServerPlacementRepository{db: db}
}

// FindByServer 解析某 (namespace, serverId) 的区服归属；无区服归属时返回 (nil, nil)。
//
// 归属判据是「已分配到小区」（server.zone_id 非空），大区 code 由 zone → region 解链取得。
// 据此，以下情形一律按「无归属」返回 (nil, nil)，由调用方回退 groupHint / 空 zone（与旧表语义一致）：
//   - server 行不存在（未注册资产）；
//   - 仅分配到 BC 集群的代理（bc_cluster_id，无 zone）——v1 时代代理本就不可被指派 zone；
//   - 仅加入大厅集群（lobby_cluster_id）、尚未落业务小区。
//
// 不按 lifecycle 过滤：归档 / 墓碑服的归属仍然是历史事实，运行资格由调用方各自的
// 环境与资产闸（ensureServerActiveForNamespace 等）把关，本查询只做纯投影。
//
// 单条 JOIN 查询取齐三张表，无 N+1（实例注册热路径每次注册都会调用）。
func (r *ServerPlacementRepository) FindByServer(ns, serverID string) (*ServerPlacement, error) {
	if ns == "" || serverID == "" {
		return nil, nil
	}
	var row struct {
		BCClusterCode string `gorm:"column:bc_cluster_code"`
		GroupCode     string `gorm:"column:group_code"`
		ZoneCode      string `gorm:"column:zone_code"`
	}
	err := r.db.Table("server").
		Select("bc_cluster.code AS bc_cluster_code, region.code AS group_code, zone.code AS zone_code").
		Joins("JOIN namespace ON namespace.id = server.namespace_id").
		Joins("JOIN zone ON zone.id = server.zone_id").
		Joins("JOIN region ON region.id = zone.region_id").
		Joins("JOIN bc_cluster ON bc_cluster.id = region.bc_cluster_id").
		Where("namespace.code = ? AND server.server_id = ?", ns, serverID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ServerPlacement{BCClusterCode: row.BCClusterCode, GroupCode: row.GroupCode, ZoneCode: row.ZoneCode}, nil
}

// FindByNamespace 一次性解析某 namespace 下全部实例的区服归属，返回 serverId → ServerPlacement 映射。
//
// 与 FindByServer 逐条查等价：同一组 JOIN、同一列口径、同一「已分配到小区」判据；
// 未分配 / 仅分到 BC 集群的代理 / 仅入大厅的 server 行不进入结果，调用方按「无归属」回退
// GroupHint 与空 zone（映射本身无序，调用方若需要稳定顺序请自行排序）。
//
// 供批量消费方使用（发布影响面预览、长轮询唤醒集合反查）：一次查询取齐整个环境，
// 避免按 serverId 逐个 FindByServer 的 N+1。
func (r *ServerPlacementRepository) FindByNamespace(ns string) (map[string]ServerPlacement, error) {
	if ns == "" {
		return map[string]ServerPlacement{}, nil
	}
	var rows []struct {
		ServerID      string `gorm:"column:server_id"`
		BCClusterCode string `gorm:"column:bc_cluster_code"`
		GroupCode     string `gorm:"column:group_code"`
		ZoneCode      string `gorm:"column:zone_code"`
	}
	err := r.db.Table("server").
		Select("server.server_id AS server_id, bc_cluster.code AS bc_cluster_code, region.code AS group_code, zone.code AS zone_code").
		Joins("JOIN namespace ON namespace.id = server.namespace_id").
		Joins("JOIN zone ON zone.id = server.zone_id").
		Joins("JOIN region ON region.id = zone.region_id").
		Joins("JOIN bc_cluster ON bc_cluster.id = region.bc_cluster_id").
		Where("namespace.code = ?", ns).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]ServerPlacement, len(rows))
	for _, row := range rows {
		out[row.ServerID] = ServerPlacement{BCClusterCode: row.BCClusterCode, GroupCode: row.GroupCode, ZoneCode: row.ZoneCode}
	}
	return out, nil
}

// CountAssignedByNamespace 统计某环境下「已分配到小区」的实例数（新真源 server.zone_id）。
//
// 供环境删除守卫判「是否仍有区服归属在用」。口径与 FindByNamespace 一致：只计 zone_id 非空的行，
// 仅挂 BC 集群 / 仅入大厅集群 / 未指派的实例不计入（与 v1 时代 zone_assignment 的业务含义相同）。
// 环境不存在或没有任何归属时返回 0，不报错（守卫只看计数）。
func (r *ServerPlacementRepository) CountAssignedByNamespace(ns string) (int64, error) {
	if ns == "" {
		return 0, nil
	}
	var n int64
	err := r.db.Table("server").
		Joins("JOIN namespace ON namespace.id = server.namespace_id").
		Joins("JOIN zone ON zone.id = server.zone_id").
		Where("namespace.code = ?", ns).
		Count(&n).Error
	if err != nil {
		return 0, err
	}
	return n, nil
}

// FindIdentityPlacement 用于核对显式身份声明。代理直接关联集群，后端经小区解析。
// 此处不把代理或大厅池成员当作已分配小区的服务器。
func (r *ServerPlacementRepository) FindIdentityPlacement(ns, serverID string) (*ServerPlacement, error) {
	var result struct {
		Kind         string
		ClusterCode  string
		RegionCode   string
		ZoneCode     string
		BoundCluster *uint
		BoundZone    *uint
	}
	err := r.db.Table("server").
		Select("server.kind AS kind, server.bc_cluster_id AS bound_cluster, server.zone_id AS bound_zone, bc_cluster.code AS cluster_code, region.code AS region_code, zone.code AS zone_code").
		Joins("JOIN namespace ON namespace.id = server.namespace_id").
		Joins("LEFT JOIN zone ON zone.id = server.zone_id").
		Joins("LEFT JOIN region ON region.id = zone.region_id").
		Joins("LEFT JOIN bc_cluster ON bc_cluster.id = COALESCE(server.bc_cluster_id,region.bc_cluster_id) AND bc_cluster.namespace_id = server.namespace_id").
		Where("namespace.code = ? AND server.server_id = ?", ns, serverID).Take(&result).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if result.BoundZone != nil && (result.BoundCluster != nil || result.ZoneCode == "" || result.RegionCode == "") ||
		(result.BoundZone != nil || result.BoundCluster != nil) && result.ClusterCode == "" {
		return nil, errors.New("无法核对服务器持久化归属")
	}
	return &ServerPlacement{ServerKind: result.Kind, BCClusterCode: result.ClusterCode, GroupCode: result.RegionCode, ZoneCode: result.ZoneCode}, nil
}
