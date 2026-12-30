package service

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"regexp"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
)

// schedTestIdentity 是决策单测的固定请求方身份。
func schedTestIdentity() agentauth.Identity {
	return agentauth.Identity{NamespaceID: 1, Namespace: "prod", ServerID: "req-1", Kind: "backend"}
}

func TestDecideAmbiguousZoneCodeRequiresID(t *testing.T) {
	store := healthview.NewStore()
	first := backendView("game-1", "area-1", 55, 0, 20)
	second := backendView("game-2", "area-1", 100, 0, 20)
	second.ZoneID = 14
	foreign := backendView("game-other", "area-1", 100, 0, 20)
	foreign.NamespaceID = 2
	unassigned := backendView("game-stale", "area-1", 100, 0, 20)
	unassigned.ZoneID = 0
	store.ReplaceAll([]healthview.View{first, second, foreign, unassigned})
	svc := newSchedServiceForTest(store, 1)
	id := schedTestIdentity()
	if _, err := svc.Decide(id, "area-1", "", ""); !errors.Is(err, apperr.ErrSchedZoneNotFound) {
		t.Fatalf("同一空间的重复代码应拒绝：%v", err)
	}
	if zones := svc.Candidates(id).Zones; len(zones) != 0 {
		t.Fatalf("降级快照不能合并不同小区：%+v", zones)
	}
	target := SchedTarget{Scope: SchedScopeZone, ZoneID: &first.ZoneID}
	outcome, err := svc.DecideTarget(id, target, "", "", nil)
	if err != nil || outcome.ChosenServerID != first.ServerID || outcome.CandidateCount != 1 || outcome.ZoneName != "id:13" {
		t.Fatalf("按编号只能选中目标小区且遵守空间边界：%+v err=%v", outcome, err)
	}
	if _, err := svc.DecideTarget(id, target, "", "", []map[string]string{{"game": "mainline"}}); !errors.Is(err, apperr.ErrSchedAdmissionUnavailable) {
		t.Fatalf("编号寻址不能跳过准入检查：%v", err)
	}
	second.Schedulable = false
	store.ReplaceAll([]healthview.View{first, second, foreign})
	if zones := svc.Candidates(id).Zones; len(zones) != 0 {
		t.Fatalf("候选下线不能消除小区歧义：%+v", zones)
	}
	store.ReplaceAll([]healthview.View{first, foreign, unassigned})
	outcome, err = svc.Decide(id, "area-1", "", "")
	if err != nil || outcome.ChosenServerID != first.ServerID || outcome.CandidateCount != 1 {
		t.Fatalf("原有代码在本空间唯一时应正常工作：%+v err=%v", outcome, err)
	}
}

// 同代码小区即使没有可选服，仍须能从决策记录还原每次请求的目标。
func TestZoneIDDecisionAudit(t *testing.T) {
	store := healthview.NewStore()
	first := excludedView("game-a", "area-1", healthview.ReasonDraining)
	second := excludedView("game-b", "area-1", healthview.ReasonDraining)
	second.ZoneID = 14
	store.ReplaceAll([]healthview.View{first, second})
	svc := newSchedServiceForTest(store, 1)
	sink := &fakeSchedEnqueuer{}
	svc.SetDecisionEnqueuer(sink)
	for _, zoneID := range []uint{first.ZoneID, second.ZoneID} {
		target := SchedTarget{Scope: SchedScopeZone, ZoneID: &zoneID}
		out, err := svc.DecideTarget(schedTestIdentity(), target, "", "", nil)
		if err != nil || out.FailReason != SchedFailNoCandidate {
			t.Fatalf("排空小区应无候选，得到 %+v %v", out, err)
		}
	}
	if len(sink.rows) != 2 || sink.rows[0].ZoneName != "id:13" || sink.rows[1].ZoneName != "id:14" {
		t.Fatalf("按编号调度的记录未保留请求目标，得到 %+v", sink.rows)
	}
}

// newSchedServiceForTest 构造注入固定随机种子与步进时钟的决策服务（同种子结果可复现）。
// 每次 now() 前进 1ms，DurationMs 可确定断言。
func newSchedServiceForTest(store *healthview.Store, seed uint64) *SchedulingV2Service {
	svc := NewSchedulingV2Service(store, rand.New(rand.NewPCG(seed, seed)))
	base := time.UnixMilli(1_752_000_000_000).UTC()
	tick := 0
	svc.now = func() time.Time {
		t := base.Add(time.Duration(tick) * time.Millisecond)
		tick++
		return t
	}
	return svc
}

// backendView 构造一台可调度 backend 视图。
func backendView(serverID, zone string, score, online, maxOnline int) healthview.View {
	zoneIDs := map[string]uint{"area-1": 13, "area-2": 14, "zone-b": 15}
	return healthview.View{
		NamespaceID: 1, Namespace: "prod", ServerID: serverID, Kind: "backend", ZoneID: zoneIDs[zone], ZoneCode: zone, ZoneName: zone,
		Score: score, Level: healthview.LevelHealthy, Schedulable: true,
		Reasons: []string{}, WeightsRev: 3, OnlineCount: online, MaxOnline: maxOnline,
	}
}

// excludedView 构造一台不可调度视图（携带给定原因码序列）。
func excludedView(serverID, zone string, reasons ...string) healthview.View {
	v := backendView(serverID, zone, 0, 0, 100)
	v.Schedulable = false
	v.Level = healthview.LevelUnhealthy
	v.Reasons = reasons
	return v
}

// lobbyView 构造带大厅归属的 backend 健康视图。
func lobbyView(serverID string, clusterID uint, score int, schedulable bool) healthview.View {
	v := backendView(serverID, "", score, 10, 100)
	v.LobbyClusterID = clusterID
	v.NamespaceLobbyClusterID = clusterID
	v.Schedulable = schedulable
	if !schedulable {
		v.Reasons = []string{healthview.ReasonDraining}
	}
	return v
}

// sharedPoolView 构造一台共享游戏池成员的健康视图（FR-281）。
func sharedPoolView(serverID string, poolID uint, score int, schedulable bool) healthview.View {
	v := backendView(serverID, "", score, 10, 100)
	v.SharedPoolID = poolID
	v.NamespaceSharedPoolID = poolID
	v.Schedulable = schedulable
	if !schedulable {
		v.Reasons = []string{healthview.ReasonDraining}
	}
	return v
}

// TestFR281SharedPoolCandidatesDoNotLeakIntoLobby 锁住拆池的核心保证：
// 共享游戏池成员永远不进入 lobby 候选段，反之亦然。
// 这是「玩家从 BC 进来不会被丢进游戏服」的机制级保证——两种池的成员集合必须不重叠。
func TestFR281SharedPoolCandidatesDoNotLeakIntoLobby(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		lobbyView("lobby-1", 12, 90, true),
		sharedPoolView("game-1", 34, 80, true),
	})
	svc := newSchedServiceForTest(store, 1)

	result := svc.Candidates(schedTestIdentity())
	if result.Lobby.ClusterID != 12 || len(result.Lobby.Candidates) != 1 ||
		result.Lobby.Candidates[0].ServerID != "lobby-1" {
		t.Fatalf("lobby 段只应含入口大厅成员，实际 %+v", result.Lobby)
	}
	if result.Shared.PoolID != 34 || !result.Shared.Ready || len(result.Shared.Candidates) != 1 ||
		result.Shared.Candidates[0].ServerID != "game-1" {
		t.Fatalf("shared 段只应含共享游戏池成员，实际 %+v", result.Shared)
	}
}

// TestFR281SharedPoolScopeRejectsZone 大厅档与共享池档都不接受非空 zone。
func TestFR281SharedPoolScopeRejectsZone(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{sharedPoolView("game-1", 34, 80, true)})
	svc := newSchedServiceForTest(store, 1)

	if _, err := svc.DecideScoped(schedTestIdentity(), SchedScopeSharedPool, "", "", ""); err != nil {
		t.Fatalf("共享池档空 zone 应放行，实际 %v", err)
	}
	if _, err := svc.DecideScoped(schedTestIdentity(), SchedScopeSharedPool, "area-1", "", ""); err == nil {
		t.Fatal("共享池档带非空 zone 必须 400")
	}
}

// TestFR281DecideSharedPoolPicksPoolMemberOnly 共享池档选中者必须来自共享池，不得落到小区或大厅成员。
func TestFR281DecideSharedPoolPicksPoolMemberOnly(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		lobbyView("lobby-1", 12, 99, true),
		sharedPoolView("game-1", 34, 80, true),
		sharedPoolView("game-2", 34, 85, true),
	})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.DecideScoped(schedTestIdentity(), SchedScopeSharedPool, "", "", "")
	if err != nil {
		t.Fatalf("共享池决策不应出错: %v", err)
	}
	if out.ChosenServerID != "game-2" {
		t.Fatalf("应按池内最高分选中 game-2，实际 %s", out.ChosenServerID)
	}
}

// TestDecideHighestScoreWins 分数最高者胜；候选数 / 排除数 / traceId / 耗时字段齐全。
func TestDecideHighestScoreWins(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		backendView("s-low", "area-1", 60, 10, 100),
		backendView("s-high", "area-1", 95, 50, 100),
		backendView("s-mid", "area-1", 80, 5, 100),
	})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.Decide(schedTestIdentity(), "area-1", "lobby-transfer", "Lodestone")
	if err != nil {
		t.Fatalf("决策不应出错: %v", err)
	}
	if out.ChosenServerID != "s-high" || out.ChosenScore != 95 {
		t.Fatalf("应选最高分 s-high(95)，实际 %s(%d)", out.ChosenServerID, out.ChosenScore)
	}
	if out.CandidateCount != 3 || len(out.Excluded) != 0 {
		t.Fatalf("候选应 3 台无排除，实际 %d/%d", out.CandidateCount, len(out.Excluded))
	}
	if out.WeightsRev != 3 || out.Strategy != SchedStrategyHighestScore || out.Source != SchedSourceControlPlane {
		t.Fatalf("weightsRev/strategy/source 不符: %+v", out)
	}
	if out.CrossNamespace {
		t.Fatal("cross_namespace 应恒为 false")
	}
	if out.FailReason != "" || out.DurationMs < 0 || out.TsMs != 1_752_000_000_000 {
		t.Fatalf("failReason/耗时/tsMs 不符: %+v", out)
	}
	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if !uuidRe.MatchString(out.TraceID) {
		t.Fatalf("traceId 应为 UUID v4，实际 %q", out.TraceID)
	}
}

// TestDecideTieBreakByOccupancy 同分优先容量占用率低者；maxOnline≤0 视为占满。
func TestDecideTieBreakByOccupancy(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		backendView("s-busy", "area-1", 90, 90, 100),   // 占用 0.9
		backendView("s-free", "area-1", 90, 10, 100),   // 占用 0.1 → 胜
		backendView("s-nocap", "area-1", 90, 0, 0),     // maxOnline=0 → 视为 1.0
		backendView("s-lower", "area-1", 89, 0, 10000), // 分数低一档
	})
	for seed := uint64(1); seed <= 5; seed++ {
		svc := newSchedServiceForTest(store, seed)
		out, err := svc.Decide(schedTestIdentity(), "area-1", "", "")
		if err != nil {
			t.Fatalf("seed=%d 决策不应出错: %v", seed, err)
		}
		if out.ChosenServerID != "s-free" {
			t.Fatalf("seed=%d 同分应选占用率最低的 s-free，实际 %s", seed, out.ChosenServerID)
		}
	}
}

// TestDecideTieBreakRandomSeeded 同分同容量随机决胜：固定种子结果可复现，且不同种子覆盖多台。
func TestDecideTieBreakRandomSeeded(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		backendView("s-a", "area-1", 90, 10, 100),
		backendView("s-b", "area-1", 90, 10, 100),
		backendView("s-c", "area-1", 90, 10, 100),
	})
	first := ""
	for i := 0; i < 3; i++ {
		svc := newSchedServiceForTest(store, 42)
		out, err := svc.Decide(schedTestIdentity(), "area-1", "", "")
		if err != nil {
			t.Fatalf("决策不应出错: %v", err)
		}
		if first == "" {
			first = out.ChosenServerID
		} else if out.ChosenServerID != first {
			t.Fatalf("同种子应可复现，首次 %s 本次 %s", first, out.ChosenServerID)
		}
	}
	seen := map[string]bool{}
	for seed := uint64(1); seed <= 32; seed++ {
		svc := newSchedServiceForTest(store, seed)
		out, _ := svc.Decide(schedTestIdentity(), "area-1", "", "")
		seen[out.ChosenServerID] = true
	}
	if len(seen) < 2 {
		t.Fatalf("多种子下应覆盖多台候选，实际仅 %v", seen)
	}
}

// TestDecideExcludedReasons 逐台排除：不可调度者按第一条原因码记入 excluded，degraded 可调度不排除。
func TestDecideExcludedReasons(t *testing.T) {
	store := healthview.NewStore()
	degraded := backendView("s-degraded", "area-1", 55, 10, 100)
	degraded.Level = healthview.LevelDegraded
	store.ReplaceAll([]healthview.View{
		excludedView("s-drain", "area-1", healthview.ReasonDraining),
		excludedView("s-lost", "area-1", healthview.ReasonLost, healthview.ReasonUnhealthy),
		excludedView("s-pending", "area-1", healthview.ReasonPendingConfirm),
		degraded,
	})
	svc := newSchedServiceForTest(store, 7)

	out, err := svc.Decide(schedTestIdentity(), "area-1", "", "")
	if err != nil {
		t.Fatalf("决策不应出错: %v", err)
	}
	if out.ChosenServerID != "s-degraded" {
		t.Fatalf("degraded 仍可调度、应被选中，实际 %s", out.ChosenServerID)
	}
	want := []SchedExcluded{
		{ServerID: "s-drain", Reason: healthview.ReasonDraining},
		{ServerID: "s-lost", Reason: healthview.ReasonLost},
		{ServerID: "s-pending", Reason: healthview.ReasonPendingConfirm},
	}
	if len(out.Excluded) != len(want) {
		t.Fatalf("排除应 %d 台，实际 %d：%+v", len(want), len(out.Excluded), out.Excluded)
	}
	for i, w := range want {
		if out.Excluded[i] != w {
			t.Fatalf("排除[%d] 应 %+v，实际 %+v（多原因取第一条）", i, w, out.Excluded[i])
		}
	}
	if out.CandidateCount != 4 {
		t.Fatalf("进入评估候选应 4 台，实际 %d", out.CandidateCount)
	}
}

// TestDecideZoneNotFound ns 内无该 zone 名 → 404 错误，但决策行仍产出（failReason 可查）。
func TestDecideZoneNotFound(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		backendView("s-1", "area-1", 90, 0, 100),
		// 其他 namespace 的同名 zone 不可见（跨 ns 默认拒绝语境下按不存在处理）
		func() healthview.View {
			v := backendView("other-ns", "area-2", 99, 0, 100)
			v.NamespaceID = 2
			return v
		}(),
	})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.Decide(schedTestIdentity(), "area-2", "", "")
	if !errors.Is(err, apperr.ErrSchedZoneNotFound) {
		t.Fatalf("应返回 ErrSchedZoneNotFound，实际 %v", err)
	}
	if out.FailReason != SchedFailZoneNotFound || out.TraceID == "" || out.CandidateCount != 0 {
		t.Fatalf("zone_not_found 决策行不符: %+v", out)
	}
	if out.ChosenServerID != "" || out.ChosenScore != -1 {
		t.Fatalf("失败决策 chosen 应为空/-1，实际 %s/%d", out.ChosenServerID, out.ChosenScore)
	}
}

// TestDecideNoCandidate 候选全被排除 → 成功返回（非 HTTP 错误）但 failReason=no_candidate。
func TestDecideNoCandidate(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		excludedView("s-1", "area-1", healthview.ReasonUnhealthy),
		excludedView("s-2", "area-1", healthview.ReasonDraining),
	})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.Decide(schedTestIdentity(), "area-1", "", "")
	if err != nil {
		t.Fatalf("no_candidate 不是 HTTP 错误，实际 %v", err)
	}
	if out.FailReason != SchedFailNoCandidate || out.ChosenServerID != "" || out.ChosenScore != -1 {
		t.Fatalf("no_candidate 决策不符: %+v", out)
	}
	if out.CandidateCount != 2 || len(out.Excluded) != 2 {
		t.Fatalf("候选/排除计数不符: %+v", out)
	}
	if out.WeightsRev != 3 {
		t.Fatalf("无选中时 weightsRev 应取候选视图值 3，实际 %d", out.WeightsRev)
	}
}

// TestDecideLobbyOnlyUsesLobbyMembers 锁定 scope=lobby 只消费本 namespace 大厅成员；小区与普通未分配服不得混入。
func TestDecideLobbyOnlyUsesLobbyMembers(t *testing.T) {
	store := healthview.NewStore()
	zone := backendView("zone-1", "area-1", 99, 0, 100)
	unassigned := backendView("unassigned-1", "", 98, 0, 100)
	store.ReplaceAll([]healthview.View{
		lobbyView("lobby-1", 12, 90, true),
		lobbyView("lobby-draining", 12, 95, false),
		zone,
		unassigned,
	})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.DecideScoped(schedTestIdentity(), "lobby", "", "proxy-initial-entry", "")
	if err != nil {
		t.Fatalf("大厅决策不应出错: %v", err)
	}
	if out.ChosenServerID != "lobby-1" || out.CandidateCount != 2 {
		t.Fatalf("大厅决策只能评估大厅成员，实际 %+v", out)
	}
	if len(out.Excluded) != 1 || out.Excluded[0].ServerID != "lobby-draining" {
		t.Fatalf("大厅不可调度成员应保留排除解释，实际 %+v", out.Excluded)
	}
}

// TestDecideLobbyEmptyReturnsNoCandidate 锁定空大厅是业务失败而非 zone_not_found。
func TestDecideLobbyEmptyReturnsNoCandidate(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{backendView("zone-1", "area-1", 90, 0, 100)})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.DecideScoped(schedTestIdentity(), "lobby", "", "", "")
	if err != nil || out.FailReason != SchedFailNoCandidate || out.CandidateCount != 0 {
		t.Fatalf("空大厅应返回 no_candidate，实际 err=%v outcome=%+v", err, out)
	}
}

// TestDecideScopedKeepsDefaultZoneCompatibility 锁定原 Decide 仍等价 scope=zone。
func TestDecideScopedKeepsDefaultZoneCompatibility(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{backendView("zone-1", "area-1", 90, 0, 100), lobbyView("lobby-1", 12, 99, true)})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.Decide(schedTestIdentity(), "area-1", "", "")
	if err != nil || out.ChosenServerID != "zone-1" {
		t.Fatalf("旧 Decide 必须仍只走 zone，实际 err=%v outcome=%+v", err, out)
	}
	if _, err := svc.DecideScoped(schedTestIdentity(), "lobby", "area-1", "", ""); !errors.Is(err, apperr.ErrInvalidParam) {
		t.Fatalf("scope=lobby 携带非空 zone 应拒绝，实际 %v", err)
	}
}

// TestCandidatesLobbyFiltersNamespaceAndPlacement 锁定大厅候选快照只包含同 namespace 的可调度大厅成员。
func TestCandidatesLobbyFiltersNamespaceAndPlacement(t *testing.T) {
	store := healthview.NewStore()
	otherNamespace := lobbyView("other-lobby", 21, 99, true)
	otherNamespace.NamespaceID = 2
	otherNamespace.NamespaceLobbyClusterID = 21
	store.ReplaceAll([]healthview.View{
		lobbyView("lobby-1", 12, 90, true),
		lobbyView("lobby-draining", 12, 95, false),
		backendView("zone-1", "area-1", 99, 0, 100),
		otherNamespace,
	})
	svc := newSchedServiceForTest(store, 1)

	result := svc.Candidates(schedTestIdentity())
	if result.Lobby.ClusterID != 12 || !result.Lobby.Ready || len(result.Lobby.Candidates) != 1 {
		t.Fatalf("大厅候选应只含同 namespace 可调度成员，实际 %+v", result.Lobby)
	}
	if result.Lobby.Candidates[0].ServerID != "lobby-1" {
		t.Fatalf("大厅候选不应混入小区、不可调度或跨 namespace 服务器，实际 %+v", result.Lobby.Candidates)
	}
}

// TestDecideDurationFromClock 耗时字段来自注入时钟差（步进时钟下为确定值）。
func TestDecideDurationFromClock(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{backendView("s-1", "area-1", 90, 0, 100)})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.Decide(schedTestIdentity(), "area-1", "", "")
	if err != nil {
		t.Fatalf("决策不应出错: %v", err)
	}
	// 步进时钟：Decide 内调 now() 两次（起点 + 结算），差恒为 1ms。
	if out.DurationMs != 1 {
		t.Fatalf("步进时钟下 durationMs 应为 1，实际 %d", out.DurationMs)
	}
}

// TestDecideParamValidation zone 必填、字段超日表列宽 → 400 参数错误。
func TestDecideParamValidation(t *testing.T) {
	store := healthview.NewStore()
	svc := newSchedServiceForTest(store, 1)
	long := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = 'a'
		}
		return string(b)
	}
	cases := []struct {
		name                  string
		zone, purpose, plugin string
	}{
		{"zone 为空", "", "", ""},
		{"zone 超长", long(65), "", ""},
		{"purpose 超长", "area-1", long(129), ""},
		{"plugin 超长", "area-1", "", long(65)},
	}
	for _, c := range cases {
		if _, err := svc.Decide(schedTestIdentity(), c.zone, c.purpose, c.plugin); !errors.Is(err, apperr.ErrInvalidParam) {
			t.Fatalf("%s 应 ErrInvalidParam，实际 %v", c.name, err)
		}
	}
}

// fakeSchedEnqueuer 是决策入库通道替身：记录收到的行，可模拟队列满。
type fakeSchedEnqueuer struct {
	rows []model.SchedDecisionV2
	full bool
}

func (f *fakeSchedEnqueuer) Enqueue(rows []model.SchedDecisionV2) bool {
	if f.full {
		return false
	}
	f.rows = append(f.rows, rows...)
	return true
}

// TestDecidePersistsOutcomeRow 决策产出经异步通道入库：行字段与 outcome 一致、excluded 为 json 文本。
func TestDecidePersistsOutcomeRow(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		backendView("s-1", "area-1", 90, 10, 100),
		excludedView("s-2", "area-1", healthview.ReasonDraining),
	})
	svc := newSchedServiceForTest(store, 1)
	sink := &fakeSchedEnqueuer{}
	svc.SetDecisionEnqueuer(sink)

	out, err := svc.Decide(schedTestIdentity(), "area-1", "lobby-transfer", "Lodestone")
	if err != nil {
		t.Fatalf("决策不应出错: %v", err)
	}
	if len(sink.rows) != 1 {
		t.Fatalf("应入队 1 行，实际 %d", len(sink.rows))
	}
	row := sink.rows[0]
	if row.TraceID != out.TraceID || row.TsMs != out.TsMs || row.NamespaceID != 1 ||
		row.RequesterServerID != "req-1" || row.Plugin != "Lodestone" || row.Purpose != "lobby-transfer" ||
		row.ZoneName != "area-1" || row.Strategy != SchedStrategyHighestScore ||
		row.Source != SchedSourceControlPlane || row.WeightsRev != 3 || row.CandidateCount != 2 ||
		row.ChosenServerID != "s-1" || row.ChosenScore != 90 || row.FailReason != "" ||
		row.CrossNamespace || row.DurationMs != out.DurationMs {
		t.Fatalf("入库行字段与 outcome 不符: %+v vs %+v", row, out)
	}
	want := `[{"serverId":"s-2","reason":"draining"}]`
	if row.Excluded != want {
		t.Fatalf("excluded json 应 %s，实际 %s", want, row.Excluded)
	}
}

// TestDecidePersistsFailureRows zone_not_found 与 no_candidate 的失败决策同样落行（可查可解释）。
func TestDecidePersistsFailureRows(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{excludedView("s-1", "area-1", healthview.ReasonUnhealthy)})
	svc := newSchedServiceForTest(store, 1)
	sink := &fakeSchedEnqueuer{}
	svc.SetDecisionEnqueuer(sink)

	if _, err := svc.Decide(schedTestIdentity(), "area-x", "", ""); !errors.Is(err, apperr.ErrSchedZoneNotFound) {
		t.Fatalf("应 zone_not_found，实际 %v", err)
	}
	if _, err := svc.Decide(schedTestIdentity(), "area-1", "", ""); err != nil {
		t.Fatalf("no_candidate 不应出错: %v", err)
	}
	if len(sink.rows) != 2 {
		t.Fatalf("两次失败决策均应落行，实际 %d", len(sink.rows))
	}
	if sink.rows[0].FailReason != SchedFailZoneNotFound || sink.rows[0].Excluded != "[]" {
		t.Fatalf("zone_not_found 行不符: %+v", sink.rows[0])
	}
	if sink.rows[1].FailReason != SchedFailNoCandidate || sink.rows[1].ChosenScore != -1 {
		t.Fatalf("no_candidate 行不符: %+v", sink.rows[1])
	}
}

// TestDecideQueueFullDoesNotFail 入库队列满仅 WARN，不影响决策响应（best-effort 记录）。
func TestDecideQueueFullDoesNotFail(t *testing.T) {
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{backendView("s-1", "area-1", 90, 10, 100)})
	svc := newSchedServiceForTest(store, 1)
	svc.SetDecisionEnqueuer(&fakeSchedEnqueuer{full: true})

	out, err := svc.Decide(schedTestIdentity(), "area-1", "", "")
	if err != nil || out.ChosenServerID != "s-1" {
		t.Fatalf("队列满不应影响决策响应: err=%v out=%+v", err, out)
	}
}

// TestSchedExcludedJSONShape excluded 序列化形状与 spec §3.4 json 数组一致（camelCase 键）。
func TestSchedExcludedJSONShape(t *testing.T) {
	raw, err := json.Marshal([]SchedExcluded{{ServerID: "s-1", Reason: "draining"}})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	want := `[{"serverId":"s-1","reason":"draining"}]`
	if string(raw) != want {
		t.Fatalf("excluded json 形状应为 %s，实际 %s", want, raw)
	}
}

// TestDecideLobbyMultiEntryFailover 实测 A3 目标「多入口 + 单入口不可用时自动换下一个」：
// 该能力由 ADR-0083 决策 2 复用既有共享排序契约实现，不新增轮询 / 权重 / 第二真源。
// 场景：login-1 / login-2 同为大厅成员（=入口服），先按健康分择优；任一台转为失联 / 排空
// （不可调度）后，决策必须自动落到另一台，且被排除者带原因解释。
func TestDecideLobbyMultiEntryFailover(t *testing.T) {
	// 阶段一：两台入口均在线，高分者胜（多入口分流走共享排序契约）。
	store := healthview.NewStore()
	store.ReplaceAll([]healthview.View{
		lobbyView("login-1", 12, 95, true),
		lobbyView("login-2", 12, 80, true),
	})
	svc := newSchedServiceForTest(store, 1)

	out, err := svc.DecideScoped(schedTestIdentity(), SchedScopeLobby, "", "proxy-initial-entry", "")
	if err != nil {
		t.Fatalf("大厅决策不应出错: %v", err)
	}
	if out.ChosenServerID != "login-1" || out.CandidateCount != 2 {
		t.Fatalf("多入口应按健康分择优 login-1，实际 %+v", out)
	}

	// 阶段二：login-1 失联（不可调度）→ 必须自动切到 login-2，且 login-1 带原因入 excluded。
	lost := lobbyView("login-1", 12, 95, false)
	lost.Reasons = []string{healthview.ReasonLost}
	store.ReplaceAll([]healthview.View{
		lost,
		lobbyView("login-2", 12, 80, true),
	})
	out, err = svc.DecideScoped(schedTestIdentity(), SchedScopeLobby, "", "proxy-initial-entry", "")
	if err != nil {
		t.Fatalf("入口失联后仍应选出备用入口: %v", err)
	}
	if out.ChosenServerID != "login-2" {
		t.Fatalf("login-1 失联后应自动切到 login-2，实际 %+v", out)
	}
	if len(out.Excluded) != 1 || out.Excluded[0].ServerID != "login-1" ||
		out.Excluded[0].Reason != healthview.ReasonLost {
		t.Fatalf("失联入口应带 lost 原因入排除解释，实际 %+v", out.Excluded)
	}

	// 阶段三：全部入口不可用 → 业务失败 no_candidate（不得 panic、不得回退小区/未分配服）。
	store.ReplaceAll([]healthview.View{
		lost,
		lobbyView("login-2", 12, 80, false),
		backendView("zone-fallback", "area-1", 99, 0, 100),
	})
	out, err = svc.DecideScoped(schedTestIdentity(), SchedScopeLobby, "", "proxy-initial-entry", "")
	if err != nil {
		t.Fatalf("入口全挂不应报错，应以 no_candidate 表达: %v", err)
	}
	// CandidateCount 语义为「进入评估的候选数」（含不可调度者，见既有 TestDecideNoCandidate），
	// 故此处为 2；区分业务结果看 FailReason 与 Excluded。
	if out.FailReason != SchedFailNoCandidate || len(out.Excluded) != 2 {
		t.Fatalf("入口全不可用应为 no_candidate 且两台均入排除，实际 %+v", out)
	}
	if out.ChosenServerID != "" {
		t.Fatalf("no_candidate 时不得选出任何服（含小区回退），实际选中 %q", out.ChosenServerID)
	}
}
