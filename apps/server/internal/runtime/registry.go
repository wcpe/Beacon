// Package runtime 持有进程内运行态：实例注册表与健康扫描（注册/健康的内存真源）。
// 三处共享态（Registry / Hub / Health）各自独立锁、互不嵌套，DB IO 全在锁外，结构上杜绝死锁。
package runtime

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// 健康状态（按心跳陈旧度递进，degraded 介于 online 与 lost 之间，FR-28）。
const (
	StatusOnline   = "online"
	StatusDegraded = "degraded" // 亚健康：心跳已变陈旧但尚未达 TTL
	StatusLost     = "lost"
	StatusOffline  = "offline"
)

// ErrDuplicateServerID 表示同 (namespace, serverId) 已有仍新鲜的另一 address 在线实例。
var ErrDuplicateServerID = errors.New("重复 serverId：已有仍新鲜的不同地址实例在线")

// ErrIdentityChanged 表示等待写锁期间已由更新代次或不同角色接管。
var ErrIdentityChanged = errors.New("实例身份已变更")

// ErrMissingInstance 表示该运行实例不在注册表中。
var ErrMissingInstance = errors.New("实例未注册")

// IdentityObservation 是经过持久化归属核对的身份观察值。
type IdentityObservation struct {
	Role, Status, Reason string
	Version              int
	Epoch                uint64
}

// 调用方已持有注册表写锁。身份结果与对应的运行事实必须在同一临界区写入。
func (r *Registry) observedLocked(ns, serverID string, obs *IdentityObservation) (*Instance, error) {
	inst := r.lookup(ns, serverID)
	if inst == nil {
		return nil, ErrMissingInstance
	}
	if obs != nil {
		if obs.Epoch < inst.IdentityEpoch || inst.Role != "" && inst.Role != obs.Role {
			return nil, ErrIdentityChanged
		}
		inst.IdentityStatus, inst.IdentityReason = obs.Status, obs.Reason
		inst.IdentityContractVersion, inst.IdentityEpoch = obs.Version, obs.Epoch
	}
	return inst, nil
}

// CPULoadUnavailable 是 CPU / 延迟不可用哨兵（与 agent 约定一致：取不到为 -1.0）。
const CPULoadUnavailable = -1.0

// ProxyMetrics 是 bc（bungee 代理）专属负载指标（FR-34，仅展示不参与决策；bukkit 恒为零值）。
// 仅含负载计数事实（连接 / 线程 / 运行时长 / 后端可达性·延迟），不含玩家名单 / 身份（看人归③层，越界）。
type ProxyMetrics struct {
	OnlineConnections   int     // 代理在线连接数
	ThreadCount         int     // JVM 活动线程数
	UptimeMs            int64   // JVM 运行毫秒数
	BackendUp           int     // 可达后端子服数
	BackendTotal        int     // 配置的后端子服总数
	BackendAvgLatencyMs float64 // 到可达后端的平均 ping 延迟（毫秒），-1.0=无可达后端（不可用）
}

// Instance 是实例运行态条目（内存真源；标签即发现过滤维度，无 canary）。
type Instance struct {
	Namespace     string
	ServerID      string
	Role          string // bukkit / bungee
	GroupHint     string // agent 提示的大区
	ResolvedGroup string // 控制面解析回填的权威大区
	ResolvedZone  string // 控制面解析回填的权威小区（未分配为空）
	Assigned      bool   // 是否已在 zone_assignment 有归属
	Address       string // ip:port
	Version       string
	// AgentVersion 是 agent 自身构建版本（FR-86，见 ADR-0039）：agent 注册时自报，仅展示不参与决策；
	// 旧 agent 不报则空。与 Version（业务版本）语义不同，仅内存、随注册刷新、不落 DB。
	AgentVersion  string
	Capacity      int
	Weight        int
	Metadata      map[string]string
	Status        string // online / degraded / lost / offline
	PrevStatus    string // 注册或扫描变更前的状态，仅填在返回快照中，不参与展示
	LastHeartbeat time.Time
	AppliedMD5    string  // agent 已 apply 的有效配置 md5（仅展示）
	PlayerCount   int     // 仅展示，不参与决策
	TPS           float64 // 仅展示，不参与决策
	MemUsed       int64   // JVM 已用堆字节；与 PlayerCount/TPS 同列健康事实，仅展示不参与决策（FR-32）
	MemMax        int64   // JVM 最大堆字节；仅展示不参与决策（FR-32）
	CPULoad       float64 // 进程 CPU 负载[0,1]，-1.0=不可用（近似值）；仅展示不参与决策（FR-32）
	// Proxy 是该实例（仅 bungee 代理）专属负载指标，由 bc agent 上报、控制面只存的事实（FR-34）。
	// 仅 bc 填、bukkit 恒空（零值）；与上面负载字段同列，仅展示不参与决策。
	Proxy ProxyMetrics
	// Backends 是该实例（仅 bungee 代理）当前代理的后端子服 serverId 集合，由 agent 上报、控制面只存的事实（FR-36）。
	// 仅 bc 填、bukkit 恒空；供拓扑 bc→bukkit 连线消费（FR-37）。随注册/上报刷新，仅内存、不落 DB。
	Backends []string
	// Identity* 是跨系统 identity contract 的运行态一致性状态。Beacon 保留旧 agent
	// 的 legacy 状态并在实例视图中暴露，避免升级期间误拒既有节点。
	IdentityStatus          string
	IdentityReason          string
	IdentityContractVersion int
	IdentityEpoch           uint64
	RegisteredAt            time.Time
	// 只供受管节点核验本轮挂载、进程和在线人数。重注册时清空上一次人数确认。
	AttachmentID          uint64    `json:"-"`
	AttachmentBoot        string    `json:"-"`
	AttachmentIdentity    string    `json:"-"`
	PlayerCountObservedAt time.Time `json:"-"`
	// 仅记录本次失联的首次提醒时间，随心跳或重注册清零，移出注册表即释放。
	lostReminderAt time.Time
}

// clone 返回深拷贝（含 Metadata map 与 Backends 切片），供读路径在锁外安全使用。
func (i *Instance) clone() *Instance {
	c := *i
	if i.Metadata != nil {
		c.Metadata = make(map[string]string, len(i.Metadata))
		for k, v := range i.Metadata {
			c.Metadata[k] = v
		}
	}
	if i.Backends != nil {
		c.Backends = make([]string, len(i.Backends))
		copy(c.Backends, i.Backends)
	}
	return &c
}

// Filter 是实例列表/发现的标签过滤条件（空字段不过滤）。
type Filter struct {
	Namespace string
	Group     string
	Zone      string
	Role      string
	Status    string
	// Tags 是自定义元数据（metadata）键值过滤：实例 Metadata 须含全部 k=v 才命中（多 tag 取交集）；空/nil 不过滤。
	Tags map[string]string
}

// Registry 是实例注册表（内存真源），两级 map + RWMutex。
type Registry struct {
	attachmentID uint64
	mu           sync.RWMutex
	items        map[string]map[string]*Instance // namespace -> serverId -> *Instance
}

// NewRegistry 构造空注册表。
func NewRegistry() *Registry {
	return &Registry{items: map[string]map[string]*Instance{}}
}

// Register 注册或重连一个实例，写内存注册表。
// 重复 serverId 守卫：同 (ns, serverId) 已有仍新鲜（TTL 内续约）的不同 address → 返回 ErrDuplicateServerID；
// 旧条目已超 TTL（僵尸/失联）→ 允许新 address 顶替（故障换机不误杀）；同 address 重连 → 幂等覆盖。
// 返回注册后实例的快照。
func (r *Registry) Register(in *Instance, ttl time.Duration, now time.Time) (*Instance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	nsMap := r.items[in.Namespace]
	if nsMap == nil {
		nsMap = map[string]*Instance{}
		r.items[in.Namespace] = nsMap
	}
	existing := nsMap[in.ServerID]
	if existing != nil && in.IdentityEpoch != 0 && in.IdentityEpoch < existing.IdentityEpoch {
		return nil, ErrIdentityChanged
	}
	if existing != nil && existing.Address != in.Address && now.Sub(existing.LastHeartbeat) <= ttl {
		return nil, ErrDuplicateServerID
	}

	inst := in.clone()
	r.attachmentID++
	inst.AttachmentID = r.attachmentID
	inst.PlayerCountObservedAt = time.Time{}
	inst.PrevStatus = ""
	inst.markOnline(now)
	if existing != nil && existing.Address == in.Address {
		inst.RegisteredAt = existing.RegisteredAt // 同址重连保留注册时间
	} else {
		inst.RegisteredAt = now
	}
	nsMap[in.ServerID] = inst
	saved := inst.clone()
	if existing != nil {
		saved.PrevStatus = existing.Status
	}
	return saved, nil
}

// markOnline 仅由注册或心跳调用。扫描不能结束本次失联。
func (i *Instance) markOnline(now time.Time) {
	i.LastHeartbeat = now
	i.Status = StatusOnline
	i.lostReminderAt = time.Time{}
}

// Heartbeat 刷新心跳并置 online；未注册返回 false。
func (r *Registry) Heartbeat(ns, serverID string, now time.Time) bool {
	_, ok := r.HeartbeatWithPreviousStatus(ns, serverID, now)
	return ok
}

// HeartbeatWithPreviousStatus 同一写锁内取得旧状态并续约，避免并发扫描或重复心跳漏报、重复报告恢复。
func (r *Registry) HeartbeatWithPreviousStatus(ns, serverID string, now time.Time) (string, bool) {
	prev, err := r.HeartbeatObserved(ns, serverID, now, nil)
	return prev, err == nil
}

// HeartbeatObserved 在续约瞬间重验当前身份。
func (r *Registry) HeartbeatObserved(ns, serverID string, now time.Time, obs *IdentityObservation) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	inst, err := r.observedLocked(ns, serverID, obs)
	if err != nil {
		return "", err
	}
	prev := inst.Status
	inst.markOnline(now)
	return prev, nil
}

// noteLostReminder 只为仍属同次失联的实例记下实际分发时间，不能让等待投递的旧快照污染新一轮。
func (r *Registry) noteLostReminder(snapshot *Instance, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	inst := r.lookup(snapshot.Namespace, snapshot.ServerID)
	if inst != nil && inst.Status == StatusLost && inst.LastHeartbeat.Equal(snapshot.LastHeartbeat) {
		inst.lostReminderAt = at
	}
}

// RecordIdentityMismatch 只更新核对结论，不采纳被拒绝的版本、代次或健康状态。
func (r *Registry) RecordIdentityMismatch(ns, serverID, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if inst := r.lookup(ns, serverID); inst != nil {
		inst.IdentityStatus = "mismatch"
		inst.IdentityReason = reason
	}
}

// MetricsObservation 包含一次上报的全部指标及可选代理关系。
type MetricsObservation struct {
	ConfirmedPlayerBoot string
	AppliedMD5          string
	PlayerCount         int
	TPS                 float64
	MemUsed, MemMax     int64
	CPULoad             float64
	Proxy               *ProxyMetrics
	Backends            *[]string
}

// Report 写入 agent 上报的运行指标（人数 / TPS / 内存 / CPU，均仅展示不参与决策）；未注册返回 false。
// cpuLoad 取值 [0,1]，-1.0 表示不可用（由展示层判定），控制面不做归一化。
// proxy 为 bc 专属指标（FR-34）：非 nil 时刷新 Proxy 字段（仅 bc 上报）；nil 时不动（bukkit / 旧 agent 缺键，向后兼容）。
func (r *Registry) Report(ns, serverID, appliedMD5 string, playerCount int, tps float64, memUsed, memMax int64, cpuLoad float64, proxy *ProxyMetrics) bool {
	return r.ReportObserved(ns, serverID, nil, MetricsObservation{
		AppliedMD5: appliedMD5, PlayerCount: playerCount, TPS: tps, MemUsed: memUsed, MemMax: memMax, CPULoad: cpuLoad, Proxy: proxy,
	}) == nil
}

// ReportObserved 原子更新身份、指标和代理关系。未上报的代理字段保留原值。
func (r *Registry) ReportObserved(ns, serverID string, obs *IdentityObservation, m MetricsObservation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inst, err := r.observedLocked(ns, serverID, obs)
	if err != nil {
		return err
	}
	inst.AppliedMD5, inst.PlayerCount, inst.TPS = m.AppliedMD5, m.PlayerCount, m.TPS
	inst.PlayerCountObservedAt = time.Time{}
	if m.ConfirmedPlayerBoot != "" && m.ConfirmedPlayerBoot == inst.AttachmentBoot && m.PlayerCount >= 0 {
		inst.PlayerCountObservedAt = time.Now()
	}
	inst.MemUsed, inst.MemMax, inst.CPULoad = m.MemUsed, m.MemMax, m.CPULoad
	if m.Proxy != nil {
		inst.Proxy = *m.Proxy
	}
	if m.Backends != nil {
		inst.Backends = append([]string(nil), (*m.Backends)...)
	}
	return nil
}

// SetBackends 刷新该 bc 实例当前代理的后端子服 serverId 集合（FR-36 事实，仅内存、不涉 DB IO）；未注册返回 false。
// 传 nil/空切片表示当前无后端（清空）；写入前深拷贝，与调用方入参隔离。
func (r *Registry) SetBackends(ns, serverID string, backends []string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	inst := r.lookup(ns, serverID)
	if inst == nil {
		return false
	}
	if len(backends) == 0 {
		inst.Backends = nil
		return true
	}
	cp := make([]string, len(backends))
	copy(cp, backends)
	inst.Backends = cp
	return true
}

// SetDeclaration 刷新该实例自声明的容量与自定义键值标签（FR-243，见 ADR-0086 的窄写入面）；未注册返回 false。
// 部分刷新语义：capacity 为 nil 表示请求体缺键（不刷新该项）；labels 为 nil 亦表示缺键（不刷新），
// 非 nil 即整体替换（含空 map = 清空全部标签，与缺键区分）。
// **只动** Capacity 与 Metadata 两个字段：Status / Resolved* / LastHeartbeat / Backends / 指标字段各有独立真源
// （健康扫描 / 控制面归属解析 / 心跳 / 上报），声明不得越界改写（守「不新增第二真源」，spec §3.5）。
// 锁纪律与深拷贝同 SetBackends：单锁临界区、无 DB IO，写入前拷贝与调用方入参隔离。
func (r *Registry) SetDeclaration(ns, serverID string, capacity *int, labels map[string]string) bool {
	return r.DeclareObserved(ns, serverID, nil, capacity, labels) == nil
}

// DeclareObserved 在更新标签及容量时再次核对代次。
func (r *Registry) DeclareObserved(ns, serverID string, obs *IdentityObservation, capacity *int, labels map[string]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inst, err := r.observedLocked(ns, serverID, obs)
	if err != nil {
		return err
	}
	if capacity != nil {
		inst.Capacity = *capacity
	}
	if labels != nil {
		if len(labels) == 0 {
			// 显式空集合 = 清空全部标签（与「缺键不刷新」区分），与 SetBackends 传空集清空同风格。
			inst.Metadata = nil
		} else {
			cp := make(map[string]string, len(labels))
			for k, v := range labels {
				cp[k] = v
			}
			inst.Metadata = cp
		}
	}
	return nil
}

// Offline 手动下线：从内存移除条目；不存在返回 false。
func (r *Registry) Offline(ns, serverID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	nsMap := r.items[ns]
	if nsMap == nil {
		return false
	}
	if _, ok := nsMap[serverID]; !ok {
		return false
	}
	delete(nsMap, serverID)
	return true
}

// Get 返回单实例快照；不存在返回 nil。
func (r *Registry) Get(ns, serverID string) *Instance {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inst := r.lookup(ns, serverID)
	if inst == nil {
		return nil
	}
	return inst.clone()
}

// List 按标签过滤返回实例快照切片（深拷贝，锁外安全）。
func (r *Registry) List(f Filter) []*Instance {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Instance, 0)
	for ns, nsMap := range r.items {
		if f.Namespace != "" && f.Namespace != ns {
			continue
		}
		for _, inst := range nsMap {
			if matches(inst, f) {
				out = append(out, inst.clone())
			}
		}
	}
	return out
}

// ForEach 持读锁零拷贝全表遍历注册表：对每个实例以 (namespaceCode, serverID, status) 同步回调一次，
// fn 返回 false 可提前终止遍历。与 List 的差别是不 clone 任何字段（连 Metadata / Backends 也不拷贝），
// 适合只读汇聚类调用方（如批量判定「在线」），避免为几百条结果付出深拷贝整表的 O(总实例数) 代价。
// 「哪些状态算命中」由调用方按 status 自行判断，runtime 包保持中立、不内置任何口径。
//
// 死锁约束（务必遵守）：本方法在 r.mu 读锁**持有期间**同步调用 fn，因此 fn 内部**绝不能**调用 Registry 的
// 任何方法（Get / List / Heartbeat / Offline / StatusCounts / 甚至本方法自身）——RWMutex 不可重入，任何
// 重入都会死锁。fn 内只应做纯内存写入（如聚合到局部 map / slice），也不得持有指向内部 *Instance 的指针到锁外，
// 故本方法只向回调传 serverID / status 两个标量、不透出内部指针。
func (r *Registry) ForEach(fn func(namespaceCode, serverID, status string) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for ns, nsMap := range r.items {
		for _, inst := range nsMap {
			if !fn(ns, inst.ServerID, inst.Status) {
				return
			}
		}
	}
}

// TopologyView 是拓扑组装所需的实例窄投影：只带 Build 真正消费的字段，
// **不含 Metadata / 各类负载指标**（那些是 List 深拷贝里最贵的部分）。
//
// Backends 仍是切片，故投影时单独拷一份——它是拓扑连边的唯一依据，
// 不能让调用方在锁外持有注册表内部切片。
type TopologyView struct {
	IdentityStatus string
	ServerID       string
	Role           string
	ResolvedGroup  string
	ResolvedZone   string
	Status         string
	Address        string
	Backends       []string
}

// ForEachTopology 持读锁遍历某 namespace（空串=全部）的实例，逐个投影为 TopologyView 交给 fn，
// fn 返回 false 可提前终止。**不拷贝 Metadata**：这是它与 List 的关键差别——拓扑组装不需要元数据，
// 而 List 会为每个命中实例深拷贝一次 Metadata map（1000 台规模下实测占 Build 总开销的大头）。
//
// 死锁约束与 ForEach 相同（务必遵守）：本方法在 r.mu 读锁**持有期间**同步调用 fn，
// fn 内部绝不能调用 Registry 的任何方法（RWMutex 不可重入），也不得把 TopologyView.Backends
// 之外的引用带出锁外。Backends 已在本方法内拷贝，可安全在锁外使用。
func (r *Registry) ForEachTopology(namespace string, fn func(TopologyView) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for ns, nsMap := range r.items {
		if namespace != "" && namespace != ns {
			continue
		}
		for _, inst := range nsMap {
			view := TopologyView{
				IdentityStatus: inst.IdentityStatus,
				ServerID:       inst.ServerID,
				Role:           inst.Role,
				ResolvedGroup:  inst.ResolvedGroup,
				ResolvedZone:   inst.ResolvedZone,
				Status:         inst.Status,
				Address:        inst.Address,
			}
			if len(inst.Backends) > 0 {
				view.Backends = make([]string, len(inst.Backends))
				copy(view.Backends, inst.Backends)
			}
			if !fn(view) {
				return
			}
		}
	}
}

// CountByNamespace 返回某环境下当前内存中的实例条目数（供环境删除守卫，FR-53）。
func (r *Registry) CountByNamespace(ns string) int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.items[ns])
}

// StatusCounts 返回当前内存注册表按健康状态的计数（跨全部环境汇总，仅观测，FR-82）。
// 持读锁一次遍历、锁内取计数（不深拷贝、不做 DB IO）；无某状态条目则该键缺省（不返回 0 键）。
func (r *Registry) StatusCounts() map[string]int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	counts := make(map[string]int)
	for _, nsMap := range r.items {
		for _, inst := range nsMap {
			counts[inst.Status]++
		}
	}
	return counts
}

// UpdateAssignment 改派后刷新内存实例的解析归属（实例不在线则无操作）。
func (r *Registry) UpdateAssignment(ns, serverID, group, zone string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	inst := r.lookup(ns, serverID)
	if inst == nil {
		return
	}
	inst.ResolvedGroup = group
	inst.ResolvedZone = zone
	inst.Assigned = true
}

// ClearAssignment 取消指派后回退内存实例归属（group 退回 groupHint，zone 清空）。
func (r *Registry) ClearAssignment(ns, serverID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	inst := r.lookup(ns, serverID)
	if inst == nil {
		return
	}
	inst.ResolvedGroup = inst.GroupHint
	inst.ResolvedZone = ""
	inst.Assigned = false
}

// SweepExpired 按心跳陈旧度推进健康状态机 online→degraded→lost→offline（仅降级，不删除；offline 保留）。
// 阈值须满足 degradedAfter < ttl < offlineGrace；从严到宽分档判定。
// 返回状态发生变更的实例快照（含 PrevStatus）供日志与告警判定（FR-28）。
func (r *Registry) SweepExpired(now time.Time, degradedAfter, ttl, offlineGrace time.Duration) []*Instance {
	r.mu.Lock()
	defer r.mu.Unlock()
	var changed []*Instance
	for _, nsMap := range r.items {
		for _, inst := range nsMap {
			next := healthByAge(now.Sub(inst.LastHeartbeat), degradedAfter, ttl, offlineGrace, inst.Status)
			if next != inst.Status {
				prev := inst.Status
				inst.Status = next
				snap := inst.clone()
				snap.PrevStatus = prev
				changed = append(changed, snap)
			}
		}
	}
	return changed
}

// HealthReason 返回触发当前状态的原因文案（纯函数，FR-81）：按状态选对应阈值，统一「Ns 未心跳 > <阈值名> Ns」范式。
// age 取整到秒呈现；online / 未知状态返回空串（仅展示，不参与决策，与 healthByAge 同组阈值口径一致）。
func HealthReason(age, degradedAfter, ttl, offlineGrace time.Duration, status string) string {
	ageSec := int(age.Seconds())
	switch status {
	case StatusDegraded:
		return fmt.Sprintf("%ds 未心跳 > degraded-after %ds", ageSec, int(degradedAfter.Seconds()))
	case StatusLost:
		return fmt.Sprintf("%ds 未心跳 > ttl %ds", ageSec, int(ttl.Seconds()))
	case StatusOffline:
		return fmt.Sprintf("%ds 未心跳 > offline-grace %ds", ageSec, int(offlineGrace.Seconds()))
	default:
		return ""
	}
}

// healthByAge 只推进异常程度。即便放宽阈值或时钟回拨，也须等到心跳或重注册才恢复。
func healthByAge(age, degradedAfter, ttl, offlineGrace time.Duration, current string) string {
	switch {
	case current == StatusOffline || age > offlineGrace:
		return StatusOffline
	case current == StatusLost || age > ttl:
		return StatusLost
	case age > degradedAfter:
		return StatusDegraded
	default:
		return current
	}
}

// lookup 取内部指针（调用方须持锁）。
func (r *Registry) lookup(ns, serverID string) *Instance {
	nsMap := r.items[ns]
	if nsMap == nil {
		return nil
	}
	return nsMap[serverID]
}

// matches 判断实例是否匹配过滤条件。
func matches(i *Instance, f Filter) bool {
	if f.Group != "" && f.Group != i.ResolvedGroup {
		return false
	}
	if f.Zone != "" && f.Zone != i.ResolvedZone {
		return false
	}
	if f.Role != "" && f.Role != i.Role {
		return false
	}
	if f.Status != "" && f.Status != i.Status {
		return false
	}
	// tag 全匹配：每个要求的 k=v 都须在实例元数据中存在且相等（缺键即排除）。
	for k, v := range f.Tags {
		if i.Metadata[k] != v {
			return false
		}
	}
	return true
}
