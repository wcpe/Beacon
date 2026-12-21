package server

import (
	"fmt"
	"strings"
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

func TestMCPTransferRulesAndCancel(t *testing.T) {
	f := newTransferMCPFixture(t, false)
	args := map[string]any{"namespaceId": f.ns, "scope": "group", "group": "main", "ruleType": "prefix", "pattern": "../"}
	f.deny(t, transferRules+"create", args)
	args["pattern"] = "Example/"
	created := f.ok(t, transferRules+"create", args)
	if created["ruleId"] == nil {
		t.Fatal(created)
	}
	f.deny(t, transferRules+"list", map[string]any{"namespaceId": f.dev, "envId": f.env})
	if list := f.ok(t, transferRules+"list", map[string]any{"namespaceId": f.ns}); list["total"] != float64(1) {
		t.Fatal(list)
	}
	task := &model.ReverseFetchTask{NamespaceCode: "prod", ServerID: "same", Scope: "group", GroupCode: "main", Status: model.ReverseFetchTaskPendingReview,
		Manifest: `{"totalFiles":1,"files":[{"path":"Example/config.yml","size":30,"isText":true}]}`, TotalFiles: 1, LastError: "正文不可见"}
	f.seed(t, task)
	get := map[string]any{"namespaceId": f.ns, "taskId": task.ID}
	if got := f.ok(t, transferReverse+"get", get); !strings.Contains(fmt.Sprint(got), "ignoredByRule:true") {
		t.Fatal(got)
	}
	f.deny(t, transferRules+"delete", map[string]any{"namespaceId": f.dev, "ruleId": created["ruleId"]})
	f.ok(t, transferRules+"delete", map[string]any{"namespaceId": f.ns, "ruleId": created["ruleId"]})
	if list := f.ok(t, transferRules+"list", map[string]any{"namespaceId": f.ns}); list["total"] != float64(0) {
		t.Fatal(list)
	}
	if got := f.ok(t, transferReverse+"cancel", get); got["status"] != model.ReverseFetchTaskCancelled {
		t.Fatal(got)
	}
	f.deny(t, transferReverse+"cancel", get)
	f.auditCount(t, model.ActionFileReverseFetchCancel, 1)
	f.auditCount(t, model.ActionReverseFetchIgnoreRuleAdd, 1)
	f.auditCount(t, model.ActionReverseFetchIgnoreRuleRemove, 1)
}

func TestMCPTransferCancelAuditRollback(t *testing.T) {
	f := newTransferMCPFixture(t, false)
	task := &model.ReverseFetchTask{NamespaceCode: "prod", ServerID: "same", Scope: "group", GroupCode: "main", Status: model.ReverseFetchTaskPendingReview, Manifest: `{"files":[]}`}
	f.seed(t, task)
	if err := f.db.Exec(`CREATE TRIGGER reject_cancel_audit BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, '审计失败'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.registry.management.ReverseFetch.Cancel(task.ID, f.principal.AuditRef(), "mcp"); err == nil {
		t.Fatal("审计写入失败时不能假报取消成功")
	}
	got, err := f.registry.management.ReverseFetch.Get(task.ID)
	if err != nil || got.Status != task.Status || got.Manifest != task.Manifest || !got.ActiveAt.Equal(task.ActiveAt) {
		t.Fatalf("审计失败必须保留原任务、扫描快照及互斥资格：%v", err)
	}
}

func TestMCPTransferSyncLifecycle(t *testing.T) {
	f := newTransferMCPFixture(t, false)
	create := map[string]any{"namespaceId": f.ns, "sourceServerId": "same", "directory": "../outside", "batchSize": 1, "intervalSec": 2, "failureThresholdPercent": 5}
	f.deny(t, transferSync+"create", create)
	create["directory"] = "plugins/Example"
	got := f.ok(t, transferSync+"create", create)
	if got["status"] != model.FileSyncTaskStatusScanning {
		t.Fatal(got)
	}
	cmd := f.claim(t)
	rows, err := f.registry.management.FileSync.List("prod", "")
	if err != nil || len(rows) != 1 || cmd.ID != rows[0].SourceCommandID {
		t.Fatalf("源扫描命令关联错误：%v", err)
	}
	id := rows[0].ID
	target := map[string]any{"namespaceId": f.ns, "taskId": id}
	f.deny(t, transferSync+"start", target)
	if err := f.registry.management.FileSync.ReceiveSourceManifest(f.agent, id, cmd.ID, []service.FileSyncManifestFile{{Path: "data.bin", Hash: strings.Repeat("a", 64), Size: 10}}, "mcp"); err != nil {
		t.Fatal(err)
	}
	f.deny(t, transferSync+"list", map[string]any{"namespaceId": f.dev, "envId": f.env})
	if list := f.ok(t, transferSync+"list", map[string]any{"namespaceId": f.ns, "envId": f.env}); list["total"] != float64(1) {
		t.Fatal(list)
	}
	for _, action := range []string{"get", "events", "start", "pause", "resume", "terminate"} {
		f.deny(t, transferSync+action, map[string]any{"namespaceId": f.dev, "taskId": id})
	}
	plan := map[string]any{"namespaceId": f.ns, "taskId": id, "targetServerIds": []string{"missing"}}
	f.deny(t, transferSync+"plan", plan)
	plan["targetServerIds"] = []string{"target", "other"}
	if planned := f.ok(t, transferSync+"plan", plan); planned["batchCount"] != float64(2) || planned["status"] != model.FileSyncTaskStatusPlanned {
		t.Fatal(planned)
	}
	for _, step := range []struct{ action, status string }{
		{"start", model.FileSyncTaskStatusRunning}, {"pause", model.FileSyncTaskStatusPaused},
		{"resume", model.FileSyncTaskStatusRunning}, {"terminate", model.FileSyncTaskStatusTerminated},
	} {
		if result := f.ok(t, transferSync+step.action, target); result["status"] != step.status {
			t.Fatal(result)
		}
	}
	if got := f.ok(t, transferSync+"get", target); got["status"] != model.FileSyncTaskStatusTerminated || !strings.Contains(fmt.Sprint(got), "skipped") {
		t.Fatal(got)
	}
	f.seed(t, &model.FileSyncLog{TaskID: id, Level: model.FileSyncLogLevelWarn, Message: "正文不可见"})
	page := f.ok(t, transferSync+"events", map[string]any{"namespaceId": f.ns, "taskId": id, "limit": 2})
	items, _ := page["items"].([]any)
	if len(items) != 2 || page["nextAfterLogId"] == nil {
		t.Fatal(page)
	}
	next := f.ok(t, transferSync+"events", map[string]any{"namespaceId": f.ns, "taskId": id, "afterLogId": page["nextAfterLogId"]})
	if items, _ := next["items"].([]any); len(items) != 0 {
		t.Fatal(next)
	}
	for _, action := range []string{model.ActionFileSyncCreate, model.ActionFileSyncPlan, model.ActionFileSyncStart, model.ActionFileSyncPause, model.ActionFileSyncResume, model.ActionFileSyncTerminate} {
		f.auditCount(t, action, 1)
	}
}
