package repository

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// ServingRepository 只读目标的当前绑定，不把管理请求自报的身份作为事实。
type ServingRepository struct{ db *gorm.DB }

func NewServingRepository(db *gorm.DB) *ServingRepository { return &ServingRepository{db: db} }

// Enrolled 只恢复已接入节点的键，首次有效上报之前不允许这些节点接流。
func (r *ServingRepository) Enrolled() ([]model.ServingFence, error) {
	var rows []model.ServingFence
	err := r.db.Select("namespace_id", "server_id").Find(&rows).Error
	return rows, err
}

// ServingTarget 是管理操作和上报入口用的权威投影。失效身份不加入目标记录。
type ServingTarget struct {
	ServerPK           uint
	NamespaceID        uint
	Namespace          string
	ServerID           string
	Draining           bool
	ServingOperationID string
	IdentityID         string
	BootID             string
}

func (r *ServingRepository) Target(namespace, serverID string, lock bool) (*ServingTarget, error) {
	q := r.db.Table("server AS s").
		Select("s.id AS server_pk, s.namespace_id, n.code AS namespace, s.server_id, s.draining, s.serving_operation_id, a.identity_id, a.boot_id").
		Joins("JOIN namespace AS n ON s.namespace_id=n.id AND n.lifecycle=?", model.NamespaceLifecycleActive).
		Joins("LEFT JOIN agent_identity AS a ON a.namespace_id=s.namespace_id AND a.server_id=s.server_id AND a.status=? AND a.kind=s.kind AND a.asset_binding_closed_at IS NULL", model.AgentIdentityStatusActive).
		Where("n.code=? AND s.server_id=? AND s.kind=? AND s.lifecycle=?", namespace, serverID, model.ServerKindBackend, model.ServerLifecycleActive)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "s"}})
	}
	var rows []ServingTarget
	if err := q.Limit(2).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].Namespace != namespace || rows[0].ServerID != serverID {
		return nil, nil
	}
	return &rows[0], nil
}

// Advance 只接收本进程的递增序号。换绑或新进程也必须使用新的运行代。
func (r *ServingRepository) Advance(next model.ServingFence) (bool, error) {
	var previous model.ServingFence
	key := r.db.Where("namespace_id=? AND server_id=?", next.NamespaceID, next.ServerID)
	err := key.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&previous).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		result := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&next)
		return result.RowsAffected == 1, result.Error
	}
	if err != nil {
		return false, err
	}
	sameBoot := previous.BootID == next.BootID && previous.IdentityID == next.IdentityID
	if sameBoot != (previous.RunID == next.RunID) || (sameBoot && next.Sequence <= previous.Sequence) {
		return false, nil
	}
	out := r.db.Model(&previous).Where("run_id=? AND sequence=?", previous.RunID, previous.Sequence).
		Updates(map[string]any{"run_id": next.RunID, "sequence": next.Sequence, "identity_id": next.IdentityID, "boot_id": next.BootID})
	return out.RowsAffected == 1, out.Error
}

func (r *ServingRepository) Operation(id string) (*model.ServingOperation, error) {
	var row model.ServingOperation
	err := r.db.Where("operation_id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

// SetOwnedDrain 同时改动 V2 排空标记与归属。条件更新避免并发覆盖人工维护。
func (r *ServingRepository) SetOwnedDrain(op *model.ServingOperation, resume bool) (bool, error) {
	current, next := "", op.OperationID
	if resume {
		current, next = next, current
		out := r.db.Model(op).Where("resumed_run_id = ''").Update("resumed_run_id", op.ResumedRunID)
		if out.Error != nil || out.RowsAffected != 1 {
			return false, out.Error
		}
	} else {
		out := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(op)
		if out.Error != nil || out.RowsAffected != 1 {
			return false, out.Error
		}
	}
	out := r.db.Model(&model.Server{}).
		Where("id=? AND lifecycle=? AND draining=? AND serving_operation_id=?", op.ServerPK, model.ServerLifecycleActive, resume, current).
		Updates(map[string]any{"draining": !resume, "serving_operation_id": next})
	return out.RowsAffected == 1, out.Error
}
