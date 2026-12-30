package service

import (
	"context"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
)

// ServingCommand 由已验证的管理密钥发起。操作归属取自主体，不能通过请求体指定。
type ServingCommand struct {
	Namespace     string `json:"namespace"`
	ServerID      string `json:"serverId"`
	OperationID   string `json:"operationId"`
	ExpectedRunID string `json:"expectedRunId"`
	Reason        string `json:"reason"`
}

func (p ServingCommand) valid() bool {
	return validServingTarget(p.Namespace, p.ServerID) && validUUID(p.OperationID) && validUUID(p.ExpectedRunID) &&
		strings.TrimSpace(p.Reason) != "" && len(p.Reason) <= 512
}

// ChangeDrain 改动同一份 V2 排空事实，已提交的控制意图只有同一操作和主体可以解除。
func (s *ServingService) ChangeDrain(ctx context.Context, p ServingCommand, resume bool, owner, clientIP string) (ServingStatus, error) {
	if !p.valid() || owner == "" {
		return ServingStatus{}, apperr.ErrInvalidParam
	}
	db := s.db.WithContext(ctx)
	target, err := repository.NewServingRepository(db).Target(p.Namespace, p.ServerID, false)
	if err != nil {
		return ServingStatus{}, err
	}
	if target == nil {
		return ServingStatus{}, apperr.ErrInstanceNotFound
	}
	slot := s.slot(servingKey{target.NamespaceID, target.ServerID})
	if slot == nil || !slot.writing.CompareAndSwap(false, true) {
		return ServingStatus{}, errServingConflict
	}
	defer slot.writing.Store(false)
	var changed bool
	err = db.Transaction(func(tx *gorm.DB) error {
		repo := repository.NewServingRepository(tx)
		current, e := repo.Target(p.Namespace, p.ServerID, true)
		if e != nil {
			return e
		}
		if current == nil || current.ServerPK != target.ServerPK {
			return errServingConflict
		}
		manual, e := repository.NewServerDrainRepository(tx).FindByServer(p.Namespace, p.ServerID)
		if e != nil {
			return e
		}
		if manual != nil || (current.Draining && current.ServingOperationID == "") {
			return errServingConflict
		}
		op, e := repo.Operation(p.OperationID)
		if e != nil {
			return e
		}
		before := s.snapshot(current, op)
		if !before.Fresh || before.RunID != p.ExpectedRunID {
			return errServingConflict
		}
		changed, e = changeServingOperation(repo, p, before, resume, owner, op, current.ServerPK, s.now().UnixMilli())
		if e != nil || !changed {
			return e
		}
		return createAudit(tx, model.AuditLog{
			NamespaceCode: p.Namespace, Operator: owner, Action: model.ActionServerSetDraining, TargetType: model.TargetTypeServer,
			TargetRef: strconv.FormatUint(uint64(current.ServerPK), 10), ClientIP: clientIP, Result: model.ResultOK,
			Detail: auditJSON(map[string]any{"namespace": p.Namespace, "serverId": p.ServerID, "operationId": p.OperationID,
				"runId": p.ExpectedRunID, "draining": !resume, "reason": p.Reason}),
		})
	})
	if err != nil {
		return ServingStatus{}, err
	}
	if frame := slot.frame.Load(); changed && frame != nil {
		// 新意图必须由下一帧确认，旧报告即使恰好携带同一操作号，也不能证明新的关门或开门。
		next := *frame
		next.draining = true
		next.acknowledged = ""
		slot.frame.CompareAndSwap(frame, &next)
	}
	return s.Status(ctx, p.Namespace, p.ServerID)
}

func changeServingOperation(repo *repository.ServingRepository, p ServingCommand, before ServingStatus, resume bool, owner string,
	op *model.ServingOperation, serverPK uint, started int64) (bool, error) {
	if op != nil && (op.Owner != owner || op.ServerPK != serverPK) {
		return false, errServingConflict
	}
	if resume {
		if op == nil {
			return false, errServingConflict
		}
		if op.ResumedRunID == p.ExpectedRunID && !before.Draining && before.OperationID == "" {
			return false, nil
		}
		// 原进程可以取消尚未完成的排空。换代后的进程需先以关门状态证明业务可用。
		if op.ResumedRunID != "" || !before.Draining || before.OperationID != p.OperationID ||
			(op.RequestRunID != p.ExpectedRunID && !before.SafeToStop) {
			return false, errServingConflict
		}
		op.ResumedRunID = p.ExpectedRunID
		return storeServingOperation(repo, op, true)
	}
	if op != nil {
		if before.Draining && before.OperationID == p.OperationID && op.ResumedRunID == "" && op.RequestRunID == p.ExpectedRunID {
			return false, nil
		}
		return false, errServingConflict
	}
	if before.Draining || before.OperationID != "" || before.State != servingOpen {
		return false, errServingConflict
	}
	op = &model.ServingOperation{OperationID: p.OperationID, ServerPK: serverPK, Owner: owner, RequestRunID: p.ExpectedRunID, StartedAtMs: started}
	return storeServingOperation(repo, op, false)
}

func storeServingOperation(repo *repository.ServingRepository, op *model.ServingOperation, resume bool) (bool, error) {
	changed, err := repo.SetOwnedDrain(op, resume)
	if err == nil && !changed {
		return false, errServingConflict
	}
	return changed, err
}
