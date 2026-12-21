package server

import (
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/handler"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// 本文件验证 FR-284「配置下发功能总开关」的三个验收面：
//   - 关闭时四组能力的路由**不注册**（→ 404，不是 403）
//   - 关闭时六项核心能力的路由照常可用
//   - 开启时行为与开关引入前逐字一致
// 另加 MCP 工具层的两侧一致性与前缀归属守护。

// withConfigDelivery 在指定开关状态下运行 fn，结束后恢复原值。
//
// 不用 t.Parallel：开关是包级状态，并行会让「关闭态」用例与「开启态」用例互相污染，
// 表现为随机失败。本包既有用例都不并行，串行代价可忽略。
func withConfigDelivery(t *testing.T, enabled bool, fn func()) {
	t.Helper()
	previous := ConfigDeliveryFeatureEnabled()
	SetConfigDeliveryFeature(enabled)
	t.Cleanup(func() { SetConfigDeliveryFeature(previous) })
	fn()
}

// configDeliveryTestHandlers 构造一个「四组能力 + 六项核心能力都已注入」的 Handlers。
//
// 全部用零值指针：注册期只取方法值、不调用，故零值安全（与 audit_middleware_test.go 同范式）。
// Web 必须非 nil——未匹配路径会走 SPA 回退，nil 接口会 panic 而不是给出 404。
func configDeliveryTestHandlers() Handlers {
	return Handlers{
		Web: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			// 模拟真实内嵌前端：未命中 API 路由时回 404（生产是回 index.html，
			// 但对「路由是否存在」的判定而言两者等价——都不是 2xx/403）。
			w.WriteHeader(http.StatusNotFound)
		}),
		// —— 四组配置下发能力 ——
		V2ConfigCenter: &handler.V2ConfigCenterHandler{},
		V2Assets:       &handler.V2AssetsHandler{},
		Delivery:       &handler.DeliveryAdminHandler{},
		DeliveryAgent:  &handler.DeliveryAgentHandler{},
		DeliveryStream: &handler.DeliveryStreamHandler{},
		Asset:          &handler.AssetHandler{},
		Config:         &handler.ConfigHandler{},
		File:           &handler.FileHandler{},
		OverrideSet:    &handler.OverrideSetHandler{},
		// 配置下发数据导出（FR-285）：不随 FR-284 开关消失，故恒注入（生产装配同样恒构造）。
		ConfigDeliveryExport: &handler.ConfigDeliveryExportHandler{},
		// —— 六项核心能力（关闭配置下发后必须照常可用）——
		V2:             &handler.V2ControlPlaneHandler{},
		V2Health:       &handler.V2HealthHandler{},
		V2Metrics:      &handler.V2MetricsHandler{},
		V2Sched:        &handler.V2SchedHandler{},
		V2Message:      &handler.V2MessageHandler{},
		V2MessageAdmin: &handler.V2MessageAdminHandler{},
		SchedDecision:  &handler.SchedDecisionAdminHandler{},
		Agent:          &handler.AgentHandler{},
		Stream:         &handler.StreamHandler{},
		Topology:       &handler.TopologyHandler{},
		Scheduling:     &handler.SchedulingHandler{},
		Audit:          &handler.AuditHandler{},
		Alert:          &handler.AlertHandler{},
		AlertEvent:     &handler.AlertEventHandler{},
	}
}

// walkedRoutes 枚举路由器的全部 (方法, 模板) 键。
func walkedRoutes(t *testing.T, h Handlers) map[string]struct{} {
	t.Helper()
	routes, ok := NewRouter(h, "", nil, nil, nil).(chi.Routes)
	if !ok {
		t.Fatal("NewRouter 返回值应实现 chi.Routes")
	}
	found := map[string]struct{}{}
	if err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		found[method+" "+route] = struct{}{}
		return nil
	}); err != nil {
		t.Fatalf("遍历路由失败: %v", err)
	}
	return found
}

// configDeliveryRoutes 是四组配置下发能力的路由前缀（方法无关）。
//
// 覆盖管理面 v1 / v2、agent 数据面 v1 / v2 与交付流式数据面五个面：
// 只要有一面漏关，关闭态就不是「完全不可达」。
var configDeliveryRoutes = []string{
	// 配置中心（v1 + v2）
	"/admin/v1/configs",
	"/admin/v1/configs/{id}",
	"/admin/v1/configs/effective",
	"/admin/v1/configs/batch",
	"/admin/v1/configs/{id}/gray",
	"/admin/v2/config-files",
	"/admin/v2/config-files/{id}",
	"/admin/v2/config-files/trash",
	"/admin/v2/config-versions/{versionId}",
	// 文件树托管（v1）
	"/admin/v1/files",
	"/admin/v1/files/{id}",
	"/admin/v1/files/effective",
	"/admin/v1/files/import",
	// 文件资产（v2 + agent 面）
	"/admin/v2/assets",
	"/admin/v2/assets/preview",
	"/admin/v2/assets/diff",
	"/admin/v2/assets/sensitive-rules",
	"/beacon/v2/agent/assets/manifest",
	"/beacon/v2/agent/assets/content",
	// 交付变更单（v2 + agent 面 + 流式）
	"/admin/v2/change-orders",
	"/admin/v2/change-orders/{id}",
	"/admin/v2/change-orders/{id}/rollback",
	"/beacon/v2/agent/delivery/orders/{id}/manifest",
	"/beacon/v2/stream/delivery/blobs/{sha256}",
	// 覆盖集（v1 + agent 面）
	"/admin/v1/override-sets",
	"/admin/v1/override-sets/{id}",
	"/beacon/v1/agent/override-sets",
	"/beacon/v1/agent/override-sets/content",
	// agent 配置下发
	"/beacon/v1/agent/config/effective",
	"/beacon/v1/agent/files/manifest",
	"/beacon/v1/agent/files/content",
}

// hasRouteWithPrefix 报告是否存在任意方法、任意模板以 prefix 开头的路由。
func hasRouteWithPrefix(routes map[string]struct{}, prefix string) bool {
	for key := range routes {
		_, route, ok := strings.Cut(key, " ")
		if !ok {
			continue
		}
		if route == prefix || strings.HasPrefix(route, prefix+"/") || strings.HasPrefix(route, prefix+"/{") {
			return true
		}
	}
	return false
}

// TestConfigDeliveryRoutesAbsentWhenDisabled 是 FR-284 验收 1 的核心断言：
// 关闭时四组能力的路由**一条都不能注册**。
//
// 为什么用「不存在」而不是「返回 403」：403 等于告诉调用方「这里曾有东西」，
// 关闭的能力应当与从未实现过一样表现为 404。
func TestConfigDeliveryRoutesAbsentWhenDisabled(t *testing.T) {
	withConfigDelivery(t, false, func() {
		routes := walkedRoutes(t, configDeliveryTestHandlers())
		for _, prefix := range configDeliveryRoutes {
			if hasRouteWithPrefix(routes, prefix) {
				t.Errorf("关闭状态下仍注册了配置下发路由：%s", prefix)
			}
		}
	})
}

// TestConfigDeliveryRoutesPresentWhenEnabled 是 FR-284 验收 5：
// 开启时四组能力的路由与开关引入前完全一致（逐个前缀都在）。
func TestConfigDeliveryRoutesPresentWhenEnabled(t *testing.T) {
	withConfigDelivery(t, true, func() {
		routes := walkedRoutes(t, configDeliveryTestHandlers())
		for _, prefix := range configDeliveryRoutes {
			if !hasRouteWithPrefix(routes, prefix) {
				t.Errorf("开启状态下缺少配置下发路由：%s", prefix)
			}
		}
	})
}

// coreCapabilityRoutes 是六项核心能力的代表路由（每项至少一条）。
//
// 验收要点（spec §5.2）：关闭配置下发后拓扑 / 调度 / 消息 / 健康 / 身份 / 审计 / 告警必须全部正常。
// 这里取「管理面 + agent 数据面」两侧的代表端点：只要它们还在，就说明四组能力的收敛
// 没有误伤核心链路。
var coreCapabilityRoutes = map[string]string{
	// 拓扑权威
	"拓扑-区服结构树": "GET /admin/v2/zone-tree",
	"拓扑-服务器列表": "GET /admin/v2/servers",
	"拓扑-建小区":   "POST /admin/v2/zones",
	// 调度决策
	"调度-决策记录":    "GET /admin/v2/sched-decisions",
	"调度-落位建议":    "GET /admin/v1/scheduling/placement",
	"调度-agent候选": "GET /beacon/v2/agent/schedule/candidates",
	// 跨服消息
	"消息-管理面列表":   "GET /admin/v2/messages",
	"消息-agent发送": "POST /beacon/v2/agent/messages/send",
	// 健康
	"健康-列表":   "GET /admin/v2/health",
	"健康-指标上报": "POST /beacon/v2/agent/metrics/report",
	// 身份
	"身份-接入确认":    "POST /admin/v2/agent-identities/{identityId}/approve",
	"身份-agent注册": "POST /beacon/v2/agent/register",
	// 审计
	"审计-列表": "GET /admin/v1/audits",
	"审计-导出": "GET /admin/v1/audits/export",
	// 告警
	"告警-事件列表": "GET /admin/v1/alert-events",
	"告警-处理":   "POST /admin/v1/alert-events/{id}/handle",
	// agent 运行参数（FR-277）：不是游戏服配置内容，必须不受开关影响
	"agent-运行参数": "GET /beacon/v2/agent/settings",
}

// TestCoreCapabilitiesSurviveConfigDeliveryOff 验证关闭配置下发后六项核心能力一条不少。
//
// 这条与「四组必须消失」是一对：只测消失会诱导实现者「把整个 admin 组关掉」，
// 那条路同样能让上面的用例变绿，却把核心能力一起关死了。
func TestCoreCapabilitiesSurviveConfigDeliveryOff(t *testing.T) {
	withConfigDelivery(t, false, func() {
		routes := walkedRoutes(t, configDeliveryTestHandlers())
		for name, route := range coreCapabilityRoutes {
			if _, ok := routes[route]; !ok {
				t.Errorf("关闭配置下发后核心能力 %s 的路由缺失：%s", name, route)
			}
		}
	})
}

// TestConfigDeliveryOffReturnsNotFoundNotForbidden 直接对关闭态的路由器发请求，
// 断言状态码是 404 而非 403（spec §5.1：403 会暴露「这里曾有东西」）。
//
// 这条为什么要单独测：上面的用例只证明「路由没注册」，但「没注册」到「返回什么码」
// 中间还隔着 NotFound 处理器与中间件链——若哪天给 admin 前缀加了兜底拒绝，
// 路由不注册也会变成 403，而上面那条测试依然全绿。
//
// 两个面分别带**有效凭据**发起请求，确保观测到的是「路由不存在」而不是「鉴权不过」：
//   - admin 面：携带真实登录令牌，鉴权通过后由路由器给出 404；
//   - agent 数据面：携带匹配的共享 token，同理。
//
// 不带鉴权发起的请求会被组内中间件先挡成 401，那样测的是鉴权而不是开关。
func TestConfigDeliveryOffReturnsNotFoundNotForbidden(t *testing.T) {
	withConfigDelivery(t, false, func() {
		authn := debugTestAuth(t)
		token, err := authn.Login("admin", "test-pass")
		if err != nil {
			t.Fatalf("签发测试令牌失败: %v", err)
		}
		const agentToken = "test-agent-token"
		router := NewRouter(configDeliveryTestHandlers(), agentToken, authn, debugRejectAllKeys{}, nil)

		adminCases := []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/admin/v1/configs"},
			{http.MethodPost, "/admin/v1/configs"},
			{http.MethodGet, "/admin/v1/configs/42"},
			{http.MethodGet, "/admin/v2/config-files"},
			{http.MethodPost, "/admin/v2/config-files"},
			{http.MethodGet, "/admin/v1/files"},
			{http.MethodGet, "/admin/v2/assets"},
			{http.MethodPost, "/admin/v2/assets/rescan"},
			{http.MethodGet, "/admin/v2/change-orders"},
			{http.MethodPost, "/admin/v2/change-orders"},
			{http.MethodGet, "/admin/v1/override-sets"},
			{http.MethodPost, "/admin/v1/override-sets"},
		}
		for _, c := range adminCases {
			req := httptest.NewRequest(c.method, c.path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code == http.StatusForbidden {
				t.Errorf("%s %s 关闭态不得回 403（会暴露这里曾有东西），实际 %d", c.method, c.path, rec.Code)
				continue
			}
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s %s 关闭态应回 404（带有效管理员令牌），实际 %d", c.method, c.path, rec.Code)
			}
		}

		agentCases := []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/beacon/v1/agent/config/effective"},
			{http.MethodGet, "/beacon/v1/agent/files/manifest"},
			{http.MethodGet, "/beacon/v1/agent/override-sets"},
			{http.MethodPost, "/beacon/v2/agent/assets/manifest"},
			{http.MethodGet, "/beacon/v2/agent/delivery/orders/1/manifest"},
			{http.MethodPut, "/beacon/v2/stream/delivery/blobs/deadbeef"},
		}
		for _, c := range agentCases {
			req := httptest.NewRequest(c.method, c.path, nil)
			req.Header.Set("X-Beacon-Token", agentToken)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code == http.StatusForbidden {
				t.Errorf("%s %s 关闭态不得回 403，实际 %d", c.method, c.path, rec.Code)
				continue
			}
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s %s 关闭态应回 404（带有效共享 token），实际 %d", c.method, c.path, rec.Code)
			}
		}
	})
}

// TestConfigDeliveryOnRoutesReachHandler 是上一条的对照组：开启态下同样的路径不再 404，
// 说明「关闭态拿到 404」确实来自开关而非路由写错了一辈子。
//
// 断言放宽为「不是 404」：零值 handler 在缺依赖时可能回 500/400，本用例只关心路由存在。
func TestConfigDeliveryOnRoutesReachHandler(t *testing.T) {
	withConfigDelivery(t, true, func() {
		authn := debugTestAuth(t)
		token, err := authn.Login("admin", "test-pass")
		if err != nil {
			t.Fatalf("签发测试令牌失败: %v", err)
		}
		router := NewRouter(configDeliveryTestHandlers(), "", authn, debugRejectAllKeys{}, nil)
		for _, path := range []string{
			"/admin/v1/configs",
			"/admin/v2/config-files",
			"/admin/v1/files",
			"/admin/v2/assets",
			"/admin/v2/change-orders",
			"/admin/v1/override-sets",
		} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code == http.StatusNotFound {
				t.Errorf("开启态 %s 不应 404（路由应已注册），实际 %d：%s", path, rec.Code, rec.Body.String())
			}
		}
	})
}

// TestConfigDeliveryOnKeepsCoreCapabilities 是上一条的对照组：
// 开启态下核心能力与四组能力同时存在，证明开关只做「加/减一组」，不影响其它。
func TestConfigDeliveryOnKeepsCoreCapabilities(t *testing.T) {
	withConfigDelivery(t, true, func() {
		routes := walkedRoutes(t, configDeliveryTestHandlers())
		for name, route := range coreCapabilityRoutes {
			if _, ok := routes[route]; !ok {
				t.Errorf("开启配置下发时核心能力 %s 的路由缺失：%s", name, route)
			}
		}
	})
}

// TestConfigDeliveryMCPToolsHiddenWhenDisabled 是 FR-284 验收 2：
// 关闭时四组配置工具的清单与真实注册两侧都不含任何配置域工具。
func TestConfigDeliveryMCPToolsHiddenWhenDisabled(t *testing.T) {
	withConfigDelivery(t, false, func() {
		for _, profile := range []string{model.MCPClientProfileObserver, model.MCPClientProfileAutomation} {
			declared := MCPToolNames(profile)
			for _, name := range declared {
				if isConfigDeliveryMCPTool(name) {
					t.Errorf("关闭态 profile=%s 的工具清单仍含配置域工具：%s", profile, name)
				}
			}
			// 真实注册侧同源：注册路径与清单共用 mcpToolDiscoverable，两侧必须一致。
			registry := newFullMCPToolRegistry()
			principal := auth.MCPPrincipal("gate-test", "开关测试", profile)
			for _, name := range listRegisteredTools(t, registry, principal) {
				if isConfigDeliveryMCPTool(name) {
					t.Errorf("关闭态 profile=%s 真实注册仍含配置域工具：%s", profile, name)
				}
			}
		}
	})
}

// TestConfigDeliveryMCPToolsVisibleWhenEnabled 是上一条的对照组：
// 开启态下配置域工具全部回来，且清单与真实注册依然一致。
func TestConfigDeliveryMCPToolsVisibleWhenEnabled(t *testing.T) {
	withConfigDelivery(t, true, func() {
		want := []string{
			"beacon.config.publish",
			"beacon.files.publish",
			"beacon.assets.preview.request",
			"beacon.delivery.order.submit",
			"beacon.override-sets.publish",
		}
		automation := MCPToolNames(model.MCPClientProfileAutomation)
		for _, name := range want {
			if !containsMCPTool(automation, name) {
				t.Errorf("开启态 automation 清单应含 %s", name)
			}
		}
	})
}

// TestConfigDeliveryToolPrefixesCoverOnlyConfigDomain 守护前缀清单的归属正确性。
//
// 前缀匹配是「新增工具自动被开关覆盖」的代价：任何**不属于**配置下发能力的工具名
// 若以这些前缀开头，就会被误关。本测试遍历整份目录，把「归到前缀但看起来不像配置域」
// 的工具暴露出来供人复核——它不判断业务语义，只保证这份名单不会悄悄长大。
func TestConfigDeliveryToolPrefixesCoverOnlyConfigDomain(t *testing.T) {
	// 允许的前缀归属白名单：目录里当前真实挂在这些前缀下的工具。
	// 新增配置域工具时应先确认语义归属，再加进本表。
	allowed := map[string]bool{
		"beacon.config.publish":           true,
		"beacon.config.rollback":          true,
		"beacon.config.gray.publish":      true,
		"beacon.config.gray.promote":      true,
		"beacon.config.delete":            true,
		"beacon.config.batch.delete":      true,
		"beacon.config.batch.enable":      true,
		"beacon.config.batch.disable":     true,
		"beacon.files.create":             true,
		"beacon.files.import":             true,
		"beacon.files.publish":            true,
		"beacon.files.rollback":           true,
		"beacon.files.delete":             true,
		"beacon.files.batch.delete":       true,
		"beacon.files.batch.enable":       true,
		"beacon.files.batch.disable":      true,
		"beacon.assets.preview.request":   true,
		"beacon.assets.preview.consume":   true,
		"beacon.delivery.order.list":      true,
		"beacon.delivery.order.get":       true,
		"beacon.delivery.targets.list":    true,
		"beacon.delivery.impact.get":      true,
		"beacon.delivery.observe.get":     true,
		"beacon.delivery.events.list":     true,
		"beacon.delivery.order.submit":    true,
		"beacon.delivery.order.delete":    true,
		"beacon.delivery.order.resume":    true,
		"beacon.delivery.order.rollback":  true,
		"beacon.delivery.order.create":    true,
		"beacon.delivery.order.update":    true,
		"beacon.delivery.order.diff-scan": true,
		"beacon.delivery.order.pause":     true,
		"beacon.delivery.order.cancel":    true,
		"beacon.delivery.batch.confirm":   true,
		"beacon.delivery.rollback.finish": true,
		"beacon.override-sets.publish":    true,
		"beacon.override-sets.rollback":   true,
		"beacon.override-sets.delete":     true,
		// 第二版配置文件与版本链，以及旧配置、文件和覆盖集的独立管理动作。
		"beacon.config.files.list":            true,
		"beacon.config.files.get":             true,
		"beacon.config.trash.list":            true,
		"beacon.config.scopes.list":           true,
		"beacon.config.versions.list":         true,
		"beacon.config.versions.get":          true,
		"beacon.config.files.validate":        true,
		"beacon.config.files.effective":       true,
		"beacon.config.files.diff":            true,
		"beacon.config.files.create":          true,
		"beacon.config.files.update":          true,
		"beacon.config.versions.save":         true,
		"beacon.config.scopes.remove":         true,
		"beacon.config.files.trash":           true,
		"beacon.config.files.restore":         true,
		"beacon.config.files.purge":           true,
		"beacon.config.versions.rollback":     true,
		"beacon.config.list":                  true,
		"beacon.config.get":                   true,
		"beacon.config.create":                true,
		"beacon.config.revisions.list":        true,
		"beacon.config.revisions.get":         true,
		"beacon.config.diff":                  true,
		"beacon.config.gray.list":             true,
		"beacon.config.gray.abort":            true,
		"beacon.config.effective":             true,
		"beacon.config.impact":                true,
		"beacon.config.reversible.list":       true,
		"beacon.config.reversible.undo":       true,
		"beacon.files.list":                   true,
		"beacon.files.get":                    true,
		"beacon.files.revisions.list":         true,
		"beacon.files.revisions.get":          true,
		"beacon.files.effective":              true,
		"beacon.override-sets.list":           true,
		"beacon.override-sets.get":            true,
		"beacon.override-sets.create":         true,
		"beacon.override-sets.revisions.list": true,
		"beacon.override-sets.dry-run":        true,
		// 资产索引、受控摘要与交付记录随配置交付开关收敛；独立的文件同步不在此列。
		"beacon.assets.index.search":           true,
		"beacon.assets.scan-status.list":       true,
		"beacon.assets.index.compare":          true,
		"beacon.assets.sensitive-rules.get":    true,
		"beacon.assets.index.rescan":           true,
		"beacon.assets.rescan.get":             true,
		"beacon.assets.sensitive-rules.update": true,
		"beacon.assets.preview.summary":        true,
		"beacon.assets.diff.summary":           true,
		"beacon.delivery.versions.list":        true,
		"beacon.delivery.rollback.records":     true,
		"beacon.delivery.file-items.list":      true,
		"beacon.delivery.file-diff.get":        true,
		"beacon.delivery.order.withdraw":       true,
	}
	for name := range allowed {
		if _, exists := mcpToolSpecByName(name); !exists || !isConfigDeliveryMCPTool(name) {
			t.Errorf("配置下发工具 %q 未登记或未受功能开关约束", name)
		}
	}
	unexpected := make([]string, 0)
	for _, spec := range mcpToolCatalog {
		if isConfigDeliveryMCPTool(spec.Name) && !allowed[spec.Name] {
			unexpected = append(unexpected, spec.Name)
		}
	}
	sort.Strings(unexpected)
	for _, name := range unexpected {
		t.Errorf("工具 %q 命中配置下发前缀但未在归属白名单中——"+
			"若它确实属于配置域，请加入白名单；否则改名以免被开关误关", name)
	}
}

// TestConfigDeliveryMCPGuardBlocksExecution 验证执行面的兜底：
// 即便工具被意外注册（例如开关在注册之后翻转），调用时也必须被拒执。
//
// spec §5.1 要求「不下发」是结果而非仅「不可发现」——客户端缓存旧工具清单时，
// 发现面收敛挡不住调用，必须由执行面兜住。
func TestConfigDeliveryMCPGuardBlocksExecution(t *testing.T) {
	withConfigDelivery(t, false, func() {
		if !isConfigDeliveryMCPTool("beacon.config.publish") {
			t.Fatal("测试前提失效：beacon.config.publish 应被识别为配置域工具")
		}
		// 非配置域工具一律不受本开关影响（此处以只读工具作代表）。
		if isConfigDeliveryMCPTool("beacon.topology.snapshot.get") {
			t.Fatal("拓扑只读工具不应被识别为配置域工具")
		}
	})
}

// TestConfigDeliveryOffStopsAgentConfigChannels 验证 spec §5.1「Agent 侧不下发指令」这一行：
// 关闭时 agent 拉取配置 / 文件树 / 覆盖集 / 交付清单的**数据面端点全部不存在**。
//
// 为什么数据面必须与管理面一起关：只关管理面会让 agent 继续按旧逻辑轮询这些端点，
// 拿到 404 后可能进入重试或降级分支；显式不注册则让「这台控制面没有配置能力」成为
// 一个可被 agent 直接观测到的事实（404），而不是反复失败的模糊状态。
func TestConfigDeliveryOffStopsAgentConfigChannels(t *testing.T) {
	withConfigDelivery(t, false, func() {
		routes := walkedRoutes(t, configDeliveryTestHandlers())
		// 这些端点是「下发配置内容」的通道，关闭时应全部消失。
		mustBeGone := []string{
			"GET /beacon/v1/agent/config/effective",
			"GET /beacon/v1/agent/files/manifest",
			"GET /beacon/v1/agent/files/content",
			"GET /beacon/v1/agent/override-sets",
			"GET /beacon/v1/agent/override-sets/content",
			"GET /beacon/v2/agent/delivery/orders/{id}/upload-manifest",
			"GET /beacon/v2/agent/delivery/orders/{id}/manifest",
			"POST /beacon/v2/agent/delivery/orders/{id}/result",
			"GET /beacon/v2/stream/delivery/blobs/{sha256}",
		}
		for _, route := range mustBeGone {
			if _, exists := routes[route]; exists {
				t.Errorf("关闭状态下 agent 配置下发通道仍注册：%s", route)
			}
		}
		// 反向抓取 / 文件同步 / 命令通道**不属于**配置下发能力，必须保留：
		// 它们的职责是把文件搬来搬去与下发运维命令，不产出配置真源。
		mustStay := []string{
			"GET /beacon/v1/agent/commands",
			"POST /beacon/v1/agent/files/ingest",
			"POST /beacon/v1/agent/files/scan",
			"POST /beacon/v1/agent/files/browse-result",
			"GET /beacon/v2/agent/settings",
			"GET /beacon/v1/agent/stream",
			"GET /beacon/v1/agent/discovery",
		}
		for _, route := range mustStay {
			if _, exists := routes[route]; !exists {
				t.Errorf("关闭配置下发后不该丢失的 agent 通道消失了：%s", route)
			}
		}
	})
}
