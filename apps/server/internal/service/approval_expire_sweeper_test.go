package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
)

// seedExpiredPendingApproval 直插一条可迁移的过期 pending 审批行（冻结载荷哈希按真值填，
// 终态回调链会校验它；与 mcp_approval_view_test 的播种口径一致）。
func seedExpiredPendingApproval(t *testing.T, db *gorm.DB, requestID string, expiresAt *time.Time) model.ApprovalRequest {
	t.Helper()
	payload := []byte("{}")
	sum := sha256.Sum256(payload)
	req := model.ApprovalRequest{
		RequestID: requestID, OperationKey: authz.OperationDeliveryApprove, OperationKind: authz.OperationDeliveryApprove,
		SchemaVersion: 1, RequiredCapability: auth.CapabilityApprovalRequest, RiskLevel: "high",
		ResourceType: model.TargetTypeChangeOrder, ResourceID: "42", Payload: string(payload),
		FrozenPayloadSHA256: hex.EncodeToString(sum[:]), IdempotencyKey: "seed-" + requestID,
		Status: model.ApprovalStatusPending, RequesterType: auth.PrincipalKindHuman, RequesterID: "alice",
		RequestedBy: "human:alice", ExpiresAt: expiresAt, Version: 1,
	}
	if err := db.Create(&req).Error; err != nil {
		t.Fatalf("写入审批行失败: %v", err)
	}
	return req
}

func auditCountForApproval(t *testing.T, db *gorm.DB, requestID, action string) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&model.AuditLog{}).Where("target_ref = ? AND action = ?", requestID, action).Count(&count).Error; err != nil {
		t.Fatalf("统计审计失败: %v", err)
	}
	return count
}

func loadApproval(t *testing.T, db *gorm.DB, requestID string) model.ApprovalRequest {
	t.Helper()
	var req model.ApprovalRequest
	if err := db.Where("request_id = ?", requestID).First(&req).Error; err != nil {
		t.Fatalf("读取审批行失败: %v", err)
	}
	return req
}

// TestExpireStalePendingMigratesExpiredRows 验证过期行被迁移为 expired 且写专项审计；
// 未过期 / 无过期时间的 pending 行不受影响；重复清扫不再迁移（CAS 幂等）。
func TestExpireStalePendingMigratesExpiredRows(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	past := time.Now().UTC().Add(-time.Minute)
	future := time.Now().UTC().Add(time.Hour)
	expiredReq := seedExpiredPendingApproval(t, db, "apr_sweep_expired", &past)
	freshReq := seedExpiredPendingApproval(t, db, "apr_sweep_fresh", &future)
	nullReq := seedExpiredPendingApproval(t, db, "apr_sweep_null", nil)

	migrated, err := svc.ExpireStalePending(time.Now().UTC(), approvalExpireSweepBatchSize)
	if err != nil {
		t.Fatalf("过期迁移应成功: %v", err)
	}
	if migrated != 1 {
		t.Fatalf("应只迁移 1 条过期行，实际 %d", migrated)
	}

	current := loadApproval(t, db, expiredReq.RequestID)
	if current.Status != model.ApprovalStatusExpired || current.FinishedAt == nil || current.Version != expiredReq.Version+1 {
		t.Fatalf("过期行应迁移为 expired 且版本递增，实际 status=%q finished=%v version=%d", current.Status, current.FinishedAt, current.Version)
	}
	if got := auditCountForApproval(t, db, expiredReq.RequestID, model.ActionApprovalExpire); got != 1 {
		t.Fatalf("过期迁移应写 1 条 approval.expire 审计，实际 %d", got)
	}
	var entry model.AuditLog
	if err := db.Where("target_ref = ? AND action = ?", expiredReq.RequestID, model.ActionApprovalExpire).First(&entry).Error; err != nil {
		t.Fatalf("读取审计失败: %v", err)
	}
	if entry.Operator != approvalExpireSweeperActor || entry.Result != model.ResultOK {
		t.Fatalf("审计操作者 / 结果不符：%+v", entry)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(entry.Detail), &detail); err != nil {
		t.Fatalf("审计 detail 应为 JSON: %v", err)
	}
	if detail["source"] != "approval-expire-sweeper" || detail["expiresAt"] == nil || detail["expiresAt"] == "" {
		t.Fatalf("审计 detail 应注明 sweeper 来源与 expiresAt：%v", detail)
	}

	for _, req := range []model.ApprovalRequest{freshReq, nullReq} {
		row := loadApproval(t, db, req.RequestID)
		if row.Status != model.ApprovalStatusPending || row.FinishedAt != nil {
			t.Fatalf("未过期行 %s 不得受影响，实际 status=%q finished=%v", req.RequestID, row.Status, row.FinishedAt)
		}
	}

	// 幂等：行已终态，第二轮不应再迁移、不再产生审计。
	migrated, err = svc.ExpireStalePending(time.Now().UTC(), approvalExpireSweepBatchSize)
	if err != nil {
		t.Fatalf("第二轮清扫应成功: %v", err)
	}
	if migrated != 0 {
		t.Fatalf("第二轮不应再迁移任何行，实际 %d", migrated)
	}
	if got := auditCountForApproval(t, db, expiredReq.RequestID, model.ActionApprovalExpire); got != 1 {
		t.Fatalf("重复清扫不得重复写审计，实际 %d 条", got)
	}
}

// TestExpireStalePendingRunsTerminalCallback 验证迁移触发声明了终态回调的领域适配器，
// 且回调与状态迁移同事务生效（回调失败则整行回滚，见下一条测试的反面）。
func TestExpireStalePendingRunsTerminalCallback(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	var calls []string
	registry := authz.NewApprovalRegistry()
	registry.RegisterDescriptor(authz.OperationDescriptor{
		Key: authz.OperationDeliveryApprove, SchemaVersion: 1,
		Capability: auth.CapabilityApprovalRequest, RiskLevel: "high", RequiresTerminalCallback: true,
	}, terminalRecordingAdapter{calls: &calls})
	svc.registry = registry

	past := time.Now().UTC().Add(-time.Minute)
	seeded := seedExpiredPendingApproval(t, db, "apr_sweep_callback", &past)
	migrated, err := svc.ExpireStalePending(time.Now().UTC(), approvalExpireSweepBatchSize)
	if err != nil {
		t.Fatalf("过期迁移应成功: %v", err)
	}
	if migrated != 1 {
		t.Fatalf("应迁移 1 条，实际 %d", migrated)
	}
	want := fmt.Sprintf("%s/%s", seeded.RequestID, model.ApprovalStatusExpired)
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("终态回调应以 expired 触发一次，实际 %v", calls)
	}
}

// terminalRecordingAdapter 记录每次终态回调的 requestID/status（实现 TerminalAdapter）。
type terminalRecordingAdapter struct {
	calls *[]string
	fail  error
}

func (terminalRecordingAdapter) Execute(authz.ApprovalRequest, authz.Permit) error { return nil }

func (a terminalRecordingAdapter) CompleteTerminalInTx(_ *gorm.DB, req authz.ApprovalRequest, status string) error {
	*a.calls = append(*a.calls, fmt.Sprintf("%s/%s", req.RequestID, status))
	return a.fail
}

// TestExpireStalePendingCallbackFailureAbortsRow 验证声明了终态回调而适配器失败时，
// 迁移同事务回滚：行仍 pending、不写审计（失败关闭，绝不静默进入终态）。
func TestExpireStalePendingCallbackFailureAbortsRow(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	var calls []string
	registry := authz.NewApprovalRegistry()
	registry.RegisterDescriptor(authz.OperationDescriptor{
		Key: authz.OperationDeliveryApprove, SchemaVersion: 1,
		Capability: auth.CapabilityApprovalRequest, RiskLevel: "high", RequiresTerminalCallback: true,
	}, terminalRecordingAdapter{calls: &calls, fail: errors.New("领域收敛失败")})
	svc.registry = registry

	past := time.Now().UTC().Add(-time.Minute)
	seeded := seedExpiredPendingApproval(t, db, "apr_sweep_callback_fail", &past)
	migrated, err := svc.ExpireStalePending(time.Now().UTC(), approvalExpireSweepBatchSize)
	if err == nil {
		t.Fatal("终态回调失败应透传错误")
	}
	if migrated != 0 {
		t.Fatalf("回调失败不得计入迁移条数，实际 %d", migrated)
	}
	row := loadApproval(t, db, seeded.RequestID)
	if row.Status != model.ApprovalStatusPending {
		t.Fatalf("回调失败时行应回滚保持 pending，实际 %q", row.Status)
	}
	if got := auditCountForApproval(t, db, seeded.RequestID, model.ActionApprovalExpire); got != 0 {
		t.Fatalf("回滚行不得写审计，实际 %d 条", got)
	}
}

// TestExpireStalePendingOneSkipsConcurrentlySettledRow 验证竞态幂等：
// 行已被并发方收敛为终态时，单行迁移按竞态跳过（errApprovalExpireRace），不返回致命错误、不写审计。
func TestExpireStalePendingOneSkipsConcurrentlySettledRow(t *testing.T) {
	svc, db, _ := newApprovalTestService(t)
	past := time.Now().UTC().Add(-time.Minute)
	seeded := seedExpiredPendingApproval(t, db, "apr_sweep_race", &past)
	// 模拟并发决策方已抢先收敛：行直接落 rejected 终态（版本同时递增，CAS 对得再准也拦得住）。
	now := time.Now().UTC()
	if err := db.Model(&model.ApprovalRequest{}).Where("id = ?", seeded.ID).
		Updates(map[string]any{"status": model.ApprovalStatusRejected, "finished_at": now, "version": seeded.Version + 1}).Error; err != nil {
		t.Fatalf("构造并发收敛行失败: %v", err)
	}
	migrated, notified, err := svc.expireStalePendingOne(seeded.ID)
	if migrated || notified || !errors.Is(err, errApprovalExpireRace) {
		t.Fatalf("并发收敛行应判为竞态跳过，实际 migrated=%v notified=%v err=%v", migrated, notified, err)
	}
	row := loadApproval(t, db, seeded.RequestID)
	if row.Status != model.ApprovalStatusRejected {
		t.Fatalf("竞态跳过不得改动并发方结果，实际 %q", row.Status)
	}
	if got := auditCountForApproval(t, db, seeded.RequestID, model.ActionApprovalExpire); got != 0 {
		t.Fatalf("竞态跳过不得写过期审计，实际 %d 条", got)
	}
}

// TestApprovalExpireSweeperRunsImmediateSweep 验证清理器启动即扫一轮、错误不panic、关停退出。
func TestApprovalExpireSweeperRunsImmediateSweep(t *testing.T) {
	expirer := &fakeApprovalPendingExpirer{migrated: 2}
	sweeper := NewApprovalExpireSweeper(expirer)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		sweeper.Run(ctx)
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(expirer.calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("清理器未随 ctx 取消退出")
	}
	if len(expirer.calls) == 0 {
		t.Fatal("启动时应立即执行一轮清扫")
	}
	if expirer.calls[0].batchSize != approvalExpireSweepBatchSize {
		t.Fatalf("清扫批量应取内置上限，实际 %d", expirer.calls[0].batchSize)
	}
}

// fakeApprovalPendingExpirer 记录每次清扫参数并可注入错误（验证 sweepOnce 的错误路径不扩散）。
type fakeApprovalPendingExpirer struct {
	calls    []expireCall
	migrated int64
	err      error
}

type expireCall struct {
	before    time.Time
	batchSize int
}

func (f *fakeApprovalPendingExpirer) ExpireStalePending(before time.Time, batchSize int) (int64, error) {
	f.calls = append(f.calls, expireCall{before: before, batchSize: batchSize})
	return f.migrated, f.err
}
