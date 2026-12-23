package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
)

const (
	// LobbyPlacementKind 是入口大厅归属在迁移契约中的目标类型。
	LobbyPlacementKind = "lobby_cluster"

	// SharedPoolPlacementKind 是共享游戏池归属在迁移契约中的目标类型（FR-281）。
	SharedPoolPlacementKind = "shared_pool"

	actionLobbyMemberAssign   = "lobby_cluster.member.assign"
	actionLobbyMemberMoveIn   = "lobby_cluster.member.move_in"
	actionLobbyMemberMoveOut  = "lobby_cluster.member.move_out"
	actionLobbyMemberUnassign = "lobby_cluster.member.unassign"

	actionSharedPoolMemberAssign   = "shared_pool.member.assign"
	actionSharedPoolMemberMoveIn   = "shared_pool.member.move_in"
	actionSharedPoolMemberMoveOut  = "shared_pool.member.move_out"
	actionSharedPoolMemberUnassign = "shared_pool.member.unassign"
)

var (
	errLobbyClusterNotFound          = apperr.New(404, "LOBBY_CLUSTER_NOT_FOUND", "大厅集群不存在")
	errLobbyClusterNamespaceConflict = apperr.New(409, "LOBBY_CLUSTER_NAMESPACE_CONFLICT", "服务器与大厅集群不属于同一 namespace")
	errLobbyMemberRoleInvalid        = apperr.New(409, "LOBBY_MEMBER_ROLE_INVALID", "仅已确认的 backend 服务器可以加入大厅集群")
	errServerPlacementConflict       = apperr.New(409, "SERVER_PLACEMENT_CONFLICT", "当前服务器归属不支持此迁移，请使用对应的区服操作")

	errSharedPoolNotFound          = apperr.New(404, "SHARED_POOL_NOT_FOUND", "共享游戏池不存在")
	errSharedPoolNamespaceConflict = apperr.New(409, "SHARED_POOL_NAMESPACE_CONFLICT", "服务器与共享游戏池不属于同一 namespace")
	errSharedPoolMemberRoleInvalid = apperr.New(409, "SHARED_POOL_MEMBER_ROLE_INVALID", "仅已确认的 backend 服务器可以加入共享游戏池")
)

// SetRuntimeRegistry 注入注册/玩家运行态；未注入时迁移按离线处理，便于独立服务测试。
func (s *V2ControlPlaneService) SetRuntimeRegistry(registry *runtime.Registry) {
	s.runtime = registry
}

// SetHealthViews 注入健康视图单一真源；未注入或无快照时大厅成员保守地不可调度。
func (s *V2ControlPlaneService) SetHealthViews(views *healthview.Store) {
	s.healthViews = views
}

// SetChangeNotifier 注入提交后拓扑唤醒器；未注入时只完成权威写入。
func (s *V2ControlPlaneService) SetChangeNotifier(notifier *ChangeNotifier) {
	s.notifier = notifier
}

// ServerPlacementTransferParams 是大厅成员与小区之间的单服原子迁移请求。
type ServerPlacementTransferParams struct {
	NamespaceID uint
	ServerID    string
	TargetKind  string
	TargetID    uint
	Reason      string
	Operator    string
	ClientIP    string
}

// ServerPlacementTransferView 是迁移完成后的最小归属响应。
type ServerPlacementTransferView struct {
	ServerID       string `json:"serverId"`
	NamespaceID    uint   `json:"namespaceId"`
	PlacementKind  string `json:"placementKind"`
	LobbyClusterID *uint  `json:"lobbyClusterId"`
	ZoneID         *uint  `json:"zoneId"`
	IsDefaultEntry bool   `json:"isDefaultEntry"`
	Draining       bool   `json:"draining"`
}

// TransferServerPlacement 在大厅、业务小区和未分配之间原子迁移单台 backend。
// Zone 到 Zone 仍由换区工单处理，绝不在这里驱动身份重新确认。
func (s *V2ControlPlaneService) TransferServerPlacement(_ ServerPlacementTransferParams) (*ServerPlacementTransferView, error) {
	return nil, apperr.ErrForbidden
}

func (s *V2ControlPlaneService) applyTransferServerPlacement(p ServerPlacementTransferParams) (*ServerPlacementTransferView, error) {
	if strings.TrimSpace(p.ServerID) == "" || strings.TrimSpace(p.Reason) == "" || len(p.Reason) > 255 {
		return nil, apperr.ErrInvalidParam
	}
	if !validPlacementTarget(p.TargetKind, p.TargetID) {
		return nil, apperr.ErrInvalidParam
	}
	var result *ServerPlacementTransferView
	var changedNamespace string
	err := s.db.Transaction(func(tx *gorm.DB) error {
		server, err := findManagementServer(tx.Clauses(clause.Locking{Strength: "UPDATE"}), p.NamespaceID, p.ServerID)
		if err != nil {
			return err
		}
		namespace, err := loadPlacementNamespace(tx, server.NamespaceID)
		if err != nil {
			return err
		}
		current, err := placementKindOf(server)
		if err != nil {
			return err
		}
		target, err := resolvePlacementTarget(tx, p, server.NamespaceID)
		if err != nil {
			return err
		}
		if placementIsSame(current, target) {
			result = placementTransferViewOf(server)
			return nil
		}
		if !placementTransitionAllowed(current, target) {
			return errServerPlacementConflict
		}
		if target.kind == LobbyPlacementKind && !isConfirmedBackend(tx, server) {
			return errLobbyMemberRoleInvalid
		}
		if target.kind == SharedPoolPlacementKind && !isConfirmedBackend(tx, server) {
			return errSharedPoolMemberRoleInvalid
		}
		if s.isPlacementOnlineNonempty(namespace.Code, server.ServerID) {
			return apperr.ErrZoneServerOnlineNonempty
		}

		applyPlacementTarget(server, target)
		if err := tx.Save(server).Error; err != nil {
			return err
		}
		if err := createAudit(tx, model.AuditLog{
			NamespaceCode: namespace.Code,
			Operator:      operatorOrSystem(p.Operator),
			Action:        placementAuditAction(current, target),
			TargetType:    model.TargetTypeServer,
			TargetRef:     server.ServerID,
			Detail:        lobbyPlacementAuditDetail(server.ServerID, current, target, strings.TrimSpace(p.Reason)),
			Result:        model.ResultOK,
			ClientIP:      p.ClientIP,
		}); err != nil {
			return err
		}
		changedNamespace = namespace.Code
		result = placementTransferViewOf(server)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if changedNamespace != "" && s.notifier != nil {
		s.scheduleAfterCommit(func() { s.notifier.NotifyTopologyChange(changedNamespace) })
	}
	return result, nil
}

type placementRef struct {
	kind string
	id   uint
}

func validPlacementTarget(kind string, id uint) bool {
	if kind == "" {
		return id == 0
	}
	return id != 0 && (kind == LobbyPlacementKind || kind == SharedPoolPlacementKind || kind == model.AssignmentTargetZone)
}

func loadPlacementNamespace(tx *gorm.DB, namespaceID uint) (*model.Namespace, error) {
	var namespace model.Namespace
	if err := tx.First(&namespace, namespaceID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.ErrInstanceNotFound
		}
		return nil, err
	}
	return &namespace, nil
}

func placementKindOf(server *model.Server) (placementRef, error) {
	count := 0
	if server.ZoneID != nil {
		count++
	}
	if server.BCClusterID != nil {
		count++
	}
	if server.LobbyClusterID != nil {
		count++
	}
	if server.SharedPoolID != nil {
		count++
	}
	if count > 1 || server.BCClusterID != nil {
		return placementRef{}, errServerPlacementConflict
	}
	if server.LobbyClusterID != nil {
		return placementRef{kind: LobbyPlacementKind, id: *server.LobbyClusterID}, nil
	}
	if server.SharedPoolID != nil {
		return placementRef{kind: SharedPoolPlacementKind, id: *server.SharedPoolID}, nil
	}
	if server.ZoneID != nil {
		return placementRef{kind: model.AssignmentTargetZone, id: *server.ZoneID}, nil
	}
	return placementRef{}, nil
}

func resolvePlacementTarget(tx *gorm.DB, p ServerPlacementTransferParams, namespaceID uint) (placementRef, error) {
	switch p.TargetKind {
	case "":
		return placementRef{}, nil
	case LobbyPlacementKind:
		var lobby model.LobbyCluster
		if err := tx.First(&lobby, p.TargetID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return placementRef{}, errLobbyClusterNotFound
			}
			return placementRef{}, err
		}
		if lobby.NamespaceID != namespaceID {
			return placementRef{}, errLobbyClusterNamespaceConflict
		}
		return placementRef{kind: LobbyPlacementKind, id: lobby.ID}, nil
	case SharedPoolPlacementKind:
		var pool model.SharedPool
		if err := tx.First(&pool, p.TargetID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return placementRef{}, errSharedPoolNotFound
			}
			return placementRef{}, err
		}
		if pool.NamespaceID != namespaceID {
			return placementRef{}, errSharedPoolNamespaceConflict
		}
		return placementRef{kind: SharedPoolPlacementKind, id: pool.ID}, nil
	case model.AssignmentTargetZone:
		zoneNamespaceID, err := namespaceIDForZone(tx, p.TargetID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return placementRef{}, apperr.ErrInstanceNotFound
			}
			return placementRef{}, err
		}
		if zoneNamespaceID != namespaceID {
			return placementRef{}, errLobbyClusterNamespaceConflict
		}
		return placementRef{kind: model.AssignmentTargetZone, id: p.TargetID}, nil
	default:
		return placementRef{}, apperr.ErrInvalidParam
	}
}

func placementIsSame(current, target placementRef) bool {
	return current.kind == target.kind && current.id == target.id
}

func placementTransitionAllowed(current, target placementRef) bool {
	switch current.kind {
	case "":
		return target.kind == LobbyPlacementKind || target.kind == SharedPoolPlacementKind
	case model.AssignmentTargetZone:
		return target.kind == LobbyPlacementKind || target.kind == SharedPoolPlacementKind
	case LobbyPlacementKind:
		return target.kind == "" || target.kind == model.AssignmentTargetZone || target.kind == SharedPoolPlacementKind
	case SharedPoolPlacementKind:
		return target.kind == "" || target.kind == model.AssignmentTargetZone || target.kind == LobbyPlacementKind
	default:
		return false
	}
}

func isConfirmedBackend(tx *gorm.DB, server *model.Server) bool {
	if server.Kind != model.ServerKindBackend {
		return false
	}
	var count int64
	err := tx.Model(&model.AgentIdentity{}).
		Where("namespace_id = ? AND server_id = ? AND kind = ? AND status IN ?", server.NamespaceID, server.ServerID,
			model.ServerKindBackend, []string{model.AgentIdentityStatusActive, model.AgentIdentityStatusDisabled}).
		Count(&count).Error
	return err == nil && count > 0
}

func (s *V2ControlPlaneService) isPlacementOnlineNonempty(namespace, serverID string) bool {
	if s.runtime == nil {
		return false
	}
	instance := s.runtime.Get(namespace, serverID)
	return instance != nil && instance.Status == runtime.StatusOnline && instance.PlayerCount > 0
}

func applyPlacementTarget(server *model.Server, target placementRef) {
	server.ZoneID = nil
	server.BCClusterID = nil
	server.LobbyClusterID = nil
	server.SharedPoolID = nil
	server.PendingZoneID = nil
	server.PendingBCClusterID = nil
	server.IsDefaultEntry = false
	switch target.kind {
	case LobbyPlacementKind:
		id := target.id
		server.LobbyClusterID = &id
	case SharedPoolPlacementKind:
		id := target.id
		server.SharedPoolID = &id
	case model.AssignmentTargetZone:
		id := target.id
		server.ZoneID = &id
	}
}

// placementAuditAction 按「迁往哪个池」分派审计 action（FR-281：两个池各自成组）。
// 迁出到 zone / 空归属时，动作归属于**迁出的那个池**——它记录的是「谁被移出了哪个池」。
func placementAuditAction(current, target placementRef) string {
	poolKind := target.kind
	if poolKind != LobbyPlacementKind && poolKind != SharedPoolPlacementKind {
		poolKind = current.kind
	}
	shared := poolKind == SharedPoolPlacementKind
	switch {
	case current.kind == "" && (target.kind == LobbyPlacementKind || target.kind == SharedPoolPlacementKind):
		if shared {
			return actionSharedPoolMemberAssign
		}
		return actionLobbyMemberAssign
	case current.kind == model.AssignmentTargetZone && (target.kind == LobbyPlacementKind || target.kind == SharedPoolPlacementKind):
		if shared {
			return actionSharedPoolMemberMoveIn
		}
		return actionLobbyMemberMoveIn
	case (current.kind == LobbyPlacementKind || current.kind == SharedPoolPlacementKind) && target.kind == model.AssignmentTargetZone:
		if shared {
			return actionSharedPoolMemberMoveOut
		}
		return actionLobbyMemberMoveOut
	default:
		if shared {
			return actionSharedPoolMemberUnassign
		}
		return actionLobbyMemberUnassign
	}
}

func lobbyPlacementAuditDetail(serverID string, current, target placementRef, reason string) string {
	payload, err := json.Marshal(map[string]any{
		"serverId": serverID,
		"from":     placementAuditRef(current),
		"to":       placementAuditRef(target),
		"reason":   reason,
	})
	if err != nil {
		return "{}"
	}
	return string(payload)
}

func placementAuditRef(ref placementRef) any {
	if ref.kind == "" {
		return nil
	}
	return map[string]any{"kind": ref.kind, "id": ref.id}
}

func placementTransferViewOf(server *model.Server) *ServerPlacementTransferView {
	placement, _ := placementKindOf(server)
	return &ServerPlacementTransferView{
		ServerID: server.ServerID, NamespaceID: server.NamespaceID, PlacementKind: placement.kind,
		LobbyClusterID: server.LobbyClusterID, ZoneID: server.ZoneID,
		IsDefaultEntry: server.IsDefaultEntry, Draining: server.Draining,
	}
}

// LobbyMemberAssignmentTicket 是 lobby_cluster 目标下逐台 server 的审批票据。
// 额外带 serverId，让批量提交的调用方能把票据与具体 server 对上。
type LobbyMemberAssignmentTicket struct {
	ApprovalTicketView
	ServerID string `json:"serverId"`
}

// RequestLobbyMemberAssignments 承接 POST /admin/v2/server-assignments 的 target.kind=lobby_cluster。
//
// 语义取舍：大厅归属迁移在设计上就是「单服原子迁移 + 单服审批」——排空门、已确认 backend 角色校验、
// lobby_cluster.member.* 专项审计都按单台判定（见 lobby-cluster-authority §3.4.2）。
// 因此这里既不复制一套归属迁移逻辑，也不伪造批量语义：把请求里的数字 serverIds 逐台解析成
// 业务 serverId，转发给既有的单服入口 RequestTransferServerPlacement（同一 service 方法），
// 一台一张票据、按请求顺序返回。
func (s *V2ControlPlaneService) RequestLobbyMemberAssignments(p AssignServersParams, principal auth.Principal, idempotencyKey string) ([]LobbyMemberAssignmentTicket, error) {
	return s.requestPoolMemberAssignments(p, principal, idempotencyKey, LobbyPlacementKind)
}

// RequestSharedPoolMemberAssignments 承接 POST /admin/v2/server-assignments 的 target.kind=shared_pool（FR-281）。
// 与大厅成员分配同一条实现：单服原子迁移 + 单服审批，逐台一张票据。
func (s *V2ControlPlaneService) RequestSharedPoolMemberAssignments(p AssignServersParams, principal auth.Principal, idempotencyKey string) ([]LobbyMemberAssignmentTicket, error) {
	return s.requestPoolMemberAssignments(p, principal, idempotencyKey, SharedPoolPlacementKind)
}

// requestPoolMemberAssignments 是「把一批 server 迁入某个池」的共同实现（FR-281 起两个池共用）。
func (s *V2ControlPlaneService) requestPoolMemberAssignments(
	p AssignServersParams,
	principal auth.Principal,
	idempotencyKey string,
	targetKind string,
) ([]LobbyMemberAssignmentTicket, error) {
	shared := targetKind == SharedPoolPlacementKind
	poolLabel := "大厅"
	poolListHint := "GET /admin/v2/lobby-clusters"
	if shared {
		poolLabel = "共享游戏池"
		poolListHint = "GET /admin/v2/shared-pools"
	}
	if len(p.ServerIDs) == 0 {
		return nil, lobbyAssignmentInvalidParam("serverIds 不能为空：请传待迁入" + poolLabel + "的 server 数字 id（GET /admin/v2/servers 返回的 id）")
	}
	if p.TargetID == 0 {
		return nil, lobbyAssignmentInvalidParam("target.id 不能为 0：kind=" + targetKind + " 时请传" + poolLabel + " id（见 " + poolListHint + "）")
	}
	if p.IsDefaultEntry {
		return nil, lobbyAssignmentInvalidParam(poolLabel + "成员不能是默认入口：kind=" + targetKind + " 时请勿传 isDefaultEntry=true（默认入口仅适用于 zone 归属）")
	}
	servers, err := loadServersByIDs(s.db, p.ServerIDs)
	if err != nil {
		if errors.Is(err, apperr.ErrInstanceNotFound) {
			return nil, lobbyAssignmentInvalidParam("serverIds 中存在不存在的 server 数字 id（或存在重复 id）：请先用 GET /admin/v2/servers 核对后重试")
		}
		return nil, err
	}
	// 先核对整批归属，避免第一台已建审批后才发现后续目标跨空间。
	namespaceID, err := serverApprovalNamespaceID(servers)
	if err != nil {
		return nil, err
	}
	if _, err := resolvePlacementTarget(s.db, ServerPlacementTransferParams{TargetKind: targetKind, TargetID: p.TargetID}, namespaceID); err != nil {
		return nil, err
	}
	serverIDByRowID := make(map[uint]string, len(servers))
	for i := range servers {
		if !isServerActive(&servers[i]) {
			return nil, apperr.ErrServerArchived
		}
		serverIDByRowID[servers[i].ID] = servers[i].ServerID
	}
	tickets := make([]LobbyMemberAssignmentTicket, 0, len(p.ServerIDs))
	for _, rowID := range p.ServerIDs {
		serverID, ok := serverIDByRowID[rowID]
		if !ok {
			return nil, lobbyAssignmentInvalidParam("serverIds 中存在无效 server id：请先用 GET /admin/v2/servers 核对后重试")
		}
		ticket, err := s.RequestTransferServerPlacement(ServerPlacementTransferParams{
			NamespaceID: namespaceID, ServerID: serverID, TargetKind: targetKind, TargetID: p.TargetID,
			Reason: p.Reason, Operator: p.Operator, ClientIP: p.ClientIP,
		}, principal, perServerIdempotencyKey(idempotencyKey, serverID))
		if err != nil {
			return nil, err
		}
		tickets = append(tickets, LobbyMemberAssignmentTicket{ApprovalTicketView: ticket, ServerID: serverID})
	}
	return tickets, nil
}

// perServerIdempotencyKey 把批量请求的 Idempotency-Key 派生为「每台一份」：
// 同一批量请求重试时派生键稳定（幂等），不同 server 之间不会互撞同一键。
// 调用方未给键时返回空串，由 service 依 (operation, serverId, 载荷) 自行派生。
func perServerIdempotencyKey(batchKey, serverID string) string {
	if strings.TrimSpace(batchKey) == "" {
		return ""
	}
	return batchKey + ":" + serverID
}

// lobbyAssignmentInvalidParam 构造同码 INVALID_PARAM 但带可读指引的参数错误，
// 保持 code / 状态码与既有契约一致，只替换面向调用方的说明。
func lobbyAssignmentInvalidParam(message string) error {
	return apperr.New(apperr.ErrInvalidParam.Status, apperr.ErrInvalidParam.Code, message)
}

// ListLobbyClustersParams 是大厅集群摘要的服务端筛选 / 分页参数。
type ListLobbyClustersParams struct {
	Scope       *ObservationScope
	NamespaceID uint
	Ready       *bool
	Page        int
	PageSize    int
}

// LobbyClusterSummaryView 是大厅集群列表项。
type LobbyClusterSummaryView struct {
	ID               uint      `json:"id"`
	NamespaceID      uint      `json:"namespaceId"`
	NamespaceName    string    `json:"namespaceName"`
	MemberCount      int       `json:"memberCount"`
	SchedulableCount int       `json:"schedulableCount"`
	Ready            bool      `json:"ready"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// LobbyClusterListView 是大厅摘要分页响应。
type LobbyClusterListView struct {
	Items []LobbyClusterSummaryView `json:"items"`
	Total int                       `json:"total"`
}

// ListLobbyClusters 返回 namespace 大厅摘要。健康快照缺失不伪造可调度候选。
func (s *V2ControlPlaneService) ListLobbyClusters(p ListLobbyClustersParams) (*LobbyClusterListView, error) {
	var lobbies []model.LobbyCluster
	query := s.db.Order("id ASC")
	if p.Scope != nil && !p.Scope.All {
		if p.Scope.Empty() {
			return &LobbyClusterListView{Items: []LobbyClusterSummaryView{}}, nil
		}
		query = query.Where("namespace_id IN ?", p.Scope.NamespaceIDs)
	}
	if p.NamespaceID != 0 {
		query = query.Where("namespace_id = ?", p.NamespaceID)
	}
	if err := query.Find(&lobbies).Error; err != nil {
		return nil, err
	}
	summaries, err := s.lobbySummaries(lobbies)
	if err != nil {
		return nil, err
	}
	filtered := make([]LobbyClusterSummaryView, 0, len(summaries))
	for i := range summaries {
		if p.Ready != nil && summaries[i].Ready != *p.Ready {
			continue
		}
		filtered = append(filtered, summaries[i])
	}
	total := len(filtered)
	start := pageOffset(p.Page, p.PageSize)
	if start >= total {
		return &LobbyClusterListView{Items: []LobbyClusterSummaryView{}, Total: total}, nil
	}
	end := start + pageSize(p.PageSize)
	if end > total {
		end = total
	}
	return &LobbyClusterListView{Items: filtered[start:end], Total: total}, nil
}

func (s *V2ControlPlaneService) lobbySummaries(lobbies []model.LobbyCluster) ([]LobbyClusterSummaryView, error) {
	if len(lobbies) == 0 {
		return []LobbyClusterSummaryView{}, nil
	}
	pools := make([]poolRef, 0, len(lobbies))
	for i := range lobbies {
		pools = append(pools, poolRef{ID: lobbies[i].ID, NamespaceID: lobbies[i].NamespaceID, UpdatedAt: lobbies[i].UpdatedAt})
	}
	return s.poolSummaries(pools, "lobby_cluster_id")
}

// poolRef 是「池」的最小身份，让两个池共用摘要聚合（FR-281）。
type poolRef struct {
	ID          uint
	NamespaceID uint
	UpdatedAt   time.Time
}

// poolSummaries 按归属列名聚合成员数与可调度数。column 只接受内部常量（"lobby_cluster_id" / "shared_pool_id"），
// 不接受外部输入，故无注入面。
func (s *V2ControlPlaneService) poolSummaries(pools []poolRef, column string) ([]LobbyClusterSummaryView, error) {
	if len(pools) == 0 {
		return []LobbyClusterSummaryView{}, nil
	}
	ids := make([]uint, 0, len(pools))
	namespaceIDs := make([]uint, 0, len(pools))
	for i := range pools {
		ids = append(ids, pools[i].ID)
		namespaceIDs = append(namespaceIDs, pools[i].NamespaceID)
	}
	var namespaces []model.Namespace
	if err := s.db.Where("id IN ?", namespaceIDs).Find(&namespaces).Error; err != nil {
		return nil, err
	}
	namespaceNames := make(map[uint]string, len(namespaces))
	for i := range namespaces {
		namespaceNames[namespaces[i].ID] = namespaces[i].Code
	}
	var members []model.Server
	if err := s.db.Where(column+" IN ? AND lifecycle = ?", ids, model.ServerLifecycleActive).Find(&members).Error; err != nil {
		return nil, err
	}
	memberCount := map[uint]int{}
	schedulableCount := map[uint]int{}
	for i := range members {
		poolID := members[i].LobbyClusterID
		if column == "shared_pool_id" {
			poolID = members[i].SharedPoolID
		}
		if poolID == nil {
			continue
		}
		memberCount[*poolID]++
		if s.memberHealth(members[i]).Schedulable {
			schedulableCount[*poolID]++
		}
	}
	out := make([]LobbyClusterSummaryView, 0, len(pools))
	for i := range pools {
		count := schedulableCount[pools[i].ID]
		out = append(out, LobbyClusterSummaryView{
			ID: pools[i].ID, NamespaceID: pools[i].NamespaceID, NamespaceName: namespaceNames[pools[i].NamespaceID],
			MemberCount: memberCount[pools[i].ID], SchedulableCount: count, Ready: count > 0, UpdatedAt: pools[i].UpdatedAt,
		})
	}
	return out, nil
}

// LobbyClusterDetailParams 是大厅成员的服务端分页 / 筛选参数。
type LobbyClusterDetailParams struct {
	Scope          *ObservationScope
	MemberPage     int
	MemberPageSize int
	Keyword        string
	Status         string
}

// LobbyMemberView 是大厅成员的运行态展示；容量与可调度均复用健康视图。
type LobbyMemberView struct {
	ServerID    string   `json:"serverId"`
	Online      bool     `json:"online"`
	PlayerCount int      `json:"playerCount"`
	Score       int      `json:"score"`
	Level       string   `json:"level"`
	Schedulable bool     `json:"schedulable"`
	Reasons     []string `json:"reasons"`
	OnlineCount int      `json:"onlineCount"`
	MaxOnline   int      `json:"maxOnline"`
	Draining    bool     `json:"draining"`
}

// LobbyClusterDetailView 是大厅详情与成员分页。
type LobbyClusterDetailView struct {
	LobbyClusterSummaryView
	Members     []LobbyMemberView `json:"members"`
	MemberTotal int               `json:"memberTotal"`
}

// GetLobbyCluster 读取单个大厅集群与成员分页。
func (s *V2ControlPlaneService) GetLobbyCluster(id uint, p LobbyClusterDetailParams) (*LobbyClusterDetailView, error) {
	if id == 0 || p.MemberPage < 0 || p.MemberPageSize < 0 {
		return nil, apperr.ErrInvalidParam
	}
	var lobby model.LobbyCluster
	if err := s.db.First(&lobby, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errLobbyClusterNotFound
		}
		return nil, err
	}
	if p.Scope != nil && !p.Scope.Contains(lobby.NamespaceID) {
		return nil, errLobbyClusterNotFound
	}
	summaries, err := s.lobbySummaries([]model.LobbyCluster{lobby})
	if err != nil {
		return nil, err
	}
	members, total, err := s.listLobbyMembers(lobby.ID, summaries[0].NamespaceName, p)
	if err != nil {
		return nil, err
	}
	return &LobbyClusterDetailView{LobbyClusterSummaryView: summaries[0], Members: members, MemberTotal: total}, nil
}

func (s *V2ControlPlaneService) listLobbyMembers(lobbyID uint, namespace string, p LobbyClusterDetailParams) ([]LobbyMemberView, int, error) {
	return s.listPoolMembers(lobbyID, namespace, p, "lobby_cluster_id")
}

// listPoolMembers 按归属列名列出池成员。column 只接受内部常量，无注入面。
func (s *V2ControlPlaneService) listPoolMembers(
	poolID uint,
	namespace string,
	p LobbyClusterDetailParams,
	column string,
) ([]LobbyMemberView, int, error) {
	query := s.db.Where(column+" = ? AND lifecycle = ?", poolID, model.ServerLifecycleActive)
	if p.Keyword != "" {
		query = query.Where("server_id LIKE ?", "%"+p.Keyword+"%")
	}
	var servers []model.Server
	if err := query.Order("server_id ASC").Find(&servers).Error; err != nil {
		return nil, 0, err
	}
	filtered := make([]LobbyMemberView, 0, len(servers))
	for i := range servers {
		member := s.lobbyMemberView(servers[i], namespace)
		if p.Status != "" && !lobbyMemberStatusMatches(member, p.Status) {
			continue
		}
		filtered = append(filtered, member)
	}
	total := len(filtered)
	start := pageOffset(p.MemberPage, p.MemberPageSize)
	if start >= total {
		return []LobbyMemberView{}, total, nil
	}
	end := start + pageSize(p.MemberPageSize)
	if end > total {
		end = total
	}
	return filtered[start:end], total, nil
}

func (s *V2ControlPlaneService) lobbyMemberView(server model.Server, namespace string) LobbyMemberView {
	health := s.memberHealth(server)
	member := LobbyMemberView{
		ServerID: server.ServerID, Score: health.Score, Level: health.Level, Schedulable: health.Schedulable,
		Reasons: health.Reasons, PlayerCount: health.OnlineCount, OnlineCount: health.OnlineCount,
		MaxOnline: health.MaxOnline, Draining: server.Draining,
	}
	if member.Reasons == nil {
		member.Reasons = []string{}
	}
	if s.runtime != nil {
		if instance := s.runtime.Get(namespace, server.ServerID); instance != nil {
			member.Online = instance.Status == runtime.StatusOnline
		}
	}
	return member
}

func (s *V2ControlPlaneService) memberHealth(server model.Server) healthview.View {
	if s.healthViews == nil {
		return healthview.View{Reasons: []string{healthview.ReasonLost}}
	}
	health, ok := s.healthViews.Get(server.NamespaceID, server.ServerID)
	if !ok {
		return healthview.View{Reasons: []string{healthview.ReasonLost}}
	}
	return health
}

func lobbyMemberStatusMatches(member LobbyMemberView, status string) bool {
	switch status {
	case "online":
		return member.Online
	case "offline":
		return !member.Online
	case "schedulable":
		return member.Schedulable
	case "unschedulable":
		return !member.Schedulable
	default:
		return false
	}
}

// ListSharedPools 返回 namespace 共享游戏池摘要（FR-281）。与大厅列表同一条聚合实现。
func (s *V2ControlPlaneService) ListSharedPools(p ListLobbyClustersParams) (*LobbyClusterListView, error) {
	var pools []model.SharedPool
	query := s.db.Order("id ASC")
	if p.Scope != nil && !p.Scope.All {
		if p.Scope.Empty() {
			return &LobbyClusterListView{Items: []LobbyClusterSummaryView{}}, nil
		}
		query = query.Where("namespace_id IN ?", p.Scope.NamespaceIDs)
	}
	if p.NamespaceID != 0 {
		query = query.Where("namespace_id = ?", p.NamespaceID)
	}
	if err := query.Find(&pools).Error; err != nil {
		return nil, err
	}
	refs := make([]poolRef, 0, len(pools))
	for i := range pools {
		refs = append(refs, poolRef{ID: pools[i].ID, NamespaceID: pools[i].NamespaceID, UpdatedAt: pools[i].UpdatedAt})
	}
	summaries, err := s.poolSummaries(refs, "shared_pool_id")
	if err != nil {
		return nil, err
	}
	filtered := make([]LobbyClusterSummaryView, 0, len(summaries))
	for i := range summaries {
		if p.Ready != nil && summaries[i].Ready != *p.Ready {
			continue
		}
		filtered = append(filtered, summaries[i])
	}
	total := len(filtered)
	start := pageOffset(p.Page, p.PageSize)
	if start >= total {
		return &LobbyClusterListView{Items: []LobbyClusterSummaryView{}, Total: total}, nil
	}
	end := start + pageSize(p.PageSize)
	if end > total {
		end = total
	}
	return &LobbyClusterListView{Items: filtered[start:end], Total: total}, nil
}

// GetSharedPool 读取单个共享游戏池与成员分页（FR-281）。
func (s *V2ControlPlaneService) GetSharedPool(id uint, p LobbyClusterDetailParams) (*LobbyClusterDetailView, error) {
	if id == 0 || p.MemberPage < 0 || p.MemberPageSize < 0 {
		return nil, apperr.ErrInvalidParam
	}
	var pool model.SharedPool
	if err := s.db.First(&pool, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errSharedPoolNotFound
		}
		return nil, err
	}
	if p.Scope != nil && !p.Scope.Contains(pool.NamespaceID) {
		return nil, errSharedPoolNotFound
	}
	summaries, err := s.poolSummaries([]poolRef{{ID: pool.ID, NamespaceID: pool.NamespaceID, UpdatedAt: pool.UpdatedAt}}, "shared_pool_id")
	if err != nil {
		return nil, err
	}
	members, total, err := s.listPoolMembers(pool.ID, summaries[0].NamespaceName, p, "shared_pool_id")
	if err != nil {
		return nil, err
	}
	return &LobbyClusterDetailView{LobbyClusterSummaryView: summaries[0], Members: members, MemberTotal: total}, nil
}
