package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

const transferSync = "beacon.transfer.file-sync."

type transferMCPFixture struct {
	*agentMCPFixture
	agent agentauth.Identity
}

func newTransferMCPFixture(t *testing.T, _ bool) *transferMCPFixture {
	t.Helper()
	f := &transferMCPFixture{
		agentMCPFixture: newAgentMCPFixture(t, false),
		agent:           agentauth.Identity{Namespace: "prod", ServerID: "same"},
	}
	f.agent.NamespaceID = f.nsID
	f.principal = auth.MCPPrincipal("transfer-sync", "文件同步测试", model.MCPClientProfileAutomation)
	if err := f.db.AutoMigrate(&model.Setting{}, &model.SensitiveAccessGrant{},
		&model.FileSyncTask{}, &model.FileSyncTarget{}, &model.FileSyncFile{}, &model.FileSyncBatch{}, &model.FileSyncLog{}); err != nil {
		t.Fatal(err)
	}
	reg := runtime.NewRegistry()
	for _, id := range []string{"same", "target", "other"} {
		if _, err := reg.Register(&runtime.Instance{Namespace: "prod", ServerID: id, Role: "bukkit"}, time.Minute, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	placement := repository.NewServerPlacementRepository(f.db)
	inst := service.NewInstanceService(f.db, reg, placement, repository.NewServerOfflineRepository(f.db), f.audits, time.Second, time.Minute)
	commands := repository.NewAgentCommandRepository(f.db)
	cmd := service.NewAgentCommandService(f.db, commands, f.audits)
	sync := service.NewFileSyncService(f.db, repository.NewFileSyncRepository(f.db), inst, f.audits, service.NewFileSyncEventHub())
	sync.SetCommandQueue(commands, nil)
	f.registry.commands = cmd
	f.registry.SetManagementServices(MCPManagementServices{Instances: inst, FileSync: sync})
	f.srv = f.registry.NewMCPServer(f.principal)
	return f
}

func (f *transferMCPFixture) claim(t *testing.T) *model.AgentCommand {
	t.Helper()
	cmd, err := f.registry.commands.FetchPending(f.agent.Namespace, f.agent.ServerID)
	if err != nil || cmd == nil || cmd.Operator != f.principal.AuditRef() {
		t.Fatalf("无法领取本次命令：%v", err)
	}
	return cmd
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
