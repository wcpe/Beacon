package server

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/alert"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

const observeSecret = "SECRET-OBSERVE-CANARY"

func observeOK(t *testing.T, srv *mcp.Server, tool string, args map[string]any) map[string]any {
	t.Helper()
	result := mustCallMCPTool(t, srv, "beacon."+tool, args)
	raw, err := json.Marshal(result)
	if err != nil || result.IsError || strings.Contains(string(raw), observeSecret) {
		t.Fatalf("%s 调用失败或带出私有正文：%s，%v", tool, raw, err)
	}
	return mcpStructuredMap(t, result)
}

func observeRejected(t *testing.T, srv *mcp.Server, tool string, args map[string]any) {
	t.Helper()
	if result := mustCallMCPTool(t, srv, "beacon."+tool, args); !result.IsError {
		t.Fatalf("%s 应拒绝当前参数：%v", tool, args)
	}
}

func TestMCPObserveOwnInvocations(t *testing.T) {
	f := newAlertMCPFixture(t)
	repo := repository.NewMCPInvocationRepository(f.db)
	f.registry.management.Invocations = service.NewMCPInvocationService(nil, repo)
	rows := make([]model.MCPInvocation, 0, 3)
	for i, id := range []string{"self", "other", "self"} {
		at := time.Now().UTC().AddDate(0, 0, -i)
		rows = append(rows, model.MCPInvocation{
			InvocationID: store.NewUUIDv7(at.UnixMilli()), CreatedAt: at, ClientID: id,
			ToolName: "beacon.audit.events.list", RiskLevel: "low", Result: "rejected",
			ErrorSummary: observeSecret, ClientIP: observeSecret, TargetDigest: observeSecret, ArgKeys: observeSecret,
		})
	}
	if err := f.db.AutoMigrate(&model.ApprovalRequest{}); err != nil {
		t.Fatal(err)
	}
	rows[0].ApprovalRequestID, rows[0].ExecutionPolicy = "apr_00112233445566778899aabb", model.ApprovalPolicyMCPDevelopment
	if err := f.db.Create(&model.ApprovalRequest{
		RequestID: rows[0].ApprovalRequestID, RequesterID: "self", RequesterType: auth.PrincipalKindMCP,
		Status: model.ApprovalStatusSucceeded, ResultRef: "agent-sensitive-operation:command:32:grant:" + observeSecret, Payload: observeSecret,
	}).Error; err != nil {
		t.Fatal(err)
	}
	f.registry.management.Invocations.SetApprovalReader(repository.NewApprovalRequestRepository(f.db))
	if _, err := repo.FlushDaily(rows); err != nil {
		t.Fatal(err)
	}
	srv := f.registry.NewMCPServer(auth.MCPPrincipal("self", "只读", model.MCPClientProfileObserver))
	for cursor, want := range []string{rows[0].InvocationID, rows[2].InvocationID} {
		out := observeOK(t, srv, "invocations.own.list", map[string]any{"cursor": cursor, "limit": 1, "dangerOnly": true})
		items := mcpItems(t, out)
		if len(items) != 1 || items[0]["invocationId"] != want || (cursor == 1) != (out["nextCursor"] == "") {
			t.Fatalf("必须在跨日分页前限制为当前主体：%v", out)
		}
	}
	detail := observeOK(t, srv, "invocations.own.get", map[string]any{"invocationId": rows[0].InvocationID})
	if detail["invocationId"] != rows[0].InvocationID || detail["clientIp"] != nil || detail["targetDigest"] != nil ||
		detail["executionStatus"] != "succeeded" || detail["resultRef"] != "agent-sensitive-operation:command:32" {
		t.Fatalf("自查详情只应包含本人的有界摘要：%v", detail)
	}
	observeRejected(t, srv, "invocations.own.get", map[string]any{"invocationId": rows[1].InvocationID})
	observeRejected(t, srv, "invocations.own.get", map[string]any{"invocationId": "unknown"})
	observeRejected(t, srv, "invocations.own.list", map[string]any{"clientId": "other"})
	observeRejected(t, srv, "invocations.own.list", map[string]any{"result": "unknown"})
}

func TestMCPObserveAlertsAndWeights(t *testing.T) {
	f := newAlertMCPFixture(t)
	if err := f.db.AutoMigrate(&model.HealthWeightsRev{}, &model.Setting{}); err != nil {
		t.Fatal(err)
	}
	weights, err := service.NewHealthWeightsService(f.db, repository.NewHealthWeightsRepository(f.db), repository.NewSettingRepository(f.db), f.audits)
	if err != nil {
		t.Fatal(err)
	}
	f.registry.management.Weights = weights
	inbox := alert.NewInboxAlerter(4)
	for _, ns := range []string{f.prodCode, f.devCode} {
		if err := inbox.Notify(context.Background(), alert.Alert{Namespace: ns, ServerID: "same", Status: "lost", Address: observeSecret, Message: observeSecret}); err != nil {
			t.Fatal(err)
		}
	}
	f.registry.management.Inbox = service.NewMCPObserveInbox(inbox)
	prod := f.seed(t, f.prodCode, "same", "warning", "open", time.Now().UTC())
	dev := f.seed(t, f.devCode, "same", "warning", "open", time.Now().UTC())
	srv := f.server(t)
	env := strconv.Itoa(int(f.envID))
	inboxPage := observeOK(t, srv, "alerts.inbox.list", map[string]any{"envId": env, "pageSize": 1})
	if inboxPage["total"] != float64(1) || mcpItems(t, inboxPage)[0]["namespace"] != f.prodCode {
		t.Fatalf("站内信应先按环境过滤：%v", inboxPage)
	}
	observeRejected(t, srv, "alerts.inbox.list", map[string]any{"envId": "999"})
	contextView := observeOK(t, srv, "alerts.events.context", map[string]any{"id": prod.ID, "envId": env})
	if timeline, ok := contextView["timeline"].([]any); !ok || len(timeline) != 1 || strings.Contains(mcpObserveJSON(t, contextView), "10.0.0.1") {
		t.Fatalf("告警时间线应限定到所属空间且不含地址：%v", contextView)
	}
	observeRejected(t, srv, "alerts.events.context", map[string]any{"id": dev.ID, "envId": env})
	observeRejected(t, srv, "alerts.events.set-level", map[string]any{"id": dev.ID, "envId": env, "level": "critical"})
	observeRejected(t, srv, "alerts.events.set-level", map[string]any{"id": prod.ID, "level": "invalid"})
	observeOK(t, srv, "alerts.events.set-level", map[string]any{"id": prod.ID, "envId": env, "level": "critical"})
	if f.get(t, prod.ID).SeverityOverride != "critical" || f.get(t, dev.ID).SeverityOverride != "" || f.auditTotal(t, model.ActionAlertEventLevelOverridden) != 1 {
		t.Fatal("改级必须只影响目标且写一次审计")
	}
	cfg := service.DefaultHealthWeightsConfig()
	args := map[string]any{"config": cfg}
	observeOK(t, srv, "metrics.health-weights.update", args)
	view := observeOK(t, srv, "metrics.health-weights.get", map[string]any{"pageSize": 1})
	if weights.Current().Rev != 2 || view["total"] != float64(2) || f.auditTotal(t, model.ActionHealthWeightsUpdate) != 1 {
		t.Fatalf("更新权重应产生新版本与审计：%v", view)
	}
	observeRejected(t, srv, "metrics.health-weights.get", map[string]any{"page": -1})
	observeRejected(t, srv, "metrics.health-weights.update", map[string]any{"config": service.HealthWeightsConfig{}})
	observer := f.registry.NewMCPServer(auth.MCPPrincipal("observer", "只读", model.MCPClientProfileObserver))
	for tool, args := range map[string]map[string]any{
		"beacon.metrics.health-weights.update": args,
		"beacon.alerts.events.set-level":       {"id": dev.ID, "level": "info"},
	} {
		if _, err := callMCPTool(t, observer, tool, args); err == nil {
			t.Fatalf("只读主体不可发现 %s", tool)
		}
	}
	if err := f.db.Migrator().DropTable(&model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	observeRejected(t, srv, "metrics.health-weights.update", args)
	observeRejected(t, srv, "alerts.events.set-level", map[string]any{"id": prod.ID, "level": "info"})
	if weights.Current().Rev != 2 || f.get(t, prod.ID).SeverityOverride != "critical" {
		t.Fatal("审计失败应回滚所有修改")
	}
}

func mcpObserveJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestMCPObserveHealthAndMetrics(t *testing.T) {
	f := newAlertMCPFixture(t)
	if err := f.db.AutoMigrate(&model.MetricSample{}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Minute)
	table, err := store.EnsureDailyTable(f.db, &model.HealthSnapshot{}, at)
	if err != nil {
		t.Fatal(err)
	}
	reg := runtime.NewRegistry()
	views := healthview.NewStore()
	views.ReplaceAll([]healthview.View{
		{NamespaceID: 1, Namespace: f.prodCode, ServerID: "same", Score: 81},
		{NamespaceID: 2, Namespace: f.devCode, ServerID: "same", Score: 42},
	})
	for i, ns := range []string{f.prodCode, f.devCode} {
		if _, err := reg.Register(&runtime.Instance{Namespace: ns, ServerID: "same", Role: "bukkit", PlayerCount: i + 1, Address: observeSecret}, time.Minute, at); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Create(&model.MetricSample{SampledAt: at, Namespace: ns, ServerID: "same", PlayerCount: i + 1, Role: "bukkit"}).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Table(table).Create(&model.HealthSnapshot{NamespaceID: uint(i + 1), ServerID: "same", TsMs: at.UnixMilli(), Score: 70 + i}).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.registry.management.Metrics = service.NewMetricService(reg, repository.NewMetricSampleRepository(f.db))
	f.registry.reads.health = service.NewHealthQueryService(views, nil, repository.NewHealthSnapshotRepository(f.db), nil)
	srv := f.server(t)
	for _, tool := range []string{"metrics.health.get", "metrics.health.snapshots"} {
		observeRejected(t, srv, tool, map[string]any{"serverId": "2:same", "namespaceId": "1"})
		observeRejected(t, srv, tool, map[string]any{"serverId": "same"})
	}
	if d := observeOK(t, srv, "metrics.health.get", map[string]any{"serverId": "same", "namespaceId": "2"}); d["score"] != float64(42) {
		t.Fatalf("同名服必须按空间区分：%v", d)
	}
	if page := observeOK(t, srv, "metrics.health.snapshots", map[string]any{"serverId": "2:same"}); page["total"] != float64(1) || mcpItems(t, page)[0]["score"] != float64(71) {
		t.Fatalf("快照不得混入同名服：%v", page)
	}
	for _, tool := range []string{"metrics.legacy.summary", "metrics.legacy.trend"} {
		observeRejected(t, srv, tool, map[string]any{"namespace": f.devCode, "envId": "1"})
	}
	summary := observeOK(t, srv, "metrics.legacy.summary", map[string]any{"envId": "1"})
	if summary["onlineServers"] != float64(1) {
		t.Fatalf("旧指标汇总应按环境收窄：%v", summary)
	}
	trend := observeOK(t, srv, "metrics.legacy.trend", map[string]any{"namespaceId": "2", "serverId": "same", "window": "1h"})
	if points := trend["points"].([]any); len(points) != 1 || points[0].(map[string]any)["totalPlayers"] != float64(2) {
		t.Fatalf("旧指标趋势未按空间收窄：%v", trend)
	}
	observeRejected(t, srv, "metrics.legacy.trend", map[string]any{"window": "unsupported"})
	empty := &model.Env{Code: "empty", Name: "空映射"}
	if err := f.db.Create(empty).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.EnvNamespace{EnvID: f.envID, NamespaceID: 2}).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ env, count int }{{int(f.envID), 2}, {int(empty.ID), 0}} {
		args := map[string]any{"envId": strconv.Itoa(tc.env)}
		if out := observeOK(t, srv, "metrics.legacy.summary", args); out["onlineServers"] != float64(tc.count) {
			t.Fatalf("按环境聚合应为 %d 台：%v", tc.count, out)
		}
		args["window"] = "1h"
		points := observeOK(t, srv, "metrics.legacy.trend", args)["points"].([]any)
		if (tc.count == 0 && len(points) != 0) || (tc.count == 2 && (len(points) != 1 || points[0].(map[string]any)["totalPlayers"] != float64(3))) {
			t.Fatalf("环境范围内原始样本应在汇总前过滤：%v", points)
		}
	}
}

func TestMCPObserveHistory(t *testing.T) {
	f := newAlertMCPFixture(t)
	at := time.Now().UTC().AddDate(0, 0, -1).Truncate(time.Millisecond)
	id := store.NewUUIDv7(at.UnixMilli())
	for _, row := range []any{
		&model.ConnDetail{ConnID: id, NamespaceID: 1, OpenedAt: at, Status: "open", ProxyServerID: "same", PlayerName: observeSecret, PlayerUUID: observeSecret, ClientIP: observeSecret, CloseReason: observeSecret},
		&model.MsgTrace{MessageID: id, NamespaceID: 1, CreatedAt: at, SourceServerID: "same", Status: "delivered", TargetPlayer: observeSecret, Hops: `[{"node":"` + observeSecret + `","event":"delivered"}]`, TargetKind: "player", MsgType: "demo"},
		&model.SchedDecisionV2{TraceID: id, NamespaceID: 1, TsMs: at.UnixMilli(), RequesterServerID: "same", ZoneName: "zone-a", FailReason: "no_candidate", Excluded: `[{"serverId":"same","reason":"lost","extra":"` + observeSecret + `"}]`},
	} {
		table, err := store.EnsureDailyTable(f.db, row, at)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.Table(table).Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.registry.reads.messages = service.NewMessageQueryService(repository.NewMessageRepository(f.db))
	f.registry.reads.connections = service.NewConnQueryService(repository.NewConnDetailRepository(f.db))
	f.registry.reads.scheduling = service.NewSchedDecisionQueryService(repository.NewSchedDecisionV2Repository(f.db))
	srv := f.server(t)
	for tool, key := range map[string]string{"connections.get": "connId", "messages.get": "messageId", "scheduling-decisions.get": "traceId"} {
		out := observeOK(t, srv, "history."+tool, map[string]any{key: id, "namespaceId": "1"})
		if out[key] != id {
			t.Errorf("%s 缺少可追踪标识：%v", tool, out)
		}
		observeRejected(t, srv, "history."+tool, map[string]any{key: id, "namespaceId": "2"})
	}
	for _, tool := range []string{"connections.list", "messages.list", "scheduling-decisions.list"} {
		args := map[string]any{"namespaceId": "1", "serverId": "same", "fromMs": at.UnixMilli() - 1, "toMs": at.UnixMilli() + 1}
		switch tool {
		case "messages.list":
			args["targetKind"], args["msgType"] = "player", "demo"
		case "scheduling-decisions.list":
			args["zone"], args["reason"] = "zone-a", "no_candidate"
		}
		if out := observeOK(t, srv, "history."+tool, args); len(mcpItems(t, out)) != 1 {
			t.Fatalf("%s 未找到跨日记录：%v", tool, out)
		}
		args["namespaceId"] = "2"
		if out := observeOK(t, srv, "history."+tool, args); len(mcpItems(t, out)) != 0 {
			t.Fatalf("%s 返回了范围外记录：%v", tool, out)
		}
		args["fromMs"] = at.UnixMilli() + 2
		observeRejected(t, srv, "history."+tool, args)
	}
	for _, group := range []string{"type", "edge"} {
		stats := observeOK(t, srv, "history.messages.stats", map[string]any{"namespaceId": "1", "groupBy": group, "fromMs": at.UnixMilli() - 1, "toMs": at.UnixMilli() + 1})
		if stats["total"] != float64(1) {
			t.Errorf("消息聚合结果不正确：%v", stats)
		}
	}
	observeRejected(t, srv, "history.messages.stats", map[string]any{"groupBy": "other"})
	out := observeOK(t, srv, "history.scheduling-decisions.summary", map[string]any{"namespaceId": "1", "window": "48h"})
	if out["total"] != float64(1) {
		t.Errorf("调度决策聚合结果不正确：%v", out)
	}
	observeRejected(t, srv, "history.scheduling-decisions.summary", map[string]any{"window": "-1h"})
}

func TestMCPObserveAnalytics(t *testing.T) {
	f := newAlertMCPFixture(t)
	if err := f.db.AutoMigrate(&model.AgentCommand{}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Minute)
	for _, ns := range []string{f.prodCode, f.devCode} {
		if err := f.db.Create(&model.AgentCommand{CreatedAt: at, NamespaceCode: ns, ServerID: "same", Type: model.CommandTypeTailLogs, Status: "done", Payload: observeSecret, ResultDetail: observeSecret, LogContent: observeSecret}).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Create(&model.AuditLog{CreatedAt: at, NamespaceCode: ns, Action: "test", Result: "ok", Detail: observeSecret, ClientIP: observeSecret}).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.registry.reads.commands = service.NewCommandObserveService(repository.NewAgentCommandRepository(f.db))
	f.registry.reads.audits = service.NewAuditService(f.audits)
	srv := f.server(t)
	empty := &model.Env{Code: "empty", Name: "空映射"}
	if err := f.db.Create(empty).Error; err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"history.commands.list", "history.commands.analytics", "audit.events.list", "audit.events.analytics"} {
		if out := observeOK(t, srv, tool, map[string]any{"envId": strconv.Itoa(int(empty.ID))}); out["total"] != float64(0) {
			t.Fatalf("%s 空映射不得扩大为全量：%v", tool, out)
		}
		if out := observeOK(t, srv, tool, map[string]any{"envId": "1"}); out["total"] != float64(1) {
			t.Fatalf("%s 聚合应先按空间过滤：%v", tool, out)
		}
		observeRejected(t, srv, tool, map[string]any{"from": "not-a-time"})
	}
	if out := observeOK(t, srv, "history.commands.list", map[string]any{"namespace": "dev", "envId": "1", "serverId": "same"}); out["total"] != float64(0) {
		t.Fatalf("命令服务不得扩大环境和显式空间的空交集：%v", out)
	}
	observeRejected(t, srv, "history.commands.analytics", map[string]any{"envId": "1", "namespace": "dev"})
}

// 热库里确有记录时，缺少设置、归档连接或合法时间窗也不能静默退回热查询。
func TestMCPObserveColdAuditPage(t *testing.T) {
	const tool = "audit.events.list"
	f := newAlertMCPFixture(t)
	t.Cleanup(func() { store.Close(f.db) })
	f.registry.reads.audits = service.NewAuditService(f.audits)
	srv := f.server(t)
	at := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	from, to := at.Add(-time.Hour).Format(time.RFC3339), at.Add(time.Hour).Format(time.RFC3339)
	args := map[string]any{"includeArchived": true, "envId": strconv.Itoa(int(f.envID)), "pageSize": 1, "from": from, "to": to}
	hot := model.AuditLog{ID: 2, NamespaceCode: f.prodCode, Action: "hot", CreatedAt: at, Detail: observeSecret, ClientIP: observeSecret}
	if err := f.audits.Create(&hot); err != nil {
		t.Fatal(err)
	}
	observeRejected(t, srv, tool, args)
	if err := f.db.AutoMigrate(&model.Setting{}); err != nil {
		t.Fatal(err)
	}
	settings, err := service.NewSettingsService(f.db, repository.NewSettingRepository(f.db), f.audits)
	if err != nil {
		t.Fatal(err)
	}
	f.registry.settings = settings
	observeRejected(t, srv, tool, args)

	// 子测试名使现有内存库夹具使用独立的归档连接，冷、热两侧各有一条域外干扰记录。
	t.Run("冷热合并", func(t *testing.T) {
		cold := alertMCPTestDB(t)
		t.Cleanup(func() { store.Close(cold) })
		f.audits.SetArchiveDB(cold)
		if err := f.audits.Create(&model.AuditLog{ID: 3, NamespaceCode: f.devCode, Action: observeSecret, CreatedAt: at.Add(time.Second)}); err != nil {
			t.Fatal(err)
		}
		if err := cold.Create(&[]model.AuditLog{
			{ID: 1, NamespaceCode: f.prodCode, Action: "cold", CreatedAt: at.Add(-time.Second), Detail: observeSecret},
			hot,
			{ID: 4, NamespaceCode: f.devCode, Action: observeSecret, CreatedAt: at.Add(2 * time.Second)},
		}).Error; err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []map[string]any{
			{"includeArchived": true}, {"includeArchived": true, "from": from}, {"includeArchived": true, "to": to},
			{"includeArchived": true, "from": to, "to": from},
			{"includeArchived": true, "from": at.AddDate(0, 0, -32).Format(time.RFC3339), "to": to},
		} {
			observeRejected(t, srv, tool, invalid)
		}
		for i, want := range []string{"hot", "cold"} {
			out := observeOK(t, srv, tool, args)
			items := mcpItems(t, out)
			if len(items) != 1 || items[0]["action"] != want || items[0]["namespace"] != f.prodCode {
				t.Fatalf("第 %d 页未按范围、去重、排序后分页：%v", i+1, out)
			}
			cursor, ok := out["nextCursor"].(string)
			if _, hasTotal := out["total"]; hasTotal || out["includeArchived"] != true || !ok || (cursor == "") != (i == 1) {
				t.Fatalf("冷查询应只用游标续页，不能返回伪总数：%v", out)
			}
			args["coldCursor"] = cursor
		}
	})
}

// 两个直写操作只能由自动化客户端发现；没有依赖时不注册空处理器。
func TestMCPObserveRoles(t *testing.T) {
	for _, profile := range []string{model.MCPClientProfileObserver, model.MCPClientProfileAutomation} {
		p := auth.MCPPrincipal("observe-test", "观测测试", profile)
		names := MCPToolNames(profile)
		for _, name := range []string{"beacon.alerts.events.set-level", "beacon.metrics.health-weights.update", "beacon.invocations.own.list"} {
			want := name == "beacon.invocations.own.list" || profile == model.MCPClientProfileAutomation
			if slices.Contains(names, name) != want {
				t.Errorf("角色 %s 的工具 %s 可见性错误", profile, name)
			}
		}
		reg := &MCPToolRegistry{}
		srv := newEmptyMCPServer()
		reg.registerObserveManagement(srv, p)
		if _, err := callMCPTool(t, srv, "beacon.invocations.own.list", map[string]any{}); err == nil {
			t.Fatal("未装配时不得提供自查工具")
		}
	}
}
