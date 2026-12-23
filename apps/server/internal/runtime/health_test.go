package runtime

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/runtime/alert"
)

// capturingAlerter 收集分发到的告警，供断言触发判定。
type capturingAlerter struct {
	got []alert.Alert
}

func (c *capturingAlerter) Name() string { return "capturing" }

func (c *capturingAlerter) Notify(_ context.Context, a alert.Alert) error {
	c.got = append(c.got, a)
	return nil
}

// fakeHealthSettings 是 HealthSettings 的测试替身：以可变 map 驱动健康阈值 / 扫描周期热改（FR-61）。
type fakeHealthSettings struct {
	mu     sync.Mutex
	values map[string]int
}

func newFakeHealthSettings(values map[string]int) *fakeHealthSettings {
	return &fakeHealthSettings{values: values}
}

func (f *fakeHealthSettings) GetInt(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[key]
}

func (f *fakeHealthSettings) set(key string, v int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[key] = v
}

// TestScannerAlertsOnAbnormalTransitions 进入失联级异常态（lost/offline）触发告警；
// 恢复 online 不触发、degraded 也不触发（FR-28 / 真机降噪：degraded 属提示级，不单独告警）。
func TestScannerAlertsOnAbnormalTransitions(t *testing.T) {
	capturer := &capturingAlerter{}
	s := NewHealthScanner(NewRegistry(), newFakeHealthSettings(map[string]int{
		"health.degraded-after-sec": 15, "health.ttl-sec": 30,
		"health.offline-grace-sec": 120, "health.scan-interval-sec": 1,
	}), alert.NewDispatcher(capturer))

	changed := []*Instance{
		{Namespace: "prod", ServerID: "a", Address: "1.1.1.1:1", PrevStatus: StatusOnline, Status: StatusDegraded}, // 提示级，不告警
		{Namespace: "prod", ServerID: "b", Address: "1.1.1.2:1", PrevStatus: StatusDegraded, Status: StatusLost},
		{Namespace: "prod", ServerID: "c", Address: "1.1.1.3:1", PrevStatus: StatusLost, Status: StatusOffline},
		{Namespace: "prod", ServerID: "d", Address: "1.1.1.4:1", PrevStatus: StatusLost, Status: StatusOnline}, // 恢复，不告警
	}
	s.dispatchAlerts(context.Background(), changed)

	// 旧语义（degraded 也告警）下此处为 3 条；新语义（真机降噪）下只剩 lost / offline 两条。
	if len(capturer.got) != 2 {
		t.Fatalf("仅 lost/offline 两个失联级转移应各告警 1 次（degraded 提示级与恢复 online 均不告警），实际 %d", len(capturer.got))
	}
	for _, a := range capturer.got {
		if a.Status != StatusLost && a.Status != StatusOffline {
			t.Fatalf("只应为 lost/offline 告警，却收到 %+v", a)
		}
	}
}

// TestScannerDoesNotAlertOnDegradedOnly 只发生 degraded 转移时一条告警都不派发
// （回归真机噪音：一次网络抖动会让一批实例同时转 degraded，此前会刷出成片提示级告警）。
func TestScannerDoesNotAlertOnDegradedOnly(t *testing.T) {
	capturer := &capturingAlerter{}
	s := NewHealthScanner(NewRegistry(), newFakeHealthSettings(map[string]int{
		"health.degraded-after-sec": 15, "health.ttl-sec": 30,
		"health.offline-grace-sec": 120, "health.scan-interval-sec": 1,
	}), alert.NewDispatcher(capturer))

	s.dispatchAlerts(context.Background(), []*Instance{
		{Namespace: "prod", ServerID: "a", PrevStatus: StatusOnline, Status: StatusDegraded},
		{Namespace: "prod", ServerID: "b", PrevStatus: StatusOnline, Status: StatusDegraded},
	})

	if len(capturer.got) != 0 {
		t.Fatalf("degraded 不单独告警，实际派发 %d 条：%+v", len(capturer.got), capturer.got)
	}
	// isAbnormal 语义不得被收窄：它仍是「健康判定异常集合」，别处的健康判定复用不受影响。
	if !isAbnormal(StatusDegraded) {
		t.Fatal("isAbnormal 的语义是健康判定而非告警范围，不应随告警降噪一起收窄")
	}
}

// 使用虚拟时间驱动真实扫描循环，避免用最后心跳时间或配置阈值差冒充提醒间隔。
func TestScannerRepeatIntervalHotReload(t *testing.T) {
	const key = "alert.health-repeat-interval-sec"
	for _, tc := range []struct {
		name     string
		interval int
		want     int
	}{
		{"升级距提醒不足间隔", 91, 1},
		{"恰好达到间隔", 90, 2},
		{"零值不合并", 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reg := NewRegistry()
				if _, err := reg.Register(sample("prod", "a", "addr"), ttl, time.Now().UTC()); err != nil {
					t.Fatal(err)
				}
				// 两个阈值相差 94 秒，但实际提醒发生在第 40 和 130 秒。
				settings := newFakeHealthSettings(map[string]int{
					keyHealthDegradedAfterSec: 15, keyHealthTTLSec: 31,
					keyHealthOfflineGraceSec: 125, keyHealthScanIntervalSec: 10, key: 300,
				})
				inbox := alert.NewInboxAlerter(5)
				s := NewHealthScanner(reg, settings, alert.NewDispatcher(inbox))
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				go s.Run(ctx)
				time.Sleep(40 * time.Second)
				synctest.Wait()
				if got := inbox.List(); len(got) != 1 || got[0].Status != StatusLost {
					t.Fatalf("首次失联应立即提醒，实际 %+v", got)
				}
				settings.set(key, tc.interval)
				time.Sleep(90 * time.Second)
				synctest.Wait()
				if reg.Get("prod", "a").Status != StatusOffline || len(inbox.List()) != tc.want {
					t.Fatalf("升级离线后应有 %d 条提醒，实际 %+v", tc.want, inbox.List())
				}
			})
		})
	}
}

// 同名实例互不抑制，直接离线、心跳或重注册恢复后再次失联都要立即提醒。
func TestScannerReminderScopeAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reg := NewRegistry()
		settings := newFakeHealthSettings(map[string]int{
			keyHealthDegradedAfterSec: 15, keyHealthTTLSec: 30,
			keyHealthOfflineGraceSec: 120, keyHealthScanIntervalSec: 10, "alert.health-repeat-interval-sec": 300,
		})
		inbox := alert.NewInboxAlerter(10)
		s := NewHealthScanner(reg, settings, alert.NewDispatcher(inbox))
		register := func(ns string, age time.Duration) {
			t.Helper()
			if _, err := reg.Register(sample(ns, "a", "addr"), ttl, time.Now().UTC().Add(-age)); err != nil {
				t.Fatal(err)
			}
		}
		register("prod", 0)
		register("dev", 120*time.Second)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go s.Run(ctx)
		time.Sleep(40 * time.Second)
		synctest.Wait()
		if got := inbox.List(); len(got) != 2 || got[0].Namespace != "prod" || got[0].Status != StatusLost || got[1].Namespace != "dev" || got[1].Status != StatusOffline {
			t.Fatalf("同名跨空间失联或直接离线未独立提醒：%+v", got)
		}
		if !reg.Heartbeat("prod", "a", time.Now().UTC()) {
			t.Fatal("心跳恢复失败")
		}
		register("dev", 0)
		time.Sleep(40 * time.Second)
		synctest.Wait()
		if got := inbox.List(); len(got) != 4 || got[0].Namespace == got[1].Namespace || got[0].Status != StatusLost || got[1].Status != StatusLost {
			t.Fatalf("恢复后再次失联应各自立即提醒：%+v", got)
		}
	})
}

func TestScannerLogsAgeThresholdAndSeverity(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(previous)
	synctest.Test(t, func(t *testing.T) {
		reg := NewRegistry()
		if _, err := reg.Register(sample("prod", "a", "addr"), ttl, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		settings := newFakeHealthSettings(map[string]int{
			keyHealthDegradedAfterSec: 15, keyHealthTTLSec: 30, keyHealthOfflineGraceSec: 120, keyHealthScanIntervalSec: 10,
		})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go NewHealthScanner(reg, settings, alert.NewDispatcher()).Run(ctx)
		time.Sleep(130 * time.Second)
		synctest.Wait()
	})
	for _, want := range []struct{ status, level, age, threshold string }{
		{StatusDegraded, "INFO", "20s", "degradedAfter=15s"},
		{StatusLost, "WARN", "40s", "ttl=30s"},
		{StatusOffline, "WARN", "2m10s", "offlineGrace=2m0s"},
	} {
		found := false
		for _, line := range strings.Split(buf.String(), "\n") {
			if strings.Contains(line, " 状态="+want.status) && strings.Contains(line, "level="+want.level) &&
				strings.Contains(line, "心跳年龄="+want.age) && strings.Contains(line, want.threshold) {
				found = true
			}
		}
		if !found {
			t.Errorf("未找到符合 %+v 的日志：%s", want, buf.String())
		}
	}
}

// TestScannerRunReadsThresholdFromStore 健康扫描每轮从设置 store 读阈值热生效（FR-61）：
// 初始 ttl 很大不转 lost；运行中把 ttl 热改为极小，下一轮即据新阈值推进实例转 lost。
func TestScannerRunReadsThresholdFromStore(t *testing.T) {
	reg := NewRegistry()
	// 注册时刻置于 10s 前：实例自此未再心跳，其陈旧度恒 >=10s。
	// 初始阈值极大（不超时），热改阈值为 1s 后下一轮即据新值判其陈旧、推进出 online。
	t0 := time.Now().UTC().Add(-10 * time.Second)
	if _, err := reg.Register(&Instance{Namespace: "prod", ServerID: "stale", Role: "bukkit", Address: "10.0.0.1:25565"}, 30*time.Second, t0); err != nil {
		t.Fatalf("注册失败: %v", err)
	}

	// 初始阈值极大（实例永不超时）、扫描周期 1s（ticker 最小粒度为秒）。
	settings := newFakeHealthSettings(map[string]int{
		"health.degraded-after-sec": 1000000, "health.ttl-sec": 1000000,
		"health.offline-grace-sec": 1000000, "health.scan-interval-sec": 1,
	})
	s := NewHealthScanner(reg, settings, alert.NewDispatcher())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)

	// 先跑一轮多确认阈值极大时实例保持 online（证明扫描器确在读 store 的大阈值）。
	if !waitUntilTrue(1500*time.Millisecond, func() bool {
		insts := reg.List(Filter{Namespace: "prod"})
		return len(insts) == 1 && insts[0].Status == StatusOnline
	}) {
		t.Fatal("阈值极大时实例应保持 online（扫描器应读 store 大阈值）")
	}

	// 热改阈值为极小：后续扫描轮即据新值把陈旧实例推进出 online（证明每轮重读 store、热生效）。
	settings.set("health.degraded-after-sec", 1)
	settings.set("health.ttl-sec", 1)
	settings.set("health.offline-grace-sec", 1)

	if !waitUntilTrue(3*time.Second, func() bool {
		insts := reg.List(Filter{Namespace: "prod"})
		return len(insts) == 1 && insts[0].Status != StatusOnline
	}) {
		t.Fatal("热改 ttl 为极小后，实例应在后续扫描轮被推进出 online（设置热生效）")
	}
}

// waitUntilTrue 在超时内轮询条件，满足返回 true、超时返回 false（不 Fatal，供断言取反）。
func waitUntilTrue(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}
