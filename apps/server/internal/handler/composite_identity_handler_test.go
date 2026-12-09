package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/wcpe/Beacon/apps/server/internal/config"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/metricwindow"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

// seedConnNs 造一条指定 namespace 的连接行（复合身份回归用；openedMs 决定日表）。
func seedConnNs(t *testing.T, repo interface {
	FlushDaily([]model.ConnEvent) (int, error)
}, connID string, ns uint, proxy, player string, openedMs int64) {
	t.Helper()
	_, err := repo.FlushDaily([]model.ConnEvent{{
		Kind: model.ConnEventKindOpen, ConnID: connID, NamespaceID: ns, ProxyServerID: proxy,
		PlayerUUID: player, PlayerName: "Steve", ClientIP: "10.0.0.9", ProtocolVersion: 767, OpenedAtMs: openedMs,
	}, {
		Kind: model.ConnEventKindClose, ConnID: connID, NamespaceID: ns, ProxyServerID: proxy,
		PlayerUUID: player, PlayerName: "Steve", ClientIP: "10.0.0.9", ProtocolVersion: 767,
		OpenedAtMs: openedMs, ClosedAtMs: openedMs + 5000, CloseKind: "normal", CloseReason: "bye",
	}})
	if err != nil {
		t.Fatalf("造连接行失败: %v", err)
	}
}

// listConnIDs 调列表端点并解出 items 的 connId 集合（附状态码）。
func listConnIDs(t *testing.T, rt interface {
	ServeHTTP(http.ResponseWriter, *http.Request)
}, query string) ([]string, int) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "/admin/v2/connections?"+query, nil)
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return nil, rec.Code
	}
	var body struct {
		Items []struct {
			ConnID string `json:"connId"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应解码失败: %v", err)
	}
	ids := make([]string, 0, len(body.Items))
	for _, item := range body.Items {
		ids = append(ids, item.ConnID)
	}
	return ids, rec.Code
}

// TestConnCompositeNamespaceFilter 跨 namespace 同名代理：serverNamespaceId 精确钉死本 namespace；
// 裸 serverId 维持合流旧语义（FR-287 handler 级回归）。
func TestConnCompositeNamespaceFilter(t *testing.T) {
	r, repo := newConnAdminRouter(t, "conn_composite")
	const dayMs = 1_700_000_000_000
	seedConnNs(t, repo, uuidV7AtHandler(dayMs, "aaaaa1"), 1, "proxy-1", "p1", dayMs)
	seedConnNs(t, repo, uuidV7AtHandler(dayMs, "aaaaa2"), 2, "proxy-1", "p2", dayMs)

	from := isoOf(dayMs - 60_000)
	to := isoOf(dayMs + 60_000)
	base := fmt.Sprintf("serverId=proxy-1&from=%s&to=%s", from, to)

	// 裸 serverId：两个 namespace 的行都返回（合流旧语义回归锁）
	ids, code := listConnIDs(t, r, base)
	if code != http.StatusOK || len(ids) != 2 {
		t.Fatalf("裸 serverId 应合流 2 行，实际 code=%d ids=%v", code, ids)
	}
	// pinned ns2：只剩 ns2 行
	ids, code = listConnIDs(t, r, base+"&serverNamespaceId=2")
	if code != http.StatusOK || len(ids) != 1 {
		t.Fatalf("pinned ns2 应精确 1 行，实际 code=%d ids=%v", code, ids)
	}
	// pinned ns9（不存在）：空结果而非报错或混读
	ids, code = listConnIDs(t, r, base+"&serverNamespaceId=9")
	if code != http.StatusOK || len(ids) != 0 {
		t.Fatalf("pinned ns9 应空结果，实际 code=%d ids=%v", code, ids)
	}
}

// TestConnServerNamespaceIdValidation 非法 serverNamespaceId 组合一律 400（FR-287 契约）。
func TestConnServerNamespaceIdValidation(t *testing.T) {
	r, _ := newConnAdminRouter(t, "conn_sns_400")
	const dayMs = 1_700_000_000_000
	from := isoOf(dayMs - 60_000)
	to := isoOf(dayMs + 60_000)
	cases := []struct {
		name  string
		query string
	}{
		{"单独出现无 serverId", fmt.Sprintf("serverNamespaceId=1&playerUuid=00000000-0000-0000-0000-0000000000ab&from=%s&to=%s", from, to)},
		{"零值", fmt.Sprintf("serverId=proxy-1&serverNamespaceId=0&from=%s&to=%s", from, to)},
		{"非数字", fmt.Sprintf("serverId=proxy-1&serverNamespaceId=abc&from=%s&to=%s", from, to)},
		{"负数", fmt.Sprintf("serverId=proxy-1&serverNamespaceId=-3&from=%s&to=%s", from, to)},
		{"显式空值", fmt.Sprintf("serverId=proxy-1&serverNamespaceId=&from=%s&to=%s", from, to)},
	}
	for _, tc := range cases {
		_, code := listConnIDs(t, r, tc.query)
		if code != http.StatusBadRequest {
			t.Errorf("%s 应 400，实际 %d", tc.name, code)
		}
	}
}

// TestHealthDetailEncodedColonPath 复合字面量经 encodeURIComponent（%3A）到达时必须与
// 原始冒号等价——chi 路径参数不做百分号解码，真机验收曾在此 404（FR-287 回归钉）。
// 走真实 V2HealthHandler 全链路：ns1/ns2 各注册一台同名 lobby-1，编码路径必须命中 ns1 视图。
func TestHealthDetailEncodedColonPath(t *testing.T) {
	db, err := store.Open(config.DatabaseConfig{
		Driver: "sqlite", DSN: "file:health_detail_enc?mode=memory&cache=shared",
		MaxOpenConns: 1, MaxIdleConns: 1, ConnMaxLifetimeSec: 60,
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	t.Cleanup(func() { store.Close(db) })

	views := healthview.NewStore()
	views.ReplaceAll([]healthview.View{
		{ServerID: "lobby-1", NamespaceID: 1, Kind: model.ServerKindBackend, Score: 80},
		{ServerID: "lobby-1", NamespaceID: 2, Kind: model.ServerKindBackend, Score: 20},
	})
	svc := service.NewHealthQueryService(views, metricwindow.New(metricwindow.DefaultCapacity), nil, nil)
	h := NewV2HealthHandler(svc, nil, newTestSettings(t, db))
	r := chi.NewRouter()
	r.Get("/admin/v2/health/{serverId}", h.GetHealthDetail)

	for _, path := range []string{"/admin/v2/health/1%3Alobby-1", "/admin/v2/health/1:lobby-1"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 应 200，实际 %d body=%s", path, rec.Code, rec.Body.String())
		}
		var body struct {
			NamespaceID uint    `json:"namespaceId"`
			Score       float64 `json:"score"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("响应解码失败: %v", err)
		}
		if body.NamespaceID != 1 {
			t.Fatalf("%s 应命中 ns1 视图，实际 namespaceId=%d", path, body.NamespaceID)
		}
	}
}

// TestHealthDetailLiteralPercentServerID serverId 含字面量百分号（如 lobby%2Eblue）时，
// encodeURIComponent 只转义 % 本身，net/http 解码后的形态与规范重编码一致、RawPath 为空，
// chi 参数已是解码态——handler 不得二次解码把 %2E 吃掉成点号（round-2 审查回归钉）。
func TestHealthDetailLiteralPercentServerID(t *testing.T) {
	db, err := store.Open(config.DatabaseConfig{
		Driver: "sqlite", DSN: "file:health_detail_pct?mode=memory&cache=shared",
		MaxOpenConns: 1, MaxIdleConns: 1, ConnMaxLifetimeSec: 60,
	})
	if err != nil {
		t.Fatalf("打开内存 sqlite 失败: %v", err)
	}
	t.Cleanup(func() { store.Close(db) })

	views := healthview.NewStore()
	views.ReplaceAll([]healthview.View{
		{ServerID: "lobby%2Eblue", NamespaceID: 1, Kind: model.ServerKindBackend, Score: 66},
		// 同 namespace 再放一台「解码后撞名」的服：若二次解码发生会错命中这台或 404
		{ServerID: "lobby.blue", NamespaceID: 1, Kind: model.ServerKindBackend, Score: 33},
	})
	svc := service.NewHealthQueryService(views, metricwindow.New(metricwindow.DefaultCapacity), nil, nil)
	h := NewV2HealthHandler(svc, nil, newTestSettings(t, db))
	r := chi.NewRouter()
	r.Get("/admin/v2/health/{serverId}", h.GetHealthDetail)

	// encodeURIComponent("lobby%2Eblue") = lobby%252Eblue
	req := httptest.NewRequest(http.MethodGet, "/admin/v2/health/lobby%252Eblue", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("含字面量百分号的 serverId 应 200，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		ServerID string  `json:"serverId"`
		Score    float64 `json:"score"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应解码失败: %v", err)
	}
	if body.ServerID != "lobby%2Eblue" || body.Score != 66 {
		t.Fatalf("应命中字面量百分号服 lobby%%2Eblue(66)，实际 serverId=%q score=%v", body.ServerID, body.Score)
	}
}
