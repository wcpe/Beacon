package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// 通知列表分页默认与上限（与告警事件口径一致）。
const (
	defaultNotificationPageSize = 20
	maxNotificationPageSize     = 200
)

// notificationKeepAlive 是 SSE 保活注释间隔（穿透代理缓冲，与交付事件流同口径 25s）。
const notificationKeepAlive = 25 * time.Second

// NotificationEvent 是通知变更 SSE 帧的载荷（刻意极瘦：客户端收到后 invalidate 重新拉，不内嵌通知本体）。
// 帧形如 {"type":"changed","unreadCount":N}；type 为 changed（有新增 / 已读状态迁移）或 snapshot（连接初帧）。
type NotificationEvent struct {
	Type        string `json:"type"`
	UnreadCount int64  `json:"unreadCount"`
}

// notificationEventHub 是单主题的进程内通知发布订阅（无 orderID 维度，结构照抄 deliveryEventHub）。
// 非阻塞投递（缓冲满即丢，慢消费者不拖累产生路径）：通知中心客户端本就靠收到帧后重新拉全量，
// 丢帧只会让本次刷新延迟到下一帧，语义无损。
type notificationEventHub struct {
	mu   sync.Mutex
	subs map[chan NotificationEvent]struct{}
}

// newNotificationEventHub 构造空事件 Hub。
func newNotificationEventHub() *notificationEventHub {
	return &notificationEventHub{subs: map[chan NotificationEvent]struct{}{}}
}

// subscribe 登记一个订阅者并返回其只读通道与注销函数（调用方须 defer 注销）。
func (h *notificationEventHub) subscribe() (<-chan NotificationEvent, func()) {
	ch := make(chan NotificationEvent, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, ch)
		close(ch) // 与 publish 同持 h.mu：已从 map 摘除，publish 不会再向本通道发（无向已关闭通道发送之虞）
	}
}

// publish 向全部订阅者非阻塞投递事件（缓冲满即丢弃本条，不阻塞产生路径）。
func (h *notificationEventHub) publish(evt NotificationEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- evt:
		default:
		}
	}
}

// NotificationInput 是写入一条通知的输入快照（结构化素材，不存成品文案——前端按 type 本地化渲染）。
type NotificationInput struct {
	Type    string
	Level   string
	Summary string
	Reason  string
	RefType string
	RefID   string
	// Detail 是结构化快照（outcome / risk / failureSummary 等），落库为 json 文本；nil 时存空串。
	Detail map[string]any
}

// NotificationService 是通知中心服务端：产生器挂钩（CreateInTx 审批事务内同事务写入）+
// 查询 / 已读工作流 + 进程内 SSE 变更推送。
// 写入失败绝不阻断主流程：审批等宿主事务的路径上 CreateInTx 的错误一律吞掉仅 WARN
// （通知是旁路留痕，不该让「通知写不进」回滚「审批通过」这类主事务——与审计的边界不同，
// 审计失败回滚是因为审计是必须可信的合规事实）。
type NotificationService struct {
	db        *gorm.DB
	repo      *repository.NotificationRepository
	auditRepo *repository.AuditLogRepository
	events    *notificationEventHub
}

// NewNotificationService 构造通知服务。
func NewNotificationService(db *gorm.DB, repo *repository.NotificationRepository, auditRepo *repository.AuditLogRepository) *NotificationService {
	return &NotificationService{db: db, repo: repo, auditRepo: auditRepo, events: newNotificationEventHub()}
}

// CreateInTx 在调用方事务内写入一条通知（同事务修剪保留最近 2000 条）。
// 错误由调用方按「不阻断主流程」策略处理（见 emitApprovalNotification），本方法如实透传。
func (s *NotificationService) CreateInTx(tx *gorm.DB, input NotificationInput) error {
	if input.Type == "" || input.Level == "" {
		return apperr.ErrInvalidParam
	}
	detail := ""
	if input.Detail != nil {
		raw, err := json.Marshal(input.Detail)
		if err != nil {
			return err
		}
		detail = string(raw)
	}
	return s.repo.WithTx(tx).CreateInTx(tx, &model.Notification{
		Type: input.Type, Level: input.Level, Summary: input.Summary, Reason: input.Reason,
		RefType: input.RefType, RefID: input.RefID, Detail: detail,
	})
}

// List 分页查询通知列表（时间倒序）；status 取值 all/unread/read，非法值按 all 处理。
func (s *NotificationService) List(filter repository.NotificationListFilter) ([]model.Notification, int64, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.Size <= 0 {
		filter.Size = defaultNotificationPageSize
	}
	if filter.Size > maxNotificationPageSize {
		filter.Size = maxNotificationPageSize
	}
	return s.repo.ListPage(filter)
}

// UnreadCount 返回当前未读条数（供角标轮询与 SSE 帧载荷）。
func (s *NotificationService) UnreadCount() (int64, error) {
	return s.repo.UnreadCount()
}

// UnreadCountFiltered 返回符合范围/类型/级别筛选的未读条数。
func (s *NotificationService) UnreadCountFiltered(filter repository.NotificationListFilter) (int64, error) {
	return s.repo.UnreadCountFiltered(filter)
}

// MarkRead 单条已读（幂等：已读重读不报错、不重复推进时间；不存在报 NOT_FOUND）。
// 低敏感操作不单独审计；提交成功后向 hub 发布变更（未读数变化）。
func (s *NotificationService) MarkRead(id uint) (*model.Notification, error) {
	var out *model.Notification
	err := s.db.Transaction(func(tx *gorm.DB) error {
		_, err := s.repo.WithTx(tx).Get(id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.ErrNotificationNotFound
			}
			return err
		}
		if err := s.repo.WithTx(tx).MarkReadInTx(tx, id, time.Now().UTC()); err != nil {
			return err
		}
		// 回读最新行返回（幂等路径下 read_at 保持首次已读时刻）。
		n, err := s.repo.WithTx(tx).Get(id)
		if err != nil {
			return err
		}
		out = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.PublishChanged()
	return out, nil
}

// MarkAllRead 全部已读（幂等；同事务写一条 notification.read-all 专项审计，detail 记命中行数）。
// 提交成功后向 hub 发布变更。
func (s *NotificationService) MarkAllRead(operator, clientIP string) (int64, error) {
	var affected int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		n, err := s.repo.WithTx(tx).MarkAllReadInTx(tx, time.Now().UTC())
		if err != nil {
			return err
		}
		affected = n
		raw, _ := json.Marshal(map[string]any{"affected": n})
		return s.auditRepo.WithTx(tx).Create(&model.AuditLog{
			Operator: operator, Action: model.ActionNotificationReadAll,
			TargetType: model.TargetTypeNotification, TargetRef: "read-all",
			Detail: string(raw), Result: model.ResultOK, ClientIP: clientIP,
		})
	})
	if err != nil {
		return 0, err
	}
	s.PublishChanged()
	return affected, nil
}

// PublishChanged 在通知产生 / 已读迁移的事务提交后发布变更帧（携带当前未读数快照）。
// 刻意在事务外调用：发布依赖已提交的计数，事务内发布会读到未提交视图 / 传播脏状态。
// 计数查询失败时仍发「计数为 0」的帧并 WARN——帧的职责是催促客户端重拉，客户端重拉自会拿到真实计数。
func (s *NotificationService) PublishChanged() {
	count, err := s.repo.UnreadCount()
	if err != nil {
		slog.Warn("通知未读计数查询失败，按零发布变更帧", "错误", err)
		count = 0
	}
	s.events.publish(NotificationEvent{Type: "changed", UnreadCount: count})
}

// notificationEventSink 是 SSE 输出汇（由 handler 用 ResponseWriter+Flusher 实现）：写事件帧与保活注释。
type NotificationEventSink interface {
	Send(evt NotificationEvent) error
	Ping() error
}

// StreamEvents 以 SSE 推送通知变更：初帧发当前未读数快照（type=snapshot），随后流式推 changed 帧，
// 直到客户端断连（ctx 取消）。25s 保活注释穿透代理缓冲。
// 顺序保证不重不漏：先 subscribe 再计数再发快照——快照之后产生的变更帧必然落在已登记的订阅通道里。
func (s *NotificationService) StreamEvents(ctx context.Context, sink NotificationEventSink) error {
	ch, cancel := s.events.subscribe()
	defer cancel()
	count, err := s.repo.UnreadCount()
	if err != nil {
		return err
	}
	if err := sink.Send(NotificationEvent{Type: "snapshot", UnreadCount: count}); err != nil {
		return err
	}
	ping := time.NewTicker(notificationKeepAlive)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case evt := <-ch:
			if e := sink.Send(evt); e != nil {
				return e
			}
		case <-ping.C:
			if e := sink.Ping(); e != nil {
				return e
			}
		}
	}
}

// approvalNotificationPort 是审批域对通知服务的窄依赖：事务内写入 + 提交后发布变更帧。
// 装配可选（nil 守卫：未装配时静默跳过）——approval 单测不装配通知时行为与改造前完全一致。
type approvalNotificationPort interface {
	CreateInTx(tx *gorm.DB, input NotificationInput) error
	PublishChanged()
}

// emitApprovalNotification 在审批事务内写一条通知（错误仅 WARN 不阻断主流程，返回是否已写入）。
// 返回 true 时调用方应在事务提交后调用 PublishChanged 发布变更帧（事务内发布会传播未提交视图，严禁）。
func emitApprovalNotification(tx *gorm.DB, sink approvalNotificationPort, input NotificationInput) bool {
	if sink == nil {
		return false
	}
	if err := sink.CreateInTx(tx, input); err != nil {
		slog.Warn("审批通知写入失败（不阻断主流程）", "类型", input.Type, "引用", input.RefID, "错误", err)
		return false
	}
	return true
}

// approvalNotificationInput 由审批行组装通知输入快照（ref 恒取审批公开 ID，供前端深链 /approvals/{requestId}）。
func approvalNotificationInput(req *model.ApprovalRequest, notifType, level, reason string, detail map[string]any) NotificationInput {
	return NotificationInput{
		Type: notifType, Level: level, Summary: req.SafeSummary, Reason: reason,
		RefType: model.NotificationRefTypeApprovalRequest, RefID: req.RequestID, Detail: detail,
	}
}
