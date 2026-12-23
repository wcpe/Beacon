package service

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/roster"
)

// fakeConnEnqueuer 捕获入队的连接事件，可模拟队列满。
type fakeConnEnqueuer struct {
	events []model.ConnEvent
	full   bool
}

func (f *fakeConnEnqueuer) Enqueue(rows []model.ConnEvent) bool {
	if f.full {
		return false
	}
	f.events = append(f.events, rows...)
	return true
}

// fakeReconciler 记录对账调用并提供名册重建数据。
type fakeReconciler struct {
	mu         sync.Mutex
	closeCalls []reconcileReq
	openConns  []repository.OpenConn
}

func (f *fakeReconciler) CloseOrphans(nsID uint, proxy string, before time.Time, _ int) (int64, error) {
	f.mu.Lock()
	f.closeCalls = append(f.closeCalls, reconcileReq{namespaceID: nsID, proxyServerID: proxy, before: before})
	f.mu.Unlock()
	return 1, nil
}

func (f *fakeReconciler) ListOpenConnections(_ int) ([]repository.OpenConn, error) {
	return f.openConns, nil
}

func proxyID(ns uint, server string) agentauth.Identity {
	return agentauth.Identity{NamespaceID: ns, Namespace: "prod", ServerID: server, Kind: model.ServerKindProxy}
}

func connInput(kind, connID, player, firstBackend string) ConnEventInput {
	return ConnEventInput{Kind: kind, ConnID: connID, PlayerUUID: player, FirstBackend: firstBackend}
}

// uuid7 构造内嵌指定毫秒时间的 UUIDv7 文本（测试用，seq 保后半段唯一）。
func uuid7(ms int64, seq string) string {
	const d = "0123456789abcdef"
	h := func(b byte) string { return string([]byte{d[b>>4], d[b&0x0f]}) }
	p := h(byte(ms>>40)) + h(byte(ms>>32)) + h(byte(ms>>24)) + h(byte(ms>>16)) + "-" + h(byte(ms>>8)) + h(byte(ms))
	return p + "-7abc-8def-" + (seq + "000000000000")[:12]
}

func newConnSvc(enq *fakeConnEnqueuer, rec *fakeReconciler) (*ConnIngestService, *roster.Store) {
	rs := roster.NewStore()
	s := NewConnIngestService(enq, rs, rec)
	return s, rs
}

// TestConnIngestAcceptsAndDrivesRoster 校验 open 登记名册、close 摘除名册、accepted 计数正确。
func TestConnIngestAcceptsAndDrivesRoster(t *testing.T) {
	enq := &fakeConnEnqueuer{}
	s, rs := newConnSvc(enq, &fakeReconciler{})
	nowMs := time.Now().UTC().UnixMilli()

	res, err := s.Ingest(ConnBatchParams{
		Identity: proxyID(1, "proxy-1"), BootID: "boot-a",
		Events: []ConnEventInput{connInput(model.ConnEventKindOpen, uuid7(nowMs, "a1"), "alice", "game-3")},
	})
	if err != nil || res.Accepted != 1 {
		t.Fatalf("open 应 accepted=1，实际 %+v err=%v", res, err)
	}
	if loc, ok := rs.Resolve("alice"); !ok || loc.ServerID != "game-3" {
		t.Fatalf("open 应登记 alice→game-3，实际 %+v ok=%v", loc, ok)
	}

	if _, err := s.Ingest(ConnBatchParams{
		Identity: proxyID(1, "proxy-1"), BootID: "boot-a",
		Events: []ConnEventInput{{Kind: model.ConnEventKindClose, ConnID: uuid7(nowMs, "a1"), PlayerUUID: "alice", ClosedAtMs: nowMs + 1000}},
	}); err != nil {
		t.Fatalf("close 失败: %v", err)
	}
	if _, ok := rs.Resolve("alice"); ok {
		t.Fatalf("close 应摘除 alice")
	}
	if len(enq.events) != 2 {
		t.Fatalf("应入队 2 条事件，实际 %d", len(enq.events))
	}
}

// TestConnIngestQueueFull429 校验入队满回 429、名册不变。
func TestConnIngestQueueFull429(t *testing.T) {
	enq := &fakeConnEnqueuer{full: true}
	s, rs := newConnSvc(enq, &fakeReconciler{})
	nowMs := time.Now().UTC().UnixMilli()
	_, err := s.Ingest(ConnBatchParams{
		Identity: proxyID(1, "proxy-1"), BootID: "boot-a",
		Events: []ConnEventInput{connInput(model.ConnEventKindOpen, uuid7(nowMs, "b1"), "bob", "game-1")},
	})
	if err != apperr.ErrConnIngestBusy {
		t.Fatalf("队列满应回 conn_ingest_busy，实际 %v", err)
	}
	if _, ok := rs.Resolve("bob"); ok {
		t.Fatalf("429 时名册不应更新")
	}
}

// TestConnIngestRejectsNonProxy 校验非 proxy 身份拒 400。
func TestConnIngestRejectsNonProxy(t *testing.T) {
	s, _ := newConnSvc(&fakeConnEnqueuer{}, &fakeReconciler{})
	id := proxyID(1, "game-1")
	id.Kind = model.ServerKindBackend
	if _, err := s.Ingest(ConnBatchParams{Identity: id, Events: nil}); err != apperr.ErrInvalidParam {
		t.Fatalf("非 proxy 应拒 400，实际 %v", err)
	}
}

func captureConnWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &logs
}

// TestConnIngestLongSession 跨日换服、退出仍沿用登录日分片，旧信封不根据会话年龄提示钟差。
func TestConnIngestLongSession(t *testing.T) {
	logs := captureConnWarnings(t)
	enq := &fakeConnEnqueuer{}
	s, rs := newConnSvc(enq, &fakeReconciler{})
	opened := time.Date(2026, 6, 1, 23, 30, 0, 0, time.UTC)
	now := opened
	s.now = func() time.Time { return now }
	connID := uuid7(opened.UnixMilli(), "ac")
	batch := ConnBatchParams{Identity: proxyID(1, "proxy-1"), Events: []ConnEventInput{
		{Kind: model.ConnEventKindOpen, ConnID: connID, PlayerUUID: "uuid-a", PlayerName: "Alice"},
	}}
	submit := func() {
		t.Helper()
		res, err := s.Ingest(batch)
		if err != nil || res.Accepted != 1 {
			t.Fatalf("会话时长 %s 应受理：%+v，错误 %v", now.Sub(opened), res, err)
		}
		if logs.Len() != 0 {
			t.Errorf("长会话不应触发时钟提示：%s", logs)
			logs.Reset()
		}
	}
	submit()
	now = opened.Add(56 * time.Minute)
	batch.Events[0].FirstBackend = "game-1"
	submit()
	now = opened.Add(25 * time.Hour)
	batch.AgentTimeMs = now.UnixMilli()
	batch.Events[0].LastBackend = "game-2"
	enq.full = true
	if _, err := s.Ingest(batch); err != apperr.ErrConnIngestBusy {
		t.Fatalf("换服入队满应返回 429：%v", err)
	}
	if loc, ok := rs.Resolve("uuid-a"); !ok || loc.ServerID != "game-1" {
		t.Fatalf("入队满不应更新名册：%+v", loc)
	}
	enq.full = false
	now = now.Add(5 * time.Second)
	batch.AgentTimeMs = now.UnixMilli()
	submit()
	if loc, ok := rs.ResolvePlayer("Alice"); !ok || loc.ServerID != "game-2" {
		t.Fatalf("跨日换服后应更新名册：%+v", loc)
	}
	now = now.Add(time.Minute)
	batch.AgentTimeMs = now.UnixMilli()
	batch.Events[0].Kind = model.ConnEventKindClose
	batch.Events[0].ClosedAtMs = now.UnixMilli()
	submit()
	if rs.Count() != 0 || len(enq.events) != 4 || enq.events[3].ClosedAtMs != now.UnixMilli() {
		t.Fatalf("关闭后名册应清空且关闭时间不变：%+v", enq.events)
	}
	db := openArchiveTestDB(t, "conn_hot")
	repo := repository.NewConnDetailRepository(db)
	for _, ev := range enq.events {
		if ev.ConnID != connID || ev.OpenedAtMs != opened.UnixMilli() {
			t.Fatalf("跨日事件必须沿用登录日分片：%+v", ev)
		}
		if _, err := repo.FlushDaily([]model.ConnEvent{ev}); err != nil {
			t.Fatalf("跨日事件落库失败：%v", err)
		}
	}
	row, err := repo.FindByConnID(connID)
	if err != nil || row == nil || row.Status != model.ConnStatusClosed || row.LastBackendServerID != "game-2" ||
		row.DurationMs == nil || *row.DurationMs != now.Sub(opened).Milliseconds() {
		t.Fatalf("应在登录日表更新后端和关闭时长：%+v %v", row, err)
	}
	if db.Migrator().HasTable("conn_detail_20260602") || db.Migrator().HasTable("conn_detail_20260603") {
		t.Fatal("不应按换服日或退出日建表")
	}
}

// TestConnIngestShardValidation 即使时间前缀可读，也不能接受版本、变体或其余字段损坏的连接标识。
func TestConnIngestShardValidation(t *testing.T) {
	enq := &fakeConnEnqueuer{}
	s, rs := newConnSvc(enq, &fakeReconciler{})
	id := uuid7(time.Now().UnixMilli(), "ad")
	for _, bad := range []string{"bad", id[:13], strings.Replace(id, "-7abc", "-4abc", 1), strings.Replace(id, "-8def", "-cdef", 1), id[:35] + "z", id + "0"} {
		_, err := s.Ingest(ConnBatchParams{Identity: proxyID(1, "proxy-1"), Events: []ConnEventInput{connInput(model.ConnEventKindOpen, bad, "alice", "game-1")}})
		if err != apperr.ErrInvalidParam || len(enq.events) != 0 || rs.Count() != 0 {
			t.Fatalf("非法连接标识 %q 应拒绝整批且不产生副作用：%v", bad, err)
		}
	}
}

// TestConnIngestClockSkewDrops 校验陌生连接的分片超 24 小时时丢弃，不入队。
func TestConnIngestClockSkewDrops(t *testing.T) {
	enq := &fakeConnEnqueuer{}
	s, _ := newConnSvc(enq, &fakeReconciler{})
	staleMs := time.Now().UTC().Add(-48 * time.Hour).UnixMilli()
	res, err := s.Ingest(ConnBatchParams{
		Identity: proxyID(1, "proxy-1"), BootID: "boot-a",
		Events: []ConnEventInput{connInput(model.ConnEventKindOpen, uuid7(staleMs, "c1"), "carol", "game-1")},
	})
	if err != nil {
		t.Fatalf("不应报错（丢弃而非拒批）: %v", err)
	}
	if res.Accepted != 0 || len(enq.events) != 0 {
		t.Fatalf("超 24h 偏移事件应被丢弃，实际 accepted=%d 入队=%d", res.Accepted, len(enq.events))
	}
}

// TestConnIngestBatchSkew 收发差带符号、严格超阈值才提示一次；时间与热设置均按批取快照。
func TestConnIngestBatchSkew(t *testing.T) {
	logs := captureConnWarnings(t)
	s, _ := newConnSvc(&fakeConnEnqueuer{}, &fakeReconciler{})
	now := time.Date(2026, 6, 3, 0, 30, 0, 999999, time.UTC)
	var clockCalls, settingCalls int
	s.now = func() time.Time { clockCalls++; return now }
	var limit time.Duration
	s.SetTimingProvider(func() (time.Duration, int) { settingCalls++; return limit, 7 })
	batch := ConnBatchParams{Identity: proxyID(1, "proxy-1"), Events: []ConnEventInput{
		connInput(model.ConnEventKindOpen, uuid7(now.UnixMilli(), "a"), "alice", "game-1"),
		connInput(model.ConnEventKindOpen, uuid7(now.UnixMilli(), "b"), "bob", "game-2"),
	}}
	for _, tc := range []struct {
		diffMs int64
		limit  time.Duration
		warn   bool
	}{
		{300000, 5 * time.Minute, false}, {-300000, 5 * time.Minute, false},
		{300001, 5 * time.Minute, true}, {-300001, 5 * time.Minute, true},
		{300001, 6 * time.Minute, false}, {1001, time.Second, true},
		{-90000000, time.Second, true},
	} {
		limit = tc.limit
		batch.AgentTimeMs = now.UnixMilli() - tc.diffMs
		logs.Reset()
		clockCalls, settingCalls = 0, 0
		res, err := s.Ingest(batch)
		if err != nil || res.Accepted != 2 || clockCalls != 1 || settingCalls != 1 {
			t.Fatalf("每批只读一次时钟和设置，差值不影响入队：%+v %v，调用 %d/%d", res, err, clockCalls, settingCalls)
		}
		if tc.warn {
			if strings.Count(logs.String(), "传输延迟") != 1 || !strings.Contains(logs.String(), fmt.Sprintf("接收减发送毫秒=%d", tc.diffMs)) {
				t.Errorf("收发差 %d 应有一次带符号的提示：%s", tc.diffMs, logs)
			}
		} else if logs.Len() != 0 {
			t.Errorf("收发差 %d 未超过 %v，不应提示：%s", tc.diffMs, limit, logs)
		}
	}
}

// TestConnIngestShardWindow 新会话允许前后各 24 小时；更早的只有名册精确命中的换服和关闭可续报。
func TestConnIngestShardWindow(t *testing.T) {
	now := time.Date(2026, 6, 3, 0, 30, 0, 0, time.UTC)
	stale := uuid7(now.Add(-25*time.Hour).UnixMilli(), "a1")
	future := uuid7(now.Add(24*time.Hour+time.Millisecond).UnixMilli(), "b2")
	for _, tc := range []struct {
		name    string
		ns      uint
		player  string
		conn    string
		backend string
		kind    string
		accept  int
	}{
		{"恰早一天", 1, "bob", uuid7(now.Add(-24*time.Hour).UnixMilli(), "ab"), "game", "open", 1},
		{"恰晚一天", 1, "bob", uuid7(now.Add(24*time.Hour).UnixMilli(), "ab"), "game", "open", 1},
		{"未来即使命中名册", 1, "future", future, "game", "close", 0},
		{"错空间", 2, "uuid-a", stale, "game", "close", 0},
		{"错玩家", 1, "bob", stale, "game", "open", 0},
		{"不能按名回退", 1, "Alice", stale, "game", "close", 0},
		{"错连接", 1, "uuid-a", uuid7(now.Add(-25*time.Hour).UnixMilli(), "a2"), "game", "close", 0},
		{"旧登录重放", 1, "uuid-a", stale, "", "open", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enq := &fakeConnEnqueuer{}
			s, rs := newConnSvc(enq, &fakeReconciler{})
			s.now = func() time.Time { return now }
			rs.ApplyOpen(1, "uuid-a", "Alice", stale, "lobby")
			rs.ApplyOpen(1, "future", "Future", future, "lobby")
			res, err := s.Ingest(ConnBatchParams{Identity: proxyID(tc.ns, "proxy-1"), AgentTimeMs: now.UnixMilli(), Events: []ConnEventInput{
				connInput(tc.kind, tc.conn, tc.player, tc.backend),
			}})
			if err != nil || res.Accepted != tc.accept || len(enq.events) != tc.accept {
				t.Fatalf("分片守卫结果错误：%+v %v，入队 %d", res, err, len(enq.events))
			}
			if loc, ok := rs.Resolve("uuid-a"); !ok || loc.ServerID != "lobby" || rs.Count() != 2+tc.accept {
				t.Fatalf("不应改变已有名册：%+v", loc)
			}
		})
	}
}

// TestConnIngestExpiredClose 与归档器对齐 UTC 日边界，过期退出只清名册；非法批、背压时都不先清。
func TestConnIngestExpiredClose(t *testing.T) {
	enq := &fakeConnEnqueuer{}
	s, rs := newConnSvc(enq, &fakeReconciler{})
	now := time.Date(2026, 6, 10, 23, 30, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	days := 8
	s.SetTimingProvider(func() (time.Duration, int) { return time.Minute, days })
	id := uuid7(time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC).UnixMilli(), "af")
	rs.ApplyOpen(1, "uuid-a", "Alice", id, "lobby")
	event := connInput(model.ConnEventKindOpen, id, "uuid-a", "game")
	batch := ConnBatchParams{Identity: proxyID(1, "proxy-1"), Events: []ConnEventInput{event}}
	if res, err := s.Ingest(batch); err != nil || res.Accepted != 1 {
		t.Fatalf("归档边界当日仍可换服：%+v %v", res, err)
	}
	days = 7
	batch.Events[0].LastBackend = "other"
	if res, err := s.Ingest(batch); err != nil || res.Accepted != 0 {
		t.Fatalf("保留期缩短后不再写旧表：%+v %v", res, err)
	}
	batch.Events[0].Kind = model.ConnEventKindClose
	batch.Events = append(batch.Events, connInput(model.ConnEventKindOpen, "bad", "bob", "game"))
	if _, err := s.Ingest(batch); err != apperr.ErrInvalidParam || rs.Count() != 1 {
		t.Fatalf("非法批不应提前移除过期连接：%v", err)
	}
	batch.Events[1].ConnID = uuid7(now.UnixMilli(), "bf")
	enq.full = true
	if _, err := s.Ingest(batch); err != apperr.ErrConnIngestBusy {
		t.Fatalf("混合批应背压：%v", err)
	}
	if loc, ok := rs.ResolvePlayer("Alice"); !ok || loc.ServerID != "game" {
		t.Fatalf("过期换服和背压均不应改名册：%+v", loc)
	}
	batch.Events = batch.Events[:1]
	if res, err := s.Ingest(batch); err != nil || res.Accepted != 0 || len(enq.events) != 1 || rs.Count() != 0 {
		t.Fatalf("过期退出只摘名册不入队：%+v %v，入队 %d，名册 %d", res, err, len(enq.events), rs.Count())
	}
}

// TestConnIngestBootChangeTriggersReconcile 校验同 proxy 出现不同 bootId 触发孤儿对账入队。
func TestConnIngestBootChangeTriggersReconcile(t *testing.T) {
	s, _ := newConnSvc(&fakeConnEnqueuer{}, &fakeReconciler{})
	nowMs := time.Now().UTC().UnixMilli()
	base := ConnBatchParams{Identity: proxyID(1, "proxy-1"), Events: []ConnEventInput{connInput(model.ConnEventKindOpen, uuid7(nowMs, "d1"), "dan", "game-1")}}

	base.BootID = "boot-a"
	if _, err := s.Ingest(base); err != nil {
		t.Fatalf("首批失败: %v", err)
	}
	// 首见 boot-a 不应触发对账
	select {
	case <-s.reconcileCh:
		t.Fatalf("首见 bootId 不应触发对账")
	default:
	}

	base.BootID = "boot-b" // proxy 重启
	base.Events = []ConnEventInput{connInput(model.ConnEventKindOpen, uuid7(nowMs+10, "d2"), "dan", "game-1")}
	if _, err := s.Ingest(base); err != nil {
		t.Fatalf("次批失败: %v", err)
	}
	select {
	case req := <-s.reconcileCh:
		if req.proxyServerID != "proxy-1" || req.namespaceID != 1 {
			t.Fatalf("对账请求目标不符: %+v", req)
		}
	default:
		t.Fatalf("bootId 变更应触发对账入队")
	}
}

// TestConnRebuildRoster 校验从 open 连接行重建名册（UUID 与**玩家名**两条索引都要恢复）。
func TestConnRebuildRoster(t *testing.T) {
	rec := &fakeReconciler{openConns: []repository.OpenConn{
		{ConnID: "c1", NamespaceID: 1, ProxyServerID: "proxy-1", PlayerUUID: "uuid-erin", PlayerName: "Erin", FirstBackend: "game-5"},
		{ConnID: "c2", NamespaceID: 1, ProxyServerID: "proxy-1", PlayerUUID: "uuid-frank", PlayerName: "Frank"}, // 无后端 → 回退 proxy
	}}
	s, rs := newConnSvc(&fakeConnEnqueuer{}, rec)
	s.RebuildRoster()
	if loc, ok := rs.Resolve("uuid-erin"); !ok || loc.ServerID != "game-5" {
		t.Fatalf("应重建 erin→game-5，实际 %+v ok=%v", loc, ok)
	}
	if loc, ok := rs.Resolve("uuid-frank"); !ok || loc.ServerID != "proxy-1" {
		t.Fatalf("无后端应回退 proxy-1，实际 %+v ok=%v", loc, ok)
	}
	// 关键：重建必须一并恢复**按名**索引 —— 否则控制面一重启，按玩家寻址的消息就全部落空。
	if loc, ok := rs.ResolvePlayer("Erin"); !ok || loc.ServerID != "game-5" {
		t.Fatalf("重建后按名应可解析 Erin→game-5，实际 %+v ok=%v", loc, ok)
	}
}
