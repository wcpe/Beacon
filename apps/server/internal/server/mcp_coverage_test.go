package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/handler"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

// mcpCoverageRoute 是一个管理路由的逐项覆盖记录。
// 键必须是 chi.Walk 返回的完整「方法 + 路径模板」，禁止使用前缀推断。
type mcpCoverageRoute struct {
	Key    string
	Domain string
	Status string
	Reason string
	Tools  []string
}

// mcpCoverageRouteGroup 只存精确路由键，新增路由若未加入分组会被门禁拒绝。
type mcpCoverageRouteGroup struct {
	Status string
	Domain string
	Reason string
	Tools  []string
	Keys   []string
}

// mcpCoverageTool 是工具目录的逐项域映射。
type mcpCoverageTool struct {
	Name   string
	Domain string
	Mode   string
}

type mcpCoverageToolGroup struct {
	Domain string
	Mode   string
	Names  []string
}

// mcpCoverageOperation 是操作注册表的逐项覆盖记录。
type mcpCoverageOperation struct {
	Domain string
	Status string
	Kind   string
	Tool   string
	Reason string
}

// mcpCoverageTestHandlers 装配所有可选处理器，使 chi.Walk 覆盖完整启动态路由。
// 路由构造只取方法值，不调用零值处理器；Web 使用非空 404 处理器避免未命中路径 panic。
func mcpCoverageTestHandlers() Handlers {
	return Handlers{
		Namespace:         &handler.NamespaceHandler{},
		Env:               &handler.EnvHandler{},
		V2:                &handler.V2ControlPlaneHandler{},
		V2Metrics:         &handler.V2MetricsHandler{},
		V2Health:          &handler.V2HealthHandler{},
		V2Sched:           &handler.V2SchedHandler{},
		V2Connection:      &handler.V2ConnectionHandler{},
		V2Message:         &handler.V2MessageHandler{},
		V2Roster:          &handler.V2RosterHandler{},
		V2ConnectionAdmin: &handler.V2ConnectionAdminHandler{},
		V2MessageAdmin:    &handler.V2MessageAdminHandler{},
		V2Archive:         &handler.V2ArchiveHandler{},
		V2AgentSettings:   &handler.V2AgentSettingsHandler{},
		AgentSettings:     &handler.AgentSettingsHandler{},
		SchedDecision:     &handler.SchedDecisionAdminHandler{},
		Agent:             &handler.AgentHandler{},
		Stream:            &handler.StreamHandler{},
		Instance:          &handler.InstanceHandler{},
		Topology:          &handler.TopologyHandler{},
		TopologyApply:     &handler.TopologyApplyHandler{},
		Serving:           &handler.ServingHandler{},
		Zone:              &handler.ZoneHandler{},
		Scheduling:        &handler.SchedulingHandler{},
		Audit:             &handler.AuditHandler{},
		Alert:             &handler.AlertHandler{},
		AlertEvent:        &handler.AlertEventHandler{},
		Metric:            &handler.MetricHandler{},
		System:            &handler.SystemHandler{},
		Observability:     &handler.ObservabilityHandler{},
		CommandObserve:    &handler.CommandObserveHandler{},
		Update:            &handler.UpdateHandler{},
		Auth:              &handler.AuthHandler{},
		APIKey:            &handler.APIKeyHandler{},
		MCPOAuth:          &handler.MCPOAuthHandler{},
		MCPConfig:         &handler.MCPConfigHandler{},
		MCPProtocol:       &MCPProtocolHandler{},
		MCPInvocation:     &handler.MCPInvocationHandler{},
		Approval:          &handler.ApprovalHandler{},
		Notification:      &handler.NotificationHandler{},
		Command:           &handler.CommandHandler{},
		Browse:            &handler.BrowseHandler{},
		FileSync:          &handler.FileSyncHandler{},
		AgentLog:          &handler.AgentLogHandler{},
		Settings:          &handler.SettingsHandler{},
		Web: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}),
	}
}

// mcpCoverageWalkRoutes 在完整装配态执行真实 chi.Walk。
func mcpCoverageWalkRoutes(t *testing.T) map[string]struct{} {
	t.Helper()
	routes, ok := NewRouter(mcpCoverageTestHandlers(), "coverage-agent-token", nil, nil, nil).(chi.Routes)
	if !ok {
		t.Fatal("NewRouter 未返回 chi.Routes，无法执行路由覆盖核对")
	}
	found := make(map[string]struct{})
	if err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/admin/v1/") || strings.HasPrefix(route, "/admin/v2/") {
			found[method+" "+route] = struct{}{}
		}
		return nil
	}); err != nil {
		t.Fatalf("chi.Walk 遍历管理路由失败：%v", err)
	}
	return found
}

func mcpCoverageRoutesFromGroups() []mcpCoverageRoute {
	var routes []mcpCoverageRoute
	for _, group := range mcpCoverageRouteGroups {
		for _, key := range group.Keys {
			routes = append(routes, mcpCoverageRoute{Key: key, Domain: group.Domain, Status: group.Status, Reason: group.Reason, Tools: append([]string(nil), group.Tools...)})
		}
	}
	return routes
}

func mcpCoverageToolsFromGroups() []mcpCoverageTool {
	var tools []mcpCoverageTool
	for _, group := range mcpCoverageToolGroups {
		for _, name := range group.Names {
			tools = append(tools, mcpCoverageTool{Name: name, Domain: group.Domain, Mode: group.Mode})
		}
	}
	return tools
}

func mcpCoverageApprovalRegistry() *authz.ApprovalRegistry {
	registry := buildApprovalRegistry()
	service.RegisterMessagePayloadApprovalAdapter(registry, &repository.MessageRepository{}, &service.SensitiveAccessGrantService{})
	return registry
}

func mcpCoverageRouteMode(routeKey string) string {
	descriptor, ok := adminRouteCatalog[routeKey]
	if !ok {
		return "未知"
	}
	switch descriptor.Operation {
	case "management.read", "approval.read", "content.read", "mcp.protocol", "auth.login":
		return "读"
	default:
		return "写"
	}
}

// TestMCPManagementCoverageRoutes 验证真实 chi.Walk、管理路由授权目录与逐项覆盖清单三者一致。
func TestMCPManagementCoverageRoutes(t *testing.T) {
	walked := mcpCoverageWalkRoutes(t)
	if err := validateAdminRouteCatalog(walked, adminRouteCatalog, false); err != nil {
		t.Fatalf("真实 chi.Walk 存在未登记管理路由：%v", err)
	}
	manifest := mcpCoverageRoutesFromGroups()
	seen := make(map[string]mcpCoverageRoute, len(manifest))
	validStatus := map[string]bool{"covered": true, "partial": true, "gap": true, "restricted": true, "historical": true, "internal": true, "catalog_only": true}
	for _, entry := range manifest {
		if entry.Key == "" || entry.Domain == "" || entry.Reason == "" || !validStatus[entry.Status] {
			t.Fatalf("路由覆盖项字段不完整：%+v", entry)
		}
		if entry.Status == "gap" || entry.Status == "partial" {
			t.Errorf("管理动作未完整覆盖：%s（%s）", entry.Key, entry.Reason)
		}
		if entry.Domain == "未分域" {
			t.Fatalf("路由仍未分域：%s；必须归入明确业务域并写明理由", entry.Key)
		}
		if _, exists := seen[entry.Key]; exists {
			t.Fatalf("路由覆盖项重复：%s", entry.Key)
		}
		seen[entry.Key] = entry
		if _, ok := adminRouteCatalog[entry.Key]; !ok {
			t.Fatalf("覆盖清单包含未在授权目录登记的路由：%s", entry.Key)
		}
		if (entry.Status == "covered" || entry.Status == "partial") && len(entry.Tools) == 0 {
			t.Fatalf("已覆盖或部分覆盖项必须列出工具：%s", entry.Key)
		}
		for _, tool := range entry.Tools {
			if _, ok := mcpToolSpecByName(tool); !ok {
				t.Fatalf("路由 %s 指向未登记 MCP 工具：%s", entry.Key, tool)
			}
		}
	}
	if len(seen) != len(adminRouteCatalog) {
		t.Fatalf("逐项路由清单数 %d 与授权目录数 %d 不一致", len(seen), len(adminRouteCatalog))
	}
	catalogOnly := make([]string, 0)
	for key := range adminRouteCatalog {
		entry := seen[key]
		if _, ok := walked[key]; ok {
			if entry.Status == "catalog_only" {
				t.Fatalf("标记为 catalog_only 的路由实际已装配：%s", key)
			}
			continue
		}
		if entry.Status != "catalog_only" {
			t.Fatalf("授权目录存在未装配路由但未显式标为 catalog_only：%s（状态=%s）", key, entry.Status)
		}
		catalogOnly = append(catalogOnly, key)
	}
	for key := range walked {
		if _, ok := seen[key]; !ok {
			t.Fatalf("真实 chi.Walk 路由未进入逐项覆盖清单：%s", key)
		}
	}
	sort.Strings(catalogOnly)
	wantCatalogOnly := []string{
		"PATCH /admin/v1/namespaces/{code}",
	}
	if strings.Join(catalogOnly, "\n") != strings.Join(wantCatalogOnly, "\n") {
		t.Fatalf("授权目录残留差异发生变化：实际=%v 期望=%v；请先核实真实 handler 再更新清单", catalogOnly, wantCatalogOnly)
	}
	stats := map[string]map[string]int{}
	for _, entry := range manifest {
		if stats[entry.Domain] == nil {
			stats[entry.Domain] = map[string]int{}
		}
		stats[entry.Domain][mcpCoverageRouteMode(entry.Key)+"/"+entry.Status]++
	}
	t.Logf("FR-289 路由基线：chi.Walk=%d，授权目录=%d，目录残留=%d，覆盖状态=%v", len(walked), len(adminRouteCatalog), len(catalogOnly), stats)
}

// TestMCPManagementCoverageTools 验证工具登记、主体配置可见性、真实注册路径和未登记注册痕迹。
func TestMCPManagementCoverageTools(t *testing.T) {
	oldProduction := auth.MCPProductionModeEnabled()
	oldDecide := auth.MCPApprovalDecideEnabled()
	auth.SetMCPProductionMode(false)
	auth.SetMCPApprovalDecide(true)
	t.Cleanup(func() {
		auth.SetMCPProductionMode(oldProduction)
		auth.SetMCPApprovalDecide(oldDecide)
	})
	mapped := make(map[string]bool)
	for _, route := range mcpCoverageRoutesFromGroups() {
		for _, name := range route.Tools {
			mapped[name] = true
		}
	}
	for _, op := range mcpCoverageOperations {
		if op.Status == "covered" {
			mapped[op.Tool] = true
		}
	}
	manifest := mcpCoverageToolsFromGroups()
	seen := make(map[string]mcpCoverageTool, len(manifest))
	manifestNames := make(map[string]struct{}, len(manifest))
	for _, entry := range manifest {
		if !mapped[entry.Name] {
			t.Errorf("工具没有任何业务操作或管理路由映射：%s", entry.Name)
		}
		if entry.Name == "" || entry.Domain == "" || entry.Mode == "" {
			t.Fatalf("工具覆盖项字段不完整：%+v", entry)
		}
		if _, exists := seen[entry.Name]; exists {
			t.Fatalf("工具覆盖项重复：%s", entry.Name)
		}
		seen[entry.Name] = entry
		manifestNames[entry.Name] = struct{}{}
		if _, ok := mcpToolSpecByName(entry.Name); !ok {
			t.Fatalf("覆盖清单包含未登记工具：%s", entry.Name)
		}
	}
	catalogNames := make(map[string]struct{}, len(mcpToolCatalog))
	for _, spec := range mcpToolCatalog {
		catalogNames[spec.Name] = struct{}{}
	}
	if len(seen) != len(catalogNames) {
		t.Fatalf("工具覆盖清单数 %d 与 mcpToolCatalog 数 %d 不一致，缺少=%v 多余=%v", len(seen), len(catalogNames), mcpCoverageSortedSetDifference(catalogNames, manifestNames), mcpCoverageSortedSetDifference(manifestNames, catalogNames))
	}
	for _, profile := range []string{model.MCPClientProfileObserver, model.MCPClientProfileAutomation} {
		mcpResetUnregisteredAttempts()
		registered := listRegisteredTools(t, newFullMCPToolRegistry(), auth.MCPPrincipal("coverage-client", "覆盖核对", profile))
		declared := MCPToolNames(profile)
		if !equalStringSets(registered, declared) {
			t.Fatalf("profile=%s 工具清单与真实注册不一致：清单=%v 注册=%v", profile, declared, registered)
		}
		if got := mcpUnregisteredSnapshot(); len(got) != 0 {
			t.Fatalf("profile=%s 存在未登记工具注册尝试：%v", profile, got)
		}
	}
	if got := len(mcpToolCatalog); got != 154 {
		t.Fatalf("登记工具数 %d 与逐项核实的工具数 154 不一致，请先核对业务映射", got)
	}
	t.Logf("FR-289 工具基线：%d 项；observer/automation 真实注册均与目录一致", len(mcpToolCatalog))
}

func mcpCoverageSortedSetDifference(a, b map[string]struct{}) []string {
	result := make([]string, 0)
	for name := range a {
		if _, ok := b[name]; !ok {
			result = append(result, name)
		}
	}
	sort.Strings(result)
	return result
}

// TestMCPManagementCoverageOperations 验证每个操作类型都能在真实注册表中定位，或有明确非空缺口理由。
func TestMCPManagementCoverageOperations(t *testing.T) {
	registry := mcpCoverageApprovalRegistry()
	seen := make(map[string]mcpCoverageOperation, len(mcpCoverageOperations))
	for _, entry := range mcpCoverageOperations {
		if entry.Kind == "" || entry.Domain == "" || entry.Status == "" || entry.Reason == "" {
			t.Fatalf("operation 覆盖项字段不完整：%+v", entry)
		}
		switch entry.Status {
		case "covered":
			if entry.Tool == "" {
				t.Fatalf("已覆盖的审批动作缺少对应工具：%s", entry.Kind)
			}
		case "restricted", "historical", "unregistered":
		default:
			t.Fatalf("审批动作未完成覆盖：%s（%s）", entry.Kind, entry.Status)
		}
		if _, exists := seen[entry.Kind]; exists {
			t.Fatalf("operation 覆盖项重复：%s", entry.Kind)
		}
		seen[entry.Kind] = entry
		descriptor, registered := registry.Descriptor(entry.Kind)
		if entry.Status == "unregistered" {
			if registered {
				t.Fatalf("标记为未登记的 operation 实际已登记：%s", entry.Kind)
			}
			continue
		}
		if !registered {
			t.Fatalf("operation %s 未在真实 ApprovalRegistry 登记；若确实不适用必须改为 unregistered 并写明理由", entry.Kind)
		}
		if descriptor.Key != entry.Kind || descriptor.Capability == "" || descriptor.RiskLevel == "" {
			t.Fatalf("operation descriptor 不完整：%+v", descriptor)
		}
		if entry.Tool != "" {
			spec, ok := mcpToolSpecByName(entry.Tool)
			if !ok {
				t.Fatalf("operation %s 指向未登记工具 %s", entry.Kind, entry.Tool)
			}
			if spec.OperationKind != entry.Kind {
				t.Fatalf("operation %s 与工具 %s 的 operation kind 不一致：%q", entry.Kind, entry.Tool, spec.OperationKind)
			}
		}
	}
	for _, spec := range mcpToolCatalog {
		if spec.OperationKind == "" {
			continue
		}
		entry, ok := seen[spec.OperationKind]
		if !ok {
			t.Fatalf("工具 %s 的 operation kind %s 未进入覆盖清单", spec.Name, spec.OperationKind)
		}
		if entry.Status != "covered" {
			t.Fatalf("工具 %s 的 operation %s 不能标为 %s", spec.Name, spec.OperationKind, entry.Status)
		}
	}
	// 反向核对：新增审批操作即使尚未接任何工具，也必须被清单识别。
	for _, kind := range registry.RegisteredOperationKinds() {
		if _, exists := seen[kind]; !exists {
			t.Errorf("审批注册表中存在未分类的操作：%s", kind)
		}
	}
	t.Logf("FR-289 operation 基线：%d 项，真实 registry 已核对；未覆盖项均有明确状态和理由", len(seen))
}

// TestMCPManagementCoverageReport 输出可复核的统计与差异清单，不写入版本库。
func TestMCPManagementCoverageReport(t *testing.T) {
	walked := mcpCoverageWalkRoutes(t)
	routes := mcpCoverageRoutesFromGroups()
	tools := mcpCoverageToolsFromGroups()
	operations := append([]mcpCoverageOperation(nil), mcpCoverageOperations...)
	statusCounts := map[string]int{}
	domainStats := map[string]map[string]int{}
	for _, entry := range routes {
		statusCounts[entry.Status]++
		if domainStats[entry.Domain] == nil {
			domainStats[entry.Domain] = map[string]int{}
		}
		domainStats[entry.Domain][mcpCoverageRouteMode(entry.Key)+"/"+entry.Status]++
	}
	toolStats := map[string]map[string]int{}
	for _, entry := range tools {
		if toolStats[entry.Domain] == nil {
			toolStats[entry.Domain] = map[string]int{}
		}
		toolStats[entry.Domain][entry.Mode]++
	}
	operationStats := map[string]map[string]int{}
	for _, entry := range operations {
		if operationStats[entry.Domain] == nil {
			operationStats[entry.Domain] = map[string]int{}
		}
		operationStats[entry.Domain][entry.Status]++
	}
	report := struct {
		Command        string                    `json:"command"`
		RouteCount     int                       `json:"routeCount"`
		CatalogCount   int                       `json:"catalogCount"`
		ToolCount      int                       `json:"toolCount"`
		OperationCount int                       `json:"operationCount"`
		RouteStatuses  map[string]int            `json:"routeStatuses"`
		DomainRoutes   map[string]map[string]int `json:"domainRoutes"`
		DomainTools    map[string]map[string]int `json:"domainTools"`
		DomainOps      map[string]map[string]int `json:"domainOperations"`
		Routes         []mcpCoverageRoute        `json:"routes"`
		Tools          []mcpCoverageTool         `json:"tools"`
		Operations     []mcpCoverageOperation    `json:"operations"`
	}{
		Command:        "MCP_COVERAGE_WRITE_REPORT=1 go test ./apps/server/internal/server -run 'TestMCPManagementCoverage|TestMCPCoverage' -count=1 -v",
		RouteCount:     len(walked),
		CatalogCount:   len(adminRouteCatalog),
		ToolCount:      len(tools),
		OperationCount: len(operations),
		RouteStatuses:  statusCounts,
		DomainRoutes:   domainStats,
		DomainTools:    toolStats,
		DomainOps:      operationStats,
		Routes:         routes,
		Tools:          tools,
		Operations:     operations,
	}
	root := t.TempDir()
	if os.Getenv("MCP_COVERAGE_WRITE_REPORT") == "1" {
		root = mcpCoverageOutputDir()
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("创建覆盖报告目录失败：%v", err)
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("序列化覆盖报告失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "coverage.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatalf("写入 JSON 覆盖报告失败：%v", err)
	}
	var markdown strings.Builder
	markdown.WriteString("# FR-289 MCP 管理操作覆盖基线\n\n")
	markdown.WriteString("- 可重生成命令：`" + report.Command + "`\n")
	fmt.Fprintf(&markdown, "- chi.Walk 管理路由：%d；授权目录：%d；工具：%d；operation：%d\n", report.RouteCount, report.CatalogCount, report.ToolCount, report.OperationCount)
	markdown.WriteString("- 路由状态：" + formatMCPCountMap(statusCounts) + "\n\n")
	markdown.WriteString("## 分域读写统计\n\n|领域|读路由|写路由|已覆盖|部分|缺口|受限/历史/内部|工具读|工具写|operation 缺口/受限|\n|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, domain := range sortedMCPMapKeys(domainStats) {
		routeStat := domainStats[domain]
		toolStat := toolStats[domain]
		opStat := operationStats[domain]
		fmt.Fprintf(&markdown, "|%s|%d|%d|%d|%d|%d|%d|%d|%d|%d|\n", domain, routeStat["读/covered"]+routeStat["读/partial"]+routeStat["读/gap"]+routeStat["读/restricted"]+routeStat["读/historical"]+routeStat["读/internal"], routeStat["写/covered"]+routeStat["写/partial"]+routeStat["写/gap"]+routeStat["写/restricted"]+routeStat["写/historical"]+routeStat["写/internal"], routeStat["读/covered"]+routeStat["写/covered"], routeStat["读/partial"]+routeStat["写/partial"], routeStat["读/gap"]+routeStat["写/gap"], routeStat["读/restricted"]+routeStat["写/restricted"]+routeStat["读/historical"]+routeStat["写/historical"]+routeStat["读/internal"]+routeStat["写/internal"], toolStat["读"], toolStat["写"], opStat["gap"]+opStat["restricted"]+opStat["unregistered"])
	}
	markdown.WriteString("\n## 受限、历史及未挂载项（逐项）\n\n")
	markdown.WriteString("|状态|领域|方法与路径|工具|原因|\n|---|---|---|---|---|\n")
	for _, entry := range routes {
		if entry.Status == "covered" {
			continue
		}
		fmt.Fprintf(&markdown, "|%s|%s|`%s`|%s|%s|\n", entry.Status, entry.Domain, entry.Key, strings.Join(entry.Tools, ", "), entry.Reason)
	}
	markdown.WriteString("\n## operation 清单\n\n|状态|领域|operation|工具|原因|\n|---|---|---|---|---|\n")
	for _, entry := range operations {
		fmt.Fprintf(&markdown, "|%s|%s|`%s`|%s|%s|\n", entry.Status, entry.Domain, entry.Kind, entry.Tool, entry.Reason)
	}
	markdown.WriteString("\n## 领域工具清单\n\n|领域|操作|工具名|最低角色|风险|关联审批动作|\n|---|---|---|---|---|---|\n")
	for _, tool := range tools {
		spec, ok := mcpToolSpecByName(tool.Name)
		if !ok {
			t.Fatalf("清单中含未注册的工具：%s", tool.Name)
		}
		profile := model.MCPClientProfileObserver
		if spec.AutomationOnly {
			profile = model.MCPClientProfileAutomation
		}
		fmt.Fprintf(&markdown, "|%s|%s|`%s`|%s|%s|%s|\n", tool.Domain, tool.Mode, tool.Name, profile, spec.RiskLevel, spec.OperationKind)
	}
	if err := os.WriteFile(filepath.Join(root, "coverage.md"), []byte(markdown.String()), 0o644); err != nil {
		t.Fatalf("写入 Markdown 覆盖报告失败：%v", err)
	}
	t.Logf("FR-289 覆盖报告已生成：%s", root)
}

func mcpCoverageOutputDir() string {
	if configured := strings.TrimSpace(os.Getenv("MCP_COVERAGE_OUTPUT_DIR")); configured != "" {
		return configured
	}
	working, err := os.Getwd()
	if err != nil {
		return filepath.Join(".tmp", "mcp-coverage")
	}
	for dir := working; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, ".tmp", "mcp-coverage")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return filepath.Join(working, ".tmp", "mcp-coverage")
		}
	}
}

func sortedMCPMapKeys(values map[string]map[string]int) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func formatMCPCountMap(values map[string]int) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, values[key]))
	}
	return strings.Join(parts, "，")
}

var mcpCoverageOperations = []mcpCoverageOperation{
	{Domain: "归档", Status: "covered", Kind: authz.OperationArchiveJobRetry, Tool: "beacon.archive.jobs.retry", Reason: "冻结失败作业，恢复前复核状态和并发约束。"},
	{Domain: "身份", Status: "covered", Kind: authz.OperationIdentityApprove, Tool: "beacon.identity.agent.approve", Reason: "身份确认申请已有显式 MCP 工具。"},
	{Domain: "身份", Status: "covered", Kind: authz.OperationIdentityUnbind, Tool: "beacon.identity.agent.unbind", Reason: "身份解绑申请已有显式 MCP 工具。"},
	{Domain: "身份", Status: "covered", Kind: authz.OperationIdentityResolveConflict, Tool: "beacon.identity.agent.resolve-conflict", Reason: "身份冲突处置申请已有显式 MCP 工具。"},
	{Domain: "身份", Status: "covered", Kind: authz.OperationIdentityEnable, Tool: "beacon.identity.agent.enable", Reason: "身份重新启用申请已有显式 MCP 工具。"},
	{Domain: "身份", Status: "covered", Kind: authz.OperationIdentityAllowReapply, Tool: "beacon.identity.agent.allow-reapply", Reason: "身份允许重新申请已有显式 MCP 工具。"},
	{Domain: "凭据治理", Status: "covered", Kind: authz.OperationCredentialCreate, Tool: "beacon.credentials.api-key.create", Reason: "API key 创建申请已有显式 MCP 工具。"},
	{Domain: "凭据治理", Status: "covered", Kind: authz.OperationCredentialRotate, Tool: "beacon.credentials.api-key.rotate", Reason: "API key 轮换申请已有显式 MCP 工具。"},
	{Domain: "凭据治理", Status: "restricted", Kind: authz.OperationMCPOAuthClientCreate, Tool: "", Reason: "MCP 客户端创建由人类管理面审批，MCP 不自举凭据。"},
	{Domain: "凭据治理", Status: "restricted", Kind: authz.OperationMCPOAuthClientRotate, Tool: "", Reason: "MCP 客户端轮换由人类管理面审批，MCP 不自举凭据。"},
	{Domain: "凭据治理", Status: "restricted", Kind: authz.OperationMCPOAuthClientEnable, Tool: "", Reason: "MCP 客户端启用由人类管理面审批，MCP 不自举凭据。"},
	{Domain: "凭据治理", Status: "covered", Kind: authz.OperationNamespaceEnroll, Tool: "beacon.metadata.namespaces.issue-initial-token", Reason: "空空间首签申请仅同机交接。"},
	{Domain: "空间与集群", Status: "covered", Kind: authz.OperationNamespaceTrustGrant, Tool: "beacon.trust.namespace.grant", Reason: "单向 namespace 信任授予已有显式 MCP 工具。"},
	{Domain: "拓扑", Status: "covered", Kind: authz.OperationTopologyProxyLink, Tool: "beacon.topology.proxy-links.set", Reason: "逐代理引用经拓扑审批。"},
	{Domain: "拓扑", Status: "covered", Kind: authz.OperationTopologyServerAssign, Tool: "beacon.topology.servers.assign", Reason: "服务器分配申请已有显式 MCP 工具。"},
	{Domain: "拓扑", Status: "covered", Kind: authz.OperationTopologyServerRezone, Tool: "beacon.topology.servers.rezone", Reason: "服务器换区申请已有显式 MCP 工具。"},
	{Domain: "拓扑", Status: "covered", Kind: authz.OperationTopologyDefaultEntryChange, Tool: "beacon.topology.server.set-default-entry", Reason: "默认入口变更申请已有显式 MCP 工具。"},
	{Domain: "拓扑", Status: "covered", Kind: authz.OperationTopologyLobbyMemberMove, Tool: "beacon.topology.server.transfer-placement", Reason: "大厅成员迁移申请已有显式 MCP 工具。"},
	{Domain: "拓扑", Status: "covered", Kind: authz.OperationTopologyDrainingDisable, Tool: "beacon.topology.server.disable-draining", Reason: "取消排空申请已有显式 MCP 工具。"},
	{Domain: "生命周期", Status: "covered", Kind: authz.OperationServerArchive, Tool: "beacon.lifecycle.server.archive", Reason: "服务器归档申请已有显式 MCP 工具。"},
	{Domain: "生命周期", Status: "covered", Kind: authz.OperationServerRestore, Tool: "beacon.lifecycle.server.restore", Reason: "服务器恢复申请已有显式 MCP 工具。"},
	{Domain: "生命周期", Status: "covered", Kind: authz.OperationServerPermanentDelete, Tool: "beacon.lifecycle.server.permanent-delete", Reason: "服务器永久删除申请已有显式 MCP 工具。"},
	{Domain: "生命周期", Status: "covered", Kind: authz.OperationNamespaceArchive, Tool: "beacon.lifecycle.namespace.archive", Reason: "namespace 归档申请已有显式 MCP 工具。"},
	{Domain: "生命周期", Status: "covered", Kind: authz.OperationNamespaceRestore, Tool: "beacon.lifecycle.namespace.restore", Reason: "namespace 恢复申请已有显式 MCP 工具。"},
	{Domain: "生命周期", Status: "covered", Kind: authz.OperationNamespacePermanentDelete, Tool: "beacon.lifecycle.namespace.permanent-delete", Reason: "namespace 永久删除申请已有显式 MCP 工具。"},
	{Domain: "系统", Status: "covered", Kind: authz.OperationSystemUpdateApply, Tool: "beacon.system.update.apply", Reason: "控制面升级申请已有显式 MCP 工具。"},
	{Domain: "系统", Status: "covered", Kind: authz.OperationSystemUpdateRollback, Tool: "beacon.system.update.rollback", Reason: "控制面回滚申请已有显式 MCP 工具。"},
	{Domain: "系统", Status: "covered", Kind: authz.OperationSettingsDangerous, Tool: "beacon.system.settings.update-dangerous", Reason: "高影响设置申请已有显式 MCP 工具。"},
	{Domain: "Agent设置", Status: "covered", Kind: authz.OperationAgentSettingsDangerous, Tool: "beacon.agent.settings.update-dangerous", Reason: "含高危键的整批提交进入统一申请与执行流程。"},
	{Domain: "Agent命令", Status: "historical", Kind: authz.OperationAgentCommandTailLogs, Tool: "", Reason: "仅保留旧票据执行；新请求按现有服务直读并强审计，MCP 只返回状态与统计。"},
	{Domain: "Agent命令", Status: "historical", Kind: authz.OperationAgentCommandFSBrowse, Tool: "", Reason: "仅保留旧票据回放；新的浏览请求走直读与专项审计。"},
	{Domain: "历史/敏感内容", Status: "covered", Kind: authz.OperationMessagePayloadRead, Tool: "beacon.messages.payload.request", Reason: "消息正文申请使用该 operation；MCP 响应不返回正文。"},
}
