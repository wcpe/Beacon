package repository

import (
	"reflect"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// newApprovalRequestTestDB 打开私有内存 sqlite 并迁移审批表（不依赖 MySQL/DSN）。
func newApprovalRequestTestDB(t *testing.T) (*gorm.DB, *ApprovalRequestRepository) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:approvalreq_"+t.Name()+"?mode=memory"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	if err := db.AutoMigrate(&model.ApprovalRequest{}); err != nil {
		t.Fatalf("迁移审批表失败: %v", err)
	}
	return db, NewApprovalRequestRepository(db)
}

func seedApprovalRow(t *testing.T, db *gorm.DB, requestID, status string, expiresAt *time.Time) {
	t.Helper()
	seedApprovalRowAt(t, db, requestID, status, expiresAt, time.Time{})
}

func seedApprovalRowAt(t *testing.T, db *gorm.DB, requestID, status string, expiresAt *time.Time, createdAt time.Time) {
	t.Helper()
	row := model.ApprovalRequest{
		RequestID: requestID, OperationKey: "test.op", OperationKind: "test.op",
		ResourceType: "test", ResourceID: requestID, Payload: "{}", IdempotencyKey: "idem-" + requestID,
		Status: status, RequesterType: "human", RequesterID: "alice", RequestedBy: "human:alice",
		ExpiresAt: expiresAt, Version: 1,
	}
	if !createdAt.IsZero() {
		row.CreatedAt = createdAt
		row.UpdatedAt = createdAt
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("写入审批行失败: %v", err)
	}
}

// TestApprovalRequestListPagePendingExcludesTimeExpiredRows 锁定 pending 查询语义：
// 时间已过期但尚未被清理器迁移的行不再混入 pending 视图；未到期与无过期时间的 pending 仍可见；
// 其余状态过滤不受影响（空 status 不过滤）。
func TestApprovalRequestListPagePendingExcludesTimeExpiredRows(t *testing.T) {
	db, repo := newApprovalRequestTestDB(t)
	past := time.Now().UTC().Add(-time.Minute)
	future := time.Now().UTC().Add(time.Hour)
	seedApprovalRow(t, db, "apr_time_expired_pending", model.ApprovalStatusPending, &past) // 时间已过、仍 pending → 排除
	seedApprovalRow(t, db, "apr_fresh_pending", model.ApprovalStatusPending, &future)      // 未到期 → 保留
	seedApprovalRow(t, db, "apr_null_expiry_pending", model.ApprovalStatusPending, nil)    // 无过期时间 → 保留
	seedApprovalRow(t, db, "apr_migrated_expired", model.ApprovalStatusExpired, &past)     // 已迁移终态 → 不出现在 pending
	seedApprovalRow(t, db, "apr_rejected", model.ApprovalStatusRejected, &past)            // 其余终态 → 不出现在 pending

	items, total, err := repo.ListPage(ApprovalRequestListFilter{Status: model.ApprovalStatusPending, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("pending 查询失败: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("pending 视图应只剩 2 条未到期行，实际 total=%d len=%d", total, len(items))
	}
	for _, item := range items {
		if item.RequestID == "apr_time_expired_pending" {
			t.Fatalf("时间已过期的行不得混入 pending 视图：%+v", item.RequestID)
		}
	}
	if got, want := []string{items[0].RequestID, items[1].RequestID}, []string{"apr_fresh_pending", "apr_null_expiry_pending"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pending 视图应按 expires_at 升序且无过期时间置后，实际顺序=%v，期望=%v", got, want)
	}

	// 空 status 不过滤：全部 5 行（含时间已过期的 pending 行）都返回。
	_, total, err = repo.ListPage(ApprovalRequestListFilter{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("空 status 查询失败: %v", err)
	}
	if total != 5 {
		t.Fatalf("空 status 不过滤过期语义，应返回全部 5 行，实际 %d", total)
	}

	// 其余状态过滤不受影响：expired 只命中已迁移行。
	_, total, err = repo.ListPage(ApprovalRequestListFilter{Status: model.ApprovalStatusExpired, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("expired 查询失败: %v", err)
	}
	if total != 1 {
		t.Fatalf("expired 过滤应只命中已迁移行，实际 %d", total)
	}
}

// TestApprovalRequestListPagePrioritizesLivePendingRows 锁定全量列表的优先级和稳定排序：
// 未过期 pending 优先，pending 按过期时间升序且无过期时间置后；其余行按创建时间和主键倒序。
func TestApprovalRequestListPagePrioritizesLivePendingRows(t *testing.T) {
	db, repo := newApprovalRequestTestDB(t)
	base := time.Now().UTC().Truncate(time.Microsecond)
	expired := base.Add(-time.Hour)
	soon := base.Add(10 * time.Minute)
	later := base.Add(20 * time.Minute)
	tieCreatedAt := base.Add(-3 * time.Hour)

	seedApprovalRowAt(t, db, "apr_pending_later", model.ApprovalStatusPending, &later, base.Add(-5*time.Hour))
	seedApprovalRowAt(t, db, "apr_pending_soon", model.ApprovalStatusPending, &soon, base.Add(-4*time.Hour))
	seedApprovalRowAt(t, db, "apr_pending_null", model.ApprovalStatusPending, nil, base.Add(-10*time.Minute))
	seedApprovalRowAt(t, db, "apr_pending_expired", model.ApprovalStatusPending, &expired, base.Add(-20*time.Minute))
	seedApprovalRowAt(t, db, "apr_terminal_newest", model.ApprovalStatusSucceeded, nil, base.Add(-time.Minute))
	seedApprovalRowAt(t, db, "apr_history_tie_a", model.ApprovalStatusRejected, nil, tieCreatedAt)
	seedApprovalRowAt(t, db, "apr_history_tie_b", model.ApprovalStatusWithdrawn, nil, tieCreatedAt)
	seedApprovalRowAt(t, db, "apr_history_old", model.ApprovalStatusFailed, nil, base.Add(-6*time.Hour))

	items, total, err := repo.ListPage(ApprovalRequestListFilter{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("全量查询失败: %v", err)
	}
	if total != 8 || len(items) != 8 {
		t.Fatalf("全量查询应返回 8 条，实际 total=%d len=%d", total, len(items))
	}

	got := make([]string, 0, len(items))
	for _, item := range items {
		got = append(got, item.RequestID)
	}
	want := []string{
		"apr_pending_soon",
		"apr_pending_later",
		"apr_pending_null",
		"apr_terminal_newest",
		"apr_pending_expired",
		"apr_history_tie_b",
		"apr_history_tie_a",
		"apr_history_old",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("全量列表排序不符合约定，实际=%v，期望=%v", got, want)
	}
}
