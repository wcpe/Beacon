package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

func developmentApprovalFixture(t *testing.T) (*ApprovalService, *gorm.DB, auth.Principal, *int) {
	t.Helper()
	svc, db, calls := newApprovalTestService(t)
	if err := db.AutoMigrate(&model.MCPOAuthClient{}); err != nil {
		t.Fatal(err)
	}
	client := model.MCPOAuthClient{ClientID: "dev-client", Profile: model.MCPClientProfileAutomation, Status: model.MCPClientStatusActive}
	if err := db.Create(&client).Error; err != nil {
		t.Fatal(err)
	}
	svc.registry.SetMCPDevelopmentPolicy(func(operation string) bool {
		return operation == authz.OperationDeliveryApprove || operation == authz.OperationMessagePayloadRead
	})
	p := auth.MCPPrincipal(client.ClientID, "开发客户端", client.Profile)
	return svc, db, p.WithMCPTool(authz.OperationDeliveryApprove, strings.Repeat("a", 64), "trace-dev"), calls
}

func TestMCPDevelopmentMigrationPreservesOldRequest(t *testing.T) {
	svc, db, p, _ := developmentApprovalFixture(t)
	op := approvalOp("before-upgrade")
	old, err := svc.Request(op, nil, auth.MCPPrincipal(p.ID, "普通调用", p.Role), "mcp")
	if err != nil {
		t.Fatal(err)
	}
	// 还原缺少输入摘要列的旧表，按启动路径重跑自动迁移。
	if err := db.Migrator().DropColumn(&model.ApprovalRequest{}, "MCPInputSHA256"); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasColumn(&model.ApprovalRequest{}, "MCPInputSHA256") {
		t.Fatal("旧库夹具应不含摘要列")
	}
	if err := db.AutoMigrate(&model.ApprovalRequest{}); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasColumn(&model.ApprovalRequest{}, "MCPInputSHA256") {
		t.Fatal("自动迁移应新增摘要列")
	}
	got, err := svc.Request(op, nil, p, "mcp")
	if err != nil || got.RequestID != old.RequestID || got.MCPInputSHA256 != nil || got.Status != model.ApprovalStatusPending || got.DeciderType != "" {
		t.Fatalf("升级后重放不得补标旧申请：%+v，%v", got, err)
	}
}

func TestMCPDevelopmentNotifiesOnlyOnCompletion(t *testing.T) {
	svc, db, p, _ := developmentApprovalFixture(t)
	svc.SetNotificationService(setupNotificationTable(t, db))
	op := approvalOp("dev-notification")
	req, err := svc.Request(op, nil, p, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	if got := countNotifications(t, db, "ref_id = ?", req.RequestID); got != 0 {
		t.Fatalf("开发免审不能产生等待人工裁决的通知，实际 %d 条", got)
	}
	if n, err := NewApprovalWorker(svc).RunOnce(); err != nil || n != 1 {
		t.Fatalf("免审任务未完成：%d，%v", n, err)
	}
	if _, err := svc.Request(op, nil, p, "mcp"); err != nil {
		t.Fatal(err)
	}
	if got := countNotifications(t, db, "ref_id = ?", req.RequestID); got != 1 {
		t.Fatalf("同一免审操作重放后应只有一条终态通知，实际 %d 条", got)
	}
	loadNotification(t, db, model.NotificationTypeApprovalFinished, req.RequestID)
}

func TestMCPDevelopmentConcurrentReplay(t *testing.T) {
	svc, db, p, calls := developmentApprovalFixture(t)
	op := approvalOp("dev-concurrent")
	const count = 10
	type outcome struct {
		req model.ApprovalRequest
		err error
	}
	results := make(chan outcome, count)
	start := make(chan struct{})
	for range count {
		go func() {
			<-start
			req, err := svc.Request(op, map[string]any{"id": 42}, p, "mcp")
			results <- outcome{req, err}
		}()
	}
	close(start)
	var id string
	for range count {
		out := <-results
		if out.err != nil || out.req.Status != model.ApprovalStatusExecuting || out.req.RequestID == "" {
			t.Errorf("并发受理失败：%+v，%v", out.req, out.err)
			continue
		}
		if id != "" && out.req.RequestID != id {
			t.Errorf("并发重放产生第二张票据：%s / %s", out.req.RequestID, id)
		}
		id = out.req.RequestID
	}
	if t.Failed() {
		t.FailNow()
	}
	if _, err := svc.Request(op, map[string]any{"id": 43}, p, "mcp"); !errors.Is(err, apperr.ErrIdempotencyKeyReused) {
		t.Fatalf("同键异载荷应冲突：%v", err)
	}
	select {
	case <-svc.WorkerWake():
	default:
		t.Fatal("新单提交后应唤醒原执行器")
	}
	if *calls != 0 {
		t.Fatal("请求链不能直接执行领域动作")
	}
	var audits []model.AuditLog
	if err := db.Where("target_ref = ?", id).Order("id").Find(&audits).Error; err != nil || len(audits) != 2 ||
		audits[0].Action != model.ActionApprovalRequest || audits[1].Action != "approval.development.accept" ||
		audits[1].Operator != p.AuditRef() || !strings.Contains(audits[1].Detail, "trace-dev") || !strings.Contains(audits[1].Detail, op.Kind) {
		t.Fatalf("仅应有原主体的申请及开发策略审计：%+v，%v", audits, err)
	}
	if n, err := NewApprovalWorker(svc).RunOnce(); err != nil || n != 1 || *calls != 1 {
		t.Fatalf("仅应执行一次：%d，%d，%v", n, *calls, err)
	}
	replay, err := svc.Request(op, map[string]any{"id": 42}, p, "mcp")
	if err != nil || replay.RequestID != id || replay.Status != model.ApprovalStatusSucceeded || replay.ApprovedBy != nil || replay.ApprovedAt != nil || replay.DeciderType != "mcp_development" {
		t.Fatalf("重放须返回原结果，不能伪造批准：%+v，%v", replay, err)
	}
	select {
	case <-svc.WorkerWake():
		t.Fatal("重放不得再次唤醒执行器")
	default:
	}
}

func TestMCPDevelopmentPreservesOrdinaryApprovals(t *testing.T) {
	svc, db, p, calls := developmentApprovalFixture(t)
	if p.HasCapability(auth.CapabilityApprovalDecide) {
		t.Fatal("开发免审不授予审批决定能力")
	}
	op := approvalOp("dev-ordinary")
	for _, ordinary := range []auth.Principal{auth.HumanPrincipal("alice"), auth.APIKeyPrincipal("key", "测试", "full", ""), auth.MCPPrincipal(p.ID, "非工具调用", p.Role)} {
		old, err := svc.Request(op, nil, ordinary, "mcp")
		if err != nil || old.Status != model.ApprovalStatusPending {
			t.Fatalf("非工具调用不能靠地址或角色免审：%+v，%v", old, err)
		}
	}
	replay, err := svc.Request(op, nil, p, "mcp")
	if err != nil || replay.Status != model.ApprovalStatusPending || replay.DeciderType != "" {
		t.Fatalf("旧申请不能补标免审：%+v，%v", replay, err)
	}
	if _, err := svc.Approve(replay.RequestID, p, "mcp"); !errors.Is(err, apperr.ErrMachinePrincipalCannotDecide) {
		t.Fatalf("机器不得审批旧申请：%v", err)
	}
	if _, err := svc.Reject(replay.RequestID, p, "mcp", "拒绝"); !errors.Is(err, apperr.ErrMachinePrincipalCannotDecide) {
		t.Fatalf("机器不得拒绝旧申请：%v", err)
	}
	if _, err := svc.Approve(replay.RequestID, auth.HumanPrincipal("alice"), ""); err != nil {
		t.Fatal(err)
	}
	if n, err := NewApprovalWorker(svc).RunOnce(); n != 1 || err != nil || *calls != 1 {
		t.Fatalf("人工决定仍可执行：%d，%v", n, err)
	}
	var devResults int64
	if err := db.Model(&model.AuditLog{}).Where("action = ?", "approval.development.result").Count(&devResults).Error; err != nil || devResults != 0 {
		t.Fatalf("人工决定不得写开发策略结果：%d，%v", devResults, err)
	}
	observer := auth.MCPPrincipal("viewer", "只读客户端", model.MCPClientProfileObserver)
	if _, err := svc.Request(op, nil, observer.WithMCPTool(op.Kind, strings.Repeat("b", 64), ""), "mcp"); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("观察者不能申请：%v", err)
	}
	op.IdempotencyKey = "dev-other-operation"
	if _, err := svc.Request(op, nil, p.WithMCPTool(authz.OperationMessagePayloadRead, strings.Repeat("a", 64), ""), "mcp"); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("实际操作与工具登记不一致应拒绝：%v", err)
	}
}

func TestMCPDevelopmentRollback(t *testing.T) {
	for _, stage := range []string{"准备", "领域钩子", "策略审计"} {
		t.Run(stage, func(t *testing.T) {
			svc, db, p, _ := developmentApprovalFixture(t)
			grants := NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db))
			adapter := sensitiveAccessRequestHookAdapter{grants: grants}
			if stage == "准备" {
				adapter.fail = apperr.ErrInvalidParam
			}
			svc.registry.Register(authz.OperationMessagePayloadRead, adapter)
			if stage == "策略审计" {
				if err := db.Exec(`CREATE TRIGGER reject_dev BEFORE INSERT ON audit_log WHEN NEW.action = 'approval.development.accept' BEGIN SELECT RAISE(ABORT, '策略审计失败'); END`).Error; err != nil {
					t.Fatal(err)
				}
			}
			op := approvalOp("dev-rollback")
			op.Kind = authz.OperationMessagePayloadRead
			p = p.WithMCPTool(op.Kind, strings.Repeat("b", 64), "")
			_, err := svc.request(op, nil, p, "mcp", func(_ *gorm.DB, req authz.ApprovalRequest) error {
				if req.Status != model.ApprovalStatusPending {
					t.Fatalf("领域准备须先于策略受理：%s", req.Status)
				}
				if stage == "领域钩子" {
					return apperr.ErrInvalidParam
				}
				return nil
			})
			if err == nil {
				t.Fatal("失败应整体回滚")
			}
			for _, row := range []any{&model.ApprovalRequest{}, &model.AuditLog{}, &model.SensitiveAccessGrant{}} {
				var n int64
				if err := db.Model(row).Count(&n).Error; err != nil || n != 0 {
					t.Fatalf("%T 不应残留数据：%d，%v", row, n, err)
				}
			}
			select {
			case <-svc.WorkerWake():
				t.Fatal("回滚后不可唤醒执行器")
			default:
			}
		})
	}
}

func assertDevelopmentResultAudit(t *testing.T, db *gorm.DB, req model.ApprovalRequest) {
	t.Helper()
	var rows []model.AuditLog
	if err := db.Where("target_ref = ? AND action = ?", req.RequestID, "approval.development.result").Find(&rows).Error; err != nil || len(rows) != 1 {
		t.Fatalf("开发单应只有一次策略结果审计：%d，%v", len(rows), err)
	}
	want := model.ResultOK
	if req.Status == model.ApprovalStatusFailed {
		want = model.ResultFail
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(rows[0].Detail), &detail); err != nil || rows[0].Result != want || rows[0].Operator != req.RequestedBy ||
		detail["executionPolicy"] != model.ApprovalPolicyMCPDevelopment || detail["requestId"] != req.RequestID || detail["operationKey"] != req.OperationKey || detail["status"] != req.Status ||
		(req.Status == model.ApprovalStatusFailed && detail["failureSummary"] != req.FailureSummary) || detail["resultRef"] != nil {
		t.Fatalf("策略结果与终态不一致或暴露回执内容：%+v，%v", rows[0], err)
	}
}

func TestMCPDevelopmentResultAuditSharesTerminalCAS(t *testing.T) {
	for _, mode := range []string{"已提交领域回执", "策略关闭"} {
		t.Run(mode, func(t *testing.T) {
			svc, db, p, calls := developmentApprovalFixture(t)
			req, err := svc.Request(approvalOp("dev-outcome"), nil, p, "mcp")
			if err != nil {
				t.Fatal(err)
			}
			if mode == "已提交领域回执" {
				receipt := newApprovalReceipt(&req)
				receipt.ResultRef = "仅限原领域的授权引用"
				if err := db.Create(receipt).Error; err != nil {
					t.Fatal(err)
				}
			}
			svc.registry.SetMCPDevelopmentPolicy(nil)
			if err := db.Exec(`CREATE TRIGGER reject_result BEFORE INSERT ON audit_log WHEN NEW.action = 'approval.development.result' BEGIN SELECT RAISE(ABORT, '策略结果审计失败'); END`).Error; err != nil {
				t.Fatal(err)
			}
			worker := NewApprovalWorker(svc)
			if _, err := worker.RunOnce(); err == nil {
				t.Fatal("结果审计失败不能提交终态")
			}
			unfinished, err := svc.Detail(req.RequestID, p)
			if err != nil || unfinished.Status != model.ApprovalStatusExecuting || unfinished.FinishedAt != nil {
				t.Fatalf("失败的结果审计应回滚终态：%+v，%v", unfinished, err)
			}
			if err := db.Exec("DROP TRIGGER reject_result").Error; err != nil {
				t.Fatal(err)
			}
			worker.now = func() time.Time { return time.Now().Add(2 * approvalWorkerLease) }
			if n, err := worker.RunOnce(); n != 1 || err != nil || *calls != 0 {
				t.Fatalf("租约恢复只能收敛终态：%d，%d，%v", n, *calls, err)
			}
			if n, err := worker.RunOnce(); n != 0 || err != nil {
				t.Fatalf("重复轮询不得重复记结果：%d，%v", n, err)
			}
			final, err := svc.Detail(req.RequestID, p)
			if err != nil || (mode == "已提交领域回执" && final.Status != model.ApprovalStatusSucceeded) || (mode == "策略关闭" && final.Status != model.ApprovalStatusFailed) {
				t.Fatalf("重启收敛终态错误：%+v，%v", final, err)
			}
			assertDevelopmentResultAudit(t, db, final)
		})
	}
}

func TestMCPDevelopmentRestartChecksPolicy(t *testing.T) {
	for _, mode := range []string{"延续", "关闭", "生产", "已有回执", "领域关闭", "客户端吊销", "策略替换", "目标漂移", "主体替换"} {
		t.Run(mode, func(t *testing.T) {
			svc, db, p, calls := developmentApprovalFixture(t)
			req, err := svc.Request(approvalOp("dev-restart"), nil, p, "mcp")
			if err != nil || req.Status != model.ApprovalStatusExecuting {
				t.Fatalf("受理失败：%+v，%v", req, err)
			}
			registry := authz.NewApprovalRegistry()
			registry.RegisterWithFeatureGate(req.OperationKey, authz.FeatureConfigDelivery, authz.TransactionalAdapterFunc(func(_ *gorm.DB, r authz.ApprovalRequest, _ authz.Permit) (func(), error) {
				*calls++
				if r.Actor != p.AuditRef() {
					t.Fatalf("领域执行须保留发起主体：%q", r.Actor)
				}
				return nil, nil
			}))
			if mode != "关闭" && mode != "已有回执" {
				registry.SetMCPDevelopmentPolicy(func(kind string) bool { return kind == req.OperationKey })
			}
			switch mode {
			case "生产":
				auth.SetMCPProductionMode(true)
				t.Cleanup(func() { auth.SetMCPProductionMode(false) })
			case "已有回执":
				err = db.Create(newApprovalReceipt(&req)).Error
			case "领域关闭":
				registry.SetFeatureGateEnabled(authz.FeatureConfigDelivery, false)
			case "客户端吊销":
				err = db.Model(&model.MCPOAuthClient{}).Where("client_id = ?", p.ID).Update("status", model.MCPClientStatusRevoked).Error
			case "策略替换":
				err = db.Model(&req).Update("decider_id", "other-policy").Error
			case "目标漂移":
				err = db.Model(&req).Update("resource_id", "43").Error
			case "主体替换":
				err = db.Model(&req).Update("requester_type", auth.PrincipalKindAPIKey).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			restarted := NewApprovalService(db, svc.repo, svc.audit, registry)
			if n, err := NewApprovalWorker(restarted).RunOnce(); n != 1 || err != nil {
				t.Fatalf("重启应收敛一张票：%d，%v", n, err)
			}
			after, err := restarted.Detail(req.RequestID, auth.HumanPrincipal("alice"))
			wantCalls, wantStatus := 0, model.ApprovalStatusFailed
			switch mode {
			case "延续":
				wantCalls, wantStatus = 1, model.ApprovalStatusSucceeded
			case "已有回执":
				wantStatus = model.ApprovalStatusSucceeded
			}
			if err != nil || *calls != wantCalls || after.Status != wantStatus || (wantStatus == model.ApprovalStatusFailed && after.FailureSummary == "") {
				t.Fatalf("复核与回执恢复结果错误：调用 %d 次，%+v，%v", *calls, after, err)
			}
			assertDevelopmentResultAudit(t, db, after)
			if mode == "关闭" && !strings.Contains(after.FailureSummary, "开发") {
				t.Fatalf("须明确说明关闭原因：%s", after.FailureSummary)
			}
		})
	}
}
