package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// 过期审批迁移的固定节律与批量（走常量、不散落硬编码；属控制面内部 hygiene，非运维调优旋钮，
// 与命令清理器 / 受管任务清理器同源理由不引入新 env / yaml 配置项以免与受保护的 .env.example 漂移）。
const (
	// 扫描间隔：过期精度要求低，但 1 分钟让管理台与 MCP 侧的审批状态足够新。
	approvalExpireSweepInterval = time.Minute
	// 单轮批量上限：遏制异常积压时一轮把库打满长事务；多于上限的部分下一轮继续。
	approvalExpireSweepBatchSize = 200
	// 迁移动作的执行者标识（审计 operator / 终态回调 actor）：后台 hygiene，无人工主体。
	approvalExpireSweeperActor = "system:approval-expire-sweeper"
)

// approvalPendingExpirer 是清理器对审批服务的窄依赖（由 ApprovalService 实现），便于以测试替身验证调用。
type approvalPendingExpirer interface {
	ExpireStalePending(before time.Time, batchSize int) (int64, error)
}

// ApprovalExpireSweeper 是过期审批迁移清理器（单后台 goroutine）：周期把 expires_at 已过仍 pending 的
// 审批迁移为 expired。迁移走与人工决策惰性过期完全相同的事务路径（CAS + 终态回调 + 审计），
// 不旁路领域收敛；启动时先立即扫一轮，避免重启后遗留行要等满一个间隔。
// 结构参照 CommandSweeper / ReverseFetchTaskSweeper。
type ApprovalExpireSweeper struct {
	svc       approvalPendingExpirer
	interval  time.Duration
	batchSize int
}

// NewApprovalExpireSweeper 构造清理器（用内置固定节律与批量）。
func NewApprovalExpireSweeper(svc approvalPendingExpirer) *ApprovalExpireSweeper {
	return &ApprovalExpireSweeper{svc: svc, interval: approvalExpireSweepInterval, batchSize: approvalExpireSweepBatchSize}
}

// Run 启动清理循环，直到 ctx 取消（随进程关停退出）。
func (s *ApprovalExpireSweeper) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	slog.Info("过期审批迁移清理已启动", "扫描间隔", s.interval.String(), "单轮批量上限", s.batchSize)
	s.sweepOnce(time.Now().UTC())
	for {
		select {
		case <-ctx.Done():
			slog.Info("过期审批迁移清理已停止")
			return
		case now := <-ticker.C:
			s.sweepOnce(now.UTC())
		}
	}
}

// sweepOnce 执行一轮清理：把 expires_at 早于 now 仍处 pending 的审批迁移为 expired。
func (s *ApprovalExpireSweeper) sweepOnce(now time.Time) {
	n, err := s.svc.ExpireStalePending(now, s.batchSize)
	if err != nil {
		slog.Error("过期审批迁移清理失败", "错误", err)
		return
	}
	if n > 0 {
		slog.Info("过期审批迁移清理完成", "过期条数", n)
	}
}

// errApprovalExpireRace 表示本行在迁移期间被并发决策 / 撤回 / 清理器另一路抢先收敛，CAS 落空。
// 该行的目标终态已由对方完成（或正在同事务内完成），本路按未迁移跳过，不算错误。
var errApprovalExpireRace = errors.New("审批行被并发收敛")

// ExpireStalePending 把 expires_at 早于 before 的 pending 审批批量迁移为 expired（每行独立事务，
// 与 expirePending 完全同路：CAS 写 expired + finished_at + version++、completeTerminalInTx 领域终态回调、写审计）。
// 返回实际迁移条数；遇到非竞态错误提前中止本轮并透传错误（剩余行下一轮继续），竞态行静默跳过。
// 与决策路径并发时 CAS 天然互斥：同一行只会被其中一方成功收敛，绝不重复迁移。
func (s *ApprovalService) ExpireStalePending(before time.Time, batchSize int) (int64, error) {
	if batchSize <= 0 {
		batchSize = approvalExpireSweepBatchSize
	}
	var ids []uint
	if err := s.db.Model(&model.ApprovalRequest{}).
		Where("status = ? AND expires_at IS NOT NULL AND expires_at < ?", model.ApprovalStatusPending, before.UTC()).
		Order("id ASC").Limit(batchSize).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	var migrated int64
	for _, id := range ids {
		migratedRow, notified, err := s.expireStalePendingOne(id)
		// 通知变更帧只在该行事务提交成功后发布（逐行独立事务，逐行提交后逐行发布）。
		if notified {
			s.notifications.PublishChanged()
		}
		if migratedRow {
			migrated++
			continue
		}
		if err == nil || errors.Is(err, errApprovalExpireRace) {
			continue
		}
		return migrated, err
	}
	return migrated, nil
}

// expireStalePendingOne 在独立事务内迁移单条过期 pending 审批。
// 事务内按 id 重读最新行再决策：查询快照与提交之间存在窗口，重读能过滤掉大部分已被并发收敛的行，
// 其余漏网者由 CAS 兜底；任一环节发现行已不在「可迁移的 pending」态即视为竞态而非失败。
// 返回 notified 表示本行事务是否已提交且写入了 approval.expired 通知（供调用方提交后发布变更帧）。
func (s *ApprovalService) expireStalePendingOne(id uint) (migrated bool, notified bool, err error) {
	emitted := false
	err = s.db.Transaction(func(tx *gorm.DB) error {
		req, err := s.repo.WithTx(tx).FindByID(id)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if req == nil || req.Status != model.ApprovalStatusPending || req.ExpiresAt == nil || !now.After(*req.ExpiresAt) {
			// 行不存在 / 已被并发收敛 / 未过期：不需要迁移。
			return errApprovalExpireRace
		}
		rowEmitted, err := s.expirePending(tx, req, approvalExpireSweeperActor)
		if err != nil {
			if errors.Is(err, apperr.ErrIllegalState) {
				// CAS 落空：并发方已抢先收敛该行。
				return errApprovalExpireRace
			}
			return err
		}
		emitted = rowEmitted
		return s.audit.WithTx(tx).Create(approvalExpireAudit(req))
	})
	if err != nil {
		return false, false, err
	}
	// 事务已提交：迁移成立；notified 按事务内通知是否真实写入回报。
	return true, emitted, nil
}

// approvalExpireAudit 构造过期迁移审计：detail 注明 sweeper 来源与该行的 expiresAt（不含载荷）。
func approvalExpireAudit(req *model.ApprovalRequest) *model.AuditLog {
	detail := map[string]any{
		"requestId": req.RequestID, "id": req.ID, "operationKey": req.OperationKey,
		"resourceType": req.ResourceType, "resourceId": req.ResourceID,
		"source": "approval-expire-sweeper",
	}
	if req.ExpiresAt != nil {
		detail["expiresAt"] = req.ExpiresAt.UTC().Format(time.RFC3339)
	}
	raw, _ := json.Marshal(detail)
	return &model.AuditLog{
		Operator: approvalExpireSweeperActor, Action: model.ActionApprovalExpire,
		TargetType: model.TargetTypeApprovalRequest, TargetRef: req.RequestID,
		Detail: string(raw), Result: model.ResultOK,
	}
}
