package service

import (
	"errors"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/identitycontract"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
)

// RegisterParams 是实例注册入参（capacity/weight 顶层、metadata 自定义、无 canary）。
type RegisterParams struct {
	// 来自已验证的身份和本次进程，旧客户端留空。
	AttachmentIdentity, AttachmentBoot string
	Namespace                          string
	ServerID                           string
	Role                               string
	GroupHint                          string
	Address                            string
	Version                            string
	// AgentVersion 是 agent 自身构建版本（FR-86，见 ADR-0039）：agent 注册自报，透传写入内存注册表；旧 agent 缺键则空。
	AgentVersion string
	Capacity     int
	Weight       int
	Metadata     map[string]string
	// Backends 是 bc 上报的当前后端子服 serverId 集合（仅 bc 填，FR-36 事实）；透传写入内存注册表。
	Backends []string
	ClientIP string
	// Identity 是可选的跨系统身份契约。nil 表示旧 agent，注册后标记 legacy。
	Identity *identitycontract.Contract
	// TrustedInternal 标记本次注册来自受信内部调用方（FR-222，spec §3.3）。
	// 由 agentTokenMiddleware 按 X-Beacon-Token 共享 token 比对结果注入 handler，再透传到此，
	// **绝不取自请求体**——调用方无法把自己伪装成受信内部调用方。
	TrustedInternal bool
}

// RegisterResult 是注册结果（含解析回填的归属与下发的心跳参数）。
type RegisterResult struct {
	InstanceKey             string
	ResolvedGroup           string
	ResolvedZone            string
	Assigned                bool
	HeartbeatIntervalSec    int
	TTLSec                  int
	IdentityStatus          string
	IdentityReason          string
	IdentityContractVersion int
	IdentityEpoch           uint64
	// MachineRegister 非 nil 表示本次注册经机器注册通道直落 active 并完成绑定（FR-222）；
	// 常规（pending 分权）路径恒为 nil，供 handler 回带权威绑定事实。
	MachineRegister *MachineRegisterResult
}

// DefaultEntryResolver 解析某环境下被指定为「小区默认入口」的 serverId 集合（FR-48）。
// 由 ZoneService 注入（避免 InstanceService / handler 直接碰默认入口仓库，守分层单向）。
type DefaultEntryResolver func(ns string) (map[string]bool, error)

// LobbyClusterMemberResolver 解析某 namespace 下大厅成员的 serverId 集合。
// 由控制面 DB 权威投影，发现响应不把归属复制进运行态注册表。
type LobbyClusterMemberResolver func(ns string) (map[string]bool, error)

// RecoverySink 是实例恢复 online 时自动消解其未恢复告警的窄依赖（FR-232），由 AlertEventService 实现。
// 恢复（非 online → online）只可能发生在 registry.Register / registry.Heartbeat 两个写点，
// 故触发挂在 InstanceService.Register / Heartbeat（而非健康扫描——扫描的 Sweep 输出永不包含 online）。
type RecoverySink interface {
	// AutoResolveAlerts 把该实例全部未恢复告警置为 resolved（handled_by=system）；返回受影响行数。
	AutoResolveAlerts(namespace, serverID string) (int64, error)
}

// InstanceService 编排实例注册/心跳/上报/下线/发现（操作内存注册表 + 解析归属 + 审计）。
// 主动下线拒绝态（FR-49）落 DB（offlineRepo），与内存注册/健康真源解耦：注册前查拒绝表、下线/取消下线在事务内写库。
type InstanceService struct {
	db                   *gorm.DB
	registry             *runtime.Registry
	placementRepo        *repository.ServerPlacementRepository
	offlineRepo          *repository.ServerOfflineRepository
	auditRepo            *repository.AuditLogRepository
	heartbeatInterval    time.Duration
	ttl                  time.Duration
	ttlProvider          func() time.Duration
	notifier             *ChangeNotifier      // 可选，注册、恢复或下线后唤醒拓扑订阅（FR-29）
	defaultEntryResolver DefaultEntryResolver // 可选，发现/实例视图标 zoneDefaultEntry（FR-48）；nil 时恒空集
	lobbyMemberResolver  LobbyClusterMemberResolver
	// recovery 可选：实例由非 online 恢复为 online 时自动消解其未恢复告警（FR-232；未注入则跳过）。
	recovery RecoverySink
	// machineRegisterAllowed 是机器注册通道开关（FR-222）的部署快照；默认 false，行为与分权设计逐字一致。
	machineRegisterAllowed bool
}

// NewInstanceService 构造服务。placementRepo 读新真源 server.zone_id（旧 zone_assignment 已退役）。
func NewInstanceService(db *gorm.DB, registry *runtime.Registry, placementRepo *repository.ServerPlacementRepository, offlineRepo *repository.ServerOfflineRepository, auditRepo *repository.AuditLogRepository, heartbeatInterval, ttl time.Duration) *InstanceService {
	return &InstanceService{
		db: db, registry: registry, placementRepo: placementRepo, offlineRepo: offlineRepo, auditRepo: auditRepo,
		heartbeatInterval: heartbeatInterval, ttl: ttl,
	}
}

// SetTTLProvider 在启动时注入健康阈值的热读函数，未注入时沿用构造值。
func (s *InstanceService) SetTTLProvider(provider func() time.Duration) {
	s.ttlProvider = provider
}

func (s *InstanceService) currentTTL() time.Duration {
	if s.ttlProvider != nil {
		if ttl := s.ttlProvider(); ttl > 0 {
			return ttl
		}
	}
	return s.ttl
}

// SetNotifier 注入拓扑唤醒器（启动时装配；未注入则不唤醒拓扑 watch）。
func (s *InstanceService) SetNotifier(n *ChangeNotifier) {
	s.notifier = n
}

// SetDefaultEntryResolver 注入小区默认入口解析器（启动时装配；未注入则默认入口标志恒为 false，FR-48）。
func (s *InstanceService) SetDefaultEntryResolver(r DefaultEntryResolver) {
	s.defaultEntryResolver = r
}

// SetLobbyClusterMemberResolver 注入大厅成员解析器（启动时装配；未注入则大厅标记恒为 false）。
func (s *InstanceService) SetLobbyClusterMemberResolver(r LobbyClusterMemberResolver) {
	s.lobbyMemberResolver = r
}

// SetRecoverySink 注入恢复自动消解器（FR-232；启动时装配，未注入则不自动消解）。
func (s *InstanceService) SetRecoverySink(r RecoverySink) {
	s.recovery = r
}

// maybeAutoResolve 只消解实际恢复的实例。旧态为空是首次注册，旧态为在线是常规续约。
func (s *InstanceService) maybeAutoResolve(ns, serverID, prevStatus string) {
	if prevStatus != "" && prevStatus != runtime.StatusOnline && s.recovery != nil {
		if n, err := s.recovery.AutoResolveAlerts(ns, serverID); err != nil {
			slog.Warn("告警自动消解失败", "namespace", ns, "serverId", serverID, "err", err)
		} else if n > 0 {
			slog.Info("实例恢复，自动消解未恢复告警", "namespace", ns, "serverId", serverID, "count", n)
		}
	}
}

// DefaultEntrySet 返回某环境下被指定为小区默认入口的 serverId 集合（FR-48）。
// 供 handler 渲染实例/发现视图标 zoneDefaultEntry；未注入解析器或解析出错时返回空集（不阻断发现）。
func (s *InstanceService) DefaultEntrySet(ns string) map[string]bool {
	if s.defaultEntryResolver == nil {
		return map[string]bool{}
	}
	set, err := s.defaultEntryResolver(ns)
	if err != nil {
		slog.Warn("解析小区默认入口集合失败，本次发现不标默认入口", "namespace", ns, "错误", err)
		return map[string]bool{}
	}
	return set
}

// LobbyClusterMemberSet 返回某 namespace 下大厅成员的 serverId 集合。
func (s *InstanceService) LobbyClusterMemberSet(ns string) map[string]bool {
	if s.lobbyMemberResolver == nil {
		return map[string]bool{}
	}
	set, err := s.lobbyMemberResolver(ns)
	if err != nil {
		slog.Warn("解析大厅成员集合失败，本次发现不标大厅成员", "namespace", ns, "错误", err)
		return map[string]bool{}
	}
	return set
}

// notifyTopology 唤醒该 namespace 的拓扑 watch（注入了才唤醒）。
func (s *InstanceService) notifyTopology(ns string) {
	if s.notifier != nil {
		s.notifier.NotifyTopologyChange(ns)
	}
}

// Register 挂载运行时实例：按新真源 server.zone_id 解析回填 (group, zone)，写内存注册表，记挂载审计。
// 受信内部调用方（FR-222 机器注册通道）的注册额外直落 active 身份并绑定 serverId，见 machineRegisterIfTrusted。
func (s *InstanceService) Register(p RegisterParams) (*RegisterResult, error) {
	if p.Namespace == "" || p.ServerID == "" {
		return nil, apperr.ErrIdentityRequired
	}
	if err := ensureServerActiveForNamespace(s.db, p.Namespace, p.ServerID); err != nil {
		return nil, err
	}
	// Resolve the persistent placement and validate the contract before the
	// machine-register path can create or mutate an agent identity.
	group, zone, assigned := p.GroupHint, "", false
	placement, err := s.findPlacement(p.Namespace, p.ServerID, p.Identity != nil)
	if err != nil {
		return nil, err
	}
	if placement != nil && placement.ZoneCode != "" {
		group, zone, assigned = placement.GroupCode, placement.ZoneCode, true
	}
	identityResult, identityErr := s.validateIdentity(p.Namespace, p.ServerID, p.Role, placement, p.Identity)
	if identityErr != nil {
		slog.Warn("identity contract 校验失败，拒绝实例注册", "namespace", p.Namespace, "serverId", p.ServerID, "reason", identityResult.Reason)
		return nil, identityErr
	}
	// 机器注册通道（FR-222）：受信内部调用方 + 开关开启 → 身份直落 active 并绑定 serverId（不写 pending）。
	// 开关关闭时仅补记意图审计，注册按既有投影路径继续（行为逐字不变）。
	machineRegistered, err := s.machineRegisterIfTrusted(p)
	if err != nil {
		return nil, err
	}
	// 主动下线拒绝态（FR-49）：注册前查拒绝表，命中则拒绝接入（专门错误码，区别于自然 lost/offline 与重复 serverId）。
	// 注册与后续心跳/上报均校验运行资格；归档或墓碑后即使残留内存条目也不能恢复在线。
	off, err := s.offlineRepo.FindByServer(p.Namespace, p.ServerID)
	if err != nil {
		return nil, err
	}
	if off != nil {
		slog.Warn("实例已被主动下线，拒绝注册接入", "namespace", p.Namespace, "serverId", p.ServerID, "address", p.Address)
		s.audit(p.Namespace, model.ActionInstanceAttach, p.ServerID, "agent", model.ResultFail, p.ClientIP)
		return nil, apperr.ErrInstanceOfflineRejected
	}
	inst := &runtime.Instance{
		AttachmentIdentity: p.AttachmentIdentity, AttachmentBoot: p.AttachmentBoot,
		Namespace: p.Namespace, ServerID: p.ServerID, Role: p.Role, GroupHint: p.GroupHint,
		ResolvedGroup: group, ResolvedZone: zone, Assigned: assigned,
		Address: p.Address, Version: p.Version, AgentVersion: p.AgentVersion,
		Capacity: p.Capacity, Weight: p.Weight, Metadata: p.Metadata,
		Backends:       p.Backends,
		IdentityStatus: identityResult.Status, IdentityReason: identityResult.Reason,
		IdentityContractVersion: identityResult.Version, IdentityEpoch: identityResult.Epoch,
	}
	// 注册守卫和回包用同一份阈值，避免两次热读中途恰好发生调整。
	ttl := s.currentTTL()
	saved, err := s.registry.Register(inst, ttl, time.Now().UTC())
	if err != nil {
		if errors.Is(err, runtime.ErrIdentityChanged) {
			return nil, apperr.ErrIdentityContractMismatch
		}
		if errors.Is(err, runtime.ErrDuplicateServerID) {
			slog.Warn("重复 serverId 注册被拒", "namespace", p.Namespace, "serverId", p.ServerID, "address", p.Address)
			s.audit(p.Namespace, model.ActionInstanceAttach, p.ServerID, "agent", model.ResultFail, p.ClientIP)
			return nil, apperr.ErrDuplicateServerID
		}
		return nil, err
	}
	s.audit(p.Namespace, model.ActionInstanceAttach, p.ServerID, "agent", model.ResultOK, p.ClientIP)
	// 实例进入/刷新可用集合 → 唤醒拓扑 watch（同址重连摘要不变，由 StreamService 去重不推）。
	s.notifyTopology(p.Namespace)
	s.maybeAutoResolve(p.Namespace, p.ServerID, saved.PrevStatus)
	slog.Info("实例运行时挂载", "namespace", p.Namespace, "serverId", p.ServerID,
		"group", saved.ResolvedGroup, "zone", saved.ResolvedZone, "assigned", assigned,
		"machineRegister", machineRegistered.IdentityID != "")
	res := &RegisterResult{
		InstanceKey:   p.Namespace + "/" + p.ServerID,
		ResolvedGroup: saved.ResolvedGroup, ResolvedZone: saved.ResolvedZone, Assigned: assigned,
		HeartbeatIntervalSec: int(s.heartbeatInterval.Seconds()), TTLSec: int(ttl.Seconds()),
		IdentityStatus: saved.IdentityStatus, IdentityReason: saved.IdentityReason,
		IdentityContractVersion: saved.IdentityContractVersion, IdentityEpoch: saved.IdentityEpoch,
	}
	if machineRegistered.IdentityID != "" {
		res.MachineRegister = &machineRegistered
	}
	return res, nil
}

// Heartbeat 刷新心跳；未注册返回 NOT_REGISTERED。返回 ttlSec。
// FR-232：心跳在实例由非 online 翻回 online（失联 / 掉线后重新心跳）时自动消解其未恢复告警。
func (s *InstanceService) Heartbeat(ns, serverID string) (int, error) {
	return s.HeartbeatWithIdentity(ns, serverID, nil)
}

// HeartbeatWithIdentity 在续约前校验可选 identity contract。旧 agent 不携带
// contract 时保持原有运行态状态，新 agent 的 contract 漂移会被拒绝。
func (s *InstanceService) HeartbeatWithIdentity(ns, serverID string, contract *identitycontract.Contract) (int, error) {
	if s.db != nil {
		if err := ensureServerActiveForNamespace(s.db, ns, serverID); err != nil {
			return 0, err
		}
	}
	obs, err := s.checkObservation(ns, serverID, contract)
	if err != nil {
		return 0, err
	}
	prev, err := s.registry.HeartbeatObserved(ns, serverID, time.Now().UTC(), obs)
	if err != nil {
		return 0, observationError(err)
	}
	if prev != runtime.StatusOnline {
		s.notifyTopology(ns)
		s.maybeAutoResolve(ns, serverID, prev)
	}
	return int(s.currentTTL().Seconds()), nil
}

// ReportParams 是状态上报入参（人数 / TPS / 内存 / CPU 仅展示；Backends 为 bc 后端归属事实，FR-36）。
type ReportParams struct {
	ConfirmedPlayerBoot string
	Namespace           string
	ServerID            string
	AppliedMD5          string
	PlayerCount         int
	TPS                 float64
	MemUsed             int64
	MemMax              int64
	CPULoad             float64
	// Backends 用指针区分「缺键」与「显式空集」：nil=旧 agent/bukkit 未报（保留原集合不动）；
	// 非空指针=bc 显式上报（含空集即清空）。仅 bc 填，向后兼容。
	Backends *[]string
	// Proxy 是 bc 专属负载指标（FR-34）：nil=bukkit/旧 agent 缺键（不刷新）；非 nil=bc 上报（刷新）。
	Proxy *runtime.ProxyMetrics
	// Identity 是可选的跨系统身份契约。
	Identity *identitycontract.Contract
}

// Report 写入 agent 上报指标（人数 / TPS / 内存 / CPU，仅展示）；bc 附报的后端集合随上报刷新（FR-36）。
// 未注册返回 NOT_REGISTERED。
func (s *InstanceService) Report(p ReportParams) error {
	if s.db != nil {
		if err := ensureServerActiveForNamespace(s.db, p.Namespace, p.ServerID); err != nil {
			return err
		}
	}
	obs, err := s.checkObservation(p.Namespace, p.ServerID, p.Identity)
	if err != nil {
		return err
	}
	return observationError(s.registry.ReportObserved(p.Namespace, p.ServerID, obs, runtime.MetricsObservation{
		ConfirmedPlayerBoot: p.ConfirmedPlayerBoot, AppliedMD5: p.AppliedMD5, PlayerCount: p.PlayerCount, TPS: p.TPS, MemUsed: p.MemUsed, MemMax: p.MemMax, CPULoad: p.CPULoad, Proxy: p.Proxy, Backends: p.Backends,
	}))
}

// DeclarationParams 是节点自声明刷新入参（FR-243，见 ADR-0086）。
// Capacity / Labels 都是「缺键 = 不刷新该项」的部分刷新语义：nil 即缺键（Capacity 用指针区分 0 与缺键）。
// Labels 非 nil 即**整体替换**（空 map = 清空全部标签）；两者都缺由 Declare 拒绝。
type DeclarationParams struct {
	Namespace string
	ServerID  string
	Capacity  *int
	Labels    map[string]string
	// Identity 是可选的跨系统身份契约。
	Identity *identitycontract.Contract
}

// DeclarationResult 是声明刷新结果：回带**生效后**的容量与标签，供调用方自证（spec §3.1）。
type DeclarationResult struct {
	Capacity int
	Labels   map[string]string
}

// Declare 刷新节点自声明的容量与自定义键值标签（FR-243，见 ADR-0086 的窄写入面）。
// 流程与 Report 同口径：空校验（IDENTITY_REQUIRED）→ 运行资格（在册 / 归档 / 失活闸）→ 声明内容校验
// （capacity ≥ 0、标签沿用 FR-227 约束）→ 写内存注册表 → 回带生效值；未注册返回 NOT_REGISTERED。
// **不写审计**（与 Report 一致：这是节点自身的运行期事实，不是管理面写操作）；拒绝路径记 WARN（含 serverId 与原因）。
func (s *InstanceService) Declare(p DeclarationParams) (*DeclarationResult, error) {
	if p.Namespace == "" || p.ServerID == "" {
		slog.Warn("声明刷新缺少身份标识被拒", "namespace", p.Namespace, "serverId", p.ServerID, "原因", "namespace / serverId 为空")
		return nil, apperr.ErrIdentityRequired
	}
	// 两个声明字段都缺 = 无意义的空操作，直接拒（spec §3.1）。
	if p.Capacity == nil && p.Labels == nil {
		slog.Warn("声明刷新未携带任何声明字段被拒", "namespace", p.Namespace, "serverId", p.ServerID, "原因", "capacity 与 labels 键均缺失")
		return nil, apperr.ErrInvalidParam
	}
	if p.Capacity != nil && *p.Capacity < 0 {
		slog.Warn("声明容量超界被拒", "namespace", p.Namespace, "serverId", p.ServerID, "capacity", *p.Capacity)
		return nil, apperr.ErrInvalidParam
	}
	labels, err := normalizeDeclaredLabels(p.Labels)
	if err != nil {
		slog.Warn("声明标签未通过校验被拒", "namespace", p.Namespace, "serverId", p.ServerID,
			"标签数", len(p.Labels), "原因", err)
		return nil, err
	}
	// 运行资格闸（归档 / 失活环境与 server 一律按既有分面拒绝）；nil db（单测）时跳过。
	if s.db != nil {
		if err := ensureServerActiveForNamespace(s.db, p.Namespace, p.ServerID); err != nil {
			slog.Warn("声明刷新运行资格校验未通过被拒", "namespace", p.Namespace, "serverId", p.ServerID, "原因", err)
			return nil, err
		}
	}
	obs, err := s.checkObservation(p.Namespace, p.ServerID, p.Identity)
	if err != nil {
		return nil, err
	}
	if err = s.registry.DeclareObserved(p.Namespace, p.ServerID, obs, p.Capacity, labels); err != nil {
		return nil, observationError(err)
	}
	// 回带生效后的值自证：读回内存注册表（声明是内存事实，不落 DB）。
	saved := s.registry.Get(p.Namespace, p.ServerID)
	if saved == nil {
		// 极端竞态：写入后被同并发下线摘除。按未注册处置，与上面一致。
		slog.Warn("声明写入后实例已不在册，拒绝回带生效值", "namespace", p.Namespace, "serverId", p.ServerID)
		return nil, apperr.ErrNotRegistered
	}
	slog.Info("节点声明刷新", "namespace", p.Namespace, "serverId", p.ServerID,
		"capacity", saved.Capacity, "标签数", len(saved.Metadata))
	return &DeclarationResult{Capacity: saved.Capacity, Labels: declaredLabelsView(saved.Metadata)}, nil
}

// declaredLabelsView 把生效后的标签映射规整为响应视图：nil / 空一律回空 map，
// 使响应恒为 JSON 对象（`{}`）而非 null——契约 §3.1 的 labels 是对象，调用方无需再区分两种空形态。
func declaredLabelsView(labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels))
	for k, v := range labels {
		out[k] = v
	}
	return out
}

// normalizeDeclaredLabels 校验节点自声明的标签集合（FR-243）：空集合合法（= 清空全部标签），
// 否则逐项沿用 FR-227 的同一组约束（key 字符集 / key ≤ 32 / value ≤ 128）并校验单节点数量上限（≤ 20）。
// 入参 nil 表示请求体缺键（不刷新），原样返回 nil。
func normalizeDeclaredLabels(labels map[string]string) (map[string]string, error) {
	if labels == nil {
		return nil, nil
	}
	if len(labels) > model.ServerTagMaxPerServer {
		return nil, apperr.ErrInvalidParam
	}
	out := make(map[string]string, len(labels))
	for k, v := range labels {
		key, err := normalizeTagEntry(k, v)
		if err != nil {
			return nil, err
		}
		out[key] = v
	}
	return out, nil
}

// validateIdentity evaluates a contract against the persistent placement.
// role is passed for registration where the request has it. Heartbeat/report use
// the already registered runtime role.
func (s *InstanceService) validateIdentity(ns, serverID, role string, placement *repository.ServerPlacement, contract *identitycontract.Contract) (identitycontract.Result, error) {
	expected := identitycontract.ExpectedIdentity{Namespace: ns, ServerID: serverID, Role: role}
	if placement != nil {
		expected.BCCluster = placement.BCClusterCode
		expected.Region = placement.GroupCode
		expected.Zone = placement.ZoneCode
	}
	result := identitycontract.Validate(contract, expected)
	if contract != nil && placement != nil && placement.ServerKind != "" {
		kind, err := agentRoleToServerKind(contract.Role)
		if err != nil || kind != placement.ServerKind {
			result.Status = identitycontract.StatusMismatch
			result.Reason = "role does not match the registered server kind"
		}
	}
	// identityEpoch is monotonic for a running identity. A delayed heartbeat
	// from an older process must not roll the observed identity back.
	if result.Status != identitycontract.StatusMismatch && contract != nil {
		if current := s.registry.Get(ns, serverID); current != nil && current.IdentityEpoch > 0 && contract.IdentityEpoch < current.IdentityEpoch {
			result.Status = identitycontract.StatusMismatch
			result.Reason = "identityEpoch is older than the observed runtime epoch"
		}
	}
	if result.Status == identitycontract.StatusMismatch {
		return result, apperr.ErrIdentityContractMismatch
	}
	return result, nil
}

func (s *InstanceService) findPlacement(ns, serverID string, identity bool) (*repository.ServerPlacement, error) {
	if s.placementRepo == nil {
		return nil, nil
	}
	if identity {
		return s.placementRepo.FindIdentityPlacement(ns, serverID)
	}
	return s.placementRepo.FindByServer(ns, serverID)
}

func (s *InstanceService) registeredRole(ns, serverID string) string {
	if inst := s.registry.Get(ns, serverID); inst != nil {
		return inst.Role
	}
	return ""
}

// List 按标签过滤列出实例。
func (s *InstanceService) List(f runtime.Filter) []*runtime.Instance {
	return s.registry.List(f)
}

// Get 取单实例；不存在返回 INSTANCE_NOT_FOUND。
func (s *InstanceService) Get(ns, serverID string) (*runtime.Instance, error) {
	inst := s.registry.Get(ns, serverID)
	if inst == nil {
		return nil, apperr.ErrInstanceNotFound
	}
	return inst, nil
}

// RequireRegistered 校验实例已注册并返回其 groupHint；未注册返回 NOT_REGISTERED。
// 供有效配置长轮询入口使用（agent 须先注册）。
func (s *InstanceService) RequireRegistered(ns, serverID string) (string, error) {
	if s.db != nil {
		if err := ensureServerActiveForNamespace(s.db, ns, serverID); err != nil {
			return "", err
		}
	}
	inst := s.registry.Get(ns, serverID)
	if inst == nil {
		return "", apperr.ErrNotRegistered
	}
	return inst.GroupHint, nil
}

// offlineAutoResolveNote 是主动下线自动消解的固定处理说明；与其它自动消解触发点同风格，供 UI 区分系统自动消解与人工处理。
const offlineAutoResolveNote = "实例已主动下线，自动消解"

// Offline 主动下线（FR-49）：事务内落 DB 拒绝态 + 审计 instance.offline，提交后移出内存可用集并唤醒拓扑 watch。
// 持久态使控制面重启仍生效、agent 重注册被拒。允许对不在内存的实例预先下线（移除内存仅是"是否在册"的副作用，不作前置条件）。
//
// 下线意味该实例被**明确判定不应再上线**（重注册一律 403），其未处理告警再无「等实例恢复 `online`」这条出路，
// 留作待办只会变成永久噪音，故写入下线态后顺带自动消解（FR-232）。
func (s *InstanceService) Offline(ns, serverID, reason, operator, clientIP string) error {
	if ns == "" || serverID == "" {
		return apperr.ErrInvalidParam
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if _, e := s.offlineRepo.WithTx(tx).Upsert(ns, serverID, reason); e != nil {
			return e
		}
		return s.auditRepo.WithTx(tx).Create(&model.AuditLog{
			NamespaceCode: ns, Operator: operator, Action: model.ActionInstanceOffline,
			TargetType: model.TargetTypeInstance, TargetRef: ns + "/" + serverID, Result: model.ResultOK, ClientIP: clientIP,
		})
	})
	if err != nil {
		return err
	}
	// 事务提交成功后：移出内存可用集（其下一跳心跳将 404 → 重注册被拒）→ 唤醒拓扑 watch → 自动消解其未处理告警。
	s.registry.Offline(ns, serverID)
	s.notifyTopology(ns)
	slog.Info("主动下线实例", "namespace", ns, "serverId", serverID, "operator", operator)
	s.autoResolveOnOffline(ns, serverID)
	return nil
}

// autoResolveOnOffline 在下线态写入成功后自动消解该实例的未处理告警（FR-232 主动下线触发点）。
// 刻意放在事务**之后**且失败仅 WARN：下线是运维的明确意图，不能因告警表侧的读写问题而失败或回滚；
// 与 maybeAutoResolve 的取舍一致（告警消解属后续清理，不是下线生效的前置条件）。
func (s *InstanceService) autoResolveOnOffline(ns, serverID string) {
	n, err := repository.NewAlertEventRepository(s.db).AutoResolveByServer(ns, serverID, time.Now().UTC(), offlineAutoResolveNote)
	if err != nil {
		slog.Warn("主动下线后告警自动消解失败", "namespace", ns, "serverId", serverID, "err", err)
		return
	}
	if n > 0 {
		slog.Info("实例主动下线，自动消解未处理告警", "namespace", ns, "serverId", serverID, "count", n)
	}
}

// Online 取消主动下线（FR-49）：事务内软删拒绝态 + 审计 instance.online；不存在拒绝态返回 OFFLINE_NOT_FOUND。
// 清除后不主动复活实例（等 agent 降频探测重连或运维 reconnect）。
//
// 刻意**不做**任何告警动作：取消下线只解除拒绝态，实例此刻仍未上线（需其自行重注册 / 心跳），
// 拿「运维点了取消」当作「实例已恢复 online」会把尚未恢复的真实故障悄悄标成 resolved，
// 运维再也看不到该实例的待办。其告警仍由既有恢复路径（重注册 / 心跳转 online 时的 maybeAutoResolve）消解。
func (s *InstanceService) Online(ns, serverID, operator, clientIP string) error {
	if ns == "" || serverID == "" {
		return apperr.ErrInvalidParam
	}
	now := time.Now().UTC()
	err := s.db.Transaction(func(tx *gorm.DB) error {
		deleted, e := s.offlineRepo.WithTx(tx).SoftDelete(ns, serverID, now)
		if e != nil {
			return e
		}
		if !deleted {
			return apperr.ErrOfflineNotFound
		}
		return s.auditRepo.WithTx(tx).Create(&model.AuditLog{
			NamespaceCode: ns, Operator: operator, Action: model.ActionInstanceOnline,
			TargetType: model.TargetTypeInstance, TargetRef: ns + "/" + serverID, Result: model.ResultOK, ClientIP: clientIP,
		})
	})
	if err != nil {
		return err
	}
	slog.Info("取消主动下线", "namespace", ns, "serverId", serverID, "operator", operator)
	return nil
}

// ListOffline 列出某环境内当前主动下线标记（FR-49）。
func (s *InstanceService) ListOffline(ns string) ([]model.ServerOffline, error) {
	return s.offlineRepo.ListActive(ns)
}

// Discover 服务发现：返回可用实例（online + degraded）。degraded 为心跳陈旧但尚未失联、大概率仍在服务，
// 保留在发现结果（及由其派生的 BungeeCord 代理目录）中，直到 lost/offline 才摘除，避免亚健康实例被过早剔除。
func (s *InstanceService) Discover(f runtime.Filter) []*runtime.Instance {
	activeNamespaces, ok := s.discoverableNamespaces(f.Namespace)
	if !ok {
		return []*runtime.Instance{}
	}
	f.Status = "" // 不走单值 Status 过滤，下方按“可用”集合（online+degraded）筛
	// FR-227 / FR-29 同源：标签过滤以 server_tag 为唯一真源（不再读注册 metadata），多 tag 取交集。
	var tagMatched map[string]struct{}
	var hasTagFilter bool
	if len(f.Tags) > 0 {
		if s.db == nil {
			return []*runtime.Instance{}
		}
		matched, err := ServerCodesMatchingTags(s.db, f.Namespace, f.Tags)
		if err != nil {
			return []*runtime.Instance{}
		}
		tagMatched = matched
		hasTagFilter = true
		// 交 server_tag 判定，避免叠加旧 metadata 口径（守「单一真源」）。
		f.Tags = nil
	}
	all := s.registry.List(f)
	out := make([]*runtime.Instance, 0, len(all))
	for _, i := range all {
		if activeNamespaces != nil && !activeNamespaces[i.Namespace] {
			continue
		}
		if hasTagFilter {
			if _, hit := tagMatched[i.Namespace+"/"+i.ServerID]; !hit {
				continue
			}
		}
		if i.Status == runtime.StatusOnline || i.Status == runtime.StatusDegraded {
			out = append(out, i)
		}
	}
	return out
}

func (s *InstanceService) discoverableNamespaces(namespace string) (map[string]bool, bool) {
	if s.db == nil || !s.db.Migrator().HasTable(&model.Namespace{}) {
		return nil, true
	}
	if namespace != "" {
		return nil, ensureNamespaceRuntimeActiveByCode(s.db, namespace) == nil
	}
	var codes []string
	if err := s.db.Model(&model.Namespace{}).Where("lifecycle = ? OR lifecycle = '' OR lifecycle IS NULL", model.NamespaceLifecycleActive).Pluck("code", &codes).Error; err != nil {
		return nil, false
	}
	active := make(map[string]bool, len(codes))
	for _, code := range codes {
		active[code] = true
	}
	return active, true
}

// audit 记一条实例审计（best-effort：注册的真源是内存，审计写库失败仅告警，不阻断 agent）。
func (s *InstanceService) audit(ns, action, serverID, operator, result, clientIP string) {
	entry := &model.AuditLog{
		NamespaceCode: ns, Operator: operator, Action: action,
		TargetType: model.TargetTypeInstance, TargetRef: ns + "/" + serverID, Result: result, ClientIP: clientIP,
	}
	if err := s.auditRepo.Create(entry); err != nil {
		slog.Warn("写实例审计失败", "namespace", ns, "serverId", serverID, "错误", err)
	}
}

// 归属查询在注册表锁外完成，进入临界区后核对角色和代次。
func (s *InstanceService) checkObservation(ns, serverID string, c *identitycontract.Contract) (*runtime.IdentityObservation, error) {
	if c == nil {
		return nil, nil
	}
	placement, err := s.findPlacement(ns, serverID, true)
	if err != nil {
		return nil, err
	}
	result, err := s.validateIdentity(ns, serverID, s.registeredRole(ns, serverID), placement, c)
	if err != nil {
		s.registry.RecordIdentityMismatch(ns, serverID, result.Reason)
		return nil, err
	}
	return &runtime.IdentityObservation{Role: c.Role, Status: result.Status, Reason: result.Reason, Version: result.Version, Epoch: result.Epoch}, nil
}

func observationError(err error) error {
	switch {
	case errors.Is(err, runtime.ErrIdentityChanged):
		return apperr.ErrIdentityContractMismatch
	case errors.Is(err, runtime.ErrMissingInstance):
		return apperr.ErrNotRegistered
	default:
		return err
	}
}
