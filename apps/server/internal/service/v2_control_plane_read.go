package service

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
)

// ServerView 是 server 资产的富化视图（camelCase + 计算字段），对齐前端 zone-authority mock 的 ServerItem。
// 名称字段沿 zone→region→bc_cluster 链取；online 取运行时口径：进程内注册表中该实例状态为 online 或 degraded
// （真源见 runtime.Registry，与 serverOnline / 拓扑 / 发现同口径）。身份 active 只代表「已接入」，
// 进程已死仍会停在 active，不得据其判断在线（否则运维脚本会把死进程误报在线）。
type ServerView struct {
	ID              uint                 `json:"id"`
	NamespaceID     uint                 `json:"namespaceId"`
	ServerID        string               `json:"serverId"`
	DisplayName     string               `json:"displayName"`
	Kind            string               `json:"kind"`
	BCClusterID     *uint                `json:"bcClusterId"`
	BCClusterName   *string              `json:"bcClusterName"`
	LobbyClusterID  *uint                `json:"lobbyClusterId"`
	SharedPoolID    *uint                `json:"sharedPoolId"`
	ZoneID          *uint                `json:"zoneId"`
	ZoneName        *string              `json:"zoneName"`
	RegionName      *string              `json:"regionName"`
	PendingZoneID   *uint                `json:"pendingZoneId"`
	PendingZoneName *string              `json:"pendingZoneName"`
	IsDefaultEntry  bool                 `json:"isDefaultEntry"`
	Draining        bool                 `json:"draining"`
	Lifecycle       string               `json:"lifecycle"`
	LifecycleStatus string               `json:"lifecycleStatus"`
	EffectiveActive bool                 `json:"effectiveActive"`
	Tombstone       *ServerTombstoneView `json:"tombstone,omitempty"`
	Online          bool                 `json:"online"`
	Assigned        bool                 `json:"assigned"`
	// Tags server 键值标签（FR-227），按 key 升序；无标签为空数组。
	Tags []ServerTagView `json:"tags"`
	// Identity* 是 Beacon 对 CoreLib/JM identity contract 的一致性观测。
	// 未注册或旧 agent 统一标记 legacy，便于 JM 在 /admin/v2/servers 读取。
	IdentityStatus          string    `json:"identityStatus"`
	IdentityReason          string    `json:"identityReason,omitempty"`
	IdentityContractVersion int       `json:"identityContractVersion,omitempty"`
	IdentityEpoch           uint64    `json:"identityEpoch,omitempty"`
	CreatedAt               time.Time `json:"createdAt"`
}

// ServerTombstoneView 是永久墓碑的脱敏审计摘要。
type ServerTombstoneView struct {
	At                time.Time `json:"at"`
	By                string    `json:"by"`
	Reason            string    `json:"reason"`
	ApprovalRequestID string    `json:"approvalRequestId"`
}

// onlineKey 唯一定位一台 server（namespace 内 serverId 唯一）。
type onlineKey struct {
	namespaceID uint
	serverID    string
}

// isServerAssigned 判断 server 是否已有任一权威归属。
func isServerAssigned(s *model.Server) bool {
	return s.ZoneID != nil || s.BCClusterID != nil || s.LobbyClusterID != nil || s.SharedPoolID != nil
}

// enrichServers 把 server 行批量富化为视图：一次性批量取名与在线态，禁循环内查库（N+1）。
// registry 为运行态注册表（在线真源）；未装配（nil）时全部按离线处理。
func enrichServers(db *gorm.DB, registry *runtime.Registry, servers []model.Server) ([]ServerView, error) {
	if len(servers) == 0 {
		return []ServerView{}, nil
	}
	zoneIDs, bcIDs, serverIDs := collectServerRefs(servers)
	zoneByID, regionNameByID, err := loadZoneRegionNames(db, zoneIDs)
	if err != nil {
		return nil, err
	}
	bcNameByID, err := loadBCClusterNames(db, bcIDs)
	if err != nil {
		return nil, err
	}
	onlineKeys, err := loadOnlineServerKeys(db, registry, serverIDs)
	if err != nil {
		return nil, err
	}
	tagsByServer, err := loadServerTags(db, collectServerPKs(servers))
	if err != nil {
		return nil, err
	}
	namespaceCodes, err := loadNamespaceCodes(db, servers)
	if err != nil {
		return nil, err
	}
	views := make([]ServerView, 0, len(servers))
	for i := range servers {
		view := buildServerView(&servers[i], zoneByID, regionNameByID, bcNameByID, onlineKeys)
		view.Tags = tagsByServer[servers[i].ID]
		// The runtime registry is the observation source. A server with no
		// current runtime entry is still queryable and explicitly legacy.
		view.IdentityStatus = "legacy"
		view.IdentityReason = "identity contract missing or instance offline"
		if registry != nil {
			if inst := registry.Get(namespaceCodes[servers[i].NamespaceID], servers[i].ServerID); inst != nil {
				if inst.IdentityStatus != "" {
					view.IdentityStatus = inst.IdentityStatus
					view.IdentityReason = inst.IdentityReason
					view.IdentityContractVersion = inst.IdentityContractVersion
					view.IdentityEpoch = inst.IdentityEpoch
				}
			}
		}
		if view.Tags == nil {
			view.Tags = []ServerTagView{}
		}
		views = append(views, view)
	}
	return views, nil
}

// collectServerPKs 收集 server 主键集合（标签批量查询用）。
func collectServerPKs(servers []model.Server) []uint {
	pks := make([]uint, 0, len(servers))
	for i := range servers {
		pks = append(pks, servers[i].ID)
	}
	return pks
}

// collectServerRefs 收集需批量查名的 zone / bc_cluster id 与 serverId 去重集合。
func collectServerRefs(servers []model.Server) (zoneIDs, bcIDs []uint, serverIDs []string) {
	zoneSet := map[uint]struct{}{}
	bcSet := map[uint]struct{}{}
	serverSet := map[string]struct{}{}
	for i := range servers {
		addUintPtr(zoneSet, servers[i].ZoneID)
		addUintPtr(zoneSet, servers[i].PendingZoneID)
		addUintPtr(bcSet, servers[i].BCClusterID)
		serverSet[servers[i].ServerID] = struct{}{}
	}
	return uintKeys(zoneSet), uintKeys(bcSet), stringKeys(serverSet)
}

// loadNamespaceCodes resolves namespace IDs to their stable codes for runtime
// registry lookup. It is a single batched read alongside the other view joins.
func loadNamespaceCodes(db *gorm.DB, servers []model.Server) (map[uint]string, error) {
	ids := make([]uint, 0, len(servers))
	seen := make(map[uint]struct{}, len(servers))
	for _, server := range servers {
		if _, ok := seen[server.NamespaceID]; ok {
			continue
		}
		seen[server.NamespaceID] = struct{}{}
		ids = append(ids, server.NamespaceID)
	}
	out := make(map[uint]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []model.Namespace
	if err := db.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.Code
	}
	return out, nil
}

// loadZoneRegionNames 批量取 zone 行与其所属 region 名。
func loadZoneRegionNames(db *gorm.DB, zoneIDs []uint) (map[uint]model.Zone, map[uint]string, error) {
	zoneByID := map[uint]model.Zone{}
	regionNameByID := map[uint]string{}
	if len(zoneIDs) == 0 {
		return zoneByID, regionNameByID, nil
	}
	var zones []model.Zone
	if err := db.Where("id IN ?", zoneIDs).Find(&zones).Error; err != nil {
		return nil, nil, err
	}
	regionSet := map[uint]struct{}{}
	for i := range zones {
		zoneByID[zones[i].ID] = zones[i]
		regionSet[zones[i].RegionID] = struct{}{}
	}
	if len(regionSet) == 0 {
		return zoneByID, regionNameByID, nil
	}
	var regions []model.Region
	if err := db.Where("id IN ?", uintKeys(regionSet)).Find(&regions).Error; err != nil {
		return nil, nil, err
	}
	for i := range regions {
		regionNameByID[regions[i].ID] = regions[i].Code
	}
	return zoneByID, regionNameByID, nil
}

// loadBCClusterNames 批量取 bc_cluster 名。
func loadBCClusterNames(db *gorm.DB, bcIDs []uint) (map[uint]string, error) {
	byID := map[uint]string{}
	if len(bcIDs) == 0 {
		return byID, nil
	}
	var clusters []model.BCCluster
	if err := db.Where("id IN ?", bcIDs).Find(&clusters).Error; err != nil {
		return nil, err
	}
	for i := range clusters {
		byID[clusters[i].ID] = clusters[i].Code
	}
	return byID, nil
}

// instanceUsable 判运行态实例是否算「在线」：online 或 degraded（心跳已陈旧但未达 TTL，仍属可用集合）。
// 与 serverOnline 共用同一判据，保证 /admin/v2/servers 列表 / 单台详情 / 生命周期影响预览三处口径不漂移。
func instanceUsable(status string) bool {
	return status == runtime.StatusOnline || status == runtime.StatusDegraded
}

// loadOnlineServerKeys 批量取「运行时在线」的 (namespaceId, serverId) 键集合。
// 真源是进程内运行态注册表（instanceUsable：online / degraded），**不是** agent_identity.status——
// 身份 active 只表示已接入，进程被杀后没有写点把它改回去，据此判在线会造成假阳性。
// registry 未装配（nil）时一律按离线返回，与 serverOnline 的缺省行为一致；此分支打一次 WARN 留痕，
// 让「某装配点漏注入 registry 导致 online 恒为 false」这类静默降级可被搜到、可定位。
//
// 成本口径（诚实表述）：内存侧对注册表做一次**零拷贝全表遍历**（runtime.Registry.ForEach，不 clone 任何字段），
// 只计 online / degraded 且落在待查 serverId 集合内的实例；DB 侧做一次 `SELECT id, code`——**是全表读**
// （namespace 是部署级配置表，行数量级为环境数，代价可忽略），再按**归一后**的 code 建映射。
//
// 为什么 DB 侧是全表而非按命中 code 收窄（`WHERE code IN …`）：归一后的小写 code 与库中原始大小写未必
// 相等（sqlite 字符串比较大小写敏感，`IN ('prod')` 匹配不到 `code='PROD'`），收窄会重新引入漏配；
// 全表读换来「不依赖 DB 排序规则、两种方言行为一致」。这与本仓既有的 AlertOrphanMatchKey 取向一致。
func loadOnlineServerKeys(db *gorm.DB, registry *runtime.Registry, serverIDs []string) (map[onlineKey]struct{}, error) {
	keys := map[onlineKey]struct{}{}
	if registry == nil {
		// 漏注入注册表 = 在线判据整体静默失效：不打断调用方（沿用 serverOnline 的「nil 即离线」缺省），
		// 但必须留痕，便于搜 loadOnlineServerKeys 定位哪个 service 装配点忘了注入 runtime.Registry。
		slog.Warn("loadOnlineServerKeys：运行态注册表未装配（registry 为 nil），online 将恒为 false，请检查该 service 装配点是否漏注入 runtime.Registry")
		return keys, nil
	}
	if len(serverIDs) == 0 {
		return keys, nil
	}
	wanted := make(map[string]struct{}, len(serverIDs))
	for _, sid := range serverIDs {
		if sid != "" {
			wanted[sid] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return keys, nil
	}
	// 零拷贝全表遍历（不按 namespace 过滤，避免 code/id 口径混淆）：只留可用状态且落在待查 serverId 集合内的实例。
	// 命中实例自带所属 namespace code，因此同名 serverId 落在别的 namespace 时不会误判本 namespace 在线。
	// 死锁约束：ForEach 在注册表读锁内同步回调，故回调内仅做局部 map/slice 写入，绝不二次访问 registry（会重入死锁）。
	type codeKey struct {
		namespaceCode string
		serverID      string
	}
	hits := make([]codeKey, 0, len(wanted))
	registry.ForEach(func(ns, serverID, status string) bool {
		if !instanceUsable(status) {
			return true // 可用状态判据（online/degraded）集中在 service 层，runtime 保持中立
		}
		if _, ok := wanted[serverID]; !ok {
			return true
		}
		hits = append(hits, codeKey{namespaceCode: ns, serverID: serverID})
		return true
	})
	if len(hits) == 0 {
		return keys, nil
	}
	// 按**归一后**的 code 建表（ToLower + TrimSpace，与 repository.AlertOrphanMatchKey 同范式）。
	//
	// 为什么要归一：注册表分桶键来自 agent 上报的原始字符串（instance_service 直接写 p.Namespace，
	// 上游 ensureServerActiveForNamespace 对不存在的 namespace 返回 nil、不校验也不改写），
	// 而这里要与 DB 的 code 列做 join。两侧仅大小写/空白不同即匹配不上——且 sqlite 的字符串
	// 比较默认**大小写敏感**，故归一必须同时作用于查询入参与建表两端。该形态在本仓已有先例
	// 并被定性为「安全红线被绕过」级（AlertOrphanMatchKey）。
	//
	// 为什么不在 SQL 侧用 `WHERE code IN (...)` 收窄：归一后的小写 code 与库中原始大小写未必
	// 相等（sqlite 下 `IN ('prod')` 匹配不到 `code='PROD'`），收窄会重新引入同一漏配；而
	// namespace 表极小（部署级配置表），全取一次并归一建表的代价可忽略，换来的是
	// 「不依赖 DB 排序规则、两种方言行为一致」。
	var namespaces []model.Namespace
	if err := db.Select("id", "code").Find(&namespaces).Error; err != nil {
		return nil, err
	}
	idByCode := make(map[string]uint, len(namespaces))
	idSeenCode := make(map[string]string, len(namespaces)) // 归一键 → 首个占用它的原始 code（供碰撞时说清是哪两个）
	for i := range namespaces {
		key := normalizeNamespaceCode(namespaces[i].Code)
		prevID, dup := idByCode[key]
		if !dup {
			idByCode[key] = namespaces[i].ID
			idSeenCode[key] = namespaces[i].Code
			continue
		}
		if prevID == namespaces[i].ID {
			continue // 同一行（不应发生，防御性）
		}
		// 归一后碰撞：DB 里同时存在仅大小写/空白不同的 code（sqlite 的 BINARY 排序规则下
		// uniqueIndex 允许这种共存，MySQL 默认 ci 排序规则才会挡下）。此时归一键无法唯一
		// 定位 namespace——继续建表会让「后写覆盖先写」，把某个环境实例的在线状态算到另一个
		// 环境上（跨环境串号）。故**删除该歧义键**并留痕：宁可两边都不点亮，也不点亮错的。
		delete(idByCode, key)
		slog.Warn("存在仅大小写/空白不同的 namespace code，归一后无法区分，相关实例将不被判为在线",
			"原始codeA", idSeenCode[key], "原始codeB", namespaces[i].Code, "归一键", key)
	}
	for _, hit := range hits {
		id, ok := idByCode[normalizeNamespaceCode(hit.namespaceCode)]
		if !ok {
			// 留痕而非静默跳过：命中失败意味着这台**运行中**的实例会被显示为 offline——
			// 与本次修复要消灭的「口径假象」同型，只是方向相反（假阴性）。不记日志就无人能发现。
			slog.Warn("运行态实例的 namespace 定位不到对应行，该实例将被判为离线",
				"namespace", hit.namespaceCode, "serverId", hit.serverID)
			continue
		}
		keys[onlineKey{namespaceID: id, serverID: hit.serverID}] = struct{}{}
	}
	return keys, nil
}

// normalizeNamespaceCode 归一 namespace code 用于跨源匹配（注册表上报值 ↔ DB code 列）。
// 归一规则（ToLower + TrimSpace）取自 repository.AlertOrphanMatchKey 的同一取向：仅大小写与首尾空白
// 差异不应导致匹配失败。
//
// 与 AlertOrphanMatchKey 的**有意差异**（勿误以为可互换）：
//   - AlertOrphanMatchKey 同时归一 ServerID，本函数**只**归一 namespace——serverId 在本函数的两个
//     来源（注册表 ServerID 与 server 行的 server_id 列）本就同源同形，无需归一；
//   - 二者归一对象不同（一个是「告警归属键」、一个是「namespace code」），故未强行合并为一份实现。
//     若将来收敛为单一函数，须先确认两侧的归一字段集合一致。
func normalizeNamespaceCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

// buildServerView 组装单台 server 视图（纯内存，名称来自已批量取的映射）。
func buildServerView(s *model.Server, zoneByID map[uint]model.Zone, regionNameByID, bcNameByID map[uint]string, online map[onlineKey]struct{}) ServerView {
	displayName := s.DisplayName
	if displayName == "" {
		displayName = s.ServerID
	}
	lifecycle := serverLifecycleValue(s)
	view := ServerView{
		ID: s.ID, NamespaceID: s.NamespaceID, ServerID: s.ServerID, DisplayName: displayName, Kind: s.Kind,
		BCClusterID: s.BCClusterID, LobbyClusterID: s.LobbyClusterID, SharedPoolID: s.SharedPoolID,
		ZoneID: s.ZoneID, PendingZoneID: s.PendingZoneID,
		IsDefaultEntry: s.IsDefaultEntry, Draining: s.Draining, Lifecycle: lifecycle,
		LifecycleStatus: lifecycle, EffectiveActive: lifecycle == model.ServerLifecycleActive,
		Assigned: isServerAssigned(s), CreatedAt: s.CreatedAt,
	}
	if s.BCClusterID != nil {
		if name, ok := bcNameByID[*s.BCClusterID]; ok {
			view.BCClusterName = &name
		}
	}
	if s.ZoneID != nil {
		if zone, ok := zoneByID[*s.ZoneID]; ok {
			zoneName := zone.Code
			view.ZoneName = &zoneName
			if regionName, ok := regionNameByID[zone.RegionID]; ok {
				view.RegionName = &regionName
			}
		}
	}
	if s.TombstonedAt != nil {
		view.Tombstone = &ServerTombstoneView{At: *s.TombstonedAt, By: s.TombstonedBy, Reason: s.TombstoneReason, ApprovalRequestID: s.TombstoneApprovalRequestID}
	}
	if s.PendingZoneID != nil {
		if zone, ok := zoneByID[*s.PendingZoneID]; ok {
			pendingName := zone.Code
			view.PendingZoneName = &pendingName
		}
	}
	if isServerActive(s) {
		_, view.Online = online[onlineKey{namespaceID: s.NamespaceID, serverID: s.ServerID}]
	}
	return view
}

// ZoneTreeZone 是 zone-tree 的小区节点。
type ZoneTreeZone struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	ServerCount int    `json:"serverCount"`
	// ActiveServerCount 只统计 active 成员，供交付向导估算实际可下发台数；
	// ServerCount 仍包含归档成员，用于拓扑占用与删除保护语义。
	ActiveServerCount int `json:"activeServerCount"`
	DefaultEntryCount int `json:"defaultEntryCount"`
}

// ZoneTreeRegion 是 zone-tree 的大区节点。
type ZoneTreeRegion struct {
	ID          uint           `json:"id"`
	Name        string         `json:"name"`
	Code        string         `json:"code"`
	DisplayName string         `json:"displayName"`
	Description string         `json:"description"`
	Zones       []ZoneTreeZone `json:"zones"`
}

// ZoneTreeCluster 是 zone-tree 的 BC 集群节点。
type ZoneTreeCluster struct {
	ID          uint             `json:"id"`
	Name        string           `json:"name"`
	Code        string           `json:"code"`
	DisplayName string           `json:"displayName"`
	Description string           `json:"description"`
	ProxyCount  int              `json:"proxyCount"`
	Regions     []ZoneTreeRegion `json:"regions"`
}

// ZoneTreeResponse 是区服结构树只读聚合响应。
type ZoneTreeResponse struct {
	NamespaceID     uint              `json:"namespaceId"`
	Clusters        []ZoneTreeCluster `json:"clusters"`
	UnassignedCount int               `json:"unassignedCount"`
}

// ZoneTree 只读聚合 bc_cluster / region / zone / server 拼结构树：一次拉四表内存拼装，禁循环内查库（N+1）。
func (s *V2ControlPlaneService) ZoneTree(namespaceID uint) (*ZoneTreeResponse, error) {
	clusterQ := s.db.Model(&model.BCCluster{})
	if namespaceID != 0 {
		clusterQ = clusterQ.Where("namespace_id = ?", namespaceID)
	}
	var clusters []model.BCCluster
	if err := clusterQ.Order("id ASC").Find(&clusters).Error; err != nil {
		return nil, err
	}
	regions, err := loadRegionsForClusters(s.db, clusters)
	if err != nil {
		return nil, err
	}
	zones, err := loadZonesForRegions(s.db, regions)
	if err != nil {
		return nil, err
	}
	// 成员计数必须覆盖归档行：archive 保留归属供恢复，DeleteZone/DeleteCluster
	// 后端也按全部 lifecycle 拒绝非空节点。只有 unassignedCount 需要按 active 过滤，
	// 在 countServersForTree 内单独收口，不能在这里把归档成员从树计数中抹掉。
	serverQ := s.db.Model(&model.Server{})
	if namespaceID != 0 {
		serverQ = serverQ.Where("namespace_id = ?", namespaceID)
	}
	var servers []model.Server
	if err := serverQ.Find(&servers).Error; err != nil {
		return nil, err
	}
	return buildZoneTree(namespaceID, clusters, regions, zones, servers), nil
}

// loadRegionsForClusters 批量取给定 BC 集群下的全部大区。
func loadRegionsForClusters(db *gorm.DB, clusters []model.BCCluster) ([]model.Region, error) {
	if len(clusters) == 0 {
		return nil, nil
	}
	ids := make([]uint, 0, len(clusters))
	for i := range clusters {
		ids = append(ids, clusters[i].ID)
	}
	var regions []model.Region
	err := db.Where("bc_cluster_id IN ?", ids).Order("id ASC").Find(&regions).Error
	return regions, err
}

// loadZonesForRegions 批量取给定大区下的全部小区。
func loadZonesForRegions(db *gorm.DB, regions []model.Region) ([]model.Zone, error) {
	if len(regions) == 0 {
		return nil, nil
	}
	ids := make([]uint, 0, len(regions))
	for i := range regions {
		ids = append(ids, regions[i].ID)
	}
	var zones []model.Zone
	err := db.Where("region_id IN ?", ids).Order("id ASC").Find(&zones).Error
	return zones, err
}

// buildZoneTree 纯内存拼装结构树：先按 server 统计各维度计数，再逐层组装。
func buildZoneTree(namespaceID uint, clusters []model.BCCluster, regions []model.Region, zones []model.Zone, servers []model.Server) *ZoneTreeResponse {
	proxyByCluster, serverByZone, activeServerByZone, defaultEntryByZone, unassigned := countServersForTree(servers)
	zonesByRegion := map[uint][]ZoneTreeZone{}
	for i := range zones {
		zone := &zones[i]
		zonesByRegion[zone.RegionID] = append(zonesByRegion[zone.RegionID], ZoneTreeZone{
			ID: zone.ID, Name: zone.Code, Code: zone.Code, DisplayName: zone.Name, Description: zone.Description,
			ServerCount: serverByZone[zone.ID], ActiveServerCount: activeServerByZone[zone.ID], DefaultEntryCount: defaultEntryByZone[zone.ID],
		})
	}
	regionsByCluster := map[uint][]ZoneTreeRegion{}
	for i := range regions {
		region := &regions[i]
		regionsByCluster[region.BCClusterID] = append(regionsByCluster[region.BCClusterID], ZoneTreeRegion{
			ID: region.ID, Name: region.Code, Code: region.Code, DisplayName: region.Name, Description: region.Description,
			Zones: orEmptyZones(zonesByRegion[region.ID]),
		})
	}
	out := &ZoneTreeResponse{NamespaceID: namespaceID, Clusters: make([]ZoneTreeCluster, 0, len(clusters)), UnassignedCount: unassigned}
	for i := range clusters {
		cluster := &clusters[i]
		out.Clusters = append(out.Clusters, ZoneTreeCluster{
			ID: cluster.ID, Name: cluster.Code, Code: cluster.Code, DisplayName: cluster.Name, Description: cluster.Description,
			ProxyCount: proxyByCluster[cluster.ID], Regions: orEmptyRegions(regionsByCluster[cluster.ID]),
		})
	}
	return out
}

// countServersForTree 按 server 行统计集群 proxy 数、各 zone 服务器数 / 默认入口数与全局未分配数。
func countServersForTree(servers []model.Server) (proxyByCluster, serverByZone, activeServerByZone, defaultEntryByZone map[uint]int, unassigned int) {
	proxyByCluster = map[uint]int{}
	serverByZone = map[uint]int{}
	activeServerByZone = map[uint]int{}
	defaultEntryByZone = map[uint]int{}
	for i := range servers {
		server := &servers[i]
		if server.Kind == model.ServerKindProxy && server.BCClusterID != nil {
			proxyByCluster[*server.BCClusterID]++
		}
		if server.ZoneID != nil {
			serverByZone[*server.ZoneID]++
			if serverLifecycleValue(server) == model.ServerLifecycleActive {
				activeServerByZone[*server.ZoneID]++
			}
			if server.IsDefaultEntry {
				defaultEntryByZone[*server.ZoneID]++
			}
		}
		// 未分配篮只统计 active：归档/墓碑即使原本就未分配，也不可能再被分配，
		// 计入会让页面显示「N 个未分配」但抽屉里一台也没有。已分配成员计数不受此限，
		// 因为 archive 保留归属供恢复，删除节点后端也仍把这些行算作占用。
		if serverLifecycleValue(server) == model.ServerLifecycleActive && !isServerAssigned(server) {
			unassigned++
		}
	}
	return proxyByCluster, serverByZone, activeServerByZone, defaultEntryByZone, unassigned
}

// NamespaceStat 是 namespace 列表项及其统计摘要（已分配 server 数 / BC 集群数 / 生效信任数）。
type NamespaceStat struct {
	Namespace          model.Namespace
	ServerCount        int64
	BCClusterCount     int64
	ActiveTrustCount   int64
	IncomingTrustCount int64
	OutgoingTrustCount int64
	EnvID              *uint
	EnvName            *string
	Lifecycle          string
	EffectiveActive    bool
}

// ListNamespacesParams 描述 namespace 目录的服务端筛选与分页条件。
type ListNamespacesParams struct {
	Scope               *ObservationScope
	Keyword             string
	ID                  *uint
	LifecycleStatus     string
	EnvID               *uint
	Unassigned          bool
	OccupiedByOtherThan *uint
	Page                int
	PageSize            int
}

// NamespaceListPage 是 namespace 目录分页结果。
type NamespaceListPage struct {
	Items []NamespaceStat
	Total int64
}

// ListNamespacesWithStats 保留无参旧调用的全量语义；默认不返回墓碑，all 显式包含墓碑。
func (s *V2ControlPlaneService) ListNamespacesWithStats(lifecycleStatus ...string) ([]NamespaceStat, error) {
	lifecycle, err := normalizeNamespaceLifecycleFilter(lifecycleStatus)
	if err != nil {
		return nil, err
	}
	page, err := s.listNamespacesWithStats(ListNamespacesParams{LifecycleStatus: lifecycle}, false)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// ListNamespacesWithStatsPage 按筛选条件先查总数，再返回稳定分页和服务端聚合字段。
func (s *V2ControlPlaneService) ListNamespacesWithStatsPage(p ListNamespacesParams) (NamespaceListPage, error) {
	return s.listNamespacesWithStats(p, true)
}

func (s *V2ControlPlaneService) listNamespacesWithStats(p ListNamespacesParams, paged bool) (NamespaceListPage, error) {
	lifecycle, err := normalizeNamespaceLifecycleFilter([]string{p.LifecycleStatus})
	if err != nil {
		return NamespaceListPage{}, err
	}
	if p.EnvID != nil && p.Unassigned {
		return NamespaceListPage{}, apperr.ErrInvalidParam
	}
	if p.OccupiedByOtherThan != nil && (p.EnvID != nil || p.Unassigned) {
		return NamespaceListPage{}, apperr.ErrInvalidParam
	}
	if err := validateDirectoryQuery(p.Page, p.PageSize, p.ID, p.EnvID, p.OccupiedByOtherThan); err != nil {
		return NamespaceListPage{}, err
	}
	filter := repository.NamespaceListFilter{
		Keyword: p.Keyword, ID: p.ID, LifecycleStatus: lifecycle, EnvID: p.EnvID,
		Unassigned: p.Unassigned, OccupiedByOtherThan: p.OccupiedByOtherThan, Page: p.Page,
	}
	if paged {
		filter.PageSize = pageSize(p.PageSize)
	}
	if p.Scope != nil && !p.Scope.All {
		filter.Scoped, filter.NamespaceIDs = true, p.Scope.NamespaceIDs
	}
	namespaces, total, err := repository.NewNamespaceRepository(s.db).ListPage(filter)
	if err != nil {
		return NamespaceListPage{}, err
	}
	if len(namespaces) == 0 {
		return NamespaceListPage{Items: []NamespaceStat{}, Total: total}, nil
	}
	nsIDs := make([]uint, len(namespaces))
	for i := range namespaces {
		nsIDs[i] = namespaces[i].ID
	}
	serverCounts, err := s.assignedServerCountsByNamespace(nsIDs)
	if err != nil {
		return NamespaceListPage{}, err
	}
	clusterCounts, err := s.bcClusterCountsByNamespace(nsIDs)
	if err != nil {
		return NamespaceListPage{}, err
	}
	incoming, err := s.activeTrustCountsByNamespace(nsIDs, "to_namespace_id")
	if err != nil {
		return NamespaceListPage{}, err
	}
	outgoing, err := s.activeTrustCountsByNamespace(nsIDs, "from_namespace_id")
	if err != nil {
		return NamespaceListPage{}, err
	}
	type envOwner struct {
		NamespaceID uint
		EnvID       uint
		EnvName     string
	}
	var owners []envOwner
	if err := s.db.Table("env_namespace AS en").Select("en.namespace_id, en.env_id, e.name AS env_name").
		Joins("LEFT JOIN env AS e ON e.id = en.env_id").Where("en.namespace_id IN ?", nsIDs).Scan(&owners).Error; err != nil {
		return NamespaceListPage{}, err
	}
	envByNamespace := make(map[uint]envOwner, len(owners))
	for _, owner := range owners {
		envByNamespace[owner.NamespaceID] = owner
	}
	stats := make([]NamespaceStat, 0, len(namespaces))
	for i := range namespaces {
		ns := namespaces[i]
		stat := NamespaceStat{
			Namespace: ns, ServerCount: serverCounts[ns.ID], BCClusterCount: clusterCounts[ns.ID],
			IncomingTrustCount: incoming[ns.ID], OutgoingTrustCount: outgoing[ns.ID],
			ActiveTrustCount: incoming[ns.ID] + outgoing[ns.ID], Lifecycle: namespaceLifecycleValue(&ns), EffectiveActive: isNamespaceActive(&ns),
		}
		if env, ok := envByNamespace[ns.ID]; ok {
			stat.EnvID, stat.EnvName = &env.EnvID, &env.EnvName
		}
		stats = append(stats, stat)
	}
	return NamespaceListPage{Items: stats, Total: total}, nil
}

func normalizeNamespaceLifecycleFilter(values []string) (string, error) {
	if len(values) == 0 || values[0] == "" {
		return "", nil
	}
	if len(values) != 1 {
		return "", apperr.ErrInvalidParam
	}
	switch values[0] {
	case model.NamespaceLifecycleActive, model.NamespaceLifecycleArchived, model.NamespaceLifecycleTombstoned, "all":
		return values[0], nil
	default:
		return "", apperr.ErrInvalidParam
	}
}

// nsCountRow 承接按 namespace 分组的计数结果。
type nsCountRow struct {
	NamespaceID uint
	Count       int64
}

// assignedServerCountsByNamespace 按 namespace 统计已分配 server 数。
func (s *V2ControlPlaneService) assignedServerCountsByNamespace(ids []uint) (map[uint]int64, error) {
	var rows []nsCountRow
	if err := s.db.Model(&model.Server{}).
		Select("namespace_id, COUNT(*) AS count").
		Where("namespace_id IN ? AND (zone_id IS NOT NULL OR bc_cluster_id IS NOT NULL)", ids).
		Group("namespace_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	return countRowsToMap(rows), nil
}

// bcClusterCountsByNamespace 按 namespace 统计 BC 集群数。
func (s *V2ControlPlaneService) bcClusterCountsByNamespace(ids []uint) (map[uint]int64, error) {
	var rows []nsCountRow
	if err := s.db.Model(&model.BCCluster{}).
		Select("namespace_id, COUNT(*) AS count").Where("namespace_id IN ?", ids).
		Group("namespace_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	return countRowsToMap(rows), nil
}

// activeTrustCountsByNamespace 仅按本页主键及服务端指定方向在数据库中聚合，已撤销记录不计入。
func (s *V2ControlPlaneService) activeTrustCountsByNamespace(ids []uint, column string) (map[uint]int64, error) {
	var rows []nsCountRow
	if err := s.db.Model(&model.NamespaceTrust{}).
		Select(column+" AS namespace_id, COUNT(*) AS count").
		Where("status = ?", model.NamespaceTrustStatusActive).Where(column+" IN ?", ids).
		Group(column).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return countRowsToMap(rows), nil
}

// NamespaceTrustView 是信任行富化视图（camelCase + 双方 namespace 名，对齐前端契约 NamespaceTrustItem）。
// 名称取 namespace.code（与 /namespaces 列表的 name 口径一致）；空的 revokedBy / revokeReason 记 null。
type NamespaceTrustView struct {
	ID                uint       `json:"id"`
	FromNamespaceID   uint       `json:"fromNamespaceId"`
	ToNamespaceID     uint       `json:"toNamespaceId"`
	FromNamespaceName string     `json:"fromNamespaceName"`
	ToNamespaceName   string     `json:"toNamespaceName"`
	Capability        string     `json:"capability"`
	Status            string     `json:"status"`
	Note              string     `json:"note"`
	GrantedBy         string     `json:"grantedBy"`
	GrantedAt         time.Time  `json:"grantedAt"`
	RevokedBy         *string    `json:"revokedBy"`
	RevokedAt         *time.Time `json:"revokedAt"`
	RevokeReason      *string    `json:"revokeReason"`
}

// NamespaceTrustListParams 描述 namespace-trusts 的服务端筛选与分页条件。
type NamespaceTrustListParams struct {
	Scope           *ObservationScope
	NamespaceID     *uint
	FromNamespaceID *uint
	ToNamespaceID   *uint
	Status          string
	Capability      string
	Page            int
	PageSize        int
}

// NamespaceTrustListPage 是 namespace-trusts 分页结果。
type NamespaceTrustListPage struct {
	Items []NamespaceTrustView
	Total int64
}

// enrichTrusts 把信任行批量富化为视图：一次性批量取双方 namespace code，禁循环内查库（N+1）。
func enrichTrusts(db *gorm.DB, trusts []model.NamespaceTrust) ([]NamespaceTrustView, error) {
	views := make([]NamespaceTrustView, 0, len(trusts))
	if len(trusts) == 0 {
		return views, nil
	}
	nsSet := map[uint]struct{}{}
	for i := range trusts {
		nsSet[trusts[i].FromNamespaceID] = struct{}{}
		nsSet[trusts[i].ToNamespaceID] = struct{}{}
	}
	var namespaces []model.Namespace
	if err := db.Select("id", "code").Where("id IN ?", uintKeys(nsSet)).Find(&namespaces).Error; err != nil {
		return nil, err
	}
	codeByID := make(map[uint]string, len(namespaces))
	for i := range namespaces {
		codeByID[namespaces[i].ID] = namespaces[i].Code
	}
	for i := range trusts {
		views = append(views, buildTrustView(&trusts[i], codeByID))
	}
	return views, nil
}

// enrichTrust 富化单条信任行（授予响应用）。
func enrichTrust(db *gorm.DB, trust *model.NamespaceTrust) (*NamespaceTrustView, error) {
	views, err := enrichTrusts(db, []model.NamespaceTrust{*trust})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// buildTrustView 组装单条信任视图（名称来自已批量取的映射；空的 revokedBy / revokeReason 记 null）。
func buildTrustView(t *model.NamespaceTrust, codeByID map[uint]string) NamespaceTrustView {
	view := NamespaceTrustView{
		ID: t.ID, FromNamespaceID: t.FromNamespaceID, ToNamespaceID: t.ToNamespaceID,
		FromNamespaceName: codeByID[t.FromNamespaceID], ToNamespaceName: codeByID[t.ToNamespaceID],
		Capability: t.Capability, Status: t.Status, Note: t.Note,
		GrantedBy: t.GrantedBy, GrantedAt: t.GrantedAt, RevokedAt: t.RevokedAt,
	}
	if t.RevokedBy != "" {
		rb := t.RevokedBy
		view.RevokedBy = &rb
	}
	if t.RevokeReason != "" {
		rr := t.RevokeReason
		view.RevokeReason = &rr
	}
	return view
}

// RezonePrefillView 是换区工单重确认的预填目标（源自 server 的 pending 归属列）。
type RezonePrefillView struct {
	TargetKind string `json:"targetKind"`
	TargetID   uint   `json:"targetId"`
	TargetName string `json:"targetName"`
}

// AgentIdentityReadView 是管理面身份查询的绑定事实视图；指纹只由服务层权威快照生成。
type AgentIdentityReadView struct {
	Identity           model.AgentIdentity
	BindingFingerprint *string
	MigrationState     string
	Address            string
	Endpoints          []AgentEndpointView
	// TokenFingerprint 是接入该身份的 namespace token 的不可逆短标识（FR-279）：
	// 由 access_token_hash 派生，不含明文、不能用于认证；旧 namespace 无 token 时为 nil。
	TokenFingerprint *string
}

// enrichAgentIdentityReadViews 批量补齐身份的 namespace code、迁移状态、绑定指纹与 token 标识，
// 禁循环内查库。
func enrichAgentIdentityReadViews(db *gorm.DB, identities []model.AgentIdentity) ([]AgentIdentityReadView, error) {
	views := make([]AgentIdentityReadView, 0, len(identities))
	if len(identities) == 0 {
		return views, nil
	}
	namespaceIDs := map[uint]struct{}{}
	for i := range identities {
		namespaceIDs[identities[i].NamespaceID] = struct{}{}
	}
	// 一次取齐 code 与 token 摘要：code 供绑定指纹，摘要供 token 标识（不额外查库、不查明文）。
	var namespaces []model.Namespace
	if err := db.Select("id", "code", "access_token_hash").Where("id IN ?", uintKeys(namespaceIDs)).Find(&namespaces).Error; err != nil {
		return nil, err
	}
	codeByID := make(map[uint]string, len(namespaces))
	tokenHashByID := make(map[uint]string, len(namespaces))
	for i := range namespaces {
		codeByID[namespaces[i].ID] = namespaces[i].Code
		tokenHashByID[namespaces[i].ID] = namespaces[i].AccessTokenHash
	}
	if len(codeByID) != len(namespaceIDs) {
		return nil, apperr.ErrIllegalState
	}
	for i := range identities {
		ident := &identities[i]
		_, fingerprint := agentBindingSnapshot(ident, codeByID[ident.NamespaceID])
		views = append(views, AgentIdentityReadView{
			Identity: *ident, BindingFingerprint: fingerprint, MigrationState: agentMigrationState(ident),
			TokenFingerprint: agentTokenFingerprint(tokenHashByID[ident.NamespaceID]),
		})
	}
	return views, nil
}

// GetAgentIdentity 只读取单条身份详情，附换区预填目标（若该 server 正处于换区中）。
func (s *V2ControlPlaneService) GetAgentIdentity(identityID string) (*model.AgentIdentity, *RezonePrefillView, error) {
	if !validUUID(identityID) {
		return nil, nil, apperr.ErrInvalidParam
	}
	ident, err := findIdentityByID(s.db, identityID)
	if err != nil {
		return nil, nil, err
	}
	if ident == nil {
		return nil, nil, apperr.ErrInstanceNotFound
	}
	prefill, err := s.rezonePrefillFor(ident)
	if err != nil {
		return nil, nil, err
	}
	return ident, prefill, nil
}

// GetAgentIdentityReadView 返回单条身份详情及服务端生成的绑定事实。
func (s *V2ControlPlaneService) GetAgentIdentityReadView(identityID string) (*AgentIdentityReadView, *RezonePrefillView, error) {
	ident, prefill, err := s.GetAgentIdentity(identityID)
	if err != nil {
		return nil, nil, err
	}
	views, err := enrichAgentIdentityReadViews(s.db, []model.AgentIdentity{*ident})
	if err != nil {
		return nil, nil, err
	}
	endpoints, err := agentEndpointViews(s.db, ident.ID)
	if err != nil {
		return nil, nil, err
	}
	views[0].Address = ident.LastAddr
	views[0].Endpoints = endpoints
	return &views[0], prefill, nil
}

// rezonePrefillFor 若身份对应 server 处于换区中（pending 归属非空），返回其预填目标名称，否则返回 nil。
func (s *V2ControlPlaneService) rezonePrefillFor(ident *model.AgentIdentity) (*RezonePrefillView, error) {
	if !ident.ServerID.Assigned() {
		return nil, nil
	}
	server, err := findServerRow(s.db, ident.NamespaceID, string(ident.ServerID))
	if err != nil || server == nil {
		return nil, err
	}
	if server.PendingZoneID != nil {
		var zone model.Zone
		if err := s.db.First(&zone, *server.PendingZoneID).Error; err != nil {
			return nil, err
		}
		return &RezonePrefillView{TargetKind: model.AssignmentTargetZone, TargetID: zone.ID, TargetName: zone.Code}, nil
	}
	if server.PendingBCClusterID != nil {
		var cluster model.BCCluster
		if err := s.db.First(&cluster, *server.PendingBCClusterID).Error; err != nil {
			return nil, err
		}
		return &RezonePrefillView{TargetKind: model.AssignmentTargetBCCluster, TargetID: cluster.ID, TargetName: cluster.Code}, nil
	}
	return nil, nil
}

// findServerRow 按 (namespace, serverId) 取 server 行；不存在返回 (nil, nil)。
func findServerRow(db *gorm.DB, namespaceID uint, serverID string) (*model.Server, error) {
	var server model.Server
	err := db.Where("namespace_id = ? AND server_id = ?", namespaceID, serverID).First(&server).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &server, nil
}

// ---- 小工具：集合与切片（避免散落重复代码）----

func addUintPtr(set map[uint]struct{}, v *uint) {
	if v != nil {
		set[*v] = struct{}{}
	}
}

func uintKeys(set map[uint]struct{}) []uint {
	keys := make([]uint, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	return keys
}

func stringKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	return keys
}

func countRowsToMap(rows []nsCountRow) map[uint]int64 {
	m := make(map[uint]int64, len(rows))
	for i := range rows {
		m[rows[i].NamespaceID] = rows[i].Count
	}
	return m
}

func orEmptyZones(zones []ZoneTreeZone) []ZoneTreeZone {
	if zones == nil {
		return []ZoneTreeZone{}
	}
	return zones
}

func orEmptyRegions(regions []ZoneTreeRegion) []ZoneTreeRegion {
	if regions == nil {
		return []ZoneTreeRegion{}
	}
	return regions
}
