package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/handler"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// 本文件验证 FR-285「关闭态只读保留」的两个验收面（spec §9.3 / §10）：
//   - 关闭 + read-only-gateway=true：GET 可用，所有写方法 404
//   - 关闭 + read-only-gateway=false：GET 同样 404（连历史都不可查）
//
// 与 feature_gate_test.go 的 withConfigDelivery 不同，这里还要切只读网关开关，
// 故单独提供 withReadOnlyGateway——两个包级开关各自独立，混在一个 helper 里
// 会让「到底哪个开关在起作用」在失败时报不清。

// withReadOnlyGateway 在指定开关状态下运行 fn，结束后恢复原值。
func withReadOnlyGateway(t *testing.T, enabled bool, fn func()) {
	t.Helper()
	previous := ConfigDeliveryReadOnlyGatewayEnabled()
	SetConfigDeliveryReadOnlyGateway(enabled)
	t.Cleanup(func() { SetConfigDeliveryReadOnlyGateway(previous) })
	fn()
}

// readOnlyGatewayV1GetRoutes 是关闭态下**必须存在**的 v1 只读路由（审计追溯要用的那些）。
var readOnlyGatewayV1GetRoutes = []string{
	"GET /admin/v1/configs",
	"GET /admin/v1/configs/effective",
	"GET /admin/v1/configs/{id}",
	"GET /admin/v1/configs/{id}/revisions",
	"GET /admin/v1/configs/{id}/revisions/{version}",
	"GET /admin/v1/configs/{id}/diff",
	"GET /admin/v1/files",
	"GET /admin/v1/files/effective",
	"GET /admin/v1/files/{id}",
	"GET /admin/v1/files/{id}/revisions",
	"GET /admin/v1/override-sets",
	"GET /admin/v1/override-sets/{id}",
	"GET /admin/v1/override-sets/{id}/revisions",
	"GET /admin/v1/override-sets/{id}/dry-run",
}

// readOnlyGatewayV2GetRoutes 是关闭态下必须存在的 v2 只读路由。
var readOnlyGatewayV2GetRoutes = []string{
	"GET /admin/v2/config-files/trash",
	"GET /admin/v2/config-files",
	"GET /admin/v2/config-files/{id}",
	"GET /admin/v2/config-files/{id}/scopes",
	"GET /admin/v2/config-files/{id}/versions",
	"GET /admin/v2/config-files/{id}/effective",
	"GET /admin/v2/config-files/{id}/diff",
	"GET /admin/v2/config-versions/{versionId}",
	"GET /admin/v2/assets",
	"GET /admin/v2/assets/scan-status",
	"GET /admin/v2/assets/compare",
	"GET /admin/v2/change-orders",
	"GET /admin/v2/change-orders/{id}",
	"GET /admin/v2/change-orders/{id}/impact",
	"GET /admin/v2/change-orders/{id}/targets",
	"GET /admin/v2/change-orders/{id}/observe",
	"GET /admin/v2/change-orders/{id}/events",
	"GET /admin/v2/change-orders/{id}/rollback-records",
	"GET /admin/v2/change-orders/delivered-versions",
}

// readOnlyGatewayWriteRoutes 是关闭态下**必须消失**的写路由（抽样覆盖四组各一条）。
var readOnlyGatewayWriteRoutes = []string{
	"POST /admin/v1/configs",
	"PUT /admin/v1/configs/{id}",
	"DELETE /admin/v1/configs/{id}",
	"POST /admin/v1/configs/batch",
	"POST /admin/v1/files",
	"PUT /admin/v1/files/{id}",
	"POST /admin/v1/override-sets",
	"DELETE /admin/v1/override-sets/{id}",
	"POST /admin/v2/config-files",
	"PATCH /admin/v2/config-files/{id}",
	"DELETE /admin/v2/config-files/{id}",
	"POST /admin/v2/config-files/{id}/versions",
	"POST /admin/v2/assets/rescan",
	"PUT /admin/v2/assets/sensitive-rules",
	"POST /admin/v2/change-orders",
	"POST /admin/v2/change-orders/{id}/approve",
	"POST /admin/v2/change-orders/{id}/rollback",
}

// TestReadOnlyGatewayKeepsGetRoutesWhenDisabled 验证 spec §10 验收 5：
// 关闭配置下发但只读网关开着时，历史查询端点仍在。
func TestReadOnlyGatewayKeepsGetRoutesWhenDisabled(t *testing.T) {
	withConfigDelivery(t, false, func() {
		withReadOnlyGateway(t, true, func() {
			routes := walkedRoutes(t, configDeliveryTestHandlers())
			for _, key := range append(append([]string{}, readOnlyGatewayV1GetRoutes...), readOnlyGatewayV2GetRoutes...) {
				if _, ok := routes[key]; !ok {
					t.Errorf("关闭态只读网关应保留 %s", key)
				}
			}
		})
	})
}

// TestReadOnlyGatewayDropsAllWriteRoutesWhenDisabled 是 spec §10 验收 6：
// 关闭态下所有 POST/PUT/PATCH/DELETE 一律不注册（→ 404，不是 403）。
//
// 这条是 FR-285 的安全底线：只读网关的价值在于「读留、写绝」。
// 少挡一条写端点，就等于关闭态仍然可改数据，整个分层收口失效。
func TestReadOnlyGatewayDropsAllWriteRoutesWhenDisabled(t *testing.T) {
	withConfigDelivery(t, false, func() {
		withReadOnlyGateway(t, true, func() {
			routes := walkedRoutes(t, configDeliveryTestHandlers())
			for _, key := range readOnlyGatewayWriteRoutes {
				if _, ok := routes[key]; ok {
					t.Errorf("关闭态只读网关不得注册写路由 %s（写路径必须彻底消失）", key)
				}
			}
		})
	})
}

// TestReadOnlyGatewayOffHidesReadRoutes 验证 read-only-gateway=false 的另一半语义：
// 关掉它，连历史查询也不提供（运维显式选择「彻底不可达」）。
//
// 为什么需要这个开关而不是永远开着：某些合规场景要求「关闭即彻底不可达」，
// 连历史内容都不留在可达面上。此时导出端点仍是搬迁通道（它不暴露浏览能力）。
func TestReadOnlyGatewayOffHidesReadRoutes(t *testing.T) {
	withConfigDelivery(t, false, func() {
		withReadOnlyGateway(t, false, func() {
			routes := walkedRoutes(t, configDeliveryTestHandlers())
			for _, key := range append(append([]string{}, readOnlyGatewayV1GetRoutes...), readOnlyGatewayV2GetRoutes...) {
				if _, ok := routes[key]; ok {
					t.Errorf("read-only-gateway=false 时不应注册 %s", key)
				}
			}
		})
	})
}

// TestReadOnlyGatewayIrrelevantWhenEnabled 验证只读网关**不影响开启态**：
// 能力整体开启时全部端点都在，与网关开关取值无关。
//
// 这条防的是一类典型错误：把判定写成 `!enabled || readOnly` 或用 else-if 顺序错位，
// 导致开启态误走只读分支、写端点全丢。
func TestReadOnlyGatewayIrrelevantWhenEnabled(t *testing.T) {
	withConfigDelivery(t, true, func() {
		withReadOnlyGateway(t, false, func() {
			routes := walkedRoutes(t, configDeliveryTestHandlers())
			for _, key := range readOnlyGatewayWriteRoutes {
				if _, ok := routes[key]; !ok {
					t.Errorf("开启态应注册写路由 %s（与只读网关开关无关）", key)
				}
			}
			for _, key := range readOnlyGatewayV1GetRoutes {
				if _, ok := routes[key]; !ok {
					t.Errorf("开启态应注册读路由 %s", key)
				}
			}
		})
	})
}

// TestReadOnlyGatewayReturns404ForWrites 对真实路由器发请求，断言关闭态写操作回 404 而非 403。
//
// 与上面「路由不注册」的用例互补：路由不注册到「返回什么码」之间还有 SPA 回退与中间件链。
func TestReadOnlyGatewayReturns404ForWrites(t *testing.T) {
	withConfigDelivery(t, false, func() {
		withReadOnlyGateway(t, true, func() {
			authn := debugTestAuth(t)
			token, err := authn.Login("admin", "test-pass")
			if err != nil {
				t.Fatalf("签发测试令牌失败: %v", err)
			}
			router := NewRouter(configDeliveryTestHandlers(), "", authn, debugRejectAllKeys{}, nil)
			cases := []struct{ method, path string }{
				{http.MethodPost, "/admin/v1/configs"},
				{http.MethodPut, "/admin/v1/configs/1"},
				{http.MethodDelete, "/admin/v1/configs/1"},
				{http.MethodPost, "/admin/v2/config-files"},
				{http.MethodDelete, "/admin/v2/config-files/1"},
				{http.MethodPost, "/admin/v2/assets/rescan"},
				{http.MethodPost, "/admin/v2/change-orders"},
				{http.MethodPost, "/admin/v2/change-orders/1/rollback"},
				{http.MethodPost, "/admin/v1/override-sets"},
			}
			for _, c := range cases {
				req := httptest.NewRequest(c.method, c.path, nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code == http.StatusForbidden {
					t.Errorf("%s %s 关闭态不得回 403（会暴露这里曾有东西）", c.method, c.path)
					continue
				}
				if rec.Code != http.StatusNotFound {
					t.Errorf("%s %s 关闭态写操作应回 404，实际 %d", c.method, c.path, rec.Code)
				}
			}
		})
	})
}

// TestExportEndpointSurvivesFeatureOff 守护 spec §9.1 的关键前提：
// 导出端点**独立于业务路由**，关闭配置下发后依然可用——它正是关闭后唯一的搬迁通道。
func TestExportEndpointSurvivesFeatureOff(t *testing.T) {
	withConfigDelivery(t, false, func() {
		withReadOnlyGateway(t, false, func() {
			routes := walkedRoutes(t, configDeliveryTestHandlers())
			if _, ok := routes["POST /admin/v1/export/config-delivery"]; !ok {
				t.Fatal("关闭配置下发后导出端点必须仍在（它是搬迁的唯一通道）")
			}
		})
	})
}

// TestExportEndpointRegisteredWhenEnabled 验证开启态同样有导出端点（提前演练导入）。
func TestExportEndpointRegisteredWhenEnabled(t *testing.T) {
	withConfigDelivery(t, true, func() {
		routes := walkedRoutes(t, configDeliveryTestHandlers())
		if _, ok := routes["POST /admin/v1/export/config-delivery"]; !ok {
			t.Fatal("开启配置下发时导出端点也应注册")
		}
	})
}

// TestConfigDeliveryReadOnlyActiveTruthTable 锁定两个开关的组合语义（纯函数级）。
//
// 单独测这个组合是因为它是本改动最容易写反的一处：
// `!enabled && readOnly` 与 `!enabled || readOnly` 只差一个字符，
// 前者是「关闭态只读」，后者会让能力开启时也走只读分支。
func TestConfigDeliveryReadOnlyActiveTruthTable(t *testing.T) {
	cases := []struct {
		enabled  bool
		readOnly bool
		want     bool
	}{
		{enabled: false, readOnly: true, want: true},
		{enabled: false, readOnly: false, want: false},
		{enabled: true, readOnly: true, want: false},
		{enabled: true, readOnly: false, want: false},
	}
	for _, c := range cases {
		SetConfigDeliveryFeature(c.enabled)
		SetConfigDeliveryReadOnlyGateway(c.readOnly)
		if got := configDeliveryReadOnlyActive(); got != c.want {
			t.Errorf("enabled=%v readOnly=%v 时只读网关应=%v，实际 %v", c.enabled, c.readOnly, c.want, got)
		}
	}
	// 恢复到本包默认态（main_test.go 里开着的那个），避免污染后续用例
	SetConfigDeliveryFeature(true)
	SetConfigDeliveryReadOnlyGateway(false)
}

// TestConfigDeliveryExportHandlerWired 验证导出 handler 被注入时路由出现、未注入时消失。
//
// 「未注入则消失」是刻意的 fail-closed：测试装配与最小部署可不带导出能力，
// 但绝不能在 handler 为 nil 时注册一条调用即 panic 的路由。
func TestConfigDeliveryExportHandlerWired(t *testing.T) {
	// 从「显式不带导出 handler」的基座出发：configDeliveryTestHandlers 带它（生产形态），
	// 故这里先摘掉再逐步验证。
	h := configDeliveryTestHandlers()
	h.ConfigDeliveryExport = nil
	routes := walkedRoutes(t, h)
	if _, ok := routes["POST /admin/v1/export/config-delivery"]; ok {
		t.Error("未注入导出 handler 时不应注册该路由")
	}
	h.ConfigDeliveryExport = &handler.ConfigDeliveryExportHandler{}
	routes = walkedRoutes(t, h)
	if _, ok := routes["POST /admin/v1/export/config-delivery"]; !ok {
		t.Error("注入导出 handler 后应注册该路由")
	}
}

// TestExportRouteNeedsFullRole 验证导出端点的能力要求是 management.direct：
// readonly 角色（只具 management.read）不得导走全量数据。
//
// 这不只是「写不写」的问题——导出的是一条**绕过所有逐条内容审计的全量通道**，
// 若 readonly 密钥也能调，就等于给只读凭据开了一个批量带走敏感配置的后门。
func TestExportRouteNeedsFullRole(t *testing.T) {
	descriptor, ok := adminRouteCatalog[adminRouteKey(http.MethodPost, "/admin/v1/export/config-delivery")]
	if !ok {
		t.Fatal("导出路由未登记授权描述符")
	}
	if descriptor.Capability != auth.CapabilityManagementDirect {
		t.Errorf("导出应要求 %s（readonly 不得导出全量数据），实际 %s",
			auth.CapabilityManagementDirect, descriptor.Capability)
	}
	readOnly := auth.MCPPrincipal("mcp-x", "只读测试", model.MCPClientProfileObserver)
	if readOnly.HasCapability(descriptor.Capability) {
		t.Error("observer 主体不应具备导出能力")
	}
}

// TestAPIPathsNeverHitSPAFallback 钉住 FR-284 修复后的语义：API 前缀（/admin/、/beacon/）下的
// 未匹配路径一律回 404 JSON，**不得**落入 SPA 回退——即使内嵌前端对任意路径都回 200 + HTML
// （生产 embedweb 的真实行为）。回归背景：配置下发关闭后未注册的写端点曾拿到 200 + index.html，
// API 调用方会把 HTML 当成功响应解析。
func TestAPIPathsNeverHitSPAFallback(t *testing.T) {
	withConfigDelivery(t, false, func() {
		withReadOnlyGateway(t, true, func() {
			authn := debugTestAuth(t)
			token, err := authn.Login("admin", "test-pass")
			if err != nil {
				t.Fatalf("签发测试令牌失败: %v", err)
			}
			handlers := configDeliveryTestHandlers()
			// 模拟生产 embedweb：任何路径都回 200 + HTML。若 API 路径落进这里即回归。
			handlers.Web = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("<html>spa</html>"))
			})
			router := NewRouter(handlers, "", authn, debugRejectAllKeys{}, nil)

			// API 前缀的未匹配路径：必须 404，且响应不是 SPA 的 HTML
			for _, c := range []struct{ method, path string }{
				{http.MethodPost, "/admin/v1/configs"},
				{http.MethodGet, "/admin/v1/definitely-not-a-route"},
				{http.MethodGet, "/admin/v2/definitely-not-a-route"},
			} {
				req := httptest.NewRequest(c.method, c.path, nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != http.StatusNotFound {
					t.Errorf("%s %s API 前缀未匹配路径应回 404，实际 %d", c.method, c.path, rec.Code)
				}
				if strings.Contains(rec.Body.String(), "<html>") {
					t.Errorf("%s %s API 前缀路径不得拿到 SPA HTML", c.method, c.path)
				}
			}

			// agent 数据面前缀：鉴权中间件先于路由存在性判定，未认证即 401——
			// 分层正确且同样不触 SPA；断言核心只有一条：永远拿不到 200 + HTML。
			agentReq := httptest.NewRequest(http.MethodGet, "/beacon/v1/agent/definitely-not-a-route", nil)
			agentRec := httptest.NewRecorder()
			router.ServeHTTP(agentRec, agentReq)
			if agentRec.Code == http.StatusOK || strings.Contains(agentRec.Body.String(), "<html>") {
				t.Errorf("agent 前缀未匹配路径不得拿到 SPA HTML，实际 %d", agentRec.Code)
			}

			// 非 API 路径：仍走 SPA 回退（200 + HTML），前端 history 路由不受影响
			req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html>") {
				t.Errorf("非 API 路径应走 SPA 回退，实际 %d", rec.Code)
			}
		})
	})
}
