package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/handler"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/secret"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
)

const developmentSettingTool = "beacon.system.settings.update-dangerous"

func newDevelopmentMCPFixture(t *testing.T) (*deliveryWriteMCPFixture, *authz.ApprovalRegistry) {
	t.Helper()
	f := newDeliveryWriteMCPFixture(t)
	if err := f.db.AutoMigrate(&model.Setting{}, &model.MCPOAuthClient{}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.MCPOAuthClient{ClientID: f.principal.ID, Profile: f.principal.Role, Status: model.MCPClientStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.Setting{Key: service.SettingHealthTTLSec, Value: "30", ValueType: model.SettingValueTypeInt, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	settings, err := service.NewSettingsService(f.db, repository.NewSettingRepository(f.db), f.audits)
	if err != nil {
		t.Fatal(err)
	}
	registry := authz.NewApprovalRegistry()
	registry.SetMCPDevelopmentPolicy(MCPDevelopmentOperationAllowed)
	service.RegisterSystemOperationApprovalAdapters(registry, &service.UpdateService{}, settings, f.db)
	service.RegisterDeliveryApprovalAdapter(registry, f.orders, f.registry.delivery)
	approval := service.NewApprovalService(f.db, repository.NewApprovalRequestRepository(f.db), f.audits, registry)
	settings.SetApprovalService(approval)
	f.orders.SetApprovalService(approval)
	f.registry.delivery.SetApprovalService(approval)
	f.registry.approvals, f.registry.settings = approval, settings
	return f, registry
}

func TestMCPDevelopmentSDKApproval(t *testing.T) {
	f, _ := newDevelopmentMCPFixture(t)
	settings := f.registry.settings
	server := f.server(t)
	args := map[string]any{"key": service.SettingHealthTTLSec, "value": "45", "reason": "调整超时", "idempotencyKey": "ttl-change"}
	observer := auth.MCPPrincipal("observer", "只读", model.MCPClientProfileObserver)
	if got, err := callMCPTool(t, f.registry.NewMCPServer(observer), developmentSettingTool, args); err == nil && !got.IsError {
		t.Fatalf("观察者不应执行：%v", got)
	}
	res := mustCallMCPTool(t, server, developmentSettingTool, args)
	out := mcpStructuredMap(t, res)
	id, _ := out["approvalRequestId"].(string)
	if res.IsError || id == "" || out["status"] != model.ApprovalStatusExecuting || out["executionPolicy"] != "mcp.development-mode" || settings.GetInt(service.SettingHealthTTLSec) != 30 {
		t.Fatalf("应仅受理并回可追踪票据：%s", mcpResultText(res))
	}
	var pending int64
	if err := f.db.Model(&model.ApprovalRequest{}).Where("status = ?", model.ApprovalStatusPending).Count(&pending).Error; err != nil || pending != 0 {
		t.Fatalf("不应产生可见待办：%d，%v", pending, err)
	}
	worker := service.NewApprovalWorker(f.registry.approvals)
	if n, err := worker.RunOnce(); n != 1 || err != nil || settings.GetInt(service.SettingHealthTTLSec) != 45 {
		t.Fatalf("执行设置变更失败：%d，%v", n, err)
	}
	get := mustCallMCPTool(t, server, "beacon.approvals.own.get", map[string]any{"requestId": id})
	detail := mcpStructuredMap(t, get)
	if get.IsError || detail["status"] != model.ApprovalStatusSucceeded || detail["resultRef"] != "setting-"+service.SettingHealthTTLSec || detail["approvedBy"] != "" || detail["executionPolicy"] != "mcp.development-mode" {
		t.Fatalf("原主体应能自查真实结果：%s", mcpResultText(get))
	}
	for _, key := range []string{"payload", "leaseOwner", "permit", "mcpInputSHA256", "secret"} {
		if _, ok := detail[key]; ok {
			t.Errorf("结果不得包含 %s", key)
		}
	}
	if got := mustCallMCPTool(t, f.registry.NewMCPServer(observer), "beacon.approvals.own.get", map[string]any{"requestId": id}); !got.IsError {
		t.Fatal("其他主体不可查这张票据")
	}
	replay := mcpStructuredMap(t, mustCallMCPTool(t, server, developmentSettingTool, args))
	if replay["status"] != model.ApprovalStatusSucceeded || replay["approvalRequestId"] != id {
		t.Fatalf("领域版本变化后相同调用应返回原票据：%v", replay)
	}
	args["value"] = "60"
	if got := mustCallMCPTool(t, server, developmentSettingTool, args); !got.IsError {
		t.Fatal("同键异参应拒绝")
	}
	if n, err := worker.RunOnce(); err != nil || n != 0 {
		t.Fatalf("重放不得再执行：%d，%v", n, err)
	}
	auth.SetMCPProductionMode(true)
	t.Cleanup(func() { auth.SetMCPProductionMode(false) })
	args["idempotencyKey"] = "ttl-production"
	if got := mustCallMCPTool(t, server, developmentSettingTool, args); !got.IsError || !strings.Contains(mcpResultText(got), mcpProductionModeRejectedReason) {
		t.Fatalf("生产模式须在执行面拒绝缓存工具：%s", mcpResultText(got))
	}
}

func TestMCPDevelopmentSDKFailureAndReplay(t *testing.T) {
	f, _ := newDevelopmentMCPFixture(t)
	server := f.server(t)
	args := map[string]any{"key": service.SettingHealthTTLSec, "value": "45", "reason": "调整超时", "idempotencyKey": "failed-change"}
	out := mcpStructuredMap(t, mustCallMCPTool(t, server, developmentSettingTool, args))
	if err := f.db.Model(&model.Setting{}).Where("setting_key = ?", service.SettingHealthTTLSec).Update("version", 2).Error; err != nil {
		t.Fatal(err)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil {
		t.Fatalf("应收敛一次冲突：%d，%v", n, err)
	}
	failed := mcpStructuredMap(t, mustCallMCPTool(t, server, developmentSettingTool, args))
	if failed["status"] != model.ApprovalStatusFailed || failed["failureSummary"] == "" || failed["approvalRequestId"] != out["approvalRequestId"] || f.registry.settings.GetInt(service.SettingHealthTTLSec) != 30 {
		t.Fatalf("版本漂移后重放应返回失败终态且不覆盖目标：%v", failed)
	}
	var count int64
	if err := f.db.Model(&model.ApprovalExecutionReceipt{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("失败执行不得生成成功回执：%d，%v", count, err)
	}
}

func TestMCPDevelopmentDeliveryAndDirectWrite(t *testing.T) {
	f, _ := newDevelopmentMCPFixture(t)
	wasEnabled := ConfigDeliveryFeatureEnabled()
	t.Cleanup(func() { SetConfigDeliveryFeature(wasEnabled) })
	SetConfigDeliveryFeature(true)
	server := f.server(t)
	orderID := f.seedOrder(t, f.nsID, "直执", model.ChangeOrderStatusRolling, "")
	paused := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.delivery.order.pause", map[string]any{"orderId": orderID}))
	if paused["status"] != model.ChangeOrderStatusPaused || paused["approvalRequestId"] != nil || len(f.auditClientIPs(t, model.ActionDeliveryOrderPause)) != 1 {
		t.Fatalf("直执工具只执行一次且不产生票据：%v", paused)
	}
	id := f.seedOrder(t, f.nsID, "交付提审", model.ChangeOrderStatusDraft, "")
	f.seedServer(t, f.nsID, "t-1")
	scope, version := model.ConfigScopeZone, uint(1)
	if err := f.db.Create(&model.ChangeOrderItem{OrderID: id, Kind: model.ChangeItemKindConfigChange, ConfigScopeKind: &scope, ConfigScopeID: &f.zoneID, ConfigToVersionID: &version}).Error; err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"orderId": id, "reason": "提交", "idempotencyKey": "dev-delivery"}
	if err := f.db.Exec(`CREATE TRIGGER reject_dev BEFORE INSERT ON audit_log WHEN NEW.action = 'approval.development.accept' BEGIN SELECT RAISE(ABORT, '策略审计失败'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if got := mustCallMCPTool(t, server, "beacon.delivery.order.submit", args); !got.IsError || f.orderRow(t, id).Status != model.ChangeOrderStatusDraft {
		t.Fatal("策略审计失败时外层单据冻结也应回滚")
	}
	select {
	case <-f.registry.approvals.WorkerWake():
		t.Fatal("回滚不应唤醒执行器")
	default:
	}
	if err := f.db.Exec("DROP TRIGGER reject_dev").Error; err != nil {
		t.Fatal(err)
	}
	submit := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.delivery.order.submit", args))
	if submit["status"] != model.ApprovalStatusExecuting || submit["operation"] != authz.OperationDeliveryApprove || submit["orderId"] == nil || submit["impactSummary"] == nil {
		t.Fatalf("交付票据应保留审批操作和影响摘要：%v", submit)
	}
	select {
	case <-f.registry.approvals.WorkerWake():
	default:
		t.Fatal("最终提交后应唤醒执行器")
	}
	replay := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.delivery.order.submit", args))
	if replay["approvalRequestId"] != submit["approvalRequestId"] || replay["status"] != model.ApprovalStatusExecuting {
		t.Fatalf("重放已冻结的交付单不应重复提交：%v", replay)
	}
	var n int64
	if err := f.db.Model(&model.ApprovalRequest{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("交付直执、失败、成功和重放总共只能落一条申请：%d，%v", n, err)
	}
}

func TestMCPDevelopmentRESTStillNeedsApproval(t *testing.T) {
	f, _ := newDevelopmentMCPFixture(t)
	router := chi.NewRouter()
	router.Put("/admin/v1/settings/{key}", handler.NewSettingsHandler(f.registry.settings).Update)
	for _, p := range []auth.Principal{auth.HumanPrincipal("alice"), auth.APIKeyPrincipal("api", "接口", "full", "")} {
		req := httptest.NewRequest(http.MethodPut, "/admin/v1/settings/"+service.SettingHealthTTLSec,
			strings.NewReader(`{"value":"45","reason":"调整超时","developmentMode":true,"executionPolicy":"mcp.development-mode"}`))
		req.Header.Set("Idempotency-Key", "ordinary-rest")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusAccepted || out["status"] != model.ApprovalStatusPending || out["executionPolicy"] != nil {
			t.Fatalf("普通 REST 必须保留待审批语义：%d，%s，%v", rec.Code, rec.Body.String(), err)
		}
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 0 || err != nil {
		t.Fatalf("REST 待办不得自动执行：%d，%v", n, err)
	}
}

func TestMCPDevelopmentCatalogAndFeatureGate(t *testing.T) {
	f, _ := newDevelopmentMCPFixture(t)
	full := newFullMCPToolRegistry()
	full.approvals = f.registry.approvals
	wasEnabled := ConfigDeliveryFeatureEnabled()
	t.Cleanup(func() { SetConfigDeliveryFeature(wasEnabled) })
	SetConfigDeliveryFeature(true)
	session := connectMCPTestSession(t, full.NewMCPServer(f.principal))
	seen := map[string]bool{}
	for tool, err := range session.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		spec, ok := mcpToolSpecByName(tool.Name)
		if !ok || strings.Contains(tool.Description, "免人工审批") != (spec.OperationKind != "") {
			t.Fatalf("工具说明与申请操作登记不一致：%s，%s", tool.Name, tool.Description)
		}
		if spec.OperationKind != "" && strings.Contains(tool.Description, "审批申请") {
			t.Fatalf("开发工具不应说明为提交审批申请：%s", tool.Description)
		}
		if spec.RequireApprovalDecide {
			t.Fatalf("不得额外注册决定工具：%s", tool.Name)
		}
		seen[tool.Name] = true
	}
	for _, spec := range mcpToolCatalog {
		if spec.OperationKind != "" && (!seen[spec.Name] || !MCPDevelopmentOperationAllowed(spec.OperationKind)) {
			t.Fatalf("遗漏的申请工具：%s / %s", spec.Name, spec.OperationKind)
		}
	}
	SetConfigDeliveryFeature(false)
	if MCPDevelopmentOperationAllowed(authz.OperationConfigBatchEnable) || MCPDevelopmentOperationAllowed(authz.OperationDeliveryRollback) || MCPDevelopmentOperationAllowed("") {
		t.Fatal("功能关闭和非申请工具都不能命中开发策略")
	}
}

func TestMCPDevelopmentSensitiveMessage(t *testing.T) {
	f, registry := newDevelopmentMCPFixture(t)
	if err := f.db.AutoMigrate(&model.SensitiveAccessGrant{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewMessageRepository(f.db)
	grantRepo := repository.NewSensitiveAccessGrantRepository(f.db)
	grants := service.NewSensitiveAccessGrantService(grantRepo)
	f.registry.approvals.SetSensitiveAccessGrantStore(grantRepo)
	service.RegisterMessagePayloadApprovalAdapter(registry, repo, grants)
	messages := service.NewMessagePayloadService(repo)
	messages.SetSensitiveAccessApproval(f.registry.approvals, grants)
	f.registry.SetSensitiveReadServices(nil, messages)
	const id = "0193465e-a2c0-7abc-8def-0123456789ab"
	const body = "仅供验证的敏感正文"
	ms, valid := store.TimeMsFromUUIDv7(id)
	if !valid {
		t.Fatal("消息标识格式不合法")
	}
	created := time.UnixMilli(ms).UTC()
	sum := sha256.Sum256([]byte(body))
	if _, err := repo.FlushDaily([]model.MessageRecord{{
		Trace: model.MsgTrace{MessageID: id, NamespaceID: f.nsID, SourceServerID: "src", MsgType: "test", Status: model.MsgStatusDelivered,
			PayloadStored: true, PayloadSize: len(body), CreatedAt: created, Hops: "[]"},
		Payload: &model.MsgPayload{MessageID: id, Payload: body, SHA256: hex.EncodeToString(sum[:]), Size: len(body), CreatedAt: created},
	}}); err != nil {
		t.Fatal(err)
	}
	server := f.server(t)
	args := map[string]any{"messageId": id, "reason": "排查", "idempotencyKey": "msg-read"}
	out := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.messages.payload.request", args))
	if out["status"] != model.ApprovalStatusExecuting || out["sensitiveAccessGrant"] != nil {
		t.Fatalf("受理阶段不能签发消费授权：%v", out)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil {
		t.Fatalf("激活一次性授权失败：%d，%v", n, err)
	}
	getArgs := map[string]any{"requestId": out["approvalRequestId"]}
	get := mustCallMCPTool(t, server, "beacon.approvals.own.get", getArgs)
	detail := mcpStructuredMap(t, get)
	grant, ok := detail["sensitiveAccessGrant"].(map[string]any)
	if !ok || len(grant) != 1 || grant["grantId"] == nil || detail["status"] != model.ApprovalStatusSucceeded || strings.Contains(mcpResultText(get), body) {
		t.Fatalf("详情只能展示有效授权引用：%v", detail)
	}
	consumeArgs := map[string]any{"messageId": id, "grantId": grant["grantId"]}
	consume := mustCallMCPTool(t, server, "beacon.messages.payload.consume", consumeArgs)
	if consume.IsError || strings.Contains(mcpResultText(consume), body) {
		t.Fatal("消费授权不能返回正文")
	}
	if got := mustCallMCPTool(t, server, "beacon.messages.payload.consume", consumeArgs); !got.IsError {
		t.Fatal("重复消费应被拒绝")
	}
	if got := mcpStructuredMap(t, mustCallMCPTool(t, server, "beacon.approvals.own.get", getArgs)); got["sensitiveAccessGrant"] != nil {
		t.Fatal("已消费的授权不能再投影")
	}
}

func TestMCPDevelopmentConfigTickets(t *testing.T) {
	f, registry := newDevelopmentMCPFixture(t)
	wasEnabled := ConfigDeliveryFeatureEnabled()
	t.Cleanup(func() { SetConfigDeliveryFeature(wasEnabled) })
	SetConfigDeliveryFeature(true)
	if err := f.db.AutoMigrate(&model.ConfigItem{}, &model.ConfigRevision{}, &model.ConfigGray{}, &model.ConfigPendingChange{}); err != nil {
		t.Fatal(err)
	}
	cipher, err := secret.NewCipher(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", secret.KeyBytes))))
	if err != nil {
		t.Fatal(err)
	}
	configs := service.NewConfigService(f.db, repository.NewConfigItemRepository(f.db, cipher), repository.NewConfigRevisionRepository(f.db, cipher), f.audits)
	configs.SetApprovalService(f.registry.approvals)
	configs.SetPendingChangeCipher(cipher)
	service.RegisterConfigApprovalAdapters(registry, configs)
	f.registry.SetConfigService(configs)
	item, err := configs.Create(service.CreateConfigParams{Namespace: "prod", DataID: "secret.yml", ScopeLevel: model.ScopeGlobal, Format: "yaml", Content: "initial: true", Operator: "alice", Sensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	server := f.server(t)
	const canary = "仅供验证的配置正文"
	args := map[string]any{"id": item.ID, "content": "value: " + canary, "cohort": []string{}, "version": 0, "comment": "", "reason": "验证", "idempotencyKey": "publish-dev"}
	result := mustCallMCPTool(t, server, "beacon.config.publish", args)
	out := mcpStructuredMap(t, result)
	var req model.ApprovalRequest
	if err := f.db.Where("request_id = ?", out["approvalRequestId"]).First(&req).Error; err != nil || req.MCPInputSHA256 == nil || len(*req.MCPInputSHA256) != 64 || req.Status != model.ApprovalStatusExecuting {
		t.Fatalf("配置申请受理失败：%s，%v", mcpResultText(result), err)
	}
	var pending model.ConfigPendingChange
	if err := f.db.Where("approval_request_id = ?", req.RequestID).First(&pending).Error; err != nil {
		t.Fatal(err)
	}
	var audits []model.AuditLog
	if err := f.db.Where("target_ref = ?", req.RequestID).Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]any{req, pending, audits, out})
	if err != nil || strings.Contains(string(raw), canary) || strings.Contains(*req.MCPInputSHA256, canary) {
		t.Fatal("工具投影、审批记录、领域准备与强审计不得含明文配置")
	}
	worker := service.NewApprovalWorker(f.registry.approvals)
	if n, err := worker.RunOnce(); n != 1 || err != nil {
		t.Fatalf("执行配置发布失败：%d，%v", n, err)
	}
	replay := mustCallMCPTool(t, server, "beacon.config.publish", args)
	if got := mcpStructuredMap(t, replay); got["approvalRequestId"] != req.RequestID || got["status"] != model.ApprovalStatusSucceeded || strings.Contains(mcpResultText(replay), canary) {
		t.Fatalf("配置发布重放未收敛：%v", got)
	}
	for _, action := range []string{"disable", "enable"} {
		batch := mustCallMCPTool(t, server, "beacon.config.batch."+action, map[string]any{"ids": []uint{item.ID}, "reason": "切换", "idempotencyKey": "batch-switch"})
		if got := mcpStructuredMap(t, batch); got["status"] != model.ApprovalStatusExecuting || got["executionPolicy"] == nil {
			t.Fatalf("批量切换未按真实动作隔离：%s，%s", action, mcpResultText(batch))
		}
		if n, err := worker.RunOnce(); n != 1 || err != nil {
			t.Fatalf("批量切换失败：%d，%v", n, err)
		}
		updated, err := configs.Get(item.ID)
		if err != nil || updated.Enabled != (action == "enable") {
			t.Fatalf("批量切换状态不符：%s，%v", action, err)
		}
	}
}

func TestMCPDevelopmentHTTPTrace(t *testing.T) {
	f, _ := newDevelopmentMCPFixture(t)
	sink := &mcpInvocationSink{}
	f.registry.SetInvocationRecorder(sink)
	policy, err := NewMCPProxyPolicy(true, "https://beacon.example", nil, MCPProxyOptions{AllowInsecureInternal: true, AllowedHosts: []string{"beacon.example"}})
	if err != nil {
		t.Fatal(err)
	}
	h := traceMiddleware(NewPublicMCPHandlerWithTools(mcpVerifierStub{principal: f.principal}, policy, f.registry, true))
	call := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"` + developmentSettingTool + `","arguments":{"key":"` + service.SettingHealthTTLSec + `","value":"45","reason":"调整超时","idempotencyKey":"http-ttl"}}}`
	req := mcpPost(call)
	req.Host = "beacon.example"
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("MCP 请求失败：%d，%s", rec.Code, rec.Body.String())
	}
	row := sink.only(t)
	var audit model.AuditLog
	if err := f.db.Where("action = ?", "approval.development.accept").First(&audit).Error; err != nil {
		t.Fatalf("未找到开发受理审计：%v，响应 %s", err, rec.Body.String())
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(audit.Detail), &detail); err != nil || row.TraceID == "" || detail["traceId"] != row.TraceID || row.ClientID != f.principal.ID || !strings.Contains(rec.Body.String(), audit.TargetRef) {
		t.Fatalf("调用流水、强审计与回包应关联：%+v，%s，%s", row, audit.Detail, rec.Body.String())
	}
}
