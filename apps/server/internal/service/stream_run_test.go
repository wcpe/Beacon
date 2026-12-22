package service_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/config"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/longpoll"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/sse"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

// streamSqliteStack 用内存 sqlite 装配 SSE 推送编排所需依赖（无需 MySQL，CGO sqlite 即可）。
// 返回推送编排器、注册表与唤醒器（拓扑 watch 测试用 notifier.NotifyTopologyChange 触发）。
func streamSqliteStack(t *testing.T) (*service.StreamService, *runtime.Registry, *service.ChangeNotifier) {
	t.Helper()
	db, err := store.Open(config.DatabaseConfig{
		Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared",
		MaxOpenConns: 1, MaxIdleConns: 1, ConnMaxLifetimeSec: 300,
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	t.Cleanup(func() { store.Close(db) })

	auditRepo := repository.NewAuditLogRepository(db)
	reg := runtime.NewRegistry()
	topologyHub := longpoll.NewHub()
	commandHub := longpoll.NewHub()
	// 设置服务（FR-61）：保活间隔取 longpoll.max-hold-ms（默认 30s），测试短时完成不触发心跳、不依赖保活。
	settingsSvc, err := service.NewSettingsService(db, repository.NewSettingRepository(db), auditRepo)
	if err != nil {
		t.Fatalf("装配设置服务失败: %v", err)
	}
	streamSvc := service.NewStreamService(reg, topologyHub, commandHub, settingsSvc)
	notifier := service.NewChangeNotifier(topologyHub, commandHub)
	return streamSvc, reg, notifier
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

// TestStreamRunCommandPendingEmit 命令待办唤醒（FR-39）：转直播后 NotifyCommand → 流近实时发 command-pending（无 data）。
func TestStreamRunCommandPendingEmit(t *testing.T) {
	stream, _, notifier := streamSqliteStack(t)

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
