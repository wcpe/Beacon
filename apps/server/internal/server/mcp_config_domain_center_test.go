package server

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

const configCanary = "配置正文禁止回显"

func newConfigCenterFixture(t *testing.T, development bool) (*deliveryWriteMCPFixture, *authz.ApprovalRegistry) {
	t.Helper()
	f, registry := newDevelopmentMCPFixture(t)
	if !development {
		registry.SetMCPDevelopmentPolicy(nil)
	}
	f.registry.management.ConfigCenter = service.NewConfigCenterService(f.db, repository.NewConfigFileRepository(f.db), repository.NewConfigLayerVersionRepository(f.db), f.audits)
	service.RegisterConfigCenterApprovalAdapters(registry, f.registry.management.ConfigCenter)
	return f, registry
}

// 每项成功调用都用同一份参数再测一次不相交的环境和空间，确保拒绝发生在写入或聚合前。
func configSDK(t *testing.T, f *deliveryWriteMCPFixture, srv *mcp.Server, name string, args map[string]any) map[string]any {
	t.Helper()
	in := maps.Clone(args)
	in["envId"] = strconv.FormatUint(uint64(f.envID), 10)
	in["namespaceId"] = strconv.FormatUint(uint64(f.devNSID), 10)
	configRejected(t, srv, name, in)
	in["namespaceId"] = strconv.FormatUint(uint64(f.nsID), 10)
	res := mustCallMCPTool(t, srv, name, in)
	if res.IsError || strings.Contains(mcpResultText(res), configCanary) || strings.Contains(fmt.Sprint(res.StructuredContent), configCanary) {
		t.Fatalf("%s 调用失败或泄露正文：%s", name, mcpResultText(res))
	}
	return mcpStructuredMap(t, res)
}

func configRejected(t *testing.T, srv *mcp.Server, name string, args map[string]any) {
	t.Helper()
	res := mustCallMCPTool(t, srv, name, args)
	if !res.IsError || strings.Contains(mcpResultText(res), configCanary) {
		t.Fatalf("%s 应拒绝且不回显正文：%s", name, mcpResultText(res))
	}
}

func configCount(t *testing.T, f *deliveryWriteMCPFixture, row any) int64 {
	t.Helper()
	var total int64
	if err := f.db.Model(row).Count(&total).Error; err != nil {
		t.Fatal(err)
	}
	return total
}

func TestMCPConfigDomainCenterVersions(t *testing.T) {
	f, _ := newConfigCenterFixture(t, false)
	srv := f.server(t)
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		return configSDK(t, f, srv, "beacon.config."+tool, args)
	}
	file := call("files.create", map[string]any{"name": "game.yml", "format": "yaml", "description": configCanary, "sensitivePaths": []string{"password"}})
	id := file["id"]
	if id == nil || file["sensitivePathCount"] != float64(1) {
		t.Fatalf("创建摘要：%v", file)
	}
	configRejected(t, srv, "beacon.config.files.update", map[string]any{"fileId": id, "namespaceId": fmt.Sprint(f.nsID), "sensitivePaths": []string{"password"}})
	configRejected(t, srv, "beacon.config.files.create", map[string]any{"namespaceId": fmt.Sprint(f.nsID), "name": "../escape.yaml", "format": "yaml"})
	call("files.update", map[string]any{"fileId": id, "description": configCanary, "schemaJson": "{}"})
	detail := call("files.get", map[string]any{"fileId": id})
	if detail["hasSchema"] != true || detail["scopeCount"] != float64(0) {
		t.Fatalf("元数据未更新：%v", detail)
	}
	before := configCount(t, f, &model.AuditLog{})
	for _, tc := range []struct {
		content string
		valid   bool
	}{{"key: 1", true}, {"[" + configCanary, false}} {
		out := call("files.validate", map[string]any{"fileId": id, "scopeLevel": "namespace", "content": tc.content})
		if out["valid"] != tc.valid {
			t.Fatalf("校验结果不符：%v", out)
		}
	}
	if configCount(t, f, &model.AuditLog{}) != before || configCount(t, f, &model.ConfigLayerVersion{}) != 0 {
		t.Fatal("校验不得写入版本和领域审计")
	}
	chain := map[string]any{"fileId": id, "scopeLevel": "namespace", "scopeRefId": f.nsID}
	save := maps.Clone(chain)
	save["content"] = "key: 1\npassword: " + configCanary
	save["remark"] = configCanary
	first := call("versions.save", save)["versionId"]
	save["content"] = "key: 2\npassword: " + configCanary
	save["basedOnVersionId"] = first
	second := call("versions.save", save)["versionId"]
	save["content"] = "key: 3"
	save["namespaceId"] = fmt.Sprint(f.nsID)
	configRejected(t, srv, "beacon.config.versions.save", save)
	save["namespaceId"] = fmt.Sprint(f.devNSID)
	save["basedOnVersionId"] = second
	configRejected(t, srv, "beacon.config.versions.save", save)
	configRejected(t, srv, "beacon.config.versions.get", map[string]any{"namespaceId": fmt.Sprint(f.devNSID), "versionId": first})
	configRejected(t, srv, "beacon.config.versions.list", map[string]any{"namespaceId": fmt.Sprint(f.nsID), "fileId": id, "scopeLevel": "namespace", "scopeRefId": f.devNSID})
	versions := maps.Clone(chain)
	versions["pageSize"] = 1
	page := call("versions.list", versions)
	if rows := mcpItems(t, page); len(rows) != 1 || rows[0]["versionId"] != second || page["total"] != float64(2) {
		t.Fatalf("版本分页：%v", page)
	}
	version := call("versions.get", map[string]any{"versionId": second})
	if version["basedOnVersionId"] != first || version["fileId"] != id {
		t.Fatalf("版本来源：%v", version)
	}
	scopes := call("scopes.list", map[string]any{"fileId": id})
	if rows := mcpItems(t, scopes); len(rows) != 1 || rows[0]["headVersionNo"] != float64(2) {
		t.Fatalf("作用域：%v", scopes)
	}
	effective := call("files.effective", map[string]any{"fileId": id, "zoneId": f.zoneID})
	if effective["keyCount"] == float64(0) || effective["layers"] == nil {
		t.Fatalf("生效层：%v", effective)
	}
	configRejected(t, srv, "beacon.config.files.effective", map[string]any{"namespaceId": fmt.Sprint(f.nsID), "fileId": id, "zoneId": f.zoneID, "regionId": 1})
	diff := call("files.diff", map[string]any{"fileId": id, "left": fmt.Sprint("version:", first), "right": fmt.Sprint("scope:namespace:", f.nsID)})
	if diff["changed"] != float64(1) {
		t.Fatalf("差异摘要：%v", diff)
	}
	chain["reason"] = "撤销本层"
	removed := call("scopes.remove", chain)
	if removed["isRemoval"] != true || removed["versionNo"] != float64(3) {
		t.Fatalf("未追加撤销版本：%v", removed)
	}
	if configCount(t, f, &model.AuditLog{}) != before+3 {
		t.Fatal("直接操作必须各写一条专项审计")
	}
}

func TestMCPConfigDomainCenterApprovals(t *testing.T) {
	for _, dev := range []bool{false, true} {
		t.Run(fmt.Sprint("开发模式", dev), func(t *testing.T) {
			f, _ := newConfigCenterFixture(t, dev)
			srv := f.server(t)
			call := func(tool string, args map[string]any) map[string]any {
				t.Helper()
				return configSDK(t, f, srv, "beacon.config."+tool, args)
			}
			file := call("files.create", map[string]any{"name": "game.yaml", "format": "yaml"})
			id := file["id"]
			save := map[string]any{"fileId": id, "scopeLevel": "namespace", "scopeRefId": f.nsID, "content": "key: " + configCanary}
			first := call("versions.save", save)["versionId"]
			save["basedOnVersionId"] = first
			save["content"] = "key: 2"
			call("versions.save", save)
			worker := service.NewApprovalWorker(f.registry.approvals)
			for i, tc := range []struct {
				tool string
				args map[string]any
			}{
				{"versions.rollback", map[string]any{"versionId": first}},
				{"files.trash", map[string]any{"fileId": id}},
				{"files.restore", map[string]any{"fileId": id}},
				{"files.trash", map[string]any{"fileId": id}},
				{"files.purge", map[string]any{"fileId": id, "confirmName": "game.yaml"}},
			} {
				tc.args["reason"] = "回收站验收"
				tc.args["idempotencyKey"] = fmt.Sprintf("center-%d", i)
				if tc.tool == "files.purge" {
					wrong := maps.Clone(tc.args)
					wrong["namespaceId"], wrong["confirmName"] = fmt.Sprint(f.nsID), "错误的确认名"
					configRejected(t, srv, "beacon.config.files.purge", wrong)
				}
				before := configCount(t, f, &model.ConfigLayerVersion{})
				out := call(tc.tool, tc.args)
				ticket, _ := out["approvalRequestId"].(string)
				if ticket == "" || configCount(t, f, &model.ConfigLayerVersion{}) != before || call(tc.tool, tc.args)["approvalRequestId"] != ticket {
					t.Fatalf("%s 申请重复或提前执行：%v", tc.tool, out)
				}
				if dev {
					if out["status"] != model.ApprovalStatusExecuting || out["executionPolicy"] != model.ApprovalPolicyMCPDevelopment {
						t.Fatalf("开发模式应交执行器：%v", out)
					}
				} else {
					if out["status"] != model.ApprovalStatusPending {
						t.Fatalf("必须先人工审批：%v", out)
					}
					if _, err := f.registry.approvals.Approve(ticket, auth.HumanPrincipal("审批人"), ""); err != nil {
						t.Fatal(err)
					}
				}
				if n, err := worker.RunOnce(); err != nil || n != 1 {
					t.Fatalf("执行器未认领：%d %v", n, err)
				}
				record, err := f.registry.approvals.Detail(ticket, f.principal)
				if err != nil || record.Status != model.ApprovalStatusSucceeded || record.ResultRef == "" || strings.Contains(record.Payload, configCanary) {
					t.Fatalf("%s 执行状态：%s %s %v", tc.tool, record.Status, record.ResultRef, err)
				}
				if dev && call(tc.tool, tc.args)["approvalRequestId"] != ticket {
					t.Fatal("提交后重放应取回执")
				}
				trash := call("trash.list", map[string]any{"pageSize": 1})
				if (trash["total"] == float64(1)) != (tc.tool == "files.trash") {
					t.Fatalf("%s 后回收站不符：%v", tc.tool, trash)
				}
				if tc.tool == "versions.rollback" && configCount(t, f, &model.ConfigLayerVersion{}) != 3 {
					t.Fatal("回退必须追加到原链")
				}
			}
			var audited int64
			if err := f.db.Model(&model.AuditLog{}).Where("target_type = ? AND operator = ? AND client_ip = ?", model.TargetTypeConfigFile, f.principal.AuditRef(), mcpClientIP).Count(&audited).Error; err != nil || audited != 8 {
				t.Fatalf("文件创建、两次定稿和五次审批执行须使用原机器主体专项审计，实际 %d：%v", audited, err)
			}
			if configCount(t, f, &model.ConfigFile{}) != 0 || configCount(t, f, &model.ConfigLayerVersion{}) != 0 || configCount(t, f, &model.ApprovalExecutionReceipt{}) != 5 {
				t.Fatal("彻底删除或唯一回执缺失")
			}
		})
	}
}

func TestMCPConfigDomainReceiptFailureRollsBack(t *testing.T) {
	f, _ := newConfigCenterFixture(t, true)
	srv := f.server(t)
	id := configSDK(t, f, srv, "beacon.config.files.create", map[string]any{"name": "atomic.yaml", "format": "yaml"})["id"]
	ticket := configSDK(t, f, srv, "beacon.config.files.trash", map[string]any{"fileId": id, "reason": "回执原子性", "idempotencyKey": "atomic"})["approvalRequestId"].(string)
	if err := f.db.Callback().Create().Before("gorm:create").Register("test:config-receipt-fail", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*model.ApprovalExecutionReceipt); ok {
			_ = tx.AddError(errors.New("模拟回执写入失败"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); n != 1 || err != nil {
		t.Fatalf("执行器认领异常：%d %v", n, err)
	}
	record, err := f.registry.approvals.Detail(ticket, f.principal)
	var file model.ConfigFile
	if err != nil || record.Status != model.ApprovalStatusFailed || f.db.First(&file).Error != nil || file.DeletedAt != nil || configCount(t, f, &model.ApprovalExecutionReceipt{}) != 0 {
		t.Fatalf("回执失败时业务必须回滚：%s %v", record.Status, err)
	}
	var total int64
	if err := f.db.Model(&model.AuditLog{}).Where("action = ?", model.ActionConfigFileTrash).Count(&total).Error; err != nil || total != 0 {
		t.Fatalf("未提交的操作不能留下成功审计：%d %v", total, err)
	}
}

func TestMCPConfigDomainRejectsUnpreparedApprovals(t *testing.T) {
	f, reg := newConfigCenterFixture(t, false)
	for _, kind := range []string{authz.OperationConfigFileTrash, authz.OperationConfigFileRestore, authz.OperationConfigFilePurge, authz.OperationConfigVersionRollback} {
		descriptor, ok := reg.Descriptor(kind)
		if !ok || descriptor.FeatureGate != authz.FeatureConfigDelivery || !reg.RequiresExecutionReceipt(kind) {
			t.Fatalf("审批必须复核开关及回执：%s", kind)
		}
		op := authz.Operation{Kind: kind, NamespaceID: &f.nsID, Resource: model.TargetTypeConfigFile, ResourceID: "1", Reason: "空载荷", IdempotencyKey: "invalid"}
		for _, caller := range []auth.Principal{auth.HumanPrincipal("人工"), f.principal} {
			if _, err := f.registry.approvals.Request(op, map[string]any{"fileId": 1}, caller, ""); err == nil {
				t.Fatalf("禁止通用申请代替配置域冻结：%s", kind)
			}
		}
	}
	if configCount(t, f, &model.ApprovalRequest{}) != 0 {
		t.Fatal("未完成冻结时需回滚整个申请")
	}
}

func TestMCPConfigDomainApprovalRejectsDriftAndClosedGate(t *testing.T) {
	for _, what := range []string{"版本变化", "开关关闭", "空间归档", "环境映射移除", "元数据变化"} {
		t.Run(what, func(t *testing.T) {
			f, reg := newConfigCenterFixture(t, true)
			srv := f.server(t)
			id := configSDK(t, f, srv, "beacon.config.files.create", map[string]any{"name": "test.yml", "format": "yaml"})["id"]
			args := map[string]any{"fileId": id, "reason": "确认冻结", "idempotencyKey": "freeze"}
			ticket := configSDK(t, f, srv, "beacon.config.files.trash", args)["approvalRequestId"].(string)
			switch what {
			case "版本变化":
				configSDK(t, f, srv, "beacon.config.versions.save", map[string]any{"fileId": id, "scopeLevel": "namespace", "scopeRefId": f.nsID, "content": "key: 1"})
			case "开关关闭":
				reg.SetFeatureGateEnabled(authz.FeatureConfigDelivery, false)
			case "环境映射移除":
				if err := f.db.Where("env_id = ?", f.envID).Delete(&model.EnvNamespace{}).Error; err != nil {
					t.Fatal(err)
				}
			case "元数据变化":
				configSDK(t, f, srv, "beacon.config.files.update", map[string]any{"fileId": id, "description": "改动描述"})
			case "空间归档":
				if err := f.db.Model(&model.Namespace{}).Where("id = ?", f.nsID).Update("lifecycle", model.NamespaceLifecycleArchived).Error; err != nil {
					t.Fatal(err)
				}
			}
			if _, err := service.NewApprovalWorker(f.registry.approvals).RunOnce(); err != nil {
				t.Fatal(err)
			}
			record, err := f.registry.approvals.Detail(ticket, f.principal)
			var file model.ConfigFile
			if err != nil || record.Status != model.ApprovalStatusFailed || f.db.First(&file).Error != nil || file.DeletedAt != nil || configCount(t, f, &model.ApprovalExecutionReceipt{}) != 0 {
				t.Fatalf("漂移后必须无写入、无回执：%s %v", record.Status, err)
			}
		})
	}
}
