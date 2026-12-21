package server

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/service"
)

const (
	transferReverse = "beacon.transfer.reverse-fetch."
	transferRules   = "beacon.transfer.ignore-rules."
	transferImprint = "beacon.transfer.imprint."
	transferSync    = "beacon.transfer.file-sync."
	transferPath    = "Example/config.yml"
)

type transferMCPFixture struct {
	*agentMCPFixture
	agent agentauth.Identity
}

// 使用与主程序同序的审批适配器和真实一次性授权，命令仅交由内存测试实例领取。
func newTransferMCPFixture(t *testing.T, development bool) *transferMCPFixture {
	t.Helper()
	f := &transferMCPFixture{agentMCPFixture: newAgentMCPFixture(t, false), agent: agentauth.Identity{Namespace: "prod", ServerID: "same"}}
	f.agent.NamespaceID = f.nsID
	if err := f.db.AutoMigrate(&model.Setting{}, &model.SensitiveAccessGrant{}, &model.ReverseFetchTask{}, &model.ReverseFetchIgnoreRule{},
		&model.FileObject{}, &model.FileRevision{}, &model.FileSyncTask{}, &model.FileSyncTarget{}, &model.FileSyncFile{}, &model.FileSyncBatch{}, &model.FileSyncLog{}); err != nil {
		t.Fatal(err)
	}
	settings, err := service.NewSettingsService(f.db, repository.NewSettingRepository(f.db), f.audits)
	if err != nil {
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
	fileRepo := repository.NewFileObjectRepository(f.db)
	files := service.NewFileService(f.db, fileRepo, repository.NewFileRevisionRepository(f.db), f.audits)
	commands := repository.NewAgentCommandRepository(f.db)
	cmd := service.NewAgentCommandService(f.db, commands, files, f.audits)
	cmd.SetFileEffectiveService(service.NewFileEffectiveService(fileRepo, placement, nil))
	grants := repository.NewSensitiveAccessGrantRepository(f.db)
	grantService := service.NewSensitiveAccessGrantService(grants)
	cmd.SetSensitiveAccessGrants(grantService)
	fetch := service.NewReverseFetchTaskService(f.db, repository.NewReverseFetchTaskRepository(f.db), commands, files, f.audits, settings)
	fetch.SetSensitiveAccessGrants(grantService)
	cmd.SetSubmitIngestReceiver(fetch)
	adapters := authz.NewApprovalRegistry()
	if development {
		adapters.SetMCPDevelopmentPolicy(MCPDevelopmentOperationAllowed)
		f.seed(t, &model.MCPOAuthClient{ClientID: f.principal.ID, Profile: f.principal.Role, Status: model.MCPClientStatusActive})
	}
	service.RegisterAgentCommandApprovalAdapters(adapters, cmd, grantService)
	service.RegisterReverseFetchTaskApprovalAdapters(adapters, fetch)
	approval := service.NewApprovalService(f.db, repository.NewApprovalRequestRepository(f.db), f.audits, adapters)
	approval.SetSensitiveAccessGrantStore(grants)
	cmd.SetApprovalService(approval)
	fetch.SetApprovalService(approval)
	sync := service.NewFileSyncService(f.db, repository.NewFileSyncRepository(f.db), inst, f.audits, service.NewFileSyncEventHub())
	sync.SetCommandQueue(commands, nil)
	f.registry.commands, f.registry.approvals = cmd, approval
	f.registry.management = MCPManagementServices{Instances: inst, ReverseFetch: fetch, FileSync: sync,
		IgnoreRules: service.NewReverseFetchIgnoreRuleService(f.db, repository.NewReverseFetchIgnoreRuleRepository(f.db), f.audits)}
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

func (f *transferMCPFixture) execute(t *testing.T, tool, kind string, args map[string]any) string {
	t.Helper()
	view := f.ok(t, tool, args)
	id, _ := view["approvalRequestId"].(string)
	if id == "" || view["status"] != model.ApprovalStatusExecuting || view["operation"] != kind {
		t.Fatalf("应由原审批链受理：%v", view)
	}
	bad := maps.Clone(args)
	bad["reason"] = "不同意图"
	f.deny(t, tool, bad)
	worker := service.NewApprovalWorker(f.registry.approvals)
	if n, err := worker.RunOnce(); err != nil || n != 1 {
		t.Fatalf("执行器未消费请求：%d %v", n, err)
	}
	detail := f.ok(t, "beacon.approvals.own.get", map[string]any{"requestId": id})
	if detail["status"] != model.ApprovalStatusSucceeded || detail["resultRef"] == "" || detail["sensitiveAccessGrant"] != nil {
		t.Fatalf("原主体应可查安全回执：%v", detail)
	}
	if replay := f.ok(t, tool, args); replay["approvalRequestId"] != id || replay["status"] != model.ApprovalStatusSucceeded {
		t.Fatalf("执行后重放应命中原票：%v", replay)
	}
	if n, err := worker.RunOnce(); err != nil || n != 0 {
		t.Fatalf("不允许重复执行：%d %v", n, err)
	}
	return id
}

func TestMCPTransferVisibilityAndOrdinaryApproval(t *testing.T) {
	before := ConfigDeliveryFeatureEnabled()
	SetConfigDeliveryFeature(false)
	t.Cleanup(func() { SetConfigDeliveryFeature(before) })
	f := newTransferMCPFixture(t, false)
	observer := auth.MCPPrincipal("read-test", "只读", model.MCPClientProfileObserver)
	reads := listRegisteredTools(t, f.registry, observer)
	writes := listRegisteredTools(t, f.registry, f.principal)
	for _, tc := range []struct {
		group       string
		read, write []string
	}{
		{transferReverse, []string{"list", "get", "conflicts"}, []string{"scan", "submit", "resolve", "cancel", "consume"}},
		{transferImprint, []string{"get"}, []string{"request", "confirm", "consume"}},
		{transferRules, []string{"list"}, []string{"create", "delete"}},
		{transferSync, []string{"list", "get", "events"}, []string{"create", "plan", "start", "pause", "resume", "terminate"}},
	} {
		for _, action := range append(tc.read, tc.write...) {
			name := tc.group + action
			if !containsMCPTool(writes, name) || containsMCPTool(reads, name) != containsMCPTool(tc.read, action) {
				t.Errorf("%s 的角色或功能门禁错误", name)
			}
		}
	}
	for _, tool := range []string{transferReverse + "scan", transferImprint + "request"} {
		args := map[string]any{"namespaceId": f.ns, "serverId": "same", "reason": "限定迁入", "idempotencyKey": "same-key"}
		if tool == transferReverse+"scan" {
			args["scope"], args["group"] = "group", "main"
		} else {
			args["path"] = transferPath
		}
		if _, err := callMCPTool(t, f.registry.NewMCPServer(observer), tool, args); err == nil {
			t.Fatal("观察者不得申请迁入")
		}
		first := f.ok(t, tool, args)
		if first["status"] != model.ApprovalStatusPending || f.ok(t, tool, args)["approvalRequestId"] != first["approvalRequestId"] {
			t.Fatal(first)
		}
		args["serverId"] = "other"
		f.deny(t, tool, args)
	}
	var n int64
	if err := f.db.Model(&model.AgentCommand{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("普通审批前不能产生命令：%d %v", n, err)
	}
}

func TestMCPTransferReverseFetch(t *testing.T) {
	f := newTransferMCPFixture(t, true)
	f.seed(t, &model.FileObject{NamespaceCode: "prod", ScopeLevel: "group", GroupCode: "main", Path: transferPath, Content: "内容: 正文不可见", Version: 1})
	args := map[string]any{"namespaceId": f.ns, "serverId": "same", "scope": "group", "group": "main", "reason": "扫描配置", "idempotencyKey": "scan"}
	f.execute(t, transferReverse+"scan", authz.OperationAgentCommandReverseScan, args)
	cmd := f.claim(t)
	if err := f.registry.management.ReverseFetch.ReceiveScan(f.agent, cmd.ID, []service.ScanFile{{Path: transferPath, Size: 16, IsText: true}}, "mcp"); err != nil {
		t.Fatal(err)
	}
	rows, err := f.registry.management.ReverseFetch.List("prod", "same", "")
	if err != nil || len(rows) != 1 {
		t.Fatalf("受管任务没有建立：%v", err)
	}
	taskID := rows[0].ID
	get := map[string]any{"namespaceId": f.ns, "taskId": taskID}
	if got := f.ok(t, transferReverse+"get", get); got["status"] != model.ReverseFetchTaskPendingReview || !strings.Contains(fmt.Sprint(got), transferPath) {
		t.Fatal(got)
	}
	if list := f.ok(t, transferReverse+"list", map[string]any{"namespaceId": f.ns, "envId": f.env}); list["total"] != float64(1) {
		t.Fatal(list)
	}
	f.deny(t, transferReverse+"list", map[string]any{"namespaceId": f.dev, "envId": f.env})
	for _, action := range []string{"get", "conflicts", "cancel"} {
		f.deny(t, transferReverse+action, map[string]any{"namespaceId": f.dev, "taskId": taskID})
	}
	submit := maps.Clone(get)
	submit["selectedPaths"], submit["reason"], submit["idempotencyKey"] = []string{"other.yml"}, "抓取", "submit"
	f.deny(t, transferReverse+"submit", submit)
	submit["selectedPaths"] = []string{transferPath}
	request := f.execute(t, transferReverse+"submit", authz.OperationAgentCommandReverseSubmit, submit)
	cmd = f.claim(t)
	if _, err := f.registry.commands.ReceiveIngest(f.agent, cmd.ID, []service.ImportFile{{Path: transferPath, Content: "新值: 正文不可见"}}, "mcp"); err != nil {
		t.Fatal(err)
	}
	if conflicts := f.ok(t, transferReverse+"conflicts", get); conflicts["total"] != float64(1) {
		t.Fatal(conflicts)
	}
	decision := map[string]any{"path": transferPath, "action": "overwrite"}
	resolve := maps.Clone(get)
	resolve["decisions"], resolve["reason"], resolve["idempotencyKey"] = []any{decision}, "确认冲突", "resolve"
	f.deny(t, transferReverse+"resolve", resolve)
	consume := maps.Clone(get)
	consume["approvalRequestId"] = request
	view := f.consumeOnce(t, transferReverse+"consume", consume)
	items, _ := view["items"].([]any)
	if len(items) != 1 {
		t.Fatal(view)
	}
	item, _ := items[0].(map[string]any)
	decision["reviewedMd5"] = item["fetchedMd5"]
	f.execute(t, transferReverse+"resolve", authz.OperationAgentCommandReverseResolve, resolve)
	if done := f.ok(t, transferReverse+"get", get); done["status"] != model.ReverseFetchTaskDone {
		t.Fatal(done)
	}
	var file model.FileObject
	if err := f.db.Where("path = ?", transferPath).First(&file).Error; err != nil || file.Version != 2 || file.Content != "新值: 正文不可见" {
		t.Fatalf("冲突审核未落地：%v", err)
	}
}

func (f *transferMCPFixture) consumeOnce(t *testing.T, tool string, args map[string]any) map[string]any {
	t.Helper()
	wrong := maps.Clone(args)
	wrong["namespaceId"] = f.dev
	f.deny(t, tool, wrong)
	other := auth.MCPPrincipal("other", "另一客户端", model.MCPClientProfileAutomation)
	if got := mustCallMCPTool(t, f.registry.NewMCPServer(other), tool, args); !got.IsError {
		t.Fatal("其他客户端不能消费差异授权")
	}
	view := f.ok(t, tool, args)
	if strings.Contains(fmt.Sprint(view), "grantId") {
		t.Fatal("消费结果不得回显授权")
	}
	f.deny(t, tool, args)
	return view
}

func TestMCPTransferImprint(t *testing.T) {
	f := newTransferMCPFixture(t, true)
	args := map[string]any{"namespaceId": f.ns, "serverId": "same", "path": "../outside.yml", "reason": "核对单文件", "idempotencyKey": "imprint"}
	f.deny(t, transferImprint+"request", args)
	args["path"] = transferPath
	request := f.execute(t, transferImprint+"request", authz.OperationAgentCommandImprint, args)
	cmd := f.claim(t)
	if _, err := f.registry.commands.ReceiveIngest(f.agent, cmd.ID, []service.ImportFile{{Path: transferPath, Content: "值: 正文不可见"}}, "mcp"); err != nil {
		t.Fatal(err)
	}
	get := map[string]any{"namespaceId": f.ns, "serverId": "same", "commandId": cmd.ID}
	if got := f.ok(t, transferImprint+"get", get); got["status"] != model.CommandStatusReady {
		t.Fatal(got)
	}
	f.deny(t, transferImprint+"get", map[string]any{"namespaceId": f.dev, "serverId": "same", "commandId": cmd.ID})
	consume := maps.Clone(get)
	consume["approvalRequestId"], consume["scope"], consume["group"] = request, "group", "main"
	view := f.consumeOnce(t, transferImprint+"consume", consume)
	if view["differs"] != true || view["actualMd5"] == "" {
		t.Fatal(view)
	}
	confirm := maps.Clone(get)
	confirm["scope"], confirm["group"], confirm["reason"], confirm["idempotencyKey"] = "group", "main", "确认拓印", "confirm"
	confirm["reviewedMd5"] = "bad"
	f.deny(t, transferImprint+"confirm", confirm)
	confirm["reviewedMd5"] = view["actualMd5"]
	f.execute(t, transferImprint+"confirm", authz.OperationAgentCommandImprintConfirm, confirm)
	if got := f.ok(t, transferImprint+"get", get); got["status"] != model.CommandStatusDone {
		t.Fatal(got)
	}
	var file model.FileObject
	if err := f.db.Where("path = ?", transferPath).First(&file).Error; err != nil || file.Content != "值: 正文不可见" {
		t.Fatalf("拓印结果未落地：%v", err)
	}
}
