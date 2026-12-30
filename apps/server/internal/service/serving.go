package service

import (
	"context"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
)

const (
	servingTTL      = 10 * time.Second
	servingUnknown  = "UNKNOWN"
	servingWarming  = "WARMING"
	servingOpen     = "SERVING"
	servingDraining = "DRAINING"
	servingDrained  = "DRAINED"
)

var errServingConflict = apperr.New(http.StatusConflict, "SERVING_CONFLICT", "节点身份、采样顺序或排空所有权已变化，请重新读取")

// ServingReport 的运行代由本进程随机生成，不能替代身份认证。计数 -1 表示未知。
type ServingReport struct {
	RunID            string `json:"runId"`
	Sequence         uint64 `json:"sequence"`
	OperationID      string `json:"operationId"`
	Ready            bool   `json:"ready"`
	AdmissionsClosed bool   `json:"admissionsClosed"`
	Players          int    `json:"players"`
	ActiveRooms      int    `json:"activeRooms"`
	Reservations     int    `json:"reservations"`
	PendingWrites    int    `json:"pendingWrites"`
}

// ServingReply 回带本帧标识及当前控制面意图。空操作号的排空属于人工维护。
type ServingReply struct {
	RunID       string `json:"runId"`
	Sequence    uint64 `json:"sequence"`
	Draining    bool   `json:"draining"`
	OperationID string `json:"operationId"`
}

// ServingStatus 的操作号始终取自控制面，安全停服须另外验证本代的关门回执。
type ServingStatus struct {
	ServingReport
	Namespace    string `json:"namespace"`
	NamespaceID  uint   `json:"namespaceId"`
	ServerID     string `json:"serverId"`
	State        string `json:"state"`
	Draining     bool   `json:"draining"`
	Fresh        bool   `json:"fresh"`
	SafeToStop   bool   `json:"safeToStop"`
	ObservedAtMs int64  `json:"observedAtMs"`
}

type servingKey struct {
	namespaceID uint
	serverID    string
}

type servingFrame struct {
	report     ServingReport
	attachment uint64
	observed   time.Time
	namespace  string
	draining   bool
	// 只有在排空指令已提交后收到的目标操作号，才能作为本次停服回执。
	acknowledged string
}

type servingSlot struct {
	// 同一目标只允许一个写请求在途。并发写入要求重试，调度和查询不等待数据库。
	writing atomic.Bool
	frame   atomic.Pointer[servingFrame]
}

// ServingService 的业务事实只存在本进程。数据库保存接入、排空所有权和拒绝旧帧的游标。
type ServingService struct {
	db       *gorm.DB
	registry *runtime.Registry
	slots    sync.Map // 按空间和服务器名定位，只有接入过的节点才有槽位。
	now      func() time.Time
}

func NewServingService(db *gorm.DB, registry *runtime.Registry) (*ServingService, error) {
	rows, err := repository.NewServingRepository(db).Enrolled()
	if err != nil {
		return nil, err
	}
	s := &ServingService{db: db, registry: registry, now: time.Now}
	for i := range rows {
		s.slots.Store(servingKey{rows[i].NamespaceID, rows[i].ServerID}, &servingSlot{})
	}
	return s, nil
}

func (s *ServingService) slot(key servingKey) *servingSlot {
	value, _ := s.slots.Load(key)
	slot, _ := value.(*servingSlot)
	return slot
}

func (r ServingReport) valid() bool {
	return validUUID(r.RunID) && r.Sequence > 0 && r.Sequence <= math.MaxInt64 &&
		(r.OperationID == "" || validUUID(r.OperationID)) &&
		r.Players >= -1 && r.ActiveRooms >= -1 && r.Reservations >= -1 && r.PendingWrites >= -1
}

func (r ServingReport) open() bool {
	return r.Ready && !r.AdmissionsClosed && r.OperationID == "" &&
		r.Players >= 0 && r.ActiveRooms >= 0 && r.Reservations >= 0 && r.PendingWrites >= 0
}

func (r ServingReport) empty() bool {
	return r.Ready && r.AdmissionsClosed && r.Players == 0 && r.ActiveRooms == 0 && r.Reservations == 0 && r.PendingWrites == 0
}

// Invalidate 撤回同一挂载的内存回执。格式错误不能维持之前的可停结论，也不能解除排空。
func (s *ServingService) Invalidate(id agentauth.Identity, boot string) {
	slot := s.slot(servingKey{id.NamespaceID, id.ServerID})
	if slot == nil || boot == "" {
		return
	}
	live := s.registry.Get(id.Namespace, id.ServerID)
	frame := slot.frame.Load()
	if frame != nil && matchesAttachment(live, boot, id.IdentityID) && frame.attachment == live.AttachmentID {
		slot.frame.CompareAndSwap(frame, nil)
	}
}

// Report 先验证权威身份和实际挂载，再推进防重放游标。旧版本没有报告，不自动把它们纳入管理。
func (s *ServingService) Report(ctx context.Context, id agentauth.Identity, boot string, report ServingReport) (ServingReply, error) {
	if id.Kind != model.ServerKindBackend || id.IdentityID == "" || boot == "" {
		return ServingReply{}, apperr.ErrForbidden
	}
	if !report.valid() || report.RunID == boot || report.RunID == id.IdentityID {
		s.Invalidate(id, boot)
		return ServingReply{}, apperr.ErrInvalidParam
	}
	now := s.now()
	live := s.registry.Get(id.Namespace, id.ServerID)
	if !matchesAttachment(live, boot, id.IdentityID) {
		return ServingReply{}, apperr.ErrNotRegistered
	}
	key := servingKey{id.NamespaceID, id.ServerID}
	slot := s.slot(key)
	if slot == nil {
		effective, _ := s.slots.LoadOrStore(key, &servingSlot{})
		slot = effective.(*servingSlot)
	}
	if !slot.writing.CompareAndSwap(false, true) {
		return ServingReply{}, errServingConflict
	}
	defer slot.writing.Store(false)
	var target *repository.ServingTarget
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := repository.NewServingRepository(tx)
		row, err := repo.Target(id.Namespace, id.ServerID, true)
		if err != nil {
			return err
		}
		if row == nil || row.NamespaceID != id.NamespaceID || row.IdentityID != id.IdentityID || row.BootID != boot {
			return apperr.ErrAgentStaleReregister
		}
		accepted, err := repo.Advance(model.ServingFence{NamespaceID: id.NamespaceID, ServerID: id.ServerID,
			IdentityID: id.IdentityID, BootID: boot, RunID: report.RunID, Sequence: report.Sequence})
		if err != nil {
			return err
		}
		if !accepted {
			return errServingConflict
		}
		target = row
		return nil
	})
	if err != nil {
		return ServingReply{}, err
	}
	frame := &servingFrame{report: report, attachment: live.AttachmentID, observed: now, namespace: id.Namespace, draining: target.Draining}
	if report.OperationID == target.ServingOperationID {
		frame.acknowledged = target.ServingOperationID
	}
	slot.frame.Store(frame)
	return ServingReply{RunID: report.RunID, Sequence: report.Sequence, Draining: target.Draining, OperationID: target.ServingOperationID}, nil
}

func matchesAttachment(live *runtime.Instance, boot, identity string) bool {
	return live != nil && live.Role == "bukkit" && live.Status == runtime.StatusOnline && live.IdentityStatus != "mismatch" &&
		live.AttachmentID != 0 && live.AttachmentBoot == boot && live.AttachmentIdentity == identity
}

func (f *servingFrame) fresh(now time.Time, instance *runtime.Instance) bool {
	return f != nil && instance != nil && instance.Status == runtime.StatusOnline && instance.IdentityStatus != "mismatch" &&
		instance.AttachmentID == f.attachment && !f.observed.After(now) && now.Sub(f.observed) <= servingTTL
}

// AdmissionReason 是健康视图在读出时执行的内存准入检查。排空或过期无需等待下一轮健康计算。
func (s *ServingService) AdmissionReason(namespaceID uint, serverID string) string {
	slot := s.slot(servingKey{namespaceID, serverID})
	if slot == nil {
		return ""
	}
	f := slot.frame.Load()
	if f != nil && f.draining {
		return healthview.ReasonDraining
	}
	if f == nil || !f.report.open() || !f.fresh(s.now(), s.registry.Get(f.namespace, serverID)) {
		return healthview.ReasonNotServing
	}
	return ""
}

func validServingTarget(ns, server string) bool {
	return ns != "" && server != "" && len(ns) <= 64 && len(server) <= 64 && strings.TrimSpace(ns) == ns && strings.TrimSpace(server) == server
}

func (s *ServingService) Status(ctx context.Context, namespace, serverID string) (ServingStatus, error) {
	if !validServingTarget(namespace, serverID) {
		return ServingStatus{}, apperr.ErrInvalidParam
	}
	repo := repository.NewServingRepository(s.db.WithContext(ctx))
	target, err := repo.Target(namespace, serverID, false)
	if err != nil {
		return ServingStatus{}, err
	}
	if target == nil {
		return ServingStatus{}, apperr.ErrInstanceNotFound
	}
	var op *model.ServingOperation
	if target.ServingOperationID != "" {
		manual, e := repository.NewServerDrainRepository(s.db.WithContext(ctx)).FindByServer(namespace, serverID)
		if e != nil {
			return ServingStatus{}, e
		}
		if manual == nil {
			op, err = repo.Operation(target.ServingOperationID)
			if err != nil {
				return ServingStatus{}, err
			}
		}
	}
	return s.snapshot(target, op), nil
}

func (s *ServingService) snapshot(target *repository.ServingTarget, op *model.ServingOperation) ServingStatus {
	result := ServingStatus{
		Namespace: target.Namespace, NamespaceID: target.NamespaceID, ServerID: target.ServerID, Draining: target.Draining, State: servingUnknown,
		ServingReport: ServingReport{OperationID: target.ServingOperationID, Players: -1, ActiveRooms: -1, Reservations: -1, PendingWrites: -1},
	}
	slot := s.slot(servingKey{target.NamespaceID, target.ServerID})
	if slot == nil {
		return result
	}
	frame := slot.frame.Load()
	live := s.registry.Get(target.Namespace, target.ServerID)
	now := s.now()
	if !matchesAttachment(live, target.BootID, target.IdentityID) || !frame.fresh(now, live) {
		return result
	}
	result.ServingReport = frame.report
	result.OperationID = target.ServingOperationID
	result.Fresh = true
	result.ObservedAtMs = frame.observed.UnixMilli()
	result.State = servingWarming
	if !target.Draining {
		if !frame.draining && frame.report.open() {
			result.State = servingOpen
		}
		return result
	}
	result.State = servingDraining
	if op != nil && op.ServerPK == target.ServerPK && op.ResumedRunID == "" && frame.acknowledged == op.OperationID &&
		frame.report.empty() && live.PlayerCount == 0 && live.PlayerCountObservedAt.UnixMilli() > op.StartedAtMs &&
		!live.PlayerCountObservedAt.After(now) && now.Sub(live.PlayerCountObservedAt) <= servingTTL {
		result.State = servingDrained
		result.SafeToStop = true
	}
	return result
}
