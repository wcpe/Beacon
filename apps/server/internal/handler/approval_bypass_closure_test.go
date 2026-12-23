package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestFR209LegacyDangerousHandlersFailClosed 区分仍保留的读取入口行为。
func TestFR209LegacyDangerousHandlersFailClosed(t *testing.T) {
	cases := []struct {
		name       string
		h          http.HandlerFunc
		method     string
		target     string
		wantStatus int
	}{
		{"文件浏览直读入口", (&BrowseHandler{}).Browse, http.MethodGet, "/admin/v1/instances/test/browse", http.StatusBadRequest},
		{"实时日志申请直执", (&AgentLogHandler{}).Request, http.MethodPost, "/admin/v1/instances/test/logs", http.StatusInternalServerError},
		{"实时日志正文直读", (&AgentLogHandler{}).Get, http.MethodGet, "/admin/v1/instances/test/logs?namespace=prod", http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.h(rec, httptest.NewRequest(tc.method, tc.target, nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("入口状态码不符，期望 %d，实际 %d：%s", tc.wantStatus, rec.Code, rec.Body.String())
			}
		})
	}
}
