package repository

import (
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// NotificationTrimRetention 是通知收件箱的保留条数：插入同事务修剪比这更早的行，
// 遏制 MCP 自动化高频申请等场景下的表膨胀（量级足够覆盖人工翻页历史，再往前属审计域）。
const NotificationTrimRetention = 2000

// 通知状态过滤取值（列表 status 参数）。
const (
	NotificationStatusAll    = "all"
	NotificationStatusUnread = "unread"
	NotificationStatusRead   = "read"
)

// NotificationListFilter 是通知列表查询的过滤与分页条件（零值字段不过滤）。
type NotificationListFilter struct {
	// Status：all（不过滤）/ unread（read_at IS NULL）/ read（read_at 非空）；空串按 all 处理。
	Status string
	// Type 非空时按通知类型精确过滤。
	Type string
	// Level 非空时按通知级别精确过滤（info / warning / critical）。
	Level string
	// 创建时间闭区间，零值表示该侧不设限。
	From, To time.Time
	// Scoped 为 true 时仅保留关联审批申请落在 namespaceIds 范围内的通知。
	// 通知表没有 namespace 列，范围化通过审批申请的 namespace 归属收敛；无归属或范围外一律排除。
	Scoped       bool
	NamespaceIDs []uint
	Page         int // 从 1 起
	Size         int
}

// NotificationRepository 提供 notification 表的数据访问（操作员单收件箱真源）。
type NotificationRepository struct {
	db *gorm.DB
}

// NewNotificationRepository 构造仓库。
func NewNotificationRepository(db *gorm.DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

// WithTx 返回绑定到事务的仓库副本（供产生器挂钩在审批事务内同事务写入、修剪与写动作原子落库）。
func (r *NotificationRepository) WithTx(tx *gorm.DB) *NotificationRepository {
	return &NotificationRepository{db: tx}
}

// CreateInTx 在事务内插入一条通知并随即修剪：先重读事务内最大 id，
// 再删除 id <= maxId-retention 的行（保留最近 retention 条）。
// 重读 maxId 而非直接用本行 id：并发插入会把 max 推得更靠前，按本行 id 修剪可能误删
// 相邻刚插入的新行；事务内重读后任何并发新行 id 都 >= max，绝不会被本轮修剪命中。
func (r *NotificationRepository) CreateInTx(tx *gorm.DB, n *model.Notification) error {
	if err := tx.Create(n).Error; err != nil {
		return err
	}
	var maxID uint
	row := tx.Model(&model.Notification{}).Select("COALESCE(MAX(id), 0)").Row()
	if err := row.Scan(&maxID); err != nil {
		return err
	}
	if maxID <= NotificationTrimRetention {
		return nil
	}
	return tx.Where("id <= ?", maxID-NotificationTrimRetention).Delete(&model.Notification{}).Error
}

// Get 按主键取单条通知；不存在返回 gorm.ErrRecordNotFound，由 service 转领域错误。
func (r *NotificationRepository) Get(id uint) (*model.Notification, error) {
	var n model.Notification
	if err := r.db.First(&n, id).Error; err != nil {
		return nil, err
	}
	return &n, nil
}

// applyNotificationFilter 把过滤条件叠加到查询上（仅占位符 + 标准 SQL，不依赖方言函数，保 Postgres 可移植）。
func applyNotificationFilter(q *gorm.DB, f NotificationListFilter) *gorm.DB {
	switch f.Status {
	case NotificationStatusUnread:
		q = q.Where("read_at IS NULL")
	case NotificationStatusRead:
		q = q.Where("read_at IS NOT NULL")
	}
	if f.Type != "" {
		q = q.Where("type = ?", f.Type)
	}
	if f.Level != "" {
		q = q.Where("level = ?", f.Level)
	}
	if !f.From.IsZero() {
		q = q.Where("created_at >= ?", f.From)
	}
	if !f.To.IsZero() {
		q = q.Where("created_at <= ?", f.To)
	}
	if f.Scoped {
		if len(f.NamespaceIDs) == 0 {
			q = q.Where("1 = 0")
		} else {
			q = q.Where("ref_type = ? AND ref_id IN (SELECT request_id FROM approval_request WHERE namespace_id IN ?)",
				model.NotificationRefTypeApprovalRequest, f.NamespaceIDs)
		}
	}
	return q
}

// ListPage 按过滤条件分页查询通知（时间倒序），返回当页记录与总数。
func (r *NotificationRepository) ListPage(f NotificationListFilter) ([]model.Notification, int64, error) {
	q := applyNotificationFilter(r.db.Model(&model.Notification{}), f)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]model.Notification, 0)
	if err := q.Order("created_at desc, id desc").
		Limit(f.Size).Offset((f.Page - 1) * f.Size).
		Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// UnreadCount 统计当前未读条数（read_at IS NULL），供角标高频轮询与 SSE 帧载荷。
func (r *NotificationRepository) UnreadCount() (int64, error) {
	return r.UnreadCountFiltered(NotificationListFilter{})
}

// UnreadCountFiltered 统计符合筛选条件的未读条数（范围化/类型/级别过滤与 ListPage 共用同一口径）。
func (r *NotificationRepository) UnreadCountFiltered(f NotificationListFilter) (int64, error) {
	q := applyNotificationFilter(r.db.Model(&model.Notification{}), f).Where("read_at IS NULL")
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// MarkReadInTx 在事务内把单条通知置为已读（仅当仍未读时写入，重复标记天然幂等、零影响行）。
func (r *NotificationRepository) MarkReadInTx(tx *gorm.DB, id uint, now time.Time) error {
	return tx.Model(&model.Notification{}).
		Where("id = ? AND read_at IS NULL", id).
		Update("read_at", now).Error
}

// MarkAllReadInTx 在事务内把全部未读通知置为已读（一条 UPDATE，重复执行幂等），返回受影响行数。
func (r *NotificationRepository) MarkAllReadInTx(tx *gorm.DB, now time.Time) (int64, error) {
	res := tx.Model(&model.Notification{}).
		Where("read_at IS NULL").
		Update("read_at", now)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
