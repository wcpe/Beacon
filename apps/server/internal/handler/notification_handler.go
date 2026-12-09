package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/render"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// NotificationHandler 处理通知中心 REST API（PR-C：操作员单收件箱的查询 / 已读工作流 / SSE 变更推送）。
type NotificationHandler struct {
	svc *service.NotificationService
}

// NewNotificationHandler 构造处理器。
func NewNotificationHandler(svc *service.NotificationService) *NotificationHandler {
	return &NotificationHandler{svc: svc}
}

// notificationView 是通知对外视图（小驼峰，对齐 packages/contracts NotificationItem）：
// 存结构化快照素材（type + ref + summary + detail + reason），不含成品文案——本地化标题由前端按 type 渲染。
// recipient / readAt 为 null 语义（未定向 / 未读），detail 为 json 文本（空串表示无快照）。
type notificationView struct {
	ID        uint       `json:"id"`
	Type      string     `json:"type"`
	Level     string     `json:"level"`
	Summary   string     `json:"summary"`
	Reason    string     `json:"reason"`
	RefType   string     `json:"refType"`
	RefID     string     `json:"refId"`
	Detail    string     `json:"detail"`
	Recipient *string    `json:"recipient"`
	ReadAt    *time.Time `json:"readAt"`
	CreatedAt time.Time  `json:"createdAt"`
}

// toNotificationView 把模型转对外视图。
func toNotificationView(n model.Notification) notificationView {
	return notificationView{
		ID: n.ID, Type: n.Type, Level: n.Level, Summary: n.Summary, Reason: n.Reason,
		RefType: n.RefType, RefID: n.RefID, Detail: n.Detail,
		Recipient: n.Recipient, ReadAt: n.ReadAt, CreatedAt: n.CreatedAt,
	}
}

// List 处理 GET /admin/v2/notifications（分页 + status/type 过滤，时间倒序）。
// status 取值 all（默认）/ unread / read；分页参数 page/pageSize（与审批列表同口径）。
func (h *NotificationHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, total, err := h.svc.List(repository.NotificationListFilter{
		Status: q.Get("status"),
		Type:   q.Get("type"),
		Page:   intQuery(q.Get("page")),
		Size:   intQuery(q.Get("pageSize")),
	})
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	views := make([]notificationView, 0, len(items))
	for _, n := range items {
		views = append(views, toNotificationView(n))
	}
	render.WriteJSON(w, http.StatusOK, map[string]any{"total": total, "items": views})
}

// UnreadCount 处理 GET /admin/v2/notifications/unread-count：{count}，供铃铛角标高频轮询。
func (h *NotificationHandler) UnreadCount(w http.ResponseWriter, r *http.Request) {
	count, err := h.svc.UnreadCount()
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, map[string]any{"count": count})
}

// MarkRead 处理 POST /admin/v2/notifications/{id}/read：单条已读（幂等，已读重读不报错）。
// 低敏感操作不写专项审计，但须登记 coveredWriteRoutes 避免兜底审计逐条刷流水。
func (h *NotificationHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	updated, err := h.svc.MarkRead(id)
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, toNotificationView(*updated))
}

// MarkAllRead 处理 POST /admin/v2/notifications/read-all：全部已读（幂等）。
// 专项审计 notification.read-all 由 service 在同一事务内自记（detail 记命中行数），已登记 coveredWriteRoutes。
func (h *NotificationHandler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	affected, err := h.svc.MarkAllRead(auth.Operator(r.Context()), clientIP(r))
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, map[string]any{"affected": affected})
}

// Events 处理 GET /admin/v2/notifications/events：通知变更实时推送。
// 按 Accept 内容协商：text/event-stream → 真 SSE 流（初帧 snapshot + changed 帧 + 25s 保活）；
// 否则回 JSON 单帧快照（断线回退轮询形态，与 unread-count 等效但带帧型字段）。
func (h *NotificationHandler) Events(w http.ResponseWriter, r *http.Request) {
	if wantsEventStream(r) {
		h.streamEvents(w, r)
		return
	}
	count, err := h.svc.UnreadCount()
	if err != nil {
		render.WriteError(w, r, err)
		return
	}
	render.WriteJSON(w, http.StatusOK, service.NotificationEvent{Type: "snapshot", UnreadCount: count})
}

// streamEvents 以 SSE 推送通知变更。
// 先在设 SSE 头前做一次未读计数探测：DB 不可达等错误走 JSON 错误出口
// （与交付事件流「先校验单存在再设头」同口径——SSE 头一旦写下，错误就无法再以 JSON 形态表达）。
func (h *NotificationHandler) streamEvents(w http.ResponseWriter, r *http.Request) {
	if _, err := h.svc.UnreadCount(); err != nil {
		render.WriteError(w, r, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		render.WriteError(w, r, apperr.ErrStreamingUnsupported)
		return
	}
	writeNotificationSSEHeaders(w)
	flusher.Flush()
	_ = h.svc.StreamEvents(r.Context(), &notificationSSESink{w: w, flusher: flusher})
}

// writeNotificationSSEHeaders 写 SSE 响应头（禁缓存 / keep-alive / 关代理缓冲，与交付事件流同口径）。
func writeNotificationSSEHeaders(w http.ResponseWriter) {
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream; charset=utf-8")
	hd.Set("Cache-Control", "no-cache")
	hd.Set("Connection", "keep-alive")
	hd.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
}

// notificationSSESink 是通知变更 SSE 输出汇（写事件帧与保活注释）。
type notificationSSESink struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// Send 写一条 SSE 事件帧（event: 帧类型 / data: JSON）。
func (s *notificationSSESink) Send(evt service.NotificationEvent) error {
	raw, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", evt.Type, raw); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

// Ping 写一条 SSE 保活注释（穿透代理缓冲、保持连接）。
func (s *notificationSSESink) Ping() error {
	if _, err := fmt.Fprint(s.w, ": keepalive\n\n"); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}
