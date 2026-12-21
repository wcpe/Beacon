package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// newIsolatedNotificationDB 开一个完全独立的内存库（仅迁移 notification 表），
// 供修剪测试在「id 从 1 起、表内无其他测试残留」的确定性条件下断言精确行数。
func newIsolatedNotificationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:notification_trim_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger:  logger.Default.LogMode(logger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	if sqlDB, e := db.DB(); e == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.Notification{}); err != nil {
		t.Fatalf("迁移通知表失败: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// setupNotificationTable 在共享内存库上迁移并清空 notification 表（与 newApprovalTestService 同库，
// 该库本身每测试清审批 / 审计表；通知表由本函数负责同样的隔离）。
// 返回装配好的 NotificationService（与审批 service 注入用同一实例，挂钩与读侧才看得到同一份数据）。
func setupNotificationTable(t *testing.T, db *gorm.DB) *NotificationService {
	t.Helper()
	if err := db.AutoMigrate(&model.Notification{}); err != nil {
		t.Fatalf("迁移通知表失败: %v", err)
	}
	if err := db.Exec("DELETE FROM notification").Error; err != nil {
		t.Fatalf("清通知表失败: %v", err)
	}
	return NewNotificationService(db, repository.NewNotificationRepository(db), repository.NewAuditLogRepository(db))
}

// countNotifications 统计满足条件的通知行数。
func countNotifications(t *testing.T, db *gorm.DB, where string, args ...any) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&model.Notification{}).Where(where, args...).Count(&count).Error; err != nil {
		t.Fatalf("统计通知失败: %v", err)
	}
	return count
}

// loadNotification 按类型 + 引用取单条通知（断言快照内容用）。
func loadNotification(t *testing.T, db *gorm.DB, notifType, refID string) model.Notification {
	t.Helper()
	var n model.Notification
	if err := db.Where("type = ? AND ref_id = ?", notifType, refID).First(&n).Error; err != nil {
		t.Fatalf("读取通知失败: %v", err)
	}
	return n
}

// TestNotificationHookOnRequest 验证审批创建产生 approval.requested 通知（含 risk 快照），
// 幂等复用不产生第二条。
func TestNotificationHookOnRequest(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	notifSvc := setupNotificationTable(t, db)
	svc.SetNotificationService(notifSvc)

	created, err := svc.Request(approvalOp("notif-request"), nil, auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if got := countNotifications(t, db, "type = ?", model.NotificationTypeApprovalRequested); got != 1 {
		t.Fatalf("提审应产生 1 条 approval.requested 通知，实际 %d", got)
	}
	// 幂等重放：同主体同操作同幂等键命中既有行，不产生新通知。
	if _, err := svc.Request(approvalOp("notif-request"), nil, auth.HumanPrincipal("alice"), "127.0.0.1"); err != nil {
		t.Fatalf("幂等重放失败: %v", err)
	}
	if got := countNotifications(t, db, "type = ?", model.NotificationTypeApprovalRequested); got != 1 {
		t.Fatalf("幂等复用不得重复产生通知，实际 %d", got)
	}

	n := loadNotification(t, db, model.NotificationTypeApprovalRequested, created.RequestID)
	if n.Level != model.NotificationLevelInfo {
		t.Fatalf("requested 通知级别应为 info，实际 %q", n.Level)
	}
	if n.RefType != model.NotificationRefTypeApprovalRequest || n.RefID == "" {
		t.Fatalf("通知引用应为审批公开 ID，实际 type=%q id=%q", n.RefType, n.RefID)
	}
	if n.Summary == "" || n.Reason == "" {
		t.Fatalf("通知应携带摘要与申请理由快照，实际 summary=%q reason=%q", n.Summary, n.Reason)
	}
	if n.Detail == "" || !strings.Contains(n.Detail, `"risk":"high"`) || !strings.Contains(n.Detail, "operationKey") {
		t.Fatalf("requested 通知 detail 应含 risk 快照，实际 %q", n.Detail)
	}
	if n.ReadAt != nil {
		t.Fatal("新通知应为未读")
	}
}

// TestNotificationHookOnDecide 验证批准 / 拒绝 / 撤回各产生 outcome 正确的 approval.decided 通知。
func TestNotificationHookOnDecide(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	notifSvc := setupNotificationTable(t, db)
	svc.SetNotificationService(notifSvc)
	alice := auth.HumanPrincipal("alice")
	bob := auth.HumanPrincipal("bob")

	// 批准 → outcome=approved、level=info。
	approved, err := svc.Request(approvalOp("notif-approve"), nil, alice, "127.0.0.1")
	if err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if _, err := svc.Approve(approved.RequestID, bob, "127.0.0.2"); err != nil {
		t.Fatalf("批准失败: %v", err)
	}
	n := loadNotification(t, db, model.NotificationTypeApprovalDecided, approved.RequestID)
	if n.Level != model.NotificationLevelInfo || !strings.Contains(n.Detail, `"outcome":"approved"`) {
		t.Fatalf("批准通知应为 info + outcome=approved，实际 level=%q detail=%q", n.Level, n.Detail)
	}

	// 拒绝 → outcome=rejected、level=warning、reason 携带拒绝理由。
	rejected, err := svc.Request(approvalOp("notif-reject"), nil, alice, "127.0.0.1")
	if err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if _, err := svc.Reject(rejected.RequestID, bob, "127.0.0.2", "快照与现状不符"); err != nil {
		t.Fatalf("拒绝失败: %v", err)
	}
	n = loadNotification(t, db, model.NotificationTypeApprovalDecided, rejected.RequestID)
	if n.Level != model.NotificationLevelWarning || !strings.Contains(n.Detail, `"outcome":"rejected"`) || n.Reason != "快照与现状不符" {
		t.Fatalf("拒绝通知应为 warning + outcome=rejected + 理由，实际 level=%q detail=%q reason=%q", n.Level, n.Detail, n.Reason)
	}

	// 撤回 → outcome=withdrawn、level=warning。
	withdrawn, err := svc.Request(approvalOp("notif-withdraw"), nil, alice, "127.0.0.1")
	if err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if _, err := svc.Withdraw(withdrawn.RequestID, alice, "127.0.0.1"); err != nil {
		t.Fatalf("撤回失败: %v", err)
	}
	n = loadNotification(t, db, model.NotificationTypeApprovalDecided, withdrawn.RequestID)
	if n.Level != model.NotificationLevelWarning || !strings.Contains(n.Detail, `"outcome":"withdrawn"`) {
		t.Fatalf("撤回通知应为 warning + outcome=withdrawn，实际 level=%q detail=%q", n.Level, n.Detail)
	}
}

// TestNotificationHookOnWorkerFinish 验证执行完成产生 approval.finished 通知：
// 成功 outcome=succeeded/level=info；失败 outcome=failed/level=critical 且含失败摘要。
func TestNotificationHookOnWorkerFinish(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	notifSvc := setupNotificationTable(t, db)
	svc.SetNotificationService(notifSvc)

	// 成功路径：默认适配器执行成功。
	okReq, err := svc.Request(approvalOp("notif-finish-ok"), nil, auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if _, err := svc.Approve(okReq.RequestID, auth.HumanPrincipal("bob"), "127.0.0.2"); err != nil {
		t.Fatalf("批准失败: %v", err)
	}
	if _, err := NewApprovalWorker(svc).RunOnce(); err != nil {
		t.Fatalf("worker 执行失败: %v", err)
	}
	n := loadNotification(t, db, model.NotificationTypeApprovalFinished, okReq.RequestID)
	if n.Level != model.NotificationLevelInfo || !strings.Contains(n.Detail, `"outcome":"succeeded"`) {
		t.Fatalf("成功通知应为 info + outcome=succeeded，实际 level=%q detail=%q", n.Level, n.Detail)
	}

	// 失败路径：注册恒失败适配器覆盖默认成功适配器，领域错误一次即终态。
	svc.registry.Register(authz.OperationDeliveryApprove, authz.TransactionalAdapterFunc(func(_ *gorm.DB, _ authz.ApprovalRequest, _ authz.Permit) (func(), error) {
		return nil, errors.New("目标实例已离线")
	}))
	failReq, err := svc.Request(approvalOp("notif-finish-fail"), nil, auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if _, err := svc.Approve(failReq.RequestID, auth.HumanPrincipal("bob"), "127.0.0.2"); err != nil {
		t.Fatalf("批准失败: %v", err)
	}
	if _, err := NewApprovalWorker(svc).RunOnce(); err != nil {
		t.Fatalf("worker 执行失败: %v", err)
	}
	n = loadNotification(t, db, model.NotificationTypeApprovalFinished, failReq.RequestID)
	if n.Level != model.NotificationLevelCritical || !strings.Contains(n.Detail, `"outcome":"failed"`) ||
		!strings.Contains(n.Detail, "failureSummary") || n.Reason != "目标实例已离线" {
		t.Fatalf("失败通知应为 critical + outcome=failed + 失败摘要，实际 level=%q detail=%q reason=%q", n.Level, n.Detail, n.Reason)
	}
}

// TestNotificationHookOnExpire 验证清理器过期迁移产生 approval.expired 通知（level=warning）。
func TestNotificationHookOnExpire(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	notifSvc := setupNotificationTable(t, db)
	svc.SetNotificationService(notifSvc)

	past := time.Now().UTC().Add(-time.Minute)
	seeded := seedExpiredPendingApproval(t, db, "apr_notif_expire", &past)
	migrated, err := svc.ExpireStalePending(time.Now().UTC(), approvalExpireSweepBatchSize)
	if err != nil || migrated != 1 {
		t.Fatalf("过期迁移应成功 1 条，migrated=%d err=%v", migrated, err)
	}
	n := loadNotification(t, db, model.NotificationTypeApprovalExpired, seeded.RequestID)
	if n.Level != model.NotificationLevelWarning {
		t.Fatalf("过期通知级别应为 warning，实际 %q", n.Level)
	}
	if !strings.Contains(n.Detail, "approval-expire-sweeper") {
		t.Fatalf("过期通知 detail 应标注清理器来源，实际 %q", n.Detail)
	}
}

// TestNotificationNilGuard 验证未装配通知服务时审批全链路不受影响（nil 守卫静默跳过）。
func TestNotificationNilGuard(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	_ = db
	alice := auth.HumanPrincipal("alice")
	created, err := svc.Request(approvalOp("notif-nil"), nil, alice, "127.0.0.1")
	if err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if _, err := svc.Approve(created.RequestID, auth.HumanPrincipal("bob"), "127.0.0.2"); err != nil {
		t.Fatalf("批准失败: %v", err)
	}
	if _, err := NewApprovalWorker(svc).RunOnce(); err != nil {
		t.Fatalf("worker 执行失败: %v", err)
	}
	finished, err := svc.Detail(created.RequestID, alice)
	if err != nil || finished.Status != model.ApprovalStatusSucceeded {
		t.Fatalf("无通知服务时审批链路应完整走通，status=%q err=%v", finished.Status, err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	seedExpiredPendingApproval(t, db, "apr_notif_nil_expire", &past)
	if migrated, err := svc.ExpireStalePending(time.Now().UTC(), approvalExpireSweepBatchSize); err != nil || migrated != 1 {
		t.Fatalf("无通知服务时过期迁移应正常，migrated=%d err=%v", migrated, err)
	}
}

// failingNotificationSink 是恒失败的通知写口（验证写入失败不阻断审批主流程）。
type failingNotificationSink struct{ err error }

func (s failingNotificationSink) CreateInTx(*gorm.DB, NotificationInput) error { return s.err }
func (s failingNotificationSink) PublishChanged()                              {}

// TestNotificationWriteFailureDoesNotBlock 验证通知写入失败仅 WARN，审批主事务照常提交。
func TestNotificationWriteFailureDoesNotBlock(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	setupNotificationTable(t, db)
	svc.SetNotificationService(failingNotificationSink{err: errors.New("模拟通知库写入失败")})

	created, err := svc.Request(approvalOp("notif-fail-open"), nil, auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil {
		t.Fatalf("通知写入失败不得阻断提审: %v", err)
	}
	if _, err := svc.Approve(created.RequestID, auth.HumanPrincipal("bob"), "127.0.0.2"); err != nil {
		t.Fatalf("通知写入失败不得阻断批准: %v", err)
	}
	if _, err := svc.Withdraw(created.RequestID, auth.HumanPrincipal("alice"), "127.0.0.1"); err == nil {
		t.Fatal("executing 状态撤回应被拒绝（验证走到的是正常业务路径而非被通知破坏）")
	}
	if got := countNotifications(t, db, "1 = 1"); got != 0 {
		t.Fatalf("写口失败时不应落任何通知行，实际 %d", got)
	}
}

// TestNotificationMarkReadIdempotent 验证单条已读幂等：未读 → 已读；重复标记不报错且 read_at 不推进。
func TestNotificationMarkReadIdempotent(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	notifSvc := setupNotificationTable(t, db)
	svc.SetNotificationService(notifSvc)

	if _, err := svc.Request(approvalOp("notif-read"), nil, auth.HumanPrincipal("alice"), "127.0.0.1"); err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	var target model.Notification
	if err := db.Where("type = ?", model.NotificationTypeApprovalRequested).First(&target).Error; err != nil {
		t.Fatalf("读取通知失败: %v", err)
	}
	first, err := notifSvc.MarkRead(target.ID)
	if err != nil {
		t.Fatalf("首次已读失败: %v", err)
	}
	if first.ReadAt == nil {
		t.Fatal("已读后 read_at 应非空")
	}
	time.Sleep(2 * time.Millisecond) // 拉开时钟，证明重读不推进 read_at
	second, err := notifSvc.MarkRead(target.ID)
	if err != nil {
		t.Fatalf("重复已读应幂等不报错: %v", err)
	}
	if !second.ReadAt.Equal(*first.ReadAt) {
		t.Fatalf("重复已读不得推进 read_at，first=%v second=%v", first.ReadAt, second.ReadAt)
	}
	if _, err := notifSvc.MarkRead(99999); err == nil {
		t.Fatal("不存在的通知已读应报错")
	}
}

// TestNotificationMarkAllReadWritesAudit 验证全部已读幂等 + 写 notification.read-all 专项审计。
func TestNotificationMarkAllReadWritesAudit(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	notifSvc := setupNotificationTable(t, db)
	svc.SetNotificationService(notifSvc)

	for _, key := range []string{"notif-all-1", "notif-all-2"} {
		if _, err := svc.Request(approvalOp(key), nil, auth.HumanPrincipal("alice"), "127.0.0.1"); err != nil {
			t.Fatalf("提审失败: %v", err)
		}
	}
	if count, err := notifSvc.UnreadCount(); err != nil || count != 2 {
		t.Fatalf("未读数应为 2，count=%d err=%v", count, err)
	}
	affected, err := notifSvc.MarkAllRead("human:admin", "127.0.0.1")
	if err != nil || affected != 2 {
		t.Fatalf("全部已读应命中 2 条，affected=%d err=%v", affected, err)
	}
	if count, err := notifSvc.UnreadCount(); err != nil || count != 0 {
		t.Fatalf("全部已读后未读数应为 0，count=%d err=%v", count, err)
	}
	var auditCount int64
	if err := db.Model(&model.AuditLog{}).Where("action = ?", model.ActionNotificationReadAll).Count(&auditCount).Error; err != nil {
		t.Fatalf("统计审计失败: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("全部已读应写 1 条 notification.read-all 审计，实际 %d", auditCount)
	}
	// 幂等：再次全部已读命中 0 条、仍写一条审计（动作本身发生，语义幂等指状态不再变化）。
	if affected, err := notifSvc.MarkAllRead("human:admin", "127.0.0.1"); err != nil || affected != 0 {
		t.Fatalf("重复全部已读应幂等命中 0 条，affected=%d err=%v", affected, err)
	}
}

// TestNotificationListFilterAndPaging 验证列表 status/type 过滤与分页（时间倒序）。
func TestNotificationListFilterAndPaging(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	notifSvc := setupNotificationTable(t, db)
	svc.SetNotificationService(notifSvc)

	// 造三类通知：requested×2、decided×1、expired×1（借真实挂钩路径产出，顺带验证端到端）。
	first, err := svc.Request(approvalOp("notif-list-1"), nil, auth.HumanPrincipal("alice"), "127.0.0.1")
	if err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if _, err := svc.Request(approvalOp("notif-list-2"), nil, auth.HumanPrincipal("alice"), "127.0.0.1"); err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	if _, err := svc.Reject(first.RequestID, auth.HumanPrincipal("bob"), "127.0.0.2", "不通过"); err != nil {
		t.Fatalf("拒绝失败: %v", err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	seedExpiredPendingApproval(t, db, "apr_notif_list_expire", &past)
	if _, err := svc.ExpireStalePending(time.Now().UTC(), approvalExpireSweepBatchSize); err != nil {
		t.Fatalf("过期迁移失败: %v", err)
	}

	// 不过滤：4 条全量。
	items, total, err := notifSvc.List(repository.NotificationListFilter{Page: 1, Size: 20})
	if err != nil || total != 4 || len(items) != 4 {
		t.Fatalf("全量应为 4 条，total=%d len=%d err=%v", total, len(items), err)
	}
	// 时间倒序：expired（最新产生）应排第一。
	if items[0].Type != model.NotificationTypeApprovalExpired {
		t.Fatalf("列表应按时间倒序，首条应为最新产生的 expired，实际 %q", items[0].Type)
	}
	// 类型过滤。
	_, total, err = notifSvc.List(repository.NotificationListFilter{Type: model.NotificationTypeApprovalRequested, Page: 1, Size: 20})
	if err != nil || total != 2 {
		t.Fatalf("requested 过滤应为 2 条，total=%d err=%v", total, err)
	}
	// 状态过滤：全部未读。
	_, total, err = notifSvc.List(repository.NotificationListFilter{Status: repository.NotificationStatusUnread, Page: 1, Size: 20})
	if err != nil || total != 4 {
		t.Fatalf("unread 过滤应为 4 条，total=%d err=%v", total, err)
	}
	_, total, err = notifSvc.List(repository.NotificationListFilter{Status: repository.NotificationStatusRead, Page: 1, Size: 20})
	if err != nil || total != 0 {
		t.Fatalf("read 过滤应为 0 条，total=%d err=%v", total, err)
	}
	// 分页：size=3 时第一页 3 条、第二页 1 条。
	page1, _, err := notifSvc.List(repository.NotificationListFilter{Page: 1, Size: 3})
	if err != nil || len(page1) != 3 {
		t.Fatalf("第一页应为 3 条，len=%d err=%v", len(page1), err)
	}
	page2, _, err := notifSvc.List(repository.NotificationListFilter{Page: 2, Size: 3})
	if err != nil || len(page2) != 1 {
		t.Fatalf("第二页应为 1 条，len=%d err=%v", len(page2), err)
	}
	if page1[0].ID == page2[0].ID {
		t.Fatal("分页不得重复返回同一行")
	}
}

// TestNotificationTrimRetainsRecentRows 验证插入同事务修剪：超出保留量后最早一批被删、最近 2000 条保留。
func TestNotificationTrimRetainsRecentRows(t *testing.T) {
	db := newIsolatedNotificationDB(t)
	repo := repository.NewNotificationRepository(db)

	// 预置 1999 条（批量直插，不经修剪路径）。
	seed := make([]model.Notification, 0, 1999)
	for i := 0; i < 1999; i++ {
		seed = append(seed, model.Notification{Type: model.NotificationTypeApprovalRequested, Level: model.NotificationLevelInfo})
	}
	if err := db.CreateInBatches(seed, 500).Error; err != nil {
		t.Fatalf("预置通知失败: %v", err)
	}
	// 逐条走 CreateInTx 插入 5 条：总量 2004，修剪后应恰好保留 2000 条，最早的 4 条被删。
	err := db.Transaction(func(tx *gorm.DB) error {
		for i := 0; i < 5; i++ {
			if err := repo.CreateInTx(tx, &model.Notification{Type: model.NotificationTypeApprovalRequested, Level: model.NotificationLevelInfo}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("修剪插入失败: %v", err)
	}
	var total int64
	if err := db.Model(&model.Notification{}).Count(&total).Error; err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if total != repository.NotificationTrimRetention {
		t.Fatalf("修剪后应恰好保留 %d 条，实际 %d", repository.NotificationTrimRetention, total)
	}
	var minID, maxID uint
	row := db.Model(&model.Notification{}).Select("MIN(id), MAX(id)").Row()
	if err := row.Scan(&minID, &maxID); err != nil {
		t.Fatalf("读取 id 范围失败: %v", err)
	}
	if minID != 5 {
		t.Fatalf("最早的 4 条应被修剪（minId=5），实际 minId=%d", minID)
	}
	if maxID != 2004 {
		t.Fatalf("最新行不应被修剪（maxId=2004），实际 maxId=%d", maxID)
	}
}

// recordingNotificationSink 记录收到的 SSE 帧（线程安全），供流式测试断言。
type recordingNotificationSink struct {
	mu     sync.Mutex
	events []NotificationEvent
	ch     chan NotificationEvent
}

func newRecordingNotificationSink() *recordingNotificationSink {
	return &recordingNotificationSink{ch: make(chan NotificationEvent, 32)}
}

func (s *recordingNotificationSink) Send(evt NotificationEvent) error {
	s.mu.Lock()
	s.events = append(s.events, evt)
	s.mu.Unlock()
	s.ch <- evt
	return nil
}

func (s *recordingNotificationSink) Ping() error { return nil }

// waitEvent 在期限内等待一条满足条件的帧。
func (s *recordingNotificationSink) waitEvent(t *testing.T, timeout time.Duration, pred func(NotificationEvent) bool) NotificationEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case evt := <-s.ch:
			if pred(evt) {
				return evt
			}
		case <-deadline:
			t.Fatal("等待目标 SSE 帧超时")
			return NotificationEvent{}
		}
	}
}

// TestNotificationStreamEventsSnapshotThenChanged 验证 SSE 流：初帧 snapshot 携带当前未读数，
// 产生通知后推 changed 帧（计数随之 +1）。
func TestNotificationStreamEventsSnapshotThenChanged(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	notifSvc := setupNotificationTable(t, db)
	svc.SetNotificationService(notifSvc)

	sink := newRecordingNotificationSink()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	streamDone := make(chan error, 1)
	go func() { streamDone <- notifSvc.StreamEvents(ctx, sink) }()

	// 初帧：snapshot、unreadCount=0（当前无通知）。
	first := sink.waitEvent(t, 2*time.Second, func(evt NotificationEvent) bool { return evt.Type == "snapshot" })
	if first.UnreadCount != 0 {
		t.Fatalf("初始快照未读数应为 0，实际 %d", first.UnreadCount)
	}

	// 产生一条通知（走真实审批挂钩 + 提交后发布）：随后应收到 changed 帧且计数为 1。
	if _, err := svc.Request(approvalOp("notif-sse"), nil, auth.HumanPrincipal("alice"), "127.0.0.1"); err != nil {
		t.Fatalf("提审失败: %v", err)
	}
	changed := sink.waitEvent(t, 2*time.Second, func(evt NotificationEvent) bool { return evt.Type == "changed" })
	if changed.UnreadCount != 1 {
		t.Fatalf("changed 帧未读数应为 1，实际 %d", changed.UnreadCount)
	}

	// 全部已读：再收一帧 changed 计数归 0。
	if _, err := notifSvc.MarkAllRead("human:admin", "127.0.0.1"); err != nil {
		t.Fatalf("全部已读失败: %v", err)
	}
	cleared := sink.waitEvent(t, 2*time.Second, func(evt NotificationEvent) bool { return evt.Type == "changed" && evt.UnreadCount == 0 })
	if cleared.Type != "changed" {
		t.Fatalf("全部已读应推 changed 帧，实际 %q", cleared.Type)
	}

	// ctx 取消后流应退出（不断连挂死）。
	cancel()
	select {
	case err := <-streamDone:
		if err != nil {
			t.Fatalf("断连退出不应报错: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ctx 取消后流未及时退出")
	}
}
