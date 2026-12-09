package server

import "github.com/go-chi/chi/v5"

// registerNotificationRoutes 注册通知中心管理端点（PR-C）。
// 三个 GET 按 management.read 登记（与 alert-events 同一读取能力组）；
// 两个 POST 按 management.direct 直执登记：单条已读低敏感不逐条审计，
// read-all 由 NotificationService 事务内自记 notification.read-all 专项审计（均已登记 coveredWriteRoutes）。
// 静态子路由（unread-count / read-all / events）置于 {id} 通配前——chi 静态段本就优先，此处仅为可读性。
func registerNotificationRoutes(r chi.Router, h Handlers) {
	if h.Notification == nil {
		return
	}
	r.Get("/notifications", h.Notification.List)
	r.Get("/notifications/unread-count", h.Notification.UnreadCount)
	r.Get("/notifications/events", h.Notification.Events)
	r.Post("/notifications/read-all", h.Notification.MarkAllRead)
	r.Post("/notifications/{id}/read", h.Notification.MarkRead)
}
