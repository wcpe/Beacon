package runtime

import (
	"context"
	"log/slog"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/runtime/alert"
)

// TopologyNotifier 是拓扑变更唤醒的窄回调（由 service.ChangeNotifier 实现，可选注入）。
// 定义在 runtime 以避免 runtime→service 反向依赖（守循环依赖红线）。
type TopologyNotifier interface {
	NotifyTopologyChange(namespace string)
}

// HealthSettings 是健康扫描对运维设置的窄读依赖（由 service.SettingsService 实现，FR-61）。
// 定义在 runtime 以避免 runtime→service 反向依赖（守循环依赖红线）；每轮扫描读最新值即热生效。
type HealthSettings interface {
	GetInt(key string) int
}

// HealthScanner 是单个后台 goroutine，定期按陈旧度推进实例健康状态机并对异常转移主动告警（FR-28）。
// 健康阈值 / 扫描周期不再启动期固定：每轮从设置 store 读最新值热生效（FR-61，见 ADR-0038）。
type HealthScanner struct {
	registry         *Registry
	settings         HealthSettings
	dispatcher       *alert.Dispatcher
	topologyNotifier TopologyNotifier // 可选，离开可用集合（转 lost/offline）时唤醒拓扑 watch（FR-29）
}

// NewHealthScanner 构造健康扫描器（settings 提供热改阈值 / 扫描周期，dispatcher 收口告警通道扇出）。
func NewHealthScanner(registry *Registry, settings HealthSettings, dispatcher *alert.Dispatcher) *HealthScanner {
	return &HealthScanner{
		registry:   registry,
		settings:   settings,
		dispatcher: dispatcher,
	}
}

// SetTopologyNotifier 注入拓扑唤醒器（启动时装配；未注入则不唤醒拓扑 watch）。
func (s *HealthScanner) SetTopologyNotifier(n TopologyNotifier) {
	s.topologyNotifier = n
}

// 健康相关热改设置 key（与 service.SettingsService 同字面值，FR-61）。
// 在 runtime 本地声明避免 runtime→service 反向依赖（守循环依赖红线）；service 侧白名单为同一字面真源。
const (
	keyHealthDegradedAfterSec  = "health.degraded-after-sec"
	keyHealthTTLSec            = "health.ttl-sec"
	keyHealthOfflineGraceSec   = "health.offline-grace-sec"
	keyHealthScanIntervalSec   = "health.scan-interval-sec"
	keyHealthRepeatIntervalSec = "alert.health-repeat-interval-sec"
)

// Run 启动扫描循环，直到 ctx 取消。每轮从设置 store 读最新阈值热生效；
// 扫描周期变化则重置 ticker（FR-61，注意先 Stop 再新建避免漏 / 抢 tick）。
func (s *HealthScanner) Run(ctx context.Context) {
	scanInterval := s.scanIntervalDur()
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	slog.Info("健康扫描已启动", "扫描周期", scanInterval.String())
	for {
		select {
		case <-ctx.Done():
			slog.Info("健康扫描已停止")
			return
		case now := <-ticker.C:
			degradedAfter := time.Duration(s.settings.GetInt(keyHealthDegradedAfterSec)) * time.Second
			ttl := time.Duration(s.settings.GetInt(keyHealthTTLSec)) * time.Second
			offlineGrace := time.Duration(s.settings.GetInt(keyHealthOfflineGraceSec)) * time.Second
			// 锁内仅推进状态、返回变更快照；告警分发在锁外（避免 HTTP IO 持锁，守三锁不嵌套）
			changed := s.registry.SweepExpired(now.UTC(), degradedAfter, ttl, offlineGrace)
			for _, inst := range changed {
				level := slog.LevelWarn
				if inst.Status == StatusDegraded {
					level = slog.LevelInfo
				}
				slog.Log(ctx, level, "实例健康状态变更",
					"namespace", inst.Namespace, "serverId", inst.ServerID, "旧状态", inst.PrevStatus, "状态", inst.Status,
					"心跳年龄", now.Sub(inst.LastHeartbeat), "degradedAfter", degradedAfter, "ttl", ttl, "offlineGrace", offlineGrace)
			}
			// 拓扑订阅先收到状态变化，不等待告警通道的外部调用。
			s.notifyTopology(changed)
			s.dispatchAlerts(ctx, changed)

			// 扫描周期热改：与当前 ticker 周期不一致则重置（先 Stop 再 NewTicker，下一轮按新周期）。
			if next := s.scanIntervalDur(); next != scanInterval {
				ticker.Stop()
				ticker = time.NewTicker(next)
				slog.Info("健康扫描周期已热更新", "旧周期", scanInterval.String(), "新周期", next.String())
				scanInterval = next
			}
		}
	}
}

// scanIntervalDur 取当前健康扫描周期（从设置 store 读，单位秒；非正则回退 1s 避免 NewTicker panic）。
func (s *HealthScanner) scanIntervalDur() time.Duration {
	sec := s.settings.GetInt(keyHealthScanIntervalSec)
	if sec <= 0 {
		sec = 1
	}
	return time.Duration(sec) * time.Second
}

// dispatchAlerts 对进入**失联级**异常态（lost/offline）的变更触发告警；恢复 online 不告警（避免噪音，FR-28）。
// degraded 是提示级（心跳陈旧但未达 TTL，一次网络抖动即会刷出多条）不单独告警（真机降噪）：
// 过滤放在本函数内而非 isAbnormal —— isAbnormal 的语义是「健康判定异常」，仍被别处复用，
// 收窄它会把与告警无关的健康判定一并改掉。
// 恢复 online 的自动消解（FR-232）不在此处：恢复由心跳 / 重注册直接置位、不经本 Sweep 输出，
// 故其收敛触发挂在 InstanceService.Register / Heartbeat（真正的恢复写点），见该处注释。
func (s *HealthScanner) dispatchAlerts(ctx context.Context, changed []*Instance) {
	for _, inst := range changed {
		if !isAbnormal(inst.Status) {
			continue
		}
		// degraded 不告警（真机降噪）：它只是心跳变陈旧的提示，随后要么自行恢复、要么转 lost 由后者告警，
		// 单独派发只会产生「degraded 抖动刷屏」的噪音（FR-232 收敛也救不了跨实例的多条）。
		if inst.Status == StatusDegraded {
			continue
		}
		at := time.Now()
		a := alert.Alert{
			Namespace:  inst.Namespace,
			ServerID:   inst.ServerID,
			Address:    inst.Address,
			PrevStatus: inst.PrevStatus,
			Status:     inst.Status,
			At:         at.UTC(),
		}
		// 首次失联必提醒；只在同一次失联升级时热读间隔。两个状态都要扇出给留痕通道。
		if inst.Status == StatusLost {
			s.registry.noteLostReminder(inst, at)
		} else if inst.PrevStatus == StatusLost && !inst.lostReminderAt.IsZero() {
			interval := time.Duration(s.settings.GetInt(keyHealthRepeatIntervalSec)) * time.Second
			a.SuppressReminder = interval > 0 && at.Sub(inst.lostReminderAt) < interval
		}
		s.dispatcher.Dispatch(ctx, a)
	}
}

// notifyTopology 对发生健康状态变更的实例所属 namespace 去重后逐个唤醒拓扑 watch（FR-29）。
// 摘要去重在 StreamService：此处宁可多唤醒（同 namespace 仅唤醒一次），真变才推由订阅侧重算判定。
func (s *HealthScanner) notifyTopology(changed []*Instance) {
	if s.topologyNotifier == nil || len(changed) == 0 {
		return
	}
	seen := make(map[string]struct{}, len(changed))
	for _, inst := range changed {
		if _, ok := seen[inst.Namespace]; ok {
			continue
		}
		seen[inst.Namespace] = struct{}{}
		s.topologyNotifier.NotifyTopologyChange(inst.Namespace)
	}
}

// isAbnormal 判断状态是否属需告警的异常集合。
func isAbnormal(status string) bool {
	switch status {
	case StatusDegraded, StatusLost, StatusOffline:
		return true
	default:
		return false
	}
}
