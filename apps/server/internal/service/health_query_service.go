package service

import (
	"encoding/json"
	"math"
	"sort"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/metricwindow"
)

// 查询侧工程参数（§5.2：时序 / 快照查询按时间范围并表，防无界扫描）。
const (
	// 未给 from 时默认回看窗口
	defaultQueryRangeMs = int64(3_600_000)
	// 单次查询允许的最大时间跨度（覆盖快照 30 天保留期，防按年扫日表）
	maxQueryRangeMs = int64(31*24) * 3_600_000
	// series 默认聚合桶（秒）
	defaultSeriesStepSec = 60
	// series 最小聚合桶（秒）：底层即 5s 批行，更小无意义
	minSeriesStepSec = 5
)

// healthSnapshotQuerier 是快照日表查询的窄依赖（由 repository.HealthSnapshotRepository 实现）。
// QueryRangeCold / HasArchive 供冷查询（includeArchived）并表与可用性判定（FR-152）。
type healthSnapshotQuerier interface {
	QueryRange(serverID string, pinnedNamespace uint, fromMs, toMs int64, namespaceIDs []uint) ([]model.HealthSnapshot, error)
	QueryRangeCold(serverID string, pinnedNamespace uint, fromMs, toMs int64, namespaceIDs []uint) ([]model.HealthSnapshot, error)
	HasArchive() bool
}

// metricSeriesQuerier 是指标日表查询的窄依赖（由 repository.MetricSampleV2Repository 实现）。
type metricSeriesQuerier interface {
	QueryRange(keys []repository.ServerKey, fromMs, toMs int64, namespaceIDs []uint) ([]model.MetricSampleV2, error)
	QueryRangeCold(keys []repository.ServerKey, fromMs, toMs int64, namespaceIDs []uint) ([]model.MetricSampleV2, error)
	HasArchive() bool
}

// serverScopeLookup 是 serverId → namespace 归属的窄依赖（由 repository.ServerScopeRepository 实现）。
// 覆盖资产表全部生命周期：归档 / 墓碑服务器已从实时健康视图摘除，但其保留期内的历史指标
// 仍属于生前 namespace 的观测范围——只靠健康视图求交集会把整批查询误拒。
type serverScopeLookup interface {
	ServerNamespaces(serverID string) ([]uint, error)
}

// HealthQueryService 提供健康与指标的管理面只读查询（FR-147，见 §5.2）：
// 实时读走内存（healthview + metricwindow），回放读走日表（快照 / 指标，缺表跳过、严禁隐式建表）。
type HealthQueryService struct {
	views     *healthview.Store
	window    *metricwindow.Store
	snapshots healthSnapshotQuerier
	series    metricSeriesQuerier
	assets    serverScopeLookup
	now       func() time.Time
}

// HealthQueryOption 是查询服务的可选装配项。
type HealthQueryOption func(*HealthQueryService)

// WithServerScopeLookup 注入资产表 serverId → namespace 归属查询（生产装配必传）。
func WithServerScopeLookup(lookup serverScopeLookup) HealthQueryOption {
	return func(s *HealthQueryService) {
		s.assets = lookup
	}
}

// NewHealthQueryService 构造查询服务。
func NewHealthQueryService(views *healthview.Store, window *metricwindow.Store,
	snapshots healthSnapshotQuerier, series metricSeriesQuerier, opts ...HealthQueryOption) *HealthQueryService {
	svc := &HealthQueryService{
		views: views, window: window, snapshots: snapshots, series: series,
		now: func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(svc)
	}
	return svc
}

// HealthItemView 是健康视图列表项（json 形状对齐 contracts HealthItem）。
type HealthItemView struct {
	ServerID    string   `json:"serverId"`
	NamespaceID uint     `json:"namespaceId"`
	Kind        string   `json:"kind"`
	ZoneName    *string  `json:"zoneName"`
	Score       int      `json:"score"`
	Level       string   `json:"level"`
	Schedulable bool     `json:"schedulable"`
	Reasons     []string `json:"reasons"`
	SampledAtMs int64    `json:"sampledAtMs"`
}

// HealthDetailView 是单服健康详情（json 形状对齐 contracts HealthDetail：列表项 + 因子分解 + 权重版本）。
type HealthDetailView struct {
	HealthItemView
	Factors    []HealthFactorView `json:"factors"`
	WeightsRev int                `json:"weightsRev"`
}

// ListHealthParams 是健康列表的筛选 / 分页参数（参数名对齐 devmock：namespaceId/zone/level/schedulable/keyword）。
type ListHealthParams struct {
	NamespaceID  uint // 0 = 不筛
	NamespaceIDs []uint
	Scoped       bool
	Zone         string
	Level        string
	Schedulable  *bool
	Keyword      string // serverId 子串匹配
	Page         int
	PageSize     int
}

// filterHealth 内存实时列出全部命中视图（筛选 + 稳定排序，不分页）。
func (s *HealthQueryService) filterHealth(p ListHealthParams) []HealthItemView {
	views := s.views.List()
	sort.Slice(views, func(i, j int) bool {
		if views[i].NamespaceID != views[j].NamespaceID {
			return views[i].NamespaceID < views[j].NamespaceID
		}
		return views[i].ServerID < views[j].ServerID
	})
	filtered := make([]HealthItemView, 0, len(views))
	for i := range views {
		if !matchHealthFilter(&views[i], p) {
			continue
		}
		filtered = append(filtered, healthItemOf(&views[i]))
	}
	return filtered
}

// ListHealthAll 内存实时列出全部命中视图；仅供进程内复合查询在分页前下推，不暴露给 HTTP 分页接口。
func (s *HealthQueryService) ListHealthAll(p ListHealthParams) []HealthItemView {
	return s.filterHealth(p)
}

// ListHealth 内存实时列出健康视图（筛选 + 稳定排序 + 分页），返回当页与总数。
func (s *HealthQueryService) ListHealth(p ListHealthParams) ([]HealthItemView, int, error) {
	filtered := s.filterHealth(p)
	total := len(filtered)
	start := pageOffset(p.Page, p.PageSize)
	if start >= total {
		return []HealthItemView{}, total, nil
	}
	end := start + pageSize(p.PageSize)
	if end > total {
		end = total
	}
	return filtered[start:end], total, nil
}

// matchHealthFilter 判断单视图是否命中筛选条件。
func matchHealthFilter(v *healthview.View, p ListHealthParams) bool {
	if p.Scoped && !namespaceInScope(v.NamespaceID, p.NamespaceIDs) {
		return false
	}
	if !p.Scoped && p.NamespaceID != 0 && v.NamespaceID != p.NamespaceID {
		return false
	}
	if p.Zone != "" && v.ZoneName != p.Zone {
		return false
	}
	if p.Level != "" && v.Level != p.Level {
		return false
	}
	if p.Schedulable != nil && v.Schedulable != *p.Schedulable {
		return false
	}
	if p.Keyword != "" && !containsFold(v.ServerID, p.Keyword) {
		return false
	}
	return true
}

func namespaceInScope(namespaceID uint, ids []uint) bool {
	for _, id := range ids {
		if id == namespaceID {
			return true
		}
	}
	return false
}

// HealthDetail 取单服健康详情（含因子分解与权重版本）。serverId 跨 namespace 重名时取 namespaceId 最小者；
// 无视图（不在册）回 404。
func (s *HealthQueryService) HealthDetail(serverID string) (*HealthDetailView, error) {
	return s.HealthDetailInScope(serverID, ObservationScope{All: true})
}

// HealthDetailInScope 读取范围内的单服健康详情；serverId 仅 namespace 内唯一，
// 必须先按范围候选再选确定性命中，不能让范围外同名服遮蔽范围内详情。
func (s *HealthQueryService) HealthDetailInScope(serverID string, scope ObservationScope) (*HealthDetailView, error) {
	if serverID == "" {
		return nil, apperr.ErrInvalidParam
	}
	// 复合字面量（FR-287）：pinned 只命中该 namespace 的注册视图；
	// 裸 serverId 维持范围候选 + 最低 namespace 确定性命中。
	key, err := ParseServerKey(serverID)
	if err != nil {
		return nil, err
	}
	var hit *healthview.View
	views := s.views.List()
	for i := range views {
		if views[i].ServerID != key.ServerID || !scope.Contains(views[i].NamespaceID) {
			continue
		}
		if key.Pinned && views[i].NamespaceID != key.NamespaceID {
			continue
		}
		if hit == nil || views[i].NamespaceID < hit.NamespaceID {
			hit = &views[i]
		}
	}
	if hit == nil {
		return nil, apperr.ErrInstanceNotFound
	}
	return &HealthDetailView{
		HealthItemView: healthItemOf(hit),
		Factors:        factorViewsOf(hit.Factors),
		WeightsRev:     hit.WeightsRev,
	}, nil
}

// HealthSnapshotPointView 是快照回放点（json 形状对齐 contracts HealthSnapshotPoint）。
type HealthSnapshotPointView struct {
	TsMs        int64    `json:"tsMs"`
	Score       int      `json:"score"`
	Level       string   `json:"level"`
	Schedulable bool     `json:"schedulable"`
	Reasons     []string `json:"reasons"`
	WeightsRev  int      `json:"weightsRev"`
}

// scopeNamespaceFilter 把观测范围转成日表查询的 namespace 过滤集合：
// All 返回 nil（全量可见不过滤）；scoped 透传冻结集合。serverId 只在 namespace 内唯一，
// 裸 serverId 的日表查询必须带此过滤，否则跨 namespace 同名服（在册或归档）数据混读。
func scopeNamespaceFilter(scope ObservationScope) []uint {
	if scope.All {
		return nil
	}
	return scope.NamespaceIDs
}

// HealthSnapshots 查健康快照回放（serverId 必填；from/to 缺省为最近 1 小时；跨日并表、缺表跳过）。
// includeArchived 时跨热 / 冷并表（FR-152）：归档不可达即 503（绝不静默只返回热库），否则按 (server_id, ts_ms) 去重并表。
func (s *HealthQueryService) HealthSnapshots(serverID string, fromMs, toMs int64, includeArchived bool) ([]HealthSnapshotPointView, error) {
	key, err := ParseServerKey(serverID)
	if err != nil {
		return nil, err
	}
	fromMs, toMs, err = s.normalizeQueryRange(fromMs, toMs)
	if err != nil {
		return nil, err
	}
	rows, err := s.snapshotRows(key, fromMs, toMs, includeArchived, nil)
	if err != nil {
		return nil, err
	}
	points := make([]HealthSnapshotPointView, 0, len(rows))
	for i := range rows {
		points = append(points, snapshotPointOf(&rows[i]))
	}
	return points, nil
}

// healthSnapshotsScoped 与 HealthSnapshots 同构但带 namespace 过滤（范围化读取专用）。
func (s *HealthQueryService) healthSnapshotsScoped(serverID string, fromMs, toMs int64, includeArchived bool, namespaceIDs []uint) ([]HealthSnapshotPointView, error) {
	key, err := ParseServerKey(serverID)
	if err != nil {
		return nil, err
	}
	fromMs, toMs, err = s.normalizeQueryRange(fromMs, toMs)
	if err != nil {
		return nil, err
	}
	rows, err := s.snapshotRows(key, fromMs, toMs, includeArchived, namespaceIDs)
	if err != nil {
		return nil, err
	}
	points := make([]HealthSnapshotPointView, 0, len(rows))
	for i := range rows {
		points = append(points, snapshotPointOf(&rows[i]))
	}
	return points, nil
}

// snapshotRows 按 includeArchived 决定走热库或跨热 / 冷并表（冷查询归档不可达即 503）。
func (s *HealthQueryService) snapshotRows(key repository.ServerKey, fromMs, toMs int64, includeArchived bool, namespaceIDs []uint) ([]model.HealthSnapshot, error) {
	pinned := uint(0)
	if key.Pinned {
		pinned = key.NamespaceID
	}
	if !includeArchived {
		return s.snapshots.QueryRange(key.ServerID, pinned, fromMs, toMs, namespaceIDs)
	}
	if !s.snapshots.HasArchive() {
		return nil, apperr.ErrArchiveUnavailable
	}
	return s.snapshots.QueryRangeCold(key.ServerID, pinned, fromMs, toMs, namespaceIDs)
}

// MetricsKindCountView 是分角色实例计数（total 在册 / online 活性正常即非 lost）。
type MetricsKindCountView struct {
	Total  int `json:"total"`
	Online int `json:"online"`
}

// MetricsByKindView 是 proxy / backend 两角色计数。
type MetricsByKindView struct {
	Proxy   MetricsKindCountView `json:"proxy"`
	Backend MetricsKindCountView `json:"backend"`
}

// LevelDistributionView 是健康等级分布。
type LevelDistributionView struct {
	Healthy   int `json:"healthy"`
	Degraded  int `json:"degraded"`
	Unhealthy int `json:"unhealthy"`
}

// SchedulableCountView 是可调度计数。
type SchedulableCountView struct {
	Yes int `json:"yes"`
	No  int `json:"no"`
}

// MetricsSummaryView 是集群聚合概览（json 形状对齐 contracts MetricsSummary）。
type MetricsSummaryView struct {
	GeneratedAt       time.Time             `json:"generatedAt"`
	ByKind            MetricsByKindView     `json:"byKind"`
	PlayersOnline     int                   `json:"playersOnline"`
	AvgTps            float64               `json:"avgTps"`
	AvgCPUPct         float64               `json:"avgCpuPct"`
	LevelDistribution LevelDistributionView `json:"levelDistribution"`
	Schedulable       SchedulableCountView  `json:"schedulable"`
}

// MetricsSummary 内存实时聚合集群概览：计数走健康视图，均值走 60s 指标窗口最新批。
func (s *HealthQueryService) MetricsSummary() MetricsSummaryView {
	return s.MetricsSummaryInScope(ObservationScope{All: true})
}

// HealthSnapshotsInScope 在读取日表前验证目标 server 位于冻结范围。
func (s *HealthQueryService) HealthSnapshotsInScope(serverID string, scope ObservationScope, fromMs, toMs int64, includeArchived bool) ([]HealthSnapshotPointView, error) {
	key, err := ParseServerKey(serverID)
	if err != nil {
		return nil, err
	}
	if key.Pinned && !scope.Contains(key.NamespaceID) {
		return nil, apperr.ErrInstanceNotFound
	}
	if !s.serverInScope(key.ServerID, scope) {
		return nil, apperr.ErrInstanceNotFound
	}
	return s.healthSnapshotsScoped(serverID, fromMs, toMs, includeArchived, scopeNamespaceFilter(scope))
}

// MetricsSummaryInScope 在内存事实聚合前应用冻结的 namespace 集合。
func (s *HealthQueryService) MetricsSummaryInScope(scope ObservationScope) MetricsSummaryView {
	out := MetricsSummaryView{GeneratedAt: s.now()}
	views := s.views.List()
	var tpsSum, cpuSum float64
	var tpsN, cpuN int
	for i := range views {
		v := &views[i]
		if !scope.Contains(v.NamespaceID) {
			continue
		}
		online := !containsReason(v.Reasons, healthview.ReasonLost)
		countKind(&out.ByKind, v.Kind, online)
		countLevel(&out.LevelDistribution, v.Level)
		if v.Schedulable {
			out.Schedulable.Yes++
		} else {
			out.Schedulable.No++
		}
		if !online {
			continue
		}
		if v.Kind == model.ServerKindBackend {
			out.PlayersOnline += v.OnlineCount
		}
		latest, ok := s.window.Latest(v.NamespaceID, v.ServerID)
		if !ok {
			continue
		}
		if v.Kind == model.ServerKindBackend {
			tpsSum += latest.TPSAvg
			tpsN++
		}
		if latest.CPUPctAvg >= 0 {
			cpuSum += latest.CPUPctAvg
			cpuN++
		}
	}
	if tpsN > 0 {
		out.AvgTps = roundTo1(tpsSum / float64(tpsN))
	}
	if cpuN > 0 {
		out.AvgCPUPct = roundTo1(cpuSum / float64(cpuN))
	}
	return out
}

// MetricsSeriesPointView 是时序点（json 形状对齐 contracts MetricsSeriesPoint）。
type MetricsSeriesPointView struct {
	TsMs         int64   `json:"tsMs"`
	CPUPctAvg    float64 `json:"cpuPctAvg"`
	CPUPctMax    float64 `json:"cpuPctMax"`
	MemUsedMbAvg float64 `json:"memUsedMbAvg"`
	TPSAvg       float64 `json:"tpsAvg"`
	TPSMin       float64 `json:"tpsMin"`
	OnlineAvg    int     `json:"onlineAvg"`
	OnlineMax    int     `json:"onlineMax"`
}

// MetricsSeriesEntryView 是单服时序。
type MetricsSeriesEntryView struct {
	ServerID string                   `json:"serverId"`
	Points   []MetricsSeriesPointView `json:"points"`
}

// MetricsSeriesView 是时序响应（json 形状对齐 contracts MetricsSeriesResponse）。
type MetricsSeriesView struct {
	StepSec int                      `json:"stepSec"`
	Series  []MetricsSeriesEntryView `json:"series"`
}

// MetricsSeriesParams 是时序查询参数。
type MetricsSeriesParams struct {
	ServerIDs       []string // 必填（禁全量扫）
	FromMs          int64    // 0 = 缺省（to − 1h）
	ToMs            int64    // 0 = 缺省（now）
	StepSec         int      // 0 = 缺省 60；下限 5
	IncludeArchived bool     // true 时跨热 / 冷并表（FR-152）
	// namespaceIDs 是观测范围透传的日表过滤（nil = 不过滤）：
	// serverId 只在 namespace 内唯一，裸 serverId 不加此过滤会混读跨 namespace 同名服数据。
	namespaceIDs []uint
}

// MetricsSeries 查单服 / 多服指标时序：日表跨日并表 + 按 step 服务端桶聚合（avg/max/min）。
func (s *HealthQueryService) MetricsSeries(p MetricsSeriesParams) (*MetricsSeriesView, error) {
	if len(p.ServerIDs) == 0 {
		return nil, apperr.ErrInvalidParam
	}
	fromMs, toMs, err := s.normalizeQueryRange(p.FromMs, p.ToMs)
	if err != nil {
		return nil, err
	}
	stepSec := p.StepSec
	if stepSec <= 0 {
		stepSec = defaultSeriesStepSec
	}
	if stepSec < minSeriesStepSec {
		stepSec = minSeriesStepSec
	}
	keys, err := ParseServerKeys(p.ServerIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.seriesRows(keys, fromMs, toMs, p.IncludeArchived, p.namespaceIDs)
	if err != nil {
		return nil, err
	}
	out := &MetricsSeriesView{StepSec: stepSec, Series: make([]MetricsSeriesEntryView, 0, len(p.ServerIDs))}
	// 逐键收集：pinned 键只取 (namespace_id, server_id) 精确命中的行，
	// 裸键维持跨 namespace 同名服合流的既有语义；响应回显请求原始字面量。
	for i, key := range keys {
		matched := make([]model.MetricSampleV2, 0, 64)
		for j := range rows {
			if rows[j].ServerID != key.ServerID {
				continue
			}
			if key.Pinned && rows[j].NamespaceID != key.NamespaceID {
				continue
			}
			matched = append(matched, rows[j])
		}
		out.Series = append(out.Series, MetricsSeriesEntryView{
			ServerID: p.ServerIDs[i],
			Points:   aggregateSeriesPoints(matched, fromMs, int64(stepSec)*1000),
		})
	}
	return out, nil
}

// MetricsSeriesInScope 在读取指标日表前验证每个目标 server 位于冻结范围。
func (s *HealthQueryService) MetricsSeriesInScope(p MetricsSeriesParams, scope ObservationScope) (*MetricsSeriesView, error) {
	keys, err := ParseServerKeys(p.ServerIDs)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		// pinned 键除既有在册/资产归属校验外，还要求 pinned namespace 本身落在范围内——
		// 否则裸语义校验通过（同名他服在册）会把范围外的 pinned 目标放进来。
		if key.Pinned && !scope.Contains(key.NamespaceID) {
			return nil, apperr.ErrInstanceNotFound
		}
		if !s.serverInScope(key.ServerID, scope) {
			return nil, apperr.ErrInstanceNotFound
		}
	}
	p.namespaceIDs = scopeNamespaceFilter(scope)
	return s.MetricsSeries(p)
}

func (s *HealthQueryService) serverInScope(serverID string, scope ObservationScope) bool {
	if scope.All {
		return true
	}
	for _, view := range s.views.List() {
		if view.ServerID == serverID && scope.Contains(view.NamespaceID) {
			return true
		}
	}
	// 实时健康视图只含在册服：归档 / 墓碑服务器已摘除，但其保留期内的历史指标仍可回放。
	// 按资产表（全生命周期）判定归属 namespace 是否落在范围内；查库失败按不在范围处理（不外放）。
	if s.assets != nil {
		namespaces, err := s.assets.ServerNamespaces(serverID)
		if err == nil {
			for _, ns := range namespaces {
				if scope.Contains(ns) {
					return true
				}
			}
		}
	}
	return false
}

// seriesRows 按 includeArchived 决定走热库或跨热 / 冷并表（冷查询归档不可达即 503）。
func (s *HealthQueryService) seriesRows(keys []repository.ServerKey, fromMs, toMs int64, includeArchived bool, namespaceIDs []uint) ([]model.MetricSampleV2, error) {
	if !includeArchived {
		return s.series.QueryRange(keys, fromMs, toMs, namespaceIDs)
	}
	if !s.series.HasArchive() {
		return nil, apperr.ErrArchiveUnavailable
	}
	return s.series.QueryRangeCold(keys, fromMs, toMs, namespaceIDs)
}

// normalizeQueryRange 归一化查询时间范围：to 缺省 now、from 缺省 to−1h；
// from>to 或跨度超上限（31 天，防按年扫日表）回参数错误。
func (s *HealthQueryService) normalizeQueryRange(fromMs, toMs int64) (int64, int64, error) {
	if toMs <= 0 {
		toMs = s.now().UnixMilli()
	}
	if fromMs <= 0 {
		fromMs = toMs - defaultQueryRangeMs
	}
	if fromMs > toMs || toMs-fromMs > maxQueryRangeMs {
		return 0, 0, apperr.ErrInvalidParam
	}
	return fromMs, toMs, nil
}

// seriesBucket 是聚合中的单桶累加器。
type seriesBucket struct {
	cpuSum, cpuMax, memSum, tpsSum, tpsMin float64
	onlineSum, onlineMax                   int
	cpuN, n                                int
}

// aggregateSeriesPoints 把单服 5s 聚合行按 step 桶聚合为时序点（纯函数）：
// avg 列取桶内均值（cpu 剔除 <0 毛刺批）、max 列取桶内最大、tpsMin 取桶内最小；桶按 tsMs 升序输出。
func aggregateSeriesPoints(rows []model.MetricSampleV2, fromMs, stepMs int64) []MetricsSeriesPointView {
	if len(rows) == 0 {
		return []MetricsSeriesPointView{}
	}
	buckets := make(map[int64]*seriesBucket)
	for i := range rows {
		r := &rows[i]
		ts := fromMs + (r.BucketStartMs-fromMs)/stepMs*stepMs
		b := buckets[ts]
		if b == nil {
			b = &seriesBucket{tpsMin: math.MaxFloat64}
			buckets[ts] = b
		}
		if r.CPUPctAvg >= 0 {
			b.cpuSum += r.CPUPctAvg
			b.cpuN++
		}
		if r.CPUPctMax > b.cpuMax {
			b.cpuMax = r.CPUPctMax
		}
		b.memSum += r.MemUsedMbAvg
		b.tpsSum += r.TPSAvg
		if r.TPSMin < b.tpsMin {
			b.tpsMin = r.TPSMin
		}
		b.onlineSum += r.OnlineAvg
		if r.OnlineMax > b.onlineMax {
			b.onlineMax = r.OnlineMax
		}
		b.n++
	}
	keys := make([]int64, 0, len(buckets))
	for ts := range buckets {
		keys = append(keys, ts)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	points := make([]MetricsSeriesPointView, 0, len(keys))
	for _, ts := range keys {
		b := buckets[ts]
		point := MetricsSeriesPointView{
			TsMs:         ts,
			CPUPctMax:    roundTo1(b.cpuMax),
			MemUsedMbAvg: roundTo1(b.memSum / float64(b.n)),
			TPSAvg:       roundTo1(b.tpsSum / float64(b.n)),
			TPSMin:       roundTo1(b.tpsMin),
			OnlineAvg:    int(math.Round(float64(b.onlineSum) / float64(b.n))),
			OnlineMax:    b.onlineMax,
		}
		if b.cpuN > 0 {
			point.CPUPctAvg = roundTo1(b.cpuSum / float64(b.cpuN))
		}
		points = append(points, point)
	}
	return points
}

// healthItemOf 把内存视图转为列表项（reasons 恒非 nil，zoneName 未分配为 null）。
func healthItemOf(v *healthview.View) HealthItemView {
	item := HealthItemView{
		ServerID: v.ServerID, NamespaceID: v.NamespaceID, Kind: v.Kind,
		Score: v.Score, Level: v.Level, Schedulable: v.Schedulable,
		Reasons: v.Reasons, SampledAtMs: v.ComputedAtMs,
	}
	if item.Reasons == nil {
		item.Reasons = []string{}
	}
	if v.ZoneName != "" {
		zone := v.ZoneName
		item.ZoneName = &zone
	}
	return item
}

// snapshotPointOf 把快照行转为回放点（reasons json 解析失败按空数组，行不因此丢弃）。
func snapshotPointOf(row *model.HealthSnapshot) HealthSnapshotPointView {
	reasons := []string{}
	_ = json.Unmarshal([]byte(row.Reasons), &reasons)
	if reasons == nil {
		reasons = []string{}
	}
	return HealthSnapshotPointView{
		TsMs: row.TsMs, Score: row.Score, Level: row.Level,
		Schedulable: row.Schedulable, Reasons: reasons, WeightsRev: row.WeightsRev,
	}
}

// countKind 按角色累计在册 / 在线计数。
func countKind(byKind *MetricsByKindView, kind string, online bool) {
	target := &byKind.Backend
	if kind == model.ServerKindProxy {
		target = &byKind.Proxy
	}
	target.Total++
	if online {
		target.Online++
	}
}

// countLevel 按等级累计分布。
func countLevel(dist *LevelDistributionView, level string) {
	switch level {
	case healthview.LevelHealthy:
		dist.Healthy++
	case healthview.LevelDegraded:
		dist.Degraded++
	default:
		dist.Unhealthy++
	}
}

// roundTo1 保留 1 位小数（响应稳定可读）。
func roundTo1(x float64) float64 {
	return math.Round(x*10) / 10
}

// containsFold 判断 s 是否含子串 sub（不区分大小写，serverId 关键字筛选用）。
func containsFold(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	lower := func(b byte) byte {
		if b >= 'A' && b <= 'Z' {
			return b + 'a' - 'A'
		}
		return b
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := 0; j < len(sub); j++ {
			if lower(s[i+j]) != lower(sub[j]) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
