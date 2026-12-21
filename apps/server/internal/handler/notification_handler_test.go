package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// newNotificationHandler 用私有内存 sqlite 装配通知中心处理器（迁移 notification + audit_log，不依赖 MySQL）。
func newNotificationHandler(t *testing.T) (*NotificationHandler, *service.NotificationService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:notifhdl_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger:  logger.Default.LogMode(logger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	if sqlDB, e := db.DB(); e == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.Notification{}, &model.AuditLog{}); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
	})
	svc := service.NewNotificationService(db, repository.NewNotificationRepository(db), repository.NewAuditLogRepository(db))
	return NewNotificationHandler(svc), svc, db
}

// seedNotification 直插一条通知（直插路径不触发修剪 / hub，仅作查询fixture）。
func seedNotification(t *testing.T, db *gorm.DB, notifType, level string, read bool) model.Notification {
	t.Helper()
	n := model.Notification{
		Type: notifType, Level: level, Summary: "delivery.approve change-order/42",
		RefType: model.NotificationRefTypeApprovalRequest, RefID: "apr_seed_" + notifType,
		Detail: `{"outcome":"approved"}`,
	}
	if read {
		now := time.Now().UTC()
		n.ReadAt = &now
	}
	if err := db.Create(&n).Error; err != nil {
		t.Fatalf("播种通知失败: %v", err)
	}
	return n
}

// notifReq 构造带 {id} 路径参数 + 登录身份的请求（无 id 时传空串跳过参数注入）。
func notifReq(method, target, idParam string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	rctx := chi.NewRouteContext()
	if idParam != "" {
		rctx.URLParams.Add("id", idParam)
	}
	ctx := context.WithValue(r.Context(), chi.RouteCtxKey, rctx)
	ctx = auth.WithOperator(ctx, "admin")
	return r.WithContext(ctx)
}

// TestNotificationListFilteringAndPaging 验证列表端点的 status/type 过滤与分页、契约字段形状。
func TestNotificationListFilteringAndPaging(t *testing.T) {
	h, _, db := newNotificationHandler(t)
	seedNotification(t, db, model.NotificationTypeApprovalRequested, model.NotificationLevelInfo, false)
	seedNotification(t, db, model.NotificationTypeApprovalDecided, model.NotificationLevelWarning, false)
	seedNotification(t, db, model.NotificationTypeApprovalFinished, model.NotificationLevelCritical, true)

	// 全量：total=3，契约字段齐全（含 null 语义的 recipient/readAt）。
	rec := httptest.NewRecorder()
	h.List(rec, notifReq(http.MethodGet, "/admin/v2/notifications", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("List 应 200，实际 %d", rec.Code)
	}
	var page struct {
		Total int64                        `json:"total"`
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("全量应为 3 条，total=%d len=%d", page.Total, len(page.Items))
	}
	for _, key := range []string{"id", "type", "level", "summary", "reason", "refType", "refId", "detail", "recipient", "readAt", "createdAt"} {
		if _, ok := page.Items[0][key]; !ok {
			t.Fatalf("响应缺契约字段 %q，实际字段集 %v", key, page.Items[0])
		}
	}
	if string(page.Items[0]["recipient"]) != "null" {
		t.Fatalf("v1 不写 recipient，应为 null，实际 %s", page.Items[0]["recipient"])
	}

	// status=unread：2 条（已读那条被排除）。
	rec = httptest.NewRecorder()
	h.List(rec, notifReq(http.MethodGet, "/admin/v2/notifications?status=unread", ""))
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 2 {
		t.Fatalf("unread 过滤应为 2 条，实际 %d", page.Total)
	}
	// status=read：1 条。
	rec = httptest.NewRecorder()
	h.List(rec, notifReq(http.MethodGet, "/admin/v2/notifications?status=read", ""))
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 1 {
		t.Fatalf("read 过滤应为 1 条，实际 %d", page.Total)
	}
	// type 过滤 + 分页：requested 仅 1 条；size=1 时页 2 应换行。
	rec = httptest.NewRecorder()
	h.List(rec, notifReq(http.MethodGet, "/admin/v2/notifications?type="+model.NotificationTypeApprovalRequested, ""))
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 1 {
		t.Fatalf("type 过滤应为 1 条，实际 %d", page.Total)
	}
	rec = httptest.NewRecorder()
	h.List(rec, notifReq(http.MethodGet, "/admin/v2/notifications?page=2&pageSize=2", ""))
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 3 || len(page.Items) != 1 {
		t.Fatalf("第二页（size=2）应剩 1 条，total=%d len=%d", page.Total, len(page.Items))
	}
}

// TestNotificationUnreadCountShape 验证 unread-count 响应为 {count} 且随已读迁移变化。
func TestNotificationUnreadCountShape(t *testing.T) {
	h, svc, db := newNotificationHandler(t)
	seeded := seedNotification(t, db, model.NotificationTypeApprovalRequested, model.NotificationLevelInfo, false)
	seedNotification(t, db, model.NotificationTypeApprovalDecided, model.NotificationLevelWarning, false)

	rec := httptest.NewRecorder()
	h.UnreadCount(rec, notifReq(http.MethodGet, "/admin/v2/notifications/unread-count", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("unread-count 应 200，实际 %d", rec.Code)
	}
	var body map[string]int64
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if body["count"] != 2 {
		t.Fatalf("未读数应为 2，实际 %d", body["count"])
	}
	if _, err := svc.MarkRead(seeded.ID); err != nil {
		t.Fatalf("已读失败: %v", err)
	}
	rec = httptest.NewRecorder()
	h.UnreadCount(rec, notifReq(http.MethodGet, "/admin/v2/notifications/unread-count", ""))
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if body["count"] != 1 {
		t.Fatalf("已读一条后未读数应为 1，实际 %d", body["count"])
	}
}

// TestNotificationMarkReadEndpoint 验证单条已读端点幂等（重复 200）与不存在 404。
func TestNotificationMarkReadEndpoint(t *testing.T) {
	h, _, db := newNotificationHandler(t)
	seeded := seedNotification(t, db, model.NotificationTypeApprovalRequested, model.NotificationLevelInfo, false)
	idStr := strconv.FormatUint(uint64(seeded.ID), 10)

	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		h.MarkRead(rec, notifReq(http.MethodPost, "/admin/v2/notifications/"+idStr+"/read", idStr))
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 次已读应 200（幂等），实际 %d body=%s", i+1, rec.Code, rec.Body.String())
		}
	}
	var view struct {
		ReadAt *time.Time `json:"readAt"`
	}
	rec := httptest.NewRecorder()
	h.MarkRead(rec, notifReq(http.MethodPost, "/admin/v2/notifications/"+idStr+"/read", idStr))
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if view.ReadAt == nil {
		t.Fatal("已读响应 readAt 应非空")
	}

	rec = httptest.NewRecorder()
	h.MarkRead(rec, notifReq(http.MethodPost, "/admin/v2/notifications/99999/read", "99999"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在的通知应 404，实际 %d", rec.Code)
	}
}

// TestNotificationMarkAllReadWritesAudit 验证全部已读端点返回 affected 且 service 写专项审计。
func TestNotificationMarkAllReadWritesAudit(t *testing.T) {
	h, _, db := newNotificationHandler(t)
	seedNotification(t, db, model.NotificationTypeApprovalRequested, model.NotificationLevelInfo, false)
	seedNotification(t, db, model.NotificationTypeApprovalDecided, model.NotificationLevelWarning, false)

	rec := httptest.NewRecorder()
	h.MarkAllRead(rec, notifReq(http.MethodPost, "/admin/v2/notifications/read-all", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("read-all 应 200，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]int64
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if body["affected"] != 2 {
		t.Fatalf("read-all 应命中 2 条，实际 %d", body["affected"])
	}
	var auditCount int64
	if err := db.Model(&model.AuditLog{}).Where("action = ?", model.ActionNotificationReadAll).Count(&auditCount).Error; err != nil {
		t.Fatalf("统计审计失败: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("read-all 应写 1 条 notification.read-all 审计，实际 %d", auditCount)
	}
	var entry model.AuditLog
	if err := db.Where("action = ?", model.ActionNotificationReadAll).First(&entry).Error; err != nil {
		t.Fatalf("读取审计失败: %v", err)
	}
	if entry.Operator != "admin" || entry.TargetType != model.TargetTypeNotification || entry.Result != model.ResultOK {
		t.Fatalf("审计字段不符：%+v", entry)
	}
}

// TestNotificationEventsJSONFallback 验证非 SSE Accept 时 events 端点回 JSON 快照帧（断线回退轮询形态）。
func TestNotificationEventsJSONFallback(t *testing.T) {
	h, _, db := newNotificationHandler(t)
	seedNotification(t, db, model.NotificationTypeApprovalRequested, model.NotificationLevelInfo, false)

	rec := httptest.NewRecorder()
	h.Events(rec, notifReq(http.MethodGet, "/admin/v2/notifications/events", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("events JSON 回退应 200，实际 %d", rec.Code)
	}
	var evt struct {
		Type        string `json:"type"`
		UnreadCount int64  `json:"unreadCount"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &evt); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if evt.Type != "snapshot" || evt.UnreadCount != 1 {
		t.Fatalf("JSON 回退应为 snapshot 帧且计数 1，实际 %+v", evt)
	}
}

// TestNotificationEventsSSEFrames 验证 SSE 端点端到端：响应头齐全、初帧 snapshot、
// 产生通知后推 changed 帧（真实 HTTP 链路，经 httptest.Server + 帧解析）。
func TestNotificationEventsSSEFrames(t *testing.T) {
	h, svc, db := newNotificationHandler(t)

	server := httptest.NewServer(http.HandlerFunc(h.Events))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("打开 SSE 流失败: %v", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE 应 200，实际 %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type 应为 text/event-stream，实际 %q", ct)
	}
	if resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("应禁代理缓冲，实际 %q", resp.Header.Get("X-Accel-Buffering"))
	}

	// 后台按帧解析（空行分隔），投递到事件通道。
	type frame struct {
		typ  string
		data string
	}
	frames := make(chan frame, 8)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		var cur frame
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case line == "":
				if cur.typ != "" {
					frames <- cur
				}
				cur = frame{}
			case strings.HasPrefix(line, "event: "):
				cur.typ = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				cur.data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()

	// 初帧：snapshot、unreadCount=0。
	select {
	case f := <-frames:
		if f.typ != "snapshot" || !strings.Contains(f.data, `"unreadCount":0`) {
			t.Fatalf("初帧应为 snapshot + 计数 0，实际 event=%q data=%q", f.typ, f.data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待 snapshot 初帧超时")
	}

	// 产生一条通知（经 service 层模拟挂钩路径）：应推 changed 帧且计数为 1。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.CreateInTx(tx, service.NotificationInput{
			Type: model.NotificationTypeApprovalRequested, Level: model.NotificationLevelInfo,
			Summary: "delivery.approve change-order/42", RefType: model.NotificationRefTypeApprovalRequest, RefID: "apr_sse_1",
		})
	}); err != nil {
		t.Fatalf("写入通知失败: %v", err)
	}
	svc.PublishChanged()
	select {
	case f := <-frames:
		if f.typ != "changed" || !strings.Contains(f.data, `"unreadCount":1`) {
			t.Fatalf("changed 帧应计数 1，实际 event=%q data=%q", f.typ, f.data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待 changed 帧超时")
	}
}
