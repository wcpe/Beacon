package repository

import (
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
	if err := db.Create(&model.ApprovalRequest{
		RequestID: requestID, OperationKey: "test.op", OperationKind: "test.op",
		ResourceType: "test", ResourceID: requestID, Payload: "{}", IdempotencyKey: "idem-" + requestID,
		Status: status, RequesterType: "human", RequesterID: "alice", RequestedBy: "human:alice",
		ExpiresAt: expiresAt, Version: 1,
	}).Error; err != nil {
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
