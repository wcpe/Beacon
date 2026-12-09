package repository

import (
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// FR-287 回归钉：跨 namespace 同名服（生产/测试各一台 lobby-1）场景下，
// pinned 复合身份必须精确命中本 namespace 数据，裸键保持既有跨 namespace 合流语义。

// TestMetricPinnedKeyExactMatch 指标日表：pinned 键只返回目标 namespace 的样本，裸键返回全部同名服。
func TestMetricPinnedKeyExactMatch(t *testing.T) {
	db := openRepoSQLite(t, "metric_v2_pinned")
	repo := NewMetricSampleV2Repository(db)
	day := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC)

	prod := rowAt("lobby-1", bucketMs(day, 0))
	prod.NamespaceID = 1
	prod.CPUPctAvg = 30
	test := rowAt("lobby-1", bucketMs(day, 0)) // 同刻——唯一键升级后两行都必须活下来
	test.NamespaceID = 2
	test.CPUPctAvg = 99
	dedup, err := repo.FlushDaily([]model.MetricSampleV2{prod, test})
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if dedup != 0 {
		t.Fatalf("跨 namespace 同刻样本不得互相覆盖（唯一键含 namespace_id），实际去重 %d", dedup)
	}
	fromMs, toMs := bucketMs(day, 0), bucketMs(day, 60)

	rows, err := repo.QueryRange([]ServerKey{{ServerID: "lobby-1", NamespaceID: 1, Pinned: true}}, fromMs, toMs, nil)
	if err != nil || len(rows) != 1 || rows[0].NamespaceID != 1 || rows[0].CPUPctAvg != 30 {
		t.Fatalf("pinned ns1 应只返回生产样本，实际 %+v err=%v", rows, err)
	}
	rows, err = repo.QueryRange([]ServerKey{{ServerID: "lobby-1", NamespaceID: 2, Pinned: true}}, fromMs, toMs, nil)
	if err != nil || len(rows) != 1 || rows[0].NamespaceID != 2 || rows[0].CPUPctAvg != 99 {
		t.Fatalf("pinned ns2 应只返回测试样本，实际 %+v err=%v", rows, err)
	}
	rows, err = repo.QueryRange([]ServerKey{{ServerID: "lobby-1"}}, fromMs, toMs, nil)
	if err != nil || len(rows) != 2 {
		t.Fatalf("裸键应保持合流语义返回 2 行，实际 %d err=%v", len(rows), err)
	}
	// scope 过滤与 pinned 叠加（AND）：scope 不含 pinned namespace 时一行都不返回。
	rows, err = repo.QueryRange([]ServerKey{{ServerID: "lobby-1", NamespaceID: 1, Pinned: true}}, fromMs, toMs, []uint{2})
	if err != nil || len(rows) != 0 {
		t.Fatalf("scope 与 pinned 取交集，应 0 行，实际 %d err=%v", len(rows), err)
	}
}

// TestMetricSameNamespaceDedup 唯一键升级不破坏既有幂等：同 namespace 同服同刻仍去重。
func TestMetricSameNamespaceDedup(t *testing.T) {
	db := openRepoSQLite(t, "metric_v2_dedup_same")
	repo := NewMetricSampleV2Repository(db)
	day := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC)
	a := rowAt("lobby-1", bucketMs(day, 0))
	a.NamespaceID = 1
	b := rowAt("lobby-1", bucketMs(day, 0))
	b.NamespaceID = 1
	dedup, err := repo.FlushDaily([]model.MetricSampleV2{a, b})
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if dedup != 1 {
		t.Fatalf("同 namespace 同刻补报必须按唯一键去重，实际去重 %d", dedup)
	}
}

// TestSnapshotPinnedExactMatch 快照日表：pinnedNamespace 精确锁定，0 保持既有语义。
func TestSnapshotPinnedExactMatch(t *testing.T) {
	db := openRepoSQLite(t, "snapshot_pinned")
	repo := NewHealthSnapshotRepository(db)
	day := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC)

	prod := snapshotRowAtLite(day.UnixMilli(), "lobby-1", 1, 90)
	test := snapshotRowAtLite(day.UnixMilli(), "lobby-1", 2, 10)
	if _, err := repo.FlushDaily([]model.HealthSnapshot{prod, test}); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	fromMs, toMs := day.UnixMilli()-1000, day.UnixMilli()+60_000

	rows, err := repo.QueryRange("lobby-1", 1, fromMs, toMs, nil)
	if err != nil || len(rows) != 1 || rows[0].NamespaceID != 1 || rows[0].Score != 90 {
		t.Fatalf("pinned ns1 应只返回生产快照，实际 %+v err=%v", rows, err)
	}
	rows, err = repo.QueryRange("lobby-1", 2, fromMs, toMs, nil)
	if err != nil || len(rows) != 1 || rows[0].NamespaceID != 2 || rows[0].Score != 10 {
		t.Fatalf("pinned ns2 应只返回测试快照，实际 %+v err=%v", rows, err)
	}
	rows, err = repo.QueryRange("lobby-1", 0, fromMs, toMs, nil)
	if err != nil || len(rows) != 2 {
		t.Fatalf("裸查询应返回 2 行，实际 %d err=%v", len(rows), err)
	}
}

// TestMessagePinnedCompositeMatch 消息复合匹配三态：
//  1. 源侧：pinned 命中本 namespace 同名服发出的消息，排除他 namespace 同名服；
//  2. 同域投递（target_namespace_id NULL）：有效目标 namespace=来源 namespace；
//  3. 跨域投递进 pinned 服（target_namespace_id=pinned）也命中。
func TestMessagePinnedCompositeMatch(t *testing.T) {
	db := openRepoSQLite(t, "msg_pinned")
	repo := NewMessageRepository(db)
	base := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC).UnixMilli()

	// a：ns1 的 lobby-1 发给同域 game-2（target_ns NULL，有效目标 ns=1）
	ma := msgTraceAt(uuidV7At(base, "ma"), "lobby-1", "game-2", model.MsgStatusDelivered, "")
	ma.Trace.NamespaceID = 1
	// b：ns2 的 lobby-1 发给同域 game-2（同名服他 namespace——必须被 pinned 排除）
	mb := msgTraceAt(uuidV7At(base+1000, "mb"), "lobby-1", "game-2", model.MsgStatusDelivered, "")
	mb.Trace.NamespaceID = 2
	// c：ns3 的 monitor 跨域发给 ns1 的 lobby-1（target_namespace_id=1）
	mc := msgTraceAt(uuidV7At(base+2000, "mc"), "monitor", "lobby-1", model.MsgStatusDelivered, "")
	mc.Trace.NamespaceID = 3
	targetNs := uint(1)
	mc.Trace.TargetNamespaceID = &targetNs
	mc.Trace.CrossNamespace = true
	if _, err := repo.FlushDaily([]model.MessageRecord{ma, mb, mc}); err != nil {
		t.Fatalf("造数失败: %v", err)
	}

	q := MessageQuery{ServerID: "lobby-1", ServerNamespaceID: 1,
		FromMs: base - 3600_000, ToMs: base + 3600_000, Limit: 10}
	rows, _, err := repo.QueryMessages(q)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	got := map[string]bool{}
	for i := range rows {
		got[rows[i].MessageID] = true
	}
	if !got[ma.Trace.MessageID] {
		t.Fatal("pinned 应命中本 namespace 源侧消息")
	}
	if got[mb.Trace.MessageID] {
		t.Fatal("pinned 不得命中他 namespace 同名服消息（裸匹配时代的混读回归）")
	}
	if !got[mc.Trace.MessageID] {
		t.Fatal("pinned 应命中跨域投递进该服的消息")
	}

	// 裸语义对照：三 OR 命中 a（源）+b（源）+c（目标）。
	q.ServerNamespaceID = 0
	rows, _, err = repo.QueryMessages(q)
	if err != nil || len(rows) != 3 {
		t.Fatalf("裸语义应命中 3 条，实际 %d err=%v", len(rows), err)
	}
}

// TestConnPinnedNamespace 连接 pinned：同名 proxy 跨 namespace 各行互不混入。
func TestConnPinnedNamespace(t *testing.T) {
	db := openRepoSQLite(t, "conn_pinned")
	repo := NewConnDetailRepository(db)
	base := time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC).UnixMilli()
	c1 := uuidV7At(base, "c1")
	c2 := uuidV7At(base+1000, "c2")
	if _, err := repo.FlushDaily([]model.ConnEvent{
		openEvent(c1, 1, "proxy-1", "pa", base),
		openEvent(c2, 2, "proxy-1", "pb", base+1000),
	}); err != nil {
		t.Fatalf("造数失败: %v", err)
	}
	q := ConnQuery{ServerID: "proxy-1", ServerNamespaceID: 1, FromMs: base - 3600_000, ToMs: base + 3600_000, Limit: 10}
	rows, _, err := repo.QueryConnections(q)
	if err != nil || len(rows) != 1 || rows[0].NamespaceID != 1 {
		t.Fatalf("pinned ns1 应只返回 ns1 会话，实际 %+v err=%v", rows, err)
	}
	q.ServerNamespaceID = 0
	rows, _, err = repo.QueryConnections(q)
	if err != nil || len(rows) != 2 {
		t.Fatalf("裸语义应返回 2 行，实际 %d err=%v", len(rows), err)
	}
}
