package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/model"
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
	}
	for _, tc := range cases {
		_, code := listConnIDs(t, r, tc.query)
		if code != http.StatusBadRequest {
			t.Errorf("%s 应 400，实际 %d", tc.name, code)
		}
	}
}
