package runtime

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

var (
	t0            = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	degradedAfter = 15 * time.Second
	ttl           = 30 * time.Second
	offlineGrace  = 120 * time.Second
)

func sample(ns, serverID, addr string) *Instance {
	return &Instance{
		Namespace: ns, ServerID: serverID, Role: "bukkit", GroupHint: "area1",
		ResolvedGroup: "area1", ResolvedZone: "zoneA", Assigned: true,
		Address: addr, Version: "1.0", Capacity: 200, Weight: 100,
		Metadata: map[string]string{"region": "cn-east"},
	}
}

// TestRegisterAndGet 注册后可取到快照且状态 online。
func TestRegisterAndGet(t *testing.T) {
	r := NewRegistry()
	if _, err := r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	got := r.Get("prod", "lobby-1")
	if got == nil || got.Status != StatusOnline || !got.LastHeartbeat.Equal(t0) {
		t.Fatalf("注册后状态错误: %+v", got)
	}
}

// TestDuplicateServerIDGuardFresh 仍新鲜的不同地址 → 拒绝。
func TestDuplicateServerIDGuardFresh(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0)
	_, err := r.Register(sample("prod", "lobby-1", "10.0.0.2:25565"), ttl, t0.Add(10*time.Second))
	if err != ErrDuplicateServerID {
		t.Fatalf("仍新鲜的不同地址应被拒，实际 err=%v", err)
	}
}

// TestDuplicateServerIDTakeoverStale 旧条目超 TTL（故障换机）→ 允许新地址顶替。
func TestDuplicateServerIDTakeoverStale(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0)
	got, err := r.Register(sample("prod", "lobby-1", "10.0.0.2:25565"), ttl, t0.Add(31*time.Second))
	if err != nil {
		t.Fatalf("故障换机应允许顶替，却报错: %v", err)
	}
	if got.Address != "10.0.0.2:25565" {
		t.Fatalf("顶替后地址应更新，实际 %s", got.Address)
	}
}

// TestSameAddressReconnectIdempotent 同地址重连幂等覆盖、保留注册时间。
func TestSameAddressReconnectIdempotent(t *testing.T) {
	r := NewRegistry()
	first, _ := r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0)
	again, err := r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0.Add(5*time.Second))
	if err != nil {
		t.Fatalf("同地址重连不应报错: %v", err)
	}
	if !again.RegisteredAt.Equal(first.RegisteredAt) {
		t.Fatalf("同地址重连应保留注册时间，%v != %v", again.RegisteredAt, first.RegisteredAt)
	}
}

// TestHealthTransitions online→degraded→lost→offline 全程流转，offline 保留不删（FR-28）。
func TestHealthTransitions(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0)

	// 未超 degradedAfter：保持 online
	if changed := r.SweepExpired(t0.Add(degradedAfter), degradedAfter, ttl, offlineGrace); len(changed) != 0 {
		t.Fatalf("未超 degradedAfter 不应变更，实际 %d", len(changed))
	}
	// 超 degradedAfter 未超 TTL：online→degraded
	changed := r.SweepExpired(t0.Add(degradedAfter+time.Second), degradedAfter, ttl, offlineGrace)
	if len(changed) != 1 || changed[0].Status != StatusDegraded {
		t.Fatalf("超 degradedAfter 应转 degraded，实际 %+v", changed)
	}
	if r.Get("prod", "lobby-1").Status != StatusDegraded {
		t.Fatalf("应处于 degraded")
	}
	// 超 TTL：degraded→lost
	r.SweepExpired(t0.Add(ttl+time.Second), degradedAfter, ttl, offlineGrace)
	if r.Get("prod", "lobby-1").Status != StatusLost {
		t.Fatalf("超 TTL 应转 lost")
	}
	// 超 offlineGrace：lost→offline
	r.SweepExpired(t0.Add(offlineGrace+time.Second), degradedAfter, ttl, offlineGrace)
	off := r.Get("prod", "lobby-1")
	if off == nil || off.Status != StatusOffline {
		t.Fatalf("超 offlineGrace 应转 offline 且保留，实际 %+v", off)
	}
}

// 热改阈值或时钟回拨不能代替一次真实的心跳恢复。
func TestSweepNeverRecoversWithoutHeartbeat(t *testing.T) {
	r := NewRegistry()
	if _, err := r.Register(sample("prod", "lobby-1", "addr"), ttl, t0); err != nil {
		t.Fatal(err)
	}
	check := func(age, ttlSec, offlineSec int, status string, changes int) {
		t.Helper()
		changed := r.SweepExpired(t0.Add(time.Duration(age)*time.Second), degradedAfter,
			time.Duration(ttlSec)*time.Second, time.Duration(offlineSec)*time.Second)
		if got := r.Get("prod", "lobby-1"); got.Status != status || len(changed) != changes {
			t.Errorf("心跳年龄 %ds：状态=%s、变更=%d，期望 %s、%d", age, got.Status, len(changed), status, changes)
		}
	}
	check(31, 30, 120, StatusLost, 1)
	check(32, 60, 120, StatusLost, 0)
	check(121, 60, 120, StatusOffline, 1)
	check(122, 60, 180, StatusOffline, 0)
	check(20, 60, 180, StatusOffline, 0)
}

// TestSweepReturnsPrevStatus SweepExpired 变更快照带旧状态，供告警判定"从哪到哪"（FR-28）。
func TestSweepReturnsPrevStatus(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0)
	changed := r.SweepExpired(t0.Add(degradedAfter+time.Second), degradedAfter, ttl, offlineGrace)
	if len(changed) != 1 {
		t.Fatalf("应有 1 条变更，实际 %d", len(changed))
	}
	if changed[0].PrevStatus != StatusOnline || changed[0].Status != StatusDegraded {
		t.Fatalf("变更应为 online→degraded，实际 %s→%s", changed[0].PrevStatus, changed[0].Status)
	}
}

// TestHeartbeatRecoversFromLost 收到心跳即回 online（任意异常态恢复）。
func TestHeartbeatRecoversFromLost(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0)
	r.SweepExpired(t0.Add(ttl+time.Second), degradedAfter, ttl, offlineGrace) // → lost
	if !r.Heartbeat("prod", "lobby-1", t0.Add(40*time.Second)) {
		t.Fatal("心跳应成功")
	}
	if r.Get("prod", "lobby-1").Status != StatusOnline {
		t.Fatal("心跳后应回 online")
	}
}

// TestHeartbeatUnknownReturnsFalse 未注册心跳返回 false。
func TestHeartbeatUnknownReturnsFalse(t *testing.T) {
	r := NewRegistry()
	if r.Heartbeat("prod", "ghost", t0) {
		t.Fatal("未注册心跳应返回 false")
	}
}

// TestOfflineRemoves 手动下线后取不到。
func TestOfflineRemoves(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:25565"), ttl, t0)
	if !r.Offline("prod", "lobby-1") {
		t.Fatal("下线应成功")
	}
	if r.Get("prod", "lobby-1") != nil {
		t.Fatal("下线后应取不到")
	}
}

// TestListFilter 标签过滤。
func TestListFilter(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:1"), ttl, t0)
	bungee := sample("prod", "proxy-1", "10.0.0.2:2")
	bungee.Role = "bungee"
	bungee.ResolvedZone = "zoneB"
	_, _ = r.Register(bungee, ttl, t0)

	if got := r.List(Filter{Namespace: "prod", Role: "bungee"}); len(got) != 1 || got[0].ServerID != "proxy-1" {
		t.Fatalf("按 role 过滤错误：%v", got)
	}
	if got := r.List(Filter{Namespace: "prod", Zone: "zoneA"}); len(got) != 1 || got[0].ServerID != "lobby-1" {
		t.Fatalf("按 zone 过滤错误：%v", got)
	}
	if got := r.List(Filter{Namespace: "prod"}); len(got) != 2 {
		t.Fatalf("无过滤应返回全部，实际 %d", len(got))
	}
}

// TestDeepCopyIsolation 读返回深拷贝，改动不影响内部状态。
func TestDeepCopyIsolation(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:1"), ttl, t0)
	snap := r.Get("prod", "lobby-1")
	snap.Status = "TAMPERED"
	snap.Metadata["region"] = "TAMPERED"
	fresh := r.Get("prod", "lobby-1")
	if fresh.Status != StatusOnline || fresh.Metadata["region"] != "cn-east" {
		t.Fatalf("快照被外部改动影响了内部状态：%+v", fresh)
	}
}

// TestUpdateAndClearAssignment 改派/取消指派刷新内存归属。
func TestUpdateAndClearAssignment(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:1"), ttl, t0)
	r.UpdateAssignment("prod", "lobby-1", "area2", "zoneZ")
	if g := r.Get("prod", "lobby-1"); g.ResolvedGroup != "area2" || g.ResolvedZone != "zoneZ" {
		t.Fatalf("改派未刷新内存：%+v", g)
	}
	r.ClearAssignment("prod", "lobby-1")
	if g := r.Get("prod", "lobby-1"); g.Assigned || g.ResolvedZone != "" || g.ResolvedGroup != "area1" {
		t.Fatalf("取消指派应回退到 groupHint：%+v", g)
	}
}

// TestStatusCounts 验证按状态计数：跨环境汇总、未出现状态键缺省（不返回 0 键）、与注册表条目一致（FR-82）。
func TestStatusCounts(t *testing.T) {
	r := NewRegistry()
	// 五个实例全注册于 t0（心跳 t0、状态 online）。
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:1"), ttl, t0)
	_, _ = r.Register(sample("prod", "lobby-2", "10.0.0.2:1"), ttl, t0)
	_, _ = r.Register(sample("dev", "lobby-3", "10.0.0.3:1"), ttl, t0)
	_, _ = r.Register(sample("prod", "lobby-4", "10.0.0.4:1"), ttl, t0)
	_, _ = r.Register(sample("prod", "lobby-5", "10.0.0.5:1"), ttl, t0)

	// 评估时刻 now=t0+50s。各实例按各自心跳年龄分档（degradedAfter=15s < ttl=30s < offlineGrace=120s）：
	now := t0.Add(50 * time.Second)
	// lobby-1/2/3 续心跳到 now（年龄 0）→ 保持 online（跨 prod/dev 两环境验汇总）。
	r.Heartbeat("prod", "lobby-1", now)
	r.Heartbeat("prod", "lobby-2", now)
	r.Heartbeat("dev", "lobby-3", now)
	// lobby-4 续心跳到 now-20s（年龄 20s，介于 degradedAfter 与 ttl）→ degraded。
	r.Heartbeat("prod", "lobby-4", now.Add(-20*time.Second))
	// lobby-5 不续心跳，年龄 50s（> ttl，< offlineGrace）→ lost。
	r.SweepExpired(now, degradedAfter, ttl, offlineGrace)

	counts := r.StatusCounts()
	if counts[StatusOnline] != 3 {
		t.Fatalf("online 应为 3，实际 %d（全量 %+v）", counts[StatusOnline], counts)
	}
	if counts[StatusDegraded] != 1 {
		t.Fatalf("degraded 应为 1，实际 %d（全量 %+v）", counts[StatusDegraded], counts)
	}
	if counts[StatusLost] != 1 {
		t.Fatalf("lost 应为 1，实际 %d（全量 %+v）", counts[StatusLost], counts)
	}
	// 未出现的状态键不返回（offline 无条目则缺省，不返回 0 键）。
	if _, ok := counts[StatusOffline]; ok {
		t.Fatalf("无 offline 条目时不应返回该键，实际 %+v", counts)
	}
}

// TestStatusCountsEmpty 空注册表返回空 map（不 panic）。
func TestStatusCountsEmpty(t *testing.T) {
	r := NewRegistry()
	if c := r.StatusCounts(); len(c) != 0 {
		t.Fatalf("空注册表应返回空计数，实际 %+v", c)
	}
}

// TestForEachVisitsLiveStatus 验证 ForEach：全表无漏、回调带回**实时** status、fn 返回 false 能提前终止。
// 「带回实时 status」是判别点：若 ForEach 传了常量或错把别的字段当 status，这里比对 StatusCounts 那套
// online/degraded/lost 分布会立刻对不上——证明遍历读的是活的运行态，而非占位或缓存值。
func TestForEachVisitsLiveStatus(t *testing.T) {
	r := NewRegistry()
	_, _ = r.Register(sample("prod", "lobby-1", "10.0.0.1:1"), ttl, t0)
	_, _ = r.Register(sample("prod", "lobby-2", "10.0.0.2:1"), ttl, t0)
	_, _ = r.Register(sample("prod", "lobby-3", "10.0.0.3:1"), ttl, t0)
	_, _ = r.Register(sample("dev", "lobby-4", "10.0.0.4:1"), ttl, t0)

	now := t0.Add(50 * time.Second)
	r.Heartbeat("prod", "lobby-1", now)                      // 年龄 0 → online
	r.Heartbeat("prod", "lobby-2", now.Add(-20*time.Second)) // 年龄 20s（degradedAfter~ttl）→ degraded
	r.Heartbeat("dev", "lobby-4", now)                       // 跨环境 online
	// lobby-3 不续：年龄 50s（> ttl）→ lost
	r.SweepExpired(now, degradedAfter, ttl, offlineGrace)

	want := map[string]string{
		"prod/lobby-1": StatusOnline,
		"prod/lobby-2": StatusDegraded,
		"prod/lobby-3": StatusLost,
		"dev/lobby-4":  StatusOnline,
	}
	got := map[string]string{}
	calls := 0
	r.ForEach(func(ns, serverID, status string) bool {
		calls++
		got[ns+"/"+serverID] = status
		return true
	})
	if calls != len(want) || len(got) != len(want) {
		t.Fatalf("应遍历并命中全部 %d 个实例，实际 calls=%d got=%v", len(want), calls, got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s 应带回实时 status %s，实际 %s（全量 %v）", k, v, got[k], got)
		}
	}

	// 提前终止：fn 返回 false 后只应再回调一次（chain 立即 break）。
	terminated := 0
	r.ForEach(func(_, _, _ string) bool {
		terminated++
		return false
	})
	if terminated != 1 {
		t.Fatalf("fn 返回 false 应提前终止、只回调 1 次，实际 %d", terminated)
	}
}

// TestForEachConcurrentNoRace 并发下 ForEach（读锁内遍历）与 Register/Heartbeat/SweepExpired（写锁）交叠不竞争；
// 用 -race 跑本用例可暴露「遍历未持锁 / 回调逃逸指针」一类的数据竞争（ForEach 的正确性依据）。
// 本用例无需断言：所有 goroutine 能正常退出即证明没有死锁与竞争。
func TestForEachConcurrentNoRace(_ *testing.T) {
	r := NewRegistry()
	const n = 48
	for i := 0; i < n; i++ {
		_, _ = r.Register(sample("prod", fmt.Sprintf("lobby-%02d", i), fmt.Sprintf("10.0.0.%d:1", i+1)), ttl, t0)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	// 只读遍历方：并发全表遍历。
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					r.ForEach(func(_, _, _ string) bool { return true })
				}
			}
		}()
	}
	// 写方：并发续心跳并推进状态机，制造与遍历的锁交错。
	wg.Add(1)
	go func() {
		defer wg.Done()
		now := t0
		for {
			select {
			case <-stop:
				return
			default:
				now = now.Add(time.Second)
				for i := 0; i < n; i++ {
					r.Heartbeat("prod", fmt.Sprintf("lobby-%02d", i), now)
				}
				r.SweepExpired(now, degradedAfter, ttl, offlineGrace)
			}
		}
	}()

	time.Sleep(20 * time.Millisecond)
	close(stop)
	wg.Wait()
}
