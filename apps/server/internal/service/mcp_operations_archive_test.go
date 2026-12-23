package service

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

func approvedMCPArchiveRetry(t *testing.T) (*ArchiveService, *ApprovalService, *model.ArchiveJob, string) {
	t.Helper()
	svc, db, _ := newArchiveTestService(t)
	registry := authz.NewApprovalRegistry()
	RegisterMCPArchiveApproval(registry, svc)
	approval := NewApprovalService(db, repository.NewApprovalRequestRepository(db), svc.auditRepo, registry)
	p := auth.MCPPrincipal("archive-caller", "归档", model.MCPClientProfileAutomation)
	actor := auth.HumanPrincipal("admin")
	job := &model.ArchiveJob{Status: model.ArchiveJobFailed, Domains: `["metric_sample"]`, Mode: model.ArchiveModeDryRun, Cutoffs: `{}`, Operator: "admin"}
	if err := svc.repo.CreateJob(job); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RequestMCPArchiveRetry(approval, job.ID, "重试", "forbidden", actor); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("普通主体不可经此入口申请：%v", err)
	}
	req, err := svc.RequestMCPArchiveRetry(approval, job.ID, "确认重试", "retry-1", p)
	if err != nil || req.Status != model.ApprovalStatusPending {
		t.Fatalf("应仅建申请：状态=%s，错误=%v", req.Status, err)
	}
	replay, err := svc.RequestMCPArchiveRetry(approval, job.ID, "确认重试", "retry-1", p)
	if err != nil || replay.RequestID != req.RequestID {
		t.Fatalf("幂等重放不应产生新单：%v", err)
	}
	if len(svc.wakeCh) != 0 || archiveAuditCount(t, db, model.ActionArchiveJobRetry) != 0 {
		t.Fatal("未批准请求不得唤醒或重试归档任务")
	}
	if _, err := approval.Approve(req.RequestID, actor, "test"); err != nil {
		t.Fatal(err)
	}
	return svc, approval, job, req.RequestID
}

// 只在审批、作业、审计和回执全部提交后才唤醒归档器。
func TestMCPOperationsArchiveRetryTransaction(t *testing.T) {
	for _, mode := range []string{"正常", "目标漂移", "检查点漂移", "并发任务", "回执失败"} {
		t.Run(mode, func(t *testing.T) {
			svc, approval, job, id := approvedMCPArchiveRetry(t)
			db := svc.hotDB
			switch mode {
			case "目标漂移":
				if err := db.Model(job).Update("mode", model.ArchiveModeExecute).Error; err != nil {
					t.Fatal(err)
				}
			case "检查点漂移":
				if err := svc.repo.CreateItems([]model.ArchiveJobItem{{JobID: job.ID, Phase: model.ArchiveItemFailed, Cursor: "changed"}}); err != nil {
					t.Fatal(err)
				}
			case "并发任务":
				if err := svc.repo.CreateJob(&model.ArchiveJob{Status: model.ArchiveJobRunning, Mode: model.ArchiveModeDryRun}); err != nil {
					t.Fatal(err)
				}
			case "回执失败":
				if err := db.Callback().Create().Before("gorm:create").Register("test:archive-receipt", func(tx *gorm.DB) {
					if tx.Statement.Table == (model.ApprovalExecutionReceipt{}).TableName() {
						_ = tx.AddError(errors.New("测试回执失败"))
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
			if n, err := NewApprovalWorker(approval).RunOnce(context.Background()); n != 1 || err != nil {
				t.Fatalf("审批执行器未收敛：%d，%v", n, err)
			}
			detail, err := approval.Detail(id, auth.HumanPrincipal("admin"))
			if err != nil {
				t.Fatal(err)
			}
			stored, err := svc.repo.GetJob(job.ID)
			if err != nil {
				t.Fatal(err)
			}
			audits := archiveAuditCount(t, db, model.ActionArchiveJobRetry)
			if mode == "正常" {
				if detail.Status != model.ApprovalStatusSucceeded || detail.ResultRef == "" || stored.Status != model.ArchiveJobRunning || audits != 1 || len(svc.wakeCh) != 1 {
					t.Fatalf("审批通过后才可恢复原任务：%s，%s，%s，审计=%d", detail.Status, detail.FailureSummary, stored.Status, audits)
				}
			} else if detail.Status != model.ApprovalStatusFailed || stored.Status != model.ArchiveJobFailed || audits != 0 || len(svc.wakeCh) != 0 {
				t.Fatalf("失败须整体回滚并且不唤醒：%s，%s，审计=%d", detail.Status, stored.Status, audits)
			}
		})
	}
}

// 单连接下让已批准的恢复和新建任务同时竞争，不能互等，也不能出现两个活跃任务。
func TestMCPOperationsArchiveRetryConcurrentCreate(t *testing.T) {
	svc, approval, _, _ := approvedMCPArchiveRetry(t)
	start := make(chan struct{})
	done := make(chan error, 2)
	go func() {
		<-start
		_, err := NewApprovalWorker(approval).RunOnce(context.Background())
		done <- err
	}()
	go func() {
		<-start
		_, err := svc.CreateJob(model.ArchiveModeDryRun, []string{"metric_sample"}, "operator")
		done <- err
	}()
	close(start)
	for range 2 {
		if err := <-done; err != nil && !errors.Is(err, apperr.ErrArchiveJobRunning) {
			t.Fatal(err)
		}
	}
	var active int64
	err := svc.hotDB.Model(&model.ArchiveJob{}).Where("status IN ?", []string{model.ArchiveJobPending, model.ArchiveJobRunning}).Count(&active).Error
	if err != nil || active != 1 || archiveAuditCount(t, svc.hotDB, model.ActionArchiveJobCreate)+archiveAuditCount(t, svc.hotDB, model.ActionArchiveJobRetry) != 1 {
		t.Fatalf("并发创建和恢复只能提交一次：活动作业=%d，错误=%v", active, err)
	}
}
