package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/alert"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/longpoll"
)

// 合并的只是即时提醒；两次状态转换都必须经持久化通道落入同一条未恢复事件。
func TestInstanceHealthRepeatStillPersistsEscalation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, reg, db := newOfflineTestStack(t)
		seedActiveServer(t, svc, "prod", "a")
		if _, err := svc.Register(regParams("a")); err != nil {
			t.Fatal(err)
		}
		events := NewAlertEventService(db, repository.NewAlertEventRepository(db), repository.NewAuditLogRepository(db))
		svc.SetRecoverySink(events)
		inbox := alert.NewInboxAlerter(5)
		dispatcher := alert.NewDispatcher(inbox, alert.NewPersistAlerter(events))
		// 不指定提醒间隔，使用设置服务的真实默认值。
		settings := settingsWith(t, map[string]string{
			SettingHealthDegradedAfterSec: "15", SettingHealthTTLSec: "30",
			SettingHealthOfflineGraceSec: "120", SettingHealthScanIntervalSec: "10",
		})
		scanner := runtime.NewHealthScanner(reg, settings, dispatcher)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go scanner.Run(ctx)
		time.Sleep(40 * time.Second)
		synctest.Wait()
		var first model.AlertEvent
		if err := db.First(&first).Error; err != nil || first.ToStatus != runtime.StatusLost || first.Level != model.AlertLevelWarning {
			t.Fatalf("首次失联应有告警事件：%+v，错误 %v", first, err)
		}
		// 恶化前切换为关键角色，验证升级仍会重算级别。
		if err := db.Model(&model.Server{}).Where("server_id = ?", "a").Update("kind", model.ServerKindProxy).Error; err != nil {
			t.Fatal(err)
		}
		time.Sleep(90 * time.Second)
		synctest.Wait()
		var rows []model.AlertEvent
		if err := db.Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].ID != first.ID || rows[0].OccurrenceCount != 2 ||
			rows[0].ToStatus != runtime.StatusOffline || rows[0].Level != model.AlertLevelCritical {
			t.Fatalf("离线升级应更新原事件的计数、方向和级别：%+v，错误 %v", rows, err)
		}
		if got := inbox.List(); len(got) != 1 || got[0].Status != runtime.StatusLost {
			t.Errorf("同次失联仅首次应触发站内信：%+v", got)
		}
		if _, err := svc.Heartbeat("prod", "a"); err != nil {
			t.Fatal(err)
		}
		if err := db.First(&first, first.ID).Error; err != nil || first.Status != model.AlertEventStatusResolved {
			t.Fatalf("心跳恢复应消解该事件：%+v，错误 %v", first, err)
		}
	})
}

// 从任一异常状态恢复都要唤醒所属空间的拓扑订阅，常规续约不唤醒。
func TestInstanceHeartbeatNotifiesTopologyOnlyOnRecovery(t *testing.T) {
	reg := runtime.NewRegistry()
	svc := NewInstanceService(nil, reg, nil, nil, nil, 10*time.Second, 30*time.Second)
	hub := longpoll.NewHub()
	svc.SetNotifier(NewChangeNotifier(nil, nil, hub, nil, reg, nil))
	if _, err := reg.Register(&runtime.Instance{Namespace: "prod", ServerID: "a"}, time.Minute, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	local, other := hub.Register("prod", "proxy"), hub.Register("dev", "proxy")
	defer hub.Deregister(local)
	defer hub.Deregister(other)
	for _, age := range []time.Duration{20 * time.Second, 40 * time.Second, 130 * time.Second} {
		reg.SweepExpired(time.Now().UTC().Add(age), 15*time.Second, 30*time.Second, 120*time.Second)
		for _, want := range []bool{true, false} {
			if _, err := svc.Heartbeat("prod", "a"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-local.NotifyChan():
				if !want {
					t.Error("常规续约不应重复唤醒拓扑")
				}
			default:
				if want {
					t.Errorf("心跳年龄 %s 后恢复未唤醒拓扑", age)
				}
			}
		}
	}
	select {
	case <-other.NotifyChan():
		t.Error("误唤醒了其他空间")
	default:
	}
}

type recoveryPushCounter struct{ calls atomic.Int32 }

func (r *recoveryPushCounter) IncPushNotify() { r.calls.Add(1) }

// 订阅通道本身会合并信号，直接统计通知调用次数以捕捉并发续约导致的重复唤醒。
func TestInstanceConcurrentHeartbeatNotifiesExactlyOnce(t *testing.T) {
	reg := runtime.NewRegistry()
	svc := NewInstanceService(nil, reg, nil, nil, nil, 10*time.Second, 30*time.Second)
	notifier := NewChangeNotifier(nil, nil, longpoll.NewHub(), nil, reg, nil)
	counter := &recoveryPushCounter{}
	notifier.SetMetrics(counter)
	svc.SetNotifier(notifier)
	now := time.Now().UTC()
	if _, err := reg.Register(&runtime.Instance{Namespace: "prod", ServerID: "a"}, time.Minute, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	reg.SweepExpired(now, 15*time.Second, 30*time.Second, 120*time.Second)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 32 {
		wg.Go(func() {
			<-start
			if _, err := svc.Heartbeat("prod", "a"); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	if got := counter.calls.Load(); got != 1 {
		t.Fatalf("并发恢复只应唤醒一次，实际 %d", got)
	}
}

// fakeRecoverySink 记录自动消解调用（FR-232 接线测试用）。
type fakeRecoverySink struct {
	calls []string
}

func (f *fakeRecoverySink) AutoResolveAlerts(ns, serverID string) (int64, error) {
	f.calls = append(f.calls, ns+"/"+serverID)
	return 0, nil
}

// seedActiveServer 建一个 active 的 namespace + server 行，供注册 / 心跳的运行资格校验放行。
func seedActiveServer(t *testing.T, svc *InstanceService, nsCode, serverID string) {
	t.Helper()
	ns := model.Namespace{Code: nsCode, Name: nsCode, Lifecycle: model.NamespaceLifecycleActive}
	if err := svc.db.Create(&ns).Error; err != nil {
		t.Fatalf("建 namespace 失败: %v", err)
	}
	if err := svc.db.Create(&model.Server{NamespaceID: ns.ID, ServerID: serverID, Kind: model.ServerKindBackend}).Error; err != nil {
		t.Fatalf("建 server 失败: %v", err)
	}
}

// TestFR232RecoveryTriggersAutoResolveOnRealPaths 是 FR-232 的**接线**测试：走真实的
// Register / Heartbeat 与真实 SweepExpired 推进状态，验证「非 online → online」确实触发自动消解。
//
// 该测试专门堵住此前只测 dispatchAlerts 分支、却漏掉「该分支在生产永不可达」的假绿：
// 恢复 online 由注册 / 心跳直接置位、不经健康扫描的 Sweep 输出，故触发必须挂在 InstanceService。
func TestFR232RecoveryTriggersAutoResolveOnRealPaths(t *testing.T) {
	svc, reg, _ := newOfflineTestStack(t)
	seedActiveServer(t, svc, "prod", "rec-1")
	sink := &fakeRecoverySink{}
	svc.SetRecoverySink(sink)

	// 1) 首次注册（全新实例，注册前不存在）→ 不算恢复。
	if _, err := svc.Register(regParams("rec-1")); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if len(sink.calls) != 0 {
		t.Fatalf("首次注册不应触发自动消解，实际 %v", sink.calls)
	}

	// 2) 已 online 时心跳 → 不算恢复。
	if _, err := svc.Heartbeat("prod", "rec-1"); err != nil {
		t.Fatalf("心跳失败: %v", err)
	}
	if len(sink.calls) != 0 {
		t.Fatalf("已 online 续约不应触发自动消解，实际 %v", sink.calls)
	}

	// 3) 真实 SweepExpired 把它推进到 degraded（非 online）——模拟漏心跳。
	reg.SweepExpired(time.Now().UTC().Add(20*time.Second), 15*time.Second, 30*time.Second, 120*time.Second)
	got := reg.Get("prod", "rec-1")
	if got == nil || got.Status == runtime.StatusOnline {
		t.Fatalf("SweepExpired 后应处于非 online，实际 %+v", got)
	}

	// 4) 心跳翻回 online → 触发自动消解（核心断言）。
	if _, err := svc.Heartbeat("prod", "rec-1"); err != nil {
		t.Fatalf("恢复心跳失败: %v", err)
	}
	if len(sink.calls) != 1 || sink.calls[0] != "prod/rec-1" {
		t.Fatalf("恢复心跳应触发一次自动消解，实际 %v", sink.calls)
	}

	// 5) 再次心跳（已 online）→ 不再触发。
	if _, err := svc.Heartbeat("prod", "rec-1"); err != nil {
		t.Fatalf("二次心跳失败: %v", err)
	}
	if len(sink.calls) != 1 {
		t.Fatalf("已恢复后重复心跳不应再触发，实际 %v", sink.calls)
	}

	// 6) 再推进非 online，经**重新注册**（同址重连）翻回 online → 触发恢复（Register 路径）。
	reg.SweepExpired(time.Now().UTC().Add(20*time.Second), 15*time.Second, 30*time.Second, 120*time.Second)
	if _, err := svc.Register(regParams("rec-1")); err != nil {
		t.Fatalf("重注册失败: %v", err)
	}
	if len(sink.calls) != 2 {
		t.Fatalf("重注册恢复应再触发一次，实际 %v", sink.calls)
	}
}
