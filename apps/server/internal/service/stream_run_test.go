package service_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/config"
	"github.com/wcpe/Beacon/apps/server/internal/merge"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/longpoll"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/sse"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

// streamSqliteStack 用内存 sqlite 装配 SSE 推送编排所需的全套依赖（无需 MySQL，CGO sqlite 即可）。
// 返回配置服务、推送编排器、注册表与拓扑唤醒器（拓扑 watch 测试用 notifier.NotifyTopologyChange 触发）。
func streamSqliteStack(t *testing.T) (*service.ConfigService, *service.StreamService, *runtime.Registry, *service.ChangeNotifier) {
	t.Helper()
	// 每个测试一个独立内存库（cache=shared 让多连接共享同一内存库）。
	db, err := store.Open(config.DatabaseConfig{
		Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared",
		MaxOpenConns: 1, MaxIdleConns: 1, ConnMaxLifetimeSec: 300,
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	t.Cleanup(func() { store.Close(db) })

	configRepo := repository.NewConfigItemRepository(db, noEncryptCipher())
	fileRepo := repository.NewFileObjectRepository(db)
	overrideSetRepo := repository.NewFileOverrideSetRepository(db)
	// 配置生效解析、文件树 / 覆盖集投递与唤醒器的 zone 反查都读新真源 server.zone_id（旧 zone_assignment 已退役）
	placementRepo := repository.NewServerPlacementRepository(db)
	auditRepo := repository.NewAuditLogRepository(db)
	reg := runtime.NewRegistry()
	hub := longpoll.NewHub()
	fileHub := longpoll.NewHub()
	topologyHub := longpoll.NewHub()
	// 命令待办唤醒（FR-39）：流与唤醒器须共用同一 commandHub，notifier.NotifyCommand 才能驱动流发 command-pending。
	commandHub := longpoll.NewHub()

	effSvc := service.NewEffectiveService(configRepo, placementRepo, nil, nil, hub)
	fileEffSvc := service.NewFileEffectiveService(fileRepo, placementRepo, fileHub)
	ovrEffSvc := service.NewOverrideEffectiveService(overrideSetRepo, fileRepo, placementRepo, fileHub)
	// 设置服务（FR-61）：保活间隔取 longpoll.max-hold-ms（默认 30s），测试短时完成不触发心跳、不依赖保活。
	settingsSvc, err := service.NewSettingsService(db, repository.NewSettingRepository(db), auditRepo)
	if err != nil {
		t.Fatalf("装配设置服务失败: %v", err)
	}
	streamSvc := service.NewStreamService(effSvc, fileEffSvc, ovrEffSvc, reg, hub, fileHub, topologyHub, commandHub, settingsSvc)

	notifier := service.NewChangeNotifier(hub, fileHub, topologyHub, commandHub, reg, placementRepo)
	cfgSvc := service.NewConfigService(db, configRepo, repository.NewConfigRevisionRepository(db, noEncryptCipher()), auditRepo)
	cfgSvc.SetNotifier(notifier)
	return cfgSvc, streamSvc, reg, notifier
}

// recordingSink 记录收到的事件，供测试断言（线程安全）。
type recordingSink struct {
	mu     sync.Mutex
	events []sse.Event
	ch     chan sse.Event
}

func newRecordingSink() *recordingSink {
	return &recordingSink{ch: make(chan sse.Event, 32)}
}

func (s *recordingSink) Send(e sse.Event) error {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
	s.ch <- e
	return nil
}

// waitFor 在期限内等待一条满足条件的事件。
func (s *recordingSink) waitFor(t *testing.T, timeout time.Duration, pred func(sse.Event) bool) sse.Event {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case e := <-s.ch:
			if pred(e) {
				return e
			}
		case <-deadline:
			t.Fatal("等待目标事件超时")
			return sse.Event{}
		}
	}
}

func createGlobalConfig(t *testing.T, cfg *service.ConfigService, content string) uint {
	t.Helper()
	it, err := cfg.Create(service.CreateConfigParams{
		Namespace: "prod", Group: model.GlobalGroupCode, DataID: "app.yml",
		ScopeLevel: model.ScopeGlobal, Format: merge.FormatYAML, Content: content, Operator: "admin",
	})
	if err != nil {
		t.Fatalf("建全局配置失败: %v", err)
	}
	return it.ID
}

// TestStreamRunReconcileThenReady 连接即对账：上报空 md5、库里有配置 → 先补发 config-changed，再发 ready。
func TestStreamRunReconcileThenReady(t *testing.T) {
	cfg, stream, _, _ := streamSqliteStack(t)
	createGlobalConfig(t, cfg, "k: 1\n")

	sink := newRecordingSink()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = stream.Run(ctx, "prod", "s1", "", service.ChannelMD5{}, sink) }()

	// 应先补发 config-changed（携带新 md5），随后 ready。
	cfgEvt := sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventConfigChanged })
	if cfgEvt.MD5 == "" {
		t.Fatal("config-changed 应携带新 md5")
	}
	sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventReady })
}

// TestStreamRunLivePushOnPublish 转直播后发布 → 经唤醒重算推 config-changed（不丢更新）。
func TestStreamRunLivePushOnPublish(t *testing.T) {
	cfg, stream, _, _ := streamSqliteStack(t)
	id := createGlobalConfig(t, cfg, "k: 1\n")

	// 先用空 md5 的探针流取当前配置 md5（首个 config-changed 即携带它），再据此模拟"agent 已对齐"。
	cur := probeCurrentConfigMD5(t, stream)

	// agent 已对齐：开流上报当前 md5 → 对账无补发，直接 ready，随后转直播。
	sink := newRecordingSink()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = stream.Run(ctx, "prod", "s1", "", service.ChannelMD5{Config: cur}, sink) }()
	sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventReady })

	// 直播阶段发布 → 应近实时收到 config-changed，且携带新 md5（≠ 旧）。
	if _, err := service.ApplyConfigPublishForTest(cfg, id, "k: 2\n", "admin", "改", ""); err != nil {
		t.Fatalf("发布失败: %v", err)
	}
	evt := sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventConfigChanged })
	if evt.MD5 == cur {
		t.Fatalf("直播事件应携带变更后的新 md5，实际仍为旧值 %q", cur)
	}
}

// TestStreamRunCommandPendingEmit 命令待办唤醒（FR-39）：转直播后 NotifyCommand → 流近实时发 command-pending（无 data）。
func TestStreamRunCommandPendingEmit(t *testing.T) {
	_, stream, _, notifier := streamSqliteStack(t)

	sink := newRecordingSink()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = stream.Run(ctx, "prod", "s1", "", service.ChannelMD5{}, sink) }()
	// 先 ready 进入直播，再触发命令待办唤醒。
	sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventReady })

	notifier.NotifyCommand("prod", "s1")
	evt := sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventCommandPending })
	if evt.Type != sse.EventCommandPending {
		t.Fatalf("应收到 command-pending 事件，实际 %q", evt.Type)
	}
}

// probeCurrentConfigMD5 用空 md5 开一条临时流取当前配置 md5（首个 config-changed 携带），取到即取消。
func probeCurrentConfigMD5(t *testing.T, stream *service.StreamService) string {
	t.Helper()
	sink := newRecordingSink()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = stream.Run(ctx, "prod", "s1", "", service.ChannelMD5{}, sink) }()
	evt := sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventConfigChanged })
	if evt.MD5 == "" {
		t.Fatal("探针流应取到当前配置 md5")
	}
	return evt.MD5
}

// TestStreamRunConfigDeliveryOffSilencesChannels 是 FR-284 的回归钉：
// 配置下发能力关闭时，推送流对 config/file/override 三通道完全静默——即使库里有配置、
// agent 上报的 md5 为空（本地无快照），连接即对账也不得补发 config-changed，
// 否则 agent 会被触发去拉已 404 的配置端点并把 404 误读成身份失效、反复重新注册。
// 拓扑与命令通道是核心能力，不受开关影响（本用例隐式覆盖：流本身仍建立并发 ready）。
func TestStreamRunConfigDeliveryOffSilencesChannels(t *testing.T) {
	cfg, stream, _, _ := streamSqliteStack(t)
	stream.SetConfigDeliveryFeature(func() bool { return false })
	firstID := createGlobalConfig(t, cfg, "k: 1\n")

	sink := newRecordingSink()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = stream.Run(ctx, "prod", "s1", "", service.ChannelMD5{}, sink) }()

	// 对账期间不得补发三通道事件（开启态下这里会先出 config-changed）；
	// topology-changed 属核心能力通道，允许出现——收集到 ready 为止逐条检查。
	for {
		e := sink.waitFor(t, 2*time.Second, func(ev sse.Event) bool {
			return ev.Type == sse.EventConfigChanged || ev.Type == sse.EventFileChanged ||
				ev.Type == sse.EventOverrideChanged || ev.Type == sse.EventReady
		})
		if e.Type == sse.EventReady {
			break
		}
		t.Fatalf("关闭态下不应补发 %q 事件", e.Type)
	}

	// 直播阶段发布配置也不应推出 config-changed：用一小段窗口断言静默（对照组由既有用例覆盖开启态）。
	if _, err := service.ApplyConfigPublishForTest(cfg, firstID, "k: 3\n", "admin", "改", ""); err != nil {
		t.Fatalf("发布失败: %v", err)
	}
	select {
	case e := <-sink.ch:
		if e.Type == sse.EventConfigChanged || e.Type == sse.EventFileChanged || e.Type == sse.EventOverrideChanged {
			t.Fatalf("关闭态下不应收到 %q 事件", e.Type)
		}
	case <-time.After(500 * time.Millisecond):
		// 静默符合预期
	}
}

// TestStreamRunConfigDeliveryOnEmitsAsBefore 是上一条的对照：显式开启时行为与旧一致（对账补发）。
func TestStreamRunConfigDeliveryOnEmitsAsBefore(t *testing.T) {
	cfg, stream, _, _ := streamSqliteStack(t)
	stream.SetConfigDeliveryFeature(func() bool { return true })
	createGlobalConfig(t, cfg, "k: 1\n")

	sink := newRecordingSink()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = stream.Run(ctx, "prod", "s1", "", service.ChannelMD5{}, sink) }()

	sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventConfigChanged })
	sink.waitFor(t, 2*time.Second, func(e sse.Event) bool { return e.Type == sse.EventReady })
}
