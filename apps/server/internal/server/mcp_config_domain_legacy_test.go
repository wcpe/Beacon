package server

import (
	"encoding/base64"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/secret"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func newConfigLegacyFixture(t *testing.T) *deliveryWriteMCPFixture {
	t.Helper()
	f, registry := newConfigCenterFixture(t, true)
	db := f.db
	if err := db.AutoMigrate(&model.ConfigItem{}, &model.ConfigGray{}, &model.ConfigRevision{}, &model.ConfigPendingChange{}, &model.FileObject{}, &model.FileRevision{}, &model.FilePendingChange{}, &model.FileOverrideSet{}, &model.FileOverrideSetRevision{}, &model.ReversibleOperation{}, &model.ServerTag{}); err != nil {
		t.Fatal(err)
	}
	cipher, err := secret.NewCipher(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", secret.KeyBytes))))
	if err != nil {
		t.Fatal(err)
	}
	items := repository.NewConfigItemRepository(db, cipher)
	revs := repository.NewConfigRevisionRepository(db, cipher)
	grays := repository.NewConfigGrayRepository(db, cipher)
	configs := service.NewConfigService(db, items, revs, f.audits)
	gray := service.NewConfigGrayService(db, configs, items, grays, f.audits)
	configs.SetGrayService(gray)
	configs.SetPendingChangeCipher(cipher)
	configs.SetApprovalService(f.registry.approvals)
	objects := repository.NewFileObjectRepository(db)
	files := service.NewFileService(db, objects, repository.NewFileRevisionRepository(db), f.audits)
	files.SetPendingChangeCipher(cipher)
	files.SetApprovalService(f.registry.approvals)
	sets := service.NewOverrideSetService(db, repository.NewFileOverrideSetRepository(db), repository.NewFileOverrideSetRevisionRepository(db), objects, f.audits)
	sets.SetApprovalService(f.registry.approvals)
	sets.SetPendingChangeCipher(cipher)
	undo := service.NewReversibleOperationService(db, repository.NewReversibleOperationRepository(db), configs, files, f.audits, nil)
	configs.SetReversibleRecorder(undo)
	files.SetReversibleRecorder(undo)
	service.RegisterConfigApprovalAdapters(registry, configs)
	service.RegisterFileOverrideApprovalAdapters(registry, files, sets)
	f.registry.SetConfigService(configs)
	f.registry.SetFileOverrideServices(files, sets)
	placement := repository.NewServerPlacementRepository(db)
	online := runtime.NewRegistry()
	for _, ns := range []string{"prod", "dev"} {
		if _, err := online.Register(&runtime.Instance{Namespace: ns, ServerID: "lobby", GroupHint: "g1", Role: "bukkit", Address: "lobby:1"}, time.Minute, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	for _, nsID := range []uint{f.nsID, f.devNSID} {
		if err := db.Create(&model.Server{NamespaceID: nsID, ServerID: "lobby", Kind: model.ServerKindBackend, Lifecycle: model.ServerLifecycleActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.registry.management.Gray = gray
	f.registry.management.Reversible = undo
	f.registry.management.Effective = service.NewEffectiveService(items, placement, grays, revs, nil)
	f.registry.management.FileEffective = service.NewFileEffectiveService(objects, placement, nil)
	f.registry.management.Impact = service.NewImpactService(online, placement, db)
	return f
}

func configRunLegacyApproval(t *testing.T, f *deliveryWriteMCPFixture, srv *mcp.Server, tool string, args map[string]any) {
	t.Helper()
	res := mustCallMCPTool(t, srv, tool, args)
	if res.IsError || strings.Contains(mcpResultText(res), configCanary) {
		t.Fatalf("申请失败或泄露：%s %s", tool, mcpResultText(res))
	}
	out := mcpStructuredMap(t, res)
	ticket, _ := out["approvalRequestId"].(string)
	if ticket == "" || out["status"] != model.ApprovalStatusExecuting {
		t.Fatalf("应仅受理审批：%v", out)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); err != nil || n != 1 {
		t.Fatalf("认领失败：%s %d %v", tool, n, err)
	}
	stored, err := f.registry.approvals.Detail(ticket, f.principal)
	if err != nil || stored.Status != model.ApprovalStatusSucceeded {
		t.Fatalf("审批执行结果异常：%s %+v %v", tool, stored.Status, err)
	}
}

func TestMCPConfigDomainLegacyConfig(t *testing.T) {
	f := newConfigLegacyFixture(t)
	srv := f.server(t)
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		return configSDK(t, f, srv, "beacon.config."+tool, args)
	}
	item := call("create", map[string]any{"scopeLevel": "global", "dataId": "game.yml", "format": "yaml", "content": "key: " + configCanary, "comment": configCanary})
	id := item["id"]
	if item["version"] != float64(1) || id == nil {
		t.Fatalf("首次发布：%v", item)
	}
	byID := map[string]any{"id": id}
	if call("get", byID)["dataId"] != "game.yml" || call("list", map[string]any{"dataId": "game.yml"})["total"] != float64(1) {
		t.Fatal("读取配置元数据失败")
	}
	configRejected(t, srv, "beacon.config.get", map[string]any{"id": id, "namespaceId": fmt.Sprint(f.devNSID)})
	if call("effective", map[string]any{"group": "g1"})["total"] != float64(1) {
		t.Fatal("有效配置摘要缺失")
	}
	impact := call("impact", map[string]any{"scopeLevel": "global"})
	if impact["total"] != float64(1) || mcpItems(t, impact)[0]["serverId"] != "lobby" {
		t.Fatalf("影响面不应包含其它空间同名服：%v", impact)
	}
	publish := map[string]any{"id": id, "version": 1, "content": "key: 2", "cohort": []string{"lobby"}, "comment": configCanary, "reason": "配置验证", "idempotencyKey": "gray"}
	configRunLegacyApproval(t, f, srv, "beacon.config.gray.publish", publish)
	grays := call("gray.list", map[string]any{})
	if grays["total"] != float64(1) || mcpItems(t, grays)[0]["cohortSize"] != float64(1) {
		t.Fatalf("灰度摘要：%v", grays)
	}
	call("gray.abort", byID)
	if call("gray.list", map[string]any{})["total"] != float64(0) {
		t.Fatal("灰度未中止")
	}
	publish["idempotencyKey"] = "publish"
	configRunLegacyApproval(t, f, srv, "beacon.config.publish", publish)
	page := call("revisions.list", map[string]any{"id": id, "page": 2, "pageSize": 1})
	if page["total"] != float64(2) || mcpItems(t, page)[0]["version"] != float64(1) {
		t.Fatalf("修订链分页：%v", page)
	}
	if call("revisions.get", map[string]any{"id": id, "version": 1})["version"] != float64(1) {
		t.Fatal("版本查询失败")
	}
	if call("diff", map[string]any{"id": id, "from": 1, "to": 2})["changed"] != true {
		t.Fatal("配置差异未检出")
	}
	ops := call("reversible.list", map[string]any{"opType": "publish"})
	if ops["total"] != float64(1) {
		t.Fatalf("可撤回记录：%v", ops)
	}
	op := map[string]any{"id": mcpItems(t, ops)[0]["id"]}
	configRejected(t, srv, "beacon.config.reversible.undo", map[string]any{"id": op["id"], "namespaceId": fmt.Sprint(f.devNSID)})
	for range 2 {
		if call("reversible.undo", op)["status"] != model.ReversibleStatusReversed {
			t.Fatal("未能撤回配置发布")
		}
	}
	if call("get", byID)["version"] != float64(3) {
		t.Fatal("重复撤回不应再次追加版本")
	}
	sensitive := call("create", map[string]any{"scopeLevel": "global", "dataId": "sensitive.yaml", "format": "yaml", "content": "key: " + configCanary, "sensitive": true})
	if call("get", map[string]any{"id": sensitive["id"]})["sensitive"] != true {
		t.Fatal("敏感项应仅可读元数据")
	}
	configRejected(t, srv, "beacon.config.diff", map[string]any{"id": sensitive["id"], "namespaceId": fmt.Sprint(f.nsID), "from": 1, "to": 1})
	configRejected(t, srv, "beacon.config.effective", map[string]any{"group": "g1", "namespaceId": fmt.Sprint(f.nsID)})
}

func configFileArgs() map[string]any {
	return map[string]any{"namespace": "prod", "group": "g1", "path": "game.yaml", "scopeLevel": "group", "scopeTarget": "", "content": "key: " + configCanary, "comment": configCanary, "wholeFileOverride": false, "sensitiveExcluded": true, "reason": "测试", "idempotencyKey": "create-file"}
}

func TestMCPConfigDomainLegacyFilesAndOverrides(t *testing.T) {
	f := newConfigLegacyFixture(t)
	srv := f.server(t)
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		return configSDK(t, f, srv, "beacon."+tool, args)
	}
	bad := configFileArgs()
	bad["path"] = "../outside"
	configRejected(t, srv, "beacon.files.create", bad)
	configRunLegacyApproval(t, f, srv, "beacon.files.create", configFileArgs())
	page := call("files.list", map[string]any{"group": "g1", "path": "game.yaml"})
	if page["total"] != float64(1) {
		t.Fatalf("文件分页：%v", page)
	}
	id := mcpItems(t, page)[0]["id"]
	byID := map[string]any{"id": id}
	if call("files.get", byID)["path"] != "game.yaml" || call("files.effective", map[string]any{"group": "g1"})["total"] != float64(1) {
		t.Fatal("文件详情或生效结果缺失")
	}
	if call("files.revisions.list", byID)["total"] != float64(1) || call("files.revisions.get", map[string]any{"id": id, "version": 1})["version"] != float64(1) {
		t.Fatal("文件修订链缺失")
	}
	set := call("override-sets.create", map[string]any{"name": "默认", "group": "g1", "scopeLevel": "group", "targetRoot": "plugins/Game", "comment": configCanary})
	if set["version"] != float64(1) {
		t.Fatalf("未创建覆盖集：%v", set)
	}
	for _, tool := range []string{"files.get", "override-sets.get"} {
		configRejected(t, srv, "beacon."+tool, map[string]any{"id": id, "namespaceId": fmt.Sprint(f.devNSID)})
	}
	configRejected(t, srv, "beacon.override-sets.create", map[string]any{"namespaceId": fmt.Sprint(f.nsID), "name": "无效根", "scopeLevel": "group", "group": "g1", "targetRoot": "../unmanaged"})
	setID := map[string]any{"id": set["id"]}
	if call("override-sets.list", map[string]any{"group": "g1"})["total"] != float64(1) || call("override-sets.get", setID)["hasReloadCommand"] != false {
		t.Fatal("覆盖集元数据不符")
	}
	if call("override-sets.revisions.list", setID)["total"] != float64(1) {
		t.Fatal("覆盖集修订链缺失")
	}
	if err := f.db.Model(&model.FileObject{}).Where("id = ?", id).UpdateColumn("override_set_id", set["id"]).Error; err != nil {
		t.Fatal(err)
	}
	preview := call("override-sets.dry-run", setID)
	if preview["total"] != float64(1) || mcpItems(t, preview)[0]["path"] != "game.yaml" {
		t.Fatalf("成员预览：%v", preview)
	}
}

func TestMCPConfigDomainExistingBatchApprovals(t *testing.T) {
	f := newConfigLegacyFixture(t)
	srv := f.server(t)
	config := configSDK(t, f, srv, "beacon.config.create", map[string]any{"scopeLevel": "global", "dataId": "cfg", "format": "yaml", "content": "key: 1"})
	configRunLegacyApproval(t, f, srv, "beacon.files.create", configFileArgs())
	file := mcpItems(t, configSDK(t, f, srv, "beacon.files.list", map[string]any{}))[0]
	for _, tc := range []struct {
		domain string
		item   map[string]any
	}{{"config", config}, {"files", file}} {
		for _, action := range []string{"disable", "enable", "delete"} {
			tool := "beacon." + tc.domain + ".batch." + action
			args := map[string]any{"ids": []any{}, "reason": "验收", "idempotencyKey": "batch"}
			configRejected(t, srv, tool, args)
			// 即便重复主键可去重，也必须在去重前拒绝过大的原始输入。
			tooMany := make([]any, service.MaxImportFiles+1)
			for i := range tooMany {
				tooMany[i] = tc.item["id"]
			}
			args["ids"] = tooMany
			configRejected(t, srv, tool, args)
			args["ids"] = []any{tc.item["id"]}
			configRunLegacyApproval(t, f, srv, tool, args)
			page := configSDK(t, f, srv, "beacon."+tc.domain+".list", map[string]any{})
			if action == "delete" {
				if page["total"] != float64(0) {
					t.Fatalf("%s 未删除：%v", tool, page)
				}
			} else if mcpItems(t, page)[0]["enabled"] != (action == "enable") {
				t.Fatalf("%s 未生效：%v", tool, page)
			}
		}
	}
}

func TestMCPConfigDomainFileBatchScope(t *testing.T) {
	f := newConfigLegacyFixture(t)
	srv := f.server(t)
	for i, ns := range []string{"prod", "prod", "dev"} {
		args := configFileArgs()
		args["namespace"], args["path"], args["idempotencyKey"] = ns, fmt.Sprintf("file-%d.yml", i), fmt.Sprintf("create-%d", i)
		configRunLegacyApproval(t, f, srv, "beacon.files.create", args)
	}
	const tool = "beacon.files.batch.disable"
	var files []model.FileObject
	if err := f.db.Order("id").Find(&files).Error; err != nil || len(files) != 3 {
		t.Fatalf("文件夹具错误：%v", err)
	}
	args := map[string]any{"ids": []uint{files[0].ID, files[2].ID}, "reason": "核验空间", "idempotencyKey": "disable"}
	configRejected(t, srv, tool, args)
	args["ids"] = []uint{files[1].ID, files[0].ID, files[0].ID}
	configRunLegacyApproval(t, f, srv, tool, args)
	ticket := mcpStructuredMap(t, mustCallMCPTool(t, srv, "beacon.files.batch.enable", args))["approvalRequestId"].(string)
	create := configFileArgs()
	create["idempotencyKey"] = "pending-create"
	second := mcpStructuredMap(t, mustCallMCPTool(t, srv, "beacon.files.create", create))["approvalRequestId"].(string)
	if err := f.db.Model(&model.Namespace{}).Where("id = ?", f.nsID).Update("lifecycle", model.NamespaceLifecycleArchived).Error; err != nil {
		t.Fatal(err)
	}
	args["idempotencyKey"], create["idempotencyKey"] = "archived-batch", "archived-create"
	configRejected(t, srv, tool, args)
	configRejected(t, srv, "beacon.files.create", create)
	worker := service.NewApprovalWorker(f.registry.approvals)
	for range 2 {
		if _, err := worker.RunOnce(); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{ticket, second} {
		record, err := f.registry.approvals.Detail(id, f.principal)
		if err != nil || record.Status != model.ApprovalStatusFailed || record.NamespaceID == nil || *record.NamespaceID != f.nsID {
			t.Fatalf("归档后执行不应成功：%s %v", record.Status, err)
		}
	}
	if err := f.db.Order("id").Find(&files).Error; err != nil || len(files) != 3 || files[0].Enabled || files[1].Enabled || !files[2].Enabled {
		t.Fatalf("文件混批、归档写入或去重有误：%v", err)
	}
}

func TestMCPConfigDomainRoleAndFeatureGates(t *testing.T) {
	f := newConfigLegacyFixture(t)
	observer := auth.MCPPrincipal("cfg-observer", "配置观察者", model.MCPClientProfileObserver)
	oldProd, oldDelivery, oldHistory := auth.MCPProductionModeEnabled(), ConfigDeliveryFeatureEnabled(), ConfigDeliveryReadOnlyGatewayEnabled()
	t.Cleanup(func() {
		auth.SetMCPProductionMode(oldProd)
		SetConfigDeliveryFeature(oldDelivery)
		SetConfigDeliveryReadOnlyGateway(oldHistory)
	})
	for _, tc := range []struct {
		actor                  auth.Principal
		prod, enabled, history bool
	}{{observer, false, true, false}, {f.principal, false, true, false}, {f.principal, true, true, false}, {f.principal, false, false, true}, {observer, false, false, false}} {
		auth.SetMCPProductionMode(tc.prod)
		SetConfigDeliveryFeature(tc.enabled)
		SetConfigDeliveryReadOnlyGateway(tc.history)
		names := listRegisteredTools(t, f.registry, tc.actor)
		for _, tool := range mcpConfigDomainCatalog {
			want := tc.enabled && (!tool.AutomationOnly || tc.actor.Role == model.MCPClientProfileAutomation) && (!tc.prod || tool.RiskLevel != MCPRiskCritical)
			if !isConfigDeliveryMCPTool(tool.Name) || containsMCPTool(names, tool.Name) != want {
				t.Errorf("%s 注册错误：角色 %s 生产 %t 开关 %t 历史 %t", tool.Name, tc.actor.Role, tc.prod, tc.enabled, tc.history)
			}
		}
	}
	SetConfigDeliveryFeature(true)
	file, err := f.registry.management.ConfigCenter.CreateFile(service.CreateConfigFileRequest{NamespaceID: f.nsID, Name: "cfg", Format: "yaml"}, "测试", "")
	if err != nil {
		t.Fatal(err)
	}
	obs := f.registry.NewMCPServer(observer)
	args := map[string]any{"namespaceId": fmt.Sprint(f.nsID), "scopeLevel": "namespace", "fileId": file.ID, "content": "x: 1"}
	if out := mcpStructuredMap(t, mustCallMCPTool(t, obs, "beacon.config.files.validate", args)); out["valid"] != true {
		t.Fatalf("观察者应能无副作用校验：%v", out)
	}
	write := maps.Clone(args)
	write["scopeRefId"] = f.nsID
	if res, err := callMCPTool(t, obs, "beacon.config.versions.save", write); err == nil && !res.IsError {
		t.Fatal("观察者不能保存定稿")
	}
}
